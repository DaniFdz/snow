package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func tarGz(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func assetName(version string) string {
	return fmt.Sprintf("%s_%s_%s_%s.tar.gz", updateTool, version, runtime.GOOS, runtime.GOARCH)
}

// releaseServer serves a fake /releases/latest plus the files a release carries.
func releaseServer(t *testing.T, tag string, files map[string][]byte) (*httptest.Server, *int32) {
	t.Helper()
	var downloads int32
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/"+updateRepo+"/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		type asset struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		}
		var assets []asset
		for name := range files {
			assets = append(assets, asset{Name: name, URL: srv.URL + "/assets/" + name})
		}
		json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "assets": assets})
	})
	mux.HandleFunc("/assets/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/assets/")
		body, ok := files[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		atomic.AddInt32(&downloads, 1)
		w.Write(body)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &downloads
}

func setVersion(t *testing.T, v string) {
	t.Helper()
	old := version
	version = v
	t.Cleanup(func() { version = old })
}

func installTarget(t *testing.T) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), updateTool)
	if err := os.WriteFile(target, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	return target
}

func TestUpdateReplacesTheBinary(t *testing.T) {
	setVersion(t, "0.1.0")
	archive := tarGz(t, updateTool, []byte("new binary"))
	sum := sha256.Sum256(archive)
	name := assetName("0.2.0")
	srv, _ := releaseServer(t, "v0.2.0", map[string][]byte{
		name:            archive,
		"checksums.txt": []byte(hex.EncodeToString(sum[:]) + "  " + name + "\n"),
	})
	target := installTarget(t)

	var out bytes.Buffer
	u := &updater{client: srv.Client(), api: srv.URL, exe: target}
	if err := u.run(context.Background(), &options{}, &out); err != nil {
		t.Fatalf("update: %v\n%s", err, out.String())
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new binary" {
		t.Fatalf("binary not replaced, got %q", got)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o755 {
		t.Fatalf("mode = %o, want 755", perm)
	}
	for _, want := range []string{"0.1.0 -> 0.2.0", "sha256 ok", "installed " + target} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}
	if leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(target), "."+updateTool+".update-*")); len(leftovers) != 0 {
		t.Errorf("temporary files left behind: %v", leftovers)
	}
}

func TestUpdateWhenCurrentDoesNothing(t *testing.T) {
	setVersion(t, "0.2.0")
	archive := tarGz(t, updateTool, []byte("new binary"))
	srv, downloads := releaseServer(t, "v0.2.0", map[string][]byte{assetName("0.2.0"): archive})
	target := installTarget(t)

	var out bytes.Buffer
	u := &updater{client: srv.Client(), api: srv.URL, exe: target}
	if err := u.run(context.Background(), &options{}, &out); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "old binary" {
		t.Fatalf("binary was replaced while current: %q", got)
	}
	if n := atomic.LoadInt32(downloads); n != 0 {
		t.Fatalf("downloaded %d assets while already current", n)
	}
	if !strings.Contains(out.String(), "is up to date") {
		t.Errorf("output = %q", out.String())
	}
}

func TestUpdateForceReinstallsCurrentVersion(t *testing.T) {
	setVersion(t, "0.2.0")
	archive := tarGz(t, updateTool, []byte("reinstalled"))
	sum := sha256.Sum256(archive)
	name := assetName("0.2.0")
	srv, _ := releaseServer(t, "v0.2.0", map[string][]byte{
		name:            archive,
		"checksums.txt": []byte(hex.EncodeToString(sum[:]) + "  " + name + "\n"),
	})
	target := installTarget(t)

	var out bytes.Buffer
	u := &updater{client: srv.Client(), api: srv.URL, exe: target}
	if err := u.run(context.Background(), &options{updateForce: true}, &out); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "reinstalled" {
		t.Fatalf("binary = %q", got)
	}
}

