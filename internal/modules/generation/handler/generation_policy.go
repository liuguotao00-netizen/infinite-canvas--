package generation

import (
	"net/http"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/httpx"
)

type adminGenerationPolicyResponse struct {
	Policy generationdto.GenerationPolicySetting `json:"policy"`
}

// AdminGenerationPolicy 返回脱敏后的生成前置安全与图像压缩策略。
func (endpoints Endpoints) AdminGenerationPolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	if endpoints.UserFromContext == nil {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	policy, err := endpoints.GenerationPolicyUseCases.AdminGetGenerationPolicy(r.Context(), user.Actor())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, adminGenerationPolicyResponse{Policy: policy})
}

// AdminSaveGenerationPolicy 校验并保存生成前置安全与图像压缩策略。
func (endpoints Endpoints) AdminSaveGenerationPolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	if endpoints.UserFromContext == nil {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req generationdto.GenerationPolicySetting
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 512<<10); err != nil {
		return
	}
	saved, err := endpoints.GenerationPolicyUseCases.AdminSaveGenerationPolicy(r.Context(), user.Actor(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, adminGenerationPolicyResponse{Policy: saved})
}
