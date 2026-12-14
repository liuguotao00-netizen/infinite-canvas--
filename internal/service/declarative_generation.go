package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
	"mfncanvas/internal/repository"
)

// SubmitDeclarativeGeneration 声明式仅提交；handled=false 走 HTTP 代理。
func SubmitDeclarativeGeneration(ctx context.Context, mode string, channel model.ModelChannel, modelKey string, body []byte, contentType string) (map[string]interface{}, bool, error) {
	ctx, input, adapter, handled, err := prepareDeclarativeGeneration(ctx, mode, channel, modelKey, body, contentType)
	if !handled || err != nil {
		return nil, handled, err
	}
	out, err := SubmitDeclarativeProtocolTask(ctx, input, adapter)
	return out, true, err
}

// RunDeclarativeGeneration 声明式同步跑完（create→poll→download）；handled=false 走 HTTP 代理。
func RunDeclarativeGeneration(ctx context.Context, mode string, channel model.ModelChannel, modelKey string, body []byte, contentType string) (map[string]interface{}, bool, error) {
	ctx, input, adapter, handled, err := prepareDeclarativeGeneration(ctx, mode, channel, modelKey, body, contentType)
	if !handled || err != nil {
		return nil, handled, err
	}
	if protocolDetachedPolling(adapter, mode) {
		out, err := SubmitDeclarativeProtocolTask(ctx, input, adapter)
		return out, true, err
	}
	out, err := RunDeclarativeProtocolTask(ctx, input, adapter)
	return out, true, err
}

// PollDeclarativeGenerationOnce 声明式单次轮询（视频 poller）。
func PollDeclarativeGenerationOnce(ctx context.Context, mode string, channel model.ModelChannel, modelKey string, requestBody []byte, contentType, upstreamTaskID string) (map[string]interface{}, bool, error) {
	ctx, input, adapter, handled, err := prepareDeclarativeGeneration(ctx, mode, channel, modelKey, requestBody, contentType)
	if !handled || err != nil {
		return nil, handled, err
	}
	out, err := PollDeclarativeProtocolTaskOnce(ctx, input, adapter, upstreamTaskID)
	return out, true, err
}

func prepareDeclarativeGeneration(ctx context.Context, mode string, channel model.ModelChannel, modelKey string, body []byte, contentType string) (context.Context, generation.Input, protocol.Adapter, bool, error) {
	protocolID, _ := channelModelProtocolBinding(channel, modelKey)
	protocolID = strings.TrimSpace(protocolID)
	if protocolID == "" {
		return ctx, generation.Input{}, nil, false, nil
	}
	ok, err := IsDeclarativeProtocol(protocolID)
	if err != nil {
		return ctx, generation.Input{}, nil, false, err
	}
	if !ok {
		return ctx, generation.Input{}, nil, false, nil
	}
	ctx, err = ContextWithProtocolRegistry(ctx)
	if err != nil {
		return ctx, generation.Input{}, nil, true, err
	}
	adapter, found := generation.DeclarativeProtocolAdapterForContext(ctx, protocolID)
	if !found || adapter == nil {
		return ctx, generation.Input{}, nil, true, errors.New("请求协议 " + protocolID + " 未安装")
	}
	input, err := generationInputFromChannelRequest(mode, channel, modelKey, protocolID, body, contentType)
	if err != nil {
		return ctx, generation.Input{}, adapter, true, err
	}
	return ctx, input, adapter, true, nil
}

