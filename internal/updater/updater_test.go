package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xZz404/SoloPanel/internal/xray"
)

func TestParseDGSTAndChecksums(t *testing.T) {
	digests, err := ParseDGST([]byte("MD5= abc\nSHA1=def\nSHA2-256= ABCDEF\n"))
	if err != nil {
		t.Fatalf("ParseDGST: %v", err)
	}
	if digests["SHA2-256"] != "abcdef" {
		t.Fatalf("SHA2-256 = %q", digests["SHA2-256"])
	}
	if _, err := ParseDGST([]byte("nothing useful")); err == nil {
		t.Fatal("empty dgst accepted")
	}
	hash := strings.Repeat("a", 64)
	checksums := ParseChecksums([]byte(fmt.Sprintf("%s  spl-linux-amd64\n%s *spl-linux-arm64\n", hash, strings.Repeat("b", 64))))
	if checksums["spl-linux-amd64"] != hash || checksums["spl-linux-arm64"] != strings.Repeat("b", 64) {
		t.Fatalf("checksums = %#v", checksums)
	}
}

func TestResolveGeoSource(t *testing.T) {
	source, err := ResolveGeoSource("loyalsoldier", "", "")
	if err != nil || !strings.Contains(source.GeoIPURL, "Loyalsoldier") {
		t.Fatalf("loyalsoldier = %#v, %v", source, err)
	}
	source, err = ResolveGeoSource("v2fly", "", "")
	if err != nil || !strings.Contains(source.GeoSiteURL, "dlc.dat") {
		t.Fatalf("v2fly = %#v, %v", source, err)
	}
	source, err = ResolveGeoSource("custom", "https://example.com/geoip.dat", "https://example.com/geosite.dat")
	if err != nil || source.Name != "custom" {
		t.Fatalf("custom = %#v, %v", source, err)
	}
	if _, err := ResolveGeoSource("custom", "", "https://example.com/geosite.dat"); err == nil {
		t.Fatal("custom source without geoip URL accepted")
	}
	if _, err := ResolveGeoSource("custom", "ftp://example.com/geoip.dat", "https://example.com/geosite.dat"); err == nil {
		t.Fatal("non-http URL accepted")
	}
	if _, err := ResolveGeoSource("missing", "", ""); err == nil {
		t.Fatal("unknown source accepted")
	}
}

func TestAssetForArch(t *testing.T) {
	if got, err := CoreAssetForArch("amd64"); err != nil || got != "Xray-linux-64.zip" {
		t.Fatalf("CoreAssetForArch(amd64) = %q, %v", got, err)
	}
	if got, err := CoreAssetForArch("arm64"); err != nil || got != "Xray-linux-arm64-v8a.zip" {
		t.Fatalf("CoreAssetForArch(arm64) = %q, %v", got, err)
	}
	if _, err := CoreAssetForArch("386"); err == nil {
		t.Fatal("unsupported arch accepted")
	}
	if got, err := SelfAssetForArch("amd64"); err != nil || got != "spl-linux-amd64" {
		t.Fatalf("SelfAssetForArch = %q, %v", got, err)
	}
}

func makeZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range files {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o755)
		entry, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatalf("create zip entry: %v", err)
		}
		if _, err := entry.Write(content); err != nil {
			t.Fatalf("write zip entry: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buffer.Bytes()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeFile(t *testing.T, path string, content []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, content, mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestUpdateCoreDownloadsVerifiesAndTests(t *testing.T) {
	script := []byte("#!/bin/sh\ncase \"$1\" in\nversion) echo 'Xray 9.9.9 (test)' ;;\nrun) echo 'Configuration OK.' ;;\n*) exit 1 ;;\nesac\n")
	archive := makeZip(t, map[string][]byte{"xray": script, "geoip.dat": []byte("ignored")})
	digest := "SHA2-256=" + sha256Hex(archive) + "\n"

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/XTLS/Xray-core/releases/latest":
			release := Release{
				TagName: "v9.9.9",
				Assets: []Asset{
					{Name: "Xray-linux-64.zip", DownloadURL: server.URL + "/xray.zip"},
					{Name: "Xray-linux-64.zip.dgst", DownloadURL: server.URL + "/xray.dgst"},
				},
			}
			_ = json.NewEncoder(w).Encode(release)
		case "/xray.zip":
			_, _ = w.Write(archive)
		case "/xray.dgst":
			_, _ = io.WriteString(w, digest)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	xrayPath := filepath.Join(dir, "xray")
	writeFile(t, xrayPath, []byte("old-xray"), 0o755)
	configPath := filepath.Join(dir, "config.json")
	writeFile(t, configPath, []byte("{}"), 0o600)
	geoDir := filepath.Join(dir, "geo")

	updater := &Updater{
		HTTP:       server.Client(),
		APIBase:    server.URL,
		XrayPath:   xrayPath,
		ConfigPath: configPath,
		GeoDir:     geoDir,
		Arch:       "amd64",
	}
	result, err := updater.UpdateCore(context.Background(), "1.0.0", false, nil)
	if err != nil {
		t.Fatalf("UpdateCore: %v", err)
	}
	if !result.Updated || result.Version != "9.9.9" {
		t.Fatalf("result = %#v", result)
	}
	installed, err := os.ReadFile(xrayPath)
	if err != nil {
		t.Fatalf("read installed xray: %v", err)
	}
	if !bytes.Equal(installed, script) {
		t.Fatalf("installed xray differs from archive content")
	}
	info, err := os.Stat(xrayPath)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("installed mode = %v, %v", info.Mode(), err)
	}
	backup, err := os.ReadFile(xrayPath + ".bak")
	if err != nil || string(backup) != "old-xray" {
		t.Fatalf("backup = %q, %v", backup, err)
	}

	unchanged, err := updater.UpdateCore(context.Background(), "9.9.9", false, nil)
	if err != nil {
		t.Fatalf("UpdateCore same version: %v", err)
	}
	if unchanged.Updated {
		t.Fatal("same version was reported as updated")
	}
}

func TestUpdateCoreRejectsBadChecksum(t *testing.T) {
	archive := makeZip(t, map[string][]byte{"xray": []byte("#!/bin/sh\nexit 0\n")})
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/XTLS/Xray-core/releases/latest":
			_ = json.NewEncoder(w).Encode(Release{
				TagName: "v2.0.0",
				Assets: []Asset{
					{Name: "Xray-linux-64.zip", DownloadURL: server.URL + "/xray.zip"},
					{Name: "Xray-linux-64.zip.dgst", DownloadURL: server.URL + "/xray.dgst"},
				},
			})
		case "/xray.zip":
			_, _ = w.Write(archive)
		case "/xray.dgst":
			_, _ = io.WriteString(w, "SHA2-256="+strings.Repeat("0", 64)+"\n")
		}
	}))
	defer server.Close()
	updater := &Updater{HTTP: server.Client(), APIBase: server.URL, XrayPath: filepath.Join(t.TempDir(), "xray"), ConfigPath: filepath.Join(t.TempDir(), "config.json"), Arch: "amd64"}
	if _, err := updater.UpdateCore(context.Background(), "1.0.0", false, nil); err == nil {
		t.Fatal("bad SHA-256 was accepted")
	}
}

