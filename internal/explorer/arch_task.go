package explorer

// Compress / extract in the background (arch group). Progress shows in the
// status line (footer), Esc cancels; when done, the list is refreshed with the
// result focused.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/archive"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

var archSeq atomic.Int64

// archLimits: limits against bombs (injectable in tests).
var archLimits = archive.DefaultLimits

type archKind int

const (
	archCompress archKind = iota
	archExtractHere
	archExtractFolder
)

// archTask: compression/extraction in progress.
type archTask struct {
	id        int64
	kind      archKind
	ch        chan tea.Msg
	cancel    context.CancelFunc
	canceling bool
}

type archProgressMsg struct {
	id          int64
	done, total int64
	current     string
}

type archDoneMsg struct {
	id   int64
	kind archKind
	dir  string // folder where the result was created
	res  archive.Result
	err  error
}

// key picks the compress or extract variant of an i18n key
// ("arch.compressing_x" / "arch.extracting_x").
func (k archKind) key(suffix string) string {
	if k == archCompress {
		return "arch.compressing" + suffix
	}
	return "arch.extracting" + suffix
}

func (m Model) archBusy() bool { return m.arch.task != nil }

// startArch starts task run in the background.
func (m Model) startArch(kind archKind, dir, what string,
	run func(ctx context.Context, prog archive.Progress) (archive.Result, error)) (Model, tea.Cmd) {
	if m.archBusy() {
		m.msg, m.msgErr = i18n.T("arch.busy"), false
		return m, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan tea.Msg, 4)
	id := archSeq.Add(1)
	go func() {
		defer close(ch)
		res, err := run(ctx, func(done, total int64, cur string) {
			select { // never blocks the work because of the screen
			case ch <- archProgressMsg{id: id, done: done, total: total, current: cur}:
			default:
			}
		})
		ch <- archDoneMsg{id: id, kind: kind, dir: dir, res: res, err: err}
	}()
	m.arch.task = &archTask{id: id, kind: kind, ch: ch, cancel: cancel}
	m.msg, m.msgErr = i18n.T(kind.key("_what"), "what", what), false
	return m, waitOp(ch)
}

// compressPaths: "Compress to ZIP file".
func (m Model) compressPaths(targets []string) (Model, tea.Cmd) {
	if len(targets) == 0 {
		return m, nil
	}
	dir := m.dir
	if len(targets) == 1 {
		dir = filepath.Dir(targets[0]) // in search results, next to the item
	}
	name := archive.ZipNameFor(m.dir, targets)
	srcs := append([]string(nil), targets...)
	return m.startArch(archCompress, dir, i18n.N("arch.items", len(srcs)), func(ctx context.Context, p archive.Progress) (archive.Result, error) {
		return archive.Compress(ctx, dir, name, srcs, p)
	})
}

// extractArchive: "Extract here" (newFolder=false) / "Extract to folder".
func (m Model) extractArchive(path string, newFolder bool) (Model, tea.Cmd) {
	kind := archExtractHere
	if newFolder {
		kind = archExtractFolder
	}
	dir := filepath.Dir(path)
	return m.startArch(kind, dir, sanitizedBase(path), func(ctx context.Context, p archive.Progress) (archive.Result, error) {
		return archive.Extract(ctx, path, dir, newFolder, archLimits, p)
	})
}

func (m Model) handleArchMsg(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch r := msg.(type) {
	case archProgressMsg:
		t := m.arch.task
		if t == nil || t.id != r.id {
			return m, nil, true
		}
		if !t.canceling {
			pct := 100
			if r.total > 0 {
				pct = int(min(r.done*100/r.total, 100))
			}
			m.msg, m.msgErr = i18n.T(t.kind.key("_percent"), "percent", strconv.Itoa(pct), "name", ui.Sanitize(r.current)), false
		}
		return m, waitOp(t.ch), true
	case archDoneMsg:
		t := m.arch.task
		if t == nil || t.id != r.id {
			return m, nil, true
		}
		t.cancel()
		m.arch.task = nil
		return m.archFinished(r), nil, true
	}
	return m, nil, false
}

