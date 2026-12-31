// 商品卡 VLM 一键识图填卡的纯域校验、提示词构造与结果清洗解析。

package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/anchorcard"
	sharedassets "mfncanvas/internal/shared/assets"
)

const (
	maxAnalyzeProductImages        = anchorcard.MaxProductImages
	maxAnalyzeProductHintRunes     = 500
	maxAnalyzeProductModelRunes    = 120
	maxAnalyzeSellingPoints        = anchorcard.MaxSellingPoints
	maxAnalyzeWarnings             = 10
	defaultAnalyzeDraftCheckNotice = "以下为 AI 识图草稿，请按需微调商品实物规格与卖点后保存"
)

// ProductCardAnalyzeSystemPrompt 返回防幻觉电商商品事实卡视觉分析中文系统提示词。
func ProductCardAnalyzeSystemPrompt() string {
	return strings.TrimSpace(`你是资深电商商品视觉资产与合规审校专家。请严格基于商品实拍图（及可选补充线索）提取客观、可核验的商品事实卡草稿。
核心防幻觉与合规红线：
1. 只描述图片直接可见的外观事实：配色、材质质感、结构造型、按键/接口/配件、Logo 与印刷位置。
2. 严禁编造或猜测图片不可见的规格参数（电池容量、芯片型号、防水等级、成分含量、克重、认证资质、质保、价格），不可见项留空并在 warnings 提醒商家核对补充。
3. sellingPoints 提炼 2-5 条可见客观卖点，严禁《广告法》与平台违禁极限词或未核实功效词（如「第一」「顶级」「绝对」「国家级」「全网最低」「根治」「100%有效」）。
4. avoidClaims 结合商品品类提醒后续 AI 禁止编造的功效、参数与违禁表述。
仅输出一个合法 UTF-8 JSON 对象（无 Markdown 围栏与额外文字）：
{"name":"商品名称(<=60字)","visualAnchor":"颜色/材质/结构/Logo等外观锁定描述","verifiedSpecs":"仅画面可见规格与配件","sellingPoints":["客观卖点1","客观卖点2"],"avoidClaims":"禁止编造的声明与违禁词提醒","warnings":["需商家人工核对的待确认项"]}`)
}

// BuildProductCardAnalyzeUserPrompt 构造包含图片张数与商家补充线索的识图用户提示词。
func BuildProductCardAnalyzeUserPrompt(productHint string, imageCount int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "请分析以下 %d 张商品图片，输出严格符合格式要求的 JSON 商品事实卡草稿。\n", imageCount)
	if hint := strings.TrimSpace(productHint); hint != "" {
		fmt.Fprintf(&b, "商家补充线索：%s（仅作上下文参考，图片未体现的硬参数请在 warnings 中提醒核对）。\n", hint)
	}
	b.WriteString("请只返回 JSON 对象本身。")
	return b.String()
}

// ValidateAnalyzeProductCardRequest 校验商品识图请求：强制 1-5 张托管 resource:<id> 资源键，防外链 SSRF 与越界入参。
func ValidateAnalyzeProductCardRequest(req generationdto.AnalyzeProductCardRequest) (resourceIDs []string, productHint, preferredModel string, err error) {
	if len(req.ImageStorageKeys) == 0 {
		return nil, "", "", kernel.BadRequest("请至少提供 1 张商品实拍图")
	}
	seen := make(map[string]struct{}, len(req.ImageStorageKeys))
	resourceIDs = make([]string, 0, len(req.ImageStorageKeys))
	for _, rawKey := range req.ImageStorageKeys {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			continue
		}
		if !strings.HasPrefix(key, "resource:") {
			return nil, "", "", kernel.BadRequest("商品识图仅支持已上传的托管图片资源（resource:<id>）")
		}
		resID := strings.TrimSpace(strings.TrimPrefix(key, "resource:"))
		if !isValidVisionResourceID(resID) {
			return nil, "", "", kernel.BadRequest("商品图片资源键格式无效")
		}
		if _, dup := seen[resID]; !dup {
			seen[resID] = struct{}{}
			resourceIDs = append(resourceIDs, resID)
			if len(resourceIDs) > maxAnalyzeProductImages {
				return nil, "", "", kernel.BadRequest(fmt.Sprintf("单次识图最多支持 %d 张商品图片", maxAnalyzeProductImages))
			}
		}
	}
	if len(resourceIDs) == 0 {
		return nil, "", "", kernel.BadRequest("请至少提供 1 张有效的商品图片资源")
	}
	productHint = strings.TrimSpace(req.ProductHint)
	if utf8.RuneCountInString(productHint) > maxAnalyzeProductHintRunes {
		return nil, "", "", kernel.BadRequest("商品补充说明不能超过 500 个字符")
	}
	preferredModel = strings.TrimSpace(req.Model)
	if utf8.RuneCountInString(preferredModel) > maxAnalyzeProductModelRunes {
		return nil, "", "", kernel.BadRequest("模型标识长度不能超过 120 个字符")
	}
	return resourceIDs, productHint, preferredModel, nil
}

