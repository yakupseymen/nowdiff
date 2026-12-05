package plain

import (
	"fmt"
	"sort"
	"strings"

	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/sanitize"
)

type Node struct {
	Name     string
	Path     string
	Dir      bool
	Count    int
	Change   *core.Change
	Children map[string]*Node
}

func BuildTree(changes []core.Change) *Node {
	return BuildTreeAll(changes, nil)
}

// BuildTreeAll also includes unchanged paths, which lets --all list the whole
// project while still marking the files that changed.
func BuildTreeAll(changes []core.Change, paths []string) *Node {
	root := &Node{Name: "", Dir: true, Children: make(map[string]*Node)}
	byPath := make(map[string]*core.Change, len(changes))
	for i := range changes {
		c := changes[i]
		cp := c
		byPath[c.Path] = &cp
		addPath(root, c.Path, &cp)
	}
	for _, p := range paths {
		if _, ok := byPath[p]; ok {
			continue
		}
		addPath(root, p, nil)
	}
	computeCounts(root)
	return root
}

func addPath(root *Node, p string, change *core.Change) {
	parts := strings.Split(p, "/")
	cur := root
	for j, part := range parts {
		if part == "" {
			continue
		}
		child, ok := cur.Children[part]
		if !ok {
			child = &Node{
				Name:     part,
				Path:     strings.Join(parts[:j+1], "/"),
				Dir:      j < len(parts)-1,
				Children: make(map[string]*Node),
			}
			cur.Children[part] = child
		}
		if j == len(parts)-1 {
			child.Dir = false
			child.Change = change
		}
		cur = child
	}
}

func computeCounts(n *Node) int {
	if !n.Dir {
		if n.Change != nil {
			return 1
		}
		return 0
	}
	total := 0
	for _, c := range n.Children {
		total += computeCounts(c)
	}
	n.Count = total
	return total
}

func RenderTree(root *Node, color bool) []string {
	var out []string
	keys := sortedKeys(root.Children)
	for i, k := range keys {
		renderNode(root.Children[k], "", i == len(keys)-1, color, &out)
	}
	return out
}

func sortedKeys(m map[string]*Node) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := m[keys[i]], m[keys[j]]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return keys[i] < keys[j]
	})
	return keys
}

func renderNode(n *Node, prefix string, last, color bool, out *[]string) {
	branch := "├── "
	nextPrefix := prefix + "│   "
	if last {
		branch = "└── "
		nextPrefix = prefix + "    "
	}
	if n.Dir {
		name := sanitize.Text(n.Name) + "/"
		count := ""
		if n.Count > 0 {
			count = fmt.Sprintf(" (%d)", n.Count)
		}
		line := prefix + branch + style(color, "1;34", name) + style(color, "2", count)
		*out = append(*out, line)
		keys := sortedKeys(n.Children)
		for i, k := range keys {
			renderNode(n.Children[k], nextPrefix, i == len(keys)-1, color, out)
		}
		return
	}
	if n.Change == nil {
		*out = append(*out, prefix+branch+style(color, "2", sanitize.Text(n.Name)))
		return
	}
	c := n.Change
	status := style(color, "1;"+statusCode(c.Status), string(c.Status))
	name := sanitize.Text(n.Name)
	extra := ""
	if c.Status == core.StatusRenamed && c.OldPath != "" {
		extra = style(color, "2", " (from "+sanitize.Text(c.OldPath)+")")
	}
	stats := ""
	if c.Binary {
		stats = style(color, "2", "  bin")
	} else if c.StatsKnown {
		stats = "  " + style(color, "32", fmt.Sprintf("+%d", c.Added)) + " " + style(color, "31", fmt.Sprintf("-%d", c.Deleted))
	}
	line := prefix + branch + status + " " + name + extra + stats
	*out = append(*out, line)
}

func style(color bool, code, s string) string {
	if !color || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func statusCode(s core.Status) string {
	switch s {
	case core.StatusAdded:
		return "32"
	case core.StatusDeleted:
		return "31"
	case core.StatusRenamed:
		return "34"
	default:
		return "33"
	}
}
