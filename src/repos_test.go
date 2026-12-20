package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepoLabels(t *testing.T) {
	got := repoLabels([]string{"/h/work/api", "/h/home/api", "/h/blog", "/x/a/same/api"})
	want := "api (work), api (home), blog, api (same)"
	if strings.Join(got, ", ") != want {
		t.Errorf("labels = %s, want %s", strings.Join(got, ", "), want)
	}
	// Same parent name: go one folder further up.
	got = repoLabels([]string{"/one/src/api", "/two/src/api"})
	if strings.Join(got, ", ") != "api (one/src), api (two/src)" {
		t.Errorf("labels = %v", got)
	}
}

func TestRememberRepos(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	onlyRepo(t) // a repo with uncommitted changes
	here, _ := os.Getwd()
	here, _ = filepath.EvalSymlinks(here)

	rememberRepo(".")
	os.Chdir("src") // from a subfolder, it's the same repo
	rememberRepo(".")
	os.Chdir(here)
	repos := loadRepos()
	if len(repos) != 1 || repos[0].path != here || repos[0].first == "" {
		t.Fatalf("repos = %+v, want just %s with its first commit", repos, here)
	}

	out, _ := output(t, func() error { return cmdRepos(nil) })
	if !strings.Contains(out, filepath.Base(here)) || !strings.Contains(out, "main") || !strings.Contains(out, "uncommitted change") {
		t.Errorf("mitt repos:\n%s", out)
	}
	if strings.Contains(out, here) {
		t.Errorf("without -paths, no paths:\n%s", out)
	}
	if out, _ := output(t, func() error { return cmdRepos([]string{"-paths"}) }); !strings.Contains(out, homePath(here)) {
		t.Errorf("-paths should show where it is:\n%s", out)
	}

	// Moved: the old path goes, the new one takes its place.
	moved := here + "-moved"
	os.Chdir("/")
	if err := os.Rename(here, moved); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(moved) })
	os.Chdir(moved)
	rememberRepo(".")
	if repos := loadRepos(); len(repos) != 1 || repos[0].path != moved {
		t.Errorf("after a move, want only %s, got %+v", moved, repos)
	}

	// Deleted: dropped from the list.
	saveRepos(append(loadRepos(), knownRepo{path: "/nowhere/gone", used: 1}))
	if live := liveRepos(); len(live) != 1 {
		t.Errorf("a deleted repo should be dropped, got %+v", live)
	}

	if err := cmdRepos([]string{"-forget", filepath.Base(moved)}); err != nil {
		t.Fatal(err)
	}
	if len(loadRepos()) != 0 {
		t.Error("-forget should take it off the list")
	}
	if err := cmdRepos([]string{"-forget", "nope"}); err == nil {
		t.Error("forgetting an unknown repo should say so")
	}
}
