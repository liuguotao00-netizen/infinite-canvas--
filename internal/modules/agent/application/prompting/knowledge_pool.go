package prompting

import (
	"fmt"
	"regexp"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

var promptKnowledgeMentionPattern = regexp.MustCompile(`@\[knowledge:([A-Za-z0-9_.:-]+)\]`)

// FrozenKnowledgeState 是单次 Run 启动时冻结的知识库检索配置与轻量私有目录。
type FrozenKnowledgeState struct {
	Available          bool                              `json:"available,omitempty"`
	AutoSystem         bool                              `json:"autoSystem,omitempty"`
	Preset             string                            `json:"preset,omitempty"`
	PinnedSourceIDs    []string                          `json:"pinnedSourceIds,omitempty"`
	MentionedSourceIDs []string                          `json:"mentionedSourceIds,omitempty"`
	MountedCatalog     []agentdto.KnowledgeSourceSummary `json:"mountedCatalog,omitempty"`
	Hints              string                            `json:"hints,omitempty"`
}

// ExtractPromptKnowledgeMentions 提取用户输入正文中通过 `#` 点名产生的 @[knowledge:<sourceId>] 列表。
func ExtractPromptKnowledgeMentions(prompt string) []string {
	matches := promptKnowledgeMentionPattern.FindAllStringSubmatch(prompt, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		id := strings.TrimSpace(match[1])
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// BuildFrozenKnowledgeState 合并 Run 级配置、正文 # 点名与用户有效私有知识库，输出零正文污染的轻目录提示。
func BuildFrozenKnowledgeState(
	hasSystem bool,
	userSources []agentdto.KnowledgeSourceSummary,
	prompt string,
	cfg *agentdto.KnowledgeRunConfig,
) FrozenKnowledgeState {
	autoSystem := true
	preset := "auto"
	var pinnedReq, mentionedReq []string
	if cfg != nil {
		if cfg.AutoSystem != nil {
			autoSystem = *cfg.AutoSystem
		}
		if p := strings.TrimSpace(cfg.Preset); p != "" {
			preset = p
		}
		pinnedReq = cfg.PinnedSourceIDs
		mentionedReq = cfg.MentionedSourceIDs
	}

	byID := make(map[string]agentdto.KnowledgeSourceSummary, len(userSources))
	for _, src := range userSources {
		byID[src.ID] = src
	}

	pinned := filterValidKnowledgeIDs(byID, pinnedReq)
	mentioned := filterValidKnowledgeIDs(byID, append(append([]string(nil), mentionedReq...), ExtractPromptKnowledgeMentions(prompt)...))

	mountedMap := map[string]bool{}
	mountedCatalog := make([]agentdto.KnowledgeSourceSummary, 0, len(pinned)+len(mentioned))
	for _, id := range append(append([]string(nil), mentioned...), pinned...) {
		if mountedMap[id] {
			continue
		}
		mountedMap[id] = true
		if src, ok := byID[id]; ok {
			mountedCatalog = append(mountedCatalog, src)
		}
	}

	available := (autoSystem && hasSystem) || len(mountedCatalog) > 0
	var hintsBuilder strings.Builder
	if len(mountedCatalog) > 0 {
		hintsBuilder.WriteString("【本轮已挂载的私有知识库目录】\n")
		for _, src := range mountedCatalog {
			hintsBuilder.WriteString(fmt.Sprintf("- %s（sourceId=%s，领域=%s，共 %d 条）\n", src.Name, src.ID, src.Domain, src.EntryCount))
		}
		hintsBuilder.WriteString("涉及品牌规范、商品真实参数或角色设定时，请优先调用 knowledge_search 检索上述私有知识库，并严格遵守其中的真实事实与红线。")
	}

	return FrozenKnowledgeState{
		Available:          available,
		AutoSystem:         autoSystem && hasSystem,
		Preset:             preset,
		PinnedSourceIDs:    pinned,
		MentionedSourceIDs: mentioned,
		MountedCatalog:     mountedCatalog,
		Hints:              strings.TrimSpace(hintsBuilder.String()),
	}
}

func filterValidKnowledgeIDs(byID map[string]agentdto.KnowledgeSourceSummary, raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		id := strings.TrimSpace(item)
		if id == "" || seen[id] {
			continue
		}
		if _, ok := byID[id]; !ok {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
