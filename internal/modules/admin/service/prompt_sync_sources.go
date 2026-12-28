package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	admindto "mfncanvas/internal/modules/admin/dto"
	kernel "mfncanvas/internal/platform/kernel"
)

const (
	promptSyncGithubRaw          = "https://raw.githubusercontent.com/"
	promptSyncSeedanceRepo       = "LearnPrompt/awesome-seedance"
	promptSyncMaxBytes     int64 = 32 << 20
	promptSyncMaxTitle           = 120
	promptSyncMaxPreview         = 160
	promptSyncMaxTags            = 6
)

func promptSyncYouMindRepos() []string {
	return []string{
		"YouMind-OpenLab/awesome-nano-banana-pro-prompts",
		"YouMind-OpenLab/awesome-gpt-image-2",
	}
}

var (
	reYouMindCategoryLink = regexp.MustCompile(`\[([^\]]+)\]\(https://youmind\.com/[^)]*\?categories=([a-z0-9-]+)\)`)
	reYouMindBlockSplit   = regexp.MustCompile(`\n### No\. \d+:`)
	reYouMindPrompt       = regexp.MustCompile(`#### 📝 提示词\s*\n+` + "```" + `[a-z]*\s*\n([\s\S]*?)\n` + "```")
	reYouMindImage        = regexp.MustCompile(`<img src="(https?:[^"]+)"`)
	reYouMindDescription  = regexp.MustCompile(`#### 📖 描述\s*\n+([\s\S]*?)\n+#### 📝 提示词`)
	reYouMindID           = regexp.MustCompile(`youmind\.com/[^)]*\?id=(\d+)`)
	reTemplateArg         = regexp.MustCompile(`\{argument name="[^"]*" default="([^"]*)"\}`)
	reWhitespace          = regexp.MustCompile(`\s+`)
)

type promptSyncFetchFunc func(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error)

type promptSyncBatch struct {
	upstream   int
	items      []admindto.Prompt
	categories map[string]string // code -> display name
}

func defaultPromptSyncFetch(client *http.Client, proxyPrefix string) promptSyncFetchFunc {
	return func(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
		if client == nil {
			return nil, fmt.Errorf("未配置外部提示词同步客户端")
		}
		targetURL := applyGithubProxy(rawURL, proxyPrefix)
		parsed, err := url.Parse(targetURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, fmt.Errorf("无效的拉取地址：%s", rawURL)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "mfncanvas-prompt-sync/1.0")
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("上游返回 HTTP %d", resp.StatusCode)
		}
		limited := io.LimitReader(resp.Body, maxBytes+1)
		data, err := io.ReadAll(limited)
		if err != nil {
			return nil, err
		}
		if int64(len(data)) > maxBytes {
			return nil, fmt.Errorf("响应体超过上限 %d 字节", maxBytes)
		}
		return data, nil
	}
}

