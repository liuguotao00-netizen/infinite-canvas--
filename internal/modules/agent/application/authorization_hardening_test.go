package application

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"mfncanvas/internal/modules/agent/application/payment"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/agentbudget"
)

func rejectPendingCard(t *testing.T, svc *Service, callID string) {
	t.Helper()
	card := findActionCard(t, svc, callID)
	if card.Approval.State != "pending" {
		t.Fatalf("调用 %s 审批应为 pending: %+v", callID, card.Approval)
	}
	_, err := svc.DecideAction(t.Context(), "u1", agentdto.ActionDecision{
		ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID,
		Version: card.Intent.Version, Digest: card.Intent.Digest, Key: "reject-" + callID, Decision: "rejected",
	})
	if err != nil {
		t.Fatalf("reject pending card %s: %v", callID, err)
	}
}

func decodePaymentCommand(t *testing.T, card agentdto.ActionCard) payment.Command {
	t.Helper()
	var cmd payment.Command
	if err := json.Unmarshal([]byte(card.Intent.Command), &cmd); err != nil {
		t.Fatalf("decode payment command: %v", err)
	}
	return cmd
}

func TestMediaAuthorizationUsesReservedHoldForBudgetAndFreezesPriceFields(t *testing.T) {
	t.Run("reserved hold over remaining budget falls back to manual approval", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		media.quoteAmount, media.quoteReserved, media.quoteHoldLimit, media.quoteChargeLimit = 108_000, 118_800, 118_800, 108_000
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) { run.MaxCredits = 0.11 })
		addImageNode(canvas)
		setMediaPermission(t, svc, "auto")
		resp := handleMediaTool(t, svc, "reserved-over-budget", map[string]any{"prompt": "缓冲预占", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "waiting_approval" || len(media.requests) != 0 {
			t.Fatalf("报价 108000 未超预算但实际冻结 118800 超预算时必须回到审批: %+v requests=%d", resp.Details, len(media.requests))
		}
		card := findActionCard(t, svc, "reserved-over-budget")
		cmd := decodePaymentCommand(t, card)
		if cmd.Authorization.ReservedAmountMicrocredits != 118_800 || cmd.Authorization.AuthorizedHoldLimitMicrocredits != 118_800 ||
			cmd.Authorization.ChargeLimitMicrocredits != 108_000 || cmd.Authorization.QuotedAmountMicrocredits != 108_000 ||
			cmd.Authorization.BudgetScopeKey == "" || cmd.Authorization.BudgetVersion == 0 || cmd.Authorization.ExpiresAt.IsZero() {
			t.Fatalf("授权金额语义/作用范围/有效期未完整冻结: %+v", cmd.Authorization)
		}
		if cmd.Price.ReservedAmount != 118_800 || cmd.Price.AuthorizedHoldLimit != 118_800 || cmd.Price.ChargeLimit != 108_000 {
			t.Fatalf("审批卡报价字段未完整冻结: %+v", cmd.Price)
		}
	})

	t.Run("sufficient budget auto executes with frozen reserved and charge limits", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		media.quoteAmount, media.quoteReserved, media.quoteHoldLimit, media.quoteChargeLimit = 108_000, 118_800, 118_800, 108_000
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) { run.MaxCredits = 100 })
		addImageNode(canvas)
		setMediaPermission(t, svc, "auto")
		resp := handleMediaTool(t, svc, "reserved-ok", map[string]any{"prompt": "自动缓冲", "sourceNodeIds": []any{}})
		if resp.IsError || len(media.requests) != 1 {
			t.Fatalf("充足预算应自动执行: %+v requests=%d", resp.Details, len(media.requests))
		}
		price := media.requests[0].Price
		if price == nil || price.Amount != 108_000 || price.ReservedAmount != 118_800 || price.AuthorizedHoldLimit != 118_800 || price.ChargeLimit != 108_000 || price.ExpiresAt.IsZero() {
			t.Fatalf("提交冻结价格不完整: %+v", price)
		}
		card := findActionCard(t, svc, "reserved-ok")
		cmd := decodePaymentCommand(t, card)
		if card.Approval.Source != payment.AuthorizationAuto || cmd.Authorization.Source != payment.AuthorizationAuto ||
			cmd.Authorization.MaxCreditsMicrocredits != 100_000_000 || cmd.Authorization.LeaseOwner == "" || cmd.Authorization.LeaseEpoch == 0 {
			t.Fatalf("自动授权来源/租约/预算未冻结: %+v / %+v", card.Approval, cmd.Authorization)
		}
	})
}

