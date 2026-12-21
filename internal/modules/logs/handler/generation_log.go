package logs

import (
	"encoding/json"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

type generationLogsRequest struct {
	Logs []json.RawMessage `json:"logs"`
}

type generationLogIDsRequest struct {
	IDs []string `json:"ids"`
}

// UserVideoGenerationLogs 列出当前用户视频生成日志。
func (endpoints Endpoints) UserVideoGenerationLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := endpoints.GenerationLogUseCases.CurrentUserVideoGenerationLogs(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, logs)
}

// SaveUserVideoGenerationLogs 批量保存当前用户视频生成日志。
func (endpoints Endpoints) SaveUserVideoGenerationLogs(w http.ResponseWriter, r *http.Request) {
	var request generationLogsRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	logs, err := endpoints.GenerationLogUseCases.SaveCurrentUserVideoGenerationLogs(r.Context(), request.Logs)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, logs)
}

// DeleteUserVideoGenerationLog 删除单条视频生成日志。
func (endpoints Endpoints) DeleteUserVideoGenerationLog(w http.ResponseWriter, r *http.Request, id string) {
	if err := endpoints.GenerationLogUseCases.DeleteCurrentUserVideoGenerationLog(r.Context(), id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, deletedResponse{Deleted: true})
}

// DeleteUserVideoGenerationLogs 批量删除视频生成日志。
func (endpoints Endpoints) DeleteUserVideoGenerationLogs(w http.ResponseWriter, r *http.Request) {
	var request generationLogIDsRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	if len(request.IDs) > 0 {
		if err := endpoints.GenerationLogUseCases.DeleteCurrentUserVideoGenerationLogs(r.Context(), request.IDs); err != nil {
			httpx.FailError(w, err)
			return
		}
	}
	httpx.OK(w, deletedResponse{Deleted: true})
}

// UserImageGenerationLogs 列出当前用户图片生成日志。
func (endpoints Endpoints) UserImageGenerationLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := endpoints.GenerationLogUseCases.CurrentUserImageGenerationLogs(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, logs)
}

// SaveUserImageGenerationLogs 批量保存当前用户图片生成日志。
func (endpoints Endpoints) SaveUserImageGenerationLogs(w http.ResponseWriter, r *http.Request) {
	var request generationLogsRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	logs, err := endpoints.GenerationLogUseCases.SaveCurrentUserImageGenerationLogs(r.Context(), request.Logs)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, logs)
}

// DeleteUserImageGenerationLog 删除单条图片生成日志。
func (endpoints Endpoints) DeleteUserImageGenerationLog(w http.ResponseWriter, r *http.Request, id string) {
	if err := endpoints.GenerationLogUseCases.DeleteCurrentUserImageGenerationLog(r.Context(), id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, deletedResponse{Deleted: true})
}

// DeleteUserImageGenerationLogs 批量删除图片生成日志。
func (endpoints Endpoints) DeleteUserImageGenerationLogs(w http.ResponseWriter, r *http.Request) {
	var request generationLogIDsRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	if len(request.IDs) > 0 {
		if err := endpoints.GenerationLogUseCases.DeleteCurrentUserImageGenerationLogs(r.Context(), request.IDs); err != nil {
			httpx.FailError(w, err)
			return
		}
	}
	httpx.OK(w, deletedResponse{Deleted: true})
}
