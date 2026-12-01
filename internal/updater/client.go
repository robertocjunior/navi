package updater

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/robertocjunior/navi/internal/i18n"
)

// Stage identifies the current phase of DownloadAndInstall.
type Stage string

const (
	StageDownloading Stage = "downloading"
	StageVerifying   Stage = "verifying"
	StageInstalling  Stage = "installing"
)

// Release describes a published GitHub release for the current platform.
type Release struct {
	TagName     string
	Name        string
	Codename    string
	AssetName   string
	AssetURL    string
	ChecksumURL string
	HTMLURL     string
}

// Service checks for updates and installs a selected release.
type Service interface {
	CheckLatest(ctx context.Context) (Release, error)
	DownloadAndInstall(ctx context.Context, rel Release, onStage func(Stage)) (string, error)
}

// GitHubService implements Service against GitHub Releases.
type GitHubService struct {
	Repo                 string
	APIBase              string
	UserAgent            string
	GOOS                 string
	GOARCH               string
	ExecPath             func() (string, error)
	HTTPClient           *http.Client
	AllowInsecureForTest bool
}

const (
	defaultRepo      = "robertocjunior/navi"
	defaultAPIBase   = "https://api.github.com"
	maxAPIBytes      = 2 << 20
	maxChecksumBytes = 1 << 20
	maxArchiveBytes  = 100 << 20
	maxRedirects     = 5
)

var allowedHosts = map[string]bool{
	"api.github.com":                        true,
	"github.com":                            true,
	"objects.githubusercontent.com":         true,
	"release-assets.githubusercontent.com":  true,
	"github-releases.githubusercontent.com": true,
	"raw.githubusercontent.com":             true,
}

// DefaultService returns a GitHubService configured for the running platform.
func DefaultService(currentVersion string) *GitHubService {
	ua := "navi/" + strings.TrimSpace(currentVersion)
	if currentVersion == "" {
		ua = "navi/dev"
	}
	return &GitHubService{
		Repo:      defaultRepo,
		APIBase:   defaultAPIBase,
		UserAgent: ua,
		GOOS:      runtime.GOOS,
		GOARCH:    runtime.GOARCH,
		ExecPath:  os.Executable,
	}
}

type transErr struct{ msg string }

func (e transErr) Error() string { return e.msg }

func (s *GitHubService) client() *http.Client {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return &http.Client{
		Timeout: 60 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			return s.validateURL(req.URL.String())
		},
	}
}