func generationInputFromChannelRequest(mode string, channel model.ModelChannel, modelKey, protocolID string, body []byte, contentType string) (generation.Input, error) {
	cfg := generation.Config{
		ChannelID:       channel.ID,
		ChannelModelKey: modelKey,
		InterfaceType:   protocolID,
		APIFormat:       normalizeChannelAPIFormat(channel.APIFormat),
		BaseURL:         strings.TrimSpace(channel.BaseURL),
		APIKey:          strings.TrimSpace(channel.APIKey),
		Model:           strings.TrimSpace(modelKey),
	}
	input := generation.Input{Mode: strings.TrimSpace(mode), Config: cfg}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch ct {
	case "application/json", "text/json", "":
		var payload map[string]interface{}
		if len(body) > 0 {
			if err := json.Unmarshal(body, &payload); err != nil {
				return input, err
			}
		}
		applyGenerationPayload(&input, payload)
	case "multipart/form-data":
		if err := applyGenerationMultipart(&input, body, contentType); err != nil {
			return input, err
		}
	default:
		return input, errors.New("声明式协议暂不支持该 Content-Type")
	}
	if err := attachChannelModelCapability(&input, channel.ID, modelKey); err != nil {
		return input, err
	}
	return input, nil
}

func attachChannelModelCapability(input *generation.Input, channelID, modelKey string) error {
	if input == nil {
		return nil
	}
	row, found, err := repository.GetChannelModel(channelID, modelKey)
	if err != nil {
		return err
	}
	if !found {
		return BadAuthRequest("渠道模型未配置或已停用")
	}
	capability := strings.TrimSpace(input.Mode)
	if c := strings.TrimSpace(row.Capability); c != "" && !strings.EqualFold(c, capability) {
		return BadAuthRequest("系统渠道模型能力与任务类型不符")
	}
	if key := strings.TrimSpace(row.ProviderModelKey); key != "" {
		input.Config.ProviderModelKey = key
		if strings.TrimSpace(input.Config.Model) == "" || strings.TrimSpace(input.Config.Model) == strings.TrimSpace(modelKey) {
			input.Config.Model = key
		}
	}
	protocol := ""
	modelName := strings.TrimSpace(modelKey)
	raw := []byte(nil)
	if found {
		raw = row.CapabilityConfig
		protocol = strings.TrimSpace(row.Protocol)
		if key := strings.TrimSpace(row.ProviderModelKey); key != "" {
			modelName = key
		}
	}
	if protocol != "" {
		if _, canonErr := ResolveChannelModelProtocol(protocol, capability); canonErr != nil {
			return canonErr
		}
	}
	profile, err := generation.ResolveModelCapabilityConfigForProtocol(protocol, capability, raw, modelName)
	if err != nil {
		return err
	}
	if protocol != "" {
		input.Config.InterfaceType = protocol
	}
	generation.BindDeclaredImageFields(input, profile)
	generation.AttachCapabilityToInput(input, profile)
	generation.ApplyDraftRequestResolution(input)
	if err := generation.FinishMediaRequest(input); err != nil {
		return BadAuthRequest(err.Error())
	}
	return nil
}

