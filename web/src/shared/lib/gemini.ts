import { channelProtocolForConfig, type AiConfig } from "@/shared/lib/model-config-pure";

const GEMINI_PROTOCOL = "gemini" as const;


export function isGeminiConfig(config: AiConfig, model = config.model) {
    return channelProtocolForConfig({ ...config, model }) === GEMINI_PROTOCOL;
}
