package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Self-update from GitHub releases.
//
// .github/workflows/release.yml publishes, for every v* tag:
//
//	snow_<version>_<os>_<arch>.tar.gz   the binary, built with -X main.version=<tag minus v>
//	checksums.txt                      sha256 of each archive
//
// update reads /releases/latest, picks the archive for this OS and arch, verifies
// its sha256 against checksums.txt, and atomically replaces the running binary.
// Nothing is installed unless the checksum matches.
const (
	updateTool = "snow"
	updateRepo = "DaniFdz/snow-cli"
)

// githubAPI is a variable so tests can point it at an httptest server.
var githubAPI = "https://api.github.com"

// errNoRelease means the repository has no published release yet.
var errNoRelease = errors.New("no published release")

type updater struct {
	client *http.Client
	api    string // override for tests; empty means githubAPI
	exe    string // override for tests; empty means the running executable
}

type release struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func runUpdate(ctx context.Context, opts *options, args []string, stdout, _ io.Writer) error {
	if len(args) > 0 {
		return fmt.Errorf("update takes no operands")
	}
	u := &updater{client: &http.Client{Timeout: 2 * time.Minute}}
	return u.run(ctx, opts, stdout)
}

func (u *updater) run(ctx context.Context, opts *options, out io.Writer) error {
	if runtime.GOOS == "windows" {
		return fmt.Errorf("update cannot replace a running windows executable; download the release archive instead")
	}
	current := strings.TrimSpace(version)
	releaseBuild := isReleaseVersion(current)
	if !releaseBuild && !opts.updateCheck && !opts.updateForce {
		return fmt.Errorf("this %s is not a release build (version %q): install one with scripts/install.sh, or pass --force to replace it anyway", updateTool, current)
	}

	rel, err := u.latestRelease(ctx)
	if err != nil {
		if errors.Is(err, errNoRelease) {
			return fmt.Errorf("%s has no published release yet: a v* tag on main creates one", updateRepo)
		}
		return err
	}
	latest := releaseVersion(rel.TagName)
	available := releaseBuild && compareVersions(current, latest) < 0

	if opts.updateCheck {
		if opts.asJSON {
			return json.NewEncoder(out).Encode(map[string]any{
				"current":          current,
				"latest":           latest,
				"update_available": available,
			})
		}
		switch {
		case !releaseBuild:
			fmt.Fprintf(out, "this %s is not a release build (version %q); latest release is %s\n", updateTool, current, rel.TagName)
		case available:
			fmt.Fprintf(out, "%s %s -> %s is available (latest release %s)\n", updateTool, current, latest, rel.TagName)
		default:
			fmt.Fprintf(out, "%s %s is up to date (latest release %s)\n", updateTool, current, rel.TagName)
		}
		return nil
	}

	if !available && !opts.updateForce {
		if opts.asJSON {
			return json.NewEncoder(out).Encode(map[string]any{
				"from": current, "to": latest, "updated": false,
			})
		}
		fmt.Fprintf(out, "%s %s is up to date (latest release %s)\n", updateTool, current, rel.TagName)
		return nil
	}

	asset := fmt.Sprintf("%s_%s_%s_%s.tar.gz", updateTool, latest, runtime.GOOS, runtime.GOARCH)
	archiveURL, ok := rel.asset(asset)
	if !ok {
		return fmt.Errorf("release %s has no %s (assets: %s)", rel.TagName, asset, strings.Join(rel.assetNames(), ", "))
	}
	sumsURL, ok := rel.asset("checksums.txt")
	if !ok {
		return fmt.Errorf("release %s has no checksums.txt; refusing to install an unverified binary", rel.TagName)
	}

	archive, err := u.get(ctx, archiveURL)
	if err != nil {
		return fmt.Errorf("download %s: %w", asset, err)
	}
	sums, err := u.get(ctx, sumsURL)
	if err != nil {
		return fmt.Errorf("download checksums.txt: %w", err)
	}
	want, err := checksumFor(sums, asset)
	if err != nil {
		return err
	}
	got := sha256.Sum256(archive)
	if !strings.EqualFold(want, hex.EncodeToString(got[:])) {
		return fmt.Errorf("checksum mismatch for %s: checksums.txt says %s, the download is %s — nothing was installed",
			asset, want, hex.EncodeToString(got[:]))
	}

	binary, err := binaryFromTarGz(archive, updateTool)
	if err != nil {
		return fmt.Errorf("%s: %w", asset, err)
	}
	target, err := u.exePath()
	if err != nil {
		return err
	}
	if err := installBinary(target, binary); err != nil {
		return err
	}

	if opts.asJSON {
		return json.NewEncoder(out).Encode(map[string]any{
			"from": current, "to": latest, "updated": true, "path": target,
		})
	}
	fmt.Fprintf(out, "%s %s -> %s\n", updateTool, current, latest)
	fmt.Fprintf(out, "  %s (%s, sha256 ok)\n", asset, humanBytes(int64(len(archive))))
	fmt.Fprintf(out, "  installed %s\n", target)
	return nil
}

