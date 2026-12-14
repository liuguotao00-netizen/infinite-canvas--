export const modelChannelProtocols = [
    { value: "openai", label: "OpenAI", baseUrl: "https://api.openai.com" },
    { value: "gemini", label: "Gemini", baseUrl: "https://generativelanguage.googleapis.com" },
] as const;

export type ModelChannelProtocol = (typeof modelChannelProtocols)[number]["value"];
export const modelChannelProtocolOptions = modelChannelProtocols.map(({ value, label }) => ({ label, value }));
export const modelChannelDefaultBaseUrls = Object.fromEntries(modelChannelProtocols.map(({ value, baseUrl }) => [value, baseUrl])) as Record<ModelChannelProtocol, string>;

/** channel_models.protocol：RunningHub / ComfyUI 工作流执行协议，不是渠道连接类型。 */
export function isWorkflowProviderProtocol(protocol: string) {
    const value = protocol.trim().toLowerCase();
    return value.startsWith("runninghub-workflow-") || value.startsWith("comfyui-workflow-");
}

export function workflowProviderFromProtocol(protocol: string): "runninghub" | "comfyui" | "" {
    const value = protocol.trim().toLowerCase();
    if (value.startsWith("comfyui-workflow-")) return "comfyui";
    if (value.startsWith("runninghub-workflow-")) return "runninghub";
    return "";
}

/** 用户本地模型渠道的目录格式，对应上游 /models 与 /v1beta/models */
export const localApiFormatOptions = [
    { value: "openai", label: "OpenAI /models" },
    { value: "gemini", label: "Gemini /v1beta/models" },
] as const;

export type LocalApiFormat = (typeof localApiFormatOptions)[number]["value"];
