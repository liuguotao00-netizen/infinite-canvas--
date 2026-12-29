import { useCallback, useEffect, useLayoutEffect, useRef, type MutableRefObject } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { nanoid } from "nanoid";

import { extractPromptKnowledgeMentions, extractSkillMentionIds } from "@/features/canvas/lib/canvas-prompt-tokens";
import { canvasAgentUserErrorMessage } from "@/features/canvas/lib/canvas-agent-error";
import {
    normalizeCanvasAgentLimit,
    normalizeCanvasAgentMaxCredits,
    resolveCanvasAgentTextSelection,
    resolveCanvasAgentThinkingLevel,
} from "@/features/canvas/lib/canvas-agent-config";
import { isAbortError } from "@/shared/lib/abort-error";
import { catalogModelCostFor, channelIdForActiveModel } from "@/shared/lib/model-config-pure";
import { useAgentSkillStore } from "@/shared/stores/use-agent-skill-store";
import { useKnowledgeStore } from "@/shared/stores/use-knowledge-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { KnowledgeRunConfig } from "@/shared/types/knowledge";
import { useCanvasStore } from "@/features/canvas";
import { applyRemoteAgentCanvasChange, hasRemoteUserDataSyncSession } from "@/shared/runtime-bridge";
import type { CreateCanvasAgentRunInput } from "@/features/canvas/services/api/agent-run";
import {
    CanvasNodeType,
    type ApiCanvasAssistantSession,
    type CanvasAgentConfig,
    type CanvasAgentRetryContext,
    type CanvasAssistantMessage,
    type CanvasAssistantReference,
    type CanvasAssistantSession,
    type CanvasNodeData,
} from "@/shared/types/canvas";

import type { AssistantPanelMode, AssistantPanelStore } from "../agent/hooks/assistant-panel-store";
import { isApiCanvasAgentSession } from "../agent/core/canvas-agent-session";
import {
    buildCanvasAgentRunInputFromRetryContext,
    cloneRetryMediaSelection,
    validateCanvasAgentRetryModels,
} from "../agent/core/canvas-agent-run-request";
import { fetchAgentWork, type CanvasAgentWork } from "../agent/core/canvas-agent-work";
import { CanvasAgentRunController, type CanvasAgentRunUpdate } from "../agent/core/canvas-agent-run-controller";
import { preserveUndoneToolStatus } from "../agent/core/agent-canvas-undo";
import { invalidateCanvasAgentQueries } from "../agent/hooks/assistant-ui-hooks";
import {
    buildAgentMediaSelection,
    syncCanvasBeforeAgentAction,
    type EffectiveAgentConfig,
} from "./use-assistant-session-state";

type SendApiMessageInput = {
    targetCanvasId: string;
    session: ApiCanvasAssistantSession;
    assistantId: string;
    text: string;
    references: CanvasAssistantReference[];
    pinnedSkillIds: string[];
    activeSkillContents: Array<{
        id: string;
        source: "system" | "user";
        name: string;
        content: string;
        hasFiles?: boolean;
    }>;
};

type UseAssistantApiRunnerOptions = {
    canvasId: string;
    mode: AssistantPanelMode;
    activeSession: CanvasAssistantSession | null;
    resolvedActiveSessionId: string | null;
    panelStore: AssistantPanelStore;
    sessionsRef: MutableRefObject<CanvasAssistantSession[]>;
    activeSessionIdRef: MutableRefObject<string | null>;
    sessionAbortsRef: MutableRefObject<Map<string, AbortController>>;
    sendingSessionIdsRef: MutableRefObject<Set<string>>;
    setSessionAbort: (sessionId: string, controller: AbortController | null) => void;
    updateSession: (sessionId: string, updater: (session: CanvasAssistantSession) => CanvasAssistantSession) => void;
    updateMessage: (
        sessionId: string,
        messageId: string,
        patch: Partial<CanvasAssistantMessage> | ((message: CanvasAssistantMessage) => Partial<CanvasAssistantMessage>),
    ) => void;
    updateSessionAndMessage?: (
        sessionId: string,
        messageId: string | undefined,
        messagePatch: Partial<CanvasAssistantMessage> | ((message: CanvasAssistantMessage) => Partial<CanvasAssistantMessage>),
        sessionUpdater: (session: CanvasAssistantSession) => CanvasAssistantSession,
    ) => void;
    nodeById: Map<string, CanvasNodeData>;
    selectedNodeIds: Set<string>;
    resolveReferences: (ids: string[]) => CanvasAssistantReference[];
    effectiveConfig: EffectiveAgentConfig;
    isAiConfigReady: (config: EffectiveAgentConfig, model: string) => boolean;
    agentConfig: CanvasAgentConfig;
    appMessage: { error: (content: string) => void };
};

