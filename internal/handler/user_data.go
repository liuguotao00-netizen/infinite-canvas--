package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/service"
)

func UserConfig(w http.ResponseWriter, r *http.Request) {
	config, err := service.CurrentUserConfig(r.Context())
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, config)
}

func SaveUserModelConfig(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Config json.RawMessage `json:"config"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 129<<20)).Decode(&request); err != nil || len(request.Config) == 0 {
		Fail(w, "配置内容不能为空")
		return
	}
	config, err := service.SaveCurrentUserModelConfig(r.Context(), request.Config)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, config)
}

func UserDataSnapshot(w http.ResponseWriter, r *http.Request) {
	snapshot, err := service.CurrentUserDataSnapshot(r.Context())
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, snapshot)
}
