package protocol

import (
	"context"
	"encoding/json"
	"strings"
)

// Adapter owns only protocol translation. The host owns credentials, outbound
// security, polling leases, billing, result downloads and task recovery.
type Adapter interface {
	Metadata() Metadata
	BuildCreate(context.Context, RequestContext) (RequestSpec, error)
	ParseCreate(context.Context, []byte) (CreateResult, error)
	BuildPoll(context.Context, PollContext) (RequestSpec, error)
	ParsePoll(context.Context, PollContext, []byte) (PollResult, error)
	BuildCancel(context.Context, PollContext) (RequestSpec, error)
}

type RequestAwareCreateParser interface {
	ParseCreateWithRequest(context.Context, GenerationRequest, []byte) (CreateResult, error)
}

type ReceiptAdapter interface {
	ReceiptPolicy() *ReceiptPolicy
	BuildReceipt(context.Context, RequestContext) (RequestSpec, error)
	ParseReceipt(context.Context, []byte) (ReceiptResult, error)
}

type ReceiptResult struct {
	State  string
	TaskID string
}

const (
	ReceiptAccepted   = "accepted"
	ReceiptProcessing = "processing"
	ReceiptRejected   = "rejected"
)

// AgentAdapter is the optional protocol surface for tool-capable text calls.
// The host still owns credentials, outbound policy and billing; a plugin only
// maps the platform's agent request into the provider payload and parses the
// provider response back into the platform tool-call contract.
type AgentAdapter interface {
	Metadata() Metadata
	BuildAgent(context.Context, AgentRequestContext) (RequestSpec, error)
	ParseAgent(context.Context, []byte) (AgentResult, error)
}

// AgentCapability lets the host distinguish a declarative provider that
// actually declares an agent operation from one that only satisfies the Go
// method set through the shared manifest adapter implementation.
type AgentCapability interface {
	AgentAvailable() bool
}

// ResultAdapter optionally resolves an authenticated binary result after an
// asynchronous task succeeds without returning a public media URL.
type ResultAdapter interface {
	BuildResult(context.Context, PollContext) (RequestSpec, error)
}

type ResultCapability interface {
	ResultAvailable() bool
}

// MediaUploadAdapter 是可选的素材前置上传面：上游要求先上传文件拿到素材 ID，
// create 再按 ID 引用。UploadKinds 为空表示该适配器未声明上传步骤。
type MediaUploadAdapter interface {
	UploadKinds() []string
	BuildUpload(context.Context, RequestContext, MediaReference) (RequestSpec, error)
	ParseUpload(context.Context, []byte) (string, error)
}

type AgentRequestContext struct {
	BaseURL string
	Model   string
	Request map[string]any
}

type AgentToolCall struct {
	ID               string
	Name             string
	Arguments        string
	ThoughtSignature string
	// ArgumentsError 记录上游工具参数解析状态（invalid_json / not_object），空表示合法 JSON 对象或未提供。
	ArgumentsError string
}

// ToolArgumentsIssue 判断工具参数文本能否解析为 JSON 对象；空文本按空对象处理，非空非法/非对象返回稳定原因。
func ToolArgumentsIssue(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
		return "invalid_json"
	}
	if _, ok := value.(map[string]any); !ok {
		return "not_object"
	}
	return ""
}

type AgentResult struct {
	Text      string
	Reasoning string
	ToolCalls []AgentToolCall
}

type UnavailableAdapter struct {
	Info Metadata
}

func (a UnavailableAdapter) Metadata() Metadata { return a.Info }

func (a UnavailableAdapter) BuildCreate(context.Context, RequestContext) (RequestSpec, error) {
	return RequestSpec{}, unavailable(a.Info)
}

func (a UnavailableAdapter) ParseCreate(context.Context, []byte) (CreateResult, error) {
	return CreateResult{}, unavailable(a.Info)
}

func (a UnavailableAdapter) BuildPoll(context.Context, PollContext) (RequestSpec, error) {
	return RequestSpec{}, unavailable(a.Info)
}

func (a UnavailableAdapter) ParsePoll(context.Context, PollContext, []byte) (PollResult, error) {
	return PollResult{}, unavailable(a.Info)
}

func (a UnavailableAdapter) BuildCancel(context.Context, PollContext) (RequestSpec, error) {
	return RequestSpec{}, unavailable(a.Info)
}
