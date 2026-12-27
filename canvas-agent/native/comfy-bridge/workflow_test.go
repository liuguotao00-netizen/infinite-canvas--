package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowFieldsKeepOriginalBridgeExecution(t *testing.T) {
	workflow := jsonMap{
		"1": jsonMap{"class_type": "LoadImage", "inputs": jsonMap{"image": "old.png"}},
		"2": jsonMap{"class_type": "KSampler", "inputs": jsonMap{"image": []any{"1", float64(0)}, "steps": float64(20)}},
		"3": jsonMap{"class_type": "CLIPTextEncode", "inputs": jsonMap{"text": "old"}},
	}
	fields := []any{jsonMap{"nodeId": "1", "fieldName": "image", "source": "referenceImage", "sourceIndex": float64(0), "enabled": true}, jsonMap{"nodeId": "2", "fieldName": "steps", "source": "count", "enabled": true}}
	payload := jsonMap{"workflowFields": fields, "referenceImages": []any{}, "workflowOverrides": []any{jsonMap{"nodeId": "2", "fieldName": "steps", "value": float64(5)}}}
	if err := validateWorkflowMediaInputs(fields, payload); err != nil {
		t.Fatal(err)
	}
	if err := applyWorkflowFields(workflow, payload, map[string]string{}); err != nil {
		t.Fatal(err)
	}
	if _, exists := workflow["1"]; exists {
		t.Fatal("缺失的可选素材节点未删除")
	}
	inputs := workflow["2"].(jsonMap)["inputs"].(jsonMap)
	if _, exists := inputs["image"]; exists {
		t.Fatal("已删除素材节点的连接未清理")
	}
	if inputs["steps"] != float64(5) {
		t.Fatalf("工作流业务字段未传入：%#v", workflow)
	}
}

func TestReadWorkflowFileRejectsOversizedFile(t *testing.T) {
	dir := t.TempDir()
	bigPath := filepath.Join(dir, "huge.json")
	f, err := os.Create(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxWorkflowFileBytes + 1); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	if _, err := readWorkflowFile(bigPath); err == nil || !strings.Contains(err.Error(), "16MB") {
		t.Fatalf("expected 16MB limit error, got %v", err)
	}
}

func TestMediaPreRejectOversizedDataURLAndStreamUpload(t *testing.T) {
	// 1) 超 64MB base64 字符长度在解码前直接预拒，不发生内存分配爆炸。
	oversizedEncoded := strings.Repeat("A", int(((maxReferenceBytes+3)/3)*4)+4)
	if _, _, _, err := openMediaStream(context.Background(), jsonMap{
		"dataUrl": "data:image/png;base64," + oversizedEncoded,
	}); err == nil || !strings.Contains(err.Error(), "64MB") {
		t.Fatalf("expected pre-decode 64MB rejection, got %v", err)
	}

	// 2) publicMediaClient 全局复用同一实例（不每次重建 Transport）。
	if publicMediaClient() != publicMediaClient() {
		t.Fatal("publicMediaClient must reuse shared singleton client")
	}

	// 3) 正常 dataUrl 经 io.Pipe() 流式上传到 ComfyUI。
	var uploadedName string
	var uploadedContent []byte
	comfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/upload/image" {
			http.NotFound(w, r)
			return
		}
		mr, err := r.MultipartReader()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		part, err := mr.NextPart()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		uploadedName = part.FileName()
		uploadedContent, _ = io.ReadAll(part)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "stored_" + uploadedName})
	}))
	defer comfy.Close()

	raw := []byte("hello-comfy-stream-media")
	files, err := uploadReferences(context.Background(), comfy.URL, jsonMap{
		"referenceImages": []any{
			jsonMap{
				"id":      "img-1",
				"dataUrl": "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw),
			},
		},
	})
	if err != nil {
		t.Fatalf("uploadReferences failed: %v", err)
	}
	if files["img-1"] != "stored_img-1.png" {
		t.Fatalf("uploaded map = %+v", files)
	}
	if string(uploadedContent) != string(raw) {
		t.Fatalf("uploaded content = %q, want %q", string(uploadedContent), string(raw))
	}
}

func TestParseOptionsPrefersEnvTokenAndAllowedOrigins(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	env := map[string]string{
		"COMFY_BRIDGE_TOKEN":           "env-secret-token",
		"COMFY_BRIDGE_ALLOWED_ORIGINS": "http://localhost:5173, https://dev.example.com/",
	}
	opts, err := parseOptionsWithEnv(
		[]string{"--server", "https://canvas.example.com", "--token", "cli-fallback-token"},
		func(key string) string { return env[key] },
	)
	if err != nil {
		t.Fatalf("parseOptionsWithEnv: %v", err)
	}
	if opts.Token != "env-secret-token" {
		t.Fatalf("Token = %q, want env-secret-token (COMFY_BRIDGE_TOKEN preferred)", opts.Token)
	}
	if len(opts.AllowedOrigins) != 2 || opts.AllowedOrigins[0] != "http://localhost:5173" || opts.AllowedOrigins[1] != "https://dev.example.com" {
		t.Fatalf("AllowedOrigins = %#v", opts.AllowedOrigins)
	}
}
