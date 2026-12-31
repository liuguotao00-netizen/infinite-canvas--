package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		cur  string
		tgt  string
		want int
	}{
		{"2.1.0", "2.1.0", 0},
		{"v2.1.0", "2.1.0", 0},
		{"2.1.0", "2.2.0", -1},
		{"2.1.0", "2.1.1", -1},
		{"2.2.0", "2.1.9", 1},
		{"2.1.0-alpha.1", "2.1.0", -1},
		{"2.1.0", "2.1.0-rc.1", 1},
	}
	for _, tc := range cases {
		if got := CompareSemver(tc.cur, tc.tgt); got != tc.want {
			t.Errorf("CompareSemver(%q, %q) = %d, want %d", tc.cur, tc.tgt, got, tc.want)
		}
	}
}

func TestVerifySHA256AndExtractTarGz(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	payload := []byte("#!/bin/sh\necho mfn-bridge-test\n")
	if err := tw.WriteHeader(&tar.Header{
		Name: "mfn-bridge",
		Mode: 0o755,
		Size: int64(len(payload)),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	archiveName := ArtifactFilename("2.2.0", "darwin", "arm64")
	archivePath := filepath.Join(dir, archiveName)
	if err := os.WriteFile(archivePath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	checksums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), archiveName)

	if err := VerifySHA256(archivePath, archiveName, checksums); err != nil {
		t.Fatalf("VerifySHA256 valid file failed: %v", err)
	}
	if err := VerifySHA256(archivePath, archiveName, "0000000000000000  "+archiveName+"\n"); err == nil {
		t.Fatal("VerifySHA256 must fail on mismatched hash")
	}

	extracted, err := extractBinaryFromTarGz(archivePath, dir)
	if err != nil {
		t.Fatalf("extractBinaryFromTarGz failed: %v", err)
	}
	got, err := os.ReadFile(extracted)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("unexpected extracted payload: got=%q err=%v", got, err)
	}
}

func TestResolveReleaseAndFetchServerSkillVersion(t *testing.T) {
	checksums := "aaaaaaaaaaaaaaaa  mfn-bridge_2.1.0_linux_amd64.tar.gz\n" +
		"bbbbbbbbbbbbbbbb  mfn-bridge_2.3.0_linux_amd64.tar.gz\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/SHA256SUMS":
			_, _ = w.Write([]byte(checksums))
		case "/api/bridge/download/skill-bundle.json":
			_, _ = w.Write([]byte(`{"code":0,"data":{"version":"2.3.0"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	info, err := ResolveRelease(ctx, srv.URL+"/releases", "", "linux", "amd64")
	if err != nil {
		t.Fatalf("ResolveRelease failed: %v", err)
	}
	if info.Version != "2.3.0" || info.Filename != "mfn-bridge_2.3.0_linux_amd64.tar.gz" {
		t.Fatalf("unexpected release info: %+v", info)
	}

	ver, err := FetchServerSkillVersion(ctx, srv.URL)
	if err != nil || ver != "2.3.0" {
		t.Fatalf("FetchServerSkillVersion = (%q, %v), want (2.3.0, nil)", ver, err)
	}
}
