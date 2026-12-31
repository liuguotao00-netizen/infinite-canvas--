package service

import (
	"context"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/knowledge/dto"
	"mfncanvas/internal/modules/knowledge/model"
	"mfncanvas/internal/modules/knowledge/repository"
	"mfncanvas/internal/modules/knowledge/taxonomy"
)

type categoryKeywordRule struct {
	category string
	words    []string
}

func categoryKeywordRules() []categoryKeywordRule {
	return []categoryKeywordRule{
		{"tech", []string{"耳机", "手机", "电脑", "键盘", "鼠标", "手表", "数码", "3c", "音箱", "headphone", "earbud", "phone"}},
		{"beauty", []string{"护肤", "洗面奶", "精华", "面霜", "口红", "彩妆", "美妆", "香水", "skincare", "cosmetic", "lipstick"}},
		{"maternal", []string{"奶瓶", "婴儿", "母婴", "宝宝", "童装", "婴幼儿", "baby", "maternity"}},
		{"apparel", []string{"女装", "男装", "服装", "服饰", "连衣裙", "外套", "鞋", "箱包", "珠宝", "首饰", "apparel", "fashion", "dress"}},
		{"appliance", []string{"家电", "扫地机", "洗地机", "吸尘器", "净化器", "加湿器", "空气炸锅", "咖啡机", "破壁机", "appliance", "vacuum"}},
		{"home", []string{"家具", "家居", "台灯", "吊灯", "沙发", "厨房", "收纳", "家纺", "home", "furniture", "sofa"}},
		{"food", []string{"食品", "咖啡", "茶", "饮料", "零食", "food", "coffee", "tea"}},
		{"sport", []string{"瑜伽", "健身", "哑铃", "跑步", "运动", "户外", "sport", "fitness"}},
		{"pet", []string{"宠物", "猫", "狗", "pet"}},
	}
}

func platformAliasGroups() [][]string {
	return [][]string{
		{"taobao", "淘宝"},
		{"tmall", "天猫"},
		{"jd", "京东"},
		{"pdd", "pinduoduo", "拼多多"},
		{"douyin", "抖音"},
		{"xiaohongshu", "小红书"},
		{"amazon", "亚马逊"},
		{"shopify"},
		{"tiktok"},
		{"temu"},
		{"shein"},
		{"shopee"},
		{"etsy"},
		{"1688"},
		{"dewu", "得物"},
	}
}

func categoryTitleGuardMap() map[string][]string {
	return map[string][]string{
		"maternal":  {"母婴", "婴儿"},
		"tech":      {"数码", "3C"},
		"apparel":   {"服装", "服饰", "女装"},
		"beauty":    {"美妆", "护肤"},
		"food":      {"食品", "餐饮", "美食"},
		"home":      {"家居", "家具"},
		"appliance": {"家电"},
		"pet":       {"宠物"},
		"sport":     {"运动", "健身", "户外"},
	}
}

type zhEnPair struct{ zh, en string }

func zhToEnTaxonomyPairs() []zhEnPair {
	return []zhEnPair{
		{"耳机", "headphone"}, {"奶瓶", "baby bottle"}, {"洗面奶", "facial cleanser"},
		{"连衣裙", "dress"}, {"女装", "clothing"}, {"沙发", "sofa"}, {"珠宝", "jewelry"},
		{"咖啡", "coffee"}, {"手表", "watch"}, {"手机", "mobile phone"}, {"灯", "lighting"},
		{"宠物", "pet"}, {"电脑", "computer"}, {"鞋", "shoe"}, {"包", "bag"},
		{"香水", "perfume"}, {"口红", "lipstick"}, {"家具", "furniture"},
	}
}

