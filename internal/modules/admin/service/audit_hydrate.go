package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"

	"gorm.io/gorm"

	audit "mfncanvas/internal/platform/audit"
)

// maxKeywordMatchedActorUsers 限制按关键词预查匹配操作者 ID 的上限，防止宽泛关键词构造超大 IN 列表。
const maxKeywordMatchedActorUsers = 200

// ListAdminAuditEvents 在顶层聚合模块执行管理端审计列表查询：
// 若存在 Keyword，先按 users 表（限定 role='admin'）预查匹配用户名/昵称的前 N 个 user_id 传入底层单表查询，
// 查出当页结果后再批量零 N+1 回填 ActorUsername 与 TargetLabel；遇请求取消/超时立即中断并向上透传。
func ListAdminAuditEvents(ctx context.Context, db *gorm.DB, query audit.ListQuery) (audit.AdminAuditEventList, error) {
	if err := auditContextErr(ctx); err != nil {
		return audit.AdminAuditEventList{}, err
	}
	session := dbWithAuditContext(ctx, db)
	var err error
	query, err = attachKeywordActorUserIDs(ctx, session, query)
	if err != nil {
		return audit.AdminAuditEventList{}, err
	}
	result, err := audit.ListAdminAuditEvents(session, query)
	if err != nil {
		return audit.AdminAuditEventList{}, err
	}
	if err := hydrateAuditEventsDisplay(ctx, session, result.Items); err != nil {
		return audit.AdminAuditEventList{}, err
	}
	return result, nil
}

// ListAdminAuditEventsByTarget 在顶层聚合模块按目标对象分页查询审计事件（供用户详情审计 Tab 使用）：
// 支持按管理员操作者用户名/昵称关键词预查匹配并批量回填当页 ActorUsername 与 TargetLabel；遇请求取消/超时立即中断并向上透传。
func ListAdminAuditEventsByTarget(ctx context.Context, db *gorm.DB, targetType, targetID string, query audit.ListQuery) (audit.AdminAuditEventList, error) {
	if err := auditContextErr(ctx); err != nil {
		return audit.AdminAuditEventList{}, err
	}
	session := dbWithAuditContext(ctx, db)
	var err error
	query, err = attachKeywordActorUserIDs(ctx, session, query)
	if err != nil {
		return audit.AdminAuditEventList{}, err
	}
	result, err := audit.ListAdminAuditEventsByTarget(session, targetType, targetID, query)
	if err != nil {
		return audit.AdminAuditEventList{}, err
	}
	if err := hydrateAuditEventsDisplay(ctx, session, result.Items); err != nil {
		return audit.AdminAuditEventList{}, err
	}
	return result, nil
}

func auditContextErr(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}

func isAuditContextCancelOrTimeout(ctx context.Context, err error) (error, bool) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err, true
	}
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err(), true
	}
	return nil, false
}

func dbWithAuditContext(ctx context.Context, db *gorm.DB) *gorm.DB {
	if db == nil || ctx == nil {
		return db
	}
	return db.WithContext(ctx)
}

func escapeAuditLikePattern(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}

// attachKeywordActorUserIDs 当关键词非空时先从 users 表（限定 role='admin'）查出匹配用户名/展示昵称的前 N 个管理员 ID，
// 合并至 query.ActorUserIDs，彻底避免底层审计查询执行跨表 EXISTS 相关子查询，也避免普通用户挤占 LIMIT 200。
func attachKeywordActorUserIDs(ctx context.Context, db *gorm.DB, query audit.ListQuery) (audit.ListQuery, error) {
	if err := auditContextErr(ctx); err != nil {
		return query, err
	}
	keyword := strings.TrimSpace(query.Keyword)
	if db == nil || keyword == "" {
		return query, nil
	}
	matched, err := findKeywordMatchedActorUserIDs(ctx, db, keyword)
	if err != nil {
		return query, err
	}
	if len(matched) == 0 {
		return query, nil
	}
	merged := make([]string, 0, len(query.ActorUserIDs)+len(matched))
	seen := make(map[string]struct{}, len(query.ActorUserIDs)+len(matched))
	for _, id := range query.ActorUserIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		merged = append(merged, trimmed)
	}
	for _, id := range matched {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		merged = append(merged, id)
	}
	query.ActorUserIDs = merged
	return query, nil
}