func TestExternalBudgetServerSignedHardening(t *testing.T) {
	newExternal := func(t *testing.T) (Ports, *fakeMedia, *fakeTurnUsage, *Service) {
		t.Helper()
		ports, _, _, _, media, _ := newTestPorts()
		usage := &fakeTurnUsage{}
		ports.Media.Usage = usage
		_, svc := newTestService(t, ports)
		setMediaPermission(t, svc, "auto")
		return ports, media, usage, svc
	}
	call := func(execution, callID string, budget float64) agentdto.PlatformCall {
		return agentdto.PlatformCall{
			ProjectID: "p1", ConversationID: "c1", Execution: execution, CallID: callID,
			Name: "generate_image", Args: map[string]any{"prompt": "外部预算", "sourceNodeIds": []any{}}, Budget: budget,
		}
	}

	t.Run("default request_approval permission never auto-pays even with default positive budget", func(t *testing.T) {
		ports, _, _, _, media, _ := newTestPorts()
		ports.Media.Usage = &fakeTurnUsage{}
		_, svc := newTestService(t, ports)
		media.quoteAmount = 120_000
		// 新会话默认 request_approval + 默认 200 积分上限：必须进入人工审批，不因正预算自动扣费。
		card, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-small", "small-1", 0.5))
		if err != nil || card.Approval.State != "pending" || len(media.requests) != 0 {
			t.Fatalf("默认审批模式不得自动付款: card=%+v requests=%d err=%v", card, len(media.requests), err)
		}
		cmd := decodePaymentCommand(t, card)
		if cmd.Authorization.Source != payment.AuthorizationManual || cmd.Authorization.MaxCreditsMicrocredits != 500_000 || cmd.Budget != 0.5 {
			t.Fatalf("默认审批模式收紧预算冻结异常: %+v budget=%v", cmd.Authorization, cmd.Budget)
		}
		budget, found, err := repository.New(svc.store.DB()).GetTurnBudget(context.Background(), cmd.Authorization.BudgetScopeKey)
		if err != nil || !found || budget.Version != 1 || budget.MaxCreditsMicrocredits != 500_000 || budget.PermissionVersion != cmd.Authorization.PermissionVersion {
			t.Fatalf("默认审批预算记录异常: %+v found=%v err=%v", budget, found, err)
		}
		// 同一调用重放返回原卡；人工批准只执行本次，不改变会话权限模式。
		again, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-small", "small-1", 0.5))
		if err != nil || again.Intent.ID != card.Intent.ID || len(media.requests) != 0 {
			t.Fatalf("重放待审批卡不得执行: %+v requests=%d err=%v", again, len(media.requests), err)
		}
		done, err := svc.DecideAction(context.Background(), "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID,
			Version: card.Intent.Version, Digest: card.Intent.Digest, Key: "approve-small", Decision: "approved",
		})
		if err != nil || done.Approval.Source != payment.AuthorizationManual || done.Attempt.State != "completed" || len(media.requests) != 1 {
			t.Fatalf("人工确认失败: %+v requests=%d err=%v", done, len(media.requests), err)
		}
		next, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-small", "small-2", 0.5))
		if err != nil || next.Approval.State != "pending" || len(media.requests) != 1 {
			t.Fatalf("审批模式下人工批准不得使下一笔外部请求自动付款: %+v requests=%d err=%v", next, len(media.requests), err)
		}
	})

	t.Run("first high request above default 200 cap is truncated and requires confirmation", func(t *testing.T) {
		_, media, _, svc := newExternal(t)
		card, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-high-default", "high-default-1", 1000))
		if err != nil || card.Approval.State != "pending" || len(media.requests) != 0 {
			t.Fatalf("超默认 200 积分上限的首笔高值必须人工审批: card=%+v requests=%d err=%v", card, len(media.requests), err)
		}
		cmd := decodePaymentCommand(t, card)
		if cmd.Authorization.Source != payment.AuthorizationManual || cmd.Budget != 200 || cmd.Authorization.MaxCreditsMicrocredits != agentbudget.DefaultMaxCreditsMicrocredits {
			t.Fatalf("自报 1000 必须按服务端 200 上限截断: %+v budget=%v", cmd.Authorization, cmd.Budget)
		}
	})

	t.Run("first high request is capped by confirmed budget and requires confirmation", func(t *testing.T) {
		_, media, _, svc := newExternal(t)
		// 用户仅确认 1 积分正预算；外部首次自报 1000 不能成为已确认额度。
		setMediaPermissionBudget(t, svc, "auto", 1_000_000)
		card, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-a", "high-1", 1000))
		if err != nil || card.Approval.State != "pending" || len(media.requests) != 0 {
			t.Fatalf("外部首次高值必须收敛到人工确认: card=%+v requests=%d err=%v", card, len(media.requests), err)
		}
		cmd := decodePaymentCommand(t, card)
		if cmd.Budget != 1 || cmd.Authorization.MaxCreditsMicrocredits != 1_000_000 {
			t.Fatalf("首次自报 1000 未按用户确认预算截断: %+v budget=%v", cmd.Authorization, cmd.Budget)
		}
		if cmd.Authorization.BudgetScopeKey != agentdto.ExternalTurnBudgetScopeKey("u1", "p1", "c1") || cmd.Authorization.ExecutionID == "" || cmd.Authorization.RunID == "" || cmd.Authorization.ExpiresAt.IsZero() {
			t.Fatalf("外部授权未绑定预算作用域/执行身份/有效期: %+v", cmd.Authorization)
		}
		budget, found, err := repository.New(svc.store.DB()).GetTurnBudget(context.Background(), cmd.Authorization.BudgetScopeKey)
		if err != nil || !found || budget.Version != 1 || budget.MaxCreditsMicrocredits != cmd.Authorization.MaxCreditsMicrocredits || budget.PermissionVersion != cmd.Authorization.PermissionVersion {
			t.Fatalf("预算记录绑定异常: %+v found=%v err=%v", budget, found, err)
		}
	})

	t.Run("explicit confirmed positive budget allows auto within confirmed cap", func(t *testing.T) {
		_, media, _, svc := newExternal(t)
		media.quoteAmount = 120_000
		setMediaPermissionBudget(t, svc, "auto", 1_000_000)
		card, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-ok", "confirmed-1", 0.5))
		if err != nil || card.Approval.State != "approved" || card.Attempt.State != "completed" || len(media.requests) != 1 {
			t.Fatalf("显式确认正预算后应可自动执行: card=%+v requests=%d err=%v", card, len(media.requests), err)
		}
		cmd := decodePaymentCommand(t, card)
		if cmd.Authorization.Source != payment.AuthorizationAuto || cmd.Budget != 0.5 || cmd.Authorization.MaxCreditsMicrocredits != 500_000 {
			t.Fatalf("显式确认后自动授权/收紧额度错误: %+v budget=%v", cmd.Authorization, cmd.Budget)
		}
		budget, found, err := repository.New(svc.store.DB()).GetTurnBudget(context.Background(), cmd.Authorization.BudgetScopeKey)
		if err != nil || !found || budget.MaxCreditsMicrocredits != 500_000 || budget.PermissionVersion != cmd.Authorization.PermissionVersion {
			t.Fatalf("显式确认预算记录异常: %+v found=%v err=%v", budget, found, err)
		}
	})

	t.Run("zero request keeps positive ceiling and tightening cannot rise or bypass by execution switch", func(t *testing.T) {
		_, media, _, svc := newExternal(t)
		setMediaPermissionBudget(t, svc, "auto", 100_000_000)
		// 用户确认 100 积分正预算；报价 120 超过上限，先登记 100 预算并回到审批。
		media.quoteAmount = 120_000_000
		first, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-a", "seed-pos", 100))
		if err != nil || first.Approval.State != "pending" || len(media.requests) != 0 {
			t.Fatalf("正预算登记失败: %+v requests=%d err=%v", first, len(media.requests), err)
		}
		rejectPendingCard(t, svc, "seed-pos")
		media.quoteAmount = 120_000
		zeroCard, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-a", "zero-keep", 0))
		if err != nil || zeroCard.Attempt.State != "completed" || len(media.requests) != 1 {
			t.Fatalf("请求 0 不应抹掉正上限，自动预算内应完成: %+v requests=%d err=%v", zeroCard, len(media.requests), err)
		}
		zeroCmd := decodePaymentCommand(t, zeroCard)
		if zeroCmd.Authorization.MaxCreditsMicrocredits != 100_000_000 || zeroCmd.Authorization.Source != payment.AuthorizationAuto {
			t.Fatalf("请求 0 后授权预算被改写: %+v", zeroCmd.Authorization)
		}
		// 收紧到 20 积分后需重新确认；拒绝后回升请求仍不能超过 20。
		tight, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-a", "tighten-20", 20))
		if err != nil || tight.Approval.State != "pending" || len(media.requests) != 1 {
			t.Fatalf("收紧预算应要求重新确认: %+v requests=%d err=%v", tight, len(media.requests), err)
		}
		if cmd := decodePaymentCommand(t, tight); cmd.Budget != 20 || cmd.Authorization.MaxCreditsMicrocredits != 20_000_000 {
			t.Fatalf("收紧预算未持久化: %+v", cmd.Authorization)
		}
		rejectPendingCard(t, svc, "tighten-20")
		// 超出已收紧上限（及确认上限）的回升请求必须触发人工确认且上限绝不抬高。
		rise, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-a", "rise-1000", 1000))
		if err != nil || rise.Approval.State != "pending" || len(media.requests) != 1 {
			t.Fatalf("超限回升请求必须触发人工确认且不得自动扣费: %+v requests=%d err=%v", rise, len(media.requests), err)
		}
		riseCmd := decodePaymentCommand(t, rise)
		if riseCmd.Authorization.MaxCreditsMicrocredits != 20_000_000 || riseCmd.Budget != 20 {
			t.Fatalf("收紧后回升突破上限: %+v budget=%v", riseCmd.Authorization, riseCmd.Budget)
		}
		rejectPendingCard(t, svc, "rise-1000")
		// 在已收紧上限 20 内（或请求 0）才可自动执行且沿用 20 上限。
		withinTight, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-a", "within-20", 20))
		if err != nil || withinTight.Attempt.State != "completed" || len(media.requests) != 2 {
			t.Fatalf("在已收紧上限内的请求应自动完成: %+v requests=%d err=%v", withinTight, len(media.requests), err)
		}
		if cmd := decodePaymentCommand(t, withinTight); cmd.Authorization.MaxCreditsMicrocredits != 20_000_000 || cmd.Budget != 20 {
			t.Fatalf("已收紧上限被篡改: %+v budget=%v", cmd.Authorization, cmd.Budget)
		}
		// 换 execution/run ID：仍绑定同一预算作用域，不能获得新的更大上限，必须重新确认。
		switched, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-b", "switch-exec", 1000))
		if err != nil || switched.Approval.State != "pending" || len(media.requests) != 2 {
			t.Fatalf("切换执行身份必须重新确认且不自动执行: %+v requests=%d err=%v", switched, len(media.requests), err)
		}
		switchedCmd := decodePaymentCommand(t, switched)
		if switchedCmd.Authorization.MaxCreditsMicrocredits != 20_000_000 {
			t.Fatalf("切换执行身份放大了预算上限: %+v", switchedCmd.Authorization)
		}
		records := []agentmodel.TurnBudget{}
		if err := svc.store.DB().Where("scope_key = ?", agentdto.ExternalTurnBudgetScopeKey("u1", "p1", "c1")).Find(&records).Error; err != nil {
			t.Fatal(err)
		}
		if len(records) != 1 {
			t.Fatalf("切换执行身份产生了第二条预算记录: %+v", records)
		}
	})

	t.Run("concurrent first proposals share one record and at most one pending card", func(t *testing.T) {
		_, media, _, svc := newExternal(t)
		results := make(chan error, 2)
		cards := make(chan agentdto.ActionCard, 2)
		for _, item := range []struct {
			exec, call string
		}{{"exec-c1", "race-1"}, {"exec-c2", "race-2"}} {
			go func(execution, callID string) {
				card, err := svc.StagePlatformCall(context.Background(), "u1", call(execution, callID, 1000))
				if err == nil {
					cards <- card
				}
				results <- err
			}(item.exec, item.call)
		}
		for range 2 {
			<-results
		}
		close(cards)
		if len(media.requests) != 0 {
			t.Fatalf("并发首次外部高值提案不得自动执行: %d", len(media.requests))
		}
		rows, _ := svc.store.ActionCards(context.Background(), "u1", "p1", "c1", "")
		pendingIDs := map[string]bool{}
		for card := range cards {
			if card.Approval.State == "pending" {
				pendingIDs[card.Approval.ID] = true
			}
		}
		for _, row := range rows {
			if row.Approval.State == "pending" {
				pendingIDs[row.Approval.ID] = true
			}
		}
		if len(pendingIDs) > 1 {
			t.Fatalf("并发首次提案落库多张等待卡: %v", pendingIDs)
		}
		var budget agentmodel.TurnBudget
		if err := svc.store.DB().Where("scope_key = ?", agentdto.ExternalTurnBudgetScopeKey("u1", "p1", "c1")).First(&budget).Error; err != nil {
			t.Fatalf("并发首次提案预算记录缺失: %v", err)
		}
		if budget.MaxCreditsMicrocredits != agentbudget.DefaultMaxCreditsMicrocredits {
			t.Fatalf("并发首次高值提案自报 1000 不得超过服务端默认 200 上限: %+v", budget)
		}
	})

	t.Run("permission budget update is confirmed source and resyncs turn budget", func(t *testing.T) {
		_, media, _, svc := newExternal(t)
		media.quoteAmount = 120_000
		setMediaPermissionBudget(t, svc, "request_approval", 5_000_000)
		pending, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-perm", "perm-before", 0.05))
		if err != nil || pending.Approval.State != "pending" || len(media.requests) != 0 {
			t.Fatalf("审批模式应等待人工: %+v requests=%d err=%v", pending, len(media.requests), err)
		}
		setMediaPermissionBudget(t, svc, "auto", 2_000_000)
		stale, err := svc.DecideAction(context.Background(), "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: pending.Approval.ID,
			Version: pending.Intent.Version, Digest: pending.Intent.Digest, Key: "approve-stale-perm", Decision: "approved",
		})
		if err != nil || stale.Approval.State != "invalidated" || len(media.requests) != 0 {
			t.Fatalf("权限预算版本变化后旧审批必须失效: %+v requests=%d err=%v", stale, len(media.requests), err)
		}
		cmd := decodePaymentCommand(t, pending)
		budget, found, err := repository.New(svc.store.DB()).GetTurnBudget(context.Background(), cmd.Authorization.BudgetScopeKey)
		if err != nil || !found || budget.MaxCreditsMicrocredits != 2_000_000 || budget.PermissionVersion != cmd.Authorization.PermissionVersion+1 {
			t.Fatalf("权限 API 确认预算未同步到外部预算记录: %+v found=%v err=%v", budget, found, err)
		}
		// 超出已确认预算（1000 > 2）必须触发用户确认弹窗，绝不静默自动扣费。
		overConfirmed, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-perm", "perm-over", 1000))
		if err != nil || overConfirmed.Approval.State != "pending" || len(media.requests) != 0 {
			t.Fatalf("超出已确认预算的外部请求必须触发人工确认: %+v requests=%d err=%v", overConfirmed, len(media.requests), err)
		}
		if overCmd := decodePaymentCommand(t, overConfirmed); overCmd.Authorization.MaxCreditsMicrocredits != 2_000_000 || overCmd.Authorization.Source != payment.AuthorizationManual {
			t.Fatalf("超限确认卡未按服务端确认上限冻结: %+v", overCmd.Authorization)
		}
		rejectPendingCard(t, svc, "perm-over")
		// 在已确认预算 2 积分内才可自动执行。
		next, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-perm", "perm-after", 2))
		if err != nil || next.Attempt.State != "completed" || len(media.requests) != 1 {
			t.Fatalf("显式确认预算后外部请求应在确认额度内自动执行: %+v requests=%d err=%v", next, len(media.requests), err)
		}
		if nextCmd := decodePaymentCommand(t, next); nextCmd.Authorization.MaxCreditsMicrocredits != 2_000_000 || nextCmd.Authorization.Source != payment.AuthorizationAuto {
			t.Fatalf("确认预算后外部请求未按服务端确认上限冻结: %+v", nextCmd.Authorization)
		}
	})

	t.Run("switching to request_approval disables external auto and zero credits in non-read-only is rejected", func(t *testing.T) {
		_, media, _, svc := newExternal(t)
		media.quoteAmount = 120_000
		setMediaPermissionBudget(t, svc, "auto", 2_000_000)
		first, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-zero", "zero-confirmed-1", 1))
		if err != nil || first.Attempt.State != "completed" || len(media.requests) != 1 {
			t.Fatalf("确认预算内首笔应自动执行: %+v requests=%d err=%v", first, len(media.requests), err)
		}
		// auto 模式下尝试把积分上限设为 0 必须被服务端拒绝。
		cur, err := svc.SessionAccess(context.Background(), "u1", agentdto.SessionPermission{ProjectID: "p1", ConversationID: "c1"}, false)
		if err != nil {
			t.Fatal(err)
		}
		cur.MaxCreditsMicrocredits = 0
		if _, err := svc.SessionAccess(context.Background(), "u1", cur, true); err == nil {
			t.Fatal("auto 模式下不得把 maxCreditsMicrocredits 设为 0")
		}
		// 需要每次人工审批时显式切回 request_approval 模式。
		setMediaPermissionBudget(t, svc, "request_approval", 2_000_000)
		next, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-zero", "zero-confirmed-2", 1))
		if err != nil || next.Approval.State != "pending" || len(media.requests) != 1 {
			t.Fatalf("切回 request_approval 后外部请求必须进入人工审批: %+v requests=%d err=%v", next, len(media.requests), err)
		}
		cmd := decodePaymentCommand(t, next)
		if cmd.Authorization.Source != payment.AuthorizationManual || cmd.Authorization.MaxCreditsMicrocredits != 1_000_000 {
			t.Fatalf("审批模式下授权冻结异常: %+v", cmd.Authorization)
		}
	})

	t.Run("permission version change requires reconfirmation without resetting caps", func(t *testing.T) {
		_, media, _, svc := newExternal(t)
		setMediaPermissionBudget(t, svc, "auto", 100_000_000)
		media.quoteAmount = 120_000_000
		seed, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-p", "perm-seed", 100))
		if err != nil || seed.Approval.State != "pending" {
			t.Fatalf("seed pending: %+v err=%v", seed, err)
		}
		rejectPendingCard(t, svc, "perm-seed")
		// 修改权限版本（auto -> auto 也递增版本，预算值不变）后必须重新确认，不能直接自动执行。
		setMediaPermission(t, svc, "auto")
		media.quoteAmount = 120_000
		next, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-p", "perm-confirm", 100))
		if err != nil || next.Approval.State != "pending" || len(media.requests) != 0 {
			t.Fatalf("权限版本变化后应重新确认: %+v requests=%d err=%v", next, len(media.requests), err)
		}
		cmd := decodePaymentCommand(t, next)
		if cmd.Authorization.MaxCreditsMicrocredits != 100_000_000 || cmd.Authorization.PermissionVersion != int64(3) {
			t.Fatalf("权限改变后预算上限被重置或权限版本未更新: %+v", cmd.Authorization)
		}
	})

	t.Run("budget version change invalidates frozen approval", func(t *testing.T) {
		ports, _, _, _, media, _ := newTestPorts()
		usage := &fakeTurnUsage{}
		ports.Media.Usage = usage
		_, svc := newTestService(t, ports)
		setMediaPermissionBudget(t, svc, "request_approval", 100_000_000)
		card, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-v", "version-check", 100))
		if err != nil || card.Approval.State != "pending" {
			t.Fatalf("stage approval: %+v err=%v", card, err)
		}
		cmd := decodePaymentCommand(t, card)
		if err := svc.store.DB().Model(&agentmodel.TurnBudget{}).Where("scope_key = ?", cmd.Authorization.BudgetScopeKey).
			Updates(map[string]any{"version": 2, "max_credits_microcredits": 10_000_000}).Error; err != nil {
			t.Fatal(err)
		}
		done, err := svc.DecideAction(context.Background(), "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID,
			Version: card.Intent.Version, Digest: card.Intent.Digest, Key: "approve-after-budget-change", Decision: "approved",
		})
		if err != nil || (done.Approval.State != "invalidated" && done.Attempt.State != "closed") || len(media.requests) != 0 {
			t.Fatalf("预算版本变化后旧授权必须失效: done=%+v requests=%d err=%v", done, len(media.requests), err)
		}
	})
}

