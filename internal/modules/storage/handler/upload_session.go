package storage

import (
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strconv"
)

func (endpoints Endpoints) CreateUploadSession(w http.ResponseWriter, r *http.Request) {
	var req storagesvc.CreateUploadSessionRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	result, err := endpoints.UploadSessionUseCases.CreateUploadSession(r.Context(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) PutUploadChunk(w http.ResponseWriter, r *http.Request, uploadID string, indexStr string) {
	index, err := strconv.Atoi(indexStr)
	if err != nil {
		httpx.Fail(w, "分片序号无效")
		return
	}
	if err := endpoints.UploadSessionUseCases.PutUploadChunk(r.Context(), uploadID, index, r.Body, r.ContentLength); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, okResponse{OK: true})
}

func (endpoints Endpoints) CompleteUploadSession(w http.ResponseWriter, r *http.Request, uploadID string) {
	ctx := storagesvc.WithIdempotencyKey(r.Context(), r.Header.Get("X-Idempotency-Key"))
	result, err := endpoints.UploadSessionUseCases.CompleteUploadSession(ctx, uploadID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}
