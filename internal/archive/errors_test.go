package archive

import (
	"errors"
	"strings"
	"testing"
)

func TestWarningStringCoversAllCodes(t *testing.T) {
	cases := []struct {
		w    Warning
		want string
	}{
		{Warning{Name: "a", Code: WarnDuplicate}, "duplicate name"},
		{Warning{Name: "b", Code: WarnSpecial}, "special file"},
		{Warning{Name: "c", Code: WarnChanged}, "changed during compression"},
		{Warning{Name: "d", Code: WarnBadSymlink}, "invalid symbolic link"},
		{Warning{Name: "e", Code: WarnUnsupportedType, Detail: "fifo"}, "fifo"},
		{Warning{Name: "f", Code: WarnHardlinkOutside, Detail: "/etc/passwd"}, "/etc/passwd"},
		{Warning{Name: "g", Code: WarnSymlinkOutside, Detail: "../out"}, "../out"},
		{Warning{Name: "h", Code: WarnExists}, "already exists"},
		{Warning{Name: "i", Code: WarnError, Err: errors.New("boom")}, "boom"},
	}
	for _, tc := range cases {
		got := tc.w.String()
		if !strings.HasPrefix(got, tc.w.Name+": ") || !strings.Contains(got, tc.want) {
			t.Errorf("Warning(%+v).String() = %q, want prefix %q and %q", tc.w, got, tc.w.Name+": ", tc.want)
		}
	}
}

func TestArchiveErrorTypesAndHumanSizes(t *testing.T) {
	limitCases := []struct {
		err  *LimitError
		want string
	}{
		{&LimitError{Kind: LimitEntries, Max: 100}, "more than 100 entries"},
		{&LimitError{Kind: LimitSize, Max: 512}, "512 bytes"},
		{&LimitError{Kind: LimitSize, Max: 2 << 10}, "2 KiB"},
		{&LimitError{Kind: LimitSize, Max: 3 << 20}, "3 MiB"},
		{&LimitError{Kind: LimitSize, Max: 4 << 30}, "4 GiB"},
		{&LimitError{Kind: LimitRatio, Max: 1000}, "1000:1"},
		{&LimitError{Kind: LimitEntryRatio, Max: 500, Name: "bomb.bin"}, "bomb.bin compresses 500:1"},
	}
	for _, tc := range limitCases {
		if !errors.Is(tc.err, ErrLimit) {
			t.Errorf("errors.Is(%v, ErrLimit) = false", tc.err)
		}
		if got := tc.err.Error(); !strings.Contains(got, tc.want) {
			t.Errorf("LimitError.Error() = %q, want substring %q", got, tc.want)
		}
	}

	base := errors.New("bad header")
	fe := &FormatError{Format: "ZIP", Err: base}
	if !errors.Is(fe, base) || !strings.Contains(fe.Error(), "invalid ZIP: bad header") {
		t.Errorf("FormatError = %q, unwrap=%v", fe.Error(), errors.Unwrap(fe))
	}
	if got := (&NotDirError{Name: "sub"}).Error(); !strings.Contains(got, "sub is not a folder") {
		t.Errorf("NotDirError = %q", got)
	}
	if got := (&NoFreeNameError{Name: "out"}).Error(); !strings.Contains(got, "out: no free name") {
		t.Errorf("NoFreeNameError = %q", got)
	}
}
