import type { AiConfig } from "@/lib/model-config-pure";

export function isMiniMaxH3Config(_config: AiConfig, modelName: string) {
    return modelName.trim().toLowerCase() === "minimax-h3";
}
