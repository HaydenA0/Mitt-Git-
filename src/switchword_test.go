package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every command main dispatches is in commandNames, and nothing else: a
// missing one would let a branch shadow it in typo suggestions and nb's
// warning.
func TestCommandNamesMatchMain(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	body = body[strings.Index(body, "\tvar err error\n\tswitch cmd {"):]
	body = body[:strings.Index(body, "\tdefault:")]
	var found []string
	for _, c := range regexp.MustCompile(`(?m)^\tcase (.*):`).FindAllStringSubmatch(body, -1) {
		for _, q := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(c[1], -1) {
			found = append(found, q[1])
		}
	}
	slices.Sort(found)
	found = slices.Compact(found)
	want := slices.Sorted(slices.Values(commandNames))
	if strings.Join(found, " ") != strings.Join(want, " ") {
		t.Errorf("main dispatches:\n%v\ncommandNames has:\n%v", found, want)
	}
}

func TestSwitchByBranchName(t *testing.T) {
	conflictRepo(t) // on main, with a feature branch
	if err := cmdBranchOrUnknown("feature", nil); err != nil {
		t.Fatal(err)
	}
	if got := gitT(t, "branch", "--show-current"); got != "feature" {
		t.Errorf("mitt feature should switch to feature, on %s", got)
	}
	for word, want := range map[string]string{
		"featur": "no command or branch named featur (did you mean feature?)",
		"comit":  "(did you mean commit?)",
		"zzzz":   "no command or branch named zzzz: mitt help",
		"-x":     "no command or branch named -x",
	} {
		if err := cmdBranchOrUnknown(word, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("mitt %s: want %q, got %v", word, want, err)
		}
	}
	if got := gitT(t, "branch", "--show-current"); got != "feature" {
		t.Error("a typo must not switch anything")
	}

	out, _ := output(t, func() error { return cmdNewBranch([]string{"log"}) })
	if !strings.Contains(out, "log is also a mitt command") || !strings.Contains(out, "mitt sb log") {
		t.Errorf("nb log should warn:\n%s", out)
	}
}