func TestUpdateCheckDoesNotInstall(t *testing.T) {
	setVersion(t, "0.1.0")
	srv, _ := releaseServer(t, "v0.2.0", map[string][]byte{assetName("0.2.0"): tarGz(t, updateTool, []byte("x"))})
	target := installTarget(t)

	var out bytes.Buffer
	u := &updater{client: srv.Client(), api: srv.URL, exe: target}
	if err := u.run(context.Background(), &options{updateCheck: true}, &out); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "old binary" {
		t.Fatal("--check replaced the binary")
	}
	if !strings.Contains(out.String(), "0.1.0 -> 0.2.0 is available") {
		t.Errorf("output = %q", out.String())
	}

	var js bytes.Buffer
	if err := u.run(context.Background(), &options{updateCheck: true, asJSON: true}, &js); err != nil {
		t.Fatal(err)
	}
	var report struct {
		Current         string `json:"current"`
		Latest          string `json:"latest"`
		UpdateAvailable bool   `json:"update_available"`
	}
	if err := json.Unmarshal(js.Bytes(), &report); err != nil {
		t.Fatalf("json output: %v (%q)", err, js.String())
	}
	if report.Current != "0.1.0" || report.Latest != "0.2.0" || !report.UpdateAvailable {
		t.Fatalf("json report = %+v", report)
	}
}

func TestUpdateRejectsABadChecksum(t *testing.T) {
	setVersion(t, "0.1.0")
	name := assetName("0.2.0")
	srv, _ := releaseServer(t, "v0.2.0", map[string][]byte{
		name:            tarGz(t, updateTool, []byte("new binary")),
		"checksums.txt": []byte(strings.Repeat("0", 64) + "  " + name + "\n"),
	})
	target := installTarget(t)

	u := &updater{client: srv.Client(), api: srv.URL, exe: target}
	err := u.run(context.Background(), &options{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err = %v, want a checksum mismatch", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "old binary" {
		t.Fatalf("a bad checksum still installed something: %q", got)
	}
}

func TestUpdateRefusesADevBuild(t *testing.T) {
	setVersion(t, "dev")
	u := &updater{client: http.DefaultClient, api: "http://127.0.0.1:1", exe: filepath.Join(t.TempDir(), updateTool)}
	err := u.run(context.Background(), &options{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "not a release build") {
		t.Fatalf("err = %v, want a refusal for a dev build", err)
	}
}

func TestUpdateCheckOnADevBuildStillReports(t *testing.T) {
	setVersion(t, "dev")
	srv, _ := releaseServer(t, "v0.2.0", map[string][]byte{assetName("0.2.0"): tarGz(t, updateTool, []byte("x"))})
	var out bytes.Buffer
	u := &updater{client: srv.Client(), api: srv.URL, exe: filepath.Join(t.TempDir(), updateTool)}
	if err := u.run(context.Background(), &options{updateCheck: true}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "not a release build") || !strings.Contains(out.String(), "v0.2.0") {
		t.Errorf("output = %q", out.String())
	}
}

func TestUpdateWithNoReleases(t *testing.T) {
	setVersion(t, "0.1.0")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	u := &updater{client: srv.Client(), api: srv.URL, exe: filepath.Join(t.TempDir(), updateTool)}
	err := u.run(context.Background(), &options{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "no published release yet") {
		t.Fatalf("err = %v", err)
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.2.0", -1},
		{"0.2.0", "0.1.0", 1},
		{"1.10.0", "1.9.9", 1},
		{"0.1", "0.1.0", 0},
		{"v0.1.0", "0.1.0", 0},
		{"0.2.0-rc1", "0.2.0", -1},
		{"0.2.0", "0.2.0-rc1", 1},
		{"dev", "0.1.0", -1},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestIsReleaseVersion(t *testing.T) {
	for v, want := range map[string]bool{
		"0.1.0": true, "v1.2.3": true, "1.0.0-rc1": true,
		"dev": false, "": false, "0.1.x": false, "0..1": false,
	} {
		if got := isReleaseVersion(v); got != want {
			t.Errorf("isReleaseVersion(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestBinaryFromTarGz(t *testing.T) {
	archive := tarGz(t, "other", []byte("nope"))
	if _, err := binaryFromTarGz(archive, updateTool); err == nil || !strings.Contains(err.Error(), "no "+updateTool) {
		t.Fatalf("err = %v", err)
	}
	if _, err := binaryFromTarGz([]byte("not gzip"), updateTool); err == nil {
		t.Fatal("accepted a non-gzip archive")
	}
	ok := tarGz(t, "sub/dir/"+updateTool, []byte("payload"))
	got, err := binaryFromTarGz(ok, updateTool)
	if err != nil || string(got) != "payload" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestChecksumFor(t *testing.T) {
	sums := []byte("# comment\nabc123 *snow_1.0.0_linux_amd64.tar.gz\n")
	got, err := checksumFor(sums, "snow_1.0.0_linux_amd64.tar.gz")
	if err != nil || got != "abc123" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := checksumFor(sums, "missing.tar.gz"); err == nil {
		t.Fatal("missing entry was accepted")
	}
}
