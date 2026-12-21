package service

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"math/big"
	settingsdto "mfncanvas/internal/modules/settings/dto"

	"net/url"
	"strings"
)

type WorkflowRunInput struct {
	ExpectedCapability    string         `json:"expectedCapability"`
	Prompt                string         `json:"prompt"`
	SystemPrompt          string         `json:"systemPrompt"`
	FieldValues           map[string]any `json:"fieldValues"`
	ReferenceImages       []string       `json:"referenceImages"`
	ReferenceVideos       []string       `json:"referenceVideos"`
	ReferenceAudios       []string       `json:"referenceAudios"`
	Mask                  string         `json:"mask"`
	Size                  string         `json:"size"`
	Quality               string         `json:"quality"`
	TransparentBackground bool           `json:"transparentBackground"`
	Count                 int            `json:"count"`
	VideoSeconds          string         `json:"videoSeconds"`
	VideoQuality          string         `json:"vquality"`
	VideoGenerateAudio    bool           `json:"videoGenerateAudio"`
	VideoWatermark        bool           `json:"videoWatermark"`
	AudioVoice            string         `json:"audioVoice"`
	AudioFormat           string         `json:"audioFormat"`
	AudioSpeed            float64        `json:"audioSpeed"`
	AudioInstructions     string         `json:"audioInstructions"`
	Source                string         `json:"source"`
	SourceID              string         `json:"sourceId"`
	NodeID                string         `json:"nodeId"`
	ClientTaskID          string         `json:"clientTaskId"`
	IdempotencyKey        string         `json:"idempotencyKey,omitempty"`
	RequestHash           string         `json:"-"`
}

type WorkflowOverride struct {
	NodeID    string `json:"nodeId"`
	FieldName string `json:"fieldName"`
	Value     any    `json:"value"`
}

func ValidateWorkflowMedia(raw, mediaID string, comfyVideo bool) error {
	if comfyVideo {
		if strings.HasPrefix(raw, "comfy:") {
			filename := strings.TrimPrefix(raw, "comfy:")
			if filename == "" || filename == "." || filename == ".." || strings.ContainsAny(filename, "/\\") {
				return fmt.Errorf("%s 文件名无效", mediaID)
			}
			return nil
		}
		if strings.HasPrefix(raw, "data:") {
			return fmt.Errorf("%s 请通过本机 Bridge 上传视频文件", mediaID)
		}
	}
	if strings.HasPrefix(raw, "data:") {
		kind := strings.Split(mediaID, ":")[0]
		if mediaID == "mask" {
			kind = "image"
		}
		if !strings.HasPrefix(raw, "data:"+kind+"/") || !strings.Contains(raw[:min(len(raw), 160)], ";base64,") {
			return fmt.Errorf("%s 素材类型或编码不匹配", mediaID)
		}
		if len(raw) > 86<<20 {
			return fmt.Errorf("%s 素材超过 64MB", mediaID)
		}
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil {
		return fmt.Errorf("%s 只接受 data URL 或公开 HTTPS 地址", mediaID)
	}
	return nil
}

func WorkflowFieldValue(field settingsdto.WorkflowFieldMapping, input WorkflowRunInput, capability string) (any, bool, error) {
	source := strings.TrimSpace(field.Source)
	mediaSource := source == "referenceImage" || source == "referenceVideo" || source == "referenceAudio" || source == "mask"
	if input.FieldValues != nil && !mediaSource && !field.RandomEnabled {
		if value, ok := input.FieldValues["field:"+field.NodeID+":"+field.FieldName]; ok {
			return value, !workflowValueEmpty(value), nil
		}
		if source != "" {
			if value, ok := input.FieldValues["source:"+source]; ok {
				return value, !workflowValueEmpty(value), nil
			}
		}
	}
	var value any
	switch source {
	case "":
		value = firstWorkflowValue(field.FieldValue, field.Value, field.DefaultValue, field.Default)
		if field.RandomEnabled {
			maxLimit := float64(0)
			if IsManagementSeedField(field.FieldName) {
				maxLimit = 1<<32 - 1
			}
			generated, err := randomWorkflowNumber(field, maxLimit)
			if err != nil {
				return nil, false, err
			}
			value = generated
		}
	case "prompt":
		value = input.Prompt
	case "systemPrompt":
		value = input.SystemPrompt
	case "referenceImage", "referenceVideo", "referenceAudio", "mask":
		index := field.SourceIndex
		if source == "referenceImage" && field.ImageOrder > 0 {
			index = field.ImageOrder - 1
		}
		if source == "mask" {
			if input.Mask != "" {
				value = map[string]any{"mediaId": "mask"}
			}
		} else {
			var refs []string
			prefix := "image"
			switch source {
			case "referenceImage":
				refs = input.ReferenceImages
			case "referenceVideo":
				refs, prefix = input.ReferenceVideos, "video"
			case "referenceAudio":
				refs, prefix = input.ReferenceAudios, "audio"
			}
			if index >= 0 && index < len(refs) && strings.TrimSpace(refs[index]) != "" {
				value = map[string]any{"mediaId": fmt.Sprintf("%s:%d", prefix, index)}
			}
		}
	case "size":
		value = input.Size
	case "aspectRatio":
		value = workflowAspectRatioValue(field, input.Size)
	case "width", "height":
		index := 0
		if source == "height" {
			index = 1
		}
		value = workflowDimensionPart(capability, input.Size, input.VideoQuality, index)
	case "count":
		value = input.Count
	case "quality":
		value = input.Quality
	case "transparentBackground":
		value = input.TransparentBackground
	case "videoSeconds":
		value = workflowVideoFieldValue(field, input.VideoSeconds, normalizeWorkflowDurationToken)
	case "vquality":
		value = workflowVideoFieldValue(field, input.VideoQuality, normalizeWorkflowResolutionToken)
	case "videoGenerateAudio":
		value = input.VideoGenerateAudio
	case "videoWatermark":
		value = input.VideoWatermark
	case "audioVoice":
		value = input.AudioVoice
	case "audioFormat":
		value = input.AudioFormat
	case "audioSpeed":
		value = input.AudioSpeed
	case "audioInstructions":
		value = input.AudioInstructions
	default:
		return nil, false, fmt.Errorf("不支持的来源 %q", source)
	}
	return value, !workflowValueEmpty(value), nil
}

func workflowValueEmpty(value any) bool {
	if value == nil {
		return true
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text) == ""
	}
	return false
}

