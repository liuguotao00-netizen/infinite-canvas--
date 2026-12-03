package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/model"
	"mfncanvas/service"
)

func CreditPackages(w http.ResponseWriter, r *http.Request) {
	items, err := service.ListEnabledCreditPackages()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, items)
}

func AdminCreditPackages(w http.ResponseWriter, r *http.Request) {
	result, err := service.ListCreditPackages(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSaveCreditPackage(w http.ResponseWriter, r *http.Request) {
	var item model.CreditPackage
	_ = json.NewDecoder(r.Body).Decode(&item)
	result, err := service.SaveCreditPackage(item)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}