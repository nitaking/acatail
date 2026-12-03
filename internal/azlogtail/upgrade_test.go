package azlogtail

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeRelease serves v0.5.0 with an archive holding binary, and a checksum
// list that says sum for it.
func fakeRelease(t *testing.T, name string, binary []byte, sum func(archive []byte) string) releaseSource {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(binary)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	tw.Write(binary)
	tw.Close()
	gz.Close()
	archive := buf.Bytes()
	asset := fmt.Sprintf("%s_%s_%s.tar.gz", name, runtime.GOOS, runtime.GOARCH)
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"tag_name": "v0.5.0"}`) })
	mux.HandleFunc("/download/v0.5.0/"+asset, func(w http.ResponseWriter, r *http.Request) { w.Write(archive) })
	mux.HandleFunc("/download/v0.5.0/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n", sum(archive), asset)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return releaseSource{latestURL: server.URL + "/latest", downloadURL: server.URL + "/download"}
}

func TestUpgradeReplacesVerifiedReleaseBinary(t *testing.T) {
	for _, name := range []string{commandName, legacyName} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			src := fakeRelease(t, name, []byte("new binary"), func(a []byte) string {
				s := sha256.Sum256(a)
				return hex.EncodeToString(s[:])
			})
			exe := filepath.Join(t.TempDir(), name)
			os.WriteFile(exe, []byte("old binary"), 0o755)
			var out strings.Builder

			// Act
			err := upgradeAt(context.Background(), src, "v0.4.0", exe, installManual, &out)

			// Assert
			got, _ := os.ReadFile(exe)
			if err != nil || string(got) != "new binary" {
				t.Fatalf("binary = %q, err = %v", got, err)
			}
			if !strings.Contains(out.String(), "Upgraded "+name+" v0.4.0 to v0.5.0") {
				t.Errorf("output = %q", out.String())
			}
		})
	}
}

func TestUpgradeKeepsBinaryWhenChecksumDiffers(t *testing.T) {
	// Arrange
	src := fakeRelease(t, legacyName, []byte("tampered binary"), func([]byte) string { return strings.Repeat("0", 64) })
	exe := filepath.Join(t.TempDir(), "acatail")
	os.WriteFile(exe, []byte("old binary"), 0o755)

	// Act
	err := upgradeAt(context.Background(), src, "v0.4.0", exe, installManual, io.Discard)

	// Assert
	got, _ := os.ReadFile(exe)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") || string(got) != "old binary" {
		t.Fatalf("binary = %q, err = %v", got, err)
	}
}

func TestMigrateAddsNewCommandWithoutReplacingEitherInstall(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	old, newPath := filepath.Join(dir, legacyName), filepath.Join(dir, commandName)
	if err := os.WriteFile(old, []byte("legacy release"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Act: install the new name, update it independently, then retry migration.
	if err := migrateAt(old, installManual, io.Discard); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(newPath)
	if err != nil || string(original) != "legacy release" {
		t.Fatalf("initial migration: %q, %v", original, err)
	}
	if err := replaceFile(newPath, []byte("newer release")); err != nil {
		t.Fatal(err)
	}
	if err := migrateAt(old, installManual, io.Discard); err != nil {
		t.Fatal(err)
	}

	// Assert
	legacy, _ := os.ReadFile(old)
	current, _ := os.ReadFile(newPath)
	if string(legacy) != "legacy release" || string(current) != "newer release" {
		t.Fatalf("legacy = %q, current = %q", legacy, current)
	}
}

func TestUpgradeLeavesPackageManagerInstallsAlone(t *testing.T) {
	// Arrange
	exe := filepath.Join(t.TempDir(), "acatail")
	os.WriteFile(exe, []byte("old binary"), 0o755)
	var out strings.Builder

	// Act
	err := upgradeAt(context.Background(), releaseSource{}, "v0.4.0", exe, installHomebrew, &out)

	// Assert
	got, _ := os.ReadFile(exe)
	if err != nil || string(got) != "old binary" || !strings.Contains(out.String(), "brew upgrade acatail") {
		t.Fatalf("binary = %q, output = %q, err = %v", got, out.String(), err)
	}
}

func TestDetectInstall(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	cases := map[string]struct {
		path    string
		release bool
		want    installMethod
	}{
		"Homebrew": {"/opt/homebrew/Cellar/acatail/0.4.0/bin/acatail", true, installHomebrew},
		"Malt":     {"/opt/malt/Cellar/acatail/0.4.0/bin/acatail", true, installMalt},
		"aqua":     {"/home/me/.local/share/aquaproj-aqua/pkgs/github_release/acatail", true, installAqua},
		"go":       {"/home/me/go/bin/acatail", false, installGo},
		"manual":   {filepath.Join(dir, "acatail"), true, installManual},
	}

	for name, c := range cases {
		// Act
		got := detectInstall(c.path, c.release)

		// Assert
		if got != c.want {
			t.Errorf("%s: detectInstall(%q) = %v, want %v", name, c.path, got, c.want)
		}
	}
}
