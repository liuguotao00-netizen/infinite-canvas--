package httpx

import (
	"encoding/json"
	"net/http"
)

// Response 是统一的 JSON 信封。
type Response struct {
	Code int    `json:"code"`
	Data any    `json:"data"`
	Msg  string `json:"msg"`
}

// FailWithStatus 以指定 HTTP 状态返回业务失败信封。
func FailWithStatus(w http.ResponseWriter, status int, msg string) {
	WriteJSONWithStatus(w, status, Response{Code: 1, Data: nil, Msg: msg})
}

// WriteJSONWithStatus 写入指定状态的 JSON 响应。
func WriteJSONWithStatus(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