func (s *GitHubService) validateURL(raw string) error {
	if s.AllowInsecureForTest {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || !allowedHosts[strings.ToLower(u.Hostname())] {
		return transErr{i18n.T("update.err_untrusted_url", "url", raw)}
	}
	return nil
}

func (s *GitHubService) assetName() (string, error) {
	if s.GOOS != "linux" || (s.GOARCH != "amd64" && s.GOARCH != "arm64") {
		return "", transErr{i18n.T("update.err_unsupported_platform", "os", s.GOOS, "arch", s.GOARCH)}
	}
	return fmt.Sprintf("navi_linux_%s.tar.gz", s.GOARCH), nil
}

// CheckLatest queries GitHub for the latest release and locates the matching
// platform archive and checksums.txt.
func (s *GitHubService) CheckLatest(ctx context.Context) (Release, error) {
	asset, err := s.assetName()
	if err != nil {
		return Release{}, err
	}
	endpoint := strings.TrimRight(s.APIBase, "/") + "/repos/" + s.Repo + "/releases/latest"
	if err := s.validateURL(endpoint); err != nil {
		return Release{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if s.UserAgent != "" {
		req.Header.Set("User-Agent", s.UserAgent)
	}
	resp, err := s.client().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Release{}, transErr{i18n.T("update.err_canceled")}
		}
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, transErr{i18n.T("update.err_http", "code", resp.StatusCode)}
	}

	var payload struct {
		TagName string `json:"tag_name"`
		Name    string `json:"name"`
		HTMLURL string `json:"html_url"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAPIBytes)).Decode(&payload); err != nil {
		return Release{}, err
	}

	rel := Release{
		TagName:   payload.TagName,
		Name:      payload.Name,
		Codename:  ExtractCodename(payload.Name),
		AssetName: asset,
		HTMLURL:   payload.HTMLURL,
	}
	for _, a := range payload.Assets {
		switch a.Name {
		case asset:
			rel.AssetURL = a.BrowserDownloadURL
		case "checksums.txt":
			rel.ChecksumURL = a.BrowserDownloadURL
		}
	}
	if rel.AssetURL == "" {
		return Release{}, transErr{i18n.T("update.err_missing_asset", "version", rel.TagName, "asset", asset)}
	}
	if rel.ChecksumURL == "" {
		return Release{}, transErr{i18n.T("update.err_missing_asset", "version", rel.TagName, "asset", "checksums.txt")}
	}
	return rel, nil
}

// DownloadAndInstall downloads rel, verifies its SHA-256 against checksums.txt,
// and atomically replaces the current executable.
func (s *GitHubService) DownloadAndInstall(ctx context.Context, rel Release, onStage func(Stage)) (string, error) {
	notify := func(st Stage) {
		if onStage != nil {
			onStage(st)
		}
	}

	notify(StageDownloading)
	checksumData, err := s.fetchBytes(ctx, rel.ChecksumURL, maxChecksumBytes)
	if err != nil {
		return "", err
	}
	expectedHex, ok := findChecksum(string(checksumData), rel.AssetName)
	if !ok {
		return "", transErr{i18n.T("update.err_missing_checksum", "asset", rel.AssetName)}
	}

	tmpArchive, err := s.fetchTempFile(ctx, rel.AssetURL, maxArchiveBytes)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmpArchive)

	notify(StageVerifying)
	actualHex, err := sha256File(tmpArchive)
	if err != nil {
		return "", err
	}
	if subtle.ConstantTimeCompare([]byte(actualHex), []byte(expectedHex)) != 1 {
		return "", transErr{i18n.T("update.err_checksum_mismatch")}
	}

	notify(StageInstalling)
	execFn := s.ExecPath
	if execFn == nil {
		execFn = os.Executable
	}
	target, err := execFn()
	if err != nil {
		return "", err
	}
	if err := installFromTarGz(tmpArchive, target); err != nil {
		return "", err
	}
	return target, nil
}

func (s *GitHubService) fetchBytes(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	if err := s.validateURL(rawURL); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if s.UserAgent != "" {
		req.Header.Set("User-Agent", s.UserAgent)
	}
	resp, err := s.client().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, transErr{i18n.T("update.err_canceled")}
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, transErr{i18n.T("update.err_http", "code", resp.StatusCode)}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, transErr{i18n.T("update.err_canceled")}
		}
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("response too large")
	}
	return data, nil
}

func (s *GitHubService) fetchTempFile(ctx context.Context, rawURL string, limit int64) (string, error) {
	if err := s.validateURL(rawURL); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	if s.UserAgent != "" {
		req.Header.Set("User-Agent", s.UserAgent)
	}
	resp, err := s.client().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", transErr{i18n.T("update.err_canceled")}
		}
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", transErr{i18n.T("update.err_http", "code", resp.StatusCode)}
	}
	f, err := os.CreateTemp("", "navi-update-*.tar.gz")
	if err != nil {
		return "", err
	}
	tmpPath := f.Name()
	cleanup := true
	defer func() {
		_ = f.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	n, err := io.Copy(f, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return "", transErr{i18n.T("update.err_canceled")}
		}
		return "", err
	}
	if n > limit {
		return "", errors.New("archive too large")
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	cleanup = false
	return tmpPath, nil
}

func findChecksum(content, filename string) (string, bool) {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == filename {
			sum := strings.ToLower(fields[0])
			if len(sum) == 64 {
				return sum, true
			}
		}
	}
	return "", false
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func installFromTarGz(archivePath, target string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if filepath.Clean(hdr.Name) != "navi" {
			continue
		}
		dir := filepath.Dir(target)
		tmp, err := os.CreateTemp(dir, ".navi-update-*")
		if err != nil {
			return err
		}
		tmpPath := tmp.Name()
		cleanup := true
		defer func() {
			_ = tmp.Close()
			if cleanup {
				_ = os.Remove(tmpPath)
			}
		}()
		n, err := io.Copy(tmp, io.LimitReader(tr, maxArchiveBytes+1))
		if err != nil {
			return err
		}
		if n > maxArchiveBytes {
			return errors.New("binary too large")
		}
		if err := tmp.Chmod(0o755); err != nil {
			return err
		}
		if err := tmp.Sync(); err != nil {
			return err
		}
		if err := tmp.Close(); err != nil {
			return err
		}
		if err := os.Rename(tmpPath, target); err != nil {
			return err
		}
		cleanup = false
		return nil
	}
	return transErr{i18n.T("update.err_missing_binary")}
}
