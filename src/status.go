package main

import (
	"fmt"
	"os"
	"strings"
)

const recentCommits = 5

// ANSI styles, blanked out when stdout isn't a terminal or NO_COLOR is set.
var (
	bold, dim, red, green, yellow, cyan, reset = "\033[1m", "\033[2m", "\033[31m", "\033[32m", "\033[33m", "\033[36m", "\033[0m"
)

func init() {
	fi, err := os.Stdout.Stat()
	if os.Getenv("NO_COLOR") != "" || err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		bold, dim, red, green, yellow, cyan, reset = "", "", "", "", "", "", ""
	}
}

// cmdStatus implements plain `sg`: branch, branches, recent commits, changes.
func cmdStatus() error {
	if err := requireRepo(); err != nil {
		return err
	}
	hasCommits := gitOK(".", "rev-parse", "--verify", "--quiet", "HEAD")

	if err := printHead(hasCommits); err != nil {
		return err
	}
	if mergeInProgress() {
		fmt.Printf("%sUpdate in progress: fix the conflicts below, then sg commit%s %s(or git merge --abort)%s\n", red, reset, dim, reset)
	}
	st, err := loadTrack()
	if err != nil {
		return err
	}
	fmt.Println(st.describe())
	if err := printBranches(); err != nil {
		return err
	}
	if hasCommits {
		if err := printCommits(); err != nil {
			return err
		}
	}
	return printChanges()
}

func printHead(hasCommits bool) error {
	branch, err := gitOutput(".", "branch", "--show-current")
	if err != nil {
		return err
	}
	switch {
	case branch != "":
		fmt.Printf("On %s%s%s\n", bold+cyan, branch, reset)
	case hasCommits:
		fmt.Printf("%sOn old commit %s%s\n", yellow, describeHead(), reset)
	default:
		fmt.Println("No commits yet")
	}
	return nil
}

func printBranches() error {
	// Raw output: each line starts with %(HEAD), which is a space for most branches.
	out, err := gitRaw(".", "for-each-ref", "--sort=-committerdate",
		"--format=%(HEAD)\t%(refname:short)\t%(upstream:short)\t%(upstream:track,nobracket)",
		"refs/heads")
	if err != nil || out == "" {
		return err
	}

	saved := autosaves()
	var rows [][4]string
	width := 0
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		var r [4]string
		copy(r[:], strings.SplitN(line, "\t", 4))
		rows = append(rows, r)
		width = max(width, len(r[1]))
	}

	fmt.Printf("\n%sBranches%s\n", bold, reset)
	for _, r := range rows {
		mark, name := "  ", r[1]
		if r[0] == "*" {
			mark, name = green+"* ", green+name+reset
		}
		pad := strings.Repeat(" ", width-len(r[1]))
		note := ""
		if _, ok := saved[r[1]]; ok {
			note = "  " + yellow + "(unfinished work set aside)" + reset
		}
		if _, ok := rewriteLease(r[1]); ok {
			note += "  " + yellow + "(history rewritten here: sg push -force)" + reset
		}
		fmt.Printf("%s%s%s  %s%s\n", mark, name, pad, describeUpstream(r[2], r[3]), note)
	}
	return nil
}

// describeUpstream turns "origin/main" + "ahead 1, behind 2" into "↑1 ↓2 origin/main".
func describeUpstream(upstream, track string) string {
	if upstream == "" {
		return dim + "local only" + reset
	}
	if track == "gone" {
		return red + upstream + " (deleted on remote)" + reset
	}
	var parts []string
	for _, t := range strings.Split(track, ", ") {
		if n, ok := strings.CutPrefix(t, "ahead "); ok {
			parts = append(parts, green+"↑"+n+reset)
		} else if n, ok := strings.CutPrefix(t, "behind "); ok {
			parts = append(parts, red+"↓"+n+reset)
		}
	}
	if len(parts) == 0 {
		parts = append(parts, dim+"up to date"+reset)
	}
	return strings.Join(parts, " ") + " " + dim + upstream + reset
}

func printCommits() error {
	out, err := gitOutput(".", "log", fmt.Sprintf("-%d", recentCommits),
		"--format="+yellow+"%h"+reset+" %s "+dim+"(%cr, %an)"+reset)
	if err != nil {
		return err
	}
	fmt.Printf("\n%sRecent commits%s\n", bold, reset)
	for _, line := range strings.Split(out, "\n") {
		fmt.Println("  " + line)
	}
	return nil
}

func printChanges() error {
	out, err := gitRaw(".", "status", "--porcelain=v1", "-z")
	if err != nil {
		return err
	}
	removed, err := ignoredTracked()
	if err != nil {
		return err
	}
	isRemoved := map[string]bool{}
	for _, p := range removed {
		isRemoved[p] = true
	}

	var lines []string
	entries := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i < len(entries); i++ {
		if entries[i] == "" {
			continue
		}
		xy, path := entries[i][:2], entries[i][3:]
		if isRemoved[path] {
			if xy[0] == 'R' || xy[0] == 'C' {
				i++
			}
			continue // listed below as removed
		}
		label, color := describeChange(xy)
		if xy[0] == 'R' || xy[0] == 'C' {
			// -z puts the original path of a rename/copy in the next entry.
			i++
			path = entries[i] + " → " + path
		}
		lines = append(lines, fmt.Sprintf("  %s%-9s%s %s", color, label, reset, path))
	}
	for _, p := range summarizePaths(removed) {
		lines = append(lines, fmt.Sprintf("  %s%-9s%s %s  %sin .gitignore, stays on disk%s", red, "removed", reset, p, dim, reset))
	}

	if len(lines) == 0 {
		fmt.Printf("\n%sNothing changed since last commit%s\n", dim, reset)
		return nil
	}
	fmt.Printf("\n%sChanges%s %s(sg commit will include all of these)%s\n", bold, reset, dim, reset)
	for _, l := range lines {
		fmt.Println(l)
	}
	return nil
}

// describeChange maps a porcelain XY code to a plain word. sg stages
// everything at commit time, so staged and unstaged changes look the same.
func describeChange(xy string) (string, string) {
	switch xy {
	case "??":
		return "new", green
	case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
		return "conflict", red
	}
	switch {
	case xy[0] == 'R':
		return "renamed", cyan
	case xy[0] == 'C':
		return "copied", cyan
	case xy[0] == 'A':
		return "new", green
	case xy[0] == 'D' || xy[1] == 'D':
		return "deleted", red
	default:
		return "modified", yellow
	}
}
