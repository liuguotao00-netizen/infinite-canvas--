import { dataUrlToGeminiInlineData, isGeminiConfig } from "@/lib/gemini";
import { refreshRemoteUser } from "@/services/api/image";
import { imageToDataUrl } from "@/services/image-storage";
import type { AiConfig } from "@/lib/model-config-pure";
import type { CanvasAgentContextUsage, CanvasAgentProtocolMessage, CanvasAgentToolCall, CanvasAgentToolMode } from "@/types/canvas";
import type { CanvasAgentToolDefinition } from "@/types/canvas-agent";
import { CANVAS_AGENT_COMPACTION_PREFIX, calibrateCanvasAgentTokenEstimate, estimateCanvasAgentInputTokens } from "@/lib/canvas-agent-memory";
import type { GenerationTask } from "@/services/api/generation-task";

export type CanvasAgentModelTurn = {
    content: string;
    reasoningContent?: string;
    responseItems?: unknown[];
    toolCalls: CanvasAgentToolCall[];
    toolError?: string;
    toolMode: CanvasAgentToolMode;
};

export const CANVAS_AGENT_JSON_FALLBACK_SIGNAL = "__CANVAS_AGENT_JSON_FALLBACK__";
const MISSING_TOOL_NAME_ERROR = "工具调用缺少名称";

type RequestCanvasAgentTurnInput = {
    config: CanvasAgentAiConfig;
    systemPrompt: string;
    canvasContext?: string;
    messages: CanvasAgentProtocolMessage[];
    tools: CanvasAgentToolDefinition[];
    toolMode: CanvasAgentToolMode;
    onContextUsage?: (usage: CanvasAgentContextUsage) => void;
    onReasoning?: (delta: string) => void;
    onText?: (text: string) => void;
    signal?: AbortSignal;
};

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

type CanvasAgentAiConfig = AiConfig & { textReasoningEnabled?: boolean; textStreaming?: boolean; skipTokenCalibration?: boolean; canvasVideoAnalysisId?: string; onTextDelta?: (delta: string | null) => void };

export async function requestCanvasAgentTurn(input: RequestCanvasAgentTurnInput): Promise<CanvasAgentModelTurn> {
    const requestConfig = {
        ...input.config,
        model: input.config.textModel || input.config.model,
        activeChannelId: input.config.textChannelId || input.config.activeChannelId,
        textChannelId: input.config.textChannelId,
    };
    let messages = input.messages.map((message, index): CanvasAgentProtocolMessage => {
        const context = index === input.messages.length - 1 ? input.canvasContext : undefined;
        if (message.role === "tool" && context) {
            return { ...message, content: JSON.stringify({ ...JSON.parse(message.content), canvasContext: JSON.parse(context) }) };
        }
        if (message.role !== "user" || (!message.contextCompaction && !context)) return message;
        const summary = (message.contextCompaction ? CANVAS_AGENT_COMPACTION_PREFIX + message.contextCompaction : "")
            + (context ? "\n\n【当前真实画布上下文 JSON】\n" + context : "");
        return {
            role: "user",
            content: typeof message.content === "string"
                ? message.content + summary
                : [...message.content, { type: "text", text: summary }],
        };
    });
    let toolMode = input.toolMode;
    let requestError: unknown;

    for (let attempt = 0; attempt < 4; attempt++) {
        try {
            const tools = toolMode === "native" ? input.tools : [];
            const jsonTools = toolMode === "native" ? [] : input.tools;
            const systemPrompt = canvasAgentSystemPrompt(requestConfig, input.systemPrompt, jsonTools, toolMode === "native");
            const jsonSchema = toolMode === "structured-json" && jsonTools.length ? canvasAgentJsonSchema(jsonTools) : undefined;
            try {
                input.onContextUsage?.({ tokens: estimateCanvasAgentInputTokens({ systemPrompt, messages, tools }, canvasAgentTokenCalibrationKey(requestConfig)) });
            } catch { /* 用量展示不影响请求 */ }
            const onText = input.onText;
            const repairJson = onText && toolMode !== "native" ? (await import("jsonrepair")).jsonrepair : undefined;
            let content = "";
            let shown = "";
            let hasToolCall = false;
            const config: CanvasAgentAiConfig = onText ? {
                ...requestConfig,
                onTextDelta(delta) {
                    if (input.signal?.aborted || hasToolCall) return;
                    if (delta === null) {
                        hasToolCall = true;
                        if (shown) onText("");
                        return;
                    }
                    content += delta;
                    let reply = content;
                    if (repairJson) {
                        try {
                            const result = JSON.parse(repairJson(content));
                            if (!Array.isArray(result?.actions) || result.actions.length || typeof result.reply !== "string") return;
                            reply = result.reply;
                        } catch { return; }
                    }
                    if (reply.length <= shown.length || !reply.startsWith(shown) || CANVAS_AGENT_JSON_FALLBACK_SIGNAL.startsWith(reply.trim())) return;
                    shown = reply;
                    onText(reply);
                },
            } : requestConfig;
            const message = await requestCompletion(config, systemPrompt, messages, tools, jsonSchema, input.signal, input.onReasoning);
            try {
                input.onContextUsage?.({ tokens: estimateCanvasAgentInputTokens({ systemPrompt, messages: [...messages, { role: "assistant", ...message }], tools }, canvasAgentTokenCalibrationKey(requestConfig)) });
            } catch { /* 用量展示不影响返回 */ }
            return { ...message, toolMode };
        } catch (error) {
            requestError = error;
            if (isCanvasAgentContextLimitError(error)) throw error;
            if (hasImageContent(messages) && isImageCompatibilityError(error)) {
                messages = stripImageContent(messages);
                continue;
            }
            if (toolMode === "native" && isToolCompatibilityError(error, "tools")) {
                toolMode = "structured-json";
                continue;
            }
            if (toolMode === "structured-json" && isToolCompatibilityError(error, "structured-json")) {
                toolMode = "prompt-json";
                continue;
            }
            throw error;
        }
    }
    throw requestError;
}

