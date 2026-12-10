package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// When mitt dp, mitt cc or mitt merge -forcecopy rewrites a branch whose old
// commits are already on the remote, mitt notes it (.git/.mitt/rewritten/<branch>)
// so mitt update doesn't pull the old commits back in and mitt push points to
// mitt push -force. A forced push only ever removes commits the branch once
// contained (its history now or any earlier version in its reflog), so
// someone else's work on the remote is never overwritten.

func rewritePath(branch string) string {
	gitDir, _ := gitOutput(".", "rev-parse", "--absolute-git-dir")
	return filepath.Join(gitDir, ".mitt", "rewritten", strings.ReplaceAll(branch, "/", "%"))
}

// noteRewrite is called after branch was rewritten: if the remote has
// commits the branch no longer contains, remember where the remote was. An
// earlier note is kept, since that's what the remote held before any of
// the rewrites.
func noteRewrite(branch string) {
	tracking, _ := gitOutput(".", "for-each-ref", "--format=%(upstream)", "refs/heads/"+branch)
	if tracking == "" {
		return
	}
	tip, err := gitOutput(".", "rev-parse", "--verify", "--quiet", tracking)
	if err != nil || gitOK(".", "merge-base", "--is-ancestor", tip, "refs/heads/"+branch) {
		return
	}
	path := rewritePath(branch)
	if _, err := os.Stat(path); err == nil {
		return
	}
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(tip+"\n"), 0o644)
}

// rewriteLease returns the remote commit noted when branch was rewritten.
func rewriteLease(branch string) (string, bool) {
	data, err := os.ReadFile(rewritePath(branch))
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(data)), true
}

func clearRewrite(branch string) { os.Remove(rewritePath(branch)) }

// countWas formats a count for a sentence, e.g. "1 commit was", "3 commits were".
func countWas(n int, noun string) string {
	if n == 1 {
		return plural(n, noun) + " was"
	}
	return plural(n, noun) + " were"
}

// othersWork lists commits on the remote tip that branch has never
// contained (not in its history now, nor in any earlier version of it in its
// reflog) and whose changes it doesn't have either: someone else's work,
// which a forced push must never remove. Oldest first, as "hash subject".
func othersWork(branch, tip string) []string {
	ref := "refs/heads/" + branch
	versions, _ := gitOutput(".", "reflog", "show", "--format=%H", ref)
	input := "^" + ref + "\n"
	for _, h := range strings.Fields(versions) {
		input += "^" + h + "\n"
	}
	out, err := gitEnv(nil, input+tip+"\n", "rev-list", "--reverse", "--stdin")
	if err != nil || out == "" {
		return nil
	}
	// Commits whose changes the branch already has (e.g. cherry-picked).
	cherry, _ := gitOutput(".", "cherry", ref, tip)
	have := map[string]bool{}
	for _, l := range strings.Split(cherry, "\n") {
		if h, ok := strings.CutPrefix(l, "- "); ok {
			have[h] = true
		}
	}
	var missing []string
	for _, h := range strings.Fields(out) {
		if !have[h] {
			line, _ := gitOutput(".", "log", "-1", "--format=%h %s", h)
			missing = append(missing, line)
		}
	}
	return missing
}

// cherryPickHint is the command that brings missing commits onto a branch.
func cherryPickHint(missing []string) string {
	var hashes []string
	for _, m := range missing {
		hashes = append(hashes, strings.Fields(m)[0])
	}
	return "git cherry-pick " + strings.Join(hashes, " ")
}

// rewrittenUpdate handles mitt update for a branch rewritten here: instead of
// merging the remote's old commits back in, it explains what to do. It
// reports whether the branch was rewritten (and so has been handled).
func rewrittenUpdate(branch, upstream string) bool {
	if _, ok := rewriteLease(branch); !ok {
		return false
	}
	tip, err := gitOutput(".", "rev-parse", upstream)
	if err != nil {
		return false
	}
	if missing := othersWork(branch, tip); len(missing) > 0 {
		fmt.Printf("%s%s: %s pushed to %s that %s never had:%s\n", yellow, branch,
			countWas(len(missing), "commit"), upstream, branch, reset)
		for _, c := range missing {
			fmt.Println("  " + c)
		}
		fmt.Printf("Bring them onto %s with: %s, then mitt push -force.\n", branch, cherryPickHint(missing))
		return true
	}
	fmt.Printf("%s: you rewrote its history here, so %s's old commits aren't pulled back in: %ssg push -force%s replaces them there\n",
		branch, upstream, bold, reset)
	return true
}

