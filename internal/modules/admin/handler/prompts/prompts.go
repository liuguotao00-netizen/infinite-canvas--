package prompts

import (
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

func (endpoints Endpoints) Prompts(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.PromptsUseCases.ListPrompts(r.Context(), httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}
