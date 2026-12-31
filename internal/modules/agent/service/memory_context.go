package service

// RunContextMessage 表示注入到模型上下文的记忆、偏好或历史工作数据消息（仅承载数据来源与文本内容，不携带指令权限）。
type RunContextMessage struct {
	Source  string
	Content string
}