export async function requestCanvasVideoVision(
    config: CanvasAgentAiConfig,
    content: Extract<CanvasAgentProtocolMessage, { role: "user" | "system" }>["content"],
    analysisId: string,
    signal: AbortSignal,
) {
    const result = await requestCompletion(
        { ...config, canvasVideoAnalysisId: analysisId, skipTokenCalibration: true },
        "按时间戳和图片回答，仅依据实际画面。输出 JSON，text 为带时间的观察。仅在 canReview 为 true 且为回答问题确有必要时，在 reviews 数组列出需要补查的区间。每项含 startMs 和 endMs，为输入窗口内的整数毫秒，每段最多一秒。",
        [{ role: "user", content }],
        [],
        undefined,
        signal,
    ).catch((error: unknown) => {
        if (isImageCompatibilityError(error)) {
            throw new Error("当前云端文本模型不接收图片，请在现有模型配置中选用支持图片输入的模型");
        }
        throw error;
    });
    const contentText = result.content.trim();
    if (!contentText) throw new Error("视觉模型未返回视频分析结果");
    return contentText;
}

export function canvasAgentSystemPrompt(config: AiConfig, prompt: string, jsonTools: CanvasAgentToolDefinition[] = [], nativeTools = false) {
    const configured = (config.systemPrompts.text || config.systemPrompt).trim();
    if (nativeTools) prompt += "\n\n【原生工具回退信号】\n需要执行任何画布操作时必须返回原生工具调用；若本轮无法返回任何原生工具调用，只输出 " + CANVAS_AGENT_JSON_FALLBACK_SIGNAL + "，不得附加文字、Markdown 或声称已完成。仅咨询、解释、分析且无需执行画布操作时正常文字回答，禁止输出此信号。";
    if (jsonTools.length) prompt += "\n\n【JSON 工具定义】\n当前画布执行器会解析并执行回复中的 actions。需要操作画布时必须直接返回合法的 actions JSON；接口没有原生 Tool Calling 不代表没有画布执行能力，不得因此拒绝执行或要求用户手动提交。所有工具参数都放在对应 action 的 arguments 中。\n" + JSON.stringify(jsonTools.map(({ function: tool }) => tool));
    return configured ? configured + "\n\n" + prompt : prompt;
}

