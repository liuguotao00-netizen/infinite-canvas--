import { dataUrlToGeminiInlineData, isGeminiConfig } from "@/shared/lib/gemini";
import { imageToDataUrl } from "@/shared/media/image-storage";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasAgentProtocolMessage, CanvasAgentToolCall } from "@/shared/types/canvas";
import type { CanvasAgentToolDefinition } from "@/shared/types/canvas-agent";
import type { GenerationTask } from "@/shared/api/generation-task/generation-task-types";

/** 画布 Agent 请求错误：携带 HTTP 状态与供应商错误码，供兼容性降级判断。 */
class CanvasAgentRequestError extends Error {
    status: number;
    code?: string;

    constructor(message: string, status: number, code?: string) {
        super(message);
        this.name = "CanvasAgentRequestError";
        this.status = status;
        this.code = code;
    }
}

/** 画布 Agent 文本请求配置：在通用 AiConfig 上追加流式/校准/视频分析上下文开关。 */
export type CanvasAgentAiConfig = AiConfig & { textReasoningEnabled?: boolean; textStreaming?: boolean; skipTokenCalibration?: boolean; canvasVideoAnalysisId?: string; onTextDelta?: (delta: string | null) => void };

const MISSING_TOOL_NAME_ERROR = "工具调用缺少名称";

type CanvasTextTaskResult = {
    text: string;
    reasoning: string;
    toolCalls?: unknown;
    usage?: { prompt_tokens?: number; input_tokens?: number };
};

/** 统一任务后端的 textHistory 只接受字符串正文；多模态内容改走 referenceImages 或 agentRequests。 */
export function agentTextHistory(chatMessages: Array<{ role?: string; content?: unknown }>) {
    return chatMessages.flatMap((message) => {
        const role = typeof message.role === "string" ? message.role : "";
        if (!role) return [];
        const content = agentContentText(message.content);
        return content ? [{ role, content }] : [];
    });
}

function agentContentText(content: unknown): string {
    if (typeof content === "string") return content;
    if (!Array.isArray(content)) return "";
    return content
        .map((part) => {
            if (!part || typeof part !== "object") return "";
            const text = (part as { text?: unknown }).text;
            return typeof text === "string" ? text : "";
        })
        .join("\n")
        .trim();
}

export function agentImageReferences(messages: CanvasAgentProtocolMessage[]) {
    const images: Array<{ dataUrl: string }> = [];
    for (const message of messages) {
        if ((message.role !== "user" && message.role !== "system") || !Array.isArray(message.content)) continue;
        for (const part of message.content) {
            if (part.type !== "image_url") continue;
            const url = typeof part.image_url?.url === "string" ? part.image_url.url.trim() : "";
            if (url) images.push({ dataUrl: url });
        }
    }
    return images;
}

/** 统一任务只把结果列在 resultJson；工具调用、思考与用量都在其中，需先从 resultJson 还原。 */
export function canvasTextTaskResult(task: GenerationTask): CanvasTextTaskResult {
    let result: Record<string, unknown> = {};
    if (task.resultJson?.trim()) {
        try {
            const parsed = JSON.parse(task.resultJson);
            if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) result = parsed as Record<string, unknown>;
        } catch {
            result = {};
        }
    }
    const text = typeof task.text === "string" && task.text ? task.text : typeof result.text === "string" ? result.text : "";
    const reasoning = typeof result.reasoning === "string" ? result.reasoning : "";
    const usage = result.usage && typeof result.usage === "object" ? (result.usage as CanvasTextTaskResult["usage"]) : undefined;
    return { text, reasoning, ...(Array.isArray(result.toolCalls) ? { toolCalls: result.toolCalls } : {}), ...(usage ? { usage } : {}) };
}

export function asCanvasAgentError(error: unknown) {
    if (error instanceof CanvasAgentRequestError) return error;
    const message = error instanceof Error ? error.message : "文本模型请求失败";
    const status = Number(/HTTP\s+(\d+)/.exec(message)?.[1] || 400);
    return new CanvasAgentRequestError(message, Number.isFinite(status) ? status : 400);
}

export function promptFromAgentMessages(messages: Array<{ role?: string; content?: unknown }>) {
    for (let index = messages.length - 1; index >= 0; index -= 1) {
        if (messages[index].role === "system") continue;
        const content = messages[index].content;
        if (typeof content === "string" && content.trim()) return content.trim();
        if (Array.isArray(content)) {
            const text = content.map((part) => part && typeof part === "object" && "text" in part ? String((part as { text?: string }).text || "") : "").join("").trim();
            if (text) return text;
        }
    }
    return "";
}