func applyGithubProxy(rawURL, proxyPrefix string) string {
	prefix := strings.TrimSpace(proxyPrefix)
	if prefix == "" || !strings.HasPrefix(rawURL, promptSyncGithubRaw) {
		return rawURL
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return prefix + rawURL
}

// loadYouMindBatch 拉取并解析 YouMind 中文提示词仓库。
func loadYouMindBatch(ctx context.Context, fetch promptSyncFetchFunc) (promptSyncBatch, error) {
	result := promptSyncBatch{categories: map[string]string{}}
	seen := map[string]bool{}
	var lastErr error
	loadedAny := false

	for _, repo := range promptSyncYouMindRepos() {
		data, err := fetch(ctx, promptSyncGithubRaw+repo+"/main/README_zh.md", 8<<20)
		if err != nil {
			lastErr = err
			continue
		}
		loadedAny = true
		parseYouMindReadme(string(data), &result, seen)
	}
	if !loadedAny && lastErr != nil {
		return promptSyncBatch{}, lastErr
	}
	return result, nil
}

func parseYouMindReadme(markdown string, out *promptSyncBatch, seen map[string]bool) {
	categoryNames := map[string]string{}
	for _, match := range reYouMindCategoryLink.FindAllStringSubmatch(markdown, -1) {
		if len(match) >= 3 {
			label := cleanSyncText(match[1], 60)
			code := strings.TrimSpace(match[2])
			if code != "" && label != "" {
				categoryNames[code] = label
				out.categories[code] = label
			}
		}
	}
	blocks := reYouMindBlockSplit.Split(markdown, -1)
	if len(blocks) <= 1 {
		return
	}
	for _, block := range blocks[1:] {
		lines := strings.SplitN(block, "\n", 2)
		title := cleanSyncText(lines[0], promptSyncMaxTitle)
		promptMatch := reYouMindPrompt.FindStringSubmatch(block)
		if title == "" || len(promptMatch) < 2 {
			continue
		}
		promptText := strings.TrimSpace(reTemplateArg.ReplaceAllString(promptMatch[1], "$1"))
		if promptText == "" {
			continue
		}
		out.upstream++
		if !hasHanRune(promptText) && !hasHanRune(title) {
			continue
		}
		var rawID string
		if idMatch := reYouMindID.FindStringSubmatch(block); len(idMatch) >= 2 {
			rawID = "youmind-" + idMatch[1]
		} else {
			rawID = stablePromptID("youmind", title, promptText)
		}
		if seen[rawID] {
			continue
		}
		seen[rawID] = true

		coverURL := ""
		if imgMatch := reYouMindImage.FindStringSubmatch(block); len(imgMatch) >= 2 {
			coverURL = strings.TrimSpace(imgMatch[1])
		}
		preview := ""
		if descMatch := reYouMindDescription.FindStringSubmatch(block); len(descMatch) >= 2 {
			preview = cleanSyncText(descMatch[1], promptSyncMaxPreview)
		}
		if preview == "" {
			preview = cleanSyncText(promptText, promptSyncMaxPreview)
		}

		category := "YouMind"
		if catMatch := reYouMindCategoryLink.FindStringSubmatch(block); len(catMatch) >= 3 {
			code := strings.TrimSpace(catMatch[2])
			if name := categoryNames[code]; name != "" {
				category = name
			} else if code != "" {
				category = code
			}
		}
		out.categories[category] = category
		out.items = append(out.items, admindto.Prompt{
			ID:       rawID,
			Title:    title,
			CoverURL: coverURL,
			Prompt:   promptText,
			Tags:     []string{"YouMind"},
			Category: category,
			Preview:  preview,
		})
	}
}

type seedanceCaseItem struct {
	Slug       string   `json:"slug"`
	Title      string   `json:"title"`
	Summary    string   `json:"summary"`
	PosterURL  string   `json:"posterUrl"`
	PromptFull string   `json:"promptFull"`
	Tags       []string `json:"tags"`
}

// loadSeedanceBatch 拉取并解析 awesome-seedance 中文视频提示词案例。
func loadSeedanceBatch(ctx context.Context, fetch promptSyncFetchFunc) (promptSyncBatch, error) {
	data, err := fetch(ctx, promptSyncGithubRaw+promptSyncSeedanceRepo+"/main/data/cases.json", promptSyncMaxBytes)
	if err != nil {
		return promptSyncBatch{}, err
	}
	cases, err := decodeSeedanceCaseList(data)
	if err != nil {
		return promptSyncBatch{}, fmt.Errorf("解析 cases.json 失败：%w", err)
	}
	assignments := map[string]string{}
	if taxData, taxErr := fetch(ctx, promptSyncGithubRaw+promptSyncSeedanceRepo+"/main/data/case-taxonomy.json", 4<<20); taxErr == nil {
		var tax struct {
			Assignments map[string]string `json:"assignments"`
		}
		if json.Unmarshal(taxData, &tax) == nil && tax.Assignments != nil {
			assignments = tax.Assignments
		}
	}

	result := promptSyncBatch{categories: map[string]string{}}
	seen := map[string]bool{}
	for _, item := range cases {
		slug := strings.TrimSpace(item.Slug)
		title := cleanSyncText(item.Title, promptSyncMaxTitle)
		promptText := strings.TrimSpace(item.PromptFull)
		poster := strings.TrimSpace(item.PosterURL)
		if slug == "" || title == "" || promptText == "" || poster == "" || !hasHanRune(title) {
			continue
		}
		result.upstream++
		id := "seedance-" + slug
		if len(id) > 180 {
			id = stablePromptID("seedance", slug, title)
		}
		if seen[id] {
			continue
		}
		seen[id] = true

		category := strings.TrimSpace(assignments[slug])
		if category == "" {
			category = "视频灵感"
		}
		result.categories[category] = category
		preview := cleanSyncText(item.Summary, promptSyncMaxPreview)
		if preview == "" || !hasHanRune(preview) {
			preview = cleanSyncText(promptText, promptSyncMaxPreview)
		}
		result.items = append(result.items, admindto.Prompt{
			ID:       id,
			Title:    title,
			CoverURL: poster,
			Prompt:   promptText,
			Tags:     normalizeSyncTags(item.Tags, "Seedance"),
			Category: category,
			Preview:  preview,
		})
	}
	return result, nil
}

func decodeSeedanceCaseList(data []byte) ([]seedanceCaseItem, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var list []seedanceCaseItem
		return list, json.Unmarshal(trimmed, &list)
	}
	var wrapped struct {
		Cases []seedanceCaseItem `json:"cases"`
	}
	return wrapped.Cases, json.Unmarshal(trimmed, &wrapped)
}

