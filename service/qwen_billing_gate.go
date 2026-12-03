package service

import (
	"net/http"
	"strings"

	"mfncanvas/model"
)

const QwenMCPGenerationHeader = "X-Qwen-Mcp-Generation"

// RejectNonMCPGenerationForQwenUser 千问计费用户必须经 MCP tool 调用链发起生成。
func RejectNonMCPGenerationForQwenUser(user model.AuthUser, r *http.Request) error {
	if !UsesQwenBillingAuth(user) {
		return nil
	}
	if strings.TrimSpace(r.Header.Get(QwenMCPGenerationHeader)) == "1" {
		return nil
	}
	return safeMessageError{message: "千问嵌入模式下请通过千问对话调用画布工具生成，以便按 MCP 工具扣积分"}
}
