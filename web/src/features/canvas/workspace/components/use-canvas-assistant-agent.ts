import { useEffect, useLayoutEffect, useRef } from "react";
import { nanoid } from "nanoid";

import { extractSkillMentionIds } from "@/features/canvas/lib/canvas-prompt-tokens";
import { useAgentSkillStore } from "@/shared/stores/use-agent-skill-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import type {
    CanvasAssistantMessage,
    CanvasAssistantReference,
} from "@/shared/types/canvas";

import { isApiCanvasAgentSession } from "../agent/core/canvas-agent-session";
import { createSession } from "./canvas-assistant-helpers";
import type { CanvasAssistantState } from "./use-canvas-assistant-state";
import type { CanvasAssistantSessionActions } from "./use-canvas-assistant-session-actions";
import { useAssistantApiRunner } from "./use-assistant-api-runner";
import { useAssistantSessionState } from "./use-assistant-session-state";

type UseCanvasAssistantAgentInput = {
    state: CanvasAssistantState;
    sessionActions: CanvasAssistantSessionActions;
    onBeforeMessageAppend?: () => void;
};

/**
 * 画布助手单向扁平组合 Hook（纯 .ts，单一云端 API Agent 架构）：
 * - 草稿由局部 Zustand `panelStore` 托管；
 * - 统一发送防重入锁、停止、重新生成与会话清理编排。
 */
