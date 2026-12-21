package dto

import "errors"

// ErrComfyBridgeLeaseLost 表示 ComfyUI Bridge 请求租约已失效或回传凭据不匹配。
var ErrComfyBridgeLeaseLost = errors.New("Bridge 请求租约已失效")
