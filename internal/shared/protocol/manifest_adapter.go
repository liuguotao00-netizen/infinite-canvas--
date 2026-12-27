// 声明式插件的运行期适配器（manifestAdapter）：按清单组装请求、解析响应中的任务 ID、状态与媒体。
//
// 媒体提取同时支持 JSON 路径、Markdown 图片、HTML 视频标签与内联 data URL，
// 兼容不同上游的返回形态。

package protocol

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"mfncanvas/internal/platform/kernel"
)

type manifestAdapter struct{ manifest Manifest }

func (a manifestAdapter) Metadata() Metadata { return a.manifest.Metadata }

func (a manifestAdapter) AgentAvailable() bool {
	return a.manifest.Agent != nil && a.manifest.AgentResponse != nil
}

func (a manifestAdapter) ResultAvailable() bool { return a.manifest.ResultOperation != nil }

func (a manifestAdapter) ReceiptPolicy() *ReceiptPolicy {
	if a.manifest.Receipt == nil {
		return nil
	}
	return &a.manifest.Receipt.ReceiptPolicy
}

func (a manifestAdapter) BuildReceipt(_ context.Context, c RequestContext) (RequestSpec, error) {
	if a.manifest.Receipt == nil {
		return RequestSpec{}, fmt.Errorf("protocol %s has no receipt operation", a.manifest.Metadata.ID)
	}
	return buildManifestOperation(a.manifest.Receipt.ManifestOperation, a.manifest.Auth, c.Request, "")
}

func (a manifestAdapter) ParseReceipt(_ context.Context, body []byte) (ReceiptResult, error) {
	if a.manifest.Receipt == nil {
		return ReceiptResult{}, fmt.Errorf("protocol %s has no receipt operation", a.manifest.Metadata.ID)
	}
	payload, err := decodeObject(body)
	if err != nil {
		return ReceiptResult{}, err
	}
	env := map[string]any{"response": payload}
	state := manifestResponseString(a.manifest.Receipt.State, env)
	switch state {
	case ReceiptProcessing, ReceiptRejected:
		return ReceiptResult{State: state}, nil
	case ReceiptAccepted:
		id := manifestResponseString(a.manifest.Receipt.TaskID, env)
		if id == "" {
			return ReceiptResult{}, fmt.Errorf("上游已受理的回执缺少任务 ID")
		}
		return ReceiptResult{State: state, TaskID: id}, nil
	default:
		return ReceiptResult{}, fmt.Errorf("上游回执未返回可识别的受理状态")
	}
}

func (a manifestAdapter) UploadKinds() []string {
	if a.manifest.Upload == nil {
		return nil
	}
	return a.manifest.Upload.Kinds
}

func (a manifestAdapter) BuildUpload(_ context.Context, c RequestContext, media MediaReference) (RequestSpec, error) {
	if a.manifest.Upload == nil {
		return RequestSpec{}, fmt.Errorf("protocol %s has no upload operation", a.manifest.Metadata.ID)
	}
	values := manifestMediaValues([]MediaReference{media})
	return buildManifestOperationWithEnv(a.manifest.Upload.ManifestOperation, a.manifest.Auth, c.Request, "", map[string]any{"media": values[0]})
}

func (a manifestAdapter) ParseUpload(_ context.Context, body []byte) (string, error) {
	if a.manifest.Upload == nil {
		return "", fmt.Errorf("protocol %s has no upload operation", a.manifest.Metadata.ID)
	}
	payload, err := decodeObject(body)
	if err != nil {
		return "", err
	}
	id := manifestResponseString(a.manifest.Upload.ID, map[string]any{"response": payload})
	if id == "" {
		return "", fmt.Errorf("上游素材上传没有返回素材 ID")
	}
	return id, nil
}

