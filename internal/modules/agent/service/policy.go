package service

import (
	"encoding/json"
	"sync"

	"mfncanvas/internal/modules/agent/toolcatalog"
)

// AllowedToolCount 是服务端工具白名单数量（由统一工具目录派生）。
const AllowedToolCount = toolcatalog.ExpectedToolCount

// IsAllowedTool 是服务端工具白名单校验。
func IsAllowedTool(name string) bool {
	return toolcatalog.IsAllowed(name)
}

// IsReadOnlyTool 表示计入只读循环缓存与收敛的只读工具。
func IsReadOnlyTool(name string) bool {
	policy, ok := toolcatalog.PolicyFor(name)
	return ok && policy.ReadOnly
}

// IsPrepareTool 表示 KindPrepare 准备类工具：不修改画布也不扣生成费，仅产出临时视觉观察、文字识别准备或标注覆层。
func IsPrepareTool(name string) bool {
	policy, ok := toolcatalog.PolicyFor(name)
	return ok && policy.Prepare
}

// IsVisionTool 表示向模型交付真实画布图片画面的视觉准备工具。
func IsVisionTool(name string) bool {
	policy, ok := toolcatalog.PolicyFor(name)
	return ok && policy.Vision
}

// IsMediaTool 表示提交收费媒体任务的工具。
func IsMediaTool(name string) bool {
	policy, ok := toolcatalog.PolicyFor(name)
	return ok && policy.Billing
}

// IsWriteTool 表示修改画布或提交媒体任务的写入类工具。
func IsWriteTool(name string) bool {
	policy, ok := toolcatalog.PolicyFor(name)
	return ok && policy.Write
}

// IsAlwaysApproveTool 表示必须走逐笔媒体授权通道的工具：不得合并到普通画布写审批或批量；
// 请求审批模式等待人工确认，自动模式仅由服务端在正预算与硬上限内生成逐笔受限授权并记录来源。
func IsAlwaysApproveTool(name string) bool {
	policy, ok := toolcatalog.PolicyFor(name)
	return ok && policy.AlwaysApprove
}

// IsUndoableTool 表示其画布效果可以进入安全逆操作校验。
func IsUndoableTool(name string) bool {
	policy, ok := toolcatalog.PolicyFor(name)
	return ok && policy.Undoable
}

// CanvasReadCacheable 仅允许所有输入都由当前 Run 与同一画布版本决定的投影。
func CanvasReadCacheable(name string) bool {
	policy, ok := toolcatalog.PolicyFor(name)
	return ok && policy.ReadOnly && policy.CacheScope == "canvas_revision"
}

// ReadCache 在单次 Run 内缓存相同只读调用结果，并支持在重复读取后隐藏只读工具。
type ReadCache struct {
	mu       sync.Mutex
	entries  map[string]map[string]any
	reads    int
	hideRead bool
}

func NewReadCache() *ReadCache {
	return &ReadCache{entries: map[string]map[string]any{}}
}

func readCacheKey(name string, args map[string]any) string {
	raw, _ := json.Marshal(args)
	return name + ":" + string(raw)
}

// Replay 命中缓存时返回深拷贝结果与 true。
func (c *ReadCache) Replay(name string, args map[string]any) (map[string]any, bool) {
	if c == nil || !IsReadOnlyTool(name) {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key := readCacheKey(name, args)
	if item, ok := c.entries[key]; ok {
		return cloneMap(item), true
	}
	return nil, false
}

// Record 记录只读结果；同一只读工具累计调用 >= 6 后隐藏其余只读工具，防止循环读取。
func (c *ReadCache) Record(name string, args map[string]any, result map[string]any) {
	if c == nil || !IsReadOnlyTool(name) || result == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := result["ok"].(bool); !ok {
		return
	}
	if okValue, _ := result["ok"].(bool); !okValue {
		return
	}
	c.entries[readCacheKey(name, args)] = cloneMap(result)
	c.reads++
	if c.reads >= 6 {
		c.hideRead = true
	}
}

// Invalidate 清空缓存条目，供写操作后避免回放过期只读结果。
func (c *ReadCache) Invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries = map[string]map[string]any{}
	c.mu.Unlock()
}

func (c *ReadCache) ConsumeHideReadTools() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	hide := c.hideRead
	c.hideRead = false
	return hide
}

func cloneMap(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return input
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil {
		return input
	}
	return out
}

// MediaBudget 跟踪 Run 内已提交的生成任务数与视频累计秒数。
type MediaBudget struct {
	MaxTasks        int
	MaxVideoSeconds int
	UsedTasks       int
	UsedVideoSecs   int
}

func (b *MediaBudget) Allow(toolName string, seconds int) (bool, string) {
	if b == nil {
		return true, ""
	}
	if b.MaxTasks > 0 && b.UsedTasks >= b.MaxTasks {
		return false, "generation_budget_exceeded"
	}
	if b.MaxVideoSeconds > 0 && toolName == "generate_video" && seconds > 0 && b.UsedVideoSecs+seconds > b.MaxVideoSeconds {
		return false, "video_seconds_budget_exceeded"
	}
	return true, ""
}

func (b *MediaBudget) Commit(toolName string, seconds int) {
	if b == nil {
		return
	}
	b.UsedTasks++
	if toolName == "generate_video" && seconds > 0 {
		b.UsedVideoSecs += seconds
	}
}
