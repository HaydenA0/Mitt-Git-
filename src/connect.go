package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// cmdConnect implements `mitt connect [repo link]`: with a link, connect the
// repo to it (or change the link); without one, show where it's connected.
func cmdConnect(args []string) error {
	if err := requireRepo(); err != nil {
		return err
	}
	switch len(args) {
	case 0:
		return showConnection()
	case 1:
		_, err := connect(args[0])
		return err
	default:
		return errors.New("usage: mitt connect [repo link]")
	}
}

func showConnection() error {
	out, err := gitOutput(".", "remote")
	if err != nil {
		return err
	}
	remotes := strings.Fields(out)
	if len(remotes) == 0 {
		fmt.Println("not connected " + dim + "(mitt connect <repo link>, e.g. git@github.com:you/project.git)" + reset)
		return nil
	}
	for _, r := range remotes {
		url, err := gitOutput(".", "remote", "get-url", r)
		if err != nil {
			return err
		}
		if len(remotes) == 1 {
			fmt.Printf("connected to %s\n", url)
		} else {
			fmt.Printf("%s: %s\n", r, url)
		}
	}
	return nil
}

// connect checks that url is a reachable git repo, then saves it as the
// repo's remote (origin, or the only existing remote), replacing any old
// link. Nothing is saved if the check fails. It returns the remote's name.
func connect(url string) (string, error) {
	url = strings.TrimSpace(url)
	if url == "" {
		return "", errors.New("empty repo link")
	}

	fmt.Printf("%schecking %s…%s\n", dim, url, reset)
	var stderr bytes.Buffer
	c := exec.Command("git", "ls-remote", "--heads", url)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, io.Discard, &stderr
	if err := c.Run(); err != nil {
		fmt.Fprint(os.Stderr, stderr.String())
		return "", fmt.Errorf("couldn't reach %s (check the link and your access), nothing saved", url)
	}

	out, err := gitOutput(".", "remote")
	if err != nil {
		return "", err
	}
	remotes := strings.Fields(out)
	name := "origin"
	if !slices.Contains(remotes, "origin") && len(remotes) == 1 {
		name = remotes[0]
	}

	if slices.Contains(remotes, name) {
		old, err := gitOutput(".", "remote", "get-url", name)
		if err != nil {
			return "", err
		}
		if old == url {
			fmt.Printf("already connected to %s\n", url)
			return name, nil
		}
		if err := git(".", "remote", "set-url", name, url); err != nil {
			return "", err
		}
		fmt.Printf("connected to %s %s(was %s)%s\n", url, dim, old, reset)
		return name, nil
	}
	if err := git(".", "remote", "add", name, url); err != nil {
		return "", err
	}
	fmt.Printf("connected to %s\n", url)
	return name, nil
}