func TestExternalTaskAndVideoLimitsComeFromConfirmedSessionPermission(t *testing.T) {
	newExternal := func(t *testing.T) (*fakeMedia, *fakeTurnUsage, *Service) {
		t.Helper()
		ports, _, _, _, media, _ := newTestPorts()
		usage := &fakeTurnUsage{}
		ports.Media.Usage = usage
		_, svc := newTestService(t, ports)
		setMediaPermission(t, svc, "auto")
		return media, usage, svc
	}
	call := func(execution, callID string, budget float64, tasks, secs int) agentdto.PlatformCall {
		return agentdto.PlatformCall{
			ProjectID: "p1", ConversationID: "c1", Execution: execution, CallID: callID,
			Name: "generate_image", Args: map[string]any{"prompt": "外部预算", "sourceNodeIds": []any{}},
			Budget: budget, MaxGenerationTasks: tasks, MaxVideoSeconds: secs,
		}
	}

	t.Run("zero task and video limits mean unlimited in external TurnBudget and allow voluntary tightening without rising", func(t *testing.T) {
		media, _, svc := newExternal(t)
		media.quoteAmount = 120_000
		// 会话设置：积分上限 1，任务数=0（不限制），视频秒数=0（不限制）。
		setMediaPermissionLimits(t, svc, "auto", 1_000_000, 0, 0)
		// 1. 外部请求不限任务/视频（0, 0）：顺畅自动执行，TurnBudget 保持 0（不限制）。
		unlimited, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-unlimited", "unlimited-1", 0.5, 0, 0))
		if err != nil || unlimited.Approval.State != "approved" || unlimited.Attempt.State != "completed" || len(media.requests) != 1 {
			t.Fatalf("任务/视频上限设为 0 表示不限制，应在积分上限内自动执行: card=%+v requests=%d err=%v", unlimited, len(media.requests), err)
		}
		unlimitedCmd := decodePaymentCommand(t, unlimited)
		if unlimitedCmd.Authorization.Source != payment.AuthorizationAuto || unlimitedCmd.Authorization.MaxGenerationTasks != 0 || unlimitedCmd.Authorization.MaxVideoSeconds != 0 {
			t.Fatalf("不限制语义下任务/视频上限应为 0: %+v", unlimitedCmd.Authorization)
		}
		// 2. 在用户不限制下外部主动收紧为正数（tasks=3, secs=12）：记录收紧上限且不因“未确认”强拦；
		// 后续试图抬高到 9999 仍必须拦截并保持 3/12。
		tightened, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-unlimited", "tight-2", 0.5, 3, 12))
		if err != nil || tightened.Approval.State != "approved" || tightened.Attempt.State != "completed" || len(media.requests) != 2 {
			t.Fatalf("用户不限制时外部主动收紧为正上限应记录并自动执行: card=%+v requests=%d err=%v", tightened, len(media.requests), err)
		}
		tightCmd := decodePaymentCommand(t, tightened)
		if tightCmd.Authorization.MaxGenerationTasks != 3 || tightCmd.Authorization.MaxVideoSeconds != 12 {
			t.Fatalf("主动收紧上限未冻结: %+v", tightCmd.Authorization)
		}
		rise, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-unlimited", "rise-3", 0.5, 9999, 9999))
		if err != nil || rise.Approval.State != "pending" || len(media.requests) != 2 {
			t.Fatalf("已主动收紧后外部不得抬高至 9999: card=%+v requests=%d err=%v", rise, len(media.requests), err)
		}
		riseCmd := decodePaymentCommand(t, rise)
		if riseCmd.Authorization.MaxGenerationTasks != 3 || riseCmd.Authorization.MaxVideoSeconds != 12 {
			t.Fatalf("抬高尝试不得改变已收紧上限: %+v", riseCmd.Authorization)
		}
	})

	t.Run("confirmed task and video limits take effect and cap first self report", func(t *testing.T) {
		media, _, svc := newExternal(t)
		media.quoteAmount = 120_000
		setMediaPermissionLimits(t, svc, "auto", 1_000_000, 3, 12)
		card, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-confirmed", "confirmed-cap-1", 0.5, 9999, 9999))
		if err != nil || card.Approval.State != "pending" || len(media.requests) != 0 {
			t.Fatalf("首次自报超过用户确认任务/视频上限时需人工确认: card=%+v requests=%d err=%v", card, len(media.requests), err)
		}
		cmd := decodePaymentCommand(t, card)
		if cmd.Authorization.MaxGenerationTasks != 3 || cmd.Authorization.MaxVideoSeconds != 12 ||
			cmd.Request.MaxGenerationTasks != 3 || cmd.Request.MaxVideoSeconds != 12 {
			t.Fatalf("首次自报 9999 未按用户确认上限截断: %+v request=%+v", cmd.Authorization, cmd.Request)
		}
		budget, found, err := repository.New(svc.store.DB()).GetTurnBudget(context.Background(), cmd.Authorization.BudgetScopeKey)
		if err != nil || !found || budget.MaxGenerationTasks != 3 || budget.MaxVideoSeconds != 12 || budget.PermissionVersion != cmd.Authorization.PermissionVersion {
			t.Fatalf("确认任务/视频上限未写入预算记录: %+v found=%v err=%v", budget, found, err)
		}
		rejectPendingCard(t, svc, "confirmed-cap-1")
		next, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-confirmed", "confirmed-cap-2", 0.5, 3, 12))
		if err != nil || next.Approval.State != "approved" || next.Attempt.State != "completed" || len(media.requests) != 1 {
			t.Fatalf("请求不超过用户确认上限时应自动执行: next=%+v requests=%d err=%v", next, len(media.requests), err)
		}
		nextCmd := decodePaymentCommand(t, next)
		if nextCmd.Authorization.Source != payment.AuthorizationAuto || nextCmd.Authorization.MaxGenerationTasks != 3 || nextCmd.Authorization.MaxVideoSeconds != 12 {
			t.Fatalf("确认上限后自动授权上限异常: %+v", nextCmd.Authorization)
		}
	})

	t.Run("tightening retry and execution switch cannot raise task and video limits", func(t *testing.T) {
		media, _, svc := newExternal(t)
		media.quoteAmount = 120_000
		setMediaPermissionLimits(t, svc, "auto", 100_000_000, 10, 30)
		first, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-tight", "tight-1", 50, 2, 8))
		if err != nil || first.Approval.State != "approved" || first.Attempt.State != "completed" || len(media.requests) != 1 {
			t.Fatalf("首次在确认上限内请求应自动执行: %+v requests=%d err=%v", first, len(media.requests), err)
		}
		firstCmd := decodePaymentCommand(t, first)
		if firstCmd.Authorization.MaxGenerationTasks != 2 || firstCmd.Authorization.MaxVideoSeconds != 8 || firstCmd.Authorization.MaxCreditsMicrocredits != 50_000_000 {
			t.Fatalf("外部收紧上限未冻结: %+v", firstCmd.Authorization)
		}
		scopeKey := firstCmd.Authorization.BudgetScopeKey
		budget, found, err := repository.New(svc.store.DB()).GetTurnBudget(context.Background(), scopeKey)
		if err != nil || !found || budget.Version != 1 || budget.MaxGenerationTasks != 2 || budget.MaxVideoSeconds != 8 || budget.MaxCreditsMicrocredits != 50_000_000 {
			t.Fatalf("收紧后预算记录异常: %+v found=%v err=%v", budget, found, err)
		}

		replay, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-tight", "tight-1", 50, 2, 8))
		if err != nil || replay.Intent.ID != first.Intent.ID || len(media.requests) != 1 {
			t.Fatalf("同键重放不得重复建单或改写上限: %+v requests=%d err=%v", replay, len(media.requests), err)
		}
		rise, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-tight", "tight-rise", 1000, 9999, 9999))
		if err != nil || rise.Approval.State != "pending" || len(media.requests) != 1 {
			t.Fatalf("超已收紧上限的回升请求必须触发人工确认且上限不抬高: %+v requests=%d err=%v", rise, len(media.requests), err)
		}
		riseCmd := decodePaymentCommand(t, rise)
		if riseCmd.Authorization.MaxGenerationTasks != 2 || riseCmd.Authorization.MaxVideoSeconds != 8 || riseCmd.Authorization.MaxCreditsMicrocredits != 50_000_000 {
			t.Fatalf("收紧后回升请求放大了上限: %+v", riseCmd.Authorization)
		}
		rejectPendingCard(t, svc, "tight-rise")
		withinTight, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-tight", "tight-within", 50, 2, 8))
		if err != nil || withinTight.Attempt.State != "completed" || len(media.requests) != 2 {
			t.Fatalf("收紧上限内的请求应自动执行: %+v requests=%d err=%v", withinTight, len(media.requests), err)
		}
		budget, found, err = repository.New(svc.store.DB()).GetTurnBudget(context.Background(), scopeKey)
		if err != nil || !found || budget.Version != 1 || budget.MaxGenerationTasks != 2 || budget.MaxVideoSeconds != 8 || budget.MaxCreditsMicrocredits != 50_000_000 {
			t.Fatalf("回升请求改写了预算记录: %+v found=%v err=%v", budget, found, err)
		}

		switched, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-switch", "tight-switch", 1000, 9999, 9999))
		if err != nil || switched.Approval.State != "pending" || len(media.requests) != 2 {
			t.Fatalf("换执行身份必须重新确认且不自动执行: %+v requests=%d err=%v", switched, len(media.requests), err)
		}
		switchedCmd := decodePaymentCommand(t, switched)
		if switchedCmd.Authorization.MaxGenerationTasks != 2 || switchedCmd.Authorization.MaxVideoSeconds != 8 || switchedCmd.Authorization.MaxCreditsMicrocredits != 50_000_000 {
			t.Fatalf("换执行身份放大了上限: %+v", switchedCmd.Authorization)
		}
		budget, found, err = repository.New(svc.store.DB()).GetTurnBudget(context.Background(), scopeKey)
		if err != nil || !found || budget.Version != 2 || budget.MaxGenerationTasks != 2 || budget.MaxVideoSeconds != 8 || budget.MaxCreditsMicrocredits != 50_000_000 {
			t.Fatalf("换执行身份后预算记录异常: %+v found=%v err=%v", budget, found, err)
		}
		rejectPendingCard(t, svc, "tight-switch")
		afterSwitch, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-switch", "tight-after-switch", 50, 2, 8))
		if err != nil || afterSwitch.Attempt.State != "completed" || len(media.requests) != 3 {
			t.Fatalf("换执行身份确认后仍应在原收紧上限内执行: %+v requests=%d err=%v", afterSwitch, len(media.requests), err)
		}
		if cmd := decodePaymentCommand(t, afterSwitch); cmd.Authorization.MaxGenerationTasks != 2 || cmd.Authorization.MaxVideoSeconds != 8 || cmd.Authorization.MaxCreditsMicrocredits != 50_000_000 {
			t.Fatalf("换执行身份后上限被重置或放大: %+v", cmd.Authorization)
		}
	})

	t.Run("permission API confirms task and video limits and resyncs turn budget record", func(t *testing.T) {
		media, _, svc := newExternal(t)
		media.quoteAmount = 120_000
		setMediaPermissionLimits(t, svc, "auto", 100_000_000, 10, 30)
		pending, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-sync", "sync-seed", 100, 9999, 9999))
		if err != nil || pending.Approval.State != "pending" || len(media.requests) != 0 {
			t.Fatalf("首个超过确认上限的请求应等待人工确认: %+v requests=%d err=%v", pending, len(media.requests), err)
		}
		rejectPendingCard(t, svc, "sync-seed")
		cmd := decodePaymentCommand(t, pending)
		setMediaPermissionLimits(t, svc, "auto", 100_000_000, 4, 20)
		currentPermission, err := svc.SessionAccess(context.Background(), "u1", agentdto.SessionPermission{ProjectID: "p1", ConversationID: "c1"}, false)
		if err != nil || currentPermission.MaxGenerationTasks != 4 || currentPermission.MaxVideoSeconds != 20 {
			t.Fatalf("权限 API 未保存确认任务/视频上限: %+v err=%v", currentPermission, err)
		}
		budget, found, err := repository.New(svc.store.DB()).GetTurnBudget(context.Background(), cmd.Authorization.BudgetScopeKey)
		if err != nil || !found || budget.MaxGenerationTasks != 4 || budget.MaxVideoSeconds != 20 || budget.PermissionVersion != currentPermission.Version || budget.MaxCreditsMicrocredits != 100_000_000 {
			t.Fatalf("权限 API 变更未同步任务/视频预算记录: %+v found=%v err=%v", budget, found, err)
		}
		overLimit, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-sync", "sync-over", 100, 9999, 9999))
		if err != nil || overLimit.Approval.State != "pending" || len(media.requests) != 0 {
			t.Fatalf("超确认任务/视频上限的外部请求必须触发人工确认: %+v requests=%d err=%v", overLimit, len(media.requests), err)
		}
		if overCmd := decodePaymentCommand(t, overLimit); overCmd.Authorization.MaxGenerationTasks != 4 || overCmd.Authorization.MaxVideoSeconds != 20 || overCmd.Authorization.Source != payment.AuthorizationManual {
			t.Fatalf("超限确认卡未按服务端确认值冻结: %+v", overCmd.Authorization)
		}
		rejectPendingCard(t, svc, "sync-over")
		next, err := svc.StagePlatformCall(context.Background(), "u1", call("exec-sync", "sync-after", 100, 4, 20))
		if err != nil || next.Attempt.State != "completed" || len(media.requests) != 1 {
			t.Fatalf("用户显式确认任务/视频上限后外部请求应在确认上限内自动执行: %+v requests=%d err=%v", next, len(media.requests), err)
		}
		if nextCmd := decodePaymentCommand(t, next); nextCmd.Authorization.MaxGenerationTasks != 4 || nextCmd.Authorization.MaxVideoSeconds != 20 || nextCmd.Authorization.Source != payment.AuthorizationAuto {
			t.Fatalf("确认后的任务/视频上限未按服务端值冻结: %+v", nextCmd.Authorization)
		}
	})
}

