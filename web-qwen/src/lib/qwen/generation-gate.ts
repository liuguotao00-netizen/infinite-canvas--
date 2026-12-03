/** 仅宿主 MCP tool 回调期间允许千问用户发起生成（避免 UI 直达绕过积分）。 */
let hostGenerationDepth = 0;

export function beginQwenHostGeneration() {
    hostGenerationDepth += 1;
}

export function endQwenHostGeneration() {
    hostGenerationDepth = Math.max(0, hostGenerationDepth - 1);
}

export function isQwenHostGenerationAllowed() {
    return hostGenerationDepth > 0;
}

export async function withQwenHostGeneration<T>(fn: () => Promise<T>): Promise<T> {
    beginQwenHostGeneration();
    try {
        return await fn();
    } finally {
        endQwenHostGeneration();
    }
}

export const QWEN_MCP_GENERATION_HEADER = "X-Qwen-Mcp-Generation";

export function qwenMcpGenerationHeaders(): Record<string, string> {
    if (!isQwenHostGenerationAllowed()) return {};
    return { [QWEN_MCP_GENERATION_HEADER]: "1" };
}
