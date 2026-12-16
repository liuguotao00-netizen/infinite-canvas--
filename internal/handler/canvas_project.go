package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/service"
)

func DeleteUserCanvasProjects(w http.ResponseWriter, r *http.Request) {
	var request struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "画布项目参数无效")
		return
	}
	if err := service.DeleteCurrentUserCanvasProjects(r.Context(), request.IDs); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"deleted": true})
}
