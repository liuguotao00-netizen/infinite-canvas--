import type { AiConfig } from "@/shared/lib/model-config-pure";
import { catalogTextThinkingCapability } from "@/shared/lib/catalog-capability";
import type { CanvasAgentConfig } from "@/shared/types/canvas";

export const DEFAULT_CANVAS_AGENT_MAX_CREDITS = 200;
export const MAX_CANVAS_AGENT_CREDITS = 1_000_000;
export const DEFAULT_CANVAS_AGENT_SESSION_CREDITS_MICROCREDITS = DEFAULT_CANVAS_AGENT_MAX_CREDITS * 1_000_000;

type CanvasAgentTextSelection = {
    model: string;
    textModel: string;
    textChannelId: string;
    activeChannelId: string;
};

/** 统一解析 Agent 文本模型/渠道：Agent 选择优先，缺省回退全局文本模型。 */
export function resolveCanvasAgentTextSelection(
    agentConfig: Pick<CanvasAgentConfig, "textModel" | "textChannelId"> | undefined,
    effectiveConfig: AiConfig,
): CanvasAgentTextSelection {
    const model = (agentConfig?.textModel || effectiveConfig.textModel || effectiveConfig.model || "").trim();
    const textChannelId = (
        (agentConfig?.textModel && agentConfig.textChannelId)
            ? agentConfig.textChannelId
            : effectiveConfig.textChannelId
                || effectiveConfig.activeChannelId
                || ""
    ).trim();
    return { model, textModel: model, textChannelId, activeChannelId: textChannelId || effectiveConfig.activeChannelId };
}

export function normalizeCanvasAgentMaxCredits(value: unknown) {
    const numeric = typeof value === "number" ? value : Number(value);
    if (!Number.isFinite(numeric) || numeric <= 0) return DEFAULT_CANVAS_AGENT_MAX_CREDITS;
    return Math.min(MAX_CANVAS_AGENT_CREDITS, numeric);
}

/** 规范化可选上限（最大步数/最大生成任务数/最大视频秒数）：0 统一表示不限制，正数夹到 max（默认 9999）。 */
export function normalizeCanvasAgentLimit(value: unknown, max = 9999) {
    const numeric = typeof value === "number" ? value : Number(value);
    if (!Number.isFinite(numeric) || numeric <= 0) return 0;
    return Math.min(max, Math.floor(numeric));
}

const THINKING_PREFERENCE_PREFIX = "mfncanvas:agent-thinking-level:";

function readCanvasAgentThinkingPreference(model: string): string | undefined {
    if (typeof window === "undefined" || !model) return undefined;
    try {
        const value = window.localStorage.getItem(THINKING_PREFERENCE_PREFIX + model)?.trim().toLowerCase();
        return value || undefined;
    } catch {
        return undefined;
    }
}

export function writeCanvasAgentThinkingPreference(model: string, level: string) {
    if (typeof window === "undefined" || !model) return;
    try {
        window.localStorage.setItem(THINKING_PREFERENCE_PREFIX + model, level);
    } catch { /* 本地偏好保存失败不影响发送 */ }
}

export function resolveCanvasAgentThinkingLevel(input: {
    agentConfig: Pick<CanvasAgentConfig, "textModel" | "textChannelId" | "textThinkingLevel">;
    effectiveConfig: AiConfig;
    sessionThinkingLevel?: string;
}): { level: string; capability: ReturnType<typeof catalogTextThinkingCapability>; model: string; channelId: string } {
    const selection = resolveCanvasAgentTextSelection(input.agentConfig, input.effectiveConfig);
    const model = selection.model;
    const channelId = selection.textChannelId || input.effectiveConfig.textChannelId || input.effectiveConfig.activeChannelId || "";
    const capability = catalogTextThinkingCapability(input.effectiveConfig, model, channelId);
    const allowed = (value: string | undefined) => {
        const normalized = String(value || "").trim().toLowerCase();
        if (!normalized) return "";
        if (!capability.supports) return normalized === "off" ? "off" : "";
        return normalized === "off" || capability.levels.includes(normalized) ? normalized : "";
    };
    const preference = allowed(readCanvasAgentThinkingPreference(model));
    const explicit = allowed(input.agentConfig.textThinkingLevel);
    const session = allowed(input.sessionThinkingLevel);
    const level = (capability.supports ? (explicit || preference || session || capability.defaultLevel) : "off");
    return { level, capability, model, channelId };
}
