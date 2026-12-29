import { useEffect, useLayoutEffect, useRef, type MutableRefObject } from "react";
import { nanoid } from "nanoid";

import { canvasAgentUserErrorMessage } from "@/features/canvas/lib/canvas-agent-error";
import { resolveCanvasAgentTextSelection } from "@/features/canvas/lib/canvas-agent-config";
import { isAbortError } from "@/shared/lib/abort-error";
import { imageToDataUrl } from "@/shared/media/image-storage";
import type {
    CanvasAgentConfig,
    CanvasAgentState,
    CanvasAgentToolEvent,
    CanvasAssistantMessage,
    CanvasAssistantReference,
    CanvasAssistantSession,
    CanvasNodeData,
    CodexCanvasAssistantSession,
} from "@/shared/types/canvas";

import type {
    AssistantPanelMode,
    AssistantPanelStore,
    AssistantPanelView,
    CodexApprovalQuestion,
} from "../agent/hooks/assistant-panel-store";
import { appendActivity, upsertToolEvent } from "../agent/core/canvas-activity";
import { createCanvasAgentState } from "../agent/core/canvas-agent-action-runtime";
import type { CanvasAgentContext } from "../agent/core/canvas-agent-context";
import { isCodexCanvasAgentSession } from "../agent/core/canvas-agent-session";
import {
    buildCanvasWorkContext,
    buildCodexResumeText,
    fetchAgentWork,
    type CanvasAgentWork,
} from "../agent/core/canvas-agent-work";
import { CodexWaitingResumer } from "../agent/core/codex-waiting-resumer";
import { useCodexAgent } from "../agent/hooks/use-codex-agent";
import { executeCodexPlatformAction, readCodexCanvasVideo } from "./assistant-codex-action-bridge";
import type { EffectiveAgentConfig } from "./use-assistant-session-state";

type RunCodexMessageInput = {
    targetCanvasId: string;
    session: CodexCanvasAssistantSession;
    assistantId: string;
    text: string;
    references: CanvasAssistantReference[];
    messageReferenceNodeIds: string[];
    activeSkillContents: Array<{
        id: string;
        source: "system" | "user";
        name: string;
        content: string;
        hasFiles?: boolean;
    }>;
};

type UseAssistantCodexRunnerOptions = {
    canvasId: string;
    isDraftProject?: boolean;
    mode: AssistantPanelMode;
    view: AssistantPanelView;
    activeSession: CanvasAssistantSession | null;
    resolvedActiveSessionId: string | null;
    isRunning: boolean;
    panelStore: AssistantPanelStore;
    sessionsRef: MutableRefObject<CanvasAssistantSession[]>;
    activeSessionIdRef: MutableRefObject<string | null>;
    sessionAbortsRef: MutableRefObject<Map<string, AbortController>>;
    videoNodesRef: MutableRefObject<Map<string, CanvasNodeData>>;
    setSessionAbort: (sessionId: string, controller: AbortController | null) => void;
    abortSession: (sessionId: string) => void;
    commitSessions: (sessions: CanvasAssistantSession[], nextActiveSessionId?: string | null) => void;
    updateSession: (sessionId: string, updater: (session: CanvasAssistantSession) => CanvasAssistantSession) => void;
    updateMessage: (
        sessionId: string,
        messageId: string,
        patch: Partial<CanvasAssistantMessage> | ((message: CanvasAssistantMessage) => Partial<CanvasAssistantMessage>),
    ) => void;
    appendMessage: (sessionId: string, message: CanvasAssistantMessage) => void;
    effectiveConfig: EffectiveAgentConfig;
    agentConfig: CanvasAgentConfig;
    selectedNodeIds: Set<string>;
    getAgentContext: (state: CanvasAgentState) => CanvasAgentContext;
    onAgentConfigChange: (patch: Partial<CanvasAgentConfig>) => void;
    appMessage: { info: (content: string) => void };
};

/**
 * Codex 本地通道运行 Hook（纯 .ts，零 JSX / 零 createElement / 零 switchModeRef）：
 * 1. onApproval 仅向 panelStore 入队纯数据 CodexConfirmationRequest，由 <CodexConfirmationDialog /> 自持表单态并回传结果；
 * 2. onBootstrap 直接操作 panelStore.switchMode / setView，彻底消灭反向回调环；
 * 3. 所有运行请求与平台工具桥均严格清零预算及三维度上限，由服务端会话权限配置裁决。
 */
