package canvas

import (
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

func (endpoints Handler) StopCanvasTask(w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	if !endpoints.enforceCanvasWriteRateLimit(w, r, user.ID, "task", canvasTaskRateLimit, "任务操作过于频繁") {
		return
	}
	var input struct {
		Kind     string `json:"kind"`
		ID       string `json:"id"`
		Workflow bool   `json:"workflow"`
		Source   string `json:"source"`
	}
	if err := httpx.DecodeJSON(w, r, &input); err != nil {
		return
	}
	stopped, err := endpoints.CanvasTaskUseCases.StopCanvasTask(user.ID, input.Kind, input.ID, input.Workflow, input.Source)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, stoppedResponse{Stopped: stopped})
}
