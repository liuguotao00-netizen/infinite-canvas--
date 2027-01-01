package audit

import (
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"mfncanvas/internal/platform/kernel"
)

func newID(prefix string) string {
	return prefix + "-" + uuid.NewString()
}

// TargetType 是管理端审计事件 target_type 列的权威强类型枚举，覆盖全仓全部审计写入点。
type TargetType string

const (
	TargetTypeAPICallLog               TargetType = "api_call_log"
	TargetTypeBannerAnnouncement       TargetType = "banner_announcement"
	TargetTypeBillingOrder             TargetType = "billing_order"
	TargetTypeCapabilityTemplate       TargetType = "capability_template"
	TargetTypeChannelModel             TargetType = "channel_model"
	TargetTypeClientDiagnosticReport   TargetType = "client_diagnostic_report"
	TargetTypeGatewayPolicy            TargetType = "gateway_policy"
	TargetTypeKnowledgeEntry           TargetType = "knowledge_entry"
	TargetTypeKnowledgeSource          TargetType = "knowledge_source"
	TargetTypeLogicalModel             TargetType = "logical_model"
	TargetTypeMembership               TargetType = "membership"
	TargetTypeModelChannel             TargetType = "model_channel"
	TargetTypePaymentAnomaly           TargetType = "payment_anomaly"
	TargetTypePaymentProvider          TargetType = "payment_provider"
	TargetTypePaymentReconciliationRun TargetType = "payment_reconciliation_run"
	TargetTypePlugin                   TargetType = "plugin"
	TargetTypePoseLibraryItem          TargetType = "pose_library_item"
	TargetTypePoseLibrarySource        TargetType = "pose_library_source"
	TargetTypePrompt                   TargetType = "prompt"
	TargetTypePromptCategory           TargetType = "prompt_category"
	TargetTypeRedeemBatch              TargetType = "redeem_batch"
	TargetTypeResource                 TargetType = "resource"
	TargetTypeResourceOffloadJob       TargetType = "resource_offload_job"
	TargetTypeStorage                  TargetType = "storage"
	TargetTypeSystemSetting            TargetType = "system_setting"
	TargetTypeTopupProduct             TargetType = "topup_product"
	TargetTypeUser                     TargetType = "user"
	TargetTypeUserGroup                TargetType = "user_group"
)

// AllTargetTypes 返回全部合法审计目标类型枚举的副本。
func AllTargetTypes() []TargetType {
	return []TargetType{
		TargetTypeAPICallLog,
		TargetTypeBannerAnnouncement,
		TargetTypeBillingOrder,
		TargetTypeCapabilityTemplate,
		TargetTypeChannelModel,
		TargetTypeClientDiagnosticReport,
		TargetTypeGatewayPolicy,
		TargetTypeKnowledgeEntry,
		TargetTypeKnowledgeSource,
		TargetTypeLogicalModel,
		TargetTypeMembership,
		TargetTypeModelChannel,
		TargetTypePaymentAnomaly,
		TargetTypePaymentProvider,
		TargetTypePaymentReconciliationRun,
		TargetTypePlugin,
		TargetTypePoseLibraryItem,
		TargetTypePoseLibrarySource,
		TargetTypePrompt,
		TargetTypePromptCategory,
		TargetTypeRedeemBatch,
		TargetTypeResource,
		TargetTypeResourceOffloadJob,
		TargetTypeStorage,
		TargetTypeSystemSetting,
		TargetTypeTopupProduct,
		TargetTypeUser,
		TargetTypeUserGroup,
	}
}

// ValidTargetType 判断给定字符串是否为已注册的权威审计目标类型。
func ValidTargetType(raw string) bool {
	target := TargetType(strings.TrimSpace(raw))
	for _, item := range AllTargetTypes() {
		if item == target {
			return true
		}
	}
	return false
}

// escapeLikePattern 转义 LIKE/ILIKE 中的通配符与转义符，防止 keyword 含 %/_/\ 导致通配失真。
func escapeLikePattern(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}

