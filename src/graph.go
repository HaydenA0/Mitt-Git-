package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// graphLimit caps how many commits the history view loads.
const graphLimit = 2000

// graphCommit is one commit in the history graph.
type graphCommit struct {
	Hash, Short, Subject, Author, Age string
	Parents                           []string
	Branches                          []string // local branches pointing here
	BranchColors                      []int    // colour of each of Branches
	IsHead                            bool
}

// graphCell is one character of the graph drawing. Color is the colour of
// the branch its lane belongs to (-1 for commits no branch owns).
type graphCell struct {
	Ch    rune
	Lane  int
	Color int
}

// graphRow is a line of the graph: a commit, or a connector line drawn
// between commits where branches fork or join. A connector where branches
// join their starting commit lists those branches in Starts.
type graphRow struct {
	Cells       []graphCell
	Commit      *graphCommit // nil for connector lines
	Starts      []string
	StartColors []int
}

// loadGraph reads every local branch's history (plus HEAD) and lays it out,
// newest first.
func loadGraph() ([]graphRow, error) {
	return loadGraphN(graphLimit)
}

// loadGraphN is loadGraph for the newest limit commits (0: all of them).
func loadGraphN(limit int) ([]graphRow, error) {
	args := []string{"log", "--branches", "HEAD", "--topo-order",
		"--decorate-refs=refs/heads", "--decorate-refs=HEAD",
		"--format=%H%x1f%h%x1f%P%x1f%s%x1f%an%x1f%ar%x1f%D%x1e"}
	if limit > 0 {
		args = append(args, fmt.Sprintf("-n%d", limit))
	}
	out, err := gitRaw(".", args...)
	if err != nil {
		return nil, err
	}
	var commits []*graphCommit
	for _, rec := range strings.Split(out, "\x1e") {
		f := strings.Split(strings.TrimLeft(rec, "\n"), "\x1f")
		if len(f) != 7 {
			continue
		}
		c := &graphCommit{Hash: f[0], Short: f[1], Parents: strings.Fields(f[2]),
			Subject: f[3], Author: f[4], Age: f[5]}
		for _, ref := range strings.Split(f[6], ", ") {
			switch {
			case ref == "":
			case ref == "HEAD":
				c.IsHead = true
			case strings.HasPrefix(ref, "HEAD -> "):
				c.IsHead = true
				c.Branches = append([]string{strings.TrimPrefix(ref, "HEAD -> ")}, c.Branches...)
			default:
				c.Branches = append(c.Branches, ref)
			}
		}
		commits = append(commits, c)
	}
	if len(commits) == 0 {
		return nil, errors.New("no commits yet")
	}
	main, owners, depth, err := branchOwners()
	if err != nil {
		return nil, err
	}
	return layoutGraph(commits, owners, main, depth), nil
}

// branchOwners decides which branch each commit belongs to, so every branch
// gets its own lane even when the branch it came from hasn't moved since.
// The main branch (main, master, or else the current one) owns its whole
// first-parent line; every other branch owns the commits on its line that no
// earlier branch owns. Branches built on other branches are handled by going
// from shortest to longest history. depth says how far each branch is from
// main (main 0, a branch off main 1, a branch off that 2, ...), which decides
// how far right its lane goes.
func branchOwners() (main string, owners map[string]string, depth map[string]int, err error) {
	out, err := gitOutput(".", "for-each-ref", "--format=%(refname:short)", "refs/heads")
	if err != nil {
		return "", nil, nil, err
	}
	branches := strings.Fields(out)
	for _, name := range []string{"main", "master"} {
		if slices.Contains(branches, name) {
			main = name
			break
		}
	}
	if main == "" {
		main, _ = gitOutput(".", "branch", "--show-current")
	}

	size := map[string]int{}
	for _, b := range branches {
		n, _ := gitOutput(".", "rev-list", "--count", "--first-parent", b)
		size[b], _ = strconv.Atoi(n)
	}
	sort.SliceStable(branches, func(i, j int) bool {
		if (branches[i] == main) != (branches[j] == main) {
			return branches[i] == main
		}
		return size[branches[i]] < size[branches[j]]
	})

	owners = map[string]string{}
	base := map[string]string{} // the branch each branch started from
	for _, b := range branches {
		line, err := gitOutput(".", "rev-list", "--first-parent", fmt.Sprintf("-n%d", graphLimit), b)
		if err != nil {
			return "", nil, nil, err
		}
		for _, h := range strings.Fields(line) {
			if o, taken := owners[h]; taken {
				base[b] = o
				break
			}
			owners[h] = b
		}
	}

	depth = map[string]int{}
	var depthOf func(b string, hops int) int
	depthOf = func(b string, hops int) int {
		if b == main || hops > len(branches) {
			return 0
		}
		if d, ok := depth[b]; ok {
			return d
		}
		d := 1
		if parent, ok := base[b]; ok {
			d = depthOf(parent, hops+1) + 1
		}
		depth[b] = d
		return d
	}
	for _, b := range branches {
		depthOf(b, 0)
	}
	return main, owners, depth, nil
}

