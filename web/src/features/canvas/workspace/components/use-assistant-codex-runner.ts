import { useEffect, useRef, type MutableRefObject } from "react";
import { nanoid } from "nanoid";

import { canvasAgentUserErrorMessage } from "@/features/canvas/lib/canvas-agent-error";
import { resolveCanvasAgentTextSelection } from "@/features/canvas/lib/canvas-agent-config";
import { imageToDataUrl } from "@/shared/media/image-storage";
import type {
    CanvasAgentConfig,
    CanvasAgentSkillSelection,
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
} from "../agent/assistant-panel-store";
import { appendActivity, upsertToolEvent } from "../agent/canvas-activity";
import { createCanvasAgentState } from "../agent/canvas-agent-action-runtime";
import type { CanvasAgentContext } from "../agent/canvas-agent-context";
import { isCodexCanvasAgentSession } from "../agent/canvas-agent-session";
import {
    buildCanvasWorkContext,
    buildCodexResumeText,
    claimCodexWaiting,
    completeCodexWaiting,
    fetchAgentWork,
    releaseCodexWaiting,
    resumableCodexWaiting,
    type CanvasAgentWork,
} from "../agent/canvas-agent-work";
import { useCodexAgent } from "../agent/use-codex-agent";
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
        source: CanvasAgentSkillSelection["source"];
        name: string;
        content: string;
        hasFiles?: boolean;
    }>;
    skillsSelected?: boolean;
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
        isRunning,
        panelStore,
        sessionsRef,
        activeSessionIdRef,
        sessionAbortsRef,
        videoNodesRef,
        setSessionAbort,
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

    const resumingCodexWaitingRef = useRef(false);
    const actionEnv = { canvasId, agentConfig, effectiveConfig, selectedNodeIds };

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

    const buildCodexRunCallbacks = (sessionId: string, assistantId: string) => ({
        onThread: (codexThreadId: string, codexServiceId?: string) => updateSession(sessionId, (current) => (
            isCodexCanvasAgentSession(current)
                ? { ...current, codexThreadId, codexServiceId, updatedAt: new Date().toISOString() }
                : current
        )),
        onText: (nextText: string) => updateMessage(sessionId, assistantId, { text: nextText, status: "running" }),
        onEvent: (event: { status: NonNullable<CanvasAssistantMessage["status"]>; label?: string; tool?: CanvasAgentToolEvent }) => (
            updateMessage(sessionId, assistantId, (message) => ({
                status: event.status,
                activity: event.label,
                ...(event.tool
                    ? {
                        activityTimeline: appendActivity(message.activityTimeline, { callId: event.tool.id }),
                        toolEvents: upsertToolEvent(message.toolEvents || [], event.tool),
                    }
                    : {}),
            }))
        ),
        onReasoning: (delta: string) => updateMessage(sessionId, assistantId, (message) => ({
            status: "thinking",
            activityTimeline: appendActivity(message.activityTimeline, delta),
        })),
        onContextUsage: (usage: CodexCanvasAssistantSession["contextUsage"]) => updateSession(sessionId, (current) => (
            isCodexCanvasAgentSession(current) ? { ...current, contextUsage: usage } : current
        )),
        onCheckpoint: (checkpoint: { state: CodexCanvasAssistantSession["agentState"] }) => updateSession(sessionId, (current) => (
            isCodexCanvasAgentSession(current)
                ? { ...current, agentState: checkpoint.state, updatedAt: new Date().toISOString() }
                : current
        )),
    });

    const applyCodexSuccessResult = (
        sessionId: string,
        assistantId: string,
        signal: AbortSignal,
        result: { state: CodexCanvasAssistantSession["agentState"]; reply: string; suggestions?: string[] },
    ) => {
        updateSession(sessionId, (current) => ({
            ...current,
            ...(isCodexCanvasAgentSession(current) ? { agentState: result.state } : {}),
            messages: current.messages.map((message) => (
                message.id === assistantId
                    ? {
                        ...message,
                        text: signal.aborted ? message.text : result.reply,
                        suggestions: signal.aborted ? undefined : result.suggestions,
                        status: "success",
                        activity: undefined,
                    }
                    : message
            )),
            updatedAt: new Date().toISOString(),
        }));
    };

    // Codex 等待调用自动续接：刷新/双标签仅一个领取恢复权，携带真实答案/拒绝结果继续原线程。
    useEffect(() => {
        if (
            isDraftProject
            || mode !== "codex"
            || !activeSession
            || !isCodexCanvasAgentSession(activeSession)
            || codex.status !== "ready"
            || panelStore.getState().isSessionRunning(activeSession.id)
        ) {
            return;
        }
        const session = activeSession;
        let cancelled = false;
        const attempt = async () => {
            const store = panelStore.getState();
            if (cancelled || resumingCodexWaitingRef.current || store.isSessionRunning(session.id) || sessionAbortsRef.current.has(session.id)) return;
            try {
                const work = await fetchAgentWork({ projectId: canvasId, conversationId: session.id });
                const waiting = resumableCodexWaiting(work);
                if (
                    !waiting
                    || cancelled
                    || resumingCodexWaitingRef.current
                    || panelStore.getState().isSessionRunning(session.id)
                    || sessionAbortsRef.current.has(session.id)
                    || activeSessionIdRef.current !== session.id
                ) {
                    return;
                }
                resumingCodexWaitingRef.current = true;
                const controller = new AbortController();
                setSessionAbort(session.id, controller);
                panelStore.getState().markSessionRunning(session.id, true);
                let claimedId = "";
                let epoch = 0;
                const latestAssistant = [...session.messages].reverse().find((message) => message.role === "assistant");
                const assistantId = latestAssistant?.id || nanoid();
                if (!latestAssistant) appendMessage(session.id, { id: assistantId, role: "assistant", text: "", status: "thinking" });
                try {
                    const claimed = await claimCodexWaiting({ projectId: canvasId, conversationId: session.id, waitingCallId: waiting.id }, controller.signal);
                    const resume = claimed.waiting?.resume;
                    if (!resume || !claimed.waiting) return;
                    claimedId = claimed.waiting.id;
                    epoch = claimed.waiting.resumeEpoch || 0;
                    updateMessage(session.id, assistantId, { status: "thinking", suggestions: undefined, activity: "正在携带表单结果继续原调用" });
                    let workForActions = claimed;
                    const result = await codex.run({
                        config: buildCodexRequestConfig(),
                        initialState: session.agentState || createCanvasAgentState(),
                        userText: buildCodexResumeText(resume),
                        references: [],
                        activeSkillContents: [],
                        skillsSelected: false,
                        getContext: getAgentContext,
                        executeAction: (action, signal = controller.signal) => executeCodexPlatformAction(actionEnv, action, signal, {
                            sessionId: session.id,
                            assistantId,
                            work: workForActions,
                            referenceNodeIds: [],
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
                    await completeCodexWaiting({ projectId: canvasId, conversationId: session.id, waitingCallId: claimedId, resumeEpoch: epoch }, controller.signal).catch(() => undefined);
                } catch (error) {
                    if (claimedId) {
                        await releaseCodexWaiting({ projectId: canvasId, conversationId: session.id, waitingCallId: claimedId, resumeEpoch: epoch }).catch(() => undefined);
                    }
                    const stopped = error instanceof Error && error.name === "AbortError";
                    updateMessage(session.id, assistantId, {
                        ...(stopped ? {} : { text: canvasAgentUserErrorMessage(error, "原调用恢复失败，请刷新后重试"), status: "error" as const }),
                        activity: undefined,
                    });
                } finally {
                    if (sessionAbortsRef.current.get(session.id) === controller) setSessionAbort(session.id, null);
                    panelStore.getState().markSessionRunning(session.id, false);
                    resumingCodexWaitingRef.current = false;
                }
            } catch {
                // 轮询瞬时网络错误静默重试，不改变已有会话状态。
            }
        };
        void attempt();
        const timer = window.setInterval(() => { void attempt(); }, 2500);
        return () => {
            cancelled = true;
            clearInterval(timer);
        };
    }, [
        isDraftProject,
        mode,
        activeSession?.id,
        activeSession && isCodexCanvasAgentSession(activeSession) ? activeSession.codexThreadId : undefined,
        resolvedActiveSessionId,
        codex.status,
        isRunning,
        canvasId,
        panelStore,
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
        skillsSelected,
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
                skillsSelected,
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
            const stopped = error instanceof Error && error.name === "AbortError";
            updateMessage(session.id, assistantId, {
                ...(stopped || controller.signal.aborted ? {} : { text: canvasAgentUserErrorMessage(error, "Agent 执行失败") }),
                status: stopped ? "success" : "error",
                activity: undefined,
            });
        } finally {
            if (sessionAbortsRef.current.get(session.id) === controller) setSessionAbort(session.id, null);
        }
    };

    return {
        codex,
        codexModel,
        codexEffort,
        showCodexConnection,
        runCodexMessage,
        archiveCodexThread: async (threadId: string, serviceId?: string) => { await codex.archive(threadId, serviceId); },
        stopCodexActive: async () => { await codex.stopActive(); },
    };
}
