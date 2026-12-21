package main

import (
	"fmt"
	"slices"
	"strings"
)

// commandNames are mitt's commands and their short names, as main's switch
// dispatches them (a test keeps the two the same). A branch with one of these
// names can't be reached with mitt <branch>: commands always win.
var commandNames = []string{
	"clone", "init", "leave", "uninstall", "end", "commit", "c", "track", "t",
	"untrack", "ut", "newbranch", "nb", "switchbranch", "sb", "deletebranch", "db",
	"connect", "push", "update", "tree", "go", "to", "head", "repos", "uncommit", "uc",
	"split", "show", "drop", "dp", "combine", "cc", "merge", "overwrite", "blame",
	"diff", "completion", "__pick", "log", "help", "-h", "--help", "version", "--version",
}

// cmdBranchOrUnknown handles `mitt <word>` when word isn't a command: a
// branch (here or only on the remote) is switched to, like mitt sb <word>;
// anything else is an error that suggests what was probably meant.
func cmdBranchOrUnknown(word string, args []string) error {
	inRepo := gitOK(".", "rev-parse", "--git-dir")
	if inRepo && !strings.HasPrefix(word, "-") && (branchExists(word) || remoteBranches()[word] == 1) {
		return cmdSwitchBranch(append([]string{word}, args...))
	}
	names := slices.Clone(commandNames)
	what := "command"
	if inRepo {
		what = "command or branch"
		if out, err := gitOutput(".", "for-each-ref", "--format=%(refname:short)", "refs/heads"); err == nil && out != "" {
			names = append(names, strings.Split(out, "\n")...)
		}
		for b := range remoteBranches() {
			names = append(names, b)
		}
	}
	msg := fmt.Sprintf("no %s named %s", what, word)
	if near := closest(word, names); near != "" {
		msg += " (did you mean " + near + "?)"
	}
	return fmt.Errorf("%s: mitt help lists the commands", msg)
}

// closest is the name nearest to word, if it's a likely typo of it.
func closest(word string, names []string) string {
	best, bestD := "", max(1, min(2, len(word)/3))+1
	for _, n := range names {
		if strings.HasPrefix(n, "-") || strings.HasPrefix(n, "__") || len(n) < 3 {
			continue
		}
		if d := editDistance(strings.ToLower(word), strings.ToLower(n)); d < bestD {
			best, bestD = n, d
		}
	}
	return best
}

// editDistance counts the letters to add, remove, change or swap to turn a
// into b.
func editDistance(a, b string) int {
	x, y := []rune(a), []rune(b)
	d := make([][]int, len(x)+1)
	for i := range d {
		d[i] = make([]int, len(y)+1)
		d[i][0] = i
	}
	for j := range y {
		d[0][j+1] = j + 1
	}
	for i := 1; i <= len(x); i++ {
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(x)][len(y)]
}
