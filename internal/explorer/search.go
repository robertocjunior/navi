package explorer

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"
	"golang.org/x/text/unicode/norm"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

const searchDebounce = 300 * time.Millisecond

// searchLimit is the maximum number of results (search_max_results setting).
func searchLimit() int {
	if n := config.Get().SearchMaxResults; n > 0 {
		return n
	}
	return config.Defaults().SearchMaxResults
}

// Linux virtual folders the search never walks.
var searchSkip = map[string]bool{"/proc": true, "/sys": true, "/dev": true, "/run": true}

var (
	boxStyle       = lipgloss.NewStyle().Background(lipgloss.Color("#1C2A37")).Foreground(lipgloss.Color("#DDDDDD"))
	boxFocusStyle  = lipgloss.NewStyle().Background(lipgloss.Color("#15202B")).Foreground(lipgloss.Color("#FFFFFF"))
	boxPlaceholder = lipgloss.NewStyle().Background(lipgloss.Color("#1C2A37")).Foreground(ui.Muted)
	boxClear       = lipgloss.NewStyle().Background(lipgloss.Color("#1C2A37")).Foreground(ui.Warn).Bold(true)
)

// ---------- query ----------

// fold lowercases the text and strips accents ("Relatório" → "relatorio").
func fold(s string) string {
	d := norm.NFD.String(strings.ToLower(s))
	var b strings.Builder
	b.Grow(len(d))
	for _, r := range d {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// matcher is the parsed query. Every criterion must match (AND).
type matcher struct {
	terms   []string // parts of the name
	globs   []string // wildcards: *.go, photo??.png
	exts    []string // ext:pdf,docx (without the dot, folded)
	kind    string   // "dir" | "file" | ""
	minSize int64    // size:>N (-1 = no filter)
	maxSize int64    // size:<N (-1 = no filter)
}

func (q matcher) needsSize() bool { return q.minSize >= 0 || q.maxSize >= 0 }

// tokens splits on spaces, honoring "quotes".
func tokens(s string) []string {
	var out []string
	var b strings.Builder
	quoted := false
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case unicode.IsSpace(r) && !quoted:
			flush()
		default:
			b.WriteRune(r)
		}
	}
	flush()
	return out
}

