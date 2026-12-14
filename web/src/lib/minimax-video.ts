import type { AiConfig } from "@/stores/use-config-store";

export function isMiniMaxH3Config(_config: AiConfig, modelName: string) {
    return modelName.trim().toLowerCase() === "minimax-h3";
}
