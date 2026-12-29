package application

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
)

const (
	taskPricePolicyChannel = "channel"
	taskPricePolicyUnified = "unified"
)

// TaskPrice 是绑定指定策略/渠道/价档/逻辑模型版本的一次报价，不接受 HTTP 客户端直接写入。
// 金额语义明确分离：
//   - Amount：报价预计金额（展示口径，也是消费上限来源）；
//   - ReservedAmount：当前报价对应的实际冻结需求（视频 Token 等可含预占缓冲）；
//   - AuthorizedHoldLimit：授权允许冻结上限（必须覆盖实际冻结）；
//   - ChargeLimit：允许最终实扣的最高金额；
//   - ExpiresAt：授权有效期（为零表示仅报价预览，不约束创建）。
type TaskPrice struct {
	Amount                 int64     `json:"amountMicrocredits"`
	ReservedAmount         int64     `json:"reservedAmountMicrocredits,omitempty"`
	AuthorizedHoldLimit    int64     `json:"authorizedHoldLimitMicrocredits,omitempty"`
	ChargeLimit            int64     `json:"chargeLimitMicrocredits,omitempty"`
	BillingMode            string    `json:"billingMode,omitempty"`
	Quantity               int64     `json:"quantity,omitempty"`
	BusinessQuantity       int64     `json:"businessQuantity,omitempty"`
	ExpiresAt              time.Time `json:"expiresAt,omitzero"`
	Tier                   string    `json:"tier,omitempty"`
	Version                int64     `json:"version,omitempty"`
	Channel                string    `json:"channel,omitempty"`
	Model                  string    `json:"model,omitempty"`
	PricePolicy            string    `json:"pricePolicy,omitempty"`
	LogicalModelID         string    `json:"logicalModelId,omitempty"`
	LogicalModelRevisionID string    `json:"logicalModelRevisionId,omitempty"`
}

// normalizeTaskPrice 为缺省的新金额字段提供同一报价口径的补全（仅内部构造缺字段时），
// 已显式设置的冻结上限/消费上限不会被静默抬高。
func normalizeTaskPrice(price TaskPrice) TaskPrice {
	if price.ReservedAmount <= 0 {
		price.ReservedAmount = price.Amount
	}
	if price.ChargeLimit <= 0 {
		price.ChargeLimit = price.Amount
	}
	if price.AuthorizedHoldLimit <= 0 {
		price.AuthorizedHoldLimit = max(price.ReservedAmount, price.ChargeLimit)
	}
	if strings.TrimSpace(price.PricePolicy) == "" {
		price.PricePolicy = taskPricePolicyChannel
	}
	return price
}

// sameTaskPriceQuote 核对本次报价的计价来源、版本、规格与金额口径是否与冻结授权一致；
// 实际冻结金额不作为严格相等项（允许授权冻结上限覆盖含缓冲预占）。
func sameTaskPriceQuote(limit, current TaskPrice) bool {
	a, b := normalizeTaskPrice(limit), normalizeTaskPrice(current)
	if a.PricePolicy != b.PricePolicy || a.Version != b.Version || a.Tier != b.Tier || a.Channel != b.Channel || a.Model != b.Model ||
		a.LogicalModelID != b.LogicalModelID || a.LogicalModelRevisionID != b.LogicalModelRevisionID {
		return false
	}
	if a.Amount != b.Amount || a.ChargeLimit != b.ChargeLimit {
		return false
	}
	if a.BillingMode != "" && b.BillingMode != "" && a.BillingMode != b.BillingMode {
		return false
	}
	if a.Quantity > 0 && b.Quantity > 0 && a.Quantity != b.Quantity {
		return false
	}
	if a.BusinessQuantity > 0 && b.BusinessQuantity > 0 && a.BusinessQuantity != b.BusinessQuantity {
		return false
	}
	return true
}