func (a manifestAdapter) BuildCreate(_ context.Context, c RequestContext) (RequestSpec, error) {
	if len(a.manifest.Contributes.Providers) == 0 {
		return RequestSpec{}, fmt.Errorf("plugin %s does not provide a provider", a.manifest.Metadata.ID)
	}
	request, err := ApplyImageParameters(c.Request, a.manifest.Metadata.ImageParameters)
	if err != nil {
		return RequestSpec{}, err
	}
	finalizing := request.VideoDraft != nil && request.VideoDraft.TaskID != ""
	operationSpec, sourceTaskID := a.manifest.Create, ""
	if finalizing && a.manifest.FinalizeDraft != nil {
		operationSpec = *a.manifest.FinalizeDraft
		sourceTaskID = request.VideoDraft.TaskID
	}
	env := manifestRequestEnv(request, sourceTaskID, nil)
	bindings := make(map[string]any, len(a.manifest.RequestBindings))
	env["bindings"] = bindings
	for _, binding := range a.manifest.RequestBindings {
		value, err := evaluateManifestValue(binding.Value, env)
		if err != nil {
			return RequestSpec{}, fmt.Errorf("evaluate request binding %s: %w", binding.Name, err)
		}
		bindings[binding.Name] = value
	}
	if err := validateManifestRequest(a.manifest.Validations, env); err != nil {
		return RequestSpec{}, err
	}
	if modes := a.manifest.Metadata.VideoModes; !finalizing && len(modes) > 0 {
		operation := defaultValue(request.Operation, manifestString(bindings["operation"]))
		limit, ok := modes[request.Model][operation]
		if !ok {
			return RequestSpec{}, fmt.Errorf("%s 未声明生成模式 %s", request.Model, operation)
		}
		if len(request.Images) > limit.MaxImages {
			return RequestSpec{}, fmt.Errorf("%s 的 %s 模式最多接受 %d 张图片", request.Model, operation, limit.MaxImages)
		}
		if output, declared := a.manifest.Metadata.VideoOutputs[request.Model]; declared {
			resolution := defaultValue(request.Output.Resolution, request.Resolution)
			seconds := request.Output.Duration
			if seconds == 0 {
				seconds = request.Duration
			}
			if resolution != "" && !slices.Contains(output.Resolutions, resolution) {
				return RequestSpec{}, fmt.Errorf("%s 不支持输出分辨率 %s", request.Model, resolution)
			}
			if seconds != 0 && (seconds < output.MinSeconds || seconds > output.MaxSeconds) {
				return RequestSpec{}, fmt.Errorf("%s 的输出时长须在 %d–%d 秒之间", request.Model, output.MinSeconds, output.MaxSeconds)
			}
		}
		ratio := defaultValue(request.Output.AspectRatio, request.AspectRatio)
		if ratio != "" && len(limit.Ratios) > 0 && !slices.Contains(limit.Ratios, ratio) {
			return RequestSpec{}, fmt.Errorf("%s 的 %s 模式不支持画幅 %s", request.Model, operation, ratio)
		}
	}
	if !finalizing && (request.Capability == "" || request.Capability == CapabilityVideo) {
		if limit, limited := a.manifest.Metadata.VideoReferences.ImageLimit(request.Model, request.Operation); limited && len(request.Images) > limit {
			return RequestSpec{}, fmt.Errorf("视频协议 %s 的当前工作流和生成方式最多发送 %d 张图片，当前有 %d 张", a.manifest.Metadata.ID, limit, len(request.Images))
		}
	}
	spec, err := renderManifestOperation(operationSpec, a.manifest.Auth, request, sourceTaskID, env)
	if err != nil {
		return RequestSpec{}, err
	}
	if AgentWireForPath(spec.Path) == TextWireGemini {
		spec.Body = normalizeGeminiCreateBody(spec.Body)
	}
	return completeCommonImageRequest(spec, operationSpec, request)
}

func (a manifestAdapter) isGeminiAgentWire() bool {
	if wire := strings.TrimSpace(a.manifest.Metadata.AgentWire); wire != "" {
		return wire == TextWireGemini
	}
	return AgentWireForPath(OperationPath(a.manifest.Metadata.Agent)) == TextWireGemini
}