func findKeywordMatchedActorUserIDs(ctx context.Context, db *gorm.DB, keyword string) ([]string, error) {
	if err := auditContextErr(ctx); err != nil {
		return nil, err
	}
	like := "%" + escapeAuditLikePattern(keyword) + "%"
	var ids []string
	if err := db.Table("users").
		Select("id").
		Where("role = ? AND (username ILIKE ? ESCAPE '\\' OR display_name ILIKE ? ESCAPE '\\')", "admin", like, like).
		Order("id asc").
		Limit(maxKeywordMatchedActorUsers).
		Pluck("id", &ids).Error; err != nil {
		if cancelErr, canceled := isAuditContextCancelOrTimeout(ctx, err); canceled {
			return nil, cancelErr
		}
		slog.Warn("审计对象名称批量水合失败", "table", "users", "phase", "keyword_actor_lookup", "err", err)
		return nil, nil
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out, nil
}

func systemSettingTargetLabel(key string) string {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "basic":
		return "站点基础设置"
	case "storage":
		return "对象存储设置"
	case "payment":
		return "支付基础设置"
	case "sms":
		return "短信服务设置"
	case "public":
		return "公开站点设置"
	case "credit_policy":
		return "算力发放与倍率策略"
	case "feature_availability":
		return "功能开放配置"
	case "billing_auto_refund":
		return "账单自动退款策略"
	case "model_group_order":
		return "模型分组排序"
	case "display_group_order":
		return "前台模型目录排序"
	case "runtime_policy":
		return "运行时存储与并发配额"
	case "agent_tool_policy":
		return "Agent 工具调用策略"
	case "membership_sales":
		return "会员销售配置"
	case "storage_sales":
		return "存储空间销售配置"
	default:
		return ""
	}
}

func paymentProviderTargetLabel(key string) string {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "alipay":
		return "支付宝"
	case "wechat":
		return "微信支付"
	case "epay":
		return "易支付"
	case "stripe":
		return "Stripe"
	default:
		return ""
	}
}

