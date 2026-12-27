package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	pricevalue "mfncanvas/internal/shared/pricing"
)

func seedTestChannelModelForPricing(t *testing.T, store *Store) channelsdto.ChannelModel {
	t.Helper()
	if err := store.UpsertModelChannel(channelsdto.ModelChannel{
		ID: "ch-price-1", Name: "价档测试渠道", APIFormat: "openai", BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	item := channelsdto.ChannelModel{
		ID: "cm-price-1", ChannelID: "ch-price-1", ModelKey: "vid-pricing", ProviderModelKey: "vid-pricing",
		DisplayName: "价档模型", Capability: "video", Protocol: "kling-video", Enabled: true,
		PriceCurrency: "credits", BillingMode: "fixed_request",
		PriceTiers: []channelsdto.ChannelModelPriceTier{
			{
				ID: "tier-a", Name: "720p 档", SelectorKey: `{"vquality":"720p"}`, SelectorJSON: `{"vquality":"720p"}`,
				Resolution: "*", BillingMode: "fixed_request", UnitPriceMicrocredits: 100_000,
				Enabled: true, PriceConfigured: true,
				CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 50_000},
			},
			{
				ID: "tier-b", Name: "1080p 档", SelectorKey: `{"vquality":"1080p"}`, SelectorJSON: `{"vquality":"1080p"}`,
				Resolution: "*", BillingMode: "fixed_request", UnitPriceMicrocredits: 200_000,
				Enabled: true, PriceConfigured: true,
				CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 100_000},
			},
		},
	}
	if err := store.SaveChannelModelWithPriceTiers(&item); err != nil {
		t.Fatal(err)
	}
	return item
}

