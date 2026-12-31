import fs from "node:fs";
import path from "node:path";
import {
    createAgentSession,
    DefaultResourceLoader,
    ModelRuntime,
    SettingsManager,
} from "@earendil-works/pi-coding-agent";
import {
    DEFAULT_EVENT_FLUSH_TIMEOUT_MS,
    DEFAULT_EVENT_POST_TIMEOUT_MS,
    PROTOCOL_VERSION,
    emitStdout,
    hasInjectedResumeStage,
    isAbortError,
    normalizeThinkingLevel,
    readStdinJson,
    sha256Hex,
} from "./lib/protocol.mjs";
import { BridgeHttpError, createBridgeClient } from "./lib/bridge-client.mjs";
import { registerBridgeProvider } from "./lib/bridge-provider.mjs";
import {
    createCustomTools,
    openOrRestoreSession,
    rebuildToolCallMetaFromSession,
} from "./lib/session-restore.mjs";

let fatalReported = false;
function reportFatalAndExit(error) {
    if (fatalReported) return;
    fatalReported = true;
    try {
        emitStdout({
            type: "runtime_error",
            code: "runtime_fatal",
            message: error instanceof Error ? error.message : String(error),
        });
    } catch {
        // stdout 关闭时静默退出
    }
    process.exit(1);
}

process.on("uncaughtException", (error) => {
    reportFatalAndExit(error);
});
process.on("unhandledRejection", (reason) => {
    reportFatalAndExit(reason instanceof Error ? reason : new Error(String(reason)));
});

const MAX_ALLOWED_STEPS = 9999;

function parseRequestLimits(request) {
    // 0 或缺省表示不限制步数（执行期受系统防死循环安全硬上限 9999 步保护）；正数最大 9999，显式非法值直接拒绝。
    let maxSteps = MAX_ALLOWED_STEPS;
    if (request.maxSteps !== undefined && request.maxSteps !== null) {
        const parsed = Number(request.maxSteps);
        if (!Number.isSafeInteger(parsed) || parsed < 0) {
            return { error: "maxSteps 必须是非负整数（0 表示不限制步数，正数最大 9999）" };
        }
        maxSteps = parsed === 0 ? MAX_ALLOWED_STEPS : Math.min(parsed, MAX_ALLOWED_STEPS);
    }
    let timeoutMs = 0;
    if (request.timeoutMs !== undefined && request.timeoutMs !== null) {
        const parsed = Number(request.timeoutMs);
        if (!Number.isSafeInteger(parsed) || parsed < 1) {
            return { error: "timeoutMs 必须是正整数" };
        }
        timeoutMs = parsed;
    }
    return { maxSteps, timeoutMs };
}

function createRuntimeManagers(cwd, agentDir, systemPrompt) {
    const settingsManager = SettingsManager.inMemory({
        compaction: { enabled: true },
        retry: { enabled: false, maxRetries: 0, provider: { maxRetries: 0 } },
        cacheWarming: "off",
        enableAnalytics: false,
        extensions: [],
        prompts: [],
        themes: [],
        skills: [],
    });
    settingsManager.applyOverrides({
        retry: { enabled: false, maxRetries: 0, provider: { maxRetries: 0 } },
        cacheWarming: "off",
        enableAnalytics: false,
    });
    const resourceLoader = new DefaultResourceLoader({
        cwd,
        agentDir,
        settingsManager,
        noExtensions: true,
        noSkills: true,
        noPromptTemplates: true,
        noThemes: true,
        noContextFiles: true,
        disabledBuiltinExtensions: ["mcp", "codemode", "tool-search"],
        systemPrompt: String(systemPrompt || "You are a canvas agent."),
        appendSystemPrompt: [],
    });
    return { settingsManager, resourceLoader };
}

