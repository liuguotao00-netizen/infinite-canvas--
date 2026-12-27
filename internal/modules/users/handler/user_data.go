package users

import (
	"encoding/json"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

func (endpoints Endpoints) UserConfig(w http.ResponseWriter, r *http.Request) {
	config, err := endpoints.UserDataUseCases.CurrentUserConfig(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, config)
}

const maxUserModelConfigBodyBytes int64 = 2 << 20

func (endpoints Endpoints) SaveUserModelConfig(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Config json.RawMessage `json:"config"`
	}
	if err := httpx.DecodeJSONWithLimit(w, r, &request, maxUserModelConfigBodyBytes); err != nil {
		return
	}
	if len(request.Config) == 0 {
		httpx.Fail(w, "配置内容不能为空")
		return
	}
	config, err := endpoints.UserDataUseCases.SaveCurrentUserModelConfig(r.Context(), request.Config)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, config)
}

func (endpoints Endpoints) UserDataSnapshot(w http.ResponseWriter, r *http.Request) {
	snapshot, err := endpoints.UserDataUseCases.CurrentUserDataSnapshot(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, snapshot)
}