type customJSONPromptItem struct {
	ID          string   `json:"id"`
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Name        string   `json:"name"`
	Prompt      string   `json:"prompt"`
	PromptFull  string   `json:"promptFull"`
	Content     string   `json:"content"`
	CoverURL    string   `json:"coverUrl"`
	PosterURL   string   `json:"posterUrl"`
	Image       string   `json:"image"`
	Category    string   `json:"category"`
	Tags        []string `json:"tags"`
	Preview     string   `json:"preview"`
	Summary     string   `json:"summary"`
	Description string   `json:"description"`
}

// loadCustomJSONBatch 拉取并解析管理员配置的自定义 JSON URL 提示词源。
func loadCustomJSONBatch(ctx context.Context, src admindto.PromptSyncCustomSource, fetch promptSyncFetchFunc) (promptSyncBatch, error) {
	data, err := fetch(ctx, src.URL, promptSyncMaxBytes)
	if err != nil {
		return promptSyncBatch{}, err
	}
	rawItems, err := decodeCustomJSONPromptList(data)
	if err != nil {
		return promptSyncBatch{}, fmt.Errorf("解析 JSON 失败：%w", err)
	}
	result := promptSyncBatch{categories: map[string]string{}}
	seen := map[string]bool{}
	fallbackCategory := strings.TrimSpace(src.Name)
	if fallbackCategory == "" {
		fallbackCategory = "外部导入"
	}
	for _, item := range rawItems {
		title := cleanSyncText(kernel.FirstNonEmpty(item.Title, item.Name), promptSyncMaxTitle)
		promptText := strings.TrimSpace(kernel.FirstNonEmpty(item.Prompt, item.PromptFull, item.Content))
		if title == "" || promptText == "" {
			continue
		}
		result.upstream++
		rawKey := strings.TrimSpace(kernel.FirstNonEmpty(item.ID, item.Slug))
		var id string
		if rawKey != "" {
			id = fmt.Sprintf("ext-%s-%s", src.ID, rawKey)
			if len(id) > 180 {
				id = stablePromptID("ext-"+src.ID, rawKey, title)
			}
		} else {
			id = stablePromptID("ext-"+src.ID, title, promptText)
		}
		if seen[id] {
			continue
		}
		seen[id] = true

		category := strings.TrimSpace(item.Category)
		if category == "" || category == "全部" || strings.EqualFold(category, "all") {
			category = fallbackCategory
		}
		result.categories[category] = category
		preview := cleanSyncText(kernel.FirstNonEmpty(item.Preview, item.Summary, item.Description, promptText), promptSyncMaxPreview)
		result.items = append(result.items, admindto.Prompt{
			ID:       id,
			Title:    title,
			CoverURL: strings.TrimSpace(kernel.FirstNonEmpty(item.CoverURL, item.PosterURL, item.Image)),
			Prompt:   promptText,
			Tags:     normalizeSyncTags(item.Tags, src.Name),
			Category: category,
			Preview:  preview,
		})
	}
	return result, nil
}

func decodeCustomJSONPromptList(data []byte) ([]customJSONPromptItem, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var list []customJSONPromptItem
		return list, json.Unmarshal(trimmed, &list)
	}
	var wrapped struct {
		Items   []customJSONPromptItem `json:"items"`
		Prompts []customJSONPromptItem `json:"prompts"`
		Cases   []customJSONPromptItem `json:"cases"`
		Data    []customJSONPromptItem `json:"data"`
	}
	if err := json.Unmarshal(trimmed, &wrapped); err != nil {
		return nil, err
	}
	switch {
	case len(wrapped.Items) > 0:
		return wrapped.Items, nil
	case len(wrapped.Prompts) > 0:
		return wrapped.Prompts, nil
	case len(wrapped.Cases) > 0:
		return wrapped.Cases, nil
	default:
		return wrapped.Data, nil
	}
}

func stablePromptID(prefix, a, b string) string {
	sum := sha256.Sum256([]byte(prefix + "\x00" + a + "\x00" + b))
	return prefix + "-" + hex.EncodeToString(sum[:8])
}

func cleanSyncText(raw string, maxRunes int) string {
	text := strings.TrimSpace(reWhitespace.ReplaceAllString(raw, " "))
	runes := []rune(text)
	if len(runes) > maxRunes {
		return strings.TrimSpace(string(runes[:maxRunes]))
	}
	return text
}

func hasHanRune(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func normalizeSyncTags(tags []string, fallback string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, promptSyncMaxTags)
	for _, tag := range tags {
		t := cleanSyncText(tag, 32)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
		if len(out) >= promptSyncMaxTags {
			break
		}
	}
	if len(out) == 0 && strings.TrimSpace(fallback) != "" {
		out = append(out, cleanSyncText(fallback, 32))
	}
	return out
}
