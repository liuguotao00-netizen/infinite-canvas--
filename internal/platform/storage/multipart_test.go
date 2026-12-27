package storage

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"hash/crc64"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
)

type mockMultipartSession struct {
	key       string
	mimeType  string
	parts     map[int][]byte
	etags     map[int]string
	completed bool
	aborted   bool
}

type mockMultipartServer struct {
	mu       sync.Mutex
	seq      int
	sessions map[string]*mockMultipartSession
	objects  map[string][]byte
}

func newMockMultipartServer(t *testing.T, tosJSON bool) (*httptest.Server, *mockMultipartServer) {
	t.Helper()
	state := &mockMultipartServer{
		sessions: map[string]*mockMultipartSession{},
		objects:  map[string][]byte{},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		key := strings.TrimLeft(r.URL.Path, "/")
		switch {
		case r.Method == http.MethodPost && q.Has("uploads"):
			state.mu.Lock()
			state.seq++
			uploadID := fmt.Sprintf("mpu-%d", state.seq)
			state.sessions[uploadID] = &mockMultipartSession{
				key:      key,
				mimeType: r.Header.Get("Content-Type"),
				parts:    map[int][]byte{},
				etags:    map[int]string{},
			}
			state.mu.Unlock()
			if tosJSON {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"Bucket":   "media",
					"Key":      key,
					"UploadId": uploadID,
				})
				return
			}
			w.Header().Set("Content-Type", "application/xml")
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><InitiateMultipartUploadResult><Bucket>media</Bucket><Key>%s</Key><UploadId>%s</UploadId></InitiateMultipartUploadResult>`, key, uploadID)
		case r.Method == http.MethodPut && q.Get("uploadId") != "" && q.Get("partNumber") != "":
			uploadID := q.Get("uploadId")
			partNumber, err := strconv.Atoi(q.Get("partNumber"))
			if err != nil || partNumber < 1 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			body, _ := io.ReadAll(r.Body)
			sum := md5.Sum(body)
			etag := hex.EncodeToString(sum[:])
			state.mu.Lock()
			sess := state.sessions[uploadID]
			if sess == nil || sess.aborted || sess.completed {
				state.mu.Unlock()
				w.WriteHeader(http.StatusNotFound)
				return
			}
			sess.parts[partNumber] = body
			sess.etags[partNumber] = etag
			state.mu.Unlock()
			crc := crc64.Checksum(body, crc64.MakeTable(crc64.ECMA))
			w.Header().Set("ETag", `"`+etag+`"`)
			w.Header().Set("x-cos-hash-crc64ecma", strconv.FormatUint(crc, 10))
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && q.Get("uploadId") != "":
			uploadID := q.Get("uploadId")
			raw, _ := io.ReadAll(r.Body)
			type reqPart struct {
				PartNumber int    `xml:"PartNumber" json:"PartNumber"`
				ETag       string `xml:"ETag" json:"ETag"`
			}
			var parts []reqPart
			if tosJSON {
				var payload struct {
					Parts []reqPart `json:"Parts"`
				}
				if err := json.Unmarshal(raw, &payload); err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				parts = payload.Parts
			} else {
				var payload struct {
					Parts []reqPart `xml:"Part"`
				}
				if err := xml.Unmarshal(raw, &payload); err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				parts = payload.Parts
			}
			state.mu.Lock()
			sess := state.sessions[uploadID]
			if sess == nil || sess.aborted || sess.completed {
				state.mu.Unlock()
				w.WriteHeader(http.StatusNotFound)
				return
			}
			var merged bytes.Buffer
			prevNum := 0
			for _, p := range parts {
				if p.PartNumber <= prevNum {
					state.mu.Unlock()
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				prevNum = p.PartNumber
				expected := sess.etags[p.PartNumber]
				if strings.Trim(p.ETag, `"`) != expected {
					state.mu.Unlock()
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				merged.Write(sess.parts[p.PartNumber])
			}
			sess.completed = true
			finalBytes := merged.Bytes()
			state.objects[key] = finalBytes
			finalSum := md5.Sum(finalBytes)
			finalETag := hex.EncodeToString(finalSum[:]) + "-" + strconv.Itoa(len(parts))
			state.mu.Unlock()
			if tosJSON {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"Bucket": "media",
					"Key":    key,
					"ETag":   `"` + finalETag + `"`,
				})
				return
			}
			w.Header().Set("Content-Type", "application/xml")
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><CompleteMultipartUploadResult><Bucket>media</Bucket><Key>%s</Key><ETag>"%s"</ETag></CompleteMultipartUploadResult>`, key, finalETag)
		case r.Method == http.MethodDelete && q.Get("uploadId") != "":
			uploadID := q.Get("uploadId")
			state.mu.Lock()
			sess := state.sessions[uploadID]
			if sess == nil || sess.aborted || sess.completed {
				state.mu.Unlock()
				w.WriteHeader(http.StatusNotFound)
				return
			}
			sess.aborted = true
			state.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, state
}

func TestMultipartDriversFullLifecycleAndAbortIdempotency(t *testing.T) {
	prevHosts := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prevHosts })

	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	runtimePolicy := RuntimePolicy{Pool: pool, TransferTimeout: 5 * time.Second}

	xmlSrv, xmlState := newMockMultipartServer(t, false)
	tosSrv, tosState := newMockMultipartServer(t, true)

	providers := []struct {
		name      string
		setting   Settings
		state     *mockMultipartServer
		storedKey string
	}{
		{
			name: "s3",
			setting: Settings{
				Provider: ProviderS3, Region: "us-east-1", Endpoint: xmlSrv.URL, Bucket: "media",
				AccessKeyID: "AK", AccessKeySecret: "SK", PathStyle: true, Runtime: runtimePolicy,
			},
			state:     xmlState,
			storedKey: "media/demo/s3.bin",
		},
		{
			name: "qiniu-s3",
			setting: Settings{
				Provider: ProviderQiniu, Region: "z0", Endpoint: xmlSrv.URL, Bucket: "media",
				AccessKeyID: "AK", AccessKeySecret: "SK", PathStyle: true, Runtime: runtimePolicy,
			},
			state:     xmlState,
			storedKey: "media/demo/qiniu.bin",
		},
		{
			name: "aliyun-oss",
			setting: Settings{
				Provider: ProviderAliyun, Region: "oss-cn-hangzhou", Endpoint: xmlSrv.URL, Bucket: "media",
				AccessKeyID: "AK", AccessKeySecret: "SK", PathStyle: true, Runtime: runtimePolicy,
			},
			state:     xmlState,
			storedKey: "media/demo/oss.bin",
		},
		{
			name: "tencent-cos",
			setting: Settings{
				Provider: ProviderTencent, Region: "ap-guangzhou", Endpoint: xmlSrv.URL, Bucket: "media",
				AccessKeyID: "AK", AccessKeySecret: "SK", PathStyle: true, Runtime: runtimePolicy,
			},
			state:     xmlState,
			storedKey: "demo/cos.bin",
		},
		{
			name: "volcengine-tos",
			setting: Settings{
				Provider: ProviderVolcengine, Region: "cn-beijing", Endpoint: tosSrv.URL, Bucket: "media",
				AccessKeyID: "AK", AccessKeySecret: "SK", PathStyle: true, Runtime: runtimePolicy,
			},
			state:     tosState,
			storedKey: "demo/tos.bin",
		},
	}

	ctx := context.Background()
	for _, tc := range providers {
		t.Run(tc.name, func(t *testing.T) {
			objectKey := "demo/" + strings.Split(tc.name, "-")[0] + ".bin"
			if tc.name == "aliyun-oss" {
				objectKey = "demo/oss.bin"
			} else if tc.name == "tencent-cos" {
				objectKey = "demo/cos.bin"
			} else if tc.name == "volcengine-tos" {
				objectKey = "demo/tos.bin"
			} else if tc.name == "qiniu-s3" {
				objectKey = "demo/qiniu.bin"
			}
			uploadID, err := CreateMultipartUploadContext(ctx, tc.setting, objectKey, "application/octet-stream")
			if err != nil || uploadID == "" {
				t.Fatalf("CreateMultipartUploadContext failed: id=%q err=%v", uploadID, err)
			}
			part2Data := []byte("-part-two-tail")
			part1Data := []byte("part-one-head")
			etag2, err := UploadPartContext(ctx, tc.setting, objectKey, uploadID, 2, int64(len(part2Data)), bytes.NewReader(part2Data))
			if err != nil || etag2 == "" {
				t.Fatalf("UploadPart 2 failed: etag=%q err=%v", etag2, err)
			}
			etag1, err := UploadPartContext(ctx, tc.setting, objectKey, uploadID, 1, int64(len(part1Data)), bytes.NewReader(part1Data))
			if err != nil || etag1 == "" {
				t.Fatalf("UploadPart 1 failed: etag=%q err=%v", etag1, err)
			}
			// 刻意乱序传入 parts，验证驱动自动按 PartNumber 升序合并。
			finalETag, err := CompleteMultipartUploadContext(ctx, tc.setting, objectKey, uploadID, []MultipartPart{
				{PartNumber: 2, ETag: etag2},
				{PartNumber: 1, ETag: etag1},
			})
			if err != nil || finalETag == "" {
				t.Fatalf("CompleteMultipartUploadContext failed: etag=%q err=%v", finalETag, err)
			}
			tc.state.mu.Lock()
			gotBytes := tc.state.objects[tc.storedKey]
			if gotBytes == nil {
				// 某些 SDK 使用 path-style 或 bucket-host 路径格式，按后缀兜底核对。
				for k, v := range tc.state.objects {
					if strings.HasSuffix(k, objectKey) {
						gotBytes = v
						break
					}
				}
			}
			tc.state.mu.Unlock()
			want := append(append([]byte{}, part1Data...), part2Data...)
			if !bytes.Equal(gotBytes, want) {
				t.Fatalf("merged bytes = %q, want %q", string(gotBytes), string(want))
			}

			// 验证 AbortMultipartUpload 与重复 Abort（404 幂等）。
			abortID, err := CreateMultipartUploadContext(ctx, tc.setting, objectKey+".abort", "application/octet-stream")
			if err != nil || abortID == "" {
				t.Fatalf("CreateMultipartUpload for abort failed: %v", err)
			}
			if err := AbortMultipartUploadContext(ctx, tc.setting, objectKey+".abort", abortID); err != nil {
				t.Fatalf("AbortMultipartUpload failed: %v", err)
			}
			if err := AbortMultipartUploadContext(ctx, tc.setting, objectKey+".abort", abortID); err != nil {
				t.Fatalf("second AbortMultipartUpload should be idempotent on 404, got: %v", err)
			}
		})
	}
}