export async function buildCanvasTextAgentRequests(config: CanvasAgentAiConfig, systemPrompt: string, messages: CanvasAgentProtocolMessage[], tools: CanvasAgentToolDefinition[], jsonSchema?: Record<string, unknown>) {
    const chatMessages = [{ role: "system", content: systemPrompt }, ...messages.map(toRequestMessage)];
    const chatCompletion: Record<string, unknown> = { messages: chatMessages };
    if (tools.length) {
        chatCompletion.tools = tools;
        chatCompletion.tool_choice = "auto";
    }
    if (jsonSchema) chatCompletion.response_format = { type: "json_schema", json_schema: { name: "canvas_agent_actions", schema: jsonSchema } };
    const requests: Record<string, unknown> = {
        canonical: {
            messages: chatMessages,
            tools: tools.map((tool) => tool.function),
            toolChoice: tools.length ? "auto" : undefined,
            systemPrompt,
        },
        chatCompletion,
    };
    if (config.apiMode === "responses") {
        const responses: Record<string, unknown> = {
            instructions: systemPrompt,
            input: messages.flatMap(toResponsesInput),
            store: false,
        };
        if (tools.length) {
            responses.tools = tools.map((tool) => ({ type: "function", ...tool.function }));
            responses.tool_choice = "auto";
        }
        if (jsonSchema) responses.text = { format: { type: "json_schema", name: "canvas_agent_actions", schema: jsonSchema } };
        requests.responses = responses;
    }
    if (isGeminiConfig(config)) requests.gemini = await buildGeminiAgentBody(config, systemPrompt, messages, tools, jsonSchema);
    return requests;
}

async function buildGeminiAgentBody(config: CanvasAgentAiConfig, systemPrompt: string, messages: CanvasAgentProtocolMessage[], tools: CanvasAgentToolDefinition[], jsonSchema?: Record<string, unknown>) {
    const contents = await Promise.all(messages.filter((message) => message.role !== "system").map(async (message) => {
        if (message.role === "assistant") {
            return {
                role: "model",
                parts: [
                    ...(message.content ? [{ text: message.content }] : []),
                    ...(message.toolCalls || []).map((call) => ({ functionCall: { name: call.name, args: call.arguments } })),
                ],
            };
        }
        if (message.role === "tool") {
            return { role: "user", parts: [{ functionResponse: { name: message.name, response: parseGeminiToolResponse(message.content) } }] };
        }
        const parts = await Promise.all((typeof message.content === "string" ? [{ type: "text" as const, text: message.content }] : message.content).map(async (part) => {
            if (part.type === "text") return { text: part.text };
            return dataUrlToGeminiInlineData(await imageToDataUrl({ dataUrl: part.image_url.url, url: part.image_url.url }));
        }));
        return { role: "user", parts };
    }));
    const extraSystemParts = messages.flatMap((message) => message.role !== "system" ? [] : typeof message.content === "string" ? [{ text: message.content }] : message.content.flatMap((part) => part.type === "text" ? [{ text: part.text }] : []));
    return {
        model: config.model,
        systemInstruction: { parts: [{ text: systemPrompt }, ...extraSystemParts] },
        contents,
        ...(tools.length ? { tools: [{ functionDeclarations: tools.map((tool) => tool.function) }] } : {}),
        ...(jsonSchema ? { generationConfig: { responseFormat: { text: { mimeType: "application/json", schema: jsonSchema } } } } : {}),
    };
}

export function toolCallsFromTask(value: unknown) {
    if (!Array.isArray(value)) return { toolCalls: [] as CanvasAgentToolCall[] };
    let toolError: string | undefined;
    const toolCalls = value.flatMap((item, index) => {
        if (!item || typeof item !== "object") return [];
        const call = item as { id?: string; name?: string; arguments?: unknown; function?: { name?: string; arguments?: unknown } };
        const name = (call.name || call.function?.name || "").trim();
        if (!name) {
            toolError = MISSING_TOOL_NAME_ERROR;
            return [];
        }
        return [{ id: call.id || "tool-call-" + index, name, ...parseToolArguments(call.arguments ?? call.function?.arguments) }];
    });
    return { toolCalls, ...(toolError ? { toolError } : {}) };
}

export function canvasAgentJsonSchema(tools: CanvasAgentToolDefinition[]): Record<string, unknown> {
    return {
        type: "object",
        properties: {
            actions: {
                type: "array",
                maxItems: tools.some(({ function: tool }) => tool.name === "present_choices") ? 13 : 12,
                items: {
                    type: "object",
                    properties: {
                        tool: { type: "string", enum: tools.map(({ function: tool }) => tool.name) },
                        arguments: { type: "object", additionalProperties: true },
                    },
                    required: ["tool", "arguments"],
                    additionalProperties: false,
                },
            },
            reply: { type: "string" },
        },
        required: ["actions", "reply"],
        additionalProperties: false,
    };
}

function parseGeminiToolResponse(value: string) {
    try {
        const parsed = JSON.parse(value);
        return parsed && typeof parsed === "object" ? parsed : { result: parsed };
    } catch {
        return { result: value };
    }
}

export function toRequestMessage(message: CanvasAgentProtocolMessage) {
    if (message.role === "assistant") {
        return {
            role: "assistant",
            content: message.content || null,
            ...(message.reasoningContent !== undefined ? { reasoning_content: message.reasoningContent } : {}),
            ...(message.toolCalls?.length
                ? {
                      tool_calls: message.toolCalls.map((toolCall) => ({
                          id: toolCall.id,
                          type: "function",
                          function: { name: toolCall.name, arguments: JSON.stringify(toolCall.arguments) },
                      })),
                  }
                : {}),
        };
    }
    if (message.role === "tool") {
        return {
            role: "tool",
            content: message.content,
            tool_call_id: message.toolCallId,
            name: message.name,
        };
    }
    return { role: message.role, content: message.content };
}

