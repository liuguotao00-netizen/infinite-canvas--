package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/model"
	"mfncanvas/service"
)

func AdminCreditPolicy(w http.ResponseWriter, r *http.Request) {
	policy, err := service.GetCreditPolicy()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, policy)
}

func AdminSaveCreditPolicy(w http.ResponseWriter, r *http.Request) {
	var policy model.CreditPolicy
	if err := json.NewDecoder(r.Body).Decode(&policy); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	saved, err := service.SaveCreditPolicy(policy)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, saved)
}
