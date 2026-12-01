package explorer

import (
	"context"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/config"
)

// sortKey is the column the list is sorted by.
type sortKey int

const (
	sortName sortKey = iota // default
	sortSize
	sortDate
	sortLoc // "Folder" column (search results only)
)

func (m Model) sortID(c sortKey) string {
	return m.prefix + "sort:" + string(rune('0'+int(c)))
}

// configSort converts the sort_by / sort_desc settings to a column.
func configSort() (sortKey, bool) {
	c := config.Get()
	switch c.SortBy {
	case "size":
		return sortSize, c.SortDesc
	case "modified":
		return sortDate, c.SortDesc
	}
	return sortName, c.SortDesc
}

// applySortDefault: until the user picks a column, the list follows the
// configured default order.
func (m *Model) applySortDefault() {
	if !m.nav.sortSet {
		m.nav.sortBy, m.nav.sortDesc = configSort()
	}
}

// sortMark returns the ▲/▼ indicator for the title of column c.
func (m Model) sortMark(c sortKey) string {
	if m.nav.sortBy != c {
		return ""
	}
	if m.nav.sortDesc {
		return " ▼"
	}
	return " ▲"
}

// clickSort: clicking a title sorts by that column; clicking again reverses.
func (m Model) clickSort(c sortKey) Model {
	if c == sortLoc && !m.searching() {
		return m
	}
	m.applySortDefault()
	m.nav.sortSet = true
	if m.nav.sortBy == c {
		m.nav.sortDesc = !m.nav.sortDesc
	} else {
		m.nav.sortBy, m.nav.sortDesc = c, false
	}
	if c != sortSize {
		m = m.stopSizes()
	}
	return m.resort()
}

// entryName: displayed name (in search results Entry.Name is relative).
func entryName(e Entry) string { return filepath.Base(e.Name) }

func cmpStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func cmpNum(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func cmpName(a, b Entry) int {
	na, nb := entryName(a), entryName(b)
	if c := cmpStr(strings.ToLower(na), strings.ToLower(nb)); c != 0 {
		return c
	}
	if c := cmpStr(na, nb); c != 0 {
		return c
	}
	return cmpStr(a.Name, b.Name) // search: same name in different folders
}

// sizeOf: size used for sorting (folders: computed total; -1 = unknown).
func (m Model) sizeOf(e Entry) int64 {
	if e.IsDir {
		if m.searching() {
			return -1
		}
		if v, ok := m.nav.dsizes[e.Name]; ok {
			return v
		}
		return -1
	}
	if e.Broken {
		return -1
	}
	return e.Size
}

// sortEntries sorts m.entries by the chosen column: ".." first, folders
// before files (as in Windows), ties broken by name.
func (m *Model) sortEntries() {
	m.applySortDefault()
	by, desc := m.nav.sortBy, m.nav.sortDesc
	if by == sortLoc && !m.searching() {
		by = sortName
	}
	if by == sortName && !desc && !m.searching() {
		return // ReadEntries already returns this order
	}
	es := append([]Entry(nil), m.entries...) // does not modify the array of older model copies
	if by == sortSize || by == sortDate {
		for i := range es {
			es[i].loadInfo(m.dir)
		}
	}
	mm := *m
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if a.Parent != b.Parent {
			return a.Parent
		}
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		c := 0
		switch by {
		case sortName:
			c = cmpName(a, b)
		case sortSize:
			c = cmpNum(mm.sizeOf(a), mm.sizeOf(b))
		case sortDate:
			c = cmpNum(a.ModTime.UnixNano(), b.ModTime.UnixNano())
		case sortLoc:
			c = cmpStr(strings.ToLower(filepath.Dir(a.Name)), strings.ToLower(filepath.Dir(b.Name)))
		}
		if desc {
			c = -c
		}
		if c == 0 {
			c = cmpName(a, b)
		}
		return c < 0
	})
	m.entries = es
}

// resort re-sorts keeping the cursor (and the selection anchor) on the same
// item. The selection is by name, so it is not lost.
func (m Model) resort() Model {
	name := func(i int) (string, bool) {
		if i >= 0 && i < len(m.entries) {
			return m.entries[i].Name, m.entries[i].Parent
		}
		return "", false
	}
	cur, curParent := name(m.cursor)
	anc, _ := name(m.anchor)
	hadAnchor := m.anchor >= 0
	m.sortEntries()
	if curParent {
		m.cursor = 0
	} else if i := IndexOf(m.entries, cur); i >= 0 {
		m.cursor = i
	}
	if hadAnchor {
		m.anchor = IndexOf(m.entries, anc)
	}
	m.fix()
	return m
}

