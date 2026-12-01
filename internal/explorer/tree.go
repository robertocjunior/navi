package explorer

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Node is a folder in the sidebar tree. Children are loaded lazily, only when
// the folder is expanded.
type Node struct {
	Name     string
	Path     string
	Depth    int
	Parent   *Node
	Children []*Node
	Loaded   bool
	Expanded bool
	Err      error
}

// Tree is the folder tree starting at the filesystem root.
type Tree struct {
	Root       *Node
	ShowHidden bool
}

// NewTree creates the tree rooted at root (e.g. "/").
func NewTree(root string) *Tree {
	root = filepath.Clean(root)
	return &Tree{Root: &Node{Name: root, Path: root}}
}

// rootOf returns the filesystem root of an absolute path.
func rootOf(p string) string {
	p = filepath.Clean(p)
	for {
		d := filepath.Dir(p)
		if d == p {
			return p
		}
		p = d
	}
}

// load reads the subfolders of n (including symlinks pointing to folders).
// Hidden ones are always loaded and filtered only when displayed. Existing
// nodes are reused (keeping their expanded state) on reload.
func (t *Tree) load(n *Node) {
	old := make(map[string]*Node, len(n.Children))
	for _, c := range n.Children {
		old[c.Name] = c
	}
	n.Loaded = true
	des, err := os.ReadDir(n.Path)
	n.Err = nil
	if err != nil && len(des) == 0 {
		n.Err = err
		n.Children = nil
		return
	}
	kids := make([]*Node, 0, len(des))
	for _, de := range des {
		isDir := de.IsDir()
		if de.Type()&os.ModeSymlink != 0 {
			fi, serr := os.Stat(filepath.Join(n.Path, de.Name()))
			isDir = serr == nil && fi.IsDir()
		}
		if !isDir {
			continue
		}
		if c, ok := old[de.Name()]; ok {
			kids = append(kids, c)
			continue
		}
		kids = append(kids, &Node{
			Name:   de.Name(),
			Path:   filepath.Join(n.Path, de.Name()),
			Depth:  n.Depth + 1,
			Parent: n,
		})
	}
	sort.SliceStable(kids, func(i, j int) bool {
		a, b := strings.ToLower(kids[i].Name), strings.ToLower(kids[j].Name)
		if a != b {
			return a < b
		}
		return kids[i].Name < kids[j].Name
	})
	n.Children = kids
}

// Expand loads (if needed) and opens n.
func (t *Tree) Expand(n *Node) {
	if !n.Loaded {
		t.load(n)
	}
	n.Expanded = true
}

// Toggle opens/closes n.
func (t *Tree) Toggle(n *Node) {
	if n.Expanded {
		n.Expanded = false
		return
	}
	t.Expand(n)
}

// Reload reloads the children of every folder already loaded.
func (t *Tree) Reload() {
	var walk func(n *Node)
	walk = func(n *Node) {
		if !n.Loaded {
			return
		}
		t.load(n)
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(t.Root)
}

// Reveal expands every ancestor of path and returns the node of path. If a
// folder on the path is missing from its parent's listing (e.g. a parent
// without read permission), the node is created anyway so the current path
// always shows.
func (t *Tree) Reveal(path string) *Node {
	path = filepath.Clean(path)
	n := t.Root
	rel, err := filepath.Rel(t.Root.Path, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return n
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		t.Expand(n)
		var next *Node
		for _, c := range n.Children {
			if c.Name == part {
				next = c
				break
			}
		}
		if next == nil {
			next = &Node{Name: part, Path: filepath.Join(n.Path, part), Depth: n.Depth + 1, Parent: n}
			n.Children = append(n.Children, next)
		}
		n = next
	}
	return n
}

// isAncestorOrSelf reports whether n is current or one of its ancestors.
func isAncestorOrSelf(n *Node, current string) bool {
	if n.Path == current {
		return true
	}
	rel, err := filepath.Rel(n.Path, current)
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..")
}

// Rows returns the visible nodes in order (expanded folders). Hidden folders
// only show with ShowHidden or when they are on the path of the current folder.
func (t *Tree) Rows(current string) []*Node {
	var out []*Node
	var walk func(n *Node)
	walk = func(n *Node) {
		out = append(out, n)
		if !n.Expanded {
			return
		}
		for _, c := range n.Children {
			if t.visible(c, current) {
				walk(c)
			}
		}
	}
	walk(t.Root)
	return out
}

func (t *Tree) visible(n *Node, current string) bool {
	return t.ShowHidden || !isHidden(n.Name) || isAncestorOrSelf(n, current)
}

// hasVisibleChildren reports whether n has children to show (only meaningful when loaded).
func (t *Tree) hasVisibleChildren(n *Node, current string) bool {
	for _, c := range n.Children {
		if t.visible(c, current) {
			return true
		}
	}
	return false
}