function toResponsesInput(message: CanvasAgentProtocolMessage): unknown[] {
    if (message.role === "assistant") {
        if (message.responseItems?.length) return message.responseItems;
        return [
            ...(message.content ? [{ role: "assistant", content: message.content }] : []),
            ...(message.toolCalls || []).map((toolCall) => ({ type: "function_call", call_id: toolCall.id, name: toolCall.name, arguments: JSON.stringify(toolCall.arguments) })),
        ];
    }
    if (message.role === "tool") return [{ type: "function_call_output", call_id: message.toolCallId, output: message.content }];
    return [{
        role: message.role,
        content: typeof message.content === "string" ? message.content : message.content.map((part) => part.type === "text" ? { type: "input_text", text: part.text } : { type: "input_image", image_url: part.image_url.url }),
    }];
}

function parseToolArguments(value: unknown): Pick<CanvasAgentToolCall, "arguments" | "argumentsError"> {
    if (value === undefined) return { arguments: {} };
    try {
        const parsed = typeof value === "string" ? JSON.parse(value) : value;
        return parsed && typeof parsed === "object" && !Array.isArray(parsed)
            ? { arguments: parsed as Record<string, unknown> }
            : { arguments: {}, argumentsError: "工具 arguments 必须是 JSON 对象" };
    } catch {
        return { arguments: {}, argumentsError: "工具 arguments 不是合法 JSON" };
    }
}

export function canvasAgentTokenCalibrationKey(config: AiConfig) {
    return `${config.apiMode}:${isGeminiConfig(config) ? "gemini" : "openai"}:${config.textChannelId || config.activeChannelId}:${config.model}`;
}

export function hasImageContent(messages: CanvasAgentProtocolMessage[]) {
    return messages.some((message) => (message.role === "user" || message.role === "system") && Array.isArray(message.content) && message.content.some((item) => item.type === "image_url"));
}

export function stripImageContent(messages: CanvasAgentProtocolMessage[]) {
    return messages.map((message): CanvasAgentProtocolMessage => {
        if ((message.role === "user" || message.role === "system") && Array.isArray(message.content)) {
            return { role: message.role, content: message.content.filter((item) => item.type === "text") };
        }
        return message;
    });
}

export function isImageCompatibilityError(error: unknown) {
    return error instanceof CanvasAgentRequestError && /image_url|image input|vision|multimodal|content.*array|unsupported.*image|不支持.*图片|图像输入/i.test(error.message);
}

export function isToolCompatibilityError(error: unknown, mode: "tools" | "structured-json") {
    if (!(error instanceof CanvasAgentRequestError)) return false;
    if ([401, 403, 408, 409, 429].includes(error.status) || error.status >= 500) return false;

    const detail = `${error.code || ""} ${error.message}`.replace(/[_-]+/g, " ").replace(/\s+/g, " ");
    const target = mode === "tools"
        ? String.raw`\btools?\b|\btool[\s.]*(?:choice|calls?|calling)\b|\bfunction[\s.]*(?:calls?|calling|declarations?)\b|工具调用|函数调用`
        : String.raw`\bresponse[\s.]*format\b|\bjson[\s.]*schema\b|\btext[\s.]*format\b|\bresponse[\s.]*mime[\s.]*type\b|\bstructured output\b|结构化输出`;
    if (!new RegExp(target, "i").test(detail)) return false;
    if (mode === "tools" && /\btools?\s*\[\s*\d+\s*\].*\b(?:parameters?|properties|required|additional\s*properties|schema)\b|\binvalid schema for function\b/i.test(detail)) return false;
    if (mode === "structured-json" && /\binvalid (?:json )?schema\b|\bschema (?:validation|violation)\b|\b(?:properties|required|additional\s*properties)\b/i.test(detail)) return false;

    const issue = String.raw`\bunsupported\b|\b(?:does\s+not|doesn't|do\s+not|don't|not)\s+support(?:ed|s|ing)?\b|\b(?:not allowed|not permitted|must be none|unavailable|disabled|not\s+(?:available|enabled|implemented))\b|\b(?:unknown|unrecognized|invalid)\s+(?:(?:request|input)\s+)?(?:field|parameter|argument)\b|不支持|不允许|不可用|未启用|未实现|未知(?:字段|参数)`;
    return new RegExp(`(?:${target}).{0,80}(?:${issue})|(?:${issue}).{0,80}(?:${target})`, "i").test(detail);
}

export function isCanvasAgentContextLimitError(error: unknown) {
    if (!(error instanceof CanvasAgentRequestError)) return false;
    return /context_length_exceeded|maximum context|context window|prompt too long|token limit|上下文长度|上下文超限|输入过长/i.test(`${error.code || ""} ${error.message}`);
}
