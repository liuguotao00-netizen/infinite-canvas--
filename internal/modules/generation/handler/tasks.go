package generation

import (
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strconv"
	"strings"
)

// CreateTask 创建生成任务（预授权+入队在同一事务内完成）。
func (endpoints Endpoints) CreateTask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var body generationsvc.CreateTaskRequest
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	result, err := endpoints.TasksUseCases.CreateTask(r.Context(), user.Actor(), body)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// ListTasks 列出当前用户任务；支持 type/source/status 多值过滤、activeOnly、projectId 与分页服务端过滤。
func (endpoints Endpoints) ListTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	query := r.URL.Query()
	types := nonEmptyQueryValues(query["type"])
	sources := nonEmptyQueryValues(query["source"])
	statuses := nonEmptyQueryValues(query["status"])
	activeOnly, err := parseTaskActiveOnly(query.Get("activeOnly"))
	if err != nil {
		httpx.FailWithStatus(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, _, err := generationsvc.ResolveTaskListStatuses(activeOnly, statuses); err != nil {
		httpx.FailWithStatus(w, http.StatusBadRequest, err.Error())
		return
	}
	page, _ := strconv.Atoi(strings.TrimSpace(query.Get("page")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(query.Get("pageSize")))
	if pageSize <= 0 {
		pageSize, _ = strconv.Atoi(strings.TrimSpace(query.Get("limit")))
	}
	projectID := strings.TrimSpace(query.Get("projectId"))
	tasks, err := endpoints.TasksUseCases.ListTasksPublic(generationdto.TaskListQuery{
		UserID: user.ID, Types: types, Sources: sources, Statuses: statuses,
		ActiveOnly: activeOnly, ProjectID: projectID, Page: page, PageSize: pageSize,
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, tasks)
}

func parseTaskActiveOnly(raw string) (bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, &taskQueryParamError{message: "activeOnly 参数无效"}
	}
	return value, nil
}

type taskQueryParamError struct{ message string }

func (e *taskQueryParamError) Error() string { return e.message }

func nonEmptyQueryValues(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

// BatchTasks 按 ID 批量读取当前用户任务公开视图。
func (endpoints Endpoints) BatchTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var request struct {
		IDs []string `json:"ids"`
	}
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	if len(request.IDs) == 0 {
		httpx.OK(w, []generationsvc.TaskSummary{})
		return
	}
	tasks, err := endpoints.TasksUseCases.BatchTasksPublic(user.ID, request.IDs)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, tasks)
}

// GetTask 读取单个任务。
func (endpoints Endpoints) GetTask(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	result, err := endpoints.TasksUseCases.GetTask(r.Context(), user.Actor(), id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// DeleteTask 删除当前用户单个任务。
func (endpoints Endpoints) DeleteTask(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodDelete {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	if err := endpoints.TasksUseCases.DeleteTaskPublic(user.ID, id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, deletedResponse{Deleted: true})
}

// RecoverTaskMedia 重新排队恢复任务媒体保存。
func (endpoints Endpoints) RecoverTaskMedia(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	task, err := endpoints.TasksUseCases.RecoverTaskMedia(user.ID, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, taskResponse{Task: endpoints.TasksUseCases.TaskSummaryForOutput(task)})
}

// CancelTask 取消任务（幂等）。
func (endpoints Endpoints) CancelTask(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	if err := endpoints.TasksUseCases.CancelTask(user.Actor(), id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, okResponse{OK: true})
}
