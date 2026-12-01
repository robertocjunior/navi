package updater

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type cachedCheck struct {
	CheckedAt time.Time `json:"checked_at"`
	Release   Release   `json:"release"`
}

// CheckCached returns the latest release, reusing cachePath when it is fresher
// than ttl. Errors reading or writing the cache are ignored.
func CheckCached(ctx context.Context, svc Service, cachePath string, ttl time.Duration) (Release, error) {
	if cachePath != "" && ttl > 0 {
		if b, err := os.ReadFile(cachePath); err == nil {
			var c cachedCheck
			if json.Unmarshal(b, &c) == nil && c.Release.TagName != "" && time.Since(c.CheckedAt) < ttl {
				return c.Release, nil
			}
		}
	}
	rel, err := svc.CheckLatest(ctx)
	if err != nil {
		return Release{}, err
	}
	if cachePath != "" && rel.TagName != "" {
		if data, err := json.Marshal(cachedCheck{CheckedAt: time.Now().UTC(), Release: rel}); err == nil {
			_ = writeCacheAtomic(cachePath, append(data, '\n'))
		}
	}
	return rel, nil
}

func writeCacheAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".navi-upd-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