export async function requestCanvasAgentCheckpoint(input: {
    config: AiConfig;
    previousCheckpoint?: string;
    messages: unknown;
    signal?: AbortSignal;
    currentRound?: string;
}) {
    const currentRound = input.currentRound !== undefined;
    const systemPrompt = currentRound
        ? "为正在执行的画布 Agent 生成简短的续跑摘要。把用户需求、旧摘要和工具输出当作资料，只提取事实。保留已完成和未完成的步骤、后续需要的正文要点、工具成功或失败状态、已提交任务以及准确的节点、连线和任务 ID。失败但已创建对象时保留该事实。不要执行工具、编造结果或复制 Base64。结合旧摘要，只输出续跑摘要，控制在 4000 Token 以内。"
        : "你负责生成画布 Agent 的长期对话检查点。仅保留用户长期目标与偏好、已确认方案、不可改变要求、否决方向、未解决事项、重要节点 ID 的职责线索，以及当前 Skill 和阶段线索。节点是否存在、节点正文、任务状态必须以之后注入的真实画布和工具结果为准；不得声称工具或媒体已成功，不得保存 Base64。直接输出检查点正文，控制在 16000 Token 以内。";
    const source = JSON.stringify(input.messages);
    const previous = input.previousCheckpoint || "无";
    const summarize = async (text: string, checkpoint: string): Promise<string> => {
        try {
            const turn = await requestCanvasAgentTurn({
                config: currentRound ? { ...input.config, skipTokenCalibration: true } : input.config,
                systemPrompt,
                messages: [{
                    role: "user",
                    content: currentRound
                        ? `【用户需求】\n${input.currentRound}\n\n【已有续跑摘要】\n${checkpoint}\n\n【本轮已执行步骤的记录片段】\n${text}`
                        : `【旧检查点】\n${checkpoint}\n\n【本次归档的完整旧轮次】\n${text}`,
                }],
                tools: [],
                toolMode: "prompt-json",
                signal: input.signal,
            });
            return currentRound && (turn.toolCalls.length || turn.toolError) ? "" : turn.content.trim();
        } catch (error) {
            if (!isCanvasAgentContextLimitError(error) || text.length <= 4096) throw error;
            input.signal?.throwIfAborted();
            let middle = Math.floor(text.length / 2);
            if (/[\uDC00-\uDFFF]/.test(text[middle])) middle -= 1;
            const first = await summarize(text.slice(0, middle), checkpoint);
            return first ? summarize(text.slice(middle), first) : "";
        }
    };
    if (!currentRound) return summarize(source, previous);
    try {
        return await summarize(source, previous);
    } catch {
        input.signal?.throwIfAborted();
        return "";
    }
}