// TestPriceTierSwapSelectorKeyAndNoopVersion 验证：
//  1. 价档实质内容未变更（含仅调整展示排序）时不递增 PriceVersion；
//  2. 实质内容变更（如改单价）时精准递增该价档 PriceVersion；
//  3. 两条保留价档互换 SelectorKey 时通过事务内两阶段临时 key 避让成功落库，不撞 partial unique index；
//  4. 传入已软删旧价档 ID 新建价档时不撞主键 23505，并保护历史软删快照不可变。
func TestPriceTierSwapSelectorKeyAndNoopVersion(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	model := seedTestChannelModelForPricing(t, store)

	// 初始保存后两条价档均为 v1。
	tiers, err := store.ListChannelModelPriceTiers(model.ID)
	if err != nil || len(tiers) != 2 {
		t.Fatalf("initial tiers = %#v err=%v", tiers, err)
	}
	if tiers[0].PriceVersion != 1 || tiers[1].PriceVersion != 1 {
		t.Fatalf("initial versions = (%d, %d), want (1, 1)", tiers[0].PriceVersion, tiers[1].PriceVersion)
	}

	// 1. 仅调换排序且价格/规格内容未实质变更 -> 两条价档 PriceVersion 均保持 1。
	noop := model
	noop.PriceTiers = []channelsdto.ChannelModelPriceTier{tiers[1], tiers[0]}
	if err := store.SaveChannelModelWithPriceTiers(&noop); err != nil {
		t.Fatalf("noop save failed: %v", err)
	}
	afterNoop, err := store.ListChannelModelPriceTiers(model.ID)
	if err != nil || len(afterNoop) != 2 {
		t.Fatalf("afterNoop = %#v err=%v", afterNoop, err)
	}
	byID := map[string]channelsdto.ChannelModelPriceTier{}
	for _, tier := range afterNoop {
		byID[tier.ID] = tier
	}
	if byID["tier-a"].PriceVersion != 1 || byID["tier-b"].PriceVersion != 1 {
		t.Fatalf("noop save unexpectedly bumped versions: tier-a=%d tier-b=%d", byID["tier-a"].PriceVersion, byID["tier-b"].PriceVersion)
	}

	// 2. 仅修改 tier-a 售价，tier-b 保持不变 -> 仅 tier-a 升至 v2，tier-b 维持 v1。
	partial := model
	tierA := byID["tier-a"]
	tierB := byID["tier-b"]
	tierA.UnitPriceMicrocredits = 150_000
	partial.PriceTiers = []channelsdto.ChannelModelPriceTier{tierA, tierB}
	if err := store.SaveChannelModelWithPriceTiers(&partial); err != nil {
		t.Fatalf("partial update failed: %v", err)
	}
	afterPartial, err := store.ListChannelModelPriceTiers(model.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range afterPartial {
		byID[tier.ID] = tier
	}
	if byID["tier-a"].PriceVersion != 2 || byID["tier-b"].PriceVersion != 1 {
		t.Fatalf("partial update versions = (tier-a:%d, tier-b:%d), want (2, 1)", byID["tier-a"].PriceVersion, byID["tier-b"].PriceVersion)
	}

	// 3. 互换 tier-a 与 tier-b 的 SelectorKey（撞唯一索引的高危场景）-> 两阶段临时 key 避让成功落库。
	swap := model
	tierA = byID["tier-a"]
	tierB = byID["tier-b"]
	tierA.SelectorKey, tierB.SelectorKey = tierB.SelectorKey, tierA.SelectorKey
	tierA.SelectorJSON, tierB.SelectorJSON = tierB.SelectorJSON, tierA.SelectorJSON
	swap.PriceTiers = []channelsdto.ChannelModelPriceTier{tierA, tierB}
	if err := store.SaveChannelModelWithPriceTiers(&swap); err != nil {
		t.Fatalf("swapping SelectorKey must succeed via two-phase temp key: %v", err)
	}
	afterSwap, err := store.ListChannelModelPriceTiers(model.ID)
	if err != nil || len(afterSwap) != 2 {
		t.Fatalf("afterSwap = %#v err=%v", afterSwap, err)
	}
	for _, tier := range afterSwap {
		byID[tier.ID] = tier
	}
	if byID["tier-a"].SelectorKey != `{"vquality":"1080p"}` || byID["tier-b"].SelectorKey != `{"vquality":"720p"}` {
		t.Fatalf("swapped selector keys = (a:%s, b:%s)", byID["tier-a"].SelectorKey, byID["tier-b"].SelectorKey)
	}
	if byID["tier-a"].PriceVersion != 3 || byID["tier-b"].PriceVersion != 2 {
		t.Fatalf("after swap versions = (a:%d, b:%d), want (3, 2)", byID["tier-a"].PriceVersion, byID["tier-b"].PriceVersion)
	}

	// 4. 软删 tier-b 后，再传入同 ID "tier-b" 新建价档 -> 自动分配新 ID，不撞主键且保留历史软删快照。
	dropB := model
	dropB.PriceTiers = []channelsdto.ChannelModelPriceTier{byID["tier-a"]}
	if err := store.SaveChannelModelWithPriceTiers(&dropB); err != nil {
		t.Fatalf("soft-delete tier-b failed: %v", err)
	}
	readdWithStaleID := model
	readdWithStaleID.PriceTiers = []channelsdto.ChannelModelPriceTier{
		byID["tier-a"],
		{
			ID: "tier-b", Name: "新 480p 档", SelectorKey: `{"vquality":"480p"}`, SelectorJSON: `{"vquality":"480p"}`,
			Resolution: "*", BillingMode: "fixed_request", UnitPriceMicrocredits: 80_000,
			Enabled: true, PriceConfigured: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 40_000},
		},
	}
	if err := store.SaveChannelModelWithPriceTiers(&readdWithStaleID); err != nil {
		t.Fatalf("reusing soft-deleted tier ID must not cause PK conflict: %v", err)
	}
	if readdWithStaleID.PriceTiers[1].ID == "tier-b" || readdWithStaleID.PriceTiers[1].ID == "" {
		t.Fatalf("expected newly allocated ID instead of soft-deleted ID, got %q", readdWithStaleID.PriceTiers[1].ID)
	}
	var archived channelsmodel.ChannelModelPriceTier
	if err := db.Unscoped().Where("id = ?", "tier-b").First(&archived).Error; err != nil {
		t.Fatalf("archived tier-b must remain queryable: %v", err)
	}
	if !archived.DeletedAt.Valid || archived.UnitPriceMicrocredits != 200_000 {
		t.Fatalf("archived tier-b snapshot was mutated: %#v", archived)
	}
}