// parseSize reads "10MB", "1.5gb", "500", "2k".
func parseSize(s string) (int64, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	mult := int64(1)
	for _, u := range []struct {
		suf string
		m   int64
	}{{"TB", 1 << 40}, {"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"T", 1 << 40}, {"G", 1 << 30}, {"M", 1 << 20}, {"K", 1 << 10}, {"B", 1}} {
		if strings.HasSuffix(s, u.suf) {
			s, mult = strings.TrimSuffix(s, u.suf), u.m
			break
		}
	}
	f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", "."), 64)
	if err != nil || f < 0 {
		return 0, errors.New("invalid size")
	}
	return int64(f * float64(mult)), nil
}

// parseQuery parses the query (in the style of the Windows search). Filter
// keywords are accepted in English and Portuguese regardless of the UI
// language: ext:/extensao:, type:/kind:/tipo:, size:/tamanho:, with the values
// folder/file and pasta/arquivo. Errors are shown in the UI (translated).
func parseQuery(q string) (matcher, error) {
	m := matcher{minSize: -1, maxSize: -1}
	for _, t := range tokens(q) {
		key, val, hasKey := strings.Cut(t, ":")
		if hasKey && val != "" {
			switch fold(key) {
			case "ext", "extensao":
				for _, e := range strings.Split(val, ",") {
					if e = strings.TrimPrefix(fold(strings.TrimSpace(e)), "."); e != "" {
						m.exts = append(m.exts, e)
					}
				}
				continue
			case "type", "kind", "tipo":
				switch fold(val) {
				case "folder", "folders", "dir", "dirs", "directory", "pasta", "pastas", "diretorio":
					m.kind = "dir"
				case "file", "files", "arquivo", "arquivos":
					m.kind = "file"
				default:
					return m, errors.New(i18n.T("search.err_kind"))
				}
				continue
			case "size", "tamanho":
				op := val[0]
				num := val
				if op == '>' || op == '<' {
					num = val[1:]
				}
				n, err := parseSize(num)
				if err != nil {
					return m, errors.New(i18n.T("search.err_size"))
				}
				switch op {
				case '<':
					m.maxSize = n
				default: // ">" or a value without operator = "at least"
					m.minSize = n
				}
				continue
			}
		}
		if strings.ContainsAny(t, "*?[") {
			if _, err := filepath.Match(fold(t), ""); err != nil {
				return m, errors.New(i18n.T("search.err_glob", "pattern", ui.Sanitize(t)))
			}
			m.globs = append(m.globs, fold(t))
			continue
		}
		m.terms = append(m.terms, fold(t))
	}
	if len(m.terms)+len(m.globs)+len(m.exts) == 0 && m.kind == "" && !m.needsSize() {
		return m, errors.New(i18n.T("search.err_empty"))
	}
	return m, nil
}

// match tests an item; size is only queried when there is a size filter.
func (q matcher) match(name string, isDir bool, size func() int64) bool {
	n := fold(name)
	for _, t := range q.terms {
		if !strings.Contains(n, t) {
			return false
		}
	}
	for _, g := range q.globs {
		if ok, _ := filepath.Match(g, n); !ok {
			return false
		}
	}
	if len(q.exts) > 0 {
		if isDir {
			return false
		}
		ext := strings.TrimPrefix(fold(extOf(name)), ".")
		found := false
		for _, e := range q.exts {
			if e == ext {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	switch q.kind {
	case "dir":
		if !isDir {
			return false
		}
	case "file":
		if isDir {
			return false
		}
	}
	if q.needsSize() {
		if isDir {
			return false
		}
		s := size()
		if (q.minSize >= 0 && s < q.minSize) || (q.maxSize >= 0 && s >= q.maxSize) {
			return false
		}
	}
	return true
}

// ---------- execution ----------

type searchState struct {
	input   textInput
	focused bool // the box has the keyboard
	active  bool // the list shows results
	query   string
	seq     int // typing debounce
	id      int64

	running   bool
	truncated bool
	scanned   int
	limit     int // result limit of the running search
	cancel    context.CancelFunc
	ch        chan tea.Msg
}

type searchTickMsg struct{ seq int }

type searchBatchMsg struct {
	id        int64
	entries   []Entry
	scanned   int
	done      bool
	truncated bool
}

var searchSeq int64

// searchWalk walks root and sends batches of results, stopping after limit
// matches. It doesn't follow links, doesn't enter Linux virtual folders and
// (without hidden items) doesn't descend into hidden folders.
func searchWalk(ctx context.Context, id int64, root string, q matcher, showHidden bool, limit int, ch chan tea.Msg) {
	defer close(ch)
	var batch []Entry
	found, scanned := 0, 0
	last := time.Now()
	send := func(done, truncated bool) {
		msg := searchBatchMsg{id: id, entries: batch, scanned: scanned, done: done, truncated: truncated}
		batch = nil
		select {
		case ch <- msg:
		case <-ctx.Done():
		}
	}
	truncated := false
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if p == root {
			return nil
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir // no permission: skip the folder
			}
			return nil
		}
		name := d.Name()
		isDir := d.IsDir()
		if !showHidden && isHidden(name) {
			if isDir {
				return filepath.SkipDir
			}
			return nil
		}
		if isDir && searchSkip[p] {
			return filepath.SkipDir
		}
		scanned++
		e := Entry{Name: name, IsDir: isDir}
		if d.Type()&os.ModeSymlink != 0 {
			e.Link = true
			if fi, serr := os.Stat(p); serr != nil {
				e.Broken = true
			} else {
				e.IsDir = fi.IsDir()
			}
		}
		size := func() int64 {
			if fi, err := d.Info(); err == nil {
				return fi.Size()
			}
			return 0
		}
		if q.match(name, e.IsDir, size) {
			rel, _ := filepath.Rel(root, p)
			e.Name = rel // relative path: Join(dir, Name) still works
			batch = append(batch, e)
			found++
			if found >= limit {
				truncated = true
				return filepath.SkipAll
			}
		}
		if len(batch) >= 200 || time.Since(last) > 100*time.Millisecond {
			last = time.Now()
			send(false, false)
		}
		return nil
	})
	if ctx.Err() == nil {
		send(true, truncated)
	}
}

func (m Model) searchBoxID() string   { return m.prefix + "search" }
func (m Model) searchClearID() string { return m.prefix + "search:x" }

func (m Model) searching() bool { return m.search != nil && m.search.active }

// focusSearch gives the keyboard to the search box (Ctrl+F, F3, / or click).
func (m Model) focusSearch() Model {
	if m.search == nil {
		m.search = &searchState{}
	} else {
		s := *m.search
		m.search = &s
	}
	m.search.focused = true
	m.search.input.pos = len(m.search.input.r)
	return m
}

// cancelSearch stops the scan in progress (keeps the results).
func (m Model) cancelSearch() Model {
	if m.search != nil && m.search.cancel != nil {
		m.search.cancel()
		s := *m.search
		s.running = false
		m.search = &s
	}
	return m
}

// exitSearch shows the folder contents again; focused keeps the box active.
func (m Model) exitSearch(focused bool) Model {
	m = m.cancelSearch()
	m = m.navigate(m.dir, "", true) // navigate discards the search state
	if focused {
		m.search = &searchState{focused: true}
	}
	return m
}

// startSearch starts the search with the text in the box.
func (m Model) startSearch() (Model, tea.Cmd) {
	if m.search == nil {
		return m, nil
	}
	q := strings.TrimSpace(m.search.input.String())
	if q == "" {
		return m.exitSearch(m.search.focused), nil
	}
	mt, err := parseQuery(q)
	if err != nil {
		m.msg, m.msgErr = i18n.T("search.error", "err", err.Error()), true
		return m, nil
	}
	m = m.cancelSearch()
	s := *m.search
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan tea.Msg, 4)
	searchSeq++
	s.id, s.cancel, s.ch = searchSeq, cancel, ch
	s.active, s.running, s.truncated, s.scanned, s.query = true, true, false, 0, q
	s.limit = searchLimit()
	m.search = &s
	m.entries = nil
	m.cursor, m.offset = 0, 0
	m = m.clearMarks()
	m.msg, m.msgErr = "", false
	go searchWalk(ctx, s.id, m.dir, mt, m.showHidden, s.limit, ch)
	return m, waitOp(ch)
}