// hydrateAuditEventsDisplay 为当前分页命中的审计事件批量回填操作者用户名与目标对象可读名称。
// 仅按当页实际出现的对象类型发 1 条只读 IN 查询（零 N+1），覆盖全部 10 类业务对象表；
// 遇请求取消/超时立即中断后续查询并向上透传错误（配合 HTTP 499 规范）；
// 非取消类的查询故障显式记录 slog.Warn 后降级保留原始 ID，不阻塞审计页查看。
func hydrateAuditEventsDisplay(ctx context.Context, db *gorm.DB, items []audit.AdminAuditEvent) error {
	if err := auditContextErr(ctx); err != nil {
		return err
	}
	if db == nil || len(items) == 0 {
		return nil
	}

	userIDSet := make(map[string]struct{}, len(items))
	idsByTargetType := make(map[audit.TargetType][]string)
	seenTarget := make(map[string]struct{}, len(items))

	addTargetID := func(tt audit.TargetType, id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		key := string(tt) + "\x00" + id
		if _, ok := seenTarget[key]; ok {
			return
		}
		seenTarget[key] = struct{}{}
		idsByTargetType[tt] = append(idsByTargetType[tt], id)
	}

	for i := range items {
		if actorID := strings.TrimSpace(items[i].ActorUserID); actorID != "" {
			userIDSet[actorID] = struct{}{}
		}
		tt := audit.TargetType(strings.TrimSpace(items[i].TargetType))
		tid := strings.TrimSpace(items[i].TargetID)
		if tid == "" {
			continue
		}
		if tt == audit.TargetTypeUser {
			userIDSet[tid] = struct{}{}
		} else {
			addTargetID(tt, tid)
		}
	}

	userLabels, err := queryAuditUserDisplayLabels(ctx, db, auditMapKeys(userIDSet))
	if err != nil {
		return err
	}
	targetLabels := make(map[string]string, len(items))

	type codeNameLookup struct {
		tt      audit.TargetType
		table   string
		idCol   string
		codeCol string
		nameCol string
	}
	for _, spec := range []codeNameLookup{
		{audit.TargetTypeUserGroup, "user_groups", "id", "code", "name"},
		{audit.TargetTypeChannelModel, "channel_models", "id", "model_key", "display_name"},
		{audit.TargetTypeLogicalModel, "logical_models", "id", "code", "name"},
	} {
		if ids := idsByTargetType[spec.tt]; len(ids) > 0 {
			if err := queryAuditCodeNameLabels(ctx, db, spec.table, spec.idCol, spec.codeCol, spec.nameCol, ids, spec.tt, targetLabels); err != nil {
				return err
			}
		}
	}

	type singleColLookup struct {
		tt       audit.TargetType
		table    string
		idCol    string
		labelCol string
	}
	for _, spec := range []singleColLookup{
		{audit.TargetTypeModelChannel, "model_channels", "id", "name"},
		{audit.TargetTypeCapabilityTemplate, "model_capability_templates", "id", "name"},
		{audit.TargetTypePrompt, "prompts", "id", "title"},
		{audit.TargetTypePromptCategory, "prompt_categories", "category", "name"},
		{audit.TargetTypeKnowledgeSource, "knowledge_sources", "id", "name"},
		{audit.TargetTypeKnowledgeEntry, "knowledge_entries", "id", "title"},
		{audit.TargetTypePoseLibrarySource, "pose_library_sources", "source_key", "name"},
		{audit.TargetTypePoseLibraryItem, "pose_library_items", "id", "name"},
		{audit.TargetTypeTopupProduct, "topup_products", "id", "name"},
		{audit.TargetTypeBannerAnnouncement, "banner_announcements", "id", "title"},
	} {
		if ids := idsByTargetType[spec.tt]; len(ids) > 0 {
			if err := queryAuditSingleColumnLabels(ctx, db, spec.table, spec.idCol, spec.labelCol, ids, spec.tt, targetLabels); err != nil {
				return err
			}
		}
	}

	for i := range items {
		actorID := strings.TrimSpace(items[i].ActorUserID)
		if actorID != "" {
			if name := userLabels[actorID]; name != "" {
				items[i].ActorUsername = name
			}
		}

		tt := audit.TargetType(strings.TrimSpace(items[i].TargetType))
		tid := strings.TrimSpace(items[i].TargetID)
		var label string
		switch tt {
		case audit.TargetTypeUser:
			if tid != "" {
				label = userLabels[tid]
			}
		case audit.TargetTypeSystemSetting:
			label = systemSettingTargetLabel(tid)
		case audit.TargetTypeGatewayPolicy:
			label = gatewayPolicyTargetLabel(tid)
		case audit.TargetTypePaymentProvider:
			label = paymentProviderTargetLabel(tid)
		default:
			if tid != "" {
				label = targetLabels[string(tt)+"\x00"+tid]
			}
		}
		if label == "" {
			label = extractAuditTargetLabelFromMetadata(items[i].MetadataJSON)
		}
		items[i].TargetLabel = label
	}
	return nil
}

