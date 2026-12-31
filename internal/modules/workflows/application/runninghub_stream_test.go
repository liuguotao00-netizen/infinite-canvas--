package application

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/config"
)

func TestStreamRunningHubReferenceUploadAndOversizeCleanup(t *testing.T) {
	prevDataDir := config.Cfg.DataDir
	config.Cfg.DataDir = t.TempDir()
	t.Cleanup(func() { config.Cfg.DataDir = prevDataDir })
	streamDir := storagesvc.MediaStreamTempDir()

	assertClean := func() {
		t.Helper()
		entries, err := os.ReadDir(streamDir)
		if err != nil && !os.IsNotExist(err) {
			t.Fatalf("read stream dir: %v", err)
		}
		if len(entries) != 0 {
			t.Fatalf("expected clean media stream dir, found %d leftover files", len(entries))
		}
	}

	videoPayload := append([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, bytes.Repeat([]byte("V"), 64*1024)...)

	// 1. HTTPS 流式下载 + 流式 multipart 上传（要求携带准确 Content-Length）。
	var gotContentLength int64
	var gotAPIKey, gotFileType string
	var gotUploaded []byte
	httpsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/source.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write(videoPayload)
		case "/oversize.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			chunk := bytes.Repeat([]byte("X"), 1<<20)
			for i := 0; i < 33; i++ {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		case "/task/openapi/upload":
			gotContentLength = r.ContentLength
			reader, err := r.MultipartReader()
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			for {
				part, err := reader.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				body, _ := io.ReadAll(part)
				switch part.FormName() {
				case "apiKey":
					gotAPIKey = string(body)
				case "fileType":
					gotFileType = string(body)
				case "file":
					gotUploaded = body
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"fileName": "rh-stream-video.mp4"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer httpsServer.Close()

	svc := New(nil, Deps{SafeProxyHTTPClient: httpsServer.Client})
	capture := &LogEntry{}
	fileName, err := svc.uploadRunningHubReference(context.Background(), httpsServer.URL, "rh-upload-key", httpsServer.URL+"/source.mp4", capture)
	if err != nil {
		t.Fatalf("uploadRunningHubReference(https) failed: %v", err)
	}
	if fileName != "rh-stream-video.mp4" {
		t.Fatalf("fileName=%q want=rh-stream-video.mp4", fileName)
	}
	if gotContentLength <= int64(len(videoPayload)) {
		t.Fatalf("expected positive Content-Length > payload size, got %d", gotContentLength)
	}
	if gotAPIKey != "rh-upload-key" || gotFileType != "input" || !bytes.Equal(gotUploaded, videoPayload) {
		t.Fatalf("multipart mismatch apiKey=%q fileType=%q len=%d", gotAPIKey, gotFileType, len(gotUploaded))
	}
	assertClean()

	// 2. data URL 流式 base64 解码上传并自动清理临时文件。
	dataURL := "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(videoPayload[:4096])
	gotUploaded = nil
	fileName, err = svc.uploadRunningHubReference(context.Background(), httpsServer.URL, "rh-upload-key", dataURL, nil)
	if err != nil || fileName != "rh-stream-video.mp4" || !bytes.Equal(gotUploaded, videoPayload[:4096]) {
		t.Fatalf("uploadRunningHubReference(dataURL) fileName=%q len=%d err=%v", fileName, len(gotUploaded), err)
	}
	assertClean()

	// 3. 超过 32MB 的 HTTPS 视频流在下载阶段立即拦截，且零临时文件残留。
	if _, err := svc.uploadRunningHubReference(context.Background(), httpsServer.URL, "rh-upload-key", httpsServer.URL+"/oversize.mp4", nil); err == nil || !strings.Contains(err.Error(), "32MB") {
		t.Fatalf("expected 32MB limit error, got %v", err)
	}
	assertClean()
}
