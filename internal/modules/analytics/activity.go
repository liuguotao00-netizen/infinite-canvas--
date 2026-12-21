package analytics

import (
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
func (a Service) AnalyticsUserExtras(filter logsdto.AnalyticsFilter, userIDs []string) (map[string]AnalyticsUserExtra, AnalyticsExtrasStatus) {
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
	if a.Messages == nil {
		status.AgentMessages = AnalyticsPartitionStatus{Error: "消息指标查询端口未配置"}
	} else if loaded, err := a.Messages(ids, filter.From, filter.To, filter.ChannelID); err != nil {
		status.AgentMessages = AnalyticsPartitionStatus{Error: err.Error()}
	} else {
		messages = loaded
		status.AgentMessages = AnalyticsPartitionStatus{Available: true}
	}
	if a.Days == nil {
		status.CanvasDays = AnalyticsPartitionStatus{Error: "画布指标查询端口未配置"}
	} else if loaded, err := a.Days(ids, filter.From, filter.To, filter.Loc()); err != nil {
		status.CanvasDays = AnalyticsPartitionStatus{Error: err.Error()}
	} else {
		days = loaded
		status.CanvasDays = AnalyticsPartitionStatus{Available: true}
	}
	if a.Assets == nil {
		status.Assets = AnalyticsPartitionStatus{Error: "素材指标查询端口未配置"}
	} else if loaded, err := a.Assets(ids, filter.From, filter.To); err != nil {
		status.Assets = AnalyticsPartitionStatus{Error: err.Error()}
	} else {
		assets = loaded
		status.Assets = AnalyticsPartitionStatus{Available: true}
	}
	if a.Resources == nil {
		status.Resources = AnalyticsPartitionStatus{Error: "资源指标查询端口未配置"}
	} else if loaded, err := a.Resources(ids, filter.From, filter.To); err != nil {
		status.Resources = AnalyticsPartitionStatus{Error: err.Error()}
	} else {
		resources = loaded
		status.Resources = AnalyticsPartitionStatus{Available: true}
	}
	for _, id := range ids {
		result[id] = AnalyticsUserExtra{
			AgentMessages: int(messages[id]), CanvasDays: int(days[id]),
			Assets: assets[id], Resources: resources[id],
		}
	}
	return result, status
}
