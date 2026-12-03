package azlogtail

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const maxDownload = 64 << 20 // release archives are about 5 MiB

// upgrade replaces a binary installed from GitHub Releases with the latest
// release. Binaries installed another way are left alone, and the command for
// that way is printed instead.
func upgrade(ctx context.Context, src releaseSource, current string, out io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return upgradeAt(ctx, src, current, exe, currentInstall(), out)
}

func upgradeAt(ctx context.Context, src releaseSource, current, exe string, method installMethod, out io.Writer) error {
	name := commandName
	if filepath.Base(exe) == legacyName {
		name = legacyName
	}
	if method != installManual {
		fmt.Fprintf(out, "%s upgrade replaces binaries installed from GitHub Releases only.\n%s\n", name, method.upgradeCommand(name))
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	latest := fetchLatestRelease(ctx, src.latestURL, current)
	if latest == "" {
		return errors.New("could not get the latest release from GitHub")
	}
	if !newerRelease(latest, current) {
		fmt.Fprintf(out, "%s %s is the latest release.\n", name, current)
		return nil
	}

	asset := fmt.Sprintf("%s_%s_%s.tar.gz", name, runtime.GOOS, runtime.GOARCH)
	base := src.downloadURL + "/" + latest + "/"
	// Fetch the archive and its checksum list at the same time.
	type result struct {
		data []byte
		err  error
	}
	sums := make(chan result, 1)
	go func() {
		data, err := download(ctx, base+"checksums.txt")
		sums <- result{data, err}
	}()
	archive, err := download(ctx, base+asset)
	if err != nil {
		return err
	}
	s := <-sums
	if s.err != nil {
		return s.err
	}
	if err := verifyChecksum(archive, s.data, asset); err != nil {
		return err
	}
	binary, err := extractBinary(archive, name)
	if err != nil {
		return err
	}
	if err := replaceFile(exe, binary); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("cannot write to %s; run sudo %s upgrade", filepath.Dir(exe), name)
		}
		return err
	}
	fmt.Fprintf(out, "Upgraded %s %s to %s.\n", name, current, latest)
	if name == legacyName {
		fmt.Fprintln(out, migrationNotice(method))
	}
	return nil
}

func migrate(out io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return migrateAt(exe, currentInstall(), out)
}

func migrateAt(exe string, method installMethod, out io.Writer) error {
	if method != installManual {
		fmt.Fprintln(out, migrationNotice(method))
		return nil
	}
	target := filepath.Join(filepath.Dir(exe), commandName)
	// A hard link adds a complete executable atomically and never overwrites
	// an existing installation. Future upgrades replace either file by rename.
	if err := os.Link(exe, target); err != nil {
		if errors.Is(err, fs.ErrExist) {
			fmt.Fprintf(out, "%s already exists. Run: azlogtail --version\n", target)
			return nil
		}
		return fmt.Errorf("install %s: %w", target, err)
	}
	fmt.Fprintf(out, "Installed %s. You can now run azlogtail. The acatail command still works.\n", target)
	return nil
}

func download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxDownload))
}

// verifyChecksum checks the archive against its line in checksums.txt
// ("<sha256>  <file name>").
func verifyChecksum(archive, checksums []byte, asset string) error {
	sum := sha256.Sum256(archive)
	got := hex.EncodeToString(sum[:])
	lines := bufio.NewScanner(bytes.NewReader(checksums))
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == asset {
			if fields[0] != got {
				return fmt.Errorf("checksum mismatch for %s; nothing was replaced", asset)
			}
			return nil
		}
	}
	return fmt.Errorf("no checksum for %s; nothing was replaced", asset)
}

func extractBinary(archive []byte, name string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	r := tar.NewReader(gz)
	for {
		h, err := r.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("the release archive has no %s binary", name)
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && filepath.Base(h.Name) == name {
			return io.ReadAll(io.LimitReader(r, maxDownload))
		}
	}
}

// replaceFile writes the new binary next to the old one, then renames it over
// the old one, so an interrupted upgrade never leaves a half-written binary.
func replaceFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".acatail-upgrade-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr, os.Chmod(tmp.Name(), 0o755)); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}
