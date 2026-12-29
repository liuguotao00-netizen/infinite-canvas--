import type { AdminAuditEvent } from "@/features/admin";
import { formatMicroCredits } from "@/shared/lib/credit-ledger";

type AuditActionMeta = {
    label: string;
    color: string;
};

/** 全仓管理端审计动作的中文名称与语义标签色（单一权威映射）。 */
const AUDIT_ACTION_META: Record<string, AuditActionMeta> = {
    "user.save": { label: "编辑用户", color: "blue" },
    "user.ban": { label: "禁用用户", color: "red" },
    "user.delete": { label: "删除用户", color: "red" },
    "user.set_group": { label: "调整用户分组", color: "blue" },
    "user.credits.adjust": { label: "调整用户算力", color: "gold" },
    "user.sessions.revoke": { label: "强制下线会话", color: "orange" },
    "user_group.create": { label: "新建用户分组", color: "green" },
    "user_group.update": { label: "更新用户分组", color: "blue" },
    "user_group.delete": { label: "删除用户分组", color: "red" },

    "channel.create": { label: "新增系统渠道", color: "green" },
    "channel.update": { label: "更新系统渠道", color: "blue" },
    "channel.delete": { label: "删除系统渠道", color: "red" },
    "channel.duplicate": { label: "克隆系统渠道", color: "cyan" },
    "channel.catalog.read": { label: "同步上游渠道目录", color: "default" },
    "channel_model.create": { label: "新增渠道模型", color: "green" },
    "channel_model.update": { label: "更新渠道模型", color: "blue" },
    "channel_model.delete": { label: "删除渠道模型", color: "red" },
    "channel_model.import": { label: "导入上游模型", color: "green" },
    "channel_model.set_enabled": { label: "启停渠道模型", color: "blue" },
    "channel_model.batch_update": { label: "批量更新渠道模型", color: "blue" },
    "logical_model.create": { label: "新增前台模型", color: "green" },
    "logical_model.update": { label: "更新前台模型", color: "blue" },
    "logical_model.archive": { label: "归档前台模型", color: "orange" },
    "capability_template.create": { label: "新建能力模板", color: "green" },
    "capability_template.rename": { label: "重命名能力模板", color: "blue" },
    "capability_template.delete": { label: "删除能力模板", color: "red" },
    "model_group_order.update": { label: "调整后台模型分组顺序", color: "blue" },
    "display_group_order.update": { label: "调整前台目录顺序", color: "blue" },

    "plugin.install": { label: "安装/更新插件", color: "green" },
    "plugin.uninstall": { label: "卸载插件", color: "red" },
    "plugin.availability.update": { label: "更新插件可用性", color: "blue" },
    "plugin.protocol.publish": { label: "发布声明式协议插件", color: "green" },
    "request_protocol.publish": { label: "发布请求协议版本", color: "green" },

    "billing.auto_refund": { label: "系统自动退款", color: "purple" },
    "billing.credit_policy.update": { label: "更新算力策略", color: "blue" },
    "billing_auto_refund.update": { label: "更新自动退款开关", color: "blue" },
    "billing_order.reconcile": { label: "核查计费订单", color: "default" },
    "billing_order.settle_uncertain": { label: "人工结算待核对账单", color: "gold" },
    "billing_order.refund_uncertain": { label: "人工退款待核对账单", color: "orange" },
    "billing_order.restore_refunded": { label: "恢复已退款账单补扣", color: "gold" },
    "billing_order.restore_waive": { label: "免除已退款账单补扣", color: "default" },

    "payment_provider.config.update": { label: "保存支付渠道配置", color: "blue" },
    "payment_anomaly.resolve": { label: "人工处理支付异常", color: "gold" },
    "payment_reconciliation.run": { label: "手动触发支付对账", color: "cyan" },
    "redeem_batch.create": { label: "创建兑换码批次", color: "green" },
    "redeem_batch.disable": { label: "作废兑换码批次", color: "orange" },
    "membership.sales": { label: "更新会员销售开关", color: "blue" },
    "membership.card.save": { label: "保存会员卡配置", color: "blue" },
    "storage.sales": { label: "更新存储销售开关", color: "blue" },

    "settings.basic.update": { label: "保存基础设置", color: "blue" },
    "settings.storage.update": { label: "保存存储设置", color: "blue" },
    "settings.payment.update": { label: "保存支付设置", color: "blue" },
    "settings.sms.update": { label: "保存短信设置", color: "blue" },
    "settings.public.update": { label: "保存公开设置", color: "blue" },
    "feature_availability.update": { label: "更新功能开放配置", color: "blue" },
    "agent_tool_policy.update": { label: "更新 Agent 工具配置", color: "blue" },
    "banner_announcement.create": { label: "创建横幅公告", color: "green" },
    "banner_announcement.update": { label: "更新横幅公告", color: "blue" },
    "banner_announcement.delete": { label: "删除横幅公告", color: "red" },

    "storage_grant.create": { label: "赠送用户存储空间", color: "green" },
    "storage_grant.revoke": { label: "撤销用户存储空间", color: "orange" },
    "storage_offload.list": { label: "查看存储补传队列", color: "default" },
    "storage_offload.cancel": { label: "取消存储补传任务", color: "orange" },
    "resource.admin_read": { label: "管理员读取用户资源", color: "default" },

    "prompt_category.create": { label: "创建提示词分类", color: "green" },
    "prompt_category.delete": { label: "删除提示词分类", color: "red" },
    "prompt.create": { label: "创建提示词模板", color: "green" },
    "prompt.update": { label: "更新提示词模板", color: "blue" },
    "prompt.delete": { label: "删除提示词模板", color: "red" },
    "prompt.batch_delete": { label: "批量删除提示词模板", color: "red" },

    "knowledge.source.enable": { label: "启用系统知识源", color: "green" },
    "knowledge.source.disable": { label: "停用系统知识源", color: "orange" },
    "knowledge.bundle.resync": { label: "补齐内置知识包", color: "blue" },
    "knowledge.entry.create": { label: "新建系统知识条目", color: "green" },
    "knowledge.entry.update": { label: "更新系统知识条目", color: "blue" },
    "knowledge.entry.delete": { label: "删除系统知识条目", color: "red" },
    "knowledge.entry.review": { label: "审核系统知识条目", color: "cyan" },
    "knowledge.entry.import": { label: "批量导入系统知识条目", color: "green" },

    "pose_library.item.create": { label: "上传姿势参考图", color: "green" },
    "pose_library.item.update": { label: "更新姿势参考条目", color: "blue" },
    "pose_library.item.delete": { label: "删除姿势参考条目", color: "red" },
    "pose_library.system.bulk": { label: "批量治理姿势体系", color: "orange" },
    "pose_library.source.import": { label: "导入姿势参考包", color: "green" },
    "pose_library.sync": { label: "同步姿势参考图片", color: "cyan" },

    "api_log.query_provider_task": { label: "核查上游任务状态", color: "default" },
    "api_log.recover_video_url": { label: "人工转存上游视频", color: "cyan" },
    "api_log.cleanup": { label: "清理请求明细日志", color: "orange" },
    "client_diagnostic.cleanup": { label: "清理客户端诊断报告", color: "orange" },
};

