package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/service"
)

func StopCanvasTask(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var input struct {
		Kind     string `json:"kind"`
		ID       string `json:"id"`
		Workflow bool   `json:"workflow"`
		Source   string `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	stopped, err := service.StopCanvasTask(user.ID, input.Kind, input.ID, input.Workflow, input.Source)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]bool{"stopped": stopped})
}
