package effectiveinput

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Candidate 是画布节点的候选输入投影；角色、顺序与去重由统一规则计算，不信任客户端旁路字段。
type Candidate struct {
	NodeID      string `json:"nodeId,omitempty"`
	ResourceID  string `json:"resourceId,omitempty"`
	Kind        string `json:"kind"`
	Label       string `json:"label,omitempty"`
	Role        string `json:"role,omitempty"`
	Resolution  string `json:"resolution,omitempty"`
	Order       *int   `json:"order,omitempty"`
	Title       string `json:"title,omitempty"`
	StorageKey  string `json:"storageKey,omitempty"`
	URL         string `json:"url,omitempty"`
	DataURL     string `json:"dataUrl,omitempty"`
	Text        string `json:"text,omitempty"`
	SourceIndex int    `json:"sourceIndex,omitempty"`
}

// Binding 对应 GenerationSpec.referenceBindings 的已确认引用合同。
type Binding struct {
	ID          string `json:"id"`
	NodeID      string `json:"nodeId,omitempty"`
	ResourceID  string `json:"resourceId,omitempty"`
	TransientID string `json:"transientId,omitempty"`
	MediaType   string `json:"mediaType"`
	Role        string `json:"role"`
	Order       int    `json:"order"`
	Resolution  string `json:"resolution"`
}

type Spec struct {
	Version           int       `json:"version"`
	Mode              string    `json:"mode"`
	Prompt            string    `json:"prompt"`
	Options           any       `json:"options"`
	TextInputMode     string    `json:"textInputMode"`
	ReferenceBindings []Binding `json:"referenceBindings"`
}

type Request struct {
	Prompt             string      `json:"prompt"`
	Candidates         []Candidate `json:"candidates"`
	Spec               *Spec       `json:"spec,omitempty"`
	FirstFrameNodeID   string      `json:"firstFrameNodeId,omitempty"`
	LastFrameNodeID    string      `json:"lastFrameNodeId,omitempty"`
	VideoReferenceMode string      `json:"videoReferenceMode,omitempty"`
}

type Reference struct {
	BindingID   string `json:"bindingId"`
	Role        string `json:"role"`
	Kind        string `json:"kind"`
	Order       int    `json:"order"`
	Resolution  string `json:"resolution"`
	Origin      string `json:"origin"`
	NodeID      string `json:"nodeId,omitempty"`
	ResourceID  string `json:"resourceId,omitempty"`
	StorageKey  string `json:"storageKey,omitempty"`
	URL         string `json:"url,omitempty"`
	Text        string `json:"text,omitempty"`
	SourceIndex int    `json:"-"`
}

type Issue struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	BindingID string `json:"bindingId,omitempty"`
	NodeID    string `json:"nodeId,omitempty"`
}

type Counts struct {
	Image int `json:"image"`
	Video int `json:"video"`
	Audio int `json:"audio"`
	Text  int `json:"text"`
}

type Result struct {
	References []Reference `json:"references"`
	FirstFrame *Reference  `json:"firstFrame,omitempty"`
	LastFrame  *Reference  `json:"lastFrame,omitempty"`
	Counts     Counts      `json:"counts"`
	Issues     []Issue     `json:"issues"`
}

var mentionPattern = regexp.MustCompile(`@\[node:([^\]]+)\]|@(图片|视频|音频|文本)([1-9]\d*)`)

func labelPrefix(kind string) string {
	switch kind {
	case "image":
		return "图片"
	case "video":
		return "视频"
	case "audio":
		return "音频"
	default:
		return "文本"
	}
}

func normalizeResourceID(value string) string {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "resource:") {
		return raw
	}
	return "resource:" + raw
}

func stableResourceKey(candidate Candidate) string {
	if candidate.Kind == "text" {
		return ""
	}
	if key := normalizeResourceID(candidate.ResourceID); key != "" {
		return key
	}
	return normalizeResourceID(candidate.StorageKey)
}

func hasPayload(candidate Candidate) bool {
	if candidate.Kind == "text" {
		return strings.TrimSpace(candidate.Text) != ""
	}
	return strings.TrimSpace(candidate.URL) != "" || strings.TrimSpace(candidate.StorageKey) != "" || strings.TrimSpace(candidate.DataURL) != ""
}

func roleAllowed(kind, role string) bool {
	switch role {
	case "source-text":
		return kind == "text"
	case "first-frame", "last-frame", "mask":
		return kind == "image"
	default:
		return true
	}
}

func resolveRole(candidate Candidate, binding *Binding, firstID, lastID string) string {
	if binding != nil {
		return binding.Role
	}
	if candidate.Role != "" {
		return candidate.Role
	}
	if candidate.Kind == "image" && candidate.NodeID != "" {
		if candidate.NodeID == firstID {
			return "first-frame"
		}
		if candidate.NodeID == lastID {
			return "last-frame"
		}
	}
	if candidate.Kind == "text" {
		return "source-text"
	}
	return "reference"
}