export function useCanvasAssistantAgent({ state, sessionActions, onBeforeMessageAppend }: UseCanvasAssistantAgentInput) {
    const {
        panelStore,
        canvasId,
        messages,
        activeSession,
        resolvedActiveSessionId,
        sessionAbortsRef,
        isSessionRunning,
        markSessionRunning,
        setSessionAbort,
        isRunning,
        appMessage,
        resolveReferences,
        initialRequest,
        consumedInitialRequestRef,
        onInitialRequestConsumed,
        activeSessionIdRef,
        sessionsRef,
        composerReferences,
        selectedNodeIds,
        nodeById,
        effectiveConfig,
        isAiConfigReady,
        agentConfig,
        cleanupImages,
    } = state;
    const { commitSessions, updateSession, appendMessage, updateMessage, updateSessionAndMessage } = sessionActions;

    const sendingSessionIdsRef = useRef(new Set<string>());
    const mountedRef = useRef(true);
    const canvasIdRef = useRef(canvasId);
    const accountId = useUserStore((store) => store.user?.id ?? "");

    useLayoutEffect(() => {
        canvasIdRef.current = canvasId;
    }, [canvasId]);

    useEffect(() => {
        mountedRef.current = true;
        return () => {
            mountedRef.current = false;
        };
    }, []);

    const apiRunner = useAssistantApiRunner({
        canvasId,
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
    });

    const sessionCleanup = useAssistantSessionState({
        canvasId,
        accountId,
        panelStore,
        sessionsRef,
        activeSessionIdRef,
        commitSessions,
        setSessionAbort,
        cleanupImages,
        stopApiSessionLocal: apiRunner.stopApiSessionLocal,
    });

    const sendMessage = async (
        text: string,
        savedReferences?: CanvasAssistantReference[],
        pinnedSkillIdsOverride?: string[] | null,
        keepDraft = false,
    ) => {
        const targetCanvasId = canvasId;
        const lockKey = activeSession?.id || "__pending_new__";
        if (
            sendingSessionIdsRef.current.has(lockKey) ||
            (activeSession && (isSessionRunning(activeSession.id) || sessionAbortsRef.current.has(activeSession.id)))
        ) {
            return;
        }
        const session = activeSession || createSession();
        if (sendingSessionIdsRef.current.has(session.id) || isSessionRunning(session.id)) return;
        sendingSessionIdsRef.current.add(lockKey);
        sendingSessionIdsRef.current.add(session.id);
        markSessionRunning(session.id, true);
        let handedOffToRun = false;
        try {
            const pinnedSkillIds = Array.from(
                new Set(
                    (pinnedSkillIdsOverride !== undefined ? pinnedSkillIdsOverride || [] : session.pinnedSkillIds || [])
                        .map((id) => id.trim())
                        .filter(Boolean),
                ),
            );
            const mentionedSkillIds = extractSkillMentionIds(text);
            const requiredSkillIds = Array.from(new Set([...pinnedSkillIds, ...mentionedSkillIds]));
            const activeSkillContents: Array<{
                id: string;
                source: "system" | "user";
                name: string;
                content: string;
                hasFiles?: boolean;
            }> = [];

            if (requiredSkillIds.length) {
                const skillStore = useAgentSkillStore.getState();
                if (!skillStore.systemSkills.length && !skillStore.userSkills.length) {
                    try {
                        await skillStore.loadSkills();
                    } catch (error) {
                        appMessage.error(error instanceof Error ? error.message : "技能目录加载失败");
                        return;
                    }
                }
                if (!mountedRef.current || canvasIdRef.current !== targetCanvasId) return;
                const availableSkills = [...useAgentSkillStore.getState().systemSkills, ...useAgentSkillStore.getState().userSkills];
                const byId = new Map(availableSkills.filter((skill) => skill.enabled).map((skill) => [skill.id, skill]));
                const unavailableId = requiredSkillIds.find((id) => !byId.has(id));
                if (unavailableId) {
                    appMessage.error("包含已禁用或已删除的技能，请取消固定或移除句中点名后重试");
                    return;
                }
                for (const id of requiredSkillIds) {
                    const matched = byId.get(id)!;
                    activeSkillContents.push({
                        id: matched.id,
                        source: matched.source,
                        name: matched.name,
                        content: matched.content,
                        hasFiles: matched.hasFiles,
                    });
                }
            }

            const existsInList = sessionsRef.current.some((item) => item.id === session.id);
            if (!existsInList) {
                commitSessions([{ ...session, pinnedSkillIds }, ...sessionsRef.current], session.id);
            } else if (pinnedSkillIdsOverride !== undefined) {
                updateSession(session.id, (current) => ({
                    ...current,
                    pinnedSkillIds,
                    updatedAt: new Date().toISOString(),
                }));
            }

            const references = savedReferences || composerReferences;
            const userMessage: CanvasAssistantMessage = {
                id: nanoid(),
                role: "user",
                text,
                references,
                status: "success",
            };
            const assistantId = nanoid();
            onBeforeMessageAppend?.();
            appendMessage(session.id, userMessage);
            appendMessage(session.id, { id: assistantId, role: "assistant", text: "", status: "thinking" });
            if (!keepDraft) {
                const store = panelStore.getState();
                store.setPrompt("");
                store.setComposerReferenceIds([]);
                store.setRemovedReferenceIds(new Set(selectedNodeIds));
            }

            if (!isApiCanvasAgentSession(session)) return;
            handedOffToRun = await apiRunner.sendMessage({
                targetCanvasId,
                session,
                assistantId,
                text,
                references,
                pinnedSkillIds,
                activeSkillContents,
            });
        } finally {
            sendingSessionIdsRef.current.delete(lockKey);
            sendingSessionIdsRef.current.delete(session.id);
            if (!handedOffToRun) markSessionRunning(session.id, false);
        }
    };

    const stopAgent = async () => {
        const session = activeSession;
        if (!session || !isApiCanvasAgentSession(session)) return;
        await apiRunner.stop(session);
    };

    useEffect(() => {
        if (!initialRequest || consumedInitialRequestRef.current === initialRequest) return;
        consumedInitialRequestRef.current = initialRequest;
        onInitialRequestConsumed?.();
        void sendMessage(initialRequest.prompt, initialRequest.references, initialRequest.pinnedSkillIds);
    }, [initialRequest, onInitialRequestConsumed]);

    const submitSuggestion = async (text: string) => {
        if (isRunning || !text.trim() || !activeSession || activeSessionIdRef.current !== activeSession.id) return;
        const current = sessionsRef.current.find((item) => item.id === activeSession.id);
        if (!current || current.messages.at(-1)?.id !== messages.at(-1)?.id) return;
        await sendMessage(text, [], undefined, true);
    };

    const submit = async (nextPrompt = panelStore.getState().prompt, referenceIds = panelStore.getState().composerReferenceIds) => {
        const text = nextPrompt.trim();
        if (!text || isRunning) return;
        await sendMessage(text, resolveReferences(referenceIds));
    };

    return {
        sendMessage,
        submit,
        submitSuggestion,
        reloadMessage: apiRunner.reloadMessage,
        removeSessions: sessionCleanup.removeSessions,
        stopAgent,
    };
}
