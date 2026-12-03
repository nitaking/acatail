package azlogtail

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCacheReadsLegacyEntriesAndWritesToNewDirectory(t *testing.T) {
	// Arrange
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("XDG_CACHE_HOME", base)
	t.Setenv("AZLOGTAIL_CACHE_DIR", "")
	legacyOverride := filepath.Join(base, "custom")
	t.Setenv("ACATAIL_CACHE_DIR", legacyOverride)
	cache := openCache()
	if cache == nil || filepath.Base(cache.dir) != commandName {
		t.Fatalf("expected the new default cache directory, got %+v", cache)
	}
	old := &diskCache{dir: cache.legacyDir}
	cachePut(old, "resources", "old list")

	// Act
	previous, found := cacheGet[string](cache, "resources", time.Hour)
	cachePut(cache, "resources", "new list")
	current, currentFound := cacheGet[string](cache, "resources", time.Hour)
	legacy, legacyFound := cacheGet[string](old, "resources", time.Hour)

	// Assert
	if !found || previous != "old list" || !currentFound || current != "new list" || !legacyFound || legacy != "old list" {
		t.Fatalf("cache entries: previous = %q, current = %q, legacy = %q", previous, current, legacy)
	}
}

func TestCacheResetRemovesEntriesAndEmptyLegacyDirectory(t *testing.T) {
	// Arrange
	base := t.TempDir()
	cache := &diskCache{dir: filepath.Join(base, commandName), legacyDir: filepath.Join(base, legacyName)}
	old := &diskCache{dir: cache.legacyDir}
	cachePut(cache, "current", "cached")
	cachePut(old, "legacy", "cached")
	unrelated := cache.path("other tool")
	if err := os.WriteFile(unrelated, []byte(`{"user":"settings"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Act
	if err := cache.reset(); err != nil {
		t.Fatal(err)
	}
	cachePut(cache, "fresh", "refetched")

	// Assert
	if _, ok := cacheGet[string](cache, "current", time.Hour); ok {
		t.Error("reset still reads a pre-reset entry")
	}
	if _, ok := cacheGet[string](cache, "legacy", time.Hour); ok {
		t.Error("reset still reads a legacy entry")
	}
	if value, ok := cacheGet[string](cache, "fresh", time.Hour); !ok || value != "refetched" {
		t.Fatalf("new cache entry = %q, found = %v", value, ok)
	}
	if _, err := os.Stat(cache.path("current")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("current cache file should be gone, got %v", err)
	}
	if _, err := os.Stat(old.dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("empty legacy cache directory should be gone, got %v", err)
	}
	if got, err := os.ReadFile(unrelated); err != nil || string(got) != `{"user":"settings"}` {
		t.Errorf("unrelated file: %q, %v", got, err)
	}
}