func applyGenerationPayload(input *generation.Input, payload map[string]interface{}) {
	if payload == nil {
		return
	}
	if v, _ := payload["prompt"].(string); strings.TrimSpace(v) != "" {
		input.Prompt = strings.TrimSpace(v)
	}
	if v, _ := payload["model"].(string); strings.TrimSpace(v) != "" {
		input.Config.Model = strings.TrimSpace(v)
	}
	if v, _ := payload["size"].(string); strings.TrimSpace(v) != "" {
		input.Config.Size = strings.TrimSpace(v)
	}
	if v, _ := payload["quality"].(string); strings.TrimSpace(v) != "" {
		input.Config.Quality = strings.TrimSpace(v)
	}
	switch n := payload["n"].(type) {
	case string:
		input.Config.Count = strings.TrimSpace(n)
	case float64:
		if n > 0 {
			input.Config.Count = strings.Trim(strings.TrimSpace(string(mustJSONNumber(n))), `"`)
		}
	}
	if v, _ := payload["seconds"].(string); strings.TrimSpace(v) != "" {
		input.Config.VideoSeconds = strings.TrimSpace(v)
	}
	switch sec := payload["seconds"].(type) {
	case float64:
		if sec > 0 {
			input.Config.VideoSeconds = strings.Trim(strings.TrimSpace(string(mustJSONNumber(sec))), `"`)
		}
	}
	if strings.TrimSpace(input.Mode) == "image" {
		if v, _ := payload["resolution"].(string); strings.TrimSpace(v) != "" {
			input.Config.ImageResolution = strings.TrimSpace(v)
		}
	} else {
		if v, _ := payload["vquality"].(string); strings.TrimSpace(v) != "" {
			input.Config.VQuality = strings.TrimSpace(v)
		}
		if v, _ := payload["resolution"].(string); strings.TrimSpace(v) != "" {
			input.Config.VQuality = strings.TrimSpace(v)
		}
	}
	if v, _ := payload["videoGenerateAudio"].(string); strings.TrimSpace(v) != "" {
		input.Config.VideoGenerateAudio = strings.TrimSpace(v)
	}
	if v, ok := payload["videoGenerateAudio"].(bool); ok {
		if v {
			input.Config.VideoGenerateAudio = "true"
		} else {
			input.Config.VideoGenerateAudio = "false"
		}
	}
	if v, _ := payload["thinkingLevel"].(string); strings.TrimSpace(v) != "" {
		input.TextOptions.ThinkingLevel = strings.TrimSpace(v)
	}
	applyTextGenerationPayload(input, payload)
	if input.Metadata == nil {
		input.Metadata = map[string]interface{}{}
	}
	if raw, ok := payload["videoDraft"].(map[string]interface{}); ok {
		input.Metadata["videoDraft"] = raw
	}
	if draft, ok := payload["draft"].(bool); ok && draft {
		input.Metadata["videoDraft"] = map[string]interface{}{"create": true}
	}
	if id, _ := payload["draft_task_id"].(string); strings.TrimSpace(id) != "" {
		input.Metadata["videoDraft"] = map[string]interface{}{"taskId": strings.TrimSpace(id)}
	}
	if v, _ := payload["operation"].(string); strings.TrimSpace(v) != "" {
		input.Metadata["operation"] = strings.TrimSpace(v)
	}
	appendReferenceURLs(&input.ReferenceImages, payload["input_reference"])
	appendReferenceURLs(&input.ReferenceVideos, payload["video_reference"])
	appendReferenceURLs(&input.ReferenceAudios, payload["audio_reference"])
	if strings.TrimSpace(input.Mode) == "image" {
		appendReferenceURLs(&input.ReferenceImages, payload["image"])
		mergePayloadImageParameters(input, payload)
	}
}

func applyTextGenerationPayload(input *generation.Input, payload map[string]interface{}) {
	if input == nil || payload == nil || strings.TrimSpace(input.Mode) != "text" {
		return
	}
	if prompt, _ := payload["systemPrompt"].(string); strings.TrimSpace(prompt) != "" {
		input.Config.SystemPrompt = strings.TrimSpace(prompt)
	}
	if options, ok := payload["textOptions"].(map[string]interface{}); ok {
		if level, _ := options["thinkingLevel"].(string); strings.TrimSpace(level) != "" {
			input.TextOptions.ThinkingLevel = strings.TrimSpace(level)
		}
		if stream, ok := options["stream"].(bool); ok {
			input.TextOptions.Stream = &stream
		}
	}
	appendTextHistory(input, payload["textHistory"])
	if raw, ok := payload["agentRequests"]; ok && raw != nil {
		encoded, err := json.Marshal(raw)
		if err == nil {
			var requests generation.AgentToolRequests
			if json.Unmarshal(encoded, &requests) == nil {
				input.AgentRequests = &requests
			}
		}
	}
	appendReferenceMedia(&input.ReferenceImages, payload["referenceImages"])
	collectTextContentImages(&input.ReferenceImages, payload["textHistory"])
}

func appendTextHistory(input *generation.Input, raw any) {
	items, ok := raw.([]any)
	if !ok {
		return
	}
	for _, item := range items {
		message, ok := item.(map[string]any)
		if !ok {
			continue
		}
		role, _ := message["role"].(string)
		role = strings.TrimSpace(role)
		if role == "" {
			continue
		}
		input.TextHistory = append(input.TextHistory, generation.TextMessage{Role: role, Content: message["content"]})
	}
}