func TestAPIRunLeaseRevocationAndParkedManualApproval(t *testing.T) {
	t.Run("leased run lost lease before manual approval invalidates", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		addImageNode(canvas)
		setMediaPermission(t, svc, "request_approval")
		resp := handleMediaTool(t, svc, "lease-lost", map[string]any{"prompt": "失租", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "waiting_approval" {
			t.Fatalf("stage approval: %+v", resp.Details)
		}
		card := findActionCard(t, svc, "lease-lost")
		// 运行仍处于活跃态但租约被新实例接管：旧授权必须失效。
		future := time.Now().UTC().Add(time.Minute)
		if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).
			Updates(map[string]any{"lease_owner": "owner-2", "lease_epoch": 2, "lease_expires_at": future}).Error; err != nil {
			t.Fatal(err)
		}
		done, err := svc.DecideAction(t.Context(), "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID,
			Version: card.Intent.Version, Digest: card.Intent.Digest, Key: "approve-lost-lease", Decision: "approved",
		})
		if err != nil || done.Approval.State != "invalidated" || len(media.requests) != 0 {
			t.Fatalf("失租后审批必须失效不建单: done=%+v requests=%d err=%v", done, len(media.requests), err)
		}
	})

	t.Run("parked waiting run released lease allows valid manual approval", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		addImageNode(canvas)
		setMediaPermission(t, svc, "request_approval")
		resp := handleMediaTool(t, svc, "parked-manual", map[string]any{"prompt": "停驻人工批准", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "waiting_approval" {
			t.Fatalf("stage approval: %+v", resp.Details)
		}
		card := findActionCard(t, svc, "parked-manual")
		// 停驻等待：Run 释放租约但仍保留持久等待指针。
		if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).
			Updates(map[string]any{"status": agentdto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil}).Error; err != nil {
			t.Fatal(err)
		}
		done, err := svc.DecideAction(t.Context(), "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID,
			Version: card.Intent.Version, Digest: card.Intent.Digest, Key: "approve-parked", Decision: "approved",
		})
		if err != nil || done.Approval.State != "approved" || done.Attempt.State != "completed" || len(media.requests) != 1 {
			t.Fatalf("停驻等待释放租约后合法人工审批应执行: done=%+v requests=%d err=%v", done, len(media.requests), err)
		}
		// 重复批准同一决定幂等返回原回执，不重复建单。
		again, err := svc.DecideAction(t.Context(), "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID,
			Version: card.Intent.Version, Digest: card.Intent.Digest, Key: "approve-parked", Decision: "approved",
		})
		if err != nil || again.Attempt.State != "completed" || len(media.requests) != 1 {
			t.Fatalf("重复批准应幂等: again=%+v requests=%d err=%v", again, len(media.requests), err)
		}
	})

	t.Run("consume transaction rejects active run lease mismatch", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		db, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		addImageNode(canvas)
		setMediaPermission(t, svc, "request_approval")
		resp := handleMediaTool(t, svc, "consume-lease", map[string]any{"prompt": "消费租约", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "waiting_approval" {
			t.Fatalf("stage approval: %+v", resp.Details)
		}
		card := findActionCard(t, svc, "consume-lease")
		// 直接以仓储决定绕过应用层复核，再改变租约，验证消费事务自身仍拒绝。
		if err := repository.New(db).DecideAction(context.Background(), "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID,
			Version: card.Intent.Version, Digest: card.Intent.Digest, Key: "raw-approve", Decision: "approved",
		}, "approved", time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		future := time.Now().UTC().Add(time.Minute)
		if err := db.Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).
			Updates(map[string]any{"lease_owner": "owner-2", "lease_epoch": 2, "lease_expires_at": future}).Error; err != nil {
			t.Fatal(err)
		}
		txErr := svc.store.Transaction(context.Background(), func(tx *repository.Store) error {
			return tx.ConsumePayment(context.Background(), tx.DB(), card)
		})
		if txErr == nil || len(media.requests) != 0 {
			t.Fatalf("消费事务未拒绝失租授权: err=%v requests=%d", txErr, len(media.requests))
		}
	})

	t.Run("parked approval validates persistent waiting pointer and consume rechecks waiting version and attempt state", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		db, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		addImageNode(canvas)
		setMediaPermission(t, svc, "request_approval")
		resp := handleMediaTool(t, svc, "parked-pointer", map[string]any{"prompt": "等待指针", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "waiting_approval" {
			t.Fatalf("stage approval: %+v", resp.Details)
		}
		card := findActionCard(t, svc, "parked-pointer")
		if err := db.Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).
			Updates(map[string]any{"status": agentdto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil}).Error; err != nil {
			t.Fatal(err)
		}
		// 持久等待指针被替换后，即使 Run 停驻释放租约，公开审批决定也必须失效且不建单。
		if err := db.Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).Update("waiting_call_id", "waiting-other").Error; err != nil {
			t.Fatal(err)
		}
		done, err := svc.DecideAction(t.Context(), "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID,
			Version: card.Intent.Version, Digest: card.Intent.Digest, Key: "approve-wrong-pointer", Decision: "approved",
		})
		if err != nil || done.Approval.State != "invalidated" || done.Attempt.State != "closed" || len(media.requests) != 0 {
			t.Fatalf("等待指针变化后审批必须失效: done=%+v requests=%d err=%v", done, len(media.requests), err)
		}
	})

	t.Run("consume transaction rechecks waiting form version and attempt ready state", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		db, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		addImageNode(canvas)
		setMediaPermission(t, svc, "request_approval")
		resp := handleMediaTool(t, svc, "consume-waiting-version", map[string]any{"prompt": "等待版本", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "waiting_approval" {
			t.Fatalf("stage approval: %+v", resp.Details)
		}
		card := findActionCard(t, svc, "consume-waiting-version")
		if err := db.Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).
			Updates(map[string]any{"status": agentdto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil}).Error; err != nil {
			t.Fatal(err)
		}
		waiting, found, err := svc.store.GetWaitingCallByApproval(context.Background(), card.Approval.ID)
		if err != nil || !found || waiting == nil {
			t.Fatalf("waiting call missing: found=%v err=%v", found, err)
		}
		// 绕过应用层直接批准，验证消费事务自身仍核对持久等待版本与尝试状态。
		if err := repository.New(db).DecideAction(context.Background(), "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID,
			Version: card.Intent.Version, Digest: card.Intent.Digest, Key: "raw-waiting-version", Decision: "approved",
		}, "approved", time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&agentmodel.WaitingCall{}).Where("id = ?", waiting.ID).Update("form_version", waiting.FormVersion+1).Error; err != nil {
			t.Fatal(err)
		}
		if txErr := svc.store.Transaction(context.Background(), func(tx *repository.Store) error {
			return tx.ConsumePayment(context.Background(), tx.DB(), card)
		}); txErr == nil {
			t.Fatal("等待表单版本不匹配时消费事务必须拒绝")
		}
		if err := db.Model(&agentmodel.WaitingCall{}).Where("id = ?", waiting.ID).Update("form_version", waiting.FormVersion).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&agentmodel.ExecutionAttempt{}).Where("id = ?", card.Attempt.ID).Update("state", "closed").Error; err != nil {
			t.Fatal(err)
		}
		if txErr := svc.store.Transaction(context.Background(), func(tx *repository.Store) error {
			return tx.ConsumePayment(context.Background(), tx.DB(), card)
		}); txErr == nil {
			t.Fatal("尝试状态非 ready 时消费事务必须拒绝")
		}
		if err := db.Model(&agentmodel.ExecutionAttempt{}).Where("id = ?", card.Attempt.ID).Update("state", "ready").Error; err != nil {
			t.Fatal(err)
		}
		if txErr := svc.store.Transaction(context.Background(), func(tx *repository.Store) error {
			return tx.ConsumePayment(context.Background(), tx.DB(), card)
		}); txErr != nil {
			t.Fatalf("恢复正确等待版本与尝试状态后应允许消费一次: %v", txErr)
		}
		again := svc.store.Transaction(context.Background(), func(tx *repository.Store) error {
			return tx.ConsumePayment(context.Background(), tx.DB(), card)
		})
		if again == nil || len(media.requests) != 0 {
			t.Fatalf("同一授权不得重复消费: err=%v requests=%d", again, len(media.requests))
		}
	})
}

