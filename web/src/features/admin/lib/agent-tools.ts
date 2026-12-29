import { canvasAgentToolPresentation, hasCanvasAgentToolPresentation } from "@/shared/lib/agent-tool-meta";
import type { AdminAgentToolItem, AdminAgentToolPolicy } from "../services/types/agent-tools";

type AgentToolEffectiveStatus = "disabled" | "enabled" | "conditional";
export type AgentToolStatusFilter = "all" | AgentToolEffectiveStatus;

type DomainMeta = {
    key: string;
    label: string;
    description: string;
};

const DOMAIN_ORDER: DomainMeta[] = [
    { key: "read", label: "画布读取", description: "读取画布、模型、任务或技能等只读信息。" },
    { key: "prepare", label: "准备工具", description: "读取真实图片画面、准备文字识别或生成标注覆层，不修改画布也不产生生成费用。" },
    { key: "vision", label: "视觉分析", description: "分析视频画面，仅在开启对应能力的 Run 中可用。" },
    { key: "canvas_write", label: "画布写入", description: "创建、更新、删除节点或连线等画布写操作。" },
    { key: "media", label: "媒体生成", description: "提交图片、视频或音频生成任务，可能产生费用。" },
    { key: "control", label: "会话控制", description: "向用户提问或保存 Agent 创作进度。" },
];

const RISK_LABELS: Record<string, string> = {
    read: "只读",
    prepare: "准备",
    write: "写操作",
    media: "媒体生成",
    control: "会话控制",
};

function agentToolDomainMeta(domain: string): DomainMeta {
    return DOMAIN_ORDER.find((item) => item.key === domain) || { key: domain || "other", label: domain || "其他", description: "" };
}

export function agentToolRiskLabel(risk: string): string {
    return RISK_LABELS[risk] || risk || "未分类";
}

export function agentToolTitle(name: string): string {
    return hasCanvasAgentToolPresentation(name) ? canvasAgentToolPresentation(name).title : name;
}

export function normalizeDisabledTools(tools: string[]): string[] {
    return Array.from(new Set(tools.map((name) => name.trim()).filter(Boolean))).sort();
}

export function sameDisabledTools(left: string[], right: string[]): boolean {
    const a = normalizeDisabledTools(left);
    const b = normalizeDisabledTools(right);
    return a.length === b.length && a.every((name, index) => name === b[index]);
}

export function isToolDisabled(name: string, disabledTools: string[]): boolean {
    return disabledTools.includes(name);
}

export function agentToolEffectiveStatus(item: AdminAgentToolItem, disabledTools: string[]): AgentToolEffectiveStatus {
    if (isToolDisabled(item.name, disabledTools)) return "disabled";
    if (item.conditions.length > 0) return "conditional";
    return "enabled";
}

export function agentToolStatusLabel(item: AdminAgentToolItem, disabledTools: string[]): string {
    const status = agentToolEffectiveStatus(item, disabledTools);
    if (status === "disabled") return "已禁用";
    if (status === "conditional") return "条件可用";
    return "已启用";
}

export function agentToolConditionText(item: AdminAgentToolItem): string {
    if (!item.conditions.length) return "无条件，启用后即可下发给模型";
    return item.conditions
        .map((condition) => {
            const source = condition.source === "run_context" ? "运行上下文条件" : condition.source === "setting" ? "后台配置条件" : "运行条件";
            return `${condition.label || condition.key}（${source}）：${condition.description}`;
        })
        .join("；");
}

export function countAgentToolStates(tools: AdminAgentToolItem[], disabledTools: string[]) {
    let disabled = 0;
    let conditional = 0;
    for (const item of tools) {
        const status = agentToolEffectiveStatus(item, disabledTools);
        if (status === "disabled") disabled += 1;
        if (status === "conditional") conditional += 1;
    }
    return { total: tools.length, enabled: tools.length - disabled, disabled, conditional };
}

export function filterAgentTools(
    tools: AdminAgentToolItem[],
    keyword: string,
    statusFilter: AgentToolStatusFilter,
    disabledTools: string[],
): AdminAgentToolItem[] {
    const query = keyword.trim().toLowerCase();
    return tools.filter((item) => {
        const effective = agentToolEffectiveStatus(item, disabledTools);
        if (statusFilter !== "all" && effective !== statusFilter) return false;
        if (!query) return true;
        const haystack = [item.name, agentToolTitle(item.name), item.description, agentToolDomainMeta(item.domain).label, agentToolRiskLabel(item.risk), ...item.conditions.map((condition) => condition.label)].join(" ").toLowerCase();
        return haystack.includes(query);
    });
}

export function groupAgentTools(tools: AdminAgentToolItem[]) {
    const grouped = new Map<string, { meta: DomainMeta; tools: AdminAgentToolItem[] }>();
    for (const meta of DOMAIN_ORDER) grouped.set(meta.key, { meta, tools: [] });
    for (const item of tools) {
        const meta = agentToolDomainMeta(item.domain);
        const bucket = grouped.get(meta.key) || { meta, tools: [] };
        bucket.tools.push(item);
        grouped.set(meta.key, bucket);
    }
    return Array.from(grouped.values()).filter((bucket) => bucket.tools.length > 0);
}

export function batchSetToolsDisabled(disabledTools: string[], toolNames: string[], disabled: boolean): string[] {
    const next = new Set(disabledTools);
    for (const name of toolNames) {
        if (disabled) next.add(name);
        else next.delete(name);
    }
    return normalizeDisabledTools(Array.from(next));
}

export function savedPolicyMatches(policy: AdminAgentToolPolicy, expectedRevision: number, expectedDisabledTools: string[]): boolean {
    return policy.revision === expectedRevision + 1 && sameDisabledTools(policy.disabledTools, expectedDisabledTools);
}
