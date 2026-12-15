package main

import (
	"os"
	"strings"
	"testing"
)

func TestTrackNew(t *testing.T) {
	onlyRepo(t) // tracks a.txt, gone.txt and src; notes.txt is new
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	os.MkdirAll("build", 0o755)
	os.MkdirAll("docs/img", 0o755)
	write(t, "build/out", "x\n")
	write(t, "docs/a.md", "a\n")
	write(t, "docs/img/b.png", "b\n")
	write(t, ".env", "SECRET=1\n")
	write(t, "debug.log", "l\n")
	write(t, ".gitignore", "*.log\n")
	write(t, "src/new.go", "n\n") // inside src: already tracked
	if err := changeTracking([]string{"build"}, false); err != nil {
		t.Fatal(err)
	}

	items, err := newItems(gitT(t, "rev-parse", "--show-toplevel"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range items {
		s := it.path
		if it.dir {
			s += "/" + strings.Repeat("+", it.files)
		}
		if it.secret != "" {
			s += " !" + it.secret
		}
		got = append(got, s)
	}
	if want := ".env !.env, .gitignore, docs/++, notes.txt"; strings.Join(got, ", ") != want {
		t.Errorf("new items = %s\nwant %s (not build: untracked on purpose; not debug.log: .gitignore'd; not src/new.go: tracked)",
			strings.Join(got, ", "), want)
	}

	answer("n")
	if err := trackNew(); err != nil {
		t.Fatal(err)
	}
	if st, _ := loadTrack(); st.tracked("notes.txt") {
		t.Fatal("answering no must change nothing")
	}

	// Leave .env out on purpose, then take the rest.
	if err := changeTracking([]string{".env"}, false); err != nil {
		t.Fatal(err)
	}
	answer("y")
	if err := trackNew(); err != nil {
		t.Fatal(err)
	}
	st, _ := loadTrack()
	for _, p := range []string{"notes.txt", "docs/img/b.png", ".gitignore"} {
		if !st.tracked(p) {
			t.Errorf("%s should be tracked now", p)
		}
	}
	for _, p := range []string{".env", "build/out"} {
		if st.tracked(p) {
			t.Errorf("%s was left out on purpose and must stay untracked", p)
		}
	}
	if items, _ := newItems(gitT(t, "rev-parse", "--show-toplevel")); len(items) != 0 {
		t.Errorf("nothing should be new any more, got %v", items)
	}
	if err := cmdTrack([]string{"-new", "docs"}); err == nil {
		t.Error("-new takes no paths")
	}
}