func collectTextContentImages(dest *[]generation.Media, raw any) {
	switch value := raw.(type) {
	case []any:
		for _, item := range value {
			collectTextContentImages(dest, item)
		}
	case map[string]any:
		if content, ok := value["content"]; ok {
			collectTextContentImages(dest, content)
		}
		kind, _ := value["type"].(string)
		if kind != "image_url" {
			return
		}
		image, _ := value["image_url"].(map[string]any)
		url, _ := image["url"].(string)
		url = strings.TrimSpace(url)
		if url == "" {
			return
		}
		media := generation.Media{Type: "image", URL: url}
		if strings.HasPrefix(url, "data:") {
			media.DataURL = url
			media.URL = ""
		}
		*dest = append(*dest, media)
	}
}

func appendReferenceMedia(dest *[]generation.Media, raw any) {
	switch value := raw.(type) {
	case string:
		appendReferenceURLs(dest, value)
	case []any:
		for _, item := range value {
			appendReferenceMedia(dest, item)
		}
	case map[string]any:
		url, _ := value["url"].(string)
		dataURL, _ := value["dataUrl"].(string)
		url = strings.TrimSpace(url)
		dataURL = strings.TrimSpace(dataURL)
		if url == "" && dataURL == "" {
			return
		}
		mimeType, _ := value["mimeType"].(string)
		*dest = append(*dest, generation.Media{URL: url, DataURL: dataURL, MimeType: strings.TrimSpace(mimeType), Type: "image"})
	}
}

func mergePayloadImageParameters(input *generation.Input, payload map[string]interface{}) {
	if input == nil || len(payload) == 0 {
		return
	}
	known := map[string]struct{}{
		"prompt": {}, "model": {}, "size": {}, "quality": {}, "n": {},
		"seconds": {}, "resolution": {}, "vquality": {}, "imageParameters": {},
		"image": {}, "input_reference": {}, "video_reference": {}, "audio_reference": {},
		"thinkingLevel": {}, "operation": {}, "videoDraft": {}, "draft": {}, "draft_task_id": {},
		"videoGenerateAudio": {}, "videoWatermark": {}, "negative_prompt": {},
	}
	if nested, ok := payload["imageParameters"].(map[string]interface{}); ok {
		if input.ImageParameters == nil {
			input.ImageParameters = map[string]any{}
		}
		for key, value := range nested {
			input.ImageParameters[key] = value
		}
	}
	for key, value := range payload {
		if _, skip := known[key]; skip {
			continue
		}
		if input.ImageParameters == nil {
			input.ImageParameters = map[string]any{}
		}
		input.ImageParameters[key] = value
	}
}

func mustJSONNumber(v float64) []byte {
	b, _ := json.Marshal(v)
	return b
}

