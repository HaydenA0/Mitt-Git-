package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// git runs a git command in dir, streaming its output to the terminal.
func git(dir string, args ...string) error {
	c := exec.Command("git", args...)
	c.Dir = dir
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("git %s failed", args[0])
	}
	return nil
}

// gitOutput runs a git command in dir and returns its trimmed stdout.
func gitOutput(dir string, args ...string) (string, error) {
	out, err := gitRaw(dir, args...)
	return strings.TrimSpace(out), err
}

// gitRaw runs a git command in dir and returns its stdout untouched.
func gitRaw(dir string, args ...string) (string, error) {
	c := exec.Command("git", args...)
	c.Dir = dir
	c.Stderr = os.Stderr
	out, err := c.Output()
	if err != nil {
		return "", fmt.Errorf("git %s failed", args[0])
	}
	return string(out), nil
}

// gitInput runs a git command in dir with input on stdin and extra
// environment variables, showing only its errors.
func gitInput(dir, input string, env []string, args ...string) error {
	c := exec.Command("git", args...)
	c.Dir = dir
	c.Env = append(os.Environ(), env...)
	c.Stdin = strings.NewReader(input)
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("git %s failed", args[0])
	}
	return nil
}

// gitOK reports whether a git command succeeds, discarding all output.
func gitOK(dir string, args ...string) bool {
	c := exec.Command("git", args...)
	c.Dir = dir
	return c.Run() == nil
}

// stdin is shared by every prompt so buffered input isn't lost between them.
var stdin = bufio.NewReader(os.Stdin)

// readLine reads one line of input, without the trailing newline.
func readLine() (string, error) {
	line, err := stdin.ReadString('\n')
	return strings.TrimRight(line, "\r\n"), err
}

// confirm asks a yes/no question; anything but y/yes (including Enter) is no.
func confirm(question string) bool {
	fmt.Print(question + " [y/N] ")
	answer, _ := readLine()
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

// minGit is the oldest git mitt works with: merges need
// `git merge-tree --write-tree --merge-base`, added in git 2.40.
const minGitMajor, minGitMinor = 2, 40

// requireGit fails with a clear message when git is missing or too old.
// (macOS ships git 2.39 with its developer tools, for example.)
func requireGit() error {
	out, err := exec.Command("git", "--version").Output()
	if err != nil {
		return errors.New("git isn't installed (git 2.40 or newer is needed)")
	}
	// "git version 2.39.5 (Apple Git-154)" -> 2, 39
	fields := strings.Fields(string(out))
	if len(fields) < 3 {
		return nil
	}
	var major, minor int
	if _, err := fmt.Sscanf(fields[2], "%d.%d", &major, &minor); err != nil {
		return nil // unusual version string: let git itself complain if needed
	}
	if major < minGitMajor || (major == minGitMajor && minor < minGitMinor) {
		hint := ""
		if runtime.GOOS == "darwin" {
			hint = " On macOS: brew install git (Apple's git is too old), then open a new terminal."
		}
		return fmt.Errorf("git %d.%d or newer is needed, but `git` is %d.%d.%s", minGitMajor, minGitMinor, major, minor, hint)
	}
	return nil
}

// requireRepo fails with a friendly message outside a git repository.
func requireRepo() error {
	if !gitOK(".", "rev-parse", "--git-dir") {
		return errors.New("not a git repository (run mitt init or mitt clone)")
	}
	return nil
}

// repoCwd returns the current directory relative to the repo root ("." at the root).
func repoCwd() (string, error) {
	prefix, err := gitOutput(".", "rev-parse", "--show-prefix")
	if err != nil || prefix == "" {
		return ".", err
	}
	return strings.TrimSuffix(prefix, "/"), nil
}

// ensureMittDir creates mitt's state directory (.git/.mitt) for the repo at dir.
func ensureMittDir(dir string) error {
	gitDir, err := gitOutput(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	return os.MkdirAll(filepath.Join(gitDir, ".mitt"), 0o755)
}