func TestBudgetExhaustionStopsModelStepsAndConvergesWaits(t *testing.T) {
	t.Run("credit budget exhausted stops next model step and converges pending approval", func(t *testing.T) {
		ports, modelStep, _, canvas, media, _ := newTestPorts()
		usage := &fakeTurnUsage{}
		ports.Media.Usage = usage
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) { run.MaxCredits = 1 })
		addImageNode(canvas)
		setMediaPermission(t, svc, "request_approval")
		resp := handleMediaTool(t, svc, "pending-before-stop", map[string]any{"prompt": "待审批", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "waiting_approval" {
			t.Fatalf("stage approval: %+v", resp.Details)
		}
		usage.set(agentdto.TurnUsage{HeldCreditsMicrocredits: 1_000_000})
		stop, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
		if err != nil || stop.ErrorCode != stopCodeAgentBudget || len(modelStep.snapshot()) != 0 {
			t.Fatalf("预算耗尽应停止模型步: stop=%+v calls=%d err=%v", stop, len(modelStep.snapshot()), err)
		}
		card := findActionCard(t, svc, "pending-before-stop")
		if card.Approval.State != "invalidated" || len(media.requests) != 0 {
			t.Fatalf("预算耗尽未收敛待审批卡: %+v requests=%d", card.Approval, len(media.requests))
		}
		run, _, _ := svc.store.GetRun(context.Background(), testRunID)
		state, _ := parseRunState(run.StateJSON)
		if state.BudgetStoppedCode != stopCodeAgentBudget {
			t.Fatalf("Run 未持久化预算停止码: %+v", state)
		}
	})

	t.Run("manual approval over cap is rejected, converged and stops model step", func(t *testing.T) {
		ports, modelStep, _, canvas, media, _ := newTestPorts()
		usage := &fakeTurnUsage{}
		ports.Media.Usage = usage
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) { run.MaxCredits = 1 })
		addImageNode(canvas)
		setMediaPermission(t, svc, "request_approval")
		resp := handleMediaTool(t, svc, "manual-over-cap-converge", map[string]any{"prompt": "超上限", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "waiting_approval" {
			t.Fatalf("stage approval: %+v", resp.Details)
		}
		card := findActionCard(t, svc, "manual-over-cap-converge")
		usage.set(agentdto.TurnUsage{HeldCreditsMicrocredits: 1_000_000})
		_, err := svc.DecideAction(context.Background(), "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID,
			Version: card.Intent.Version, Digest: card.Intent.Digest, Key: "manual-over-cap-converge", Decision: "approved",
		})
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAgentBudgetExceeded || len(media.requests) != 0 {
			t.Fatalf("人工审批突破正数上限必须拒绝: err=%v requests=%d", err, len(media.requests))
		}
		after := findActionCard(t, svc, "manual-over-cap-converge")
		if after.Approval.State != "invalidated" {
			t.Fatalf("超上限审批应收敛为失效而不是无限等待: %+v", after.Approval)
		}
		stop, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
		if err != nil || stop.ErrorCode != stopCodeAgentBudget || len(modelStep.snapshot()) != 0 {
			t.Fatalf("预算耗尽后不得继续模型步: stop=%+v calls=%d err=%v", stop, len(modelStep.snapshot()), err)
		}
	})

	t.Run("auto failure converges approval and stops next model step", func(t *testing.T) {
		ports, modelStep, _, canvas, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) { run.MaxCredits = 100 })
		addImageNode(canvas)
		setMediaPermission(t, svc, "auto")
		media.createErr = kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮 Agent 积分预算不足")
		resp := handleMediaTool(t, svc, "auto-budget-fail", map[string]any{"prompt": "自动预算失败", "sourceNodeIds": []any{}})
		if !resp.IsError || resp.Details["code"] != stopCodeAgentBudget || len(media.requests) != 0 {
			t.Fatalf("自动授权预算失败应返回明确停止码且不建单: %+v requests=%d", resp.Details, len(media.requests))
		}
		card := findActionCard(t, svc, "auto-budget-fail")
		if card.Approval.State != "invalidated" || card.Attempt.State != "closed" {
			t.Fatalf("自动授权失败后未收敛审批/尝试: %+v", card)
		}
		var waitingCount int64
		_ = svc.store.DB().Model(&agentmodel.WaitingCall{}).Where("run_id = ?", testRunID).Count(&waitingCount).Error
		if waitingCount != 0 {
			t.Fatalf("自动授权失败不得留下等待卡: %d", waitingCount)
		}
		stop, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
		if err != nil || stop.ErrorCode != stopCodeAgentBudget || len(modelStep.snapshot()) != 0 {
			t.Fatalf("耗尽后不得继续模型步: stop=%+v calls=%d err=%v", stop, len(modelStep.snapshot()), err)
		}
	})

	t.Run("task count and video seconds exhaustion reject before card and stop model", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			mutate   func(run *agentdto.AgentRun)
			usage    agentdto.TurnUsage
			args     map[string]any
			wantStop string
			callID   string
			toolName string
		}{
			{
				name:   "tasks",
				mutate: func(run *agentdto.AgentRun) { run.MaxGenerationTasks = 1 },
				usage:  agentdto.TurnUsage{MediaTasks: 1},
				args:   map[string]any{"prompt": "超任务数", "sourceNodeIds": []any{}},
				callID: "task-stop", toolName: "generate_image", wantStop: stopCodeGenerationBudget,
			},
			{
				name:   "video_seconds",
				mutate: func(run *agentdto.AgentRun) { run.MaxVideoSeconds = 5 },
				usage:  agentdto.TurnUsage{VideoSeconds: 5},
				args:   map[string]any{"prompt": "超秒数", "sourceNodeIds": []any{}, "seconds": 5},
				callID: "video-stop", toolName: "generate_video", wantStop: stopCodeVideoSeconds,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ports, modelStep, _, canvas, media, _ := newTestPorts()
				usage := &fakeTurnUsage{}
				ports.Media.Usage = usage
				_, svc := newTestService(t, ports)
				insertActiveRun(t, svc, tc.mutate)
				addImageNode(canvas)
				setMediaPermission(t, svc, "auto")
				usage.set(tc.usage)
				raw, _ := json.Marshal(tc.args)
				resp, err := svc.HandleTool(context.Background(), testFence(testRunID), agentdto.BridgeToolRequest{
					ProtocolVersion: 1, RunID: testRunID, CallID: tc.callID, Name: tc.toolName, Arguments: raw,
				})
				if err != nil || resp.Details["code"] != tc.wantStop || len(media.requests) != 0 {
					t.Fatalf("耗尽应直接拒绝且不建单: resp=%+v requests=%d err=%v", resp.Details, len(media.requests), err)
				}
				rows, _ := svc.store.ActionCards(context.Background(), "u1", "p1", "c1", "")
				if len(rows) != 0 {
					t.Fatalf("耗尽拒绝不得产生审批/等待卡: %+v", rows)
				}
				var waits int64
				_ = svc.store.DB().Model(&agentmodel.WaitingCall{}).Where("run_id = ?", testRunID).Count(&waits).Error
				if waits != 0 {
					t.Fatalf("耗尽拒绝不得产生等待卡: %d", waits)
				}
				stop, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
				if err != nil || stop.ErrorCode != tc.wantStop || len(modelStep.snapshot()) != 0 {
					t.Fatalf("耗尽后不得继续模型步: stop=%+v calls=%d err=%v", stop, len(modelStep.snapshot()), err)
				}
			})
		}
	})
}

