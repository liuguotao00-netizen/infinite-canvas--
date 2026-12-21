import { runCanvasTextTask } from "@/shared/api/generation-task/generation-task";
import { refreshCurrentUser } from "@/shared/auth/auth-session";
import { nanoid } from "nanoid";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasAgentContextUsage, CanvasAgentProtocolMessage, CanvasAgentToolCall, CanvasAgentToolMode } from "@/shared/types/canvas";
import type { CanvasAgentToolDefinition } from "@/shared/types/canvas-agent";
import { CANVAS_AGENT_COMPACTION_PREFIX, calibrateCanvasAgentTokenEstimate, estimateCanvasAgentInputTokens } from "@/shared/lib/canvas-agent-memory";
import { type CanvasAgentAiConfig, agentTextHistory, agentImageReferences, asCanvasAgentError, buildCanvasTextAgentRequests, canvasAgentJsonSchema, canvasAgentTokenCalibrationKey, canvasTextTaskResult, hasImageContent, isCanvasAgentContextLimitError, isImageCompatibilityError, isToolCompatibilityError, promptFromAgentMessages, stripImageContent, toRequestMessage, toolCallsFromTask } from "./canvas-agent-protocol";

export { canvasAgentTokenCalibrationKey, isCanvasAgentContextLimitError } from "./canvas-agent-protocol";

type CanvasAgentModelTurn = {
    content: string;
    reasoningContent?: string;
    responseItems?: unknown[];
    toolCalls: CanvasAgentToolCall[];
    toolError?: string;
    toolMode: CanvasAgentToolMode;
};

export const CANVAS_AGENT_JSON_FALLBACK_SIGNAL = "__CANVAS_AGENT_JSON_FALLBACK__";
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

    for (let fallbackStep = 0; fallbackStep < 4; fallbackStep += 1) {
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
        let streamed = "";
        const clientTaskId = `client_text_task_${nanoid()}`;
        const task = await runCanvasTextTask({
            config: resolved,
            model,
            prompt,
            systemPrompt,
            textHistory,
            clientTaskId,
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
        if (!config.canvasVideoAnalysisId) await refreshCurrentUser().catch(() => undefined);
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