// Directions a box-drawing cell connects to.
const (
	up = 1 << iota
	down
	left
	right
)

var boxChars = map[int]rune{
	up | down: '│', left | right: '─',
	up | down | right: '├', up | down | left: '┤', up | down | left | right: '┼',
	up | left: '╯', up | right: '╰', down | left: '╮', down | right: '╭',
	up | left | right: '┴', down | left | right: '┬',
}

// layoutGraph assigns each commit a lane (column). A lane belongs to one
// branch (see branchOwners) and waits for the next commit down that branch;
// where a branch started from another branch's commit, its lane joins that
// branch's lane, and a merge's other parents fork out new lanes. The main
// branch always gets the leftmost lane. Each lane is two characters wide.
func layoutGraph(commits []*graphCommit, owners map[string]string, main string, depth map[string]int) []graphRow {
	g := lanes{main: main, depth: depth, colors: map[string]int{}}
	if main != "" {
		g.colors[main] = 0
	}
	var rows []graphRow

	for _, c := range commits {
		owner := owners[c.Hash]
		var waiting []int
		col := -1
		for i, h := range g.want {
			if h == c.Hash {
				waiting = append(waiting, i)
				if col < 0 && g.owner[i] == owner {
					col = i
				}
			}
		}
		fresh := col < 0
		if fresh {
			col = g.free(owner)
			g.want[col], g.owner[col] = c.Hash, owner
		}

		// Branches that started from this commit join into its lane.
		var joins []int
		for _, j := range waiting {
			if j != col {
				joins = append(joins, j)
			}
		}
		if len(joins) > 0 {
			link := graphRow{Cells: g.paint(drawLinks(g.want, col, joins, nil, fresh))}
			for _, j := range joins {
				if b := g.owner[j]; b != "" && !slices.Contains(link.Starts, b) {
					link.Starts = append(link.Starts, b)
					link.StartColors = append(link.StartColors, g.color(b))
				}
				g.want[j] = ""
			}
			rows = append(rows, link)
			g.trim()
		}

		node := graphRow{Commit: c, Cells: g.paint(drawLanes(g.want))}
		node.Cells[2*col].Ch = '●'
		if c.IsHead {
			node.Cells[2*col].Ch = '◉'
		}
		for _, b := range c.Branches {
			c.BranchColors = append(c.BranchColors, g.color(b))
		}
		rows = append(rows, node)

		// Continue with the parents; a merge's other parents fork out.
		g.want[col] = ""
		if len(c.Parents) > 0 {
			g.want[col] = c.Parents[0]
		}
		var forks []int
		forkIsNew := map[int]bool{}
		for i, p := range c.Parents {
			if i == 0 {
				continue
			}
			k := indexOf(g.want, p)
			if k < 0 {
				k = g.free(owners[p])
				g.want[k], g.owner[k] = p, owners[p]
				forkIsNew[k] = true
			}
			forks = append(forks, k)
		}
		if len(forks) > 0 {
			rows = append(rows, graphRow{Cells: g.paint(drawLinks(g.want, col, forks, forkIsNew, false))})
		}
		g.trim()
	}
	return rows
}

// lanes tracks, for each column, the commit it waits for ("" = free) and the
// branch it belongs to. Column 0 is kept for the main branch.
type lanes struct {
	want, owner []string
	main        string
	depth       map[string]int // preferred column of each branch
	colors      map[string]int // colour of each branch, main first
}

// color returns branch's colour, giving it the next one the first time.
// Commits owned by no branch get -1.
func (g *lanes) color(branch string) int {
	if branch == "" {
		return -1
	}
	c, ok := g.colors[branch]
	if !ok {
		c = len(g.colors)
		if _, hasMain := g.colors[g.main]; !hasMain && g.main != "" {
			c++ // keep colour 0 for main
		}
		g.colors[branch] = c
	}
	return c
}

// paint colours each cell with the colour of the branch its lane belongs to.
func (g *lanes) paint(cells []graphCell) []graphCell {
	for i := range cells {
		cells[i].Color = -1
		if l := cells[i].Lane; l < len(g.owner) {
			cells[i].Color = g.color(g.owner[l])
		}
	}
	return cells
}