const METADATA_FIELD_LABELS: Record<string, string> = {
    username: "用户名",
    name: "名称",
    title: "标题",
    code: "编码",
    groupCode: "目标分组",
    userGroup: "用户分组",
    status: "状态",
    enabled: "启用",
    role: "角色",
    note: "备注",
    operatorNote: "操作备注",
    reason: "原因",
    retentionDays: "保留天数",
    days: "保留天数",
    removed: "清理数量",
    deleted: "删除数量",
    pool: "算力池",
    amountMicrocredits: "算力变动",
    deltaMicrocredits: "算力变动",
    chargedMicrocredits: "实扣算力",
    refundedMicrocredits: "退回算力",
    bytes: "空间大小",
    storageBytes: "空间大小",
    provider: "服务商",
    bucket: "存储桶",
    modelKey: "模型",
    routeCount: "线路数",
    version: "版本",
    term: "周期",
    group: "绑定分组",
    apiFormat: "协议格式",
    channelId: "渠道 ID",
    sourceChannelId: "源渠道",
    targetChannelId: "目标渠道",
    sourceKey: "来源标识",
    system: "姿势体系",
    category: "分类",
    angle: "视角",
    affected: "影响条数",
    created: "新增条数",
    updated: "更新条数",
    skipped: "跳过条数",
    succeeded: "成功条数",
    failed: "失败条数",
};