func (u *updater) apiBase() string {
	if u.api != "" {
		return strings.TrimSuffix(u.api, "/")
	}
	return strings.TrimSuffix(githubAPI, "/")
}

func (u *updater) exePath() (string, error) {
	if u.exe != "" {
		return u.exe, nil
	}
	p, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("cannot locate this binary: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved, nil
	}
	return p, nil
}

func (u *updater) latestRelease(ctx context.Context) (*release, error) {
	body, err := u.get(ctx, u.apiBase()+"/repos/"+updateRepo+"/releases/latest")
	if errors.Is(err, errNotFound) {
		return nil, errNoRelease
	}
	if err != nil {
		return nil, fmt.Errorf("look up the latest release: %w", err)
	}
	var rel release
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, fmt.Errorf("read the release metadata: %w", err)
	}
	if rel.TagName == "" {
		return nil, fmt.Errorf("release metadata has no tag_name")
	}
	return &rel, nil
}

// errNotFound is a 404 from the API, which for /releases/latest means no releases.
var errNotFound = errors.New("not found")

func (u *updater) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", updateTool+"-cli self-update")
	req.Header.Set("Accept", "application/vnd.github+json")
	if token := githubToken(); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: %s", errNotFound, url)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 128<<20))
}

func githubToken() string {
	for _, key := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}

func (r *release) asset(name string) (string, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a.URL, true
		}
	}
	return "", false
}

func (r *release) assetNames() []string {
	names := make([]string, 0, len(r.Assets))
	for _, a := range r.Assets {
		names = append(names, a.Name)
	}
	return names
}

// releaseVersion turns a tag into the version the binary reports: v0.2.0 -> 0.2.0.
func releaseVersion(tag string) string {
	return strings.TrimPrefix(strings.TrimSpace(tag), "v")
}

// isReleaseVersion reports whether v looks like the version of a release build,
// so a `go build` or `go install` binary (version "dev") is never overwritten.
func isReleaseVersion(v string) bool {
	v = releaseVersion(v)
	if v == "" || v == "dev" {
		return false
	}
	core, _, _ := strings.Cut(v, "-")
	for _, field := range strings.Split(core, ".") {
		if field == "" {
			return false
		}
		for _, r := range field {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

// compareVersions orders two versions by their numeric fields; a pre-release
// (0.2.0-rc1) sorts below its release (0.2.0).
func compareVersions(a, b string) int {
	pa, sa := semverFields(a)
	pb, sb := semverFields(b)
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		x, y := at(pa, i), at(pb, i)
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case sa == sb:
		return 0
	case sa == "":
		return 1
	case sb == "":
		return -1
	case sa > sb:
		return 1
	default:
		return -1
	}
}

func semverFields(v string) ([]int, string) {
	core, suffix, _ := strings.Cut(releaseVersion(v), "-")
	fields := make([]int, 0, 3)
	for _, part := range strings.Split(core, ".") {
		n, _ := strconv.Atoi(strings.TrimSpace(part))
		fields = append(fields, n)
	}
	return fields, suffix
}

func at(fields []int, i int) int {
	if i < len(fields) {
		return fields[i]
	}
	return 0
}

// checksumFor reads the sha256 of name out of a sha256sum-style checksums.txt.
func checksumFor(sums []byte, name string) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 2 {
			continue
		}
		if strings.TrimPrefix(fields[1], "*") == name {
			return strings.ToLower(fields[0]), nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("read checksums.txt: %w", err)
	}
	return "", fmt.Errorf("checksums.txt has no entry for %s — nothing was installed", name)
}

func binaryFromTarGz(archive []byte, name string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("not a gzip archive: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("archive contains no %s", name)
		}
		if err != nil {
			return nil, fmt.Errorf("read archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg || filepath.Base(hdr.Name) != name {
			continue
		}
		if hdr.Size > 128<<20 {
			return nil, fmt.Errorf("%s in the archive is %d bytes, far larger than a release binary", name, hdr.Size)
		}
		return io.ReadAll(io.LimitReader(tr, 128<<20))
	}
}

// installBinary writes the new binary beside the old one and renames over it, so
// a failed write never leaves a truncated executable. Renaming over a running
// binary is safe on linux and macOS.
func installBinary(target string, binary []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(target)+".update-*")
	if err != nil {
		return fmt.Errorf("cannot write to %s: %w (install into a writable directory, or rerun as its owner)", dir, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(binary); err != nil {
		tmp.Close()
		return fmt.Errorf("write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmpName, err)
	}
	if err := os.Chmod(tmpName, 0o755); err != nil {
		return fmt.Errorf("chmod %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, target); err != nil {
		return fmt.Errorf("replace %s: %w", target, err)
	}
	return nil
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 3; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTP"[exp])
}
