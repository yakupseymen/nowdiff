package tui

import (
	"sort"
	"strings"
	"time"

	"github.com/yakupseymen/nowdiff/internal/core"
)

type treeNode struct {
	name     string
	path     string
	dir      bool
	change   *core.Change
	children map[string]*treeNode
	count    int       // changed files in this subtree
	recent   time.Time // most recent change in this subtree
}

func buildTree(changes []core.Change, allPaths []string, all bool) *treeNode {
	root := &treeNode{dir: true, path: "", children: make(map[string]*treeNode)}
	byPath := make(map[string]*core.Change, len(changes))
	for i := range changes {
		c := changes[i]
		byPath[c.Path] = &c
		addNode(root, c.Path, byPath[c.Path])
	}
	if all {
		for _, p := range allPaths {
			addNode(root, p, byPath[p])
		}
	}
	computeNode(root)
	return root
}

func addNode(root *treeNode, p string, change *core.Change) {
	parts := strings.Split(p, "/")
	cur := root
	for i, part := range parts {
		if part == "" {
			continue
		}
		child, ok := cur.children[part]
		if !ok {
			child = &treeNode{
				name:     part,
				path:     strings.Join(parts[:i+1], "/"),
				dir:      i < len(parts)-1,
				children: make(map[string]*treeNode),
			}
			cur.children[part] = child
		}
		if i == len(parts)-1 {
			child.dir = false
			child.change = change
		}
		cur = child
	}
}

func computeNode(n *treeNode) {
	if !n.dir {
		if n.change != nil {
			n.count = 1
			n.recent = n.change.LastChanged
		}
		return
	}
	total := 0
	var recent time.Time
	for _, c := range n.children {
		computeNode(c)
		total += c.count
		if c.recent.After(recent) {
			recent = c.recent
		}
	}
	n.count = total
	n.recent = recent
}

// row is one visible line in the file tree.
type row struct {
	path   string
	name   string
	depth  int
	dir    bool
	change *core.Change
	count  int
	recent time.Time
}

func flattenTree(root *treeNode, collapsed map[string]bool, filter string, sortMode int) []row {
	var out []row
	visible := make(map[string]bool)
	var walkVisible func(n *treeNode) bool
	walkVisible = func(n *treeNode) bool {
		if !n.dir {
			ok := matchesFilter(n.path, filter)
			visible[n.path] = ok
			return ok
		}
		any := false
		for _, c := range n.children {
			if walkVisible(c) {
				any = true
			}
		}
		visible[n.path] = any
		return any
	}
	walkVisible(root)

	var walk func(n *treeNode, depth int)
	walk = func(n *treeNode, depth int) {
		keys := sortedChildren(n, sortMode)
		for _, k := range keys {
			c := n.children[k]
			if filter != "" && !visible[c.path] {
				continue
			}
			out = append(out, row{
				path:   c.path,
				name:   c.name,
				depth:  depth,
				dir:    c.dir,
				change: c.change,
				count:  c.count,
				recent: c.recent,
			})
			if c.dir && !collapsed[c.path] {
				walk(c, depth+1)
			}
		}
	}
	walk(root, 0)
	return out
}

func sortedChildren(n *treeNode, sortMode int) []string {
	keys := make([]string, 0, len(n.children))
	for k := range n.children {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := n.children[keys[i]], n.children[keys[j]]
		if a.dir != b.dir {
			return a.dir
		}
		if sortMode == 1 && !a.dir && !b.dir {
			ra, rb := statusRank(a.change), statusRank(b.change)
			if ra != rb {
				return ra < rb
			}
		}
		if sortMode == 2 && !a.dir && !b.dir {
			ta, tb := recentOf(a), recentOf(b)
			if !ta.Equal(tb) {
				return ta.After(tb)
			}
		}
		return a.name < b.name
	})
	return keys
}

func statusRank(c *core.Change) int {
	if c == nil {
		return 9
	}
	switch c.Status {
	case core.StatusModified:
		return 0
	case core.StatusAdded:
		return 1
	case core.StatusDeleted:
		return 2
	case core.StatusRenamed:
		return 3
	default:
		return 8
	}
}

func recentOf(n *treeNode) time.Time {
	if n.change != nil {
		return n.change.LastChanged
	}
	return n.recent
}

func matchesFilter(path, filter string) bool {
	if filter == "" {
		return true
	}
	return strings.Contains(strings.ToLower(path), strings.ToLower(filter))
}
