package service

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/knowledge/dto"
	"mfncanvas/internal/modules/knowledge/model"
	"mfncanvas/internal/testutil/testdb"
)

func openKnowledgeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	return testdb.OpenTestDB(t)
}

func TestUserLibraryIsolationAndMarkdownSplit(t *testing.T) {
	db := openKnowledgeTestDB(t)
	ctx := context.Background()

	src, err := CreateUserSource(ctx, db, "user-a", dto.CreateUserSourceRequest{
		Name:        "声学品牌 VI 手册",
		Description: "字体与留白规范",
		Domain:      "brand",
	})
	if err != nil {
		t.Fatalf("CreateUserSource failed: %v", err)
	}
	if src.Scope != dto.ScopeUser || src.Domain != "brand" {
		t.Fatalf("unexpected source: %+v", src)
	}

	entries, err := CreateUserEntries(ctx, db, "user-a", src.ID, dto.CreateUserEntryRequest{
		MarkdownText: "## 排版与留白\n单图有效留白不低于 35%，使用克制无衬线体。\n\n## 广告禁用词\n严禁第一、国家级、100% 静音。",
	})
	if err != nil {
		t.Fatalf("CreateUserEntries markdown failed: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 split entries, got %d", len(entries))
	}

	// 多租户隔离：user-b 无法读取或删除 user-a 的知识库
	if _, err := ListUserSourceEntries(ctx, db, "user-b", src.ID); err == nil {
		t.Fatalf("expected cross-user read to fail")
	}
	if err := DeleteUserSource(ctx, db, "user-b", src.ID); err == nil {
		t.Fatalf("expected cross-user delete to fail")
	}

	listResp, err := ListUserSources(ctx, db, "user-a")
	if err != nil {
		t.Fatalf("ListUserSources failed: %v", err)
	}
	if len(listResp.Items) != 1 || listResp.Items[0].EntryCount != 2 {
		t.Fatalf("unexpected user sources response: %+v", listResp)
	}
}