export function useAssistantCodexRunner(options: UseAssistantCodexRunnerOptions) {
    const {
        canvasId,
        isDraftProject = false,
        mode,
        view,
        activeSession,
        resolvedActiveSessionId,
        panelStore,
        sessionsRef,
        activeSessionIdRef,
        sessionAbortsRef,
        videoNodesRef,
        setSessionAbort,
        abortSession,
        commitSessions,
        updateSession,
        updateMessage,
        appendMessage,
        effectiveConfig,
        agentConfig,
        selectedNodeIds,
        getAgentContext,
        onAgentConfigChange,
        appMessage,
    } = options;

    const resumerRef = useRef<CodexWaitingResumer | null>(null);
    // 组件级持久化用户手动停止集合：即使 effect 重建也绝不清空，根治 2.5s 自动复活。
    const userStoppedWaitingIdsRef = useRef<Set<string>>(new Set());
    // Codex 流式输出（onText/onReasoning）按 sessionId 聚合到局部 panelStore 叠加层，避免每个 delta 重写全局 CanvasStore。
    const codexStreamTimersRef = useRef(new Map<string, ReturnType<typeof setTimeout>>());
    const codexStreamBuffersRef = useRef(new Map<string, {
        messageId: string;
        text?: string;
        status?: NonNullable<CanvasAssistantMessage["status"]>;
        activityTimeline?: CanvasAssistantMessage["activityTimeline"];
        lastFlushAt: number;
    }>());
    const actionEnv = { canvasId, agentConfig, effectiveConfig, selectedNodeIds };

    useEffect(() => {
        const timers = codexStreamTimersRef.current;
        const buffers = codexStreamBuffersRef.current;
        return () => {
            for (const timer of timers.values()) clearTimeout(timer);
            timers.clear();
            buffers.clear();
        };
    }, []);

    const codex = useCodexAgent({
        canvasId,
        onBootstrap: () => {
            const store = panelStore.getState();
            if (store.mode === "api") {
                const currentActiveId = activeSessionIdRef.current;
                store.switchMode({
                    sessions: sessionsRef.current,
                    activeSessionId: currentActiveId,
                    isRunning: store.isSessionRunning(currentActiveId),
                    commitSessions,
                    onAgentConfigChange,
                });
            } else {
                store.setView("chat");
            }
        },
        readVideo: (nodeId, signal) => readCodexCanvasVideo(videoNodesRef, nodeId, signal),
        executeExternalTool: async (action, signal) => {
            const sessionId = activeSessionIdRef.current || activeSession?.id || "external-mcp";
            let work: CanvasAgentWork = { version: 0 };
            try {
                work = await fetchAgentWork({ projectId: canvasId, conversationId: sessionId }, signal);
            } catch {
                // 工作版本读取失败时仅影响计划类动作；普通工具仍由服务端按当前权限和审批处理。
            }
            return executeCodexPlatformAction(actionEnv, action, signal, {
                sessionId,
                assistantId: "external-mcp",
                work,
                referenceNodeIds: [],
                onWork: () => undefined,
            });
        },
        onApproval: async ({ method, params }, signal) => {
            if (method === "mcpServer/elicitation/request") {
                const detail = typeof params.message === "string" ? params.message.trim() : "";
                appMessage.info(`Codex 工具请求了额外信息${detail ? `（${detail}）` : ""}，本次请求已取消`);
                return { action: "decline", content: null };
            }
            const questions = method === "item/tool/requestUserInput"
                ? (params.questions as CodexApprovalQuestion[])
                : undefined;
            const decision = await panelStore.getState().enqueueCodexConfirmation(
                {
                    kind: questions ? "questions" : "approval",
                    title: questions ? "Codex 需要补充信息" : "Codex 请求授权",
                    okText: questions ? "提交" : "允许一次",
                    cancelText: questions ? "取消" : "拒绝",
                    questions,
                    params,
                },
                signal,
            );
            if (questions) return { answers: decision.accepted ? (decision.answers || {}) : {} };
            return method === "item/permissions/requestApproval"
                ? { permissions: decision.accepted ? params.permissions || {} : {}, scope: "turn" }
                : { decision: decision.accepted ? "accept" : "decline" };
        },
    });

    const codexModel = codex.models.find((item) => item.model === agentConfig.codexModel)
        || codex.models.find((item) => item.isDefault)
        || codex.models[0];
    const codexEffort = agentConfig.codexEffort || codexModel?.defaultReasoningEffort;
    const showCodexConnection = mode === "codex" && (view === "connect" || (view === "chat" && codex.status !== "ready"));

    const buildCodexRequestConfig = () => ({
        ...effectiveConfig,
        ...resolveCanvasAgentTextSelection(agentConfig, effectiveConfig),
        maxCredits: 0,
        maxSteps: 0,
        maxGenerationTasks: 0,
        maxVideoSeconds: 0,
    });

    const flushCodexStreamOverlay = (sessionId: string) => {
        const timer = codexStreamTimersRef.current.get(sessionId);
        if (timer !== undefined) {
            clearTimeout(timer);
            codexStreamTimersRef.current.delete(sessionId);
        }
        const buffer = codexStreamBuffersRef.current.get(sessionId);
        if (!buffer) return;
        buffer.lastFlushAt = Date.now();
        const patch: Partial<CanvasAssistantMessage> = {};
        if (buffer.text !== undefined) patch.text = buffer.text;
        if (buffer.status !== undefined) patch.status = buffer.status;
        if (buffer.activityTimeline !== undefined) patch.activityTimeline = buffer.activityTimeline;
        panelStore.getState().setEphemeralOverlay(sessionId, {
            messageId: buffer.messageId,
            patch,
        });
    };

    const scheduleCodexStreamOverlay = (sessionId: string) => {
        const buffer = codexStreamBuffersRef.current.get(sessionId);
        if (!buffer) return;
        const elapsed = Date.now() - buffer.lastFlushAt;
        if (elapsed >= 32 && !codexStreamTimersRef.current.has(sessionId)) {
            flushCodexStreamOverlay(sessionId);
            return;
        }
        if (codexStreamTimersRef.current.has(sessionId)) return;
        const timer = setTimeout(() => {
            codexStreamTimersRef.current.delete(sessionId);
            flushCodexStreamOverlay(sessionId);
        }, Math.max(0, 32 - elapsed));
        codexStreamTimersRef.current.set(sessionId, timer);
    };

    const clearCodexStreamBuffer = (sessionId: string) => {
        const timer = codexStreamTimersRef.current.get(sessionId);
        if (timer !== undefined) {
            clearTimeout(timer);
            codexStreamTimersRef.current.delete(sessionId);
        }
        const buffer = codexStreamBuffersRef.current.get(sessionId);
        codexStreamBuffersRef.current.delete(sessionId);
        panelStore.getState().clearEphemeralOverlay(sessionId);
        return buffer;
    };

    const buildCodexRunCallbacks = (sessionId: string, assistantId: string) => {
        const ensureBuffer = () => {
            let buffer = codexStreamBuffersRef.current.get(sessionId);
            if (!buffer || buffer.messageId !== assistantId) {
                const session = sessionsRef.current.find((item) => item.id === sessionId);
                const message = session?.messages.find((item) => item.id === assistantId);
                buffer = {
                    messageId: assistantId,
                    text: message?.text,
                    status: message?.status,
                    activityTimeline: message?.activityTimeline,
                    lastFlushAt: 0,
                };
                codexStreamBuffersRef.current.set(sessionId, buffer);
            }
            return buffer;
        };
        return {
            onThread: (codexThreadId: string, codexServiceId?: string) => updateSession(sessionId, (current) => (
                isCodexCanvasAgentSession(current)
                    ? { ...current, codexThreadId, codexServiceId, updatedAt: new Date().toISOString() }
                    : current
            )),
            onText: (nextText: string) => {
                const buffer = ensureBuffer();
                buffer.text = nextText;
                buffer.status = "running";
                scheduleCodexStreamOverlay(sessionId);
            },
            onEvent: (event: { status: NonNullable<CanvasAssistantMessage["status"]>; label?: string; tool?: CanvasAgentToolEvent }) => {
                const buffered = clearCodexStreamBuffer(sessionId);
                updateMessage(sessionId, assistantId, (message) => {
                    const baseTimeline = buffered?.activityTimeline ?? message.activityTimeline;
                    return {
                        ...(buffered?.text !== undefined ? { text: buffered.text } : {}),
                        status: event.status,
                        activity: event.label,
                        ...(event.tool
                            ? {
                                activityTimeline: appendActivity(baseTimeline, { callId: event.tool.id }),
                                toolEvents: upsertToolEvent(message.toolEvents || [], event.tool),
                            }
                            : baseTimeline !== message.activityTimeline
                                ? { activityTimeline: baseTimeline }
                                : {}),
                    };
                });
            },
            onReasoning: (delta: string) => {
                const buffer = ensureBuffer();
                buffer.status = "thinking";
                buffer.activityTimeline = appendActivity(buffer.activityTimeline, delta);
                scheduleCodexStreamOverlay(sessionId);
            },
            onContextUsage: (usage: CodexCanvasAssistantSession["contextUsage"]) => updateSession(sessionId, (current) => (
                isCodexCanvasAgentSession(current) ? { ...current, contextUsage: usage } : current
            )),
            onCheckpoint: (checkpoint: { state: CodexCanvasAssistantSession["agentState"] }) => updateSession(sessionId, (current) => (
                isCodexCanvasAgentSession(current)
                    ? { ...current, agentState: checkpoint.state, updatedAt: new Date().toISOString() }
                    : current
            )),
        };
    };

    const applyCodexSuccessResult = (
        sessionId: string,
        assistantId: string,
        signal: AbortSignal,
        result: { state: CodexCanvasAssistantSession["agentState"]; reply: string; suggestions?: string[] },
    ) => {
        const buffered = clearCodexStreamBuffer(sessionId);
        updateSession(sessionId, (current) => ({
            ...current,
            ...(isCodexCanvasAgentSession(current) ? { agentState: result.state } : {}),
            messages: current.messages.map((message) => (
                message.id === assistantId
                    ? {
                        ...message,
                        ...(buffered?.activityTimeline ? { activityTimeline: buffered.activityTimeline } : {}),
                        text: signal.aborted ? (buffered?.text ?? message.text) : result.reply,
                        suggestions: signal.aborted ? undefined : result.suggestions,
                        status: "success",
                        activity: undefined,
                    }
                    : message
            )),
            updatedAt: new Date().toISOString(),
        }));
    };

    // 实时同步最新会话/模型/选中节点到 ref，供 CodexWaitingResumer 轮询零 stale closure 读取。
    const latestRef = useRef({
        canvasId,
        isDraftProject,
        mode,
        activeSession,
        codexStatus: codex.status,
        codexModel: codexModel?.model,
        codexEffort,
        actionEnv,
        buildCodexRequestConfig,
        buildCodexRunCallbacks,
        applyCodexSuccessResult,
        getAgentContext,
        codexRun: codex.run,
        setSessionAbort,
        appendMessage,
        updateMessage,
    });
    useLayoutEffect(() => {
        latestRef.current = {
            canvasId,
            isDraftProject,
            mode,
            activeSession,
            codexStatus: codex.status,
            codexModel: codexModel?.model,
            codexEffort,
            actionEnv,
            buildCodexRequestConfig,
            buildCodexRunCallbacks,
            applyCodexSuccessResult,
            getAgentContext,
            codexRun: codex.run,
            setSessionAbort,
            appendMessage,
            updateMessage,
        };
    });

    // Codex 等待调用自动续接：由 L2 CodexWaitingResumer 驱动（零 stale closure + AbortSignal + 持久化手动停止集合不复活）。
    useEffect(() => {
        const resumer = new CodexWaitingResumer({
            pollIntervalMs: 2500,
            stoppedWaitingIds: userStoppedWaitingIdsRef.current,
            getContext: () => {
                const cur = latestRef.current;
                const session = cur.activeSession;
                if (
                    cur.isDraftProject
                    || cur.mode !== "codex"
                    || !session
                    || !isCodexCanvasAgentSession(session)
                    || cur.codexStatus !== "ready"
                ) {
                    return null;
                }
                return {
                    projectId: cur.canvasId,
                    sessionId: session.id,
                    enabled: true,
                    isSessionRunning: (id) => panelStore.getState().isSessionRunning(id),
                    isActiveSession: (id) => activeSessionIdRef.current === id,
                    hasActiveAbort: (id) => sessionAbortsRef.current.has(id),
                };
            },
            onSessionBusyChange: (sessionId, controller) => {
                latestRef.current.setSessionAbort(sessionId, controller);
                panelStore.getState().markSessionRunning(sessionId, Boolean(controller));
            },
            onResume: async ({ sessionId, claimed, signal }) => {
                const cur = latestRef.current;
                const session = sessionsRef.current.find((item) => item.id === sessionId);
                if (!session || !isCodexCanvasAgentSession(session) || !claimed.waiting?.resume) return;
                const latestAssistant = [...session.messages].reverse().find((message) => message.role === "assistant");
                const assistantId = latestAssistant?.id || nanoid();
                if (!latestAssistant) cur.appendMessage(sessionId, { id: assistantId, role: "assistant", text: "", status: "thinking" });
                cur.updateMessage(sessionId, assistantId, { status: "thinking", suggestions: undefined, activity: "正在携带表单结果继续原调用" });
                let workForActions = claimed;
                const result = await cur.codexRun({
                    config: cur.buildCodexRequestConfig(),
                    initialState: session.agentState || createCanvasAgentState(),
                    userText: buildCodexResumeText(claimed.waiting.resume),
                    references: [],
                    activeSkillContents: [],
                    getContext: cur.getAgentContext,
                    executeAction: (action, actionSignal = signal) => executeCodexPlatformAction(latestRef.current.actionEnv, action, actionSignal, {
                        sessionId,
                        assistantId,
                        work: workForActions,
                        referenceNodeIds: [],
                        onWork: (next) => { workForActions = next; },
                    }),
                    signal,
                    threadId: session.codexThreadId,
                    serviceId: session.codexServiceId,
                    model: cur.codexModel,
                    effort: cur.codexEffort,
                    ...cur.buildCodexRunCallbacks(sessionId, assistantId),
                });
                cur.applyCodexSuccessResult(sessionId, assistantId, signal, result);
            },
            onResumeError: ({ sessionId, error, stoppedByUser }) => {
                const session = sessionsRef.current.find((item) => item.id === sessionId);
                const latestAssistant = session ? [...session.messages].reverse().find((message) => message.role === "assistant") : undefined;
                if (!latestAssistant) return;
                latestRef.current.updateMessage(sessionId, latestAssistant.id, {
                    ...(stoppedByUser
                        ? { status: "success" as const }
                        : { text: canvasAgentUserErrorMessage(error, "原调用恢复失败，请刷新后重试"), status: "error" as const }),
                    activity: undefined,
                });
            },
        });
        resumerRef.current = resumer;
        resumer.start();
        return () => {
            resumer.dispose();
            if (resumerRef.current === resumer) resumerRef.current = null;
        };
    }, [
        isDraftProject,
        mode,
        activeSession?.id,
        resolvedActiveSessionId,
        codex.status,
        canvasId,
        panelStore,
        activeSessionIdRef,
        sessionAbortsRef,
        sessionsRef,
    ]);

    /** Codex 本地模式消息执行：保留独立本地 RPC 与前端工具执行桥，预算三维度保持清零。 */
    const runCodexMessage = async ({
        targetCanvasId,
        session,
        assistantId,
        text,
        references,
        messageReferenceNodeIds,
        activeSkillContents,
    }: RunCodexMessageInput) => {
        const controller = new AbortController();
        setSessionAbort(session.id, controller);
        try {
            const modelReferences = await Promise.all(
                references.map(async (reference) => {
                    if (!reference.dataUrl) return reference;
                    try {
                        return { ...reference, dataUrl: await imageToDataUrl(reference) };
                    } catch {
                        return reference;
                    }
                }),
            );
            const work = await fetchAgentWork({ projectId: targetCanvasId, conversationId: session.id }, controller.signal);
            const workContext = buildCanvasWorkContext(work);
            let workForActions = work;
            const result = await codex.run({
                config: buildCodexRequestConfig(),
                initialState: session.agentState || createCanvasAgentState(),
                userText: workContext ? `${text}\n\n${workContext}` : text,
                references: modelReferences,
                activeSkillContents,
                getContext: getAgentContext,
                executeAction: (action, signal = controller.signal) => executeCodexPlatformAction(actionEnv, action, signal, {
                    sessionId: session.id,
                    assistantId,
                    work: workForActions,
                    referenceNodeIds: messageReferenceNodeIds,
                    onWork: (next) => { workForActions = next; },
                }),
                signal: controller.signal,
                threadId: session.codexThreadId,
                serviceId: session.codexServiceId,
                model: codexModel?.model,
                effort: codexEffort,
                ...buildCodexRunCallbacks(session.id, assistantId),
            });
            applyCodexSuccessResult(session.id, assistantId, controller.signal, result);
        } catch (error) {
            const buffered = clearCodexStreamBuffer(session.id);
            const stopped = isAbortError(error);
            updateMessage(session.id, assistantId, (message) => ({
                ...(buffered?.activityTimeline ? { activityTimeline: buffered.activityTimeline } : {}),
                ...(stopped || controller.signal.aborted
                    ? (buffered?.text !== undefined ? { text: buffered.text } : {})
                    : { text: canvasAgentUserErrorMessage(error, "Agent 执行失败") }),
                status: stopped ? "success" : "error",
                activity: undefined,
            }));
        } finally {
            if (sessionAbortsRef.current.get(session.id) === controller) setSessionAbort(session.id, null);
        }
    };

    const stop = async (session: CodexCanvasAssistantSession) => {
        resumerRef.current?.markUserStopped(session.id);
        abortSession(session.id);
        await codex.stopActive().catch(() => undefined);
    };

    return {
        sendMessage: runCodexMessage,
        stop,
        codex,
        codexModel,
        codexEffort,
        showCodexConnection,
        archiveCodexThread: async (threadId: string, serviceId?: string) => { await codex.archive(threadId, serviceId); },
        stopCodexActive: async () => { await codex.stopActive(); },
    };
}
