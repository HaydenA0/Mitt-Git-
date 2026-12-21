package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// zshCompletion is printed by `mitt completion zsh`. It wraps Tab so that after
// `mitt track`, `untrack`, `diff`, `sb`, `db`, `push`, `update`, `go`, `merge`, `overwrite` or `blame`, or after `mitt c ... -only`, it opens mitt's fzf picker, and
// otherwise does whatever Tab did before. Source it after other plugins that
// bind Tab.
const zshCompletion = `# mitt: Tab after "mitt track|untrack|diff|sb|db|push|update|go|merge|overwrite|blame|split|show " or "mitt c ... -only " opens an fzf picker; so does "mitt " alone (a branch to switch to).
_mitt_prev_tab=${$(bindkey '^I')[2]}
[[ -z $_mitt_prev_tab || $_mitt_prev_tab == _mitt_tab ]] && _mitt_prev_tab=expand-or-complete
_mitt_tab() {
  # Only look at the current command, e.g. after "cd src && ".
  local cmd
  if [[ ${LBUFFER##*[;&|]} =~ '^[[:space:]]*mitt[[:space:]]+(c|commit)[[:space:]].*[[:space:]]-only([[:space:]]|$)' ]]; then
    # "mitt c message -only <Tab>": the changed files, like mitt diff.
    [[ -z $match[2] ]] && LBUFFER+=" "
    cmd=diff
  elif [[ ${LBUFFER##*[;&|]} =~ '^[[:space:]]*mitt[[:space:]]+(track|untrack|t|ut|diff|switchbranch|sb|deletebranch|db|push|update|head|go|to|merge|overwrite|blame|split|show)([[:space:]]|$)' ]]; then
    # "mitt sb<Tab>" with no space yet: add it, then pick.
    [[ -z $match[2] ]] && LBUFFER+=" "
    cmd=$match[1]
  elif [[ ${LBUFFER##*[;&|]} =~ '^[[:space:]]*mitt[[:space:]]+[^-[:space:]]*$' ]]; then
    # "mitt <Tab>" (or "mitt fe<Tab>"): a branch to switch to.
    cmd=sb
  fi
  if [[ -n $cmd ]]; then
    local word=${LBUFFER##*[[:space:]]} picked
    picked=$(mitt __pick $cmd "$word" </dev/tty)
    [[ -n $picked ]] && LBUFFER="${LBUFFER%"$word"}$picked "
    zle reset-prompt
  else
    zle $_mitt_prev_tab
  fi
}
zle -N _mitt_tab
bindkey '^I' _mitt_tab
# mittcd: pick one of your repos and go there.
mittcd() { local d; d=$(mitt repos -pick </dev/tty) && [[ -n $d ]] && cd "$d"; }
`

// cmdCompletion implements `mitt completion zsh`.
func cmdCompletion(args []string) error {
	if len(args) != 1 || args[0] != "zsh" {
		return errors.New("usage: mitt completion zsh   (add `source <(mitt completion zsh)` to the end of your .zshrc)")
	}
	fmt.Print(zshCompletion)
	return nil
}

// cmdPick implements the hidden `mitt __pick <command> [query]` that
// Tab calls: it opens fzf on the paths, branches or commits the command can
// act on and prints the chosen ones, shell-quoted and relative to the current
// directory.
func cmdPick(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "t":
			args[0] = "track"
		case "ut":
			args[0] = "untrack"
		case "go", "to":
			args[0] = "head"
		case "switchbranch":
			args[0] = "sb"
		case "deletebranch":
			args[0] = "db"
		case "merge":
			args[0] = "sb" // the same branches you could switch to
		case "show":
			args[0] = "split" // a commit
		}
	}
	if len(args) == 0 || !slices.Contains([]string{"track", "untrack", "diff", "sb", "db", "push", "update", "head", "merge", "overwrite", "blame", "split"}, args[0]) {
		return errors.New("usage: mitt __pick track|untrack|diff|sb|db|push|update|head [query]")
	}
	if err := requireRepo(); err != nil {
		return err
	}
	query := ""
	if len(args) > 1 {
		query = args[1]
	}

	if args[0] == "head" || args[0] == "split" {
		c, err := pickFromHistory()
		if err != nil || c == nil {
			return err
		}
		if args[0] == "split" {
			fmt.Print(c.Short)
			return nil
		}
		cur, _ := gitOutput(".", "branch", "--show-current")
		if b := tipBranch(c, cur, homeBranch()); b != "" {
			fmt.Print(shellQuote(b))
		} else {
			fmt.Print(c.Short)
		}
		return nil
	}

	var cands []string
	var err error
	switch args[0] {
	case "diff":
		cands, err = changedFiles()
	case "blame":
		cands, err = committedFiles()
	case "sb", "db", "push", "update", "overwrite":
		cands, err = branchCandidates(args[0])
	default:
		cands, err = trackCandidates(args[0] == "track")
	}
	if err != nil || len(cands) == 0 {
		return err
	}

	multi := args[0] != "sb" && args[0] != "db" && args[0] != "overwrite" && args[0] != "blame"
	picked, err := fzf(cands, args[0], query, multi)
	if err != nil {
		return err
	}
	for i, p := range picked {
		picked[i] = shellQuote(p)
	}
	fmt.Print(strings.Join(picked, " "))
	return nil
}