// taskPriceSnapshot 统一生成冻结报价快照：
//   - channel 策略绑定实际渠道、模型与销售价档；
//   - unified 策略只绑定逻辑模型身份与修订版本（不锁定线路），供应商成本另在账单快照记录。
func taskPriceSnapshot(price TaskPrice, fallbackTier, channelID, modelKey string, routed *generationsvc.RoutedTaskSelection) TaskPrice {
	snapshot := price
	policy := strings.ToLower(strings.TrimSpace(snapshot.PricePolicy))
	if policy == "" {
		policy = taskPricePolicyChannel
	}
	snapshot.PricePolicy = policy
	if routed != nil && routed.Routed != nil && policy == taskPricePolicyUnified {
		logical := routed.Routed.LogicalModel
		snapshot.Channel = ""
		snapshot.Model = strings.TrimSpace(logical.Code)
		snapshot.Tier = strings.TrimSpace(logical.ID)
		snapshot.LogicalModelID = strings.TrimSpace(logical.ID)
		snapshot.LogicalModelRevisionID = strings.TrimSpace(routed.Routed.Revision.ID)
		if snapshot.Version == 0 {
			snapshot.Version = int64(routed.Routed.Revision.Version)
		}
		return snapshot
	}
	if strings.TrimSpace(snapshot.Tier) == "" {
		snapshot.Tier = strings.TrimSpace(fallbackTier)
	}
	snapshot.Channel = strings.TrimSpace(channelID)
	snapshot.Model = strings.TrimSpace(modelKey)
	if routed != nil && routed.Routed != nil {
		snapshot.LogicalModelID = strings.TrimSpace(routed.Routed.LogicalModel.ID)
		snapshot.LogicalModelRevisionID = strings.TrimSpace(routed.Routed.Revision.ID)
	}
	return snapshot
}

// taskBillingReserveParams 打包建单事务内计费预占所需的只读上下文。
type taskBillingReserveParams struct {
	Actor           Actor
	Req             generationsvc.CreateTaskRequest
	TaskType        string
	Input           map[string]any
	Channel         channelsdto.ChannelRuntime
	Row             ChannelModel
	ModelKey        string
	RoutedSelection *generationsvc.RoutedTaskSelection
	TrustedTurn     resolvedAgentTurn
	CreditsEnabled  bool
	Preview         *TaskPrice
	Limit           *TaskPrice
	Consume         func(*gorm.DB) error
}

// taskBillingReserveResult 返回事务内计费预占产出的账单 ID 与预占积分额度。
type taskBillingReserveResult struct {
	OrderID string
	Credits float64
}

// referenceVideoBillingEnabled 解析当前建单路径的参考视频权威时长校验开关：
// unified 策略下只要逻辑模型（用户售价侧）或所选候选渠道（供应商成本侧）任一侧开启 ReferenceVideoBilling，
// 均开启参考视频权威时长校验，防止成本侧被客户端伪造 durationMs 污染；channel 策略下以渠道模型开关为准。
func referenceVideoBillingEnabled(params taskBillingReserveParams) bool {
	if params.RoutedSelection != nil && params.RoutedSelection.Routed != nil &&
		strings.EqualFold(strings.TrimSpace(params.RoutedSelection.Routed.LogicalModel.PricePolicy), taskPricePolicyUnified) {
		return params.RoutedSelection.Routed.LogicalModel.ReferenceVideoBilling || params.Row.ReferenceVideoBilling
	}
	return params.Row.ReferenceVideoBilling
}

