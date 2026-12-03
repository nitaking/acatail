package azlogtail

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// diskCache keeps Azure CLI results between runs so lists appear instantly.
// Every method is a no-op on a nil cache, which is what demo mode uses.
type diskCache struct {
	dir       string
	legacyDir string
}

func openCache() *diskCache {
	if dir := renamedEnv("CACHE_DIR"); dir != "" {
		return &diskCache{dir: dir}
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return nil
	}
	return &diskCache{dir: filepath.Join(base, commandName), legacyDir: filepath.Join(base, legacyName)}
}

type cacheFile[T any] struct {
	Saved time.Time
	Value T
}

func (c *diskCache) path(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:12])+".json")
}

// cacheGet returns a value saved within maxAge.
func cacheGet[T any](c *diskCache, key string, maxAge time.Duration) (T, bool) {
	var f cacheFile[T]
	if c == nil {
		return f.Value, false
	}
	path := c.path(key)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) && c.legacyDir != "" {
		data, err = os.ReadFile(filepath.Join(c.legacyDir, filepath.Base(path)))
	}
	if err != nil || json.Unmarshal(data, &f) != nil || time.Since(f.Saved) > maxAge {
		var zero T
		return zero, false
	}
	return f.Value, true
}

func (c *diskCache) reset() error {
	if c == nil {
		return errors.New("could not determine the cache directory")
	}
	currentErr := clearCacheFiles(c.dir)
	if c.legacyDir == "" {
		return currentErr
	}
	if err := clearCacheFiles(c.legacyDir); err != nil {
		return errors.Join(currentErr, err)
	}
	info, err := os.Lstat(c.legacyDir)
	if errors.Is(err, fs.ErrNotExist) {
		return currentErr
	}
	if err != nil {
		return errors.Join(currentErr, err)
	}
	if !info.IsDir() {
		return currentErr
	}
	remaining, err := os.ReadDir(c.legacyDir)
	if err == nil && len(remaining) == 0 {
		err = os.Remove(c.legacyDir)
	}
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return errors.Join(currentErr, err)
}

func clearCacheFiles(dir string) error {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		hash, ok := strings.CutSuffix(name, ".json")
		if !entry.Type().IsRegular() || !ok || len(hash) != 24 || strings.Trim(hash, "0123456789abcdef") != "" {
			continue
		}
		data, err := root.ReadFile(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		var cached cacheFile[json.RawMessage]
		if json.Unmarshal(data, &cached) != nil || cached.Saved.IsZero() || cached.Value == nil {
			continue
		}
		if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func cachePut[T any](c *diskCache, key string, value T) {
	if c == nil {
		return
	}
	data, err := json.Marshal(cacheFile[T]{Saved: time.Now(), Value: value})
	if err != nil || os.MkdirAll(c.dir, 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(c.dir, "*.tmp")
	if err != nil {
		return
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), c.path(key)) != nil {
		_ = os.Remove(tmp.Name())
	}
}

// cachedChoice is the on-disk form of a list row.
type cachedChoice struct {
	Name, Detail, ID string
	Containers       []string `json:",omitempty"`
	Info             []string `json:",omitempty"`
}

func choicesToCache(rows []choice) []cachedChoice {
	out := make([]cachedChoice, len(rows))
	for i, r := range rows {
		out[i] = cachedChoice{r.name, r.detail, r.id, r.containers, r.info}
	}
	return out
}

func choicesFromCache(rows []cachedChoice) []choice {
	out := make([]choice, len(rows))
	for i, r := range rows {
		out[i] = choice{name: r.Name, detail: r.Detail, id: r.ID, containers: r.Containers, info: r.Info}
	}
	return out
}