// free returns a free column for a lane of branch owner, adding one if needed.
func (g *lanes) free(owner string) int {
	if len(g.want) == 0 {
		g.want, g.owner = []string{""}, []string{""}
	}
	if g.main != "" && owner == g.main && g.want[0] == "" {
		return 0
	}
	// Branches go right of the branch they started from: no further left
	// than their depth, and never in main's column.
	start := max(g.depth[owner], 1)
	if g.main == "" {
		start = g.depth[owner]
	}
	for len(g.want) <= start {
		g.want, g.owner = append(g.want, ""), append(g.owner, "")
	}
	for i := start; i < len(g.want); i++ {
		if g.want[i] == "" {
			return i
		}
	}
	g.want, g.owner = append(g.want, ""), append(g.owner, "")
	return len(g.want) - 1
}

// trim drops free lanes at the right edge.
func (g *lanes) trim() {
	for len(g.want) > 0 && g.want[len(g.want)-1] == "" {
		g.want, g.owner = g.want[:len(g.want)-1], g.owner[:len(g.owner)-1]
	}
}

// drawLanes draws a vertical line for every lane in use.
func drawLanes(lanes []string) []graphCell {
	cells := make([]graphCell, 2*len(lanes))
	for i := range cells {
		cells[i] = graphCell{Ch: ' ', Lane: i / 2}
	}
	for i, h := range lanes {
		if h != "" {
			cells[2*i].Ch = '│'
		}
	}
	return cells
}

// drawLinks draws a connector line from lane col to each target lane. With
// forkIsNew nil the targets join col from above (branches meeting at a
// commit); otherwise col forks out to them below (a merge's other parents),
// starting new lanes where forkIsNew is true. colFresh means col's lane
// starts here, so nothing comes into it from above.
func drawLinks(lanes []string, col int, targets []int, forkIsNew map[int]bool, colFresh bool) []graphCell {
	masks := make([]int, 2*len(lanes))
	for i, h := range lanes {
		if h != "" || i == col {
			masks[2*i] = up | down
		}
	}
	if colFresh {
		masks[2*col] = down
	}
	laneOf := make([]int, len(masks))
	for i := range laneOf {
		laneOf[i] = i / 2
	}
	for _, t := range targets {
		lo, hi := 2*min(col, t), 2*max(col, t)
		for x := lo + 1; x < hi; x++ {
			masks[x] |= left | right
			laneOf[x] = t
		}
		toward, back := right, left
		if t < col {
			toward, back = left, right
		}
		masks[2*col] |= toward
		switch {
		case forkIsNew == nil: // joining from above: the target lane ends here
			masks[2*t] = up | back
		case forkIsNew[t]: // new lane starting here, going down
			masks[2*t] = down | back
		default: // joining an existing lane that continues down
			masks[2*t] |= back
		}
	}
	cells := make([]graphCell, len(masks))
	for i, m := range masks {
		ch, ok := boxChars[m]
		if !ok {
			ch = ' '
		}
		cells[i] = graphCell{Ch: ch, Lane: laneOf[i]}
	}
	return cells
}

func indexOf(xs []string, s string) int {
	for i, x := range xs {
		if x == s {
			return i
		}
	}
	return -1
}

// cmdLog implements `mitt log [n]`: the history graph as plain text on
// stdout, for less, grep and friends (mitt tree is the interactive view).
// Each commit is one line: graph, short hash, branches, message, then age and
// author. Colours only when stdout is a terminal.
func cmdLog(args []string) error {
	limit := 0
	if len(args) > 1 {
		return errors.New("usage: mitt log [number of commits]")
	}
	if len(args) == 1 {
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 1 {
			return errors.New("usage: mitt log [number of commits]")
		}
		limit = n
	}
	if err := requireRepo(); err != nil {
		return err
	}
	rows, err := loadGraphN(limit)
	if err != nil {
		return err
	}
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	for _, r := range rows {
		fmt.Fprintln(out, logLine(r))
	}
	return nil
}

// logLine is one row of mitt log.
func logLine(r graphRow) string {
	lane := func(color int, text string) string {
		switch {
		case reset == "":
			return text
		case color < 0:
			return dim + text + reset
		}
		return "\033[3" + laneColors[color%len(laneColors)] + "m" + text + reset
	}
	cells := r.Cells
	for len(cells) > 0 && cells[len(cells)-1].Ch == ' ' {
		cells = cells[:len(cells)-1]
	}
	var b strings.Builder
	for _, c := range cells {
		b.WriteString(lane(c.Color, string(c.Ch)))
	}
	line := b.String()
	if r.Commit == nil {
		if len(r.Starts) > 0 {
			var names []string
			for i, name := range r.Starts {
				names = append(names, lane(r.StartColors[i], name))
			}
			line += "  " + strings.Join(names, ", ") + dim + " started here" + reset
		}
		return line
	}
	c := r.Commit
	line += "  " + yellow + c.Short + reset + " "
	for i, name := range c.Branches {
		line += bold + lane(c.BranchColors[i], "["+name+"]") + " "
	}
	return line + c.Subject + dim + " (" + c.Age + ", " + c.Author + ")" + reset
}