// TestChannelModelPriceVersionOnlyBumpsOnPricingChanges 验证 channel_models.price_version
// 仅在模型计费字段或任一价档发生实质增删改时递增；修改描述、排序、图标、展示名、标签等非计费元信息绝不误升版。
func TestChannelModelPriceVersionOnlyBumpsOnPricingChanges(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	model := seedTestChannelModelForPricing(t, store)

	loadModelVersion := func() int64 {
		t.Helper()
		var row channelsmodel.ChannelModel
		if err := db.First(&row, "id = ?", model.ID).Error; err != nil {
			t.Fatal(err)
		}
		return row.PriceVersion
	}

	if v := loadModelVersion(); v != 1 {
		t.Fatalf("initial model price_version=%d, want 1", v)
	}

	// 1. 仅修改展示名、描述、排序、图标、渠道标签、模型标签以及调换价档展示顺序 -> price_version 保持 1。
	tiers, err := store.ListChannelModelPriceTiers(model.ID)
	if err != nil || len(tiers) != 2 {
		t.Fatalf("list tiers=%#v err=%v", tiers, err)
	}
	metaOnly := model
	metaOnly.DisplayName = "新展示名称"
	metaOnly.Description = "更新描述文本"
	metaOnly.SortOrder = 99
	metaOnly.Icon = "sparkles"
	metaOnly.ChannelLabel = "主通道"
	metaOnly.Tags = []channelsdto.ChannelModelTag{{Text: "推荐", Color: "blue"}}
	metaOnly.PriceTiers = []channelsdto.ChannelModelPriceTier{tiers[1], tiers[0]}
	if err := store.SaveChannelModelWithPriceTiers(&metaOnly); err != nil {
		t.Fatalf("meta-only save failed: %v", err)
	}
	if metaOnly.PriceVersion != 1 || loadModelVersion() != 1 {
		t.Fatalf("meta-only save must not bump model price_version: returned=%d stored=%d", metaOnly.PriceVersion, loadModelVersion())
	}

	// 2. 修改模型级计费字段（PriceCurrency）-> price_version 升至 2。
	currencyChange := metaOnly
	currencyChange.PriceCurrency = "usd"
	if err := store.SaveChannelModelWithPriceTiers(&currencyChange); err != nil {
		t.Fatalf("currency change save failed: %v", err)
	}
	if currencyChange.PriceVersion != 2 || loadModelVersion() != 2 {
		t.Fatalf("currency change must bump model price_version to 2: returned=%d stored=%d", currencyChange.PriceVersion, loadModelVersion())
	}

	// 3. 修改模型级计费字段（ReferenceVideoBilling）-> price_version 升至 3。
	refVideoChange := currencyChange
	refVideoChange.ReferenceVideoBilling = true
	if err := store.SaveChannelModelWithPriceTiers(&refVideoChange); err != nil {
		t.Fatalf("reference_video_billing change save failed: %v", err)
	}
	if refVideoChange.PriceVersion != 3 || loadModelVersion() != 3 {
		t.Fatalf("reference_video_billing change must bump model price_version to 3: returned=%d stored=%d", refVideoChange.PriceVersion, loadModelVersion())
	}

	// 4. 修改单个价档单价 -> price_version 升至 4。
	tierPriceChange := refVideoChange
	tierPriceChange.PriceTiers[0].UnitPriceMicrocredits += 10_000
	if err := store.SaveChannelModelWithPriceTiers(&tierPriceChange); err != nil {
		t.Fatalf("tier price change save failed: %v", err)
	}
	if tierPriceChange.PriceVersion != 4 || loadModelVersion() != 4 {
		t.Fatalf("tier price change must bump model price_version to 4: returned=%d stored=%d", tierPriceChange.PriceVersion, loadModelVersion())
	}

	// 5. 新增一条价档 -> price_version 升至 5。
	addTier := tierPriceChange
	addTier.PriceTiers = append(addTier.PriceTiers, channelsdto.ChannelModelPriceTier{
		ID: "tier-c", Name: "480p 档", SelectorKey: `{"vquality":"480p"}`, SelectorJSON: `{"vquality":"480p"}`,
		Resolution: "*", BillingMode: "fixed_request", UnitPriceMicrocredits: 60_000,
		Enabled: true, PriceConfigured: true,
		CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 30_000},
	})
	if err := store.SaveChannelModelWithPriceTiers(&addTier); err != nil {
		t.Fatalf("add tier save failed: %v", err)
	}
	if addTier.PriceVersion != 5 || loadModelVersion() != 5 {
		t.Fatalf("add tier must bump model price_version to 5: returned=%d stored=%d", addTier.PriceVersion, loadModelVersion())
	}

	// 6. 删除一条价档 -> price_version 升至 6。
	dropTier := addTier
	dropTier.PriceTiers = dropTier.PriceTiers[:2]
	if err := store.SaveChannelModelWithPriceTiers(&dropTier); err != nil {
		t.Fatalf("drop tier save failed: %v", err)
	}
	if dropTier.PriceVersion != 6 || loadModelVersion() != 6 {
		t.Fatalf("drop tier must bump model price_version to 6: returned=%d stored=%d", dropTier.PriceVersion, loadModelVersion())
	}

	// 7. 再次仅改描述 -> price_version 仍保持 6。
	metaAgain := dropTier
	metaAgain.Description = "第二次修改描述"
	if err := store.SaveChannelModelWithPriceTiers(&metaAgain); err != nil {
		t.Fatalf("second meta-only save failed: %v", err)
	}
	if metaAgain.PriceVersion != 6 || loadModelVersion() != 6 {
		t.Fatalf("second meta-only save must keep price_version=6: returned=%d stored=%d", metaAgain.PriceVersion, loadModelVersion())
	}
}
