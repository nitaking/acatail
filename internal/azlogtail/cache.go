package azlogtail

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// diskCache keeps Azure CLI results between runs so lists appear instantly.
// Every method is a no-op on a nil cache, which is what demo mode uses.
type diskCache struct {
	dir       string
	legacyDir string
}

const cacheResetFile = ".azlogtail-cache-reset"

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
	reset, err := os.Stat(filepath.Join(c.dir, cacheResetFile))
	if err == nil && !f.Saved.After(reset.ModTime()) {
		var zero T
		return zero, false
	}
	return f.Value, true
}

func (c *diskCache) reset() error {
	if c == nil {
		return errors.New("could not determine the cache directory")
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return err
	}
	// Replace the marker atomically. The timestamp invalidates both caches
	// without deleting files in a custom or shared cache directory.
	tmp, err := os.CreateTemp(c.dir, "reset-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(c.dir, cacheResetFile))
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
