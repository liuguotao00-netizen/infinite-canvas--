package generation

import (
	"net/http"
	"strings"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/httpx"
)

// VoiceDesign 执行受 generation 统一计费保护的 MiniMax 音色设计。
func (endpoints Endpoints) VoiceDesign(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req generationdto.DirectVoiceDesignRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	if strings.TrimSpace(req.ChannelID) == "" {
		req.ChannelID = strings.TrimSpace(r.Header.Get("X-Model-Channel-ID"))
	}
	result, err := endpoints.VoiceStudioUseCases.ExecuteDirectVoiceDesign(r.Context(), actor.Actor(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result.RawPayload)
}

// VoiceClone 执行受 generation 统一计费保护的 MiniMax 声音快速复刻。
func (endpoints Endpoints) VoiceClone(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req generationdto.DirectVoiceCloneRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	if strings.TrimSpace(req.ChannelID) == "" {
		req.ChannelID = strings.TrimSpace(r.Header.Get("X-Model-Channel-ID"))
	}
	result, err := endpoints.VoiceStudioUseCases.ExecuteDirectVoiceClone(r.Context(), actor.Actor(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result.RawPayload)
}
