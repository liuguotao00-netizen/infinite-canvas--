package users

import (
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

func (endpoints Endpoints) Assets(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.AssetsUseCases.ListAssets(httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminAssets(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.AssetsUseCases.ListAssets(httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminSaveAsset(w http.ResponseWriter, r *http.Request) {
	var item usersdto.OfficialAsset
	if err := httpx.DecodeJSON(w, r, &item); err != nil {
		return
	}
	result, err := endpoints.AssetsUseCases.SaveAsset(item)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminDeleteAsset(w http.ResponseWriter, r *http.Request, id string) {
	if err := endpoints.AssetsUseCases.DeleteAsset(id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}