func (a manifestAdapter) BuildAgent(_ context.Context, c AgentRequestContext) (RequestSpec, error) {
	if a.manifest.Agent == nil {
		return RequestSpec{}, fmt.Errorf("protocol %s has no agent operation", a.manifest.Metadata.ID)
	}
	request := GenerationRequest{Model: c.Model, Extra: map[string]any{"agent": c.Request}}
	spec, err := buildManifestOperation(*a.manifest.Agent, a.manifest.Auth, request, "")
	if err != nil {
		return RequestSpec{}, err
	}
	if a.isGeminiAgentWire() {
		spec.Body = normalizeGeminiAgentBody(spec.Body)
	}
	return spec, nil
}

func (a manifestAdapter) ParseAgent(_ context.Context, body []byte) (AgentResult, error) {
	if a.manifest.AgentResponse == nil {
		return AgentResult{}, fmt.Errorf("protocol %s has no agent response mapping", a.manifest.Metadata.ID)
	}
	payload, err := decodeObject(body)
	if err != nil {
		return AgentResult{}, err
	}
	if reason := agentResponseIncompleteReason(payload); reason != "" {
		return AgentResult{}, fmt.Errorf("文本模型输出被截断或未完整返回（%s）", reason)
	}
	response := a.manifest.AgentResponse
	env := map[string]any{"response": payload}
	text := manifestResponseString(response.Text, env)
	if text == "" {
		text = firstPathValue(payload, response.TextPaths...)
	}
	reasoning := manifestResponseString(response.Reasoning, env)
	if reasoning == "" {
		reasoning = firstPathValue(payload, response.ReasoningPaths...)
	}
	result := AgentResult{Text: text, Reasoning: reasoning}
	if response.ToolCallsPath == "" {
		return result, nil
	}
	for index, item := range arrayValue(pathValue(payload, response.ToolCallsPath)) {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		call := AgentToolCall{
			ID:        firstPathValue(object, response.ToolCallIDPaths...),
			Name:      firstPathValue(object, response.ToolCallNamePaths...),
			Arguments: firstPathJSONValue(object, response.ToolCallArgsPaths...),
		}
		// Signatures are opaque protocol state, not display text to normalize.
		for _, path := range response.ToolCallSignaturePaths {
			if signature, ok := pathValue(object, path).(string); ok && signature != "" {
				call.ThoughtSignature = signature
				break
			}
		}
		// 路径指向整个内容数组（如 Responses output / Claude content / Gemini parts）时，
		// 跳过纯文本、消息、思考等非工具调用内容块；对真实工具调用项若缺少名称则显式报错，绝不静默吞掉。
		if !isAgentToolCallItem(object, call) {
			continue
		}
		if strings.TrimSpace(call.Name) == "" {
			appErr := kernel.NewBusinessError(kernel.ReasonOutputIncomplete, fmt.Sprintf("文本模型返回了缺少工具名称的工具调用（index=%d）", index))
			appErr.Retryable = true
			return AgentResult{}, appErr
		}
		// 协议声明了原生调用 ID 而响应缺失时保留空 ID，由 Agent 网关整步拒绝，不伪造可配对身份；
		// 仅原生无 ID 语义的 Gemini 协议使用稳定合成 ID（官方协议契约验收要求）。
		if strings.TrimSpace(call.ID) == "" && a.isGeminiAgentWire() {
			call.ID = syntheticAgentToolCallID(body, index)
		}
		call.ArgumentsError = ToolArgumentsIssue(call.Arguments)
		// 无效参数也必须保留在原生调用批次中，由网关判定整步拒绝或逐调用纠偏。
		result.ToolCalls = append(result.ToolCalls, call)
	}
	return result, nil
}