// AdminAuditEvent 管理操作审计流水（只增），核心持久化列与 admin_audit_events 表一一对应；
// ActorUsername / TargetLabel 为非表列只读展示投影，由顶层聚合模块（admin）批量回填，不改变数据库表结构。
type AdminAuditEvent struct {
	ID            string `json:"id" gorm:"primaryKey"`
	ActorUserID   string `json:"actorUserId" gorm:"index;size:64"`
	ActorUsername string `json:"actorUsername,omitempty" gorm:"-"`
	Action        string `json:"action" gorm:"index;size:64"`
	TargetType    string `json:"targetType" gorm:"size:32;index;index:idx_admin_audit_events_target_created,priority:1"`
	TargetID      string `json:"targetId" gorm:"size:256;index;index:idx_admin_audit_events_target_created,priority:2"`
	TargetLabel   string `json:"targetLabel,omitempty" gorm:"-"`
	Summary       string `json:"summary" gorm:"size:500"`
	MetadataJSON  string `json:"metadataJson" gorm:"type:text"`
	CreatedAt     string `json:"createdAt" gorm:"size:64;index;index:idx_admin_audit_events_target_created,priority:3"`
}

func (AdminAuditEvent) TableName() string { return "admin_audit_events" }

// ListQuery 定义管理端审计日志分页与多维筛选条件。
// ActorUserIDs 由上层聚合模块按关键词预查匹配操作者后传入；当其非空且 Keyword 非空时，
// 与动作/摘要/操作者 ID/目标 ID 模糊匹配以 OR 组合，彻底避免底层跨表相关子查询。
type ListQuery struct {
	StartAt      string
	EndAt        string
	TZ           string
	Action       string
	TargetType   string
	ActorUserID  string
	ActorUserIDs []string
	Keyword      string
	Page         int
	PageSize     int
}

// normalizeAuditActorIDs 清洗并去重调用方传入的操作者 ID 列表，避免空字符串进入 SQL IN 条件。
func normalizeAuditActorIDs(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		id := strings.TrimSpace(item)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func (q *ListQuery) normalize() {
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = 20
	}
	if q.PageSize > 500 {
		q.PageSize = 500
	}
}

func resolveAuditLocation(tz string) (*time.Location, error) {
	trimmed := strings.TrimSpace(tz)
	if trimmed == "" {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(trimmed)
	if err != nil {
		return nil, kernel.BadRequest("tz 时区格式非法")
	}
	return loc, nil
}

// parseAuditTimeBound 将 RFC3339/RFC3339Nano 或 YYYY-MM-DD（按指定时区解析）归一化为与 created_at 列一致的 UTC RFC3339 秒级字符串，
// 以保证字符串比较等价于时间先后且可命中 created_at B-Tree 索引。
// 当下界（endOfDay=false）带亚秒精度（如 .500Z）时向上取整至下一整秒，避免秒级截断将早于下界的记录误召回；
// 上界（endOfDay=true）向下取整至当前整秒，精确覆盖 <= endAt 的全部秒级记录。
func parseAuditTimeBound(fieldName, raw string, endOfDay bool, loc *time.Location) (time.Time, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, "", nil
	}
	if loc == nil {
		loc = time.UTC
	}
	if parsed, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		utc := parsed.UTC()
		bound := utc.Truncate(time.Second)
		if !endOfDay && utc.Nanosecond() > 0 {
			bound = bound.Add(time.Second)
		}
		return utc, bound.Format(time.RFC3339), nil
	}
	if parsed, err := time.ParseInLocation("2006-01-02", trimmed, loc); err == nil {
		localBound := parsed
		if endOfDay {
			localBound = localBound.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
		}
		utc := localBound.UTC()
		return utc, utc.Format(time.RFC3339), nil
	}
	return time.Time{}, "", kernel.BadRequest(fieldName + " 时间格式非法，请使用 RFC3339 或 YYYY-MM-DD")
}

