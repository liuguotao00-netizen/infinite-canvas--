package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"mfncanvas/internal/service"
)

func CreateUploadSession(w http.ResponseWriter, r *http.Request) {
	var req service.CreateUploadSessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.CreateUploadSession(r.Context(), req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func PutUploadChunk(w http.ResponseWriter, r *http.Request, uploadID string, indexStr string) {
	index, err := strconv.Atoi(indexStr)
	if err != nil {
		Fail(w, "分片序号无效")
		return
	}
	if err := service.PutUploadChunk(r.Context(), uploadID, index, r.Body, r.ContentLength); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]bool{"ok": true})
}

func CompleteUploadSession(w http.ResponseWriter, r *http.Request, uploadID string) {
	ctx := service.WithIdempotencyKey(r.Context(), r.Header.Get("X-Idempotency-Key"))
	result, err := service.CompleteUploadSession(ctx, uploadID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}
