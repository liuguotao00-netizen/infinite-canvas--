import { catalogModelProtocol, type AiConfig } from "@/stores/use-config-store";

export type VideoSettingsVariant = "jimeng" | "seedance" | "kling" | "contract";

const JIMENG_PROTOCOLS = new Set(["volcengine-jimeng-video"]);
const SEEDANCE_PROTOCOLS = new Set([
    "volcengine-ark-video",
    "volcengine-ark-seedance-25",
    "volcengine-ark-agent-plan-video",
]);
const KLING_PROTOCOLS = new Set([
    "kling-video",
    "kling-omni-video",
    "fal-kling-video",
]);

/** 只认 catalog / modelCosts 协议 ID，禁止模型名子串。 */
export function resolveVideoSettingsVariant(config: AiConfig, model?: string): VideoSettingsVariant {
    const modelKey = (model || config.model || config.videoModel || "").trim();
    const protocol = catalogModelProtocol(config, modelKey, config.videoChannelId || config.activeChannelId).trim().toLowerCase();
    if (JIMENG_PROTOCOLS.has(protocol) || protocol.includes("jimeng-video")) return "jimeng";
    if (SEEDANCE_PROTOCOLS.has(protocol) || protocol.includes("seedance") || protocol.includes("ark-video")) return "seedance";
    if (KLING_PROTOCOLS.has(protocol) || protocol.includes("kling")) return "kling";
    return "contract";
}