func queryAuditUserDisplayLabels(ctx context.Context, db *gorm.DB, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	if err := auditContextErr(ctx); err != nil {
		return nil, err
	}
	type userRow struct {
		ID          string `gorm:"column:id"`
		Username    string `gorm:"column:username"`
		DisplayName string `gorm:"column:display_name"`
	}
	var rows []userRow
	if err := db.Table("users").
		Select("id, COALESCE(username, '') AS username, COALESCE(display_name, '') AS display_name").
		Where("id IN ?", ids).
		Find(&rows).Error; err != nil {
		if cancelErr, canceled := isAuditContextCancelOrTimeout(ctx, err); canceled {
			return nil, cancelErr
		}
		slog.Warn("审计对象名称批量水合失败", "table", "users", "count", len(ids), "err", err)
		return out, nil
	}
	for _, r := range rows {
		username := strings.TrimSpace(r.Username)
		displayName := strings.TrimSpace(r.DisplayName)
		switch {
		case displayName != "" && username != "" && displayName != username:
			out[r.ID] = displayName + " (@" + username + ")"
		case username != "":
			out[r.ID] = username
		case displayName != "":
			out[r.ID] = displayName
		}
	}
	return out, nil
}

func queryAuditSingleColumnLabels(ctx context.Context, db *gorm.DB, table, idCol, labelCol string, ids []string, tt audit.TargetType, out map[string]string) error {
	if err := auditContextErr(ctx); err != nil {
		return err
	}
	type labelRow struct {
		ID    string `gorm:"column:id"`
		Label string `gorm:"column:label"`
	}
	var rows []labelRow
	if err := db.Table(table).
		Select(idCol+" AS id, COALESCE("+labelCol+", '') AS label").
		Where(idCol+" IN ?", ids).
		Find(&rows).Error; err != nil {
		if cancelErr, canceled := isAuditContextCancelOrTimeout(ctx, err); canceled {
			return cancelErr
		}
		slog.Warn("审计对象名称批量水合失败", "table", table, "target_type", string(tt), "count", len(ids), "err", err)
		return nil
	}
	prefix := string(tt) + "\x00"
	for _, r := range rows {
		if label := strings.TrimSpace(r.Label); label != "" {
			out[prefix+r.ID] = label
		}
	}
	return nil
}

func queryAuditCodeNameLabels(ctx context.Context, db *gorm.DB, table, idCol, codeCol, nameCol string, ids []string, tt audit.TargetType, out map[string]string) error {
	if err := auditContextErr(ctx); err != nil {
		return err
	}
	type codeNameRow struct {
		ID   string `gorm:"column:id"`
		Code string `gorm:"column:code"`
		Name string `gorm:"column:name"`
	}
	var rows []codeNameRow
	if err := db.Table(table).
		Select(idCol+" AS id, COALESCE("+codeCol+", '') AS code, COALESCE("+nameCol+", '') AS name").
		Where(idCol+" IN ?", ids).
		Find(&rows).Error; err != nil {
		if cancelErr, canceled := isAuditContextCancelOrTimeout(ctx, err); canceled {
			return cancelErr
		}
		slog.Warn("审计对象名称批量水合失败", "table", table, "target_type", string(tt), "count", len(ids), "err", err)
		return nil
	}
	prefix := string(tt) + "\x00"
	for _, r := range rows {
		name := strings.TrimSpace(r.Name)
		code := strings.TrimSpace(r.Code)
		switch {
		case name != "" && code != "" && name != code:
			out[prefix+r.ID] = name + " (" + code + ")"
		case name != "":
			out[prefix+r.ID] = name
		case code != "":
			out[prefix+r.ID] = code
		}
	}
	return nil
}

func extractAuditTargetLabelFromMetadata(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" || !strings.HasPrefix(trimmed, "{") {
		return ""
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil || len(payload) == 0 {
		return ""
	}
	for _, key := range []string{"username", "name", "title", "modelKey", "channelName", "code", "groupCode", "provider"} {
		if text, ok := payload[key].(string); ok {
			if cleaned := strings.TrimSpace(text); cleaned != "" {
				return cleaned
			}
		}
	}
	return ""
}

func gatewayPolicyTargetLabel(targetID string) string {
	switch strings.TrimSpace(targetID) {
	case "route_policy", "default":
		return "路由与熔断策略"
	case "generation_policy":
		return "网关生成策略"
	default:
		return strings.TrimSpace(targetID)
	}
}

func auditMapKeys(set map[string]struct{}) []string {
	if len(set) == 0 {
		return nil
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	return keys
}