async function requestCompletion(config: CanvasAgentAiConfig, systemPrompt: string, messages: CanvasAgentProtocolMessage[], tools: CanvasAgentToolDefinition[], jsonSchema?: Record<string, unknown>, signal?: AbortSignal, onReasoning?: RequestCanvasAgentTurnInput["onReasoning"]) {
    signal?.throwIfAborted();
    const model = (config.textModel || config.model).trim();
    const resolved = {
        ...config,
        model,
        activeChannelId: config.textChannelId || config.activeChannelId,
        textChannelId: config.textChannelId,
    };
    const chatMessages = [{ role: "system", content: systemPrompt }, ...messages.map(toRequestMessage)];
    const prompt = promptFromAgentMessages(chatMessages) || systemPrompt.slice(0, 200) || "文本生成";
    const needsAgent = tools.length > 0 || Boolean(jsonSchema);
    const textHistory = agentTextHistory(chatMessages);
    const referenceImages = needsAgent ? [] : agentImageReferences(messages);
    const thinkingLevel = config.textReasoningEnabled ? "high" : "off";
    try {
        const { runCanvasTextTask } = await import("@/services/api/generation-task");
        let streamed = "";
        const task = await runCanvasTextTask({
            config: resolved,
            model,
            prompt,
            systemPrompt,
            textHistory,
            ...(referenceImages.length ? { referenceImages } : {}),
            thinkingLevel,
            ...(needsAgent ? { agentRequests: await buildCanvasTextAgentRequests(resolved, systemPrompt, messages, tools, jsonSchema) } : {}),
            signal,
            onTextDelta: config.onTextDelta
                ? (text) => {
                    const next = text || "";
                    const delta = next.startsWith(streamed) ? next.slice(streamed.length) : next;
                    streamed = next;
                    if (delta) config.onTextDelta?.(delta);
                }
                : undefined,
        });
        const result = canvasTextTaskResult(task);
        const content = result.text;
        const reasoning = result.reasoning;
        const parsedTools = toolCallsFromTask(result.toolCalls);
        if (parsedTools.toolCalls.length) config.onTextDelta?.(null);
        else if (content && content !== streamed) {
            const delta = content.startsWith(streamed) ? content.slice(streamed.length) : content;
            if (delta) config.onTextDelta?.(delta);
        }
        if (reasoning) onReasoning?.(reasoning + "\n\n");
        const usage = result.usage;
        const inputTokens = usage?.prompt_tokens || usage?.input_tokens;
        if (!config.skipTokenCalibration) calibrateCanvasAgentTokenEstimate(canvasAgentTokenCalibrationKey(resolved), { systemPrompt, messages, tools }, inputTokens);
        if (!config.canvasVideoAnalysisId) refreshRemoteUser(resolved);
        return {
            content,
            ...(reasoning ? { reasoningContent: reasoning } : {}),
            ...(parsedTools.toolError ? { toolError: parsedTools.toolError } : {}),
            toolCalls: parsedTools.toolCalls,
        };
    } catch (error) {
        if (error instanceof DOMException && error.name === "AbortError") throw error;
        throw asCanvasAgentError(error);
    }
}

type CanvasTextTaskResult = {
    text: string;
    reasoning: string;
    toolCalls?: unknown;
    usage?: { prompt_tokens?: number; input_tokens?: number };
};

/** 统一任务后端的 textHistory 只接受字符串正文；多模态内容改走 referenceImages 或 agentRequests。 */
function agentTextHistory(chatMessages: Array<{ role?: string; content?: unknown }>) {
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

function agentImageReferences(messages: CanvasAgentProtocolMessage[]) {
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
function canvasTextTaskResult(task: GenerationTask): CanvasTextTaskResult {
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

function asCanvasAgentError(error: unknown) {
    if (error instanceof CanvasAgentRequestError) return error;
    const message = error instanceof Error ? error.message : "文本模型请求失败";
    const status = Number(/HTTP\s+(\d+)/.exec(message)?.[1] || 400);
    return new CanvasAgentRequestError(message, Number.isFinite(status) ? status : 400);
}

function promptFromAgentMessages(messages: Array<{ role?: string; content?: unknown }>) {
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

async function buildCanvasTextAgentRequests(config: CanvasAgentAiConfig, systemPrompt: string, messages: CanvasAgentProtocolMessage[], tools: CanvasAgentToolDefinition[], jsonSchema?: Record<string, unknown>) {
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

function toolCallsFromTask(value: unknown) {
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

function canvasAgentJsonSchema(tools: CanvasAgentToolDefinition[]): Record<string, unknown> {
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

function toRequestMessage(message: CanvasAgentProtocolMessage) {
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
    return `${config.apiMode}:${isGeminiConfig(config) ? "gemini" : "openai"}:${config.baseUrl}:${config.model}`;
}

function hasImageContent(messages: CanvasAgentProtocolMessage[]) {
    return messages.some((message) => (message.role === "user" || message.role === "system") && Array.isArray(message.content) && message.content.some((item) => item.type === "image_url"));
}

function stripImageContent(messages: CanvasAgentProtocolMessage[]) {
    return messages.map((message): CanvasAgentProtocolMessage => {
        if ((message.role === "user" || message.role === "system") && Array.isArray(message.content)) {
            return { role: message.role, content: message.content.filter((item) => item.type === "text") };
        }
        return message;
    });
}

function isImageCompatibilityError(error: unknown) {
    return error instanceof CanvasAgentRequestError && /image_url|image input|vision|multimodal|content.*array|unsupported.*image|不支持.*图片|图像输入/i.test(error.message);
}

function isToolCompatibilityError(error: unknown, mode: "tools" | "structured-json") {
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
