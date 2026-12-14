package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"mfncanvas/internal/service"
)

func CreateTask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var body service.CreateTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	result, err := service.CreateTask(r.Context(), user, body)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func ListTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	query := r.URL.Query()
	limit, _ := strconv.Atoi(strings.TrimSpace(query.Get("limit")))
	tasks, err := service.ListTasksPublic(user.ID, query["type"], query["source"], limit)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, tasks)
}

func BatchTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var request struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "任务参数无效")
		return
	}
	tasks, err := service.BatchTasksPublic(user.ID, request.IDs)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, tasks)
}

func GetTask(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	result, err := service.GetTask(r.Context(), user, id)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func DeleteTask(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodDelete {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	if err := service.DeleteTaskPublic(user.ID, id); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"deleted": true})
}

func RecoverTaskMedia(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	task, err := service.RecoverTaskMedia(user.ID, id)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"task": service.UnifiedTaskPublicResponse(task)})
}

func CancelTask(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	if err := service.CancelTask(user, id); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"ok": true})
}