async function main() {
    const request = await readStdinJson();
    if (Number(request.protocolVersion || 0) !== PROTOCOL_VERSION) {
        emitStdout({ type: "runtime_error", code: "protocol_version_mismatch", message: "运行时协议版本不一致" });
        return;
    }
    if (!request.bridgeUrl || !request.bearerToken || !request.runId) {
        emitStdout({ type: "runtime_error", code: "invalid_request", message: "缺少 Bridge 地址、令牌或 runId" });
        return;
    }
    const limits = parseRequestLimits(request);
    if (limits.error) {
        emitStdout({ type: "runtime_error", code: "invalid_request", message: limits.error });
        return;
    }

    const cwd = process.cwd();
    const agentDir = process.env.PI_AGENT_DIR || path.join(cwd, ".pi-agent");
    const sessionDir = path.join(cwd, ".pi-sessions");
    fs.mkdirSync(agentDir, { recursive: true, mode: 0o700 });
    fs.mkdirSync(sessionDir, { recursive: true, mode: 0o700 });

    const bridgeUrl = String(request.bridgeUrl).replace(/\/+$/, "");
    const bearer = String(request.bearerToken);
    const runId = String(request.runId);
    const openAITools = (request.tools || []).map((tool) => ({
        type: "function",
        function: { name: tool.name, description: tool.description || "", parameters: tool.parameters || { type: "object", properties: {} } },
    }));

    const eventPostTimeoutMs = Number.isSafeInteger(Number(request.eventTimeoutMs)) && Number(request.eventTimeoutMs) > 0
        ? Number(request.eventTimeoutMs)
        : DEFAULT_EVENT_POST_TIMEOUT_MS;
    const eventFlushTimeoutMs = Number.isSafeInteger(Number(request.eventFlushTimeoutMs)) && Number(request.eventFlushTimeoutMs) > 0
        ? Number(request.eventFlushTimeoutMs)
        : DEFAULT_EVENT_FLUSH_TIMEOUT_MS;

    const runAbortController = new AbortController();
    let activeSession = null;
    const abortHandler = () => {
        runAbortController.abort(new DOMException("Agent 已取消", "AbortError"));
        if (activeSession) void activeSession.abort().catch(() => undefined);
    };
    process.once("SIGINT", abortHandler);
    process.once("SIGTERM", abortHandler);

    const bridge = createBridgeClient({
        bridgeUrl,
        bearer,
        runId,
        eventPostTimeoutMs,
        eventFlushTimeoutMs,
        runAbortController,
    });
    const toolCallMeta = new Map();
    let lastError = null;

    const modelRuntime = await ModelRuntime.create({ allowModelNetwork: false, refreshOnCreate: false });
    const { providerId, modelId } = registerBridgeProvider({
        modelRuntime,
        request,
        bridgeUrl,
        bearer,
        runId,
        maxSteps: limits.maxSteps,
        openAITools,
        toolCallMeta,
        runAbortController,
        bridgePost: bridge.bridgePost,
        onError: (err) => { lastError = err; },
    });
    await modelRuntime.setRuntimeApiKey(providerId, bearer).catch(() => undefined);
    const model = modelRuntime.getModel(providerId, modelId);
    if (!model) throw new Error("无法创建虚拟模型目录项");

    const { settingsManager, resourceLoader } = createRuntimeManagers(cwd, agentDir, request.systemPrompt);
    await resourceLoader.reload();

    let sessionManager;
    let recoveredPendingToolCalls = 0;
    let recoveredPendingTerminate = false;
    try {
        if (runAbortController.signal.aborted) {
            throw new DOMException("Agent 已取消", "AbortError");
        }
        ({ sessionManager, recoveredPendingToolCalls, recoveredPendingTerminate } = await openOrRestoreSession({
            cwd,
            sessionDir,
            request,
            runId,
            toolCallMeta,
            runAbortController,
            forward: bridge.forward,
            reportValidationFailure: bridge.reportValidationFailure,
        }));
    } catch (error) {
        // 恢复期（如回放崩溃前未答工具调用时）收到 SIGTERM / AbortError，按正常取消收尾退出 0，不误报 runtime_fatal。
        if (isAbortError(error, runAbortController.signal)) {
            process.removeListener("SIGINT", abortHandler);
            process.removeListener("SIGTERM", abortHandler);
            await bridge.flushEvents();
            emitStdout({ type: "runtime_error", code: "aborted", message: "Agent 已取消" });
            return;
        }
        throw error;
    }

    const customTools = createCustomTools({
        tools: request.tools,
        runId,
        toolCallMeta,
        runAbortController,
        forward: bridge.forward,
        reportValidationFailure: bridge.reportValidationFailure,
    });

    const { session, modelFallbackMessage } = await createAgentSession({
        cwd,
        agentDir,
        model,
        thinkingLevel: normalizeThinkingLevel(request.thinkingLevel),
        modelRuntime,
        customTools,
        resourceLoader,
        sessionManager,
        settingsManager,
        noTools: "all",
        tools: (request.tools || []).map((tool) => tool.name),
    });
    activeSession = session;
    rebuildToolCallMetaFromSession(session, toolCallMeta);

    let finished = false;
    let finishPromise = null;
    let timedOut = false;
    let timeoutTimer = null;
    let timeoutForceTimer = null;
    let snapshotTimer = null;
    let usageTimer = null;
    let lastSentUsageKey = "";
    let lastPublishedSnapshotHash = "";
    let finalPayload = null;

    const readSessionSnapshot = () => {
        try {
            const file = session.sessionFile || sessionManager.getSessionFile();
            if (!file || !fs.existsSync(file)) return "";
            return fs.readFileSync(file, "utf8");
        } catch {
            return "";
        }
    };

    // 唯一权威快照通道（stdout NDJSON），单次 sha256Hex 去重，消除与 /event 双通道并发写库。
    const publishSnapshot = () => {
        const jsonl = readSessionSnapshot();
        if (!jsonl) return "";
        const hash = sha256Hex(jsonl);
        if (hash === lastPublishedSnapshotHash) return jsonl;
        lastPublishedSnapshotHash = hash;
        emitStdout({ type: "session_snapshot", sessionJsonl: jsonl });
        return jsonl;
    };
    const scheduleSnapshot = () => {
        if (snapshotTimer) clearTimeout(snapshotTimer);
        snapshotTimer = setTimeout(() => {
            snapshotTimer = null;
            publishSnapshot();
        }, 50);
    };
    const clearUsageTimer = () => {
        if (usageTimer) {
            clearTimeout(usageTimer);
            usageTimer = null;
        }
    };

    // 仅上报 Pi 会话范围估算；未知 token（缺失/小数/负数/溢出）不伪造零用量。
    const buildSessionUsageEvent = () => {
        try {
            const usage = session.getContextUsage();
            if (!usage || typeof usage !== "object") return null;
            if (!Number.isSafeInteger(usage.tokens) || usage.tokens < 0) return null;
            const event = {
                type: "context_usage",
                schemaVersion: 1,
                scope: "session",
                state: "available",
                source: "pi_estimate",
                tokens: usage.tokens,
            };
            if (Number.isSafeInteger(usage.contextWindow) && usage.contextWindow > 0) {
                event.contextWindow = usage.contextWindow;
            }
            return event;
        } catch {
            return null;
        }
    };
    const sendSessionUsageNow = (force = false) => {
        clearUsageTimer();
        const event = buildSessionUsageEvent();
        if (!event) return false;
        const key = JSON.stringify(event);
        if (!force && key === lastSentUsageKey) return false;
        lastSentUsageKey = key;
        bridge.sendEvent(event);
        return true;
    };
    const scheduleSessionUsage = (delay = 250) => {
        if (finished) return;
        clearUsageTimer();
        usageTimer = setTimeout(() => {
            usageTimer = null;
            sendSessionUsageNow();
        }, delay);
    };

    const unsubscribe = session.subscribe((event) => {
        bridge.sendEvent(event);
        if (event.type === "message_end" && event.message?.role === "custom") {
            // 自定义恢复消息写入会话后立即发布带阶段标识的快照，证明已注入。
            publishSnapshot();
        } else if (event.type === "message_end" || event.type === "tool_execution_end" || event.type === "compaction_end") {
            scheduleSnapshot();
        }
        if (event.type === "compaction_start") {
            clearUsageTimer();
        } else if (event.type === "compaction_end") {
            clearUsageTimer();
            if (!event.aborted && !event.errorMessage) {
                // 压缩成功后先使旧会话估算失效并丢弃未发送定时器，下一次请求重建。
                bridge.sendEvent({ type: "context_usage", schemaVersion: 1, scope: "session", state: "invalidated", reason: "compacted" });
                lastSentUsageKey = "";
            }
        } else if (event.type === "message_end" || event.type === "tool_execution_end") {
            scheduleSessionUsage();
        }
        if (event.type === "agent_settled") {
            sendSessionUsageNow();
        }
    });

    const finish = (payload) => {
        if (finishPromise) return finishPromise;
        finished = true;
        finishPromise = (async () => {
            if (timeoutTimer) {
                clearTimeout(timeoutTimer);
                timeoutTimer = null;
            }
            if (timeoutForceTimer) {
                clearTimeout(timeoutForceTimer);
                timeoutForceTimer = null;
            }
            if (snapshotTimer) {
                clearTimeout(snapshotTimer);
                snapshotTimer = null;
            }
            clearUsageTimer();
            publishSnapshot();
            sendSessionUsageNow();
            await bridge.flushEvents();
            emitStdout(payload);
        })();
        return finishPromise;
    };

    if (limits.timeoutMs > 0) {
        timeoutTimer = setTimeout(() => {
            // 超时仅标记 timedOut 并触发 abort()，由主 finally 统一执行 unsubscribe() -> finish()，
            // 避免与主流程并发收尾竞态；附加 2s 强制兜底防止底层 SDK 忽略 abort 卡死。
            timedOut = true;
            runAbortController.abort(new DOMException("Run 执行超时", "AbortError"));
            void session.abort().catch(() => undefined);
            timeoutForceTimer = setTimeout(() => {
                if (finished) return;
                try { unsubscribe(); } catch { /* ignore */ }
                void finish({ type: "runtime_error", code: "run_timeout", message: "Run 执行超时" })
                    .finally(() => process.exit(1));
            }, 2_000);
            timeoutForceTimer.unref?.();
        }, limits.timeoutMs);
        timeoutTimer.unref?.();
    }

    try {
        if (runAbortController.signal.aborted) {
            throw new DOMException(timedOut ? "Run 执行超时" : "Agent 已取消", "AbortError");
        }
        const resume = request.resume && typeof request.resume === "object" ? request.resume : null;
        if (resume) {
            const stageKey = String(resume.details?.stageKey || "").trim();
            const content = typeof resume.content === "string" ? resume.content.trim() : "";
            if (!stageKey || !content) {
                finalPayload = {
                    type: "runtime_error",
                    code: "resume_payload_invalid",
                    message: "恢复请求缺少稳定阶段标识或真实结果内容，拒绝盲目注入",
                };
                return;
            }
            const customType = String(resume.customType || "waiting_call_result");
            if (hasInjectedResumeStage(sessionManager.getEntries(), stageKey, customType)) {
                // 若恢复期回放崩溃遗留的工具调用已触发新的等待屏障，绝不抢跑 /model，直接 settled 停驻。
                if (!recoveredPendingTerminate) {
                    try {
                        await session.agent.continue();
                    } catch (continueError) {
                        const message = continueError instanceof Error ? continueError.message : String(continueError);
                        if (!/Cannot continue from message role|No messages to continue/i.test(message)) throw continueError;
                    }
                }
            } else {
                // 若 recoveredPendingTerminate 为 true，仅将 resume 消息落盘并发布快照（triggerTurn: false），
                // 绝不触发新的 /model 回合，直接进入 settled 停驻等待新屏障。
                await session.sendCustomMessage({
                    customType,
                    content: [{ type: "text", text: resume.content }],
                    display: true,
                    details: { ...(resume.details || {}), stageKey },
                }, { triggerTurn: !recoveredPendingTerminate });
            }
        } else if (recoveredPendingToolCalls > 0) {
            if (!recoveredPendingTerminate) {
                await session.agent.continue();
            }
        } else {
            await session.prompt(String(request.prompt || ""), { expandPromptTemplates: false });
        }

        if (timedOut) {
            finalPayload = { type: "runtime_error", code: "run_timeout", message: "Run 执行超时" };
            return;
        }
        if (runAbortController.signal.aborted) {
            finalPayload = { type: "runtime_error", code: "aborted", message: "Agent 已取消" };
            return;
        }
        const lastAssistant = [...(session.messages || [])].reverse().find((message) => message.role === "assistant");
        if (lastAssistant && lastAssistant.stopReason === "error") {
            const message = lastAssistant.errorMessage || lastError?.message || "模型调用失败";
            finalPayload = { type: "runtime_error", code: lastError?.code || "model_error", message };
            return;
        }
        if (lastAssistant && lastAssistant.stopReason === "aborted") {
            finalPayload = { type: "runtime_error", code: "aborted", message: "Agent 已取消" };
            return;
        }
        finalPayload = { type: "settled", aborted: false, modelFallbackMessage: modelFallbackMessage || undefined };
    } catch (error) {
        if (timedOut) {
            finalPayload = { type: "runtime_error", code: "run_timeout", message: "Run 执行超时" };
        } else {
            const aborted = runAbortController.signal.aborted || error?.name === "AbortError" || String(error?.message || "").toLowerCase().includes("abort");
            const errCode = error instanceof BridgeHttpError ? error.code : (lastError?.code || "runtime_error");
            finalPayload = {
                type: "runtime_error",
                code: aborted ? "aborted" : errCode,
                message: aborted ? "Agent 已取消" : (lastError?.message || (error instanceof Error ? error.message : String(error))),
            };
        }
    } finally {
        unsubscribe();
        process.removeListener("SIGINT", abortHandler);
        process.removeListener("SIGTERM", abortHandler);
        activeSession = null;
        const payloadToEmit = finalPayload || (timedOut
            ? { type: "runtime_error", code: "run_timeout", message: "Run 执行超时" }
            : { type: "runtime_error", code: "aborted", message: "Agent 已取消" });
        await finish(payloadToEmit);
        session.dispose();
    }
}

main().catch((error) => {
    reportFatalAndExit(error);
});
