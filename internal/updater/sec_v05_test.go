package updater

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// SEC-2: the host allow-list admits any URL under github.com (any repo). Only
// https://github.com/<Repo>/releases/download/<tag>/<asset> (and the CDN hosts
// reached by redirect) should be accepted for the initial asset/checksum URLs.
func TestSEC2_AssetURLMustBeInOwnRepo(t *testing.T) {
	s := DefaultService("v0.5.0")
	if err := s.validateAssetURL("https://github.com/attacker/navi/releases/download/v9.9.9/navi_linux_amd64.tar.gz"); err == nil {
		t.Fatal("foreign repo URL accepted")
	}
}

// SEC-3: a cache with checked_at in the future never expires (negative Since).
func TestSEC3_CacheFutureTimestamp(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	_ = os.WriteFile(p, []byte(`{"checked_at":"2999-01-01T00:00:00Z","release":{"TagName":"v0.0.1"}}`), 0o600)
	called := false
	svc := stubSvc{fn: func() { called = true }}
	_, _ = CheckCached(t.Context(), svc, p, time.Hour)
	if !called {
		t.Fatal("future-dated cache was trusted")
	}
}

// SEC-4: pre-release ordering is lexical ("rc.10" < "rc.2"); tags like v1.0.0-rc.10
// must compare numerically per SemVer 2.0 section 11.
func TestSEC4_PrereleaseNumericOrder(t *testing.T) {
	if !IsNewer("v1.0.0-rc.2", "v1.0.0-rc.10") {
		t.Fatal("rc.10 should be newer than rc.2")
	}
}

type stubSvc struct{ fn func() }

func (s stubSvc) CheckLatest(context.Context) (Release, error) {
	s.fn()
	return Release{TagName: "v0.0.2"}, nil
}
func (s stubSvc) DownloadAndInstall(context.Context, Release, func(Stage)) (string, error) {
	return "", nil
}