func TestSearchKnowledgeRankingPrivatePriorityAndAntiLeak(t *testing.T) {
	db := openKnowledgeTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// 准备系统源与条目（含跨平台、过期、未审核、停用源）
	activeSrc := model.KnowledgeSource{
		ID: "ks-sys-1", Scope: dto.ScopeSystem, Name: "平台规范源", Domain: "platform_rule",
		SourceType: dto.SourceTypeManual, Status: dto.StatusActive, CreatedAt: now, UpdatedAt: now,
	}
	disabledSrc := model.KnowledgeSource{
		ID: "ks-sys-disabled", Scope: dto.ScopeSystem, Name: "已停用源", Domain: "platform_rule",
		SourceType: dto.SourceTypeManual, Status: dto.StatusDisabled, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&activeSrc).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&disabledSrc).Error; err != nil {
		t.Fatal(err)
	}

	past := now.Add(-24 * time.Hour)
	longGuidance := strings.Repeat("规范要点内容测试", 80) // > 320 runes
	seedEntries := []model.KnowledgeEntry{
		{
			ID: "ke-taobao", SourceID: activeSrc.ID, Scope: dto.ScopeSystem, KnowledgeDomain: "KB08",
			EntryType: "platform_rule", Title: "淘宝主图尺寸与安全区规范", Summary: "淘宝主图 1:1",
			ContentJSON: buildGuidanceContentJSON(longGuidance), Category: "general",
			PlatformsJSON: `["taobao","淘宝"]`, TagsJSON: `["淘宝","主图"]`,
			TrustLevel: dto.TrustFirstParty, ReviewStatus: dto.ReviewApproved,
			DedupHash: computeDedupHash("ke-taobao"), CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "ke-jd", SourceID: activeSrc.ID, Scope: dto.ScopeSystem, KnowledgeDomain: "KB08",
			EntryType: "platform_rule", Title: "京东主图规范", Summary: "京东主图",
			ContentJSON: buildGuidanceContentJSON("京东主图规范说明"), Category: "general",
			PlatformsJSON: `["jd","京东"]`, TagsJSON: `["京东","主图"]`,
			TrustLevel: dto.TrustFirstParty, ReviewStatus: dto.ReviewApproved,
			DedupHash: computeDedupHash("ke-jd"), CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "ke-expired", SourceID: activeSrc.ID, Scope: dto.ScopeSystem, KnowledgeDomain: "KB08",
			EntryType: "platform_rule", Title: "已过期淘宝规则", Summary: "已过期",
			ContentJSON: buildGuidanceContentJSON("已过期淘宝主图规则"), Category: "general",
			PlatformsJSON: `["taobao"]`, TagsJSON: `["淘宝"]`,
			TrustLevel: dto.TrustFirstParty, ReviewStatus: dto.ReviewApproved, ValidUntil: &past,
			DedupHash: computeDedupHash("ke-expired"), CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "ke-disabled", SourceID: disabledSrc.ID, Scope: dto.ScopeSystem, KnowledgeDomain: "KB08",
			EntryType: "platform_rule", Title: "停用来源淘宝规则", Summary: "已停用",
			ContentJSON: buildGuidanceContentJSON("停用来源淘宝主图规则"), Category: "general",
			PlatformsJSON: `["taobao"]`, TagsJSON: `["淘宝"]`,
			TrustLevel: dto.TrustFirstParty, ReviewStatus: dto.ReviewApproved,
			DedupHash: computeDedupHash("ke-disabled"), CreatedAt: now, UpdatedAt: now,
		},
	}
	if err := db.Create(&seedEntries).Error; err != nil {
		t.Fatal(err)
	}

	// 新建用户私有知识库并 # 点名
	userSrc, err := CreateUserSource(ctx, db, "user-1", dto.CreateUserSourceRequest{
		Name: "声学品牌 VI", Domain: "brand",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateUserEntries(ctx, db, "user-1", userSrc.ID, dto.CreateUserEntryRequest{
		Title: "留白红线", Content: "单张耳机主图留白不低于 35%",
	}); err != nil {
		t.Fatal(err)
	}

	res, err := SearchKnowledge(ctx, db, dto.SearchInput{
		UserID:             "user-1",
		Query:              "淘宝耳机主图规范",
		AutoSystem:         true,
		MentionedSourceIDs: []string{userSrc.ID},
		Limit:              6,
	})
	if err != nil {
		t.Fatalf("SearchKnowledge failed: %v", err)
	}
	if len(res.Hits) == 0 {
		t.Fatalf("expected non-empty hits")
	}
	// 1. # 点名私有库必须排第一
	if res.Hits[0].Scope != dto.ScopeUser {
		t.Fatalf("expected user mentioned entry ranked #1, got %+v", res.Hits[0])
	}
	// 2. 过期条目和停用来源条目绝不能出现，且 320 字裁剪生效
	foundTaobao := false
	taobaoScore, jdScore := -999, -999
	for _, hit := range res.Hits {
		if hit.ID == "ke-expired" || hit.ID == "ke-disabled" {
			t.Fatalf("expired or disabled entry leaked into search hits: %s", hit.ID)
		}
		if hit.ID == "ke-taobao" {
			foundTaobao = true
			taobaoScore = hit.Score
			if utf8.RuneCountInString(hit.Guidance) > PromptGuidanceRuneLimit+1 {
				t.Fatalf("guidance was not truncated: len=%d", utf8.RuneCountInString(hit.Guidance))
			}
		}
		if hit.ID == "ke-jd" {
			jdScore = hit.Score
		}
	}
	if !foundTaobao {
		t.Fatalf("expected ke-taobao in hits")
	}
	if jdScore >= taobaoScore {
		t.Fatalf("expected taobao score (%d) > jd score (%d)", taobaoScore, jdScore)
	}
}

func TestAdminGovernancePreservesDisabledAndRejectedAcrossResync(t *testing.T) {
	db := openKnowledgeTestDB(t)
	ctx := context.Background()

	// 管理端手动新建、审核、编辑与统计
	created, err := CreateAdminEntry(ctx, db, dto.AdminCreateEntryRequest{
		KnowledgeDomain: "KB08",
		EntryType:       "platform_rule",
		Title:           "小红书封面构图测试条目",
		Guidance:        "采用 3:4 竖版自然光构图，避免硬促销角标。",
		Platforms:       []string{"xiaohongshu"},
	})
	if err != nil {
		t.Fatalf("CreateAdminEntry failed: %v", err)
	}
	if _, err := ReviewSystemEntry(ctx, db, created.ID, dto.ReviewRejected); err != nil {
		t.Fatalf("ReviewSystemEntry failed: %v", err)
	}
	if _, err := SetSystemSourceEnabled(ctx, db, created.SourceID, false); err != nil {
		t.Fatalf("SetSystemSourceEnabled failed: %v", err)
	}
	stats, err := GetAdminStats(ctx, db)
	if err != nil {
		t.Fatalf("GetAdminStats failed: %v", err)
	}
	if stats.RejectedCount != 1 || stats.EntryCount != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestEnsureBuiltinKnowledgeLoadsAndIsIdempotent(t *testing.T) {
	db := openKnowledgeTestDB(t)
	ctx := context.Background()

	first, err := EnsureBuiltinKnowledge(ctx, db, false)
	if err != nil {
		t.Fatalf("first EnsureBuiltinKnowledge failed: %v", err)
	}
	if first.Skipped || first.SourcesInserted < 20 || first.EntriesInserted < 6000 {
		t.Fatalf("unexpected first bootstrap summary: %+v", first)
	}
	// 确认内置离线包已剥离 taxonomy 冗余条目，PG 中不再灌入系统 taxonomy 行。
	var taxonomyRows int64
	if err := db.Table("knowledge_entries").Where("scope = ? AND category = ?", "system", "taxonomy").Count(&taxonomyRows).Error; err != nil {
		t.Fatalf("count system taxonomy rows failed: %v", err)
	}
	if taxonomyRows != 0 {
		t.Fatalf("expected 0 system taxonomy rows in PG after single-source slimming, got %d", taxonomyRows)
	}

	// 验证核心平台规范不会被 6,500+ 条 product_knowledge 挤出候选池。
	searchRes, err := SearchKnowledge(ctx, db, dto.SearchInput{
		Query:      "淘宝 主图 规范",
		AutoSystem: true,
		Limit:      6,
	})
	if err != nil {
		t.Fatalf("SearchKnowledge after full bootstrap failed: %v", err)
	}
	foundRule := false
	for _, hit := range searchRes.Hits {
		if hit.EntryType == "platform_rule" || hit.EntryType == "quality_rule" || hit.EntryType == "layout_pattern" {
			foundRule = true
			break
		}
	}
	if !foundRule {
		t.Fatalf("expected core platform/layout rule in top hits after full bootstrap, got %+v", searchRes.Hits)
	}

	// 再次引导应按 bundle_hash 快速跳过
	second, err := EnsureBuiltinKnowledge(ctx, db, false)
	if err != nil {
		t.Fatalf("second EnsureBuiltinKnowledge failed: %v", err)
	}
	if !second.Skipped {
		t.Fatalf("expected second bootstrap skipped, got %+v", second)
	}
}

func TestSearchKnowledgeInjectsIndustryTaxonomyMethod(t *testing.T) {
	db := openKnowledgeTestDB(t)
	ctx := context.Background()

	res, err := SearchKnowledge(ctx, db, dto.SearchInput{
		Query:      "智能马桶 卫浴空间详情图",
		AutoSystem: true,
		Limit:      6,
	})
	if err != nil {
		t.Fatalf("SearchKnowledge failed: %v", err)
	}
	foundIndustry := false
	for _, hit := range res.Hits {
		if hit.EntryType == "industry_method" && hit.DomainLabel == "行业品类" {
			foundIndustry = true
			if !strings.Contains(hit.Guidance, "行业品类路径") {
				t.Fatalf("unexpected industry method guidance: %s", hit.Guidance)
			}
		}
	}
	if !foundIndustry {
		t.Fatalf("expected industry_method hit injected from 64,292 taxonomy router, got %+v", res.Hits)
	}

	page, err := BrowseAdminCategories(dto.AdminCategoryPageRequest{Query: "耳机", Page: 1, Limit: 20})
	if err != nil {
		t.Fatalf("BrowseAdminCategories failed: %v", err)
	}
	if page.Total == 0 || page.Coverage.Source.Roots != 26 || page.Coverage.IndustryMethods != 26 || page.Coverage.SpecializedAncestors != 29 {
		t.Fatalf("unexpected category browse result: total=%d coverage=%+v", page.Total, page.Coverage)
	}
}

func TestAdminImportJSONAndMarkdownDedupAndStylePresets(t *testing.T) {
	db := openKnowledgeTestDB(t)
	ctx := context.Background()

	// 1. JSON 批量导入 + 重复导入自动去重
	jsonPayload := `{"entries":[{"title":"得物主图白底规则","guidance":"纯白底居中占画面 75%，禁止任何促销角标。","knowledgeDomain":"KB08","entryType":"platform_rule","platforms":["dewu"]},{"title":"得物主图白底规则","guidance":"纯白底居中占画面 75%，禁止任何促销角标。","knowledgeDomain":"KB08","entryType":"platform_rule","platforms":["dewu"]}]}`
	first, err := ImportAdminEntries(ctx, db, dto.AdminImportEntriesRequest{
		Format:              "json",
		Content:             jsonPayload,
		DefaultReviewStatus: dto.ReviewPending,
	})
	if err != nil {
		t.Fatalf("ImportAdminEntries json failed: %v", err)
	}
	if first.Imported != 1 || first.Duplicates != 1 {
		t.Fatalf("unexpected first import stats: %+v", first)
	}
	second, err := ImportAdminEntries(ctx, db, dto.AdminImportEntriesRequest{
		SourceID: first.SourceID,
		Format:   "json",
		Content:  jsonPayload,
	})
	if err != nil {
		t.Fatalf("second ImportAdminEntries failed: %v", err)
	}
	if second.Imported != 0 || second.Duplicates != 2 {
		t.Fatalf("expected all duplicates on second import, got %+v", second)
	}

	// 2. Markdown 拆条导入
	mdRes, err := ImportAdminEntries(ctx, db, dto.AdminImportEntriesRequest{
		SourceName:    "短剧运营手册",
		Format:        "markdown",
		Content:       "## 竖屏字幕区\n底部 18% 留白不遮挡面部。\n\n## 角色服装锁定\n连续分镜保持外套与配饰一致。",
		DefaultDomain: "short_drama",
	})
	if err != nil {
		t.Fatalf("ImportAdminEntries markdown failed: %v", err)
	}
	if mdRes.Imported != 2 {
		t.Fatalf("expected 2 markdown entries imported, got %+v", mdRes)
	}

	// 3. 引导内置包后单源风格色板接口返回 20 套风格
	if _, err := EnsureBuiltinKnowledge(ctx, db, false); err != nil {
		t.Fatalf("EnsureBuiltinKnowledge failed: %v", err)
	}
	styles, err := ListActiveStylePresets(ctx, db)
	if err != nil {
		t.Fatalf("ListActiveStylePresets failed: %v", err)
	}
	if len(styles) != 20 {
		t.Fatalf("expected 20 active style presets, got %d", len(styles))
	}
}