/** 返回中文动作名与标签色；未登记动作保留原英文标识。 */
export function getAuditActionMeta(action?: string): AuditActionMeta {
    const key = (action || "").trim();
    if (!key) return { label: "未知操作", color: "default" };
    const matched = AUDIT_ACTION_META[key];
    if (matched) return matched;
    if (key.includes("delete") || key.includes("ban") || key.includes("uninstall") || key.includes("revoke")) {
        return { label: key, color: "red" };
    }
    if (key.includes("create") || key.includes("install") || key.includes("publish")) {
        return { label: key, color: "green" };
    }
    if (key.includes("update") || key.includes("save") || key.includes("adjust")) {
        return { label: key, color: "blue" };
    }
    return { label: key, color: "default" };
}

/** 供筛选框使用的中英双检索动作列表。 */
export const AUDIT_ACTION_FILTER_OPTIONS = Object.entries(AUDIT_ACTION_META).map(([value, meta]) => ({
    value,
    label: `${meta.label} (${value})`,
    searchText: `${meta.label} ${value}`.toLowerCase(),
}));

/** 精简展示长 UUID，保留前后辨识段。 */
export function shortAuditId(id?: string): string {
    const text = (id || "").trim();
    if (!text) return "";
    if (text.length <= 20) return text;
    return `${text.slice(0, 10)}…${text.slice(-6)}`;
}

/** 格式化元数据标量值，便于在表格摘要与结构化详情中直接阅读。 */
export function formatAuditMetadataValue(key: string, value: unknown): string {
    if (value === null || value === undefined) return "—";
    if (typeof value === "boolean") return value ? "开启" : "关闭";
    if (typeof value === "number") {
        if (key.toLowerCase().includes("microcredit")) {
            const sign = key.toLowerCase().includes("delta") || key.toLowerCase().includes("amount") ? (value > 0 ? "+" : "") : "";
            return `${sign}${formatMicroCredits(value)} 算力`;
        }
        if (key === "retentionDays" || key === "days") {
            return value === 0 ? "全部清理 (0天)" : `${value} 天`;
        }
        return String(value);
    }
    if (typeof value === "string") return value;
    if (Array.isArray(value)) {
        if (value.length === 0) return "空";
        if (value.every((item) => typeof item === "string" || typeof item === "number")) {
            return value.length <= 3 ? value.join("、") : `${value.slice(0, 3).join("、")} 等 ${value.length} 项`;
        }
        return `共 ${value.length} 项`;
    }
    return JSON.stringify(value);
}

/** 获取元数据字段的中文标签名。 */
export function formatAuditMetadataKey(key: string): string {
    return METADATA_FIELD_LABELS[key] ?? key;
}

function isRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === "object" && value !== null && !Array.isArray(value);
}

/**
 * 从 metadataJson 自动提炼人类可读的事件要点（最多返回 4 条短语）：
 * - 若含 before/after，直接列出前 3 项实际变更的「字段: 旧值 → 新值」；
 * - 否则将结构化键值按中文名格式化为「保留天数: 0天 · 清理数量: 1」。
 */
export function summarizeAuditEventHighlights(event: Pick<AdminAuditEvent, "metadataJson">): string[] {
    const raw = (event.metadataJson || "").trim();
    if (!raw || raw === "null") return [];
    let parsed: unknown;
    try {
        parsed = JSON.parse(raw);
    } catch {
        return [];
    }
    if (!isRecord(parsed)) return [];

    const highlights: string[] = [];
    if (isRecord(parsed.before) && isRecord(parsed.after)) {
        const keys = Array.from(new Set([...Object.keys(parsed.before), ...Object.keys(parsed.after)]));
        for (const key of keys) {
            const left = parsed.before[key];
            const right = parsed.after[key];
            if (JSON.stringify(left) === JSON.stringify(right)) continue;
            const label = formatAuditMetadataKey(key);
            highlights.push(`${label}: ${formatAuditMetadataValue(key, left)} → ${formatAuditMetadataValue(key, right)}`);
            if (highlights.length >= 3) break;
        }
        const note = typeof parsed.operatorNote === "string" ? parsed.operatorNote.trim() : typeof parsed.note === "string" ? parsed.note.trim() : "";
        if (note) highlights.push(`备注: ${note}`);
        return highlights;
    }

    for (const [key, value] of Object.entries(parsed)) {
        if (value === null || value === undefined || value === "") continue;
        if (isRecord(value)) continue;
        highlights.push(`${formatAuditMetadataKey(key)}: ${formatAuditMetadataValue(key, value)}`);
        if (highlights.length >= 4) break;
    }
    return highlights;
}