// isAgentToolCallItem 区分内容数组中的非工具内容块（text/message/reasoning/thinking）与工具调用项。
func isAgentToolCallItem(object map[string]any, call AgentToolCall) bool {
	if object == nil {
		return false
	}
	hasFunctionPayload := object["functionCall"] != nil || object["function"] != nil
	if rawType, ok := object["type"].(string); ok {
		switch strings.ToLower(strings.TrimSpace(rawType)) {
		case "function_call", "tool_use", "function":
			return true
		case "message", "reasoning", "text", "thinking", "redacted_thinking", "output_text", "input_text":
			if !hasFunctionPayload {
				return false
			}
		}
	}
	if hasFunctionPayload {
		return true
	}
	return strings.TrimSpace(call.ID) != "" || strings.TrimSpace(call.Name) != "" || strings.TrimSpace(call.Arguments) != ""
}

// agentResponseIncompleteReason 识别四类文本协议的原生完成/截断标记。
func agentResponseIncompleteReason(payload map[string]any) string {
	if payload == nil {
		return ""
	}
	if strings.EqualFold(strings.TrimSpace(manifestString(payload["status"])), "incomplete") {
		return "response_incomplete"
	}
	switch strings.ToLower(strings.TrimSpace(manifestString(payload["stop_reason"]))) {
	case "max_tokens", "content_filter", "length":
		return "stop_reason_" + strings.ToLower(strings.TrimSpace(manifestString(payload["stop_reason"])))
	}
	for _, raw := range arrayValue(payload["choices"]) {
		choice, _ := raw.(map[string]any)
		switch reason := strings.ToLower(strings.TrimSpace(manifestString(choice["finish_reason"]))); reason {
		case "length", "content_filter":
			return "finish_reason_" + reason
		}
	}
	for _, raw := range arrayValue(payload["candidates"]) {
		candidate, _ := raw.(map[string]any)
		switch reason := strings.ToUpper(strings.TrimSpace(manifestString(candidate["finishReason"]))); reason {
		case "MAX_TOKENS", "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "OTHER":
			return "gemini_finish_" + reason
		}
	}
	return ""
}

func syntheticAgentToolCallID(body []byte, index int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s#%d", body, index)))
	return fmt.Sprintf("call_%x", sum[:8])
}

func (a manifestAdapter) ParseCreate(ctx context.Context, body []byte) (CreateResult, error) {
	return a.ParseCreateWithRequest(ctx, GenerationRequest{}, body)
}

func (a manifestAdapter) ParseCreateWithRequest(_ context.Context, request GenerationRequest, body []byte) (CreateResult, error) {
	if a.manifest.Response.StreamedJSONAudio {
		format := ""
		if request.Extra != nil {
			format = manifestString(request.Extra["audioFormat"])
		}
		return streamedJSONAudioCreateResult(body, a.manifest.Response.ResultKind, format)
	}
	if a.manifest.Response.BinaryPayload {
		return binaryPayloadCreateResult(a.manifest.Response.ResultKind, body)
	}
	payload, err := decodeObject(body)
	if err != nil {
		return CreateResult{}, err
	}
	// 响应映射可读取 request.*（如以宿主幂等键作为上游任务 ID 的协议）。
	return a.parse(payload, PollContext{Model: request.Model, Request: request}), nil
}

// streamedJSONAudioCreateResult decodes the chunked JSON response used by
// Doubao's unidirectional TTS endpoint. Go exposes HTTP chunked transfer as a
// single byte stream, so the decoder accepts both concatenated JSON objects and
// newline/SSE-style data frames.
const maxStreamedJSONAudioBytes = 64 << 20

