package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

type adminBatchDeleteRequest struct {
	IDs []string `json:"ids"`
}

func AdminPromptCategories(w http.ResponseWriter, r *http.Request) {
	OK(w, service.ListPromptCategories())
}

func AdminCreatePromptCategory(w http.ResponseWriter, r *http.Request) {
	var item model.PromptCategory
	if err := json.NewDecoder(r.Body).Decode(&item); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.CreatePromptCategory(item)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminDeletePromptCategory(w http.ResponseWriter, r *http.Request, category string) {
	if err := service.DeletePromptCategory(category); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}

func AdminPrompts(w http.ResponseWriter, r *http.Request) {
	result, err := service.ListPrompts(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSavePrompt(w http.ResponseWriter, r *http.Request) {
	var item model.Prompt
	if err := json.NewDecoder(r.Body).Decode(&item); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.SavePrompt(item)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminDeletePrompt(w http.ResponseWriter, r *http.Request, id string) {
	if err := service.DeletePrompt(id); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}

func AdminDeletePrompts(w http.ResponseWriter, r *http.Request) {
	var request adminBatchDeleteRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	if err := service.DeletePrompts(request.IDs); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}
