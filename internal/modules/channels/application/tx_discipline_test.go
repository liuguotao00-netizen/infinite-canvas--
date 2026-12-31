package application

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
)

// TestResolveLogicalModelTaskSelectionReusesTxWithoutPoolDeadlock 验证在 MaxOpenConns=1 的真实 PG 事务内：
//  1. ResolveLogicalModelTaskSelection / Excluding / Route 全程复用传入 tx，绝不另借外层连接导致连接池自死锁；
//  2. ResolveUserGroupAccess 回调收到的 *gorm.DB 严格等于传入 tx；
//  3. 同一事务内停用路线后，ResolveLogicalModelTaskSelectionRoute 立即感知事务视图并拒绝已停用线路（无快照撕裂）。
func TestResolveLogicalModelTaskSelectionReusesTxWithoutPoolDeadlock(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	protoID := audioProtocolID(t, registry)

	if err := channelsrepository.NewStore(db).UpsertModelChannel(channelsdto.ModelChannel{
		ID: "ch-tx-1", Name: "事务测试渠道", APIFormat: channelssvc.ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	cm1 := channelsdto.ChannelModel{
		ID: "cm-tx-1", ChannelID: "ch-tx-1", ModelKey: "tts-tx-1", ProviderModelKey: "tts-tx-1",
		DisplayName: "TTS 线路一", Capability: "audio", Protocol: protoID, Enabled: true,
		PriceConfigured: true, PriceCurrency: "credits", BillingMode: "fixed_request", PriceVersion: 1,
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-tx-1", ChannelModelID: "cm-tx-1", SelectorKey: "{}", BillingMode: "fixed_request",
			UnitPriceMicrocredits: 1000, Enabled: true, PriceConfigured: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 400},
		}},
	}
	cm2 := cm1
	cm2.ID, cm2.ModelKey, cm2.ProviderModelKey, cm2.DisplayName = "cm-tx-2", "tts-tx-2", "tts-tx-2", "TTS 线路二"
	cm2.PriceTiers = []channelsdto.ChannelModelPriceTier{{
		ID: "tier-tx-2", ChannelModelID: "cm-tx-2", SelectorKey: "{}", BillingMode: "fixed_request",
		UnitPriceMicrocredits: 1200, Enabled: true, PriceConfigured: true,
		CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500},
	}}
	for i := range []*channelsdto.ChannelModel{&cm1, &cm2} {
		target := []*channelsdto.ChannelModel{&cm1, &cm2}[i]
		if err := channelsrepository.NewStore(db).SaveChannelModelWithPriceTiers(target); err != nil {
			t.Fatal(err)
		}
	}

	var receivedStores []*gorm.DB
	svc := mustNewTestService(t, db, Deps{
		ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		ResolveUserGroupAccess: func(store *gorm.DB, userID string) (UserGroupAccess, error) {
			receivedStores = append(receivedStores, store)
			// 在回调内执行真实 DB 查询：若 store 不是外层 tx，单连接池下必定死锁。
			var count int64
			if err := store.Model(&channelsmodel.ModelChannel{}).Where("id = ?", "ch-tx-1").Count(&count).Error; err != nil {
				return UserGroupAccess{}, err
			}
			return UserGroupAccess{UserID: userID, GroupCode: "default", AllChannels: true, MultiplierBPS: 10_000}, nil
		},
		AppendAudit: func(*gorm.DB, string, string, string, string, string, map[string]any) error { return nil },
	})
	created, err := svc.SaveAdminLogicalModel(testAdmin(), "", channelssvc.LogicalModelRequest{
		Code: "tts-tx-logical", Name: "事务选路模型", Capability: "audio", Enabled: true,
		PricePolicy:    "channel",
		CapabilitySpec: channelssvc.CapabilitySpec{Version: 1, Capability: "audio"},
		DefaultOptions: map[string]any{},
		Routes: []channelssvc.LogicalRouteRequest{
			{ChannelModelID: cm1.ID, Enabled: true, Priority: 200, Weight: 100},
			{ChannelModelID: cm2.ID, Enabled: true, Priority: 100, Weight: 100},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(created.Routes) != 2 {
		t.Fatalf("expected 2 routes, got %d", len(created.Routes))
	}
	route1ID := created.Routes[0].ID
	route2ID := created.Routes[1].ID

	// 先预热全局路由快照，再把连接池压到 MaxOpenConns=1，验证事务内冷/热路径均不自死锁且无快照撕裂。
	if _, err := svc.PublicLogicalModelsForUser(Actor{ID: "u-tx", Role: "user"}, nil); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.SetMaxOpenConns(10) })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 先清空缓存模拟冷缓存，再开启占满唯一连接的外层事务 tx。
	svc.InvalidateCatalog()
	receivedStores = nil
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, routed, err := svc.ResolveLogicalModelTaskSelection(tx, "u-tx", created.ID, map[string]any{}, "canvas_audio", "tts", ""); err != nil {
			return err
		} else if routed == nil || routed.Route.ID != route1ID {
			t.Fatalf("ResolveLogicalModelTaskSelection routed = %#v, want route %s", routed, route1ID)
		}
		// 指定 requiredRouteID 时强制锁定低优先级 route2，不回退到更高优先级的 route1。
		if _, routed, err := svc.ResolveLogicalModelTaskSelection(tx, "u-tx", created.ID, map[string]any{}, "canvas_audio", "tts", route2ID); err != nil {
			return err
		} else if routed == nil || routed.Route.ID != route2ID {
			t.Fatalf("ResolveLogicalModelTaskSelection(requiredRouteID) routed = %#v, want route %s", routed, route2ID)
		}
		if _, routed, err := svc.ResolveLogicalModelTaskSelectionExcluding(tx, "u-tx", created.ID, map[string]any{}, "canvas_audio", "tts", []string{route1ID}); err != nil {
			return err
		} else if routed == nil || routed.Route.ID != route2ID {
			t.Fatalf("ResolveLogicalModelTaskSelectionExcluding routed = %#v, want route %s", routed, route2ID)
		}
		// 事务内停用 route2，验证直连 tx 视图立即反映变更而非命中过期的共享缓存。
		if err := tx.Model(&channelsmodel.LogicalModelRoute{}).Where("id = ?", route2ID).Update("enabled", false).Error; err != nil {
			return err
		}
		if _, _, err := svc.ResolveLogicalModelTaskSelection(tx, "u-tx", created.ID, map[string]any{}, "canvas_audio", "tts", route2ID); err == nil {
			t.Fatal("disabled required route inside tx must be rejected instead of falling back to route1")
		}
		if _, _, err := svc.ResolveLogicalModelTaskSelectionExcluding(tx, "u-tx", created.ID, map[string]any{}, "canvas_audio", "tts", []string{route1ID}); err == nil {
			t.Fatal("disabled route inside tx must be rejected immediately without stale cache read")
		}
		for i, gotStore := range receivedStores {
			if gotStore != tx {
				t.Fatalf("call %d passed store %p != tx %p", i, gotStore, tx)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("tx selection failed (possible pool deadlock): %v", err)
	}
	if len(receivedStores) != 5 {
		t.Fatalf("expected 5 tx-bound group access lookups, got %d", len(receivedStores))
	}
}