func (m Model) handleSearchBatch(r searchBatchMsg) (Model, tea.Cmd) {
	if m.search == nil || m.search.id != r.id {
		return m, nil // stale search
	}
	s := *m.search
	s.scanned = r.scanned
	m.entries = append(m.entries, r.entries...)
	if r.done {
		s.running, s.truncated = false, r.truncated
	}
	m.search = &s
	m = m.resort() // apply the chosen sort keeping the cursor on the same item
	if r.done {
		return m, nil
	}
	return m, waitOp(s.ch)
}

// scheduleSearch schedules the search after a pause in typing.
func (m Model) scheduleSearch() (Model, tea.Cmd) {
	s := *m.search
	s.seq++
	m.search = &s
	seq := s.seq
	return m, tea.Tick(searchDebounce, func(time.Time) tea.Msg { return searchTickMsg{seq: seq} })
}

func (m Model) handleSearchTick(r searchTickMsg) (Model, tea.Cmd) {
	if m.search == nil || m.search.seq != r.seq {
		return m, nil
	}
	return m.startSearch()
}

// searchKey: keys while the search box has focus.
func (m Model) searchKey(k tea.KeyMsg) (Model, tea.Cmd) {
	s := *m.search
	switch k.String() {
	case "esc":
		if s.input.String() != "" || s.active {
			return m.exitSearch(true), nil // 1st Esc: clear
		}
		s.focused = false // 2nd Esc: leave the box
		m.search = &s
		return m, nil
	case "enter":
		s.focused = false
		s.seq++ // cancel the pending debounce
		m.search = &s
		m.focus = paneList
		return m.startSearch()
	case "down", "tab":
		s.focused = false
		m.search = &s
		m.focus = paneList
		return m, nil
	case "f1":
		m.helpOpen = true
		return m, nil
	case "ctrl+l": // address bar (takes the focus away from the box)
		return m.openAddr(), nil
	}
	s.input.r = append([]rune(nil), s.input.r...)
	before := s.input.String()
	if k.Paste {
		s.input.insert(string(k.Runes))
	} else {
		s.input.key(k)
	}
	m.search = &s
	if s.input.String() == before {
		return m, nil
	}
	return m.scheduleSearch()
}