// ---------- folder sizes ----------

// navSizeMsg carries the total size of a subfolder (or the end of the computation).
type navSizeMsg struct {
	id   int64
	name string
	size int64
	done bool
}

var navSizeSeq int64

// folderSizeText: Size column text for a folder (only when sorting by Size).
func (m Model) folderSizeText(e Entry) string {
	if m.nav.sortBy != sortSize || m.searching() || e.Parent || e.Link {
		return ""
	}
	v, ok := m.nav.dsizes[e.Name]
	switch {
	case !ok:
		return "…"
	case v < 0:
		return ""
	}
	return HumanSize(v)
}

// invalidateSizes stops the running computation; navPost restarts it if needed.
func (m Model) invalidateSizes() Model {
	if m.nav.dsCancel != nil {
		m.nav.dsCancel()
	}
	m.nav.dsCancel, m.nav.dsCh, m.nav.dsRunning = nil, nil, false
	m.nav.dsID = 0
	m.nav.dsStale = true
	return m
}

// stopSizes stops the computation (keeps the totals already obtained).
func (m Model) stopSizes() Model {
	if !m.nav.dsRunning {
		return m
	}
	return m.invalidateSizes()
}

// navPost runs after every Update: starts computing folder sizes when the list
// is sorted by Size and the totals are stale.
func (m Model) navPost(cmd tea.Cmd) (Model, tea.Cmd) {
	if m.nav.sortBy != sortSize || m.searching() || !m.nav.dsStale {
		return m, cmd
	}
	var names []string
	for _, e := range m.entries {
		if e.IsDir && !e.Parent && !e.Link {
			names = append(names, e.Name)
		}
	}
	m.nav.dsStale = false
	if len(names) == 0 {
		return m, cmd
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan tea.Msg, 8)
	navSizeSeq++
	m.nav.dsID, m.nav.dsCancel, m.nav.dsCh, m.nav.dsRunning = navSizeSeq, cancel, ch, true
	go dirSizes(ctx, navSizeSeq, m.dir, names, ch)
	return m, tea.Batch(cmd, waitOp(ch))
}

// dirSizes sums the file sizes of each subfolder, without following links or
// entering Linux virtual folders. Sends one result per folder.
func dirSizes(ctx context.Context, id int64, dir string, names []string, ch chan tea.Msg) {
	defer close(ch)
	send := func(msg navSizeMsg) bool {
		select {
		case ch <- msg:
			return true
		case <-ctx.Done():
			return false
		}
	}
	for _, name := range names {
		root := filepath.Join(dir, name)
		var total int64 = -1
		if !searchSkip[root] {
			total = 0
			_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
				if ctx.Err() != nil {
					return filepath.SkipAll
				}
				if err != nil {
					if d != nil && d.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				if d.IsDir() {
					if searchSkip[p] {
						return filepath.SkipDir
					}
					return nil
				}
				if d.Type().IsRegular() {
					if fi, err := d.Info(); err == nil {
						total += fi.Size()
					}
				}
				return nil
			})
		}
		if ctx.Err() != nil || !send(navSizeMsg{id: id, name: name, size: total}) {
			return
		}
	}
	send(navSizeMsg{id: id, done: true})
}

func (m Model) handleSizeMsg(r navSizeMsg) (Model, tea.Cmd) {
	if r.id == 0 || r.id != m.nav.dsID {
		return m, nil // stale computation (another folder / cancelled)
	}
	if r.done {
		m.nav.dsRunning, m.nav.dsCancel, m.nav.dsCh = false, nil, nil
		return m, nil
	}
	sizes := make(map[string]int64, len(m.nav.dsizes)+1)
	for k, v := range m.nav.dsizes {
		sizes[k] = v
	}
	sizes[r.name] = r.size
	m.nav.dsizes = sizes
	if m.nav.sortBy == sortSize && !m.searching() {
		m = m.resort()
	}
	return m, waitOp(m.nav.dsCh)
}
