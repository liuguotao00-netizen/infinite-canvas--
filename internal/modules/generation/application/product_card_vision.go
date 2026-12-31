// 商品卡 VLM 同步识图用例（归口 generation 模块）：
// 直接向 ExecuteDirectTextStep 传入 "resource:<id>"，100% 复用 hydrateTextMessageMedia 单源完成
// 资源归属/MIME 校验、内存压缩以及按协议自动切换对象存储预签名 URL 或 Base64，彻底消灭 bootstrap 胶水。

package application

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"

	"github.com/google/uuid"

	billingsvc "mfncanvas/internal/modules/billing/service"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/kernel"
)

const analyzeProductVisionMaxOutputTokens = 2048

// AnalyzeProductCard 基于 1-5 张托管商品实拍图执行 VLM 同步识图，返回待核对的结构化商品事实卡草稿。
func (svc Service) AnalyzeProductCard(ctx context.Context, actor Actor, req generationdto.AnalyzeProductCardRequest) (generationdto.AnalyzeProductCardResponse, error) {
	resourceIDs, productHint, preferredModel, err := generationsvc.ValidateAnalyzeProductCardRequest(req)
	if err != nil {
		return generationdto.AnalyzeProductCardResponse{}, err
	}
	if svc.deps.Channels.ListAgentTextModels == nil {
		return generationdto.AnalyzeProductCardResponse{}, kernel.NewBusinessError(kernel.ReasonUnavailable, "商品识图服务暂不可用，请稍后重试")
	}

	selected, err := svc.selectProductVisionModel(ctx, actor.ID, preferredModel, len(resourceIDs))
	if err != nil {
		return generationdto.AnalyzeProductCardResponse{}, err
	}

	userPrompt := generationsvc.BuildProductCardAnalyzeUserPrompt(productHint, len(resourceIDs))
	contentParts := make([]any, 0, 1+len(resourceIDs))
	contentParts = append(contentParts, map[string]any{"type": "text", "text": userPrompt})
	for _, resID := range resourceIDs {
		contentParts = append(contentParts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]any{"url": "resource:" + resID},
		})
	}

	cfg := make(map[string]any, len(selected.Config)+2)
	maps.Copy(cfg, selected.Config)
	logicalModelID := strings.TrimSpace(selected.LogicalModelID)
	var channelID, modelKey string
	if logicalModelID != "" {
		// 逻辑模型模式清理渠道直选键，交由 ExecuteDirectTextStep 完成路由与同价备线故障转移。
		for _, key := range []string{
			"channelId", "channelModelKey", "model", "providerModelKey", "interfaceType",
			"protocolRelease", "priceRevision", "profileRevision", "priceTierId", "capabilityConfig",
		} {
			delete(cfg, key)
		}
	} else {
		channelID = strings.TrimSpace(selected.ChannelID)
		modelKey = strings.TrimSpace(selected.ModelKey)
		cfg["channelId"] = channelID
		if modelKey != "" {
			cfg["model"] = modelKey
		}
	}

	directReq := generationdto.DirectTextStepRequest{
		IdempotencyKey:  "pcard_analyze_" + uuid.NewString(),
		ClientTaskID:    "pcard-" + uuid.NewString()[:12],
		Operation:       "product_card_analyze",
		LogicalModelID:  logicalModelID,
		ChannelID:       channelID,
		Model:           modelKey,
		Prompt:          userPrompt,
		SystemPrompt:    generationsvc.ProductCardAnalyzeSystemPrompt(),
		Messages:        []generationdto.DirectTextMessage{{Role: "user", Content: contentParts}},
		MaxOutputTokens: analyzeProductVisionMaxOutputTokens,
		Metadata:        map[string]any{"source": "product_card_analyze"},
		Config:          cfg,
	}

	directRes, err := svc.ExecuteDirectTextStep(ctx, actor, directReq, nil)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			return generationdto.AnalyzeProductCardResponse{}, context.Canceled
		}
		var appErr *kernel.AppError
		if errors.As(err, &appErr) && appErr != nil {
			return generationdto.AnalyzeProductCardResponse{}, err
		}
		if errors.Is(err, billingsvc.ErrModelPriceNotConfigured) ||
			errors.Is(err, billingsvc.ErrGroupFXNotConfigured) ||
			errors.Is(err, billingsvc.ErrPricingCatalogUnavailable) {
			return generationdto.AnalyzeProductCardResponse{}, kernel.NewBusinessError(kernel.ReasonUnavailable, "当前视觉模型计费配置暂不可用，请联系管理员处理")
		}
		return generationdto.AnalyzeProductCardResponse{}, kernel.WrapAppError(http.StatusBadGateway, "视觉模型调用失败，请稍后重试", err)
	}
	if directRes == nil {
		return generationdto.AnalyzeProductCardResponse{}, kernel.NewBusinessError(kernel.ReasonBadGateway, "视觉模型未返回结果，请重试")
	}
	if errMsg := strings.TrimSpace(directRes.Error); errMsg != "" {
		return generationdto.AnalyzeProductCardResponse{}, mapDirectVisionStepError(directRes.ErrorCode, errMsg, directRes.Retryable)
	}
	if strings.TrimSpace(directRes.Text) == "" {
		return generationdto.AnalyzeProductCardResponse{}, kernel.NewBusinessError(kernel.ReasonBadGateway, "视觉模型返回内容为空，请重试")
	}

	modelLabel := strings.TrimSpace(selected.ModelKey)
	if modelLabel == "" {
		modelLabel = strings.TrimSpace(selected.DisplayName)
	}
	if modelLabel == "" {
		modelLabel = logicalModelID
	}
	return generationsvc.ParseAnalyzeProductCardOutput(directRes.Text, modelLabel)
}