// fzf lets the user pick from cands, returning nothing if they cancel.
// Extra fzf options go after the defaults, so they can override them.
func fzf(cands []string, prompt, query string, multi bool, extra ...string) ([]string, error) {
	if _, err := exec.LookPath("fzf"); err != nil {
		return nil, errors.New("fzf is not installed")
	}
	args := []string{"--height=40%", "--reverse", "--prompt", prompt + "> ", "--query", query}
	if multi {
		args = append(args, "--multi", "--header", "Tab: select several · Enter: confirm · Esc: cancel")
	} else {
		args = append(args, "--header", "Enter: confirm · Esc: cancel")
	}
	args = append(args, extra...)
	c := exec.Command("fzf", args...)
	c.Stdin = strings.NewReader(strings.Join(cands, "\n"))
	c.Stderr = os.Stderr
	out, err := c.Output()
	if err != nil {
		return nil, nil // Esc or no match
	}
	var picked []string
	for _, p := range strings.Split(string(out), "\n") {
		if p != "" {
			picked = append(picked, p)
		}
	}
	return picked, nil
}

// branchCandidates lists local branches for sb/db/push/overwrite: sb and db
// leave out the current branch (sb adds branches that only exist on one
// remote), push lists the current branch first, and overwrite lists every
// branch, the current one first, then the remotes' branches (origin/main).
func branchCandidates(mode string) ([]string, error) {
	cur, err := gitOutput(".", "branch", "--show-current")
	if err != nil {
		return nil, err
	}
	out, err := gitOutput(".", "for-each-ref", "--sort=-committerdate", "--format=%(refname:short)", "refs/heads")
	if err != nil {
		return nil, err
	}
	var cands []string
	local := map[string]bool{}
	for _, b := range strings.Split(out, "\n") {
		local[b] = true
		switch {
		case b == "":
		case mode == "update" && !hasUpstream(b):
		case b == cur && (mode == "push" || mode == "update" || mode == "overwrite"):
			cands = append([]string{b}, cands...)
		case b != cur:
			cands = append(cands, b)
		}
	}
	if mode == "update" {
		cands = append([]string{"all"}, cands...)
	}
	if mode == "overwrite" {
		remote, _ := gitOutput(".", "for-each-ref", "--format=%(refname:short)", "refs/remotes")
		for _, b := range strings.Split(remote, "\n") {
			if b != "" && !strings.HasSuffix(b, "/HEAD") && strings.Contains(b, "/") {
				cands = append(cands, b)
			}
		}
	}
	if mode == "sb" {
		var remote []string
		for b, n := range remoteBranches() {
			if n == 1 && !local[b] {
				remote = append(remote, b)
			}
		}
		sort.Strings(remote)
		cands = append(cands, remote...)
	}
	return cands, nil
}

// committedFiles lists the files in the latest commit, relative to the
// current directory.
func committedFiles() ([]string, error) {
	out, err := gitRaw(".", "ls-tree", "-r", "-z", "--name-only", "--full-tree", "HEAD")
	if err != nil {
		return nil, err
	}
	cwd, err := repoCwd()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		if rel, err := filepath.Rel(cwd, f); err == nil && f != "" {
			files = append(files, rel)
		}
	}
	return files, nil
}

// trackCandidates lists files and directories (not .gitignored) that are
// currently untracked (for track) or tracked (for untrack), relative to the
// current directory. Directories end in "/".
func trackCandidates(track bool) ([]string, error) {
	top, err := gitOutput(".", "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	cwd, err := repoCwd()
	if err != nil {
		return nil, err
	}
	st, err := loadTrack()
	if err != nil {
		return nil, err
	}
	// Only the project's .gitignore files apply here, not mitt's exclude rules,
	// so paths mitt is hiding still show up as things you can track.
	out, err := gitRaw(top, "ls-files", "--cached", "--others", "--exclude-per-directory=.gitignore", "-z")
	if err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	var cands []string
	add := func(p string, dir bool) {
		if seen[p] || st.tracked(p) == track {
			return
		}
		seen[p] = true
		rel, err := filepath.Rel(cwd, p)
		if err != nil {
			return
		}
		if dir && rel != "." {
			rel += "/"
		}
		cands = append(cands, rel)
	}

	if track {
		add(".", true) // "everything"
	}
	for _, f := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		if f == "" {
			continue
		}
		for d := path.Dir(f); d != "."; d = path.Dir(d) {
			add(d, true)
		}
		add(f, false)
	}
	sort.Strings(cands)
	return cands, nil
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./@%+=:,-]+$`)

// shellQuote quotes p for zsh only when it contains special characters.
func shellQuote(p string) string {
	if plainWord.MatchString(p) {
		return p
	}
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}

func hasUpstream(b string) bool {
	up, _ := gitOutput(".", "for-each-ref", "--format=%(upstream)", "refs/heads/"+b)
	return up != ""
}
