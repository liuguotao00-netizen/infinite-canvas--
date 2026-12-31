const modelChannelProtocols = [
    { value: "openai", label: "OpenAI", baseUrl: "https://api.openai.com" },
    { value: "gemini", label: "Gemini", baseUrl: "https://generativelanguage.googleapis.com" },
] as const;

export type ModelChannelProtocol = (typeof modelChannelProtocols)[number]["value"];
export const modelChannelProtocolOptions = modelChannelProtocols.map(({ value, label }) => ({ label, value }));

/** channel_models.protocol 或逻辑模型投影 protocol：RunningHub / ComfyUI / 统一工作流执行协议，不是渠道连接类型。 */
export function isWorkflowProviderProtocol(protocol: string) {
    const value = protocol.trim().toLowerCase();
    return value === "workflow" || value.startsWith("runninghub-workflow-") || value.startsWith("comfyui-workflow-");
}

export function workflowProviderFromProtocol(protocol: string): "runninghub" | "comfyui" | "" {
    const value = protocol.trim().toLowerCase();
    if (value.startsWith("comfyui-workflow-")) return "comfyui";
    if (value.startsWith("runninghub-workflow-")) return "runninghub";
    return "";
}
