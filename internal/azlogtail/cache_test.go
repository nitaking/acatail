package azlogtail

import (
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