func TestCreateRunPersistsBudgetMetadataAndPermissionBinding(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	svc.closed.Store(true)
	ctx := context.Background()
	permission, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "c-budget", Mode: "auto", MaxCreditsMicrocredits: agentbudget.DefaultMaxCreditsMicrocredits,
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	created, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: "c-budget", ProjectID: "p1", Prompt: "预算元数据", IdempotencyKey: "budget-meta-1",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"},
		MaxCredits:     50, MaxSteps: 0, MaxGenerationTasks: 3, MaxVideoSeconds: 12,
	})
	if err != nil {
		t.Fatal(err)
	}
	run, found, err := svc.store.GetRun(ctx, created.Run.ID)
	if err != nil || !found || run == nil {
		t.Fatalf("load run: found=%v err=%v", found, err)
	}
	if run.MaxCredits != 50 || run.MaxGenerationTasks != 3 || run.MaxVideoSeconds != 12 || run.MaxSteps != 0 {
		t.Fatalf("Run 创建未按统一语义保存额度/任务数/秒数/不限步数(0): %+v", run)
	}
	if run.BudgetExpiresAt == nil || !run.BudgetExpiresAt.After(time.Now().UTC()) {
		t.Fatalf("Run 创建未保存预算有效期: %+v", run.BudgetExpiresAt)
	}
	if run.BudgetPermissionVersion != permission.Version || run.BudgetVersion <= 0 {
		t.Fatalf("Run 预算未绑定权限版本/版本号: budget=%d perm=%d current=%d", run.BudgetPermissionVersion, run.BudgetVersion, permission.Version)
	}
	initialBudgetVersion := run.BudgetVersion

	// 场景 1（业内标准实时重绑）：用户在运行中途切换为 request_approval（未改动额度）：
	// 活跃 Run 原子重绑至最新 permission.Version 且 budget_version 递增，未改动维度保留原收紧上限 50；
	// 后续弹出的新人工审批卡点击「通过」一次成功建单，绝不陷入 invalidated 死循环。
	curPerm, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{ProjectID: "p1", ConversationID: "c-budget"}, false)
	if err != nil {
		t.Fatal(err)
	}
	curPerm.Mode = "request_approval"
	updatedPerm, err := svc.SessionAccess(ctx, "u1", curPerm, true)
	if err != nil {
		t.Fatal(err)
	}
	runAfterPerm, _, err := svc.store.GetRun(ctx, run.ID)
	if err != nil || runAfterPerm == nil {
		t.Fatalf("reload run after SessionAccess failed: %v", err)
	}
	if runAfterPerm.BudgetPermissionVersion != updatedPerm.Version || runAfterPerm.BudgetVersion <= initialBudgetVersion {
		t.Fatalf("活跃 API Run 未原子重绑权限/预算版本: got perm=%d budgetVer=%d, want perm=%d budgetVer>%d",
			runAfterPerm.BudgetPermissionVersion, runAfterPerm.BudgetVersion, updatedPerm.Version, initialBudgetVersion)
	}
	if runAfterPerm.MaxCredits != 50 || runAfterPerm.MaxGenerationTasks != 3 || runAfterPerm.MaxVideoSeconds != 12 {
		t.Fatalf("未修改预算维度不得被放宽: %+v", runAfterPerm)
	}

	if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id = ?", run.ID).Updates(map[string]any{
		"status": agentdto.RunStatusRunning, "lease_owner": "owner-1", "lease_epoch": 1,
		"lease_expires_at": time.Now().UTC().Add(time.Minute),
	}).Error; err != nil {
		t.Fatal(err)
	}
	var state runState
	state.Model = defaultResolvedModel(agentdto.ModelSelection{LogicalModelID: "logical-1"})
	_ = svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id = ?", run.ID).Update("state_json", encodeRunState(&state)).Error
	addImageNode(canvas)
	resp, err := svc.HandleTool(ctx, testFence(run.ID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: run.ID, CallID: "perm-rebound-manual", Name: "generate_image",
		Arguments: json.RawMessage(`{"prompt":"切换审批模式后新图","sourceNodeIds":[]}`),
	})
	if err != nil || resp.Details["code"] != "waiting_approval" || len(media.requests) != 0 {
		t.Fatalf("request_approval 模式应弹出人工审批卡: %+v requests=%d err=%v", resp.Details, len(media.requests), err)
	}
	rows, _ := svc.store.ActionCards(ctx, "u1", "p1", "c-budget", "")
	if len(rows) != 1 {
		t.Fatalf("missing approval card: %+v", rows)
	}
	cmd := decodePaymentCommand(t, rows[0])
	if cmd.Authorization.MaxCreditsMicrocredits != 50_000_000 || cmd.Authorization.Source != payment.AuthorizationManual {
		t.Fatalf("新人工审批卡未保留收紧上限 50: %+v", cmd.Authorization)
	}
	// 用户点击通过新审批卡：一次批准建单成功，不再因旧 BudgetPermissionVersion 死锁 invalidated。
	decided, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: rows[0].Approval.ID, ProjectID: "p1", ConversationID: "c-budget",
		Version: rows[0].Intent.Version, Digest: rows[0].Intent.Digest, Decision: "approved", Key: "dec-rebound-ok",
	})
	if err != nil || decided.Approval.State != "approved" || len(media.requests) != 1 {
		t.Fatalf("重绑后新人工审批卡应一次批准并建单: decided=%+v requests=%d err=%v", decided.Approval, len(media.requests), err)
	}

	// 场景 2（业内标准实时切 auto + 显式修改额度）：用户中途切回 auto 并将额度改为 80，
	// 活跃 Run 同步为 80，后续媒体调用直接按 auto 自动执行且采用最新 80 上限。
	curPerm2, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{ProjectID: "p1", ConversationID: "c-budget"}, false)
	if err != nil {
		t.Fatal(err)
	}
	curPerm2.Mode = "auto"
	curPerm2.MaxCreditsMicrocredits = 80_000_000
	if _, err := svc.SessionAccess(ctx, "u1", curPerm2, true); err != nil {
		t.Fatal(err)
	}
	runAfterAuto, _, _ := svc.store.GetRun(ctx, run.ID)
	if runAfterAuto.MaxCredits != 80 || runAfterAuto.MaxGenerationTasks != 3 || runAfterAuto.MaxVideoSeconds != 12 {
		t.Fatalf("显式改动积分应同步为 80，未改动任务/秒数保持 3/12: %+v", runAfterAuto)
	}
	if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id = ?", run.ID).Updates(map[string]any{
		"status": agentdto.RunStatusRunning, "lease_owner": "owner-1", "lease_epoch": 2,
		"lease_expires_at": time.Now().UTC().Add(time.Minute), "waiting_call_id": "",
	}).Error; err != nil {
		t.Fatal(err)
	}
	fence2 := testFence(run.ID)
	fence2.LeaseEpoch = 2
	autoResp, err := svc.HandleTool(ctx, fence2, agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: run.ID, CallID: "perm-rebound-auto", Name: "generate_image",
		Arguments: json.RawMessage(`{"prompt":"切回auto后自动执行","sourceNodeIds":[]}`),
	})
	if err != nil || autoResp.IsError || len(media.requests) != 2 {
		t.Fatalf("中途切 auto 应立即对后续新动作生效: resp=%+v requests=%d err=%v", autoResp, len(media.requests), err)
	}

	// 场景 3（安全铁律不变）：底层异常导致 run.BudgetPermissionVersion 与当前 permission.Version 失配时，
	// 绝不允许自动付费，且若强行批准失配卡会返回明确非空中文失效原因。
	if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id = ?", run.ID).Update("budget_permission_version", 0).Error; err != nil {
		t.Fatal(err)
	}
	guardResp, err := svc.HandleTool(ctx, fence2, agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: run.ID, CallID: "perm-mismatch-guard", Name: "generate_image",
		Arguments: json.RawMessage(`{"prompt":"失配安全护栏","sourceNodeIds":[]}`),
	})
	if err != nil || guardResp.Details["code"] != "waiting_approval" || len(media.requests) != 2 {
		t.Fatalf("底层权限版本失配时不得自动付费: %+v requests=%d err=%v", guardResp.Details, len(media.requests), err)
	}
	allCards, _ := svc.store.ActionCards(ctx, "u1", "p1", "c-budget", "")
	var mismatchCard *agentdto.ActionCard
	for idx := range allCards {
		if allCards[idx].Intent.CallID == "perm-mismatch-guard" {
			mismatchCard = &allCards[idx]
			break
		}
	}
	if mismatchCard == nil {
		t.Fatalf("missing mismatch guard card: %+v", allCards)
	}
	invDecided, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: mismatchCard.Approval.ID, ProjectID: "p1", ConversationID: "c-budget",
		Version: mismatchCard.Intent.Version, Digest: mismatchCard.Intent.Digest, Decision: "approved", Key: "dec-mismatch-inv",
	})
	if err != nil || invDecided.Approval.State != "invalidated" || strings.TrimSpace(invDecided.Approval.Reason) == "" {
		t.Fatalf("失配卡拒绝时必须落盘明确非空中文 reason: decided=%+v err=%v", invDecided.Approval, err)
	}
}