// SearchKnowledge 执行多维硬过滤 + 确定性打分检索，并返回裁剪后的模型命中与前端溯源证据。
func SearchKnowledge(ctx context.Context, db *gorm.DB, input dto.SearchInput) (dto.SearchResult, error) {
	store := repository.NewStore(db)
	now := time.Now().UTC()
	limit := input.Limit
	if limit <= 0 {
		limit = 6
	}
	if limit > 10 {
		limit = 10
	}

	query := strings.TrimSpace(input.Query)
	queryLower := strings.ToLower(query)
	presetSet := normalizeSearchPresets(input.Presets)
	domain := strings.TrimSpace(input.Domain)

	// 先经 64,292 节点中英文行业品类树精准解析商品/行业归属与细分视觉创作方法。
	taxMatch := taxonomy.Resolve(query)
	category := strings.TrimSpace(strings.ToLower(input.Category))
	if category == "" {
		if taxMatch.Confidence != "unclassified" && taxMatch.Group != "" && taxMatch.Group != "general" {
			category = taxMatch.Group
		} else {
			category = inferCategory(queryLower)
		}
	}
	platform := strings.TrimSpace(strings.ToLower(input.Platform))
	if platform == "" {
		platform = inferPlatform(queryLower)
	}

	terms := extractSearchTerms(queryLower)

	// 1. 收集用户授权的私有知识库条目（严格按 owner_user_id 校验）。
	mentionedSet := toLowerSet(input.MentionedSourceIDs)
	pinnedSet := toLowerSet(input.PinnedSourceIDs)
	explicitSet := toLowerSet(input.ExplicitSourceIDs)

	requestedUserSourceIDs := mergeUniqueIDs(input.MentionedSourceIDs, input.PinnedSourceIDs, input.ExplicitSourceIDs)
	userSourceNames := map[string]string{}
	var userEntries []model.KnowledgeEntry
	if strings.TrimSpace(input.UserID) != "" && len(requestedUserSourceIDs) > 0 {
		validSources, err := store.ListActiveUserSourcesByIDs(ctx, input.UserID, requestedUserSourceIDs)
		if err != nil {
			return dto.SearchResult{}, err
		}
		validIDs := make([]string, 0, len(validSources))
		for _, src := range validSources {
			validIDs = append(validIDs, src.ID)
			userSourceNames[src.ID] = src.Name
		}
		if len(validIDs) > 0 {
			userEntries, err = store.ListUserEntriesBySourceIDs(ctx, input.UserID, validIDs, 200)
			if err != nil {
				return dto.SearchResult{}, err
			}
		}
	}

	// 2. 按需拉取系统有效候选条目。
	var sysEntries []model.KnowledgeEntry
	sysSourceNames := map[string]string{}
	if input.AutoSystem {
		var err error
		sysEntries, sysSourceNames, err = store.FetchSystemCandidates(ctx, now, category, terms)
		if err != nil {
			return dto.SearchResult{}, err
		}
	}

	// 3. 统一打分排序。
	type scoredEntry struct {
		entry      model.KnowledgeEntry
		sourceName string
		score      int
	}
	candidates := make([]scoredEntry, 0, len(userEntries)+len(sysEntries))

	for _, entry := range userEntries {
		score := scoreUserEntry(entry, queryLower, terms, mentionedSet, pinnedSet, explicitSet)
		candidates = append(candidates, scoredEntry{
			entry:      entry,
			sourceName: userSourceNames[entry.SourceID],
			score:      score,
		})
	}
	for _, entry := range sysEntries {
		if len(explicitSet) > 0 && !explicitSet[strings.ToLower(entry.SourceID)] && len(userEntries) == 0 && !input.AutoSystem {
			continue
		}
		score := scoreSystemEntry(entry, queryLower, terms, domain, category, platform, presetSet)
		if score <= 0 {
			continue
		}
		candidates = append(candidates, scoredEntry{
			entry:      entry,
			sourceName: sysSourceNames[entry.SourceID],
			score:      score,
		})
	}

	// 若启用系统知识库、智能自动或包含任一非短剧电商场景，且命中精准中英文行业品类，
	// 则自动注入对应细分行业创作剧本（低于 # 点名私有库，高于普通泛规则；仅单选 short_drama 时跳过）。
	if input.AutoSystem && allowsIndustryTaxonomyInjection(presetSet) && taxMatch.Confidence != "unclassified" && taxMatch.Node.ID != "" && taxMatch.Node.ID != "na" {
		taxGuidance := taxonomy.FormatGuidance(taxMatch)
		taxTitle := taxMatch.Node.Name + " · 行业品类创作方法"
		candidates = append(candidates, scoredEntry{
			entry: model.KnowledgeEntry{
				ID:              "taxonomy-method-" + taxMatch.Node.ID,
				SourceID:        "ks-builtin-taxonomy-router",
				Scope:           dto.ScopeSystem,
				KnowledgeDomain: "KB19",
				EntryType:       "industry_method",
				Title:           taxTitle,
				Summary:         truncateRunes(taxGuidance, SummaryRuneLimit),
				ContentJSON:     buildGuidanceContentJSON(taxGuidance),
				Category:        taxMatch.Group,
				PlatformsJSON:   "[]",
				TagsJSON:        "[]",
				TrustLevel:      dto.TrustFirstParty,
				ReviewStatus:    dto.ReviewApproved,
			},
			sourceName: "行业品类路由（Shopify 64,292 节点）",
			score:      44,
		})
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].entry.ID < candidates[j].entry.ID
	})

	// 4. 多样性均衡选取：同一知识域最多占 2 席（私有条目例外，最多占一半席位），避免单一类型刷屏。
	selected := make([]scoredEntry, 0, limit)
	domainBucket := map[string]int{}
	taxonomyCount := 0
	for _, cand := range candidates {
		if len(selected) >= limit {
			break
		}
		if cand.entry.Category == "taxonomy" {
			if taxonomyCount >= 1 {
				continue
			}
			taxonomyCount++
		}
		bucketKey := cand.entry.Scope + ":" + firstNonEmpty(cand.entry.KnowledgeDomain, cand.entry.EntryType)
		capForBucket := 2
		if cand.entry.Scope == dto.ScopeUser {
			capForBucket = max(2, limit/2)
		}
		if domainBucket[bucketKey] >= capForBucket {
			continue
		}
		domainBucket[bucketKey]++
		selected = append(selected, cand)
	}
	// 若均衡筛选后仍有空位，按高分补齐。
	if len(selected) < limit {
		used := make(map[string]bool, len(selected))
		for _, item := range selected {
			used[item.entry.ID] = true
		}
		for _, cand := range candidates {
			if len(selected) >= limit {
				break
			}
			if used[cand.entry.ID] {
				continue
			}
			if cand.entry.Category == "taxonomy" && taxonomyCount >= 2 {
				continue
			}
			if cand.entry.Category == "taxonomy" {
				taxonomyCount++
			}
			used[cand.entry.ID] = true
			selected = append(selected, cand)
		}
	}

	hits := make([]dto.SearchHit, 0, len(selected))
	evidence := make([]dto.EvidenceItem, 0, len(selected))
	for _, item := range selected {
		rawGuidance := extractGuidanceFromContentJSON(item.entry.ContentJSON, item.entry.Summary)
		guidance := truncateRunes(rawGuidance, PromptGuidanceRuneLimit)
		summary := strings.TrimSpace(item.entry.Summary)
		if summary == "" {
			summary = truncateRunes(rawGuidance, SummaryRuneLimit)
		}
		domLabel := DomainLabel(item.entry.KnowledgeDomain, item.entry.EntryType, item.entry.Scope)
		hits = append(hits, dto.SearchHit{
			ID:              item.entry.ID,
			SourceID:        item.entry.SourceID,
			SourceName:      item.sourceName,
			Scope:           item.entry.Scope,
			KnowledgeDomain: item.entry.KnowledgeDomain,
			DomainLabel:     domLabel,
			EntryType:       item.entry.EntryType,
			Title:           item.entry.Title,
			Guidance:        guidance,
			Summary:         summary,
			Category:        item.entry.Category,
			Platforms:       decodeStringSlice(item.entry.PlatformsJSON),
			TrustLevel:      item.entry.TrustLevel,
			Score:           item.score,
		})
		evidence = append(evidence, dto.EvidenceItem{
			ID:              item.entry.ID,
			Title:           item.entry.Title,
			Scope:           item.entry.Scope,
			SourceName:      item.sourceName,
			KnowledgeDomain: item.entry.KnowledgeDomain,
			DomainLabel:     domLabel,
			EntryType:       item.entry.EntryType,
			Summary:         summary,
			TrustLevel:      item.entry.TrustLevel,
		})
	}

	return dto.SearchResult{
		Hits:     hits,
		Evidence: evidence,
		Total:    len(hits),
	}, nil
}

