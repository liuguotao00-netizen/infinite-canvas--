package handler

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"mfncanvas/internal/kernel"
	"mfncanvas/internal/model"
)

type response struct {
	Code int    `json:"code"`
	Data any    `json:"data"`
	Msg  string `json:"msg"`
}

func OK(w http.ResponseWriter, data any) {
	writeJSON(w, response{Code: 0, Data: data, Msg: "ok"})
}

func Fail(w http.ResponseWriter, msg string) {
	writeJSON(w, response{Code: 1, Data: nil, Msg: msg})
}

func FailWithStatus(w http.ResponseWriter, status int, msg string) {
	writeJSONWithStatus(w, status, response{Code: 1, Data: nil, Msg: msg})
}

func writeJSONWithStatus(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func FailError(w http.ResponseWriter, err error) {
	log.Printf("request failed: %v", err)
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && appErr != nil {
		status := appErr.Status
		if status < 400 || status > 599 {
			status = http.StatusBadRequest
		}
		payload := map[string]any{"code": 1, "data": nil, "msg": appErr.Error()}
		if appErr.Details != nil {
			payload["data"] = appErr.Details
		}
		writeJSONWithStatus(w, status, payload)
		return
	}
	if coded, ok := err.(interface{ Code() string }); ok {
		status := http.StatusForbidden
		switch coded.Code() {
		case "daily_upload_exceeded", "upload_session_limit":
			status = http.StatusTooManyRequests
		case "upload_file_too_large", "upload_reservation_expired", "redeem_invalid", "redeem_used", "redeem_expired", "redeem_batch_once", "user_group_in_use", "membership_group_missing", "asset_count_exceeded", "canvas_count_exceeded", "structured_capacity_exceeded", "structured_data_exceeded", "task_data_exceeded", "task_count_exceeded":
			status = http.StatusBadRequest
		case "insufficient_pool_credits":
			status = http.StatusPaymentRequired
		case "channel_not_allowed":
			status = http.StatusForbidden
		case "storage_offload_budget":
			status = http.StatusServiceUnavailable
		}
		writeJSONWithStatus(w, status, map[string]any{"code": 1, "data": map[string]any{"errorCode": coded.Code()}, "msg": err.Error()})
		return
	}
	if safe, ok := err.(interface{ SafeMessage() string }); ok {
		Fail(w, safe.SafeMessage())
		return
	}
	Fail(w, err.Error())
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func parseQuery(r *http.Request) model.Query {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	return model.Query{
		Keyword:  q.Get("keyword"),
		Date:     q.Get("date"),
		Tags:     q["tag"],
		Category: q.Get("category"),
		Type:     q.Get("type"),
		Scene:    q.Get("scene"),
		Status:   q.Get("status"),
		Provider: q.Get("provider"),
		Method:   q.Get("method"),
		Result:   q.Get("result"),
		Page:     page,
		PageSize: pageSize,
	}
}