func streamedJSONAudioCreateResult(body []byte, resultKind string, format string) (CreateResult, error) {
	if len(body) == 0 {
		return CreateResult{}, fmt.Errorf("streamed JSON audio response is empty")
	}
	if len(body) > maxStreamedJSONAudioBytes {
		return CreateResult{}, fmt.Errorf("streamed JSON audio response exceeds %d bytes", maxStreamedJSONAudioBytes)
	}
	frames, err := decodeJSONFrames(body)
	if err != nil {
		return CreateResult{}, fmt.Errorf("decode streamed JSON audio response: %w", err)
	}
	var audio bytes.Buffer
	var usage map[string]any
	for _, frame := range frames {
		code := strings.ToLower(strings.TrimSpace(manifestString(firstNonNilPathValue(frame, "code", "status_code", "statusCode"))))
		if code != "" && code != "0" && code != "ok" && code != "success" && code != "succeeded" {
			message := strings.TrimSpace(manifestString(firstNonNilPathValue(frame, "message", "msg", "error.message")))
			if message == "" {
				message = "上游返回失败状态"
			}
			return CreateResult{}, fmt.Errorf("流式音频合成失败（code %s）：%s", code, message)
		}
		if value := firstPathValue(frame, "data", "audio", "audio.data"); value != "" {
			decoded, decodeErr := decodeStreamedAudioBase64(value)
			if decodeErr != nil {
				return CreateResult{}, fmt.Errorf("decode streamed audio data: %w", decodeErr)
			}
			_, _ = audio.Write(decoded)
		}
		if rawUsage := pathValue(frame, "usage"); rawUsage != nil {
			usage = manifestObject(rawUsage)
		}
	}
	if audio.Len() == 0 {
		return CreateResult{}, fmt.Errorf("streamed JSON audio response contains no audio data")
	}
	mimeType := streamedAudioMIMEType(format)
	reference := MediaReference{DataURL: "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(audio.Bytes()), MIMEType: mimeType}
	return CreateResult{Status: StatusSucceeded, Result: &Result{Audios: []MediaReference{reference}, Usage: usage}}, nil
}

func decodeJSONFrames(body []byte) ([]map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	frames := make([]map[string]any, 0, 4)
	for {
		var frame map[string]any
		err := decoder.Decode(&frame)
		if err == io.EOF {
			return frames, nil
		}
		if err != nil {
			break
		}
		if frame != nil {
			frames = append(frames, frame)
		}
	}
	// Some gateways wrap each JSON object in an SSE-like "data:" line.
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		line = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if line == "" || line == "[DONE]" {
			continue
		}
		var frame map[string]any
		if err := json.Unmarshal([]byte(line), &frame); err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	if len(frames) == 0 {
		return nil, fmt.Errorf("no JSON frames found")
	}
	return frames, nil
}

func streamedAudioMIMEType(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "wav":
		return "audio/wav"
	case "ogg_opus", "ogg":
		return "audio/ogg"
	case "pcm":
		return "audio/pcm"
	default:
		return "audio/mpeg"
	}
}

func firstNonNilPathValue(payload map[string]any, paths ...string) any {
	for _, path := range paths {
		if value := pathValue(payload, path); value != nil {
			return value
		}
	}
	return nil
}

func decodeStreamedAudioBase64(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err == nil {
		return decoded, nil
	}
	decoded, rawErr := base64.RawStdEncoding.DecodeString(value)
	if rawErr == nil {
		return decoded, nil
	}
	return nil, err
}

// binaryPayloadCreateResult wraps a synchronous binary response as one media result.
func binaryPayloadCreateResult(resultKind string, body []byte) (CreateResult, error) {
	if len(body) == 0 {
		return CreateResult{}, fmt.Errorf("binary payload response is empty")
	}
	mimeType := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(body), ";")[0]))
	reference := MediaReference{DataURL: "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(body), MIMEType: mimeType}
	result := &Result{}
	switch resultKind {
	case "audio":
		result.Audios = []MediaReference{reference}
	case "image":
		result.Images = []MediaReference{reference}
	case "video":
		result.Videos = []MediaReference{reference}
	default:
		return CreateResult{}, fmt.Errorf("binary payload response requires resultKind image, video or audio, got %q", resultKind)
	}
	return CreateResult{Status: StatusSucceeded, Result: result}, nil
}
