package handler

import (
	"encoding/json"
	"net/http"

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