func scoreUserEntry(entry model.KnowledgeEntry, queryLower string, terms []string, mentioned, pinned, explicit map[string]bool) int {
	score := 18
	srcKey := strings.ToLower(entry.SourceID)
	if mentioned[srcKey] {
		score += 48
	} else if explicit[srcKey] {
		score += 34
	} else if pinned[srcKey] {
		score += 26
	}
	titleLower := strings.ToLower(entry.Title)
	bodyLower := strings.ToLower(entry.Title + " " + entry.TagsJSON + " " + entry.ContentJSON)
	for _, term := range terms {
		if strings.Contains(titleLower, term) {
			score += 12
		} else if strings.Contains(bodyLower, term) {
			score += 4
		}
	}
	if queryLower != "" && strings.Contains(bodyLower, queryLower) {
		score += 8
	}
	return score
}

// normalizeSearchPresets 去空白、转小写去重，仅保留有效具名场景集合（未选场景传空切片即可）。
func normalizeSearchPresets(raw []string) map[string]bool {
	if len(raw) == 0 {
		return nil
	}
	set := make(map[string]bool, len(raw))
	for _, item := range raw {
		clean := strings.TrimSpace(strings.ToLower(item))
		switch clean {
		case dto.PresetEcommerceMain, dto.PresetEcommerceDetail, dto.PresetShortDrama:
			set[clean] = true
		}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}

// allowsIndustryTaxonomyInjection 判断当前场景集合是否允许注入 KB19 电商行业品类方法：
// 智能自动（空集合）或包含任一非 short_drama 场景时放行；仅单选 short_drama 时跳过。
func allowsIndustryTaxonomyInjection(presetSet map[string]bool) bool {
	if len(presetSet) == 0 {
		return true
	}
	for p := range presetSet {
		if p != dto.PresetShortDrama {
			return true
		}
	}
	return false
}

func scoreSystemEntry(entry model.KnowledgeEntry, queryLower string, terms []string, domain, category, platform string, presetSet map[string]bool) int {
	score := 2
	switch entry.TrustLevel {
	case dto.TrustFirstParty:
		score += 8
	case dto.TrustReviewedCommunity:
		score += 6
	case dto.TrustOfficialTaxonomy:
		score += 2
	}

	// 多场景并集软加权：正向加分取各已选场景 maxBoost（防共有规则重复累加），
	// 互斥域扣分仅在条目不属于任何已选场景目标域时生效（电商 + 短剧并选时互不扣分）。
	if len(presetSet) > 0 {
		maxBoost := 0
		hasEcom := presetSet[dto.PresetEcommerceMain] || presetSet[dto.PresetEcommerceDetail]
		hasShortDrama := presetSet[dto.PresetShortDrama]

		if presetSet[dto.PresetEcommerceMain] {
			if entry.EntryType == "platform_rule" || entry.EntryType == "photography" || entry.EntryType == "visual_style" || entry.EntryType == "quality_rule" {
				maxBoost = max(maxBoost, 8)
			}
		}
		if presetSet[dto.PresetEcommerceDetail] {
			if entry.EntryType == "detail_page_pattern" || entry.EntryType == "layout_pattern" || entry.EntryType == "copywriting_pattern" || entry.EntryType == "quality_rule" {
				maxBoost = max(maxBoost, 10)
			}
		}
		if hasShortDrama && entry.KnowledgeDomain == "short_drama" {
			maxBoost = max(maxBoost, 26)
		}
		score += maxBoost

		if hasEcom && !hasShortDrama {
			if entry.KnowledgeDomain == "short_drama" {
				score -= 12
			}
		} else if hasShortDrama && !hasEcom {
			if entry.KnowledgeDomain != "short_drama" && entry.KnowledgeDomain != "brand" && entry.KnowledgeDomain != "visual_style" && entry.EntryType != "visual_style" {
				score -= 12
			}
		}
	}

	if domain != "" && strings.EqualFold(entry.KnowledgeDomain, domain) {
		score += 10
	}
	if category != "" && category != "general" && strings.EqualFold(entry.Category, category) {
		score += 8
	}

	titleLower := strings.ToLower(entry.Title)
	platformsLower := strings.ToLower(entry.PlatformsJSON)
	bodyLower := strings.ToLower(entry.Title + " " + entry.TagsJSON + " " + entry.ContentJSON + " " + entry.PlatformsJSON)

	// 平台精准命中与跨平台反串台惩罚
	for _, aliases := range platformAliasGroups() {
		entryMatches := false
		reqMatches := false
		for _, alias := range aliases {
			a := strings.ToLower(alias)
			if strings.Contains(titleLower, a) || strings.Contains(platformsLower, `"`+a+`"`) {
				entryMatches = true
			}
			if platform == a || strings.Contains(queryLower, a) {
				reqMatches = true
			}
		}
		if entryMatches && reqMatches {
			score += 16
		} else if entryMatches && !reqMatches && entry.EntryType == "platform_rule" {
			score -= 14
		}
	}

	// 跨品类标题反串台扣分
	if category != "" && category != "general" {
		for otherCat, labels := range categoryTitleGuardMap() {
			if otherCat == category {
				continue
			}
			for _, label := range labels {
				if strings.Contains(entry.Title, label) && !strings.Contains(queryLower, strings.ToLower(label)) {
					score -= 10
				}
			}
		}
	}

	matchedTerm := 0
	for _, term := range terms {
		if strings.Contains(titleLower, term) {
			score += 12
			matchedTerm++
		} else if strings.Contains(bodyLower, term) {
			score += 3
			matchedTerm++
		}
	}
	if entry.Category == "taxonomy" && matchedTerm == 0 {
		return 0
	}
	return score
}

func inferCategory(queryLower string) string {
	for _, item := range categoryKeywordRules() {
		for _, word := range item.words {
			if strings.Contains(queryLower, word) {
				return item.category
			}
		}
	}
	return "general"
}

func inferPlatform(queryLower string) string {
	for _, aliases := range platformAliasGroups() {
		for _, alias := range aliases {
			if strings.Contains(queryLower, strings.ToLower(alias)) {
				return aliases[0]
			}
		}
	}
	return ""
}

func extractSearchTerms(queryLower string) []string {
	rawTokens := strings.FieldsFunc(queryLower, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == ',' || r == '，' || r == '。' || r == '、' || r == '/' || r == '；' || r == ';'
	})
	seen := map[string]bool{}
	terms := make([]string, 0, len(rawTokens)+8)
	add := func(t string) {
		clean := strings.TrimSpace(t)
		if len([]rune(clean)) < 2 || seen[clean] {
			return
		}
		seen[clean] = true
		terms = append(terms, clean)
	}
	for _, tok := range rawTokens {
		add(tok)
	}
	for _, item := range categoryKeywordRules() {
		for _, word := range item.words {
			if strings.Contains(queryLower, word) {
				add(word)
			}
		}
	}
	for _, aliases := range platformAliasGroups() {
		for _, alias := range aliases {
			if strings.Contains(queryLower, strings.ToLower(alias)) {
				add(strings.ToLower(alias))
				add(aliases[0])
			}
		}
	}
	for _, pair := range zhToEnTaxonomyPairs() {
		if strings.Contains(queryLower, pair.zh) {
			add(pair.zh)
			add(pair.en)
		}
	}
	for _, domainHint := range []string{"主图", "详情", "白底", "卖点", "海报", "多角度", "摄影", "布光", "留白", "短剧", "分镜", "角色", "质控", "品牌", "合规"} {
		if strings.Contains(queryLower, domainHint) {
			add(domainHint)
		}
	}
	return terms
}

func toLowerSet(items []string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, item := range items {
		if clean := strings.TrimSpace(strings.ToLower(item)); clean != "" {
			out[clean] = true
		}
	}
	return out
}

func mergeUniqueIDs(groups ...[]string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, 8)
	for _, group := range groups {
		for _, item := range group {
			clean := strings.TrimSpace(item)
			if clean == "" || seen[clean] {
				continue
			}
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out
}
