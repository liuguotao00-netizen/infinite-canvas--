package artifacts

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"mfncanvas/bridge/internal/protocol"
)

func TestRelativeURLAutoPrependsServerOriginForUploadAndDownload(t *testing.T) {
	payload := []byte("cross-device-artifact-content-2026")
	sum := sha256.Sum256(payload)
	sumHex := hex.EncodeToString(sum[:])

	var uploadedBytes []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/bridge/v1/artifacts/braf_rel_1/upload":
			if r.URL.Query().Get("token") != "mbup_rel_tok" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			raw, _ := io.ReadAll(r.Body)
			uploadedBytes = raw
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"id":         "braf_rel_1",
					"filename":   "result.zip",
					"mimeType":   "application/zip",
					"sizeBytes":  len(raw),
					"sha256":     sumHex,
					"resourceId": "res_rel_1",
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/bridge/v1/artifacts/braf_rel_1/download":
			if r.URL.Query().Get("sig") != "valid_sig" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(uploadedBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	srcFile := filepath.Join(t.TempDir(), "result.zip")
	if err := os.WriteFile(srcFile, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	// 1) UploadURL 为以 "/" 开头的相对路径，自动使用带尾斜杠的 serverOrigin 补全域名并成功上传
	upRes, err := UploadFile(ctx, srv.URL+"/", protocol.ArtifactRef{
		ArtifactID: "braf_rel_1",
		Filename:   "result.zip",
		UploadURL:  "/api/bridge/v1/artifacts/braf_rel_1/upload?token=mbup_rel_tok",
	}, srcFile, "application/zip")
	if err != nil {
		t.Fatalf("UploadFile with relative UploadURL failed: %v", err)
	}
	if upRes.ArtifactID != "braf_rel_1" || upRes.SHA256 != sumHex || !bytes.Equal(uploadedBytes, payload) {
		t.Fatalf("unexpected UploadFile result: %+v", upRes)
	}

	// 2) DownloadURL 为以 "/" 开头的相对路径，自动补全域名并下载校验 SHA-256 写入本地缓存
	homeDir := t.TempDir()
	cachedPath, err := DownloadToCache(ctx, homeDir, srv.URL+"/", protocol.ArtifactRef{
		ArtifactID:  "braf_rel_1",
		Filename:    "result.zip",
		SHA256:      sumHex,
		DownloadURL: "/api/bridge/v1/artifacts/braf_rel_1/download?sig=valid_sig",
	})
	if err != nil {
		t.Fatalf("DownloadToCache with relative DownloadURL failed: %v", err)
	}
	gotBytes, err := os.ReadFile(cachedPath)
	if err != nil || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("downloaded bytes mismatch: err=%v got=%q", err, string(gotBytes))
	}
}