// pushForce implements mitt push -force for one branch: replace the remote
// branch with the local one, but only if the remote is still where it was
// when the branch was rewritten (or holds nothing the branch lacks).
func pushForce(remote, branch string) error {
	tracking, _ := gitOutput(".", "for-each-ref", "--format=%(upstream)", "refs/heads/"+branch)
	remoteRef, _ := gitOutput(".", "config", "branch."+branch+".merge")
	if tracking == "" || remoteRef == "" {
		return pushBranch(remote, branch) // not on the remote yet: nothing to replace
	}
	// See where the remote really is now.
	git(".", "fetch", "--quiet", remote, remoteRef)
	tip, err := gitOutput(".", "rev-parse", "--verify", "--quiet", tracking)
	if err != nil {
		return pushBranch(remote, branch) // deleted on the remote
	}
	short, _ := gitOutput(".", "for-each-ref", "--format=%(upstream:short)", "refs/heads/"+branch)

	// Only commits this branch once had may be removed from the remote.
	if missing := othersWork(branch, tip); len(missing) > 0 {
		fmt.Printf("%s%s has %s that %s never had, so they're someone else's work:%s\n", red,
			short, plural(len(missing), "commit"), branch, reset)
		for _, c := range missing {
			fmt.Println("  " + c)
		}
		return fmt.Errorf("nothing replaced: bring them onto %s first (%s), then mitt push -force", branch, cherryPickHint(missing))
	}
	lease := tip // the push fails if the remote moves before it lands

	dropped, _ := gitOutput(".", "log", "--oneline", "refs/heads/"+branch+".."+tip)
	if dropped == "" {
		clearRewrite(branch)
		return pushBranch(remote, branch) // nothing would be replaced
	}
	gone := strings.Split(dropped, "\n")
	n, _ := gitOutput(".", "rev-list", "--count", tip+"..refs/heads/"+branch)
	added, _ := strconv.Atoi(n)
	fmt.Printf("%sThis replaces %s on %s: %s there will be replaced by your %s.%s\n", yellow, branch, remote,
		plural(len(gone), "commit"), plural(added, "commit"), reset)
	// Commits whose changes are already in the branch (e.g. cherry-picked)
	// leave the remote only in name.
	cherry, _ := gitOutput(".", "cherry", "refs/heads/"+branch, tip)
	kept := map[string]bool{}
	for _, l := range strings.Split(cherry, "\n") {
		if h, ok := strings.CutPrefix(l, "- "); ok {
			kept[h[:min(7, len(h))]] = true
		}
	}
	fmt.Println("Leaving the remote:")
	for i, c := range gone {
		if i == 10 {
			fmt.Printf("  %s… and %d more%s\n", dim, len(gone)-10, reset)
			break
		}
		if kept[strings.Fields(c)[0][:min(7, len(strings.Fields(c)[0]))]] {
			c += dim + "  (its changes are in yours)" + reset
		}
		fmt.Println("  " + c)
	}
	fmt.Printf("%sAnyone who already pulled them keeps the old commits.%s\n", dim, reset)
	if !confirm("Replace it?") {
		fmt.Println("cancelled, nothing pushed")
		return nil
	}

	var stderr bytes.Buffer
	c := exec.Command("git", "push", "--quiet", "--force-with-lease="+remoteRef+":"+lease,
		remote, "refs/heads/"+branch+":"+remoteRef)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, &stderr
	if err := c.Run(); err != nil {
		msg := stderr.String()
		if strings.Contains(msg, "stale info") || strings.Contains(msg, "[rejected]") {
			return fmt.Errorf("someone pushed to %s just now, so nothing was replaced: mitt update to see their commits", short)
		}
		fmt.Fprint(os.Stderr, msg)
		return fmt.Errorf("pushing %s failed", branch)
	}
	fmt.Fprint(os.Stderr, stderr.String())
	clearRewrite(branch)
	fmt.Printf("pushed %s → %s %s(history replaced: %d dropped, %d new)%s\n", branch, short, dim, len(gone), added, reset)
	return nil
}