// reserveTaskBillingInTx 在同一事务内完成报价复核、授权消费、积分预占并返回账单 ID 与预占额度。
func (svc Service) reserveTaskBillingInTx(tx *gorm.DB, txNow time.Time, params taskBillingReserveParams) (taskBillingReserveResult, error) {
	if txNow.IsZero() {
		txNow = time.Now().UTC()
	}
	// 仅限已报价请求：和任务、预占共享同一事务；先前命中幂等回执时不会到达这里。
	consumeAuthorization := func() error {
		if params.Limit == nil {
			return nil
		}
		if params.Consume == nil {
			return errors.New("缺少授权消费能力")
		}
		return params.Consume(tx)
	}
	if !params.CreditsEnabled {
		free := taskPriceSnapshot(TaskPrice{}, "", params.Channel.ID, params.ModelKey, params.RoutedSelection)
		if params.Preview != nil {
			*params.Preview = free
		}
		if params.Limit != nil && !sameTaskPriceQuote(*params.Limit, free) {
			return taskBillingReserveResult{}, errors.New("计费配置已变更")
		}
		if err := consumeAuthorization(); err != nil {
			return taskBillingReserveResult{}, err
		}
		return taskBillingReserveResult{}, nil
	}

	refVideoBilling := referenceVideoBillingEnabled(params)
	if err := resolveAuthoritativeReferenceVideos(tx, params.Actor.ID, params.Input, refVideoBilling); err != nil {
		return taskBillingReserveResult{}, err
	}
	billInput := generationsvc.GenerationInputForBilling(params.Input)
	refUsage := referenceVideoUsageFromTaskInput(params.Input, billInput)
	if err := generationsvc.ValidateReferenceVideoUsageForReserve(refVideoBilling, refUsage); err != nil {
		return taskBillingReserveResult{}, err
	}
	decision := channelsvc.ChannelSelectionDecisionFromInput(params.Input, nil)
	if params.RoutedSelection != nil {
		decision = channelsvc.ChannelSelectionDecisionFromInput(params.Input, params.RoutedSelection.Routed)
	}
	priceTierID := decision.PriceTierID
	if priceTierID == "" {
		return taskBillingReserveResult{}, channelsvc.ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
	}
	usage := billingsvc.DeriveBillingUsage(params.Row.Capability, billInput, generationsvc.CountBillingImageInputs(params.Input), refUsage.Count, refUsage.Seconds, priceTierID)
	if usage.BusinessQuantity <= 0 && strings.TrimSpace(params.Row.Capability) == "video" {
		return taskBillingReserveResult{}, kernel.BadRequest("缺少视频时长（videoSeconds）")
	}
	quoteReq := billingsvc.QuoteRequestFromUsage(params.Actor.ID, params.ModelKey, params.Channel.ID, usage)
	if params.RoutedSelection != nil && params.RoutedSelection.Routed != nil {
		quoteReq.LogicalModelID = params.RoutedSelection.Routed.LogicalModel.ID
		quoteReq.PricePolicy = params.RoutedSelection.Routed.LogicalModel.PricePolicy
	}
	normalizedLimit := normalizeTaskPrice(TaskPrice{})
	if params.Limit != nil {
		normalizedLimit = normalizeTaskPrice(*params.Limit)
		if !normalizedLimit.ExpiresAt.IsZero() && !txNow.Before(normalizedLimit.ExpiresAt) {
			return taskBillingReserveResult{}, errors.New("报价已过期，请重新授权")
		}
	}
	var snapshot TaskPrice
	priceComputed := false
	if params.Preview != nil || params.Limit != nil {
		if svc.deps.Billing.QuotePrice == nil {
			return taskBillingReserveResult{}, errors.New("报价服务不可用")
		}
		price, e := svc.deps.Billing.QuotePrice(tx, quoteReq)
		if e != nil {
			return taskBillingReserveResult{}, e
		}
		if price == nil || price.AmountMicrocredits <= 0 {
			return taskBillingReserveResult{}, errors.New("无法确定单次授权额度")
		}
		snapshot = taskPriceSnapshot(TaskPrice{
			Amount: price.AmountMicrocredits, ReservedAmount: price.ReservedHoldMicrocredits,
			AuthorizedHoldLimit: price.AuthorizedHoldLimitMicrocredits, ChargeLimit: price.ChargeLimitMicrocredits,
			BillingMode: price.BillingMode, Quantity: price.Quantity, BusinessQuantity: price.BusinessQuantity,
			Tier: price.TierID, Version: price.PriceVersion, PricePolicy: price.PricePolicy,
		}, priceTierID, params.Channel.ID, params.ModelKey, params.RoutedSelection)
		priceComputed = true
		if params.Preview != nil {
			*params.Preview = snapshot
			return taskBillingReserveResult{}, nil
		}
		// 冻结授权与当前复算报价必须同源同版本：计价策略/版本/规格/消费上限变化一律重新授权；
		// 实际冻结（可含缓冲）只要求不超过授权冻结上限，绝不能静默接受过期或不一致报价。
		if params.Limit != nil {
			if !sameTaskPriceQuote(normalizedLimit, snapshot) {
				return taskBillingReserveResult{}, errors.New("报价已变化，请重新授权")
			}
			if normalizedLimit.AuthorizedHoldLimit < snapshot.ReservedAmount {
				return taskBillingReserveResult{}, errors.New("授权冻结上限不足，请重新授权")
			}
			if normalizedLimit.ChargeLimit < snapshot.ChargeLimit {
				return taskBillingReserveResult{}, errors.New("授权消费上限不足，请重新授权")
			}
			if params.TrustedTurn.MaxCreditsMicrocredits > 0 && snapshot.ReservedAmount > params.TrustedTurn.MaxCreditsMicrocredits {
				return taskBillingReserveResult{}, kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮 Agent 积分预算不足")
			}
		}
	} else if svc.deps.Billing.QuoteModelPrice == nil {
		return taskBillingReserveResult{}, errors.New("模型报价能力未配置")
	}
	if params.Limit == nil {
		if err := svc.deps.Billing.QuoteModelPrice(tx, quoteReq); err != nil {
			return taskBillingReserveResult{}, channelsvc.ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
		}
	}
	if svc.deps.Billing.ReserveBillingForModel == nil {
		return taskBillingReserveResult{}, errors.New("计费预授权能力未配置")
	}
	reserveReq := billingsvc.ReserveRequestFromQuote(quoteReq, params.Req.IdempotencyKey, params.Row.Capability, "", "create_task:"+params.TaskType)
	if params.TrustedTurn.TurnID != "" {
		// 任务与订单始终记录同一轮次 ID；积分上限为 0 时不设正数上限（仅关闭自动付费）。
		reserveReq.AgentTurnID = params.TrustedTurn.TurnID
		reserveReq.MaxCreditsMicrocredits = params.TrustedTurn.MaxCreditsMicrocredits
	}
	order, err := svc.deps.Billing.ReserveBillingForModel(tx, reserveReq)
	if err != nil {
		return taskBillingReserveResult{}, err
	}
	if order == nil {
		return taskBillingReserveResult{}, errors.New("计费预授权未返回账单")
	}
	if params.Limit != nil {
		if !priceComputed {
			return taskBillingReserveResult{}, errors.New("报价快照缺失，请重新授权")
		}
		// 实际预占必须等于当前复算报价的冻结需求，且不超过授权冻结上限；消费上限不得超过授权消费上限。
		if order.ReservedAmountMicrocredits <= 0 || order.ReservedAmountMicrocredits != snapshot.ReservedAmount {
			return taskBillingReserveResult{}, errors.New("预占额度与当前报价不一致，请重新授权")
		}
		if order.ReservedAmountMicrocredits > normalizedLimit.AuthorizedHoldLimit {
			return taskBillingReserveResult{}, errors.New("实际冻结金额超过授权冻结上限")
		}
		if order.AuthorizedHoldLimitMicrocredits > 0 && order.ReservedAmountMicrocredits > order.AuthorizedHoldLimitMicrocredits {
			return taskBillingReserveResult{}, errors.New("实际冻结金额超过账单冻结上限")
		}
		if order.BillingMode != billingdto.BillingModeToken {
			if !order.ChargeLimitSet || order.ChargeLimitMicrocredits <= 0 || order.ChargeLimitMicrocredits != snapshot.ChargeLimit || order.ChargeLimitMicrocredits > normalizedLimit.ChargeLimit {
				return taskBillingReserveResult{}, errors.New("消费上限与授权不一致")
			}
		}
		if order.AmountMicrocredits != snapshot.Amount {
			return taskBillingReserveResult{}, errors.New("报价预计金额与账单快照不一致")
		}
	}
	// 报价、实际冻结、授权上限与消费上限通过后仍在同一事务内消费一次性授权与占用节点；任一步失败整体回滚。
	if err := consumeAuthorization(); err != nil {
		return taskBillingReserveResult{}, err
	}
	return taskBillingReserveResult{
		OrderID: order.ID,
		Credits: float64(order.ReservedAmountMicrocredits) / 1_000_000,
	}, nil
}