func (m Model) archFinished(r archDoneMsg) Model {
	focus := ""
	if n := len(r.res.Created); n > 0 && filepath.Clean(r.dir) == filepath.Clean(m.dir) {
		focus = filepath.Base(r.res.Created[0])
	}
	m.tree.Reload()
	m = m.refreshList(focus)
	if focus != "" {
		m = m.clearMarks()
	}
	warn := ""
	if n := len(r.res.Warnings); n > 0 {
		warn = " · " + i18n.N("arch.skipped", n, "warning", archWarnText(r.res.Warnings[0]))
	}
	switch {
	case errors.Is(r.err, context.Canceled):
		m.msg, m.msgErr = i18n.T("arch.canceled")+warn, false
		if r.kind != archCompress && len(r.res.Created) > 0 {
			m.msg += " · " + i18n.T("arch.partial_kept")
		}
	case r.err != nil:
		m.msg, m.msgErr = i18n.T("arch.error", "error", archErrText(r.err))+warn, true
	default:
		var s string
		switch r.kind {
		case archCompress:
			s = i18n.T("arch.compressed_to", "name", sanitizedBase(r.res.Created[0]))
		case archExtractFolder:
			s = i18n.N("arch.extracted_to", r.res.Files, "name", sanitizedBase(r.res.Created[0]))
		default:
			s = i18n.N("arch.extracted", r.res.Files)
		}
		m.msg, m.msgErr = s+warn, warn != ""
	}
	return m
}

// cancelArch: Esc during the task.
func (m Model) cancelArch() Model {
	if t := m.arch.task; t != nil {
		c := *t
		c.cancel()
		c.canceling = true
		m.arch.task = &c
		m.msg, m.msgErr = i18n.T(c.kind.key("_canceling")), false
	}
	return m
}

// archErrText translates the errors of package archive for the footer; other
// errors (from the system) keep their own text, without the absolute path of
// *PathError. The result is sanitized.
func archErrText(err error) string {
	var (
		le *archive.LimitError
		fe *archive.FormatError
		nd *archive.NotDirError
		nf *archive.NoFreeNameError
		pe *os.PathError
	)
	switch {
	case errors.As(err, &le):
		var d string
		switch le.Kind {
		case archive.LimitEntries:
			d = i18n.T("arch.limit_entries", "max", strconv.FormatInt(le.Max, 10))
		case archive.LimitSize:
			d = i18n.T("arch.limit_size", "size", HumanSize(le.Max))
		case archive.LimitRatio:
			d = i18n.T("arch.limit_ratio", "ratio", strconv.FormatInt(le.Max, 10))
		default:
			d = i18n.T("arch.limit_entry_ratio", "name", ui.Sanitize(le.Name), "ratio", strconv.FormatInt(le.Max, 10))
		}
		return i18n.T("arch.err_limit", "detail", d)
	case errors.As(err, &fe):
		return i18n.T("arch.err_format", "format", fe.Format, "error", ui.Sanitize(fe.Err.Error()))
	case errors.As(err, &nd):
		return i18n.T("arch.err_not_dir", "name", ui.Sanitize(nd.Name))
	case errors.As(err, &nf):
		return i18n.T("arch.err_no_free_name", "name", ui.Sanitize(nf.Name))
	case errors.As(err, &pe):
		return ui.Sanitize(pe.Err.Error())
	}
	for _, e := range []struct {
		err error
		key string
	}{
		{archive.ErrUnsupported, "arch.err_unsupported"},
		{archive.ErrNotRegular, "arch.err_not_regular"},
		{archive.ErrNulName, "arch.err_nul_name"},
		{archive.ErrAbsolute, "arch.err_absolute"},
		{archive.ErrDriveLetter, "arch.err_drive_letter"},
		{archive.ErrDotDot, "arch.err_dot_dot"},
		{archive.ErrOutside, "arch.err_outside"},
	} {
		if errors.Is(err, e.err) {
			return i18n.T(e.key)
		}
	}
	return ui.Sanitize(err.Error())
}

// archWarnText translates a skipped-item warning ("name: reason").
func archWarnText(w archive.Warning) string {
	name := ui.Sanitize(w.Name)
	switch w.Code {
	case archive.WarnDuplicate:
		return i18n.T("arch.warn_duplicate", "name", name)
	case archive.WarnSpecial:
		return i18n.T("arch.warn_special", "name", name)
	case archive.WarnChanged:
		return i18n.T("arch.warn_changed", "name", name)
	case archive.WarnBadSymlink:
		return i18n.T("arch.warn_bad_symlink", "name", name)
	case archive.WarnUnsupportedType:
		return i18n.T("arch.warn_unsupported_type", "name", name, "type", ui.Sanitize(w.Detail))
	case archive.WarnHardlinkOutside:
		return i18n.T("arch.warn_hardlink_outside", "name", name, "target", ui.Sanitize(w.Detail))
	case archive.WarnSymlinkOutside:
		return i18n.T("arch.warn_symlink_outside", "name", name, "target", ui.Sanitize(w.Detail))
	case archive.WarnExists:
		return i18n.T("arch.warn_exists", "name", name)
	}
	reason := "?"
	if w.Err != nil {
		reason = archErrText(w.Err)
	}
	return i18n.T("arch.warn_error", "name", name, "error", reason)
}