func TestRunStartBudgetValidationAndStepLimitSemantics(t *testing.T) {
	if got, err := agentservice.NormalizeMaxSteps(0); err != nil || got != 0 {
		t.Fatalf("maxSteps=0 应保留 0 表示不限制步数: got=%d err=%v", got, err)
	}
	if got, err := agentservice.NormalizeMaxSteps(-1); err == nil || got != 0 {
		t.Fatalf("负数 maxSteps 必须拒绝: got=%d err=%v", got, err)
	}
	if got, err := agentservice.NormalizeMaxSteps(10000); err != nil || got != agentservice.MaxAllowedSteps {
		t.Fatalf("超过 9999 应收敛到 9999: got=%d err=%v", got, err)
	}
	if got := agentservice.EffectiveMaxSteps(0, 0); got != agentservice.MaxAllowedSteps {
		t.Fatalf("EffectiveMaxSteps(0,0) 应返回安全硬上限 9999，实际 %d", got)
	}
	if got := agentservice.EffectiveMaxSteps(0, 50); got != agentservice.MaxAllowedSteps {
		t.Fatalf("EffectiveMaxSteps(0,50) 不得将 0 解释为 50，实际 %d", got)
	}
	if got := agentservice.EffectiveMaxSteps(-3, 25); got != 25 {
		t.Fatalf("非法负值回落有效 fallback: %d", got)
	}

	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	svc.closed.Store(true)
	ctx := context.Background()
	for idx, invalidCredits := range []float64{0, -1, 1_000_001, math.NaN(), math.Inf(1)} {
		_, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
			ConversationID: "c-run-start", ProjectID: "p1", Prompt: "非法预算",
			IdempotencyKey: "idem-invalid-credits-" + string(rune('a'+idx)),
			ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"},
			MaxCredits:     invalidCredits,
		})
		if err == nil {
			t.Fatalf("CreateRun 对 maxCredits=%v 必须拒绝", invalidCredits)
		}
	}
	created, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: "c-run-start", ProjectID: "p1", Prompt: "统一预算",
		IdempotencyKey: "idem-valid-unified",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"},
		MaxCredits:     200, MaxSteps: 0, MaxGenerationTasks: 0, MaxVideoSeconds: 0,
	})
	if err != nil {
		t.Fatalf("合法正积分 + 0 不限制可选预算必须通过: %v", err)
	}
	if created.Run.MaxCredits != 200 || created.Run.MaxSteps != 0 || created.Run.MaxGenerationTasks != 0 || created.Run.MaxVideoSeconds != 0 {
		t.Fatalf("RunSnapshot 预算语义异常: %+v", created.Run)
	}
}
