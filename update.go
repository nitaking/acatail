package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	latestReleaseURL  = "https://api.github.com/repos/nitaking/acatail/releases/latest"
	updateCheckEvery  = 24 * time.Hour
	updateCheckWithin = 2 * time.Second
)

// checkForUpdate looks for a newer release in the background, at most once a
// day, and sends a notice to print after the TUI closes ("" when there is
// none). It never blocks startup, and it is off in demo mode (nil cache), for
// development builds, and when ACATAIL_NO_UPDATE_CHECK is set.
func checkForUpdate(ctx context.Context, c *diskCache, current, url string) <-chan string {
	notice := make(chan string, 1)
	if _, ok := parseRelease(current); c == nil || !ok || os.Getenv("ACATAIL_NO_UPDATE_CHECK") != "" {
		close(notice)
		return notice
	}
	go func() {
		defer close(notice)
		latest, ok := cacheGet[string](c, "latest-release", updateCheckEvery)
		if !ok {
			ctx, cancel := context.WithTimeout(ctx, updateCheckWithin)
			defer cancel()
			// An empty result is cached too, so an offline machine tries once a day.
			latest = fetchLatestRelease(ctx, url, current)
			cachePut(c, "latest-release", latest)
		}
		if newerRelease(latest, current) {
			notice <- fmt.Sprintf("acatail %s is available (you have %s). %s", latest, current, upgradeHint())
		}
	}()
	return notice
}

func fetchLatestRelease(ctx context.Context, url, current string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "acatail/"+current)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var release struct {
		TagName string `json:"tag_name"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&release) != nil {
		return ""
	}
	return release.TagName
}

// parseRelease reads a release tag such as v1.2.3. Pre-releases and Go
// pseudo-versions are not releases.
func parseRelease(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func newerRelease(latest, current string) bool {
	l, okL := parseRelease(latest)
	c, okC := parseRelease(current)
	if !okL || !okC {
		return false
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

// upgradeHint names the upgrade command for the way acatail was installed.
func upgradeHint() string {
	exe, err := os.Executable()
	if err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
	}
	switch {
	case strings.Contains(exe, "/Cellar/"):
		return "Run: brew upgrade acatail"
	case strings.Contains(exe, "aquaproj"):
		return "Update nitaking/acatail in aqua.yaml."
	default:
		return "Download: https://github.com/nitaking/acatail/releases/latest"
	}
}