func applyAuditListFilters(q *gorm.DB, query ListQuery, includeTargetType bool) (*gorm.DB, error) {
	loc, err := resolveAuditLocation(query.TZ)
	if err != nil {
		return nil, err
	}
	startTime, startBound, err := parseAuditTimeBound("startAt", query.StartAt, false, loc)
	if err != nil {
		return nil, err
	}
	endTime, endBound, err := parseAuditTimeBound("endAt", query.EndAt, true, loc)
	if err != nil {
		return nil, err
	}
	if startBound != "" && endBound != "" && startTime.After(endTime) {
		return nil, kernel.BadRequest("开始时间不能晚于结束时间")
	}
	if startBound != "" {
		q = q.Where("created_at >= ?", startBound)
	}
	if endBound != "" {
		q = q.Where("created_at <= ?", endBound)
	}
	if action := strings.TrimSpace(query.Action); action != "" {
		q = q.Where("action = ?", action)
	}
	if includeTargetType {
		if targetType := strings.TrimSpace(query.TargetType); targetType != "" {
			q = q.Where("target_type = ?", targetType)
		}
	}
	if actorUserID := strings.TrimSpace(query.ActorUserID); actorUserID != "" {
		q = q.Where("actor_user_id = ?", actorUserID)
	}
	actorUserIDs := normalizeAuditActorIDs(query.ActorUserIDs)
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		like := "%" + escapeLikePattern(keyword) + "%"
		if len(actorUserIDs) > 0 {
			q = q.Where(
				"(action ILIKE ? ESCAPE '\\' OR summary ILIKE ? ESCAPE '\\' OR actor_user_id ILIKE ? ESCAPE '\\' OR target_id ILIKE ? ESCAPE '\\' OR actor_user_id IN ?)",
				like, like, like, like, actorUserIDs,
			)
		} else {
			q = q.Where(
				"(action ILIKE ? ESCAPE '\\' OR summary ILIKE ? ESCAPE '\\' OR actor_user_id ILIKE ? ESCAPE '\\' OR target_id ILIKE ? ESCAPE '\\')",
				like, like, like, like,
			)
		}
	} else if len(actorUserIDs) > 0 {
		q = q.Where("actor_user_id IN ?", actorUserIDs)
	}
	return q, nil
}

// AppendAdminAudit 写入一条管理员操作审计事件；summary 超过 500 字符会按 rune 截断；
// 若 targetType 为空或不在权威 28 项枚举内，记录告警日志以暴露调用方漂移。
func AppendAdminAudit(db *gorm.DB, actorUserID, action, targetType, targetID, summary string, metadata map[string]any) error {
	if !ValidTargetType(targetType) {
		slog.Warn("audit event with invalid target_type", "actor_user_id", actorUserID, "action", action, "target_type", targetType, "target_id", targetID)
	}
	raw, _ := json.Marshal(metadata)
	event := &AdminAuditEvent{
		ID:           newID("audit"),
		ActorUserID:  kernel.TruncateRunes(actorUserID, 64),
		Action:       kernel.TruncateRunes(action, 64),
		TargetType:   kernel.TruncateRunes(targetType, 32),
		TargetID:     kernel.TruncateRunes(targetID, 256),
		Summary:      kernel.TruncateRunes(summary, 500),
		MetadataJSON: string(raw),
		CreatedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	return db.Create(event).Error
}

// AdminAuditEventList 管理端审计事件分页结果。
type AdminAuditEventList struct {
	Items []AdminAuditEvent `json:"items"`
	Total int64             `json:"total"`
}

// ListAdminAuditEvents 按时间范围、动作、对象类型、操作者与关键词分页查询审计事件，返回完整 MetadataJSON。
func ListAdminAuditEvents(db *gorm.DB, query ListQuery) (AdminAuditEventList, error) {
	query.normalize()
	q, err := applyAuditListFilters(db.Model(&AdminAuditEvent{}), query, true)
	if err != nil {
		return AdminAuditEventList{}, err
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return AdminAuditEventList{}, err
	}
	items := make([]AdminAuditEvent, 0)
	offset := (query.Page - 1) * query.PageSize
	if err := q.Order("created_at desc, id desc").Offset(offset).Limit(query.PageSize).Find(&items).Error; err != nil {
		return AdminAuditEventList{}, err
	}
	return AdminAuditEventList{Items: items, Total: total}, nil
}

// ListAdminAuditEventsByTarget 按目标对象分页查询审计事件（用户详情页使用），仅返回纯审计表字段。
func ListAdminAuditEventsByTarget(db *gorm.DB, targetType, targetID string, query ListQuery) (AdminAuditEventList, error) {
	query.normalize()
	base := db.Model(&AdminAuditEvent{}).Where("target_type = ? AND target_id = ?", targetType, targetID)
	q, err := applyAuditListFilters(base, query, false)
	if err != nil {
		return AdminAuditEventList{}, err
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return AdminAuditEventList{}, err
	}
	items := make([]AdminAuditEvent, 0)
	offset := (query.Page - 1) * query.PageSize
	if err := q.Order("created_at desc, id desc").Offset(offset).Limit(query.PageSize).Find(&items).Error; err != nil {
		return AdminAuditEventList{}, err
	}
	return AdminAuditEventList{Items: items, Total: total}, nil
}
func CountAdminAuditByTarget(db *gorm.DB, targetType, targetID string) (int64, error) {
	var total int64
	err := db.Model(&AdminAuditEvent{}).Where("target_type = ? AND target_id = ?", targetType, targetID).Count(&total).Error
	return total, err
}