func applyGenerationMultipart(input *generation.Input, body []byte, contentType string) error {
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return err
	}
	boundary := params["boundary"]
	if boundary == "" {
		return errors.New("multipart 请求缺少 boundary")
	}
	form, err := multipart.NewReader(bytes.NewReader(body), boundary).ReadForm(32 << 20)
	if err != nil {
		return err
	}
	defer form.RemoveAll()
	if v := form.Value["prompt"]; len(v) > 0 {
		input.Prompt = strings.TrimSpace(v[0])
	}
	if v := form.Value["model"]; len(v) > 0 {
		input.Config.Model = strings.TrimSpace(v[0])
	}
	if v := form.Value["seconds"]; len(v) > 0 {
		input.Config.VideoSeconds = strings.TrimSpace(v[0])
	}
	if v := form.Value["size"]; len(v) > 0 {
		input.Config.Size = strings.TrimSpace(v[0])
	}
	if v := form.Value["quality"]; len(v) > 0 {
		input.Config.Quality = strings.TrimSpace(v[0])
	}
	if v := form.Value["n"]; len(v) > 0 {
		input.Config.Count = strings.TrimSpace(v[0])
	}
	if strings.TrimSpace(input.Mode) == "image" {
		if v := form.Value["resolution"]; len(v) > 0 {
			input.Config.ImageResolution = strings.TrimSpace(v[0])
		}
	} else if v := form.Value["vquality"]; len(v) > 0 {
		input.Config.VQuality = strings.TrimSpace(v[0])
	} else if v := form.Value["resolution"]; len(v) > 0 {
		input.Config.VQuality = strings.TrimSpace(v[0])
	}
	if v := form.Value["videoGenerateAudio"]; len(v) > 0 {
		input.Config.VideoGenerateAudio = strings.TrimSpace(v[0])
	}
	if input.Metadata == nil {
		input.Metadata = map[string]interface{}{}
	}
	if v := form.Value["operation"]; len(v) > 0 && strings.TrimSpace(v[0]) != "" {
		input.Metadata["operation"] = strings.TrimSpace(v[0])
	}
	if v := form.Value["draft"]; len(v) > 0 && (v[0] == "true" || v[0] == "1") {
		input.Metadata["videoDraft"] = map[string]interface{}{"create": true}
	}
	if v := form.Value["draft_task_id"]; len(v) > 0 && strings.TrimSpace(v[0]) != "" {
		input.Metadata["videoDraft"] = map[string]interface{}{"taskId": strings.TrimSpace(v[0])}
	}
	for key, headers := range form.File {
		kind := mediaKindForField(key)
		if kind == "" {
			continue
		}
		for _, fh := range headers {
			media, err := readMultipartMedia(fh, key)
			if err != nil {
				return err
			}
			switch kind {
			case "image":
				input.ReferenceImages = append(input.ReferenceImages, media)
			case "video":
				input.ReferenceVideos = append(input.ReferenceVideos, media)
			case "audio":
				input.ReferenceAudios = append(input.ReferenceAudios, media)
			}
		}
	}
	for key, values := range form.Value {
		if len(form.File[key]) > 0 {
			continue
		}
		kind := mediaKindForField(key)
		if kind == "" {
			continue
		}
		for _, value := range values {
			media := generation.Media{URL: strings.TrimSpace(value)}
			if media.URL == "" {
				continue
			}
			switch kind {
			case "image":
				input.ReferenceImages = append(input.ReferenceImages, media)
			case "video":
				input.ReferenceVideos = append(input.ReferenceVideos, media)
			case "audio":
				input.ReferenceAudios = append(input.ReferenceAudios, media)
			}
		}
	}
	return nil
}

func mediaKindForField(field string) string {
	switch strings.TrimSuffix(strings.TrimSpace(field), "[]") {
	case "input_reference", "image", "first_frame_url", "last_frame_url":
		return "image"
	case "video_reference":
		return "video"
	case "audio_reference":
		return "audio"
	default:
		return ""
	}
}

func appendReferenceURLs(dest *[]generation.Media, raw any) {
	if dest == nil {
		return
	}
	switch value := raw.(type) {
	case string:
		if strings.TrimSpace(value) != "" {
			*dest = append(*dest, generation.Media{URL: strings.TrimSpace(value)})
		}
	case []any:
		for _, item := range value {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				*dest = append(*dest, generation.Media{URL: strings.TrimSpace(text)})
			}
		}
	}
}

func readMultipartMedia(fh *multipart.FileHeader, field string) (generation.Media, error) {
	file, err := fh.Open()
	if err != nil {
		return generation.Media{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxProtocolResponseBytes+1))
	if err != nil {
		return generation.Media{}, err
	}
	mimeType := fh.Header.Get("Content-Type")
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return generation.Media{
		Name:     fh.Filename,
		MimeType: mimeType,
		Bytes:    int64(len(data)),
		DataURL:  "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data),
	}, nil
}
