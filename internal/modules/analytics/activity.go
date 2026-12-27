package analytics

import (
	"context"
	"log/slog"
	logsdto "mfncanvas/internal/modules/logs/dto"
	"strings"
)

type AnalyticsUserExtra struct {
	AgentMessages int
	CanvasDays    int
	Assets        int64
	Resources     int64
}

// AnalyticsPartitionStatus 表示附加指标分区的可用性与错误信息，供前端区分“0 值”和“查询失败”。
type AnalyticsPartitionStatus struct {
	Available bool   `json:"available"`
	Error     string `json:"error,omitempty"`
}

// AnalyticsExtrasStatus 聚合外围附加指标各分区的可用状态。
type AnalyticsExtrasStatus struct {
	AgentMessages AnalyticsPartitionStatus `json:"agentMessages"`
	CanvasDays    AnalyticsPartitionStatus `json:"canvasDays"`
	Assets        AnalyticsPartitionStatus `json:"assets"`
	Resources     AnalyticsPartitionStatus `json:"resources"`
}

// AnalyticsUserExtras 聚合用户侧扩展指标：文本/Agent 消息、画布活跃天数、素材数、资源数。
// 各分区独立查询：失败分区返回 available=false + error，不把失败伪装成 0，也不影响核心指标与其他分区。
func (a Service) AnalyticsUserExtras(ctx context.Context, filter logsdto.AnalyticsFilter, userIDs []string) (map[string]AnalyticsUserExtra, AnalyticsExtrasStatus) {
	if ctx == nil {
		ctx = context.Background()
	}
	result := map[string]AnalyticsUserExtra{}
	status := AnalyticsExtrasStatus{}
	ids := make([]string, 0, len(userIDs))
	seen := map[string]bool{}
	for _, id := range userIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		available := AnalyticsPartitionStatus{Available: true}
		status = AnalyticsExtrasStatus{AgentMessages: available, CanvasDays: available, Assets: available, Resources: available}
		return result, status
	}
	var messages, days, assets, resources map[string]int64
	messages, status.AgentMessages = collectExtra(ctx, a.Messages != nil, "消息", ids, func(batch []string) (map[string]int64, error) {
		return a.Messages(ctx, batch, filter.From, filter.To, filter.ChannelID)
	})
	days, status.CanvasDays = collectExtra(ctx, a.Days != nil, "画布", ids, func(batch []string) (map[string]int64, error) {
		return a.Days(ctx, batch, filter.From, filter.To, filter.Loc())
	})
	assets, status.Assets = collectExtra(ctx, a.Assets != nil, "素材", ids, func(batch []string) (map[string]int64, error) {
		return a.Assets(ctx, batch, filter.From, filter.To)
	})
	resources, status.Resources = collectExtra(ctx, a.Resources != nil, "资源", ids, func(batch []string) (map[string]int64, error) {
		return a.Resources(ctx, batch, filter.From, filter.To)
	})
	for _, id := range ids {
		result[id] = AnalyticsUserExtra{
			AgentMessages: int(messages[id]), CanvasDays: int(days[id]),
			Assets: assets[id], Resources: resources[id],
		}
	}
	return result, status
}

// analyticsExtrasBatchSize 是附加指标按用户 ID 分批查询的批量，避免 IN 列表过大。
const analyticsExtrasBatchSize = 500

// collectExtra 分批查询单个附加指标分区：全部批次成功后再一次性返回聚合结果，
// 中途任一批失败则整体丢弃局部数据并返回 available=false，防止返回体出现半污染数据。
// 失败时原始错误只写服务端日志，响应里仅返回脱敏文案，避免 DB 原文泄露。
func collectExtra(ctx context.Context, configured bool, label string, ids []string, load func([]string) (map[string]int64, error)) (map[string]int64, AnalyticsPartitionStatus) {
	if !configured {
		return nil, AnalyticsPartitionStatus{Error: label + "指标查询端口未配置"}
	}
	staged := make(map[string]int64, len(ids))
	for start := 0; start < len(ids); start += analyticsExtrasBatchSize {
		if err := ctx.Err(); err != nil {
			return nil, AnalyticsPartitionStatus{Error: label + "指标查询已取消"}
		}
		end := min(start+analyticsExtrasBatchSize, len(ids))
		loaded, err := load(ids[start:end])
		if err != nil {
			slog.Warn("运营分析附加指标查询失败", "partition", label, "err", err)
			return nil, AnalyticsPartitionStatus{Error: label + "指标暂时不可用"}
		}
		for id, value := range loaded {
			staged[id] = value
		}
	}
	return staged, AnalyticsPartitionStatus{Available: true}
}