func (svc Service) selectProductVisionModel(ctx context.Context, userID, preferred string, imageCount int) (channelssvc.AgentTextModelInfo, error) {
	models, err := svc.deps.Channels.ListAgentTextModels(ctx, userID)
	if err != nil {
		return channelssvc.AgentTextModelInfo{}, err
	}
	preferred = strings.TrimSpace(preferred)
	if preferred != "" {
		for _, item := range models {
			if strings.EqualFold(strings.TrimSpace(item.LogicalModelID), preferred) ||
				strings.EqualFold(strings.TrimSpace(item.ModelKey), preferred) ||
				strings.EqualFold(strings.TrimSpace(item.DisplayName), preferred) {
				return validateProductVisionModelCapacity(item, imageCount)
			}
		}
		if svc.deps.Channels.ResolveAgentTextModel != nil {
			if resolved, resolveErr := svc.deps.Channels.ResolveAgentTextModel(ctx, userID, preferred, "", "", nil); resolveErr == nil {
				return validateProductVisionModelCapacity(resolved, imageCount)
			}
		}
		return channelssvc.AgentTextModelInfo{}, kernel.BadRequest("指定的视觉模型不可用，请选择当前账号可用的视觉模型")
	}
	maxSupported := 0
	for _, item := range models {
		if !item.SupportsImages || item.MaxImages <= 0 {
			continue
		}
		if item.MaxImages >= imageCount {
			return item, nil
		}
		if item.MaxImages > maxSupported {
			maxSupported = item.MaxImages
		}
	}
	if maxSupported > 0 {
		return channelssvc.AgentTextModelInfo{}, kernel.BadRequest(fmt.Sprintf("当前可用视觉模型单次最多支持 %d 张图片，请减少图片后重试", maxSupported))
	}
	return channelssvc.AgentTextModelInfo{}, kernel.NewBusinessError(kernel.ReasonUnavailable, "当前尚未配置支持图片识别的视觉模型，请联系管理员启用多模态视觉模型")
}

func validateProductVisionModelCapacity(info channelssvc.AgentTextModelInfo, imageCount int) (channelssvc.AgentTextModelInfo, error) {
	if !info.SupportsImages || info.MaxImages <= 0 {
		return channelssvc.AgentTextModelInfo{}, kernel.BadRequest("所选模型不支持图片输入，请切换支持视觉识别的模型")
	}
	if info.MaxImages < imageCount {
		return channelssvc.AgentTextModelInfo{}, kernel.BadRequest(fmt.Sprintf("所选视觉模型单次最多支持 %d 张图片，请减少图片后重试", info.MaxImages))
	}
	return info, nil
}

func mapDirectVisionStepError(code, msg string, retryable bool) error {
	var reason kernel.ErrorReason
	switch strings.ToLower(strings.TrimSpace(code)) {
	case string(kernel.ReasonRateLimited):
		reason = kernel.ReasonRateLimited
	case string(kernel.ReasonStepTimeout), string(kernel.ReasonTimeout):
		reason = kernel.ReasonStepTimeout
	case string(kernel.ReasonUnavailable):
		reason = kernel.ReasonUnavailable
	case string(kernel.ReasonInsufficientPoolCredits):
		reason = kernel.ReasonInsufficientPoolCredits
	default:
		reason = kernel.ReasonBadGateway
	}
	appErr := kernel.NewBusinessError(reason, msg)
	appErr.Retryable = retryable
	return appErr
}
