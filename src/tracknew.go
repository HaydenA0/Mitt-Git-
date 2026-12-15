package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// newItem is something new mitt doesn't track: a file, or a folder of new
// files (files counts them).
type newItem struct {
	path   string // relative to the repo root
	files  int
	dir    bool
	secret string // a file in it that looks like a secret
}

// trackNew implements `mitt track -new`: list everything new that nothing
// tracks yet (each as the file or the highest folder it's in), then ask
// before tracking all of it. .gitignore'd files are never offered, and
// neither is anything you untracked on purpose. Nothing is committed: it
// only starts tracking, like mitt track <path>.
func trackNew() error {
	top, err := gitOutput(".", "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	items, err := newItems(top)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		fmt.Println("nothing new to track")
		return nil
	}
	fmt.Println("This starts tracking:")
	var paths []string
	secrets := false
	for _, it := range items {
		line := "  " + it.path
		if it.dir {
			line += "/  " + dim + "(" + plural(it.files, "file") + ")" + reset
		}
		if it.secret != "" {
			line += "  " + red + it.secret + " looks like a secret" + reset
			secrets = true
		}
		fmt.Println(line)
		paths = append(paths, it.path)
	}
	fmt.Printf("%sTo stop one being offered: mitt untrack it, or put it in .gitignore.%s\n", dim, reset)
	if secrets {
		fmt.Printf("%sKeep secrets out of the repo: put them in .gitignore, then run this again.%s\n", yellow, reset)
	}
	if !confirm("Track them?") {
		fmt.Println("cancelled")
		return nil
	}
	return applyTracking(top, paths, true)
}

// newItems lists what's new and untracked, highest folder first.
func newItems(top string) ([]newItem, error) {
	st, err := loadTrack()
	if err != nil {
		return nil, err
	}
	// Files git doesn't have, minus .gitignore and your personal ignore file
	// (e.g. .DS_Store), but not mitt's own rules: those hide what's untracked.
	args := []string{"ls-files", "--others", "--exclude-per-directory=.gitignore", "-z"}
	if global := globalIgnoreFile(); global != "" {
		args = append(args, "--exclude-from="+global)
	}
	out, err := gitRaw(top, args...)
	if err != nil {
		return nil, err
	}
	var items []newItem
	index := map[string]int{}
	for _, f := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		if f == "" || st.tracked(f) || st.untrackedOnPurpose(f) {
			continue
		}
		// The highest folder (or the file) that nothing tracks.
		parts := strings.Split(f, "/")
		p := ""
		for i := range parts {
			p = path.Join(parts[:i+1]...)
			if !st.tracked(p) {
				break
			}
		}
		i, ok := index[p]
		if !ok {
			i = len(items)
			index[p] = i
			items = append(items, newItem{path: p, dir: p != f})
		}
		items[i].files++
		if items[i].secret == "" && looksSecret(path.Base(f)) {
			items[i].secret = path.Base(f)
			if items[i].dir {
				items[i].secret = strings.TrimPrefix(f, p+"/")
			}
		}
	}
	slices.SortFunc(items, func(a, b newItem) int { return strings.Compare(a.path, b.path) })
	return items, nil
}

// globalIgnoreFile is git's personal ignore file, if there is one.
func globalIgnoreFile() string {
	p, _ := gitOutput(".", "config", "--path", "core.excludesFile")
	if p == "" {
		dir := os.Getenv("XDG_CONFIG_HOME")
		if dir == "" {
			home, _ := os.UserHomeDir()
			dir = filepath.Join(home, ".config")
		}
		p = filepath.Join(dir, "git", "ignore")
	}
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

// looksSecret flags file names that usually hold keys or passwords.
func looksSecret(name string) bool {
	switch {
	case name == ".env" || strings.HasPrefix(name, ".env.") && !strings.HasSuffix(name, ".example") && !strings.HasSuffix(name, ".sample"),
		name == "id_rsa" || name == "id_ed25519" || name == "id_ecdsa",
		name == ".netrc" || name == ".pgpass" || name == "credentials.json":
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".kdbx"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}
