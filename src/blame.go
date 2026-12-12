package main

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// blameChange is one commit that changed the file, with the file's name in
// that commit (it may have been renamed since).
type blameChange struct {
	Hash, Short, Subject, Author, Age, Path string
	ShortAge                                string // 3h, for narrow screens
}

// blameLine is one line of the file as it is now, with the commit that last
// changed it.
type blameLine struct {
	Hash, Author, Age, Subject, Text string
}

// cmdBlame implements `mitt blame <file> [-text]`: every change to the file,
// who made it and what changed, in a full-screen view. L in the view shows
// who wrote each line. With -text, or when the output isn't a terminal, it
// prints the changes as plain text instead.
func cmdBlame(args []string) error {
	text := false
	var files []string
	for _, a := range args {
		switch {
		case a == "-text" || a == "--text":
			text = true
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag %s (the only flag is -text)", a)
		default:
			files = append(files, a)
		}
	}
	if len(files) != 1 {
		return errors.New("usage: mitt blame <file> [-text]")
	}
	args = files
	if err := requireRepo(); err != nil {
		return err
	}
	file, err := rootPath(args[0])
	if err != nil {
		return err
	}
	// Work from the repo root, so every path below is relative to it.
	top, err := gitOutput(".", "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	if err := os.Chdir(top); err != nil {
		return err
	}

	changes, err := fileHistory(file)
	if err != nil {
		return err
	}
	if len(changes) == 0 {
		return fmt.Errorf("%s has no commits yet", file)
	}
	if fi, err := os.Stdout.Stat(); text || err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		printBlame(file, changes)
		return nil
	}
	return runBlameView(file, changes)
}

// rootPath turns a path typed relative to the current directory into one
// relative to the repo root.
func rootPath(p string) (string, error) {
	cwd, err := repoCwd()
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(p) {
		top, err := gitOutput(".", "rev-parse", "--show-toplevel")
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(top, p)
		if err != nil {
			return "", err
		}
		p, cwd = rel, "."
	}
	full := path.Join(cwd, filepath.ToSlash(p))
	if full == ".." || strings.HasPrefix(full, "../") {
		return "", fmt.Errorf("%s is outside the repository", p)
	}
	return full, nil
}

// fileHistory lists the commits that changed file, newest first, following
// it through renames.
func fileHistory(file string) ([]blameChange, error) {
	out, err := gitRaw(".", "log", "--follow", "--name-only",
		"--format=%x1e%H%x1f%h%x1f%s%x1f%an%x1f%ar%x1f%at", "--", file)
	if err != nil {
		return nil, err
	}
	var changes []blameChange
	for _, rec := range strings.Split(out, "\x1e") {
		head, names, _ := strings.Cut(rec, "\n")
		f := strings.Split(head, "\x1f")
		if len(f) != 6 {
			continue
		}
		c := blameChange{Hash: f[0], Short: f[1], Subject: f[2], Author: f[3], Age: f[4], Path: file}
		if t, err := strconv.ParseInt(f[5], 10, 64); err == nil {
			c.ShortAge = shortAge(time.Since(time.Unix(t, 0)))
		}
		if n := strings.Fields(names); len(n) > 0 {
			c.Path = n[0]
		}
		changes = append(changes, c)
	}
	return changes, nil
}

// fileLines returns who last changed each line of file as committed.
func fileLines(file string) ([]blameLine, error) {
	out, err := gitRaw(".", "blame", "--line-porcelain", "HEAD", "--", file)
	if err != nil {
		return nil, err
	}
	var lines []blameLine
	var cur blameLine
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "\t"):
			cur.Text = strings.ReplaceAll(l[1:], "\t", "    ")
			lines = append(lines, cur)
			cur = blameLine{}
		case strings.HasPrefix(l, "author "):
			cur.Author = strings.TrimPrefix(l, "author ")
		case strings.HasPrefix(l, "author-time "):
			if t, err := strconv.ParseInt(strings.TrimPrefix(l, "author-time "), 10, 64); err == nil {
				cur.Age = shortAge(time.Since(time.Unix(t, 0)))
			}
		case strings.HasPrefix(l, "summary "):
			cur.Subject = strings.TrimPrefix(l, "summary ")
		case cur.Hash == "" && len(l) >= 40 && !strings.Contains(l[:40], " "):
			cur.Hash = l[:40]
		}
	}
	return lines, nil
}

// shortAge formats a duration as a compact age like "5m", "3h", "2d", "4mo".
func shortAge(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%dmo", int(d.Hours()/24/30))
	default:
		return fmt.Sprintf("%dy", int(d.Hours()/24/365))
	}
}

// blameSummary says how many changes there were and by whom, e.g.
// "7 changes by 2 people: HaydenA0 (5), Sam (2)".
func blameSummary(changes []blameChange) string {
	count := map[string]int{}
	for _, c := range changes {
		count[c.Author]++
	}
	people := make([]string, 0, len(count))
	for p := range count {
		people = append(people, p)
	}
	sort.Slice(people, func(i, j int) bool {
		if count[people[i]] != count[people[j]] {
			return count[people[i]] > count[people[j]]
		}
		return people[i] < people[j]
	})
	var parts []string
	for _, p := range people {
		parts = append(parts, fmt.Sprintf("%s (%d)", p, count[p]))
	}
	who := "person"
	if len(people) != 1 {
		who = "people"
	}
	return fmt.Sprintf("%s by %d %s: %s", plural(len(changes), "change"), len(people), who, strings.Join(parts, ", "))
}

// printBlame is the plain-text version (-text, or when the output is piped):
// one change per line, newest first. Colours only in a terminal.
func printBlame(file string, changes []blameChange) {
	fmt.Printf("%s%s%s: %s\n\n", bold, file, reset, blameSummary(changes))
	for _, c := range changes {
		line := fmt.Sprintf("%s%s%s  %-16s  %s%-14s%s  %s", yellow, c.Short, reset, c.Author, dim, c.Age, reset, c.Subject)
		if c.Path != file {
			line += dim + "  (as " + c.Path + ")" + reset
		}
		fmt.Println(line)
	}
}
