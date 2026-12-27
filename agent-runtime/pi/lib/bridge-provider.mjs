import { createAssistantMessageEventStream } from "@earendil-works/pi-ai";
import {
    EMPTY_USAGE,
    PROTOCOL_VERSION,
    ZERO_COST,
    combineSignals,
    isAbortError,
    normalizeThinkingLevel,
    normalizeUsage,
    parseToolArguments,
    recordToolCallMeta,
    sha256Hex,
} from "./protocol.mjs";

// 注册虚拟 canvas-bridge Provider：调用 Go Bridge /model 并将权威整步响应直接交付 Pi Session，
// 彻底消除旧 48 段 splitChunks 假流式与 payload.taskId 透传；异常分类统一使用 isAbortError(error, combinedSignal)。
export function registerBridgeProvider({
    modelRuntime,
    request,
    bridgeUrl,
    bearer,
    runId,
    maxSteps,
    openAITools,
    toolCallMeta,
    runAbortController,
    bridgePost,
    onError,
}) {
    const modelInfo = request.model || {};
    const modelId = String(modelInfo.id || "canvas-bridge-model");
    const providerId = String(modelInfo.provider || "canvas-bridge");
    const modelDefinition = {
        type: "chat",
        id: modelId,
        name: String(modelInfo.name || modelId),
        reasoning: Boolean(modelInfo.reasoning),
        input: modelInfo.supportsImages ? ["text", "image"] : ["text"],
        cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
        contextWindow: Number(modelInfo.contextWindow) > 0 ? Number(modelInfo.contextWindow) : 128000,
        maxTokens: Number(modelInfo.maxTokens) > 0 ? Number(modelInfo.maxTokens) : 16384,
    };

    let modelCalls = 0;

    modelRuntime.registerProvider(providerId, {
        name: "Canvas Bridge",
        api: "canvas-bridge",
        baseUrl: bridgeUrl,
        apiKey: bearer,
        authHeader: true,
        models: [modelDefinition],
        streamSimple: (model, transcriptContext, options) => {
            const stream = createAssistantMessageEventStream();
            const startedAt = Date.now();
            const partial = {
                role: "assistant",
                content: [],
                api: model.api,
                provider: model.provider,
                model: model.id,
                usage: { ...EMPTY_USAGE, cost: { ...ZERO_COST } },
                stopReason: "pending",
                timestamp: startedAt,
            };
            const fail = (code, message, reason = "error") => {
                const err = { code: code || "model_error", message: message || "模型调用失败" };
                onError(err);
                const errorMessage = {
                    ...partial,
                    content: [],
                    stopReason: reason === "aborted" ? "aborted" : "error",
                    errorMessage: err.message,
                    timestamp: startedAt,
                };
                stream.push({ type: "error", reason: reason === "aborted" ? "aborted" : "error", error: errorMessage });
            };

            const combinedSignal = combineSignals(options?.signal, runAbortController.signal);
            void (async () => {
                try {
                    stream.push({ type: "start", partial });
                    if (combinedSignal?.aborted) {
                        fail("aborted", "模型调用已取消", "aborted");
                        return;
                    }
                    modelCalls += 1;
                    if (modelCalls > maxSteps) {
                        fail("step_limit_exceeded", `本轮最多执行 ${maxSteps} 步模型调用`);
                        return;
                    }
                    const thinkingLevel = normalizeThinkingLevel(options?.reasoning ?? request.thinkingLevel);
                    const response = await bridgePost(
                        "/model",
                        {
                            protocolVersion: PROTOCOL_VERSION,
                            runId,
                            model: {
                                provider: providerId,
                                id: model.id,
                                name: model.name,
                                reasoning: Boolean(model.reasoning),
                                contextWindow: model.contextWindow,
                                maxTokens: model.maxTokens,
                                baseUrl: model.baseUrl,
                            },
                            thinkingLevel,
                            systemPrompt: String(request.systemPrompt || ""),
                            messages: transcriptContext.messages || [],
                            tools: openAITools,
                            step: Number(request.step || 0) || undefined,
                        },
                        combinedSignal,
                    );
                    if (!response.ok) {
                        fail(`bridge_http_${response.status}`, response.payload?.message || response.payload?.msg || `Bridge /model HTTP ${response.status}`);
                        return;
                    }
                    const payload = response.payload || {};
                    if (payload.errorCode) {
                        fail(payload.errorCode, payload.error || payload.errorCode);
                        return;
                    }
                    // 建议只由 Go 网关校验发布；即使异常响应带尾部，也不能进入 Pi 消息、事件或 JSONL。
                    const reasoning = typeof payload.reasoning === "string" ? payload.reasoning.split("␞", 1)[0] : "";
                    const text = typeof payload.text === "string" ? payload.text.split("␞", 1)[0] : "";
                    const toolCalls = Array.isArray(payload.toolCalls) ? payload.toolCalls : [];

                    // 真实流式增量已由 Go 侧 EventBroker 直推 SSE，Pi 侧直接写入完整内容块，不再拆段伪流式。
                    if (reasoning) {
                        partial.content.push({ type: "thinking", thinking: reasoning });
                    }
                    if (text) {
                        partial.content.push({ type: "text", text });
                    }
                    for (const rawCall of toolCalls) {
                        const name = String(rawCall?.name || "").trim();
                        const id = String(rawCall?.id || "");
                        if (!name || !id) continue;
                        const reportedError = typeof rawCall?.argumentsError === "string" ? rawCall.argumentsError.trim() : "";
                        let parsedArgs;
                        if (reportedError) {
                            const rawText = typeof rawCall?.arguments === "string" ? rawCall.arguments : "";
                            const reportedDigest = typeof rawCall?.argumentsDigest === "string" ? rawCall.argumentsDigest.trim() : "";
                            parsedArgs = {
                                arguments: {},
                                argumentsError: reportedError,
                                argumentsDigest: reportedDigest || sha256Hex(rawText),
                            };
                        } else {
                            parsedArgs = parseToolArguments(rawCall?.arguments);
                        }
                        const toolCall = {
                            type: "toolCall",
                            id,
                            name,
                            arguments: parsedArgs.arguments,
                            ...(rawCall?.thoughtSignature ? { thoughtSignature: String(rawCall.thoughtSignature) } : {}),
                        };
                        // SDK 在调用 execute 前会对 truthy 的 toolCall.argumentsError 直接判失败并跳过执行；
                        // 将解析状态保存到有界元数据与旁路字段，由 execute 统一回报 /tool-validation 回放服务端回执。
                        if (parsedArgs.argumentsError) {
                            recordToolCallMeta(toolCallMeta, id, name, parsedArgs.argumentsError, parsedArgs.argumentsDigest);
                            toolCall.argumentsErrorKind = parsedArgs.argumentsError;
                            toolCall.argumentsDigest = parsedArgs.argumentsDigest;
                        } else {
                            toolCallMeta.delete(id);
                        }
                        partial.content.push(toolCall);
                    }
                    if (!reasoning && !text && toolCalls.length === 0) {
                        fail("empty_output", "模型没有返回内容");
                        return;
                    }
                    partial.usage = normalizeUsage(payload.usage);
                    partial.thinkingLevel = thinkingLevel;
                    partial.stopReason = toolCalls.length > 0 ? "toolUse" : "stop";
                    stream.push({ type: "done", reason: partial.stopReason, message: partial });
                } catch (error) {
                    if (isAbortError(error, combinedSignal)) {
                        fail("aborted", "模型调用已取消", "aborted");
                    } else {
                        fail("bridge_error", error instanceof Error ? error.message : String(error));
                    }
                }
            })();
            return stream;
        },
    });

    return { providerId, modelId };
}
