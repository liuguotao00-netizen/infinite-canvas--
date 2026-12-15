package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"mfncanvas/internal/service"
)

func PublicWorkflows(w http.ResponseWriter, r *http.Request) {
	workflows, err := service.ListPublicCreativeWorkflows(r.URL.Query().Get("catalog"))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, workflows)
}

func UserWorkflows(w http.ResponseWriter, r *http.Request) {
	workflows, err := service.ListCreativeWorkflows(r.Context(), r.URL.Query().Get("catalog"))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, workflows)
}

func SaveUserWorkflow(w http.ResponseWriter, r *http.Request) {
	var request service.CreativeWorkflowPayload
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "工作流数据格式错误")
		return
	}
	workflow, err := service.SaveCreativeWorkflow(r.Context(), request)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, workflow)
}

func ForkUserWorkflow(w http.ResponseWriter, r *http.Request, id string) {
	workflow, err := service.ForkCreativeWorkflow(r.Context(), id)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, workflow)
}

func SubmitUserWorkflow(w http.ResponseWriter, r *http.Request, id string) {
	workflow, err := service.SubmitCreativeWorkflow(r.Context(), id)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, workflow)
}

func DeleteUserWorkflow(w http.ResponseWriter, r *http.Request, id string) {
	if err := service.DeleteCreativeWorkflow(r.Context(), id); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}

func DraftUserWorkflow(w http.ResponseWriter, r *http.Request) {
	var request service.WorkflowAgentDraftRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "工作流需求格式错误")
		return
	}
	result, err := service.DraftCreativeWorkflow(r.Context(), request)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminCreativeWorkflows(w http.ResponseWriter, r *http.Request) {
	workflows, err := service.ListAdminCreativeWorkflows(r.URL.Query().Get("catalog"))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, workflows)
}

func AdminSaveCreativeWorkflow(w http.ResponseWriter, r *http.Request) {
	var request service.CreativeWorkflowPayload
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "工作流数据格式错误")
		return
	}
	workflow, err := service.SaveAdminCreativeWorkflow(r.Context(), request)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, workflow)
}

func AdminDeleteCreativeWorkflow(w http.ResponseWriter, r *http.Request, id string) {
	if err := service.DeleteAdminCreativeWorkflow(id); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}

func AdminReviewCreativeWorkflow(w http.ResponseWriter, r *http.Request, id string) {
	var request service.WorkflowReviewRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "审核参数格式错误")
		return
	}
	workflow, err := service.ReviewCreativeWorkflowSubmission(r.Context(), id, request)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, workflow)
}

// ClientAICallLog 接收前端本地直连渠道的 AI 调用日志上报。
func ClientAICallLog(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok || user.ID == "" {
		Fail(w, service.MsgLoginRequired)
		return
	}
	var request service.AICallLogInput
	_ = json.NewDecoder(r.Body).Decode(&request)
	if !service.LocalDirectAILogEnabled() {
		OK(w, true)
		return
	}
	request.UserID = user.ID
	request.UserDisplayName = user.Username
	service.SaveAICallLog(request)
	OK(w, true)
}

func AdminAICallLogs(w http.ResponseWriter, r *http.Request) {
	list, err := service.ListAICallLogs(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, list)
}

func AdminDeleteAICallLogs(w http.ResponseWriter, r *http.Request) {
	days := 7
	if v := r.URL.Query().Get("olderThanDays"); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			days = parsed
		}
	}
	removed, err := service.DeleteAICallLogsOlderThan(days)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]int{"removedFiles": removed})
}

func AdminRecoverTaskMedia(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		RefundedBilling string `json:"refundedBilling"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			Fail(w, "请求参数无效")
			return
		}
	}
	task, err := service.AdminRecoverTaskMedia(actor, id, req.RefundedBilling)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"task": service.UnifiedTaskPublicResponse(task)})
}