func candidateLabelMap(candidates []Candidate) map[string]Candidate {
	counts := map[string]int{}
	byLabel := map[string]Candidate{}
	for _, candidate := range candidates {
		index := counts[candidate.Kind]
		counts[candidate.Kind] = index + 1
		label := strings.TrimPrefix(strings.TrimSpace(candidate.Label), "@")
		if label == "" {
			label = labelPrefix(candidate.Kind) + strconv.Itoa(index+1)
		}
		if _, exists := byLabel[label]; !exists {
			byLabel[label] = candidate
		}
	}
	return byLabel
}

type mention struct {
	token  string
	nodeID string
	label  string
	index  int
}

func scanMentions(prompt string, candidates []Candidate) ([]mention, []mention, bool) {
	byLabel := candidateLabelMap(candidates)
	nodeIDs := map[string]bool{}
	for _, candidate := range candidates {
		if candidate.NodeID != "" {
			nodeIDs[candidate.NodeID] = true
		}
	}
	matches := mentionPattern.FindAllStringSubmatchIndex(prompt, -1)
	mentions := make([]mention, 0, len(matches))
	unresolved := []mention{}
	for _, match := range matches {
		token := prompt[match[0]:match[1]]
		item := mention{token: token, index: match[0]}
		if match[2] >= 0 {
			item.nodeID = prompt[match[2]:match[3]]
			if nodeIDs[item.nodeID] {
				mentions = append(mentions, item)
			} else {
				unresolved = append(unresolved, item)
			}
			continue
		}
		item.label = prompt[match[4]:match[5]] + prompt[match[6]:match[7]]
		if _, exists := byLabel[item.label]; exists {
			mentions = append(mentions, item)
		} else {
			unresolved = append(unresolved, item)
		}
	}
	sort.SliceStable(mentions, func(i, j int) bool { return mentions[i].index < mentions[j].index })
	return mentions, unresolved, len(mentions) > 0 || len(unresolved) > 0
}

func matchingCandidate(candidates []Candidate, binding Binding) *Candidate {
	resourceID := normalizeResourceID(binding.ResourceID)
	for index := range candidates {
		candidate := &candidates[index]
		if binding.NodeID != "" && candidate.NodeID == binding.NodeID {
			return candidate
		}
		if resourceID != "" {
			key := candidate.ResourceID
			if key == "" {
				key = candidate.StorageKey
			}
			if normalizeResourceID(key) == resourceID {
				return candidate
			}
		}
	}
	return nil
}

func identityOf(reference Reference) string {
	if reference.ResourceID != "" {
		return reference.ResourceID
	}
	if reference.StorageKey != "" {
		return reference.StorageKey
	}
	if reference.NodeID != "" {
		return reference.NodeID
	}
	return reference.BindingID
}

func buildReference(candidate Candidate, bindingID, role string, order int, resolution, origin string) Reference {
	return Reference{
		BindingID:   bindingID,
		Role:        role,
		Kind:        candidate.Kind,
		Order:       order,
		Resolution:  resolution,
		Origin:      origin,
		NodeID:      candidate.NodeID,
		ResourceID:  stableResourceKey(candidate),
		StorageKey:  candidate.StorageKey,
		URL:         candidate.URL,
		Text:        candidate.Text,
		SourceIndex: candidate.SourceIndex,
	}
}