// refreshList updates the list after an operation. In search mode it keeps
// the results and drops the ones that no longer exist; otherwise it rereads
// the folder.
func (m Model) refreshList(focus string) Model {
	if !m.searching() {
		// the current folder may no longer exist (e.g. undoing a rename/new
		// folder while inside it): go up to the nearest existing folder
		if _, err := os.Stat(m.dir); err != nil {
			anc := m.dir
			for {
				p := filepath.Dir(anc)
				if p == anc {
					break
				}
				anc = p
				if fi, err := os.Stat(anc); err == nil && fi.IsDir() {
					break
				}
			}
			rel, _ := filepath.Rel(anc, m.dir)
			gone := m.dir
			m = m.navigate(anc, strings.SplitN(rel, string(filepath.Separator), 2)[0], true)
			m.msg, m.msgErr = i18n.T("status.folder_gone", "name", ui.Sanitize(filepath.Base(gone))), true
			return m
		}
		return m.navigate(m.dir, focus, true)
	}
	keep := m.entries[:0:0]
	for _, e := range m.entries {
		if _, err := os.Lstat(filepath.Join(m.dir, e.Name)); err == nil {
			e.infoLoaded = false
			keep = append(keep, e)
		}
	}
	m.entries = keep
	// an item that exists again (e.g. Ctrl+Z during a search) comes back
	if focus != "" && IndexOf(m.entries, focus) < 0 {
		if e, ok := entryAt(m.dir, focus); ok {
			m.entries = append(m.entries, e)
		}
	}
	if i := IndexOf(m.entries, focus); i >= 0 {
		m.cursor = i
	}
	m.fix()
	return m
}

// ---------- rendering ----------

// searchBoxWidth: width of the box in the header.
// On narrow screens (< 40 columns) the box only shows while in use.
func (m Model) searchBoxWidth() int {
	if m.layoutW() < 40 && (m.search == nil || (!m.search.focused && m.search.input.String() == "")) {
		return 0
	}
	return min(max(m.layoutW()/3, 14), 36)
}

func (m Model) renderSearchBox() string {
	w := m.searchBoxWidth()
	if w == 0 {
		return ""
	}
	s := m.search
	text := ""
	if s != nil {
		text = s.input.String()
	}
	switch {
	case s != nil && s.focused:
		inner := w - 2
		v := " " + s.input.view(inner-1)
		if text != "" {
			return zone.Mark(m.searchBoxID(), boxFocusStyle.Render("⌕")+v) +
				zone.Mark(m.searchClearID(), boxClear.Render("✕"))
		}
		return zone.Mark(m.searchBoxID(), boxFocusStyle.Render("⌕")+v+boxFocusStyle.Render(" "))
	case text != "":
		label := ui.Truncate(" "+ui.Sanitize(text), w-3)
		return zone.Mark(m.searchBoxID(), boxStyle.Render("⌕"+padRight(label, w-2))) +
			zone.Mark(m.searchClearID(), boxClear.Render("✕"))
	default:
		label := ui.Truncate(" "+i18n.T("search.placeholder", "name", ui.Sanitize(filepath.Base(m.dir))), w-1)
		return zone.Mark(m.searchBoxID(), boxPlaceholder.Render("⌕"+padRight(label, w-1)))
	}
}

// searchStatus: status line during/after the search.
func (m Model) searchStatus() string {
	s := m.search
	n := len(m.entries)
	if s.running {
		return i18n.T("search.status_running",
			"name", ui.Sanitize(filepath.Base(m.dir)),
			"results", i18n.N("search.results", n),
			"scanned", i18n.N("search.scanned", s.scanned))
	}
	q := ui.Sanitize(s.query)
	if n == 0 {
		return i18n.T("search.status_none", "query", q)
	}
	out := i18n.T("search.status_done", "results", i18n.N("search.results", n), "query", q)
	if s.truncated {
		limit := s.limit
		if limit <= 0 {
			limit = searchLimit()
		}
		out += " " + i18n.T("search.limit_reached", "limit", strconv.Itoa(limit))
	}
	return out + " · " + i18n.T("search.back_hint")
}

// searchCols: list columns in search mode (name, folder, size, date).
func searchCols(w int) (name, loc, size, date int) {
	switch {
	case w >= 80:
		size, date = sizeCol, dateCol()
	case w >= 50:
		size = sizeCol
	}
	rest := w - size - date - 1
	name = rest * 55 / 100
	return name, rest - name, size, date
}

// entryAt builds the Entry of dir/rel (rel may contain subfolders), without
// following links to decide whether it is a link; ok=false if it doesn't exist.
func entryAt(dir, rel string) (Entry, bool) {
	p := filepath.Join(dir, rel)
	fi, err := os.Lstat(p)
	if err != nil {
		return Entry{}, false
	}
	e := Entry{Name: rel, IsDir: fi.IsDir()}
	if fi.Mode()&os.ModeSymlink != 0 {
		e.Link = true
		if st, serr := os.Stat(p); serr != nil {
			e.Broken = true
		} else {
			e.IsDir = st.IsDir()
		}
	}
	return e, true
}