/**
 * API 模式 Agent Run 编排 Hook（React 19 StrictMode 安全，零 render 期 ref 写/实例化）：
 * 1. 在 useEffect 中创建与释放 CanvasAgentRunController，避免 StrictMode 首次卸载后遗留僵尸控制器；
 * 2. 刷新/重新进入时按 lastEventSeq 断线续流未终态 Run，并在卸载/切换时中止在途请求；
 * 3. 提供统一启动、发送、取消与基于原请求快照的重新生成（reloadMessage）链路。
 */
/** 构造当前画布本轮 Agent Run 携带的知识库挂载与 `#` 点名配置（与后端 RunRequest.Knowledge 字段严格一致）。 */
function buildKnowledgeRunConfig(projectId: string, prompt: string): KnowledgeRunConfig {
    const pref = useKnowledgeStore.getState().getMountPref(projectId);
    return {
        autoSystem: pref.autoSystem,
        preset: pref.preset,
        pinnedSourceIds: [...pref.pinnedSourceIds],
        mentionedSourceIds: extractPromptKnowledgeMentions(prompt),
    };
}

export function useAssistantApiRunner(options: UseAssistantApiRunnerOptions) {
    const {
        canvasId,
        mode,
        activeSession,
        resolvedActiveSessionId,
        panelStore,
        sessionsRef,
        activeSessionIdRef,
        sessionAbortsRef,
        sendingSessionIdsRef,
        setSessionAbort,
        updateSession,
        updateMessage,
        updateSessionAndMessage,
        nodeById,
        selectedNodeIds,
        resolveReferences,
        effectiveConfig,
        isAiConfigReady,
        agentConfig,
        appMessage,
    } = options;

    const queryClient = useQueryClient();
    const runControllerRef = useRef<CanvasAgentRunController | null>(null);
    const retryInFlightRef = useRef(false);
    const invalidationTimersRef = useRef(new Map<string, number>());
    const mountedRef = useRef(true);
    const canvasIdRef = useRef(canvasId);
    const runUpdateRef = useRef<(update: CanvasAgentRunUpdate) => void>(() => undefined);

    const handleRunUpdate = useCallback((update: CanvasAgentRunUpdate) => {
        // 已删除会话的迟到 Run/SSE 事件直接丢弃，不能重新创建或污染会话。
        const targetSession = sessionsRef.current.find((session) => session.id === update.sessionId);
        if (!targetSession) return;
        const targetMessageId = update.messageId
            || [...targetSession.messages].reverse().find((message) => message.role === "assistant" && message.runId === update.runId)?.id
            || [...targetSession.messages].reverse().find((message) => message.role === "assistant")?.id
            || "";

        // 纯临时流式增量（agent_delta）：仅更新局部 panelStore 叠加层，零写入全局 CanvasStore，彻底避免整张画布重渲染与持久化风暴。
        if (update.ephemeral && !update.terminal && targetMessageId) {
            const targetMessage = targetSession.messages.find((message) => message.id === targetMessageId);
            const patch: Partial<CanvasAssistantMessage> = {
                ...update.patch,
                ...(update.patch.toolEvents && targetMessage
                    ? { toolEvents: preserveUndoneToolStatus(targetMessage.toolEvents, update.patch.toolEvents) }
                    : {}),
                runId: update.runId,
            };
            panelStore.getState().setEphemeralOverlay(update.sessionId, {
                messageId: targetMessageId,
                runId: update.runId,
                patch,
            });
            return;
        }

        // 权威检查点 / 终态到达：立即清空该会话的临时叠加层，并单次原子提交消息与会话状态。
        panelStore.getState().clearEphemeralOverlay(update.sessionId);
        const buildMessagePatch = (message: CanvasAssistantMessage): Partial<CanvasAssistantMessage> => ({
            ...update.patch,
            ...(update.patch.toolEvents
                ? { toolEvents: preserveUndoneToolStatus(message.toolEvents, update.patch.toolEvents) }
                : {}),
            runId: update.runId,
        });
        const applySessionMeta = (current: CanvasAssistantSession): CanvasAssistantSession => {
            if (!isApiCanvasAgentSession(current)) return current;
            const next: ApiCanvasAssistantSession = { ...current, updatedAt: new Date().toISOString() };
            if ("runId" in update.sessionPatch) {
                if (update.sessionPatch.runId) next.runId = update.sessionPatch.runId;
                else delete next.runId;
            }
            if (typeof update.sessionPatch.lastEventSeq === "number") next.lastEventSeq = update.sessionPatch.lastEventSeq;
            if (update.sessionPatch.thinkingLevel) next.thinkingLevel = update.sessionPatch.thinkingLevel;
            if ("contextUsage" in update.sessionPatch) {
                const contextUsage = update.sessionPatch.contextUsage;
                if (contextUsage) next.contextUsage = contextUsage;
                else delete next.contextUsage;
            }
            return next;
        };
        if (updateSessionAndMessage) {
            updateSessionAndMessage(update.sessionId, targetMessageId || undefined, buildMessagePatch, applySessionMeta);
        } else {
            if (targetMessageId) updateMessage(update.sessionId, targetMessageId, buildMessagePatch);
            updateSession(update.sessionId, applySessionMeta);
        }
        if (update.terminal) {
            setSessionAbort(update.sessionId, null);
            panelStore.getState().markSessionRunning(update.sessionId, false);
        }
    }, [panelStore, sessionsRef, setSessionAbort, updateMessage, updateSession, updateSessionAndMessage]);

    // 所有可变 ref 同步全部移入 layoutEffect，零 render 期 mutate ref。
    useLayoutEffect(() => {
        canvasIdRef.current = canvasId;
        runUpdateRef.current = handleRunUpdate;
    }, [canvasId, handleRunUpdate]);

    // CanvasAgentRunController 生命周期严格绑定 useEffect（StrictMode 双挂载每次都获得全新存活实例）。
    useEffect(() => {
        mountedRef.current = true;
        const timers = invalidationTimersRef.current;
        const controller = new CanvasAgentRunController({
            onUpdate: (update) => runUpdateRef.current(update),
            onInteractionChanged: ({ conversationId }) => {
                const currentAccount = useUserStore.getState().user?.id;
                const projectId = canvasIdRef.current;
                if (!currentAccount || !projectId || !conversationId) return;
                const key = `${currentAccount}:${projectId}:${conversationId}`;
                if (timers.has(key)) return;
                const timer = window.setTimeout(() => {
                    timers.delete(key);
                    void invalidateCanvasAgentQueries(queryClient, currentAccount, projectId, conversationId);
                }, 60);
                timers.set(key, timer);
            },
            onCanvasChanged: (event) => {
                if (!hasRemoteUserDataSyncSession()) return;
                if (event.projectId && event.projectId !== canvasIdRef.current) return;
                void applyRemoteAgentCanvasChange(canvasIdRef.current, {
                    ...event,
                    canvasId: canvasIdRef.current,
                    ...(event.projectId ? {} : { projectId: canvasIdRef.current }),
                }).catch(() => undefined);
            },
            onCanvasUndone: (event) => {
                if (!hasRemoteUserDataSyncSession()) return;
                const targetCanvasId = event.canvasId || canvasIdRef.current;
                void applyRemoteAgentCanvasChange(targetCanvasId, {
                    canvasId: targetCanvasId,
                    projectId: targetCanvasId,
                    revision: event.revision,
                    source: "agent_undo",
                }).catch(() => undefined);
            },
        });
        runControllerRef.current = controller;
        return () => {
            mountedRef.current = false;
            controller.dispose();
            if (runControllerRef.current === controller) {
                runControllerRef.current = null;
            }
            for (const timer of timers.values()) window.clearTimeout(timer);
            timers.clear();
        };
    }, [queryClient]);

    const activeApiRunId = activeSession?.provider === "api" ? activeSession.runId : undefined;

    // 刷新/重新打开后恢复未终态的服务端 Run，从 lastEventSeq 续放事件；卸载或切换时中止在途快照查询。
    useEffect(() => {
        if (mode !== "api" || !activeSession || !isApiCanvasAgentSession(activeSession) || !activeSession.runId) return;
        const sessionId = activeSession.id;
        const runId = activeSession.runId;
        const assistant = activeSession.messages.find((message) => message.role === "assistant" && message.runId === runId);
        if (!assistant) return;
        const controller = runControllerRef.current;
        if (!controller || controller.isActive(sessionId)) return;
        const abort = new AbortController();
        setSessionAbort(sessionId, abort);
        panelStore.getState().markSessionRunning(sessionId, true);
        void controller
            .resumeSession(activeSession, assistant, canvasIdRef.current, abort.signal)
            .then((resumed) => {
                if (!resumed) {
                    if (sessionAbortsRef.current.get(sessionId) === abort) setSessionAbort(sessionId, null);
                    panelStore.getState().markSessionRunning(sessionId, false);
                }
            })
            .catch(() => {
                if (sessionAbortsRef.current.get(sessionId) === abort) setSessionAbort(sessionId, null);
                panelStore.getState().markSessionRunning(sessionId, false);
            });
        return () => {
            if (!abort.signal.aborted && !controller.isActive(sessionId)) {
                abort.abort(new DOMException("恢复查询已取消", "AbortError"));
            }
        };
    }, [canvasId, mode, activeSession?.id, activeApiRunId, resolvedActiveSessionId, panelStore, sessionAbortsRef, setSessionAbort]);

    const stopApiSessionLocal = useCallback((sessionId: string) => {
        panelStore.getState().clearEphemeralOverlay(sessionId);
        if (runControllerRef.current?.isActive(sessionId)) runControllerRef.current.stopLocal(sessionId);
    }, [panelStore]);

    /** API Run 唯一启动入口：按 sessionId 维护运行互斥，支持复用前置同步阶段登记的 AbortController。 */
    const launchApiRun = async (
        sessionId: string,
        messageId: string,
        request: CreateCanvasAgentRunInput,
        existingController?: AbortController,
    ) => {
        const runController = runControllerRef.current;
        if (!runController) throw new Error("Agent 控制器尚未就绪");
        const controller = existingController ?? new AbortController();
        if (controller.signal.aborted) {
            if (sessionAbortsRef.current.get(sessionId) === controller) setSessionAbort(sessionId, null);
            panelStore.getState().markSessionRunning(sessionId, false);
            return;
        }
        setSessionAbort(sessionId, controller);
        panelStore.getState().markSessionRunning(sessionId, true);
        try {
            await runController.startRun({ sessionId, messageId, request }, controller.signal);
        } catch (error) {
            const aborted = controller.signal.aborted || isAbortError(error);
            if (aborted) {
                updateMessage(sessionId, messageId, { status: "success", activity: undefined });
            } else {
                const errorText = canvasAgentUserErrorMessage(error, "启动 Agent 失败");
                updateMessage(sessionId, messageId, {
                    text: errorText,
                    error: errorText,
                    status: "error",
                    activity: undefined,
                });
            }
            if (sessionAbortsRef.current.get(sessionId) === controller) setSessionAbort(sessionId, null);
            panelStore.getState().markSessionRunning(sessionId, false);
            if (!aborted) throw error;
        }
    };

    /** API 通道发送主流程：保存重试快照、校验配置并同步画布后启动 Run，返回是否已移交给运行态。 */
    const sendApiMessage = async ({
        targetCanvasId,
        session,
        assistantId,
        text,
        references,
        pinnedSkillIds,
        activeSkillContents,
    }: SendApiMessageInput): Promise<boolean> => {
        const textSelection = resolveCanvasAgentTextSelection(agentConfig, effectiveConfig);
        const media = buildAgentMediaSelection(effectiveConfig, agentConfig);
        const resolvedThinking = resolveCanvasAgentThinkingLevel({
            agentConfig,
            effectiveConfig,
            sessionThinkingLevel: session.thinkingLevel,
        });
        const channelId = textSelection.textChannelId || channelIdForActiveModel({ ...effectiveConfig, model: textSelection.model });
        const cost = catalogModelCostFor(effectiveConfig, textSelection.model, channelId);
        const logicalModelId = cost?.logicalModelId;
        const enableVideoAnalysis = activeSkillContents.some(({ content }) => /\banalyze_video\b/.test(content))
            || references.some(({ type }) => type === CanvasNodeType.Video);
        const retryContext: CanvasAgentRetryContext = {
            prompt: text,
            references: references.map(({ id, type, title, label }) => ({ id, type, title, label })),
            selectedNodeIds: Array.from(selectedNodeIds),
            pinnedSkillIds: [...pinnedSkillIds],
            textModel: textSelection.model,
            textChannelId: channelId,
            textThinkingLevel: resolvedThinking.level,
            ...(logicalModelId ? { logicalModelId } : {}),
            ...(logicalModelId ? {} : { channelId, modelKey: textSelection.model }),
            media: {
                image: cloneRetryMediaSelection(media.image),
                video: cloneRetryMediaSelection(media.video),
                audio: cloneRetryMediaSelection(media.audio),
            },
            maxCredits: normalizeCanvasAgentMaxCredits(agentConfig.maxCredits),
            maxSteps: normalizeCanvasAgentLimit(agentConfig.maxSteps),
            maxGenerationTasks: normalizeCanvasAgentLimit(agentConfig.maxGenerationTasks),
            maxVideoSeconds: normalizeCanvasAgentLimit(agentConfig.maxVideoSeconds),
            enableVideoAnalysis,
        };
        updateSession(session.id, (current) => (
            isApiCanvasAgentSession(current)
                ? { ...current, retryContexts: { ...(current.retryContexts || {}), [assistantId]: retryContext } }
                : current
        ));
        if (!isAiConfigReady(effectiveConfig, textSelection.model)) {
            const errorText = "文本模型尚未配置完成。请先选择文本模型和渠道，然后再继续。";
            updateMessage(session.id, assistantId, {
                text: errorText,
                error: errorText,
                status: "error",
                activity: undefined,
            });
            return false;
        }
        // 在画布同步之前就创建并登记 AbortController，确保同步飞行中点击停止 100% 立即中断且不再建单。
        const controller = new AbortController();
        const { signal } = controller;
        setSessionAbort(session.id, controller);
        panelStore.getState().markSessionRunning(session.id, true);
        const releasePendingStart = () => {
            if (sessionAbortsRef.current.get(session.id) === controller) setSessionAbort(session.id, null);
            panelStore.getState().markSessionRunning(session.id, false);
        };
        try {
            await syncCanvasBeforeAgentAction(targetCanvasId, false, signal);
        } catch (error) {
            releasePendingStart();
            if (signal.aborted || isAbortError(error)) {
                updateMessage(session.id, assistantId, { status: "success", activity: undefined });
                return false;
            }
            const errorText = canvasAgentUserErrorMessage(error, "画布同步失败，无法启动 Agent");
            updateMessage(session.id, assistantId, {
                text: errorText,
                error: errorText,
                status: "error",
                activity: undefined,
            });
            return false;
        }
        if (signal.aborted) {
            releasePendingStart();
            updateMessage(session.id, assistantId, { status: "success", activity: undefined });
            return false;
        }
        if (!mountedRef.current || canvasIdRef.current !== targetCanvasId) {
            releasePendingStart();
            return false;
        }
        const revision = useCanvasStore.getState().projects.find((project) => project.id === targetCanvasId)?.revision;
        const request = buildCanvasAgentRunInputFromRetryContext({
            conversationId: session.id,
            projectId: targetCanvasId,
            retry: retryContext,
            knowledge: buildKnowledgeRunConfig(targetCanvasId, text),
            expectedRevision: revision,
            idempotencyKey: nanoid(),
        });
        try {
            await launchApiRun(session.id, assistantId, request, controller);
            return !signal.aborted;
        } catch {
            // 启动失败的真实原因已写回助手消息；重试仍可沿用原请求快照。
            return false;
        }
    };

    /**
     * 取消 API 会话 Run：
     * - 若仍处于建单飞行中（尚未拿到 runId），先中止建单 AbortController；
     * - 有活跃 Run 或 session.runId 时唯一委托 `CanvasAgentRunController.cancel` 经服务端权威终态收敛，绝不强行覆写 `status: "success"`。
     */
    const stopApiAgent = async (session: ApiCanvasAssistantSession) => {
        const runId = session.runId;
        const lastAssistant = [...session.messages].reverse().find((message) => message.role === "assistant");
        const hasActiveBinding = Boolean(runControllerRef.current?.isActive(session.id));
        if (!hasActiveBinding && !runId) {
            const pendingAbort = sessionAbortsRef.current.get(session.id);
            if (pendingAbort && !pendingAbort.signal.aborted) {
                pendingAbort.abort(new DOMException("用户已取消启动 Agent", "AbortError"));
            }
            setSessionAbort(session.id, null);
            panelStore.getState().markSessionRunning(session.id, false);
            return;
        }
        let terminalConfirmed = false;
        try {
            terminalConfirmed = Boolean(await runControllerRef.current?.cancel(session.id, runId, lastAssistant?.id));
        } catch (error) {
            appMessage.error(canvasAgentUserErrorMessage(error, "取消 Agent 失败"));
            if (lastAssistant) updateMessage(session.id, lastAssistant.id, { activity: "取消失败，等待服务端确认终态" });
            return;
        }
        if (!terminalConfirmed) {
            if (lastAssistant) updateMessage(session.id, lastAssistant.id, { activity: "取消已提交，等待服务端确认终态" });
            return;
        }
        setSessionAbort(session.id, null);
        panelStore.getState().markSessionRunning(session.id, false);
    };

    /**
     * API 消息重新生成：按原助手 ID 与父用户消息精确定位，
     * 与 sendMessage 共享 `sendingSessionIdsRef` 互斥锁，并在每个 await 后校验画布与会话作用域。
     */
    const reloadMessage = async (parentId: string | null, sourceId: string) => {
        if (mode !== "api") throw new Error("仅创作 Agent 会话支持重新生成");
        const targetCanvasId = canvasIdRef.current;
        const currentId = activeSessionIdRef.current;
        const current = sessionsRef.current.find((item) => item.id === currentId);
        if (!current || !isApiCanvasAgentSession(current)) throw new Error("当前会话不存在，无法重新生成");
        const store = panelStore.getState();
        if (
            retryInFlightRef.current
            || sendingSessionIdsRef.current.has(current.id)
            || store.isSessionRunning(current.id)
            || sessionAbortsRef.current.has(current.id)
            || runControllerRef.current?.isActive(current.id)
        ) {
            throw new Error("当前对话正在运行，请稍后再重新生成");
        }
        const targetIndex = current.messages.findIndex((message) => message.id === sourceId);
        const target = targetIndex >= 0 ? current.messages[targetIndex] : undefined;
        if (!target || target.role !== "assistant") throw new Error("找不到原助手消息，无法重新生成");
        const parent = targetIndex > 0 ? current.messages[targetIndex - 1] : undefined;
        if (!parent || parent.role !== "user" || parent.id !== parentId) throw new Error("原对话消息已变化，无法重新生成");
        const retry = current.retryContexts?.[sourceId];
        if (!retry) throw new Error("缺少原请求信息，无法重新生成");
        retryInFlightRef.current = true;
        sendingSessionIdsRef.current.add(current.id);
        const ensureStillInScope = () => {
            if (!mountedRef.current || canvasIdRef.current !== targetCanvasId || activeSessionIdRef.current !== current.id) {
                throw new Error("会话已切换，重新生成已取消");
            }
        };
        try {
            let latestWork: CanvasAgentWork;
            try {
                latestWork = await fetchAgentWork({ projectId: targetCanvasId, conversationId: current.id });
            } catch (error) {
                throw new Error(canvasAgentUserErrorMessage(error, "无法确认当前会话状态，请稍后重试"));
            }
            ensureStillInScope();
            if (latestWork.waiting && ["waiting", "ready", "resuming"].includes(latestWork.waiting.status)) {
                throw new Error("当前有待处理的确认或回答，处理后再重新生成");
            }
            if (
                panelStore.getState().isSessionRunning(current.id)
                || sessionAbortsRef.current.has(current.id)
                || runControllerRef.current?.isActive(current.id)
            ) {
                throw new Error("当前对话正在运行，请稍后再重新生成");
            }
            const modelError = validateCanvasAgentRetryModels(retry, effectiveConfig);
            if (modelError) throw new Error(modelError);
            const resolvedReferences = resolveReferences(retry.references.map((reference) => reference.id));
            if (resolvedReferences.length !== retry.references.length) throw new Error("原引用素材已不可用，请重新发送");
            if (retry.selectedNodeIds.some((nodeId) => !nodeById.has(nodeId))) throw new Error("原选中的画布素材已不可用，请重新发送");
            const requiredSkillIds = Array.from(new Set([...retry.pinnedSkillIds, ...extractSkillMentionIds(retry.prompt)]));
            if (requiredSkillIds.length) {
                const skillStore = useAgentSkillStore.getState();
                if (!skillStore.systemSkills.length && !skillStore.userSkills.length) {
                    try {
                        await skillStore.loadSkills();
                    } catch (error) {
                        throw new Error(error instanceof Error ? error.message : "技能目录加载失败");
                    }
                }
                ensureStillInScope();
                const availableSkills = [...useAgentSkillStore.getState().systemSkills, ...useAgentSkillStore.getState().userSkills];
                const enabledIds = new Set(availableSkills.filter((skill) => skill.enabled).map((skill) => skill.id));
                if (requiredSkillIds.some((id) => !enabledIds.has(id))) {
                    throw new Error("原消息使用的技能已不可用，请重新发送");
                }
            }
            ensureStillInScope();
            try {
                await syncCanvasBeforeAgentAction(targetCanvasId);
            } catch (error) {
                throw new Error(canvasAgentUserErrorMessage(error, "画布同步失败，无法重新发送"));
            }
            ensureStillInScope();
            const revision = useCanvasStore.getState().projects.find((project) => project.id === targetCanvasId)?.revision;
            const request = buildCanvasAgentRunInputFromRetryContext({
                conversationId: current.id,
                projectId: targetCanvasId,
                retry,
                knowledge: buildKnowledgeRunConfig(targetCanvasId, retry.prompt),
                expectedRevision: revision,
                idempotencyKey: nanoid(),
            });
            const newUserMessage: CanvasAssistantMessage = {
                id: nanoid(),
                role: "user",
                text: retry.prompt,
                references: resolvedReferences,
                status: "success",
            };
            const newAssistantId = nanoid();
            updateSession(current.id, (session) => (
                isApiCanvasAgentSession(session)
                    ? {
                        ...session,
                        messages: [
                            ...session.messages,
                            newUserMessage,
                            { id: newAssistantId, role: "assistant", text: "", status: "thinking" as const },
                        ],
                        retryContexts: { ...(session.retryContexts || {}), [newAssistantId]: retry },
                        updatedAt: new Date().toISOString(),
                    }
                    : session
            ));
            await launchApiRun(current.id, newAssistantId, request);
        } finally {
            sendingSessionIdsRef.current.delete(current.id);
            retryInFlightRef.current = false;
        }
    };

    return {
        sendMessage: sendApiMessage,
        reloadMessage,
        stop: stopApiAgent,
        stopApiSessionLocal,
    };
}
