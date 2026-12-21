package workflows

import (
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strconv"
	"strings"
)

// PublicWorkflows 公开列出市场创意工作流。
func (endpoints Endpoints) PublicWorkflows(w http.ResponseWriter, r *http.Request) {
	workflows, err := endpoints.WorkflowUseCases.ListPublicCreativeWorkflows(r.URL.Query().Get("catalog"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, workflows)
}

// UserWorkflows 列出当前用户的创意工作流。
func (endpoints Endpoints) UserWorkflows(w http.ResponseWriter, r *http.Request) {
	workflows, err := endpoints.WorkflowUseCases.ListCreativeWorkflows(r.Context(), r.URL.Query().Get("catalog"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, workflows)
}

// SaveUserWorkflow 保存当前用户工作流。
func (endpoints Endpoints) SaveUserWorkflow(w http.ResponseWriter, r *http.Request) {
	var request workflowssvc.CreativeWorkflowPayload
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	workflow, err := endpoints.WorkflowUseCases.SaveCreativeWorkflow(r.Context(), request)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, workflow)
}

// DraftUserWorkflow 使用 AI 代理生成工作流草稿（请求体含可能的上游凭据，只做内存透传）。
func (endpoints Endpoints) DraftUserWorkflow(w http.ResponseWriter, r *http.Request) {
	var request workflowssvc.WorkflowAgentDraftRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	response, err := endpoints.WorkflowUseCases.DraftCreativeWorkflow(r.Context(), request)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, response)
}

// ListAgentDrafts 列出当前用户可取回的工作流草稿摘要。
func (endpoints Endpoints) ListAgentDrafts(w http.ResponseWriter, r *http.Request) {
	page, pageSize := 1, 20
	if raw := strings.TrimSpace(r.URL.Query().Get("page")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			page = parsed
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("pageSize")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			pageSize = parsed
		}
	}
	result, err := endpoints.WorkflowUseCases.ListAgentDrafts(r.Context(), page, pageSize)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// GetAgentDraft 读取当前用户未过期草稿详情。
func (endpoints Endpoints) GetAgentDraft(w http.ResponseWriter, r *http.Request, id string) {
	result, err := endpoints.WorkflowUseCases.GetAgentDraft(r.Context(), strings.TrimSpace(id))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// ForkUserWorkflow 复制公开工作流到当前用户空间。
func (endpoints Endpoints) ForkUserWorkflow(w http.ResponseWriter, r *http.Request, id string) {
	workflow, err := endpoints.WorkflowUseCases.ForkCreativeWorkflow(r.Context(), strings.TrimSpace(id))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, workflow)
}

// SubmitUserWorkflow 提交个人工作流审核。
func (endpoints Endpoints) SubmitUserWorkflow(w http.ResponseWriter, r *http.Request, id string) {
	workflow, err := endpoints.WorkflowUseCases.SubmitCreativeWorkflow(r.Context(), strings.TrimSpace(id))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, workflow)
}

// DeleteUserWorkflow 删除当前用户工作流。
func (endpoints Endpoints) DeleteUserWorkflow(w http.ResponseWriter, r *http.Request, id string) {
	if err := endpoints.WorkflowUseCases.DeleteCreativeWorkflow(r.Context(), strings.TrimSpace(id)); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

// AdminCreativeWorkflows 管理端列出全部创意工作流。
func (endpoints Endpoints) AdminCreativeWorkflows(w http.ResponseWriter, r *http.Request) {
	workflows, err := endpoints.WorkflowUseCases.ListAdminCreativeWorkflows(r.URL.Query().Get("catalog"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, workflows)
}

// AdminSaveCreativeWorkflow 管理端保存创意工作流。
func (endpoints Endpoints) AdminSaveCreativeWorkflow(w http.ResponseWriter, r *http.Request) {
	var request workflowssvc.CreativeWorkflowPayload
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	workflow, err := endpoints.WorkflowUseCases.SaveAdminCreativeWorkflow(r.Context(), request)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, workflow)
}

// AdminReviewCreativeWorkflow 管理端审核工作流提交。
func (endpoints Endpoints) AdminReviewCreativeWorkflow(w http.ResponseWriter, r *http.Request, id string) {
	var request workflowssvc.WorkflowReviewRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	workflow, err := endpoints.WorkflowUseCases.ReviewCreativeWorkflowSubmission(r.Context(), strings.TrimSpace(id), request)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, workflow)
}

// AdminDeleteCreativeWorkflow 管理端删除创意工作流。
func (endpoints Endpoints) AdminDeleteCreativeWorkflow(w http.ResponseWriter, r *http.Request, id string) {
	if err := endpoints.WorkflowUseCases.DeleteAdminCreativeWorkflow(strings.TrimSpace(id)); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}