func isValidVisionResourceID(id string) bool {
	if id == "" || len(id) > sharedassets.MaxResourceReferenceIDLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		if c := id[i]; !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// ParseAnalyzeProductCardOutput 从 VLM 原始输出中清洗并解析结构化商品卡草稿（长度严格对齐 anchorcard 唯一权威上限）。
func ParseAnalyzeProductCardOutput(rawText, modelName string) (generationdto.AnalyzeProductCardResponse, error) {
	jsonText, ok := extractFirstVisionJSONObject(rawText)
	if !ok {
		return generationdto.AnalyzeProductCardResponse{}, kernel.NewBusinessError(kernel.ReasonBadGateway, "视觉模型未返回可解析的商品结构化信息，请重试或更换模型")
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(jsonText), &payload); err != nil || len(payload) == 0 {
		return generationdto.AnalyzeProductCardResponse{}, kernel.NewBusinessError(kernel.ReasonBadGateway, "视觉模型返回的商品 JSON 格式无效，请重试")
	}
	res := generationdto.AnalyzeProductCardResponse{
		Name:          kernel.TruncateRunes(coerceVisionFlexText(payload["name"], "、"), anchorcard.MaxNameRunes),
		VisualAnchor:  kernel.TruncateRunes(coerceVisionFlexText(payload["visualAnchor"], "、"), anchorcard.MaxMidTextRunes),
		VerifiedSpecs: kernel.TruncateRunes(coerceVisionFlexText(payload["verifiedSpecs"], "；"), anchorcard.MaxLongTextRunes),
		SellingPoints: cleanVisionStringList(payload["sellingPoints"], maxAnalyzeSellingPoints, anchorcard.MaxSellingPointRunes),
		AvoidClaims:   kernel.TruncateRunes(coerceVisionFlexText(payload["avoidClaims"], "；"), anchorcard.MaxMidTextRunes),
		Warnings:      cleanVisionStringList(payload["warnings"], maxAnalyzeWarnings, anchorcard.MaxSellingPointRunes),
		Model:         strings.TrimSpace(modelName),
	}
	if res.Name == "" && res.VisualAnchor == "" && len(res.SellingPoints) == 0 {
		return generationdto.AnalyzeProductCardResponse{}, kernel.NewBusinessError(kernel.ReasonBadGateway, "视觉模型未能识别出有效商品特征，请更换更清晰的实拍图重试")
	}
	if len(res.Warnings) == 0 {
		res.Warnings = []string{defaultAnalyzeDraftCheckNotice}
	}
	return res, nil
}

// extractFirstVisionJSONObject 剥离 BOM、Markdown 代码围栏与前后说明文字，按转义感知精确提取首个完整 JSON 对象。
func extractFirstVisionJSONObject(raw string) (string, bool) {
	cleaned := strings.TrimSpace(strings.TrimPrefix(raw, "\uFEFF"))
	if startFence := strings.Index(cleaned, "```"); startFence >= 0 {
		rest := cleaned[startFence+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			rest = rest[nl+1:]
		}
		if endFence := strings.Index(rest, "```"); endFence >= 0 {
			cleaned = strings.TrimSpace(rest[:endFence])
		} else {
			cleaned = strings.TrimSpace(rest)
		}
	}
	start := strings.IndexByte(cleaned, '{')
	if start < 0 {
		return "", false
	}
	depth, inString, escaped := 0, false, false
	for i := start; i < len(cleaned); i++ {
		ch := cleaned[i]
		if inString {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
		} else if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				return strings.TrimSpace(cleaned[start : i+1]), true
			}
		}
	}
	return "", false
}

func coerceVisionFlexText(value any, sep string) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case []any:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			if s := coerceVisionFlexText(item, sep); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, sep)
	case map[string]any:
		parts := make([]string, 0, len(v))
		for k, val := range v {
			if s := coerceVisionFlexText(val, sep); s != "" {
				parts = append(parts, strings.TrimSpace(k)+"："+s)
			}
		}
		return strings.Join(parts, sep)
	default:
		return ""
	}
}

func cleanVisionStringList(value any, maxItems, maxRunes int) []string {
	var rawItems []string
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			if s := coerceVisionFlexText(item, "、"); s != "" {
				rawItems = append(rawItems, s)
			}
		}
	case string:
		for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == '\n' || r == '；' || r == ';' }) {
			if s := strings.TrimSpace(part); s != "" {
				rawItems = append(rawItems, s)
			}
		}
	}
	out := make([]string, 0, len(rawItems))
	seen := make(map[string]struct{}, len(rawItems))
	for _, raw := range rawItems {
		item := kernel.TruncateRunes(strings.TrimLeft(raw, "-•*·0123456789.、)） "), maxRunes)
		if item == "" {
			continue
		}
		if _, dup := seen[item]; !dup {
			seen[item] = struct{}{}
			out = append(out, item)
			if len(out) >= maxItems {
				break
			}
		}
	}
	return out
}
