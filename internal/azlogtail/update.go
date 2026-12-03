package azlogtail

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

// releaseSource is where releases come from; tests point it at a local server.
type releaseSource struct{ latestURL, downloadURL string }

var githubReleases = releaseSource{
	latestURL:   "https://api.github.com/repos/nitaking/azlogtail/releases/latest",
	downloadURL: "https://github.com/nitaking/azlogtail/releases/download",
}

const (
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
			name := invokedName()
			notice <- fmt.Sprintf("%s %s is available (you have %s). %s", name, latest, current, currentInstall().upgradeCommand(name))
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
	req.Header.Set("User-Agent", commandName+"/"+current)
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

// installMethod is how this binary was installed, which decides how to
// upgrade it.
type installMethod int

const (
	installUnknown installMethod = iota // a release binary behind a symlink we don't recognize
	installManual                       // a release binary placed by hand; acatail upgrade replaces it
	installHomebrew
	installMalt
	installAqua
	installGo // go install, or a local build
)

// detectInstall reads the method from where the binary lives. Release builds
// set releaseVersion; go install and local builds don't.
func detectInstall(exe string, release bool) installMethod {
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		resolved = exe
	}
	switch {
	case strings.Contains(resolved, "/malt/"):
		return installMalt // Malt also uses a Cellar, so check it first
	case strings.Contains(resolved, "/Cellar/"):
		return installHomebrew
	case strings.Contains(resolved, "aquaproj"):
		return installAqua
	case !release:
		return installGo
	case isSymlink(exe):
		return installUnknown
	default:
		return installManual
	}
}

func (m installMethod) upgradeCommand(name string) string {
	switch m {
	case installHomebrew:
		return "Run: brew upgrade " + name
	case installMalt:
		return "Run: malt tap --refresh nitaking/tap && malt upgrade " + name
	case installAqua:
		pkg := "nitaking/acatail"
		if name == commandName {
			pkg += "/azlogtail"
		}
		return "Update " + pkg + " in aqua.yaml, then run: aqua install"
	case installGo:
		pkg := "github.com/nitaking/acatail"
		if name == commandName {
			pkg += "/cmd/azlogtail"
		}
		return "Run: go install " + pkg + "@latest"
	case installManual:
		return "Run: " + name + " upgrade"
	default:
		return "Download: https://github.com/nitaking/azlogtail/releases/latest"
	}
}

func migrationNotice(method installMethod) string {
	const renamed = "acatail is now azlogtail. "
	switch method {
	case installManual:
		return renamed + "Run: acatail migrate"
	case installHomebrew:
		return renamed + "Run: brew install nitaking/tap/azlogtail"
	case installMalt:
		return renamed + "Run: malt tap --refresh nitaking/tap && malt install nitaking/tap/azlogtail"
	case installAqua:
		return renamed + "Use nitaking/acatail/azlogtail in aqua.yaml and run: aqua install"
	case installGo:
		return renamed + method.upgradeCommand(commandName)
	default:
		return renamed + "Download: https://github.com/nitaking/azlogtail/releases/latest"
	}
}

func isSymlink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

func currentInstall() installMethod {
	exe, err := os.Executable()
	if err != nil {
		return installUnknown
	}
	return detectInstall(exe, releaseVersion != "")
}