func firstWorkflowValue(values ...any) any {
	for _, value := range values {
		if !workflowValueEmpty(value) {
			return value
		}
	}
	return nil
}

func randomWorkflowNumber(field settingsdto.WorkflowFieldMapping, maxLimit float64) (any, error) {
	const defaultMax = float64(9007199254740991)
	minimum, hasMinimum := workflowFieldBound(field.Min, field.Options, "min", "minValue", "min_value")
	maximum, hasMaximum := workflowFieldBound(field.Max, field.Options, "max", "maxValue", "max_value")
	step, hasStep := workflowFieldBound(field.Step, field.Options, "step", "stepValue", "step_value")
	if !hasMinimum {
		minimum = 0
	}
	if !hasMaximum {
		maximum = defaultMax
	}
	if maxLimit > 0 && maximum > maxLimit {
		maximum = maxLimit
	}
	if maximum < minimum {
		return nil, errors.New("工作流随机值最大值不能小于最小值")
	}
	if math.IsNaN(minimum) || math.IsInf(minimum, 0) || math.Trunc(minimum) != minimum || minimum < float64(math.MinInt64) || minimum >= float64(math.MaxInt64) ||
		math.IsNaN(maximum) || math.IsInf(maximum, 0) || math.Trunc(maximum) != maximum || maximum < float64(math.MinInt64) || maximum >= float64(math.MaxInt64) {
		return nil, errors.New("工作流随机值范围不是有效整数")
	}
	stepInteger := int64(1)
	if hasStep {
		if math.IsNaN(step) || math.IsInf(step, 0) || math.Trunc(step) != step || step <= 0 || step >= float64(math.MaxInt64) {
			return nil, errors.New("工作流随机值步长不是有效整数")
		}
		stepInteger = int64(step)
	}
	minimumInteger := int64(minimum)
	maximumInteger := int64(maximum)
	rangeSize := new(big.Int).Sub(big.NewInt(maximumInteger), big.NewInt(minimumInteger))
	rangeSize.Div(rangeSize, big.NewInt(stepInteger))
	rangeSize.Add(rangeSize, big.NewInt(1))
	offset, err := rand.Int(rand.Reader, rangeSize)
	if err != nil {
		return nil, fmt.Errorf("生成工作流随机值失败：%w", err)
	}
	return offset.Mul(offset, big.NewInt(stepInteger)).Add(offset, big.NewInt(minimumInteger)).Int64(), nil
}