func TestUpdateGeoDownloadsValidatesAndInstalls(t *testing.T) {
	geoIP := bytes.Repeat([]byte("I"), 4096)
	geoSite := bytes.Repeat([]byte("S"), 4096)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/geoip.dat":
			_, _ = w.Write(geoIP)
		case "/geosite.dat":
			_, _ = w.Write(geoSite)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	fakeXray := filepath.Join(dir, "xray")
	writeFile(t, fakeXray, []byte("#!/bin/sh\nif [ \"$1\" = run ]; then echo 'Configuration OK.'; exit 0; fi\nexit 1\n"), 0o755)
	configPath := filepath.Join(dir, "config.json")
	writeFile(t, configPath, []byte("{}"), 0o600)
	geoDir := filepath.Join(dir, "geo")
	if err := os.MkdirAll(geoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(geoDir, "geoip.dat"), []byte("old-ip"), 0o644)
	writeFile(t, filepath.Join(geoDir, "geosite.dat"), []byte("old-site"), 0o644)
	updater := &Updater{
		HTTP:       server.Client(),
		Xray:       xray.New(fakeXray),
		XrayPath:   fakeXray,
		ConfigPath: configPath,
		GeoDir:     geoDir,
	}
	result, err := updater.UpdateGeo(context.Background(), GeoSource{
		Name:       "custom",
		GeoIPURL:   server.URL + "/geoip.dat",
		GeoSiteURL: server.URL + "/geosite.dat",
	}, false, nil)
	if err != nil {
		t.Fatalf("UpdateGeo: %v", err)
	}
	if result.GeoIPBytes != int64(len(geoIP)) || result.GeoSiteBytes != int64(len(geoSite)) {
		t.Fatalf("result = %#v", result)
	}
	installedIP, _ := os.ReadFile(filepath.Join(geoDir, "geoip.dat"))
	installedSite, _ := os.ReadFile(filepath.Join(geoDir, "geosite.dat"))
	if !bytes.Equal(installedIP, geoIP) || !bytes.Equal(installedSite, geoSite) {
		t.Fatal("geo files were not installed")
	}
	backup, _ := os.ReadFile(filepath.Join(geoDir, "geoip.dat.bak"))
	if string(backup) != "old-ip" {
		t.Fatalf("geo backup = %q", backup)
	}
}

func TestUpdateGeoRejectsTinyFiles(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "tiny")
	}))
	defer server.Close()
	updater := &Updater{HTTP: server.Client(), GeoDir: t.TempDir(), XrayPath: "xray", ConfigPath: "config.json"}
	if _, err := updater.UpdateGeo(context.Background(), GeoSource{Name: "custom", GeoIPURL: server.URL, GeoSiteURL: server.URL}, false, nil); err == nil {
		t.Fatal("tiny geo files were accepted")
	}
}

func TestUpdateSelf(t *testing.T) {
	newBinary := []byte("#!/bin/sh\necho new\n")
	checksum := fmt.Sprintf("%s  spl-linux-amd64\n", sha256Hex(newBinary))
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/releases/latest":
			_ = json.NewEncoder(w).Encode(Release{
				TagName: "v0.2.0",
				Assets: []Asset{
					{Name: "spl-linux-amd64", DownloadURL: server.URL + "/spl"},
					{Name: "spl-checksums.txt", DownloadURL: server.URL + "/checksums.txt"},
				},
			})
		case "/spl":
			_, _ = w.Write(newBinary)
		case "/checksums.txt":
			_, _ = io.WriteString(w, checksum)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	managerPath := filepath.Join(t.TempDir(), "spl")
	writeFile(t, managerPath, []byte("old-spl"), 0o755)
	updater := &Updater{HTTP: server.Client(), APIBase: server.URL, ManagerPath: managerPath, Arch: "amd64"}
	result, err := updater.UpdateSelf(context.Background(), "owner/repo", "v0.1.0", false, nil)
	if err != nil {
		t.Fatalf("UpdateSelf: %v", err)
	}
	if !result.Updated || result.Version != "v0.2.0" {
		t.Fatalf("result = %#v", result)
	}
	installed, err := os.ReadFile(managerPath)
	if err != nil || !bytes.Equal(installed, newBinary) {
		t.Fatalf("installed spl = %q, %v", installed, err)
	}
	backup, _ := os.ReadFile(managerPath + ".bak")
	if string(backup) != "old-spl" {
		t.Fatalf("backup = %q", backup)
	}
	unchanged, err := updater.UpdateSelf(context.Background(), "owner/repo", "v0.2.0", false, nil)
	if err != nil {
		t.Fatalf("UpdateSelf same version: %v", err)
	}
	if unchanged.Updated {
		t.Fatal("same version was updated")
	}
}