// Resolve 与前端 resolveGenerationInputs 使用同一规则解析角色、顺序、去重、首尾帧、蒙版与视频模式。
func Resolve(request Request) Result {
	prompt := request.Prompt
	candidates := request.Candidates
	references := make([]Reference, 0, len(candidates))
	issues := []Issue{}
	seen := map[string]bool{}

	push := func(candidate Candidate, bindingID, role string, order int, resolution, origin string) {
		reference := buildReference(candidate, bindingID, role, order, resolution, origin)
		key := reference.Role + ":" + identityOf(reference)
		if seen[key] {
			return
		}
		seen[key] = true
		references = append(references, reference)
	}

	if request.Spec != nil && len(request.Spec.ReferenceBindings) > 0 {
		bindings := append([]Binding(nil), request.Spec.ReferenceBindings...)
		sort.SliceStable(bindings, func(i, j int) bool { return bindings[i].Order < bindings[j].Order })
		orders := map[int]bool{}
		for _, binding := range bindings {
			if orders[binding.Order] {
				issues = append(issues, Issue{Code: "duplicate-binding-order", Message: "引用顺序重复", BindingID: binding.ID})
				continue
			}
			orders[binding.Order] = true
			candidate := matchingCandidate(candidates, binding)
			if candidate == nil {
				issues = append(issues, Issue{Code: "missing-binding-source", Message: "引用的来源资源不可用", BindingID: binding.ID, NodeID: binding.NodeID})
				continue
			}
			if !roleAllowed(candidate.Kind, binding.Role) || candidate.Kind != binding.MediaType {
				issues = append(issues, Issue{Code: "invalid-role", Message: "引用的角色与资源类型不匹配", BindingID: binding.ID, NodeID: candidate.NodeID})
				continue
			}
			if !hasPayload(*candidate) {
				code := "missing-media"
				message := "引用的媒体原件不可用"
				if candidate.Kind == "text" {
					code, message = "missing-text", "引用的文本为空"
				}
				issues = append(issues, Issue{Code: code, Message: message, BindingID: binding.ID, NodeID: candidate.NodeID})
				continue
			}
			push(*candidate, binding.ID, binding.Role, binding.Order, binding.Resolution, "binding")
		}
	} else {
		mentions, unresolved, hasExplicit := scanMentions(prompt, candidates)
		for _, item := range unresolved {
			issues = append(issues, Issue{Code: "unresolved-mention", Message: "提示词中的引用没有对应的画布资源", NodeID: item.nodeID})
		}
		type selected struct {
			candidate Candidate
			origin    string
		}
		chosen := []selected{}
		if hasExplicit {
			byLabel := candidateLabelMap(candidates)
			for _, item := range mentions {
				var candidate *Candidate
				if item.nodeID != "" {
					for index := range candidates {
						if candidates[index].NodeID == item.nodeID {
							candidate = &candidates[index]
							break
						}
					}
				} else if found, ok := byLabel[item.label]; ok {
					copy := found
					candidate = &copy
				}
				if candidate == nil {
					continue
				}
				duplicate := false
				for _, current := range chosen {
					if current.candidate.NodeID == candidate.NodeID && current.candidate.ResourceID == candidate.ResourceID {
						duplicate = true
						break
					}
				}
				if !duplicate {
					chosen = append(chosen, selected{candidate: *candidate, origin: "mention"})
				}
			}
		} else {
			for _, candidate := range candidates {
				chosen = append(chosen, selected{candidate: candidate, origin: "connection"})
			}
		}
		for index, item := range chosen {
			role := resolveRole(item.candidate, nil, request.FirstFrameNodeID, request.LastFrameNodeID)
			if !roleAllowed(item.candidate.Kind, role) {
				issues = append(issues, Issue{Code: "invalid-role", Message: "引用的角色与资源类型不匹配", NodeID: item.candidate.NodeID})
				continue
			}
			if !hasPayload(item.candidate) {
				code, message := "missing-media", "引用的媒体原件不可用"
				if item.candidate.Kind == "text" {
					code, message = "missing-text", "引用的文本为空"
				}
				issues = append(issues, Issue{Code: code, Message: message, NodeID: item.candidate.NodeID})
				continue
			}
			order := index
			if item.candidate.Order != nil {
				order = *item.candidate.Order
			}
			bindingID := "ref:" + strconv.Itoa(index+1)
			if item.candidate.NodeID != "" {
				bindingID = "ref:" + item.candidate.NodeID
			}
			resolution := item.candidate.Resolution
			if resolution == "" {
				resolution = "latest"
			}
			push(item.candidate, bindingID, role, order, resolution, item.origin)
		}
	}

	accepted := make([]Reference, 0, len(references))
	for _, reference := range references {
		if request.VideoReferenceMode == "text" || request.VideoReferenceMode == "frames" {
			isText := reference.Kind == "text" || reference.Role == "source-text"
			isFrame := reference.Role == "first-frame" || reference.Role == "last-frame"
			allowed := isText
			if request.VideoReferenceMode == "frames" {
				allowed = isText || isFrame
			}
			if !allowed {
				issues = append(issues, Issue{Code: "input-not-allowed", Message: "当前视频模式不接受该引用", NodeID: reference.NodeID})
				continue
			}
		}
		accepted = append(accepted, reference)
	}
	sort.SliceStable(accepted, func(i, j int) bool { return accepted[i].Order < accepted[j].Order })
	var firstFrame, lastFrame *Reference
	for index := range accepted {
		reference := &accepted[index]
		if reference.Role == "first-frame" && firstFrame == nil {
			firstFrame = reference
		}
		if reference.Role == "last-frame" && lastFrame == nil {
			lastFrame = reference
		}
	}
	counts := Counts{}
	for _, reference := range accepted {
		switch reference.Kind {
		case "image":
			counts.Image++
		case "video":
			counts.Video++
		case "audio":
			counts.Audio++
		case "text":
			counts.Text++
		}
	}
	return Result{References: accepted, FirstFrame: firstFrame, LastFrame: lastFrame, Counts: counts, Issues: issues}
}
