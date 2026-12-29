package tools

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

const (
	skillEntryPath          = "SKILL.md"
	skillSearchTokenMax     = 8
	skillSearchGramMax      = 56
	skillSearchDefaultLimit = 8
	skillSearchMaxLimit     = 20
	skillSearchSnippetRunes = 120
	skillSearchCardBudget   = 40
)

// skillSearch 对本轮冻结技能池执行纯内存渐进检索（支持中文单字与重叠 2-gram 展开、三档加权打分与卡片预算裁剪），
// 永不内联 SKILL.md 正文，命中后引导模型按需调用 read_skill_file 读取。
func (r *Registry) skillSearch(execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	query := stringArg(args, "query")
	limit := skillSearchDefaultLimit
	if v, ok := intArg(args, "limit"); ok && v > 0 {
		limit = v
	}
	if limit > skillSearchMaxLimit {
		limit = skillSearchMaxLimit
	}
	return searchFrozenSkillPool(execCtx.SkillPool, query, limit), false, nil
}

func searchFrozenSkillPool(pool []agentdto.SkillCatalogEntry, keyword string, limit int) map[string]any {
	keyword = strings.TrimSpace(keyword)
	if len(pool) == 0 {
		return map[string]any{"ok": true, "query": keyword, "skills": []map[string]any{}, "total": 0}
	}
	tokens := skillSearchTokens(keyword)
	type scoredSkill struct {
		entry           agentdto.SkillCatalogEntry
		score           int
		recommendedPath string
		cards           []string
	}
	matches := make([]scoredSkill, 0, len(pool))
	for _, entry := range pool {
		cards := skillCardPaths(entry)
		if len(tokens) == 0 {
			matches = append(matches, scoredSkill{entry: entry, score: 1, recommendedPath: skillEntryPath, cards: cards})
			continue
		}
		score, recPath := scoreSkillEntry(entry, cards, tokens)
		if score <= 0 {
			continue
		}
		matches = append(matches, scoredSkill{entry: entry, score: score, recommendedPath: recPath, cards: cards})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].entry.Name < matches[j].entry.Name
	})
	total := len(matches)
	if len(matches) > limit {
		matches = matches[:limit]
	}

	remainingCards := skillSearchCardBudget
	items := make([]map[string]any, 0, len(matches))
	for _, m := range matches {
		files := make([]string, 0, len(m.cards)+1)
		files = append(files, skillEntryPath)
		if remainingCards > 0 && len(m.cards) > 0 {
			take := len(m.cards)
			if take > remainingCards {
				take = remainingCards
			}
			files = append(files, m.cards[:take]...)
			remainingCards -= take
		}
		item := map[string]any{
			"skillId":         m.entry.ID,
			"name":            m.entry.Name,
			"source":          m.entry.Source,
			"snippet":         skillSnippet(m.entry.Description, tokens),
			"recommendedPath": m.recommendedPath,
			"files":           files,
		}
		items = append(items, item)
	}
	return map[string]any{
		"ok":     true,
		"query":  keyword,
		"skills": items,
		"total":  total,
	}
}

func skillSearchTokens(keyword string) []string {
	tokens := make([]string, 0, skillSearchTokenMax)
	seen := make(map[string]bool, skillSearchTokenMax)
	addToken := func(token string) {
		if seen[token] {
			return
		}
		seen[token] = true
		tokens = append(tokens, token)
	}
	fields := 0
	for _, raw := range strings.FieldsFunc(keyword, isSkillTokenSeparator) {
		if fields >= skillSearchTokenMax {
			break
		}
		token := strings.ToLower(strings.TrimSpace(raw))
		first, size := utf8.DecodeRuneInString(token)
		singleHan := size == len(token) && unicode.Is(unicode.Han, first)
		if (!singleHan && utf8.RuneCountInString(token) < 2) || seen[token] {
			continue
		}
		fields++
		addToken(token)
		runes := []rune(token)
		if singleHan || !containsHanRune(runes) {
			continue
		}
		for i := 0; i+1 < len(runes) && len(tokens) < skillSearchTokenMax+skillSearchGramMax; i++ {
			addToken(string(runes[i : i+2]))
		}
	}
	return tokens
}

func containsHanRune(runes []rune) bool {
	for _, r := range runes {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func isSkillTokenSeparator(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune(",，、。;；:：/\\|()（）[]【】{}<>\"'“”‘’!！?？+*&", r)
}

func skillCardSlug(path string) string {
	base := path
	if at := strings.LastIndex(base, "/"); at >= 0 {
		base = base[at+1:]
	}
	for _, ext := range []string{".md", ".markdown", ".txt", ".py", ".json"} {
		if strings.HasSuffix(strings.ToLower(base), ext) {
			base = base[:len(base)-len(ext)]
			break
		}
	}
	return strings.ToLower(base)
}

func skillCardPaths(entry agentdto.SkillCatalogEntry) []string {
	if len(entry.FilePaths) == 0 {
		return nil
	}
	paths := make([]string, 0, len(entry.FilePaths))
	for _, p := range entry.FilePaths {
		if strings.EqualFold(p, skillEntryPath) || strings.HasPrefix(p, "scripts/tests/") {
			continue
		}
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}

// scoreSkillEntry 三档加权打分：附属卡片文件名命中 4 分 > 技能名 3 分 > 描述 2 分。
func scoreSkillEntry(entry agentdto.SkillCatalogEntry, cards []string, tokens []string) (int, string) {
	if len(tokens) == 0 {
		return 0, skillEntryPath
	}
	name := strings.ToLower(entry.Name)
	desc := strings.ToLower(entry.Description)
	score := 0
	for _, token := range tokens {
		switch {
		case strings.Contains(name, token):
			score += 3
		case strings.Contains(desc, token):
			score += 2
		}
	}
	bestCard := ""
	bestCardScore := 0
	for _, card := range cards {
		slug := skillCardSlug(card)
		hit := 0
		for _, token := range tokens {
			if strings.Contains(slug, token) {
				hit += 4
			}
		}
		if hit > bestCardScore {
			bestCardScore = hit
			bestCard = card
		}
	}
	score += bestCardScore
	if bestCard != "" {
		return score, bestCard
	}
	return score, skillEntryPath
}

func runeIndexFold(hay, needle []rune) int {
	if len(needle) == 0 || len(needle) > len(hay) {
		return -1
	}
	for i := 0; i+len(needle) <= len(hay); i++ {
		matched := true
		for j := range needle {
			if unicode.ToLower(hay[i+j]) != unicode.ToLower(needle[j]) {
				matched = false
				break
			}
		}
		if matched {
			return i
		}
	}
	return -1
}

func skillSnippet(description string, tokens []string) string {
	description = strings.TrimSpace(description)
	if description == "" {
		return ""
	}
	runes := []rune(description)
	if len(runes) <= skillSearchSnippetRunes {
		return description
	}
	if len(tokens) == 0 {
		return strings.TrimSpace(string(runes[:skillSearchSnippetRunes])) + "…"
	}
	hit := -1
	for _, token := range tokens {
		if at := runeIndexFold(runes, []rune(strings.ToLower(token))); at >= 0 && (hit < 0 || at < hit) {
			hit = at
		}
	}
	if hit < 0 {
		return strings.TrimSpace(string(runes[:skillSearchSnippetRunes])) + "…"
	}
	start := hit - skillSearchSnippetRunes/3
	if start < 0 {
		start = 0
	}
	end := start + skillSearchSnippetRunes
	if end > len(runes) {
		end = len(runes)
	}
	snippet := strings.TrimSpace(string(runes[start:end]))
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(runes) {
		snippet += "…"
	}
	return snippet
}
