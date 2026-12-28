import { useCallback, useEffect, useLayoutEffect, useRef } from "react";
import { nanoid } from "nanoid";

import { useAgentSkillStore } from "@/shared/stores/use-agent-skill-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import type {
    CanvasAgentSkillSelection,
    CanvasAssistantMessage,
    CanvasAssistantReference,
} from "@/shared/types/canvas";

import { isApiCanvasAgentSession, isCodexCanvasAgentSession } from "../agent/canvas-agent-session";
import { composePromptWithSkillMentions } from "../utils/canvas-resource-references";
import { createSession } from "./canvas-assistant-helpers";
import type { CanvasAssistantState } from "./use-canvas-assistant-state";
import type { CanvasAssistantSessionActions } from "./use-canvas-assistant-session-actions";
import { useAssistantApiRunner } from "./use-assistant-api-runner";
import { useAssistantCodexRunner } from "./use-assistant-codex-runner";
import { useAssistantSessionState } from "./use-assistant-session-state";

type UseCanvasAssistantAgentInput = {
    state: CanvasAssistantState;
    sessionActions: CanvasAssistantSessionActions;
    onBeforeMessageAppend?: () => void;
};

/**
 * 画布助手 Agent / Codex 单向扁平组合 Hook（纯 .ts，零 JSX、零 createElement、零 switchModeRef）：
 * - 草稿、模式与 switchMode 由局部 Zustand `panelStore` 托管（0 依赖 codexRunner）；
 * - API Runner 与 Codex Runner 仅接收窄端口参数；
 * - 统一发送防重入锁、停止与重试编排。
 */
export function useCanvasAssistantAgent({ state, sessionActions, onBeforeMessageAppend }: UseCanvasAssistantAgentInput) {
    const {
        panelStore,
        canvasId,
        isDraftProject,
        messages,
        activeSession,
        resolvedActiveSessionId,
        mode,
        view,
        sessionAbortsRef,
        isSessionRunning,
        markSessionRunning,
        setSessionAbort,
        abortSession,
        isRunning,
        appMessage,
        onAgentConfigChange,
        resolveReferences,
        initialRequest,
        consumedInitialRequestRef,
        onInitialRequestConsumed,
        activeSessionIdRef,
        sessionsRef,
        composerReferences,
        selectedNodeIds,
        nodeById,
        videoNodesRef,
        effectiveConfig,
        isAiConfigReady,
        agentConfig,
        getAgentContext,
        cleanupImages,
    } = state;
    const { commitSessions, updateSession, appendMessage, updateMessage } = sessionActions;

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
        nodeById,
        selectedNodeIds,
        resolveReferences,
        effectiveConfig,
        isAiConfigReady,
        agentConfig,
        appMessage,
    });

    const codexRunner = useAssistantCodexRunner({
        canvasId,
        isDraftProject,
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
    });

    const sessionCleanup = useAssistantSessionState({
        canvasId,
        accountId,
        mode,
        panelStore,
        sessionsRef,
        activeSessionIdRef,
        commitSessions,
        setSessionAbort,
        abortSession,
        cleanupImages,
        stopApiSessionLocal: apiRunner.stopApiSessionLocal,
        codexStatus: codexRunner.codex.status,
        archiveCodexThread: codexRunner.archiveCodexThread,
        stopCodexActive: codexRunner.stopCodexActive,
    });

    const switchMode = useCallback(() => {
        panelStore.getState().switchMode({
            sessions: sessionsRef.current,
            activeSessionId: activeSessionIdRef.current,
            isRunning,
            commitSessions,
            onAgentConfigChange,
        });
    }, [activeSessionIdRef, commitSessions, isRunning, onAgentConfigChange, panelStore, sessionsRef]);

    const sendMessage = async (
        text: string,
        savedReferences?: CanvasAssistantReference[],
        skillOverride?: CanvasAgentSkillSelection[] | null,
        showSelectedSkills = skillOverride === undefined && panelStore.getState().selectedSkills.length > 0,
        keepDraft = false,
    ) => {
        const targetCanvasId = canvasId;
        const lockKey = activeSession?.id || "__pending_new__";
        // 同步防重入锁：在 await loadSkills / saveRemoteCanvasIfDirty 之前立即占锁，阻断双击重复发送。
        if (
            sendingSessionIdsRef.current.has(lockKey)
            || (activeSession && (isSessionRunning(activeSession.id) || sessionAbortsRef.current.has(activeSession.id)))
        ) {
            return;
        }
        if (mode === "codex" && codexRunner.codex.status !== "ready") {
            panelStore.getState().setView("connect");
            appMessage.info("请先连接本地 Codex 服务");
            return;
        }
        const session = activeSession || createSession(mode);
        if (sendingSessionIdsRef.current.has(session.id) || isSessionRunning(session.id)) return;
        sendingSessionIdsRef.current.add(lockKey);
        sendingSessionIdsRef.current.add(session.id);
        markSessionRunning(session.id, true);
        let handedOffToRun = false;
        try {
            const currentSelectedSkills = panelStore.getState().selectedSkills;
            const activeSkills = skillOverride !== undefined
                ? skillOverride || []
                : currentSelectedSkills.length
                    ? currentSelectedSkills
                    : session.activeSkills || [];
            const activeSkillContents: Array<{
                id: string;
                source: CanvasAgentSkillSelection["source"];
                name: string;
                content: string;
                hasFiles?: boolean;
            }> = [];

            if (activeSkills.length) {
                const skillStore = useAgentSkillStore.getState();
                if (!skillStore.systemSkills.length && !skillStore.userSkills.length) {
                    try {
                        await skillStore.loadSkills();
                    } catch (error) {
                        appMessage.error(error instanceof Error ? error.message : "Skill 加载失败");
                        return;
                    }
                }
                if (!mountedRef.current || canvasIdRef.current !== targetCanvasId) return;
                const availableSkills = [...useAgentSkillStore.getState().systemSkills, ...useAgentSkillStore.getState().userSkills];
                const latestSkills = activeSkills.map((selected) => (
                    availableSkills.find((skill) => skill.id === selected.id && skill.source === selected.source && skill.enabled)
                ));
                const unavailableSkill = activeSkills.find((_, index) => !latestSkills[index]);
                if (unavailableSkill) {
                    appMessage.error(`Skill「${unavailableSkill.name}」已不可用，请重新选择`);
                    return;
                }
                activeSkillContents.push(
                    ...latestSkills.map((skill) => ({
                        id: skill!.id,
                        source: skill!.source,
                        name: skill!.name,
                        content: skill!.content,
                        hasFiles: skill!.hasFiles,
                    })),
                );
            }

            if (!activeSession) commitSessions([session, ...sessionsRef.current], session.id);
            updateSession(session.id, (current) => ({
                ...current,
                activeSkills,
                updatedAt: new Date().toISOString(),
            }));

            const references = savedReferences || composerReferences;
            const messageReferenceNodeIds = references.map((reference) => reference.id);
            const wireText = composePromptWithSkillMentions(text, activeSkills);
            const userMessage: CanvasAssistantMessage = {
                id: nanoid(),
                role: "user",
                text: wireText,
                references,
                skills: activeSkills,
                skillsSelected: showSelectedSkills,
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
                store.setSelectedSkills([]);
                store.setRemovedReferenceIds(new Set(selectedNodeIds));
            }

            if (mode === "api") {
                if (!isApiCanvasAgentSession(session)) return;
                handedOffToRun = await apiRunner.sendApiMessage({
                    targetCanvasId,
                    session,
                    assistantId,
                    text,
                    references,
                    activeSkills,
                    activeSkillContents,
                    showSelectedSkills,
                });
                return;
            }
            if (!isCodexCanvasAgentSession(session)) return;
            await codexRunner.runCodexMessage({
                targetCanvasId,
                session,
                assistantId,
                text,
                references,
                messageReferenceNodeIds,
                activeSkillContents,
                skillsSelected: userMessage.skillsSelected,
            });
        } finally {
            sendingSessionIdsRef.current.delete(lockKey);
            sendingSessionIdsRef.current.delete(session.id);
            if (!handedOffToRun) markSessionRunning(session.id, false);
        }
    };

    const stopAgent = async () => {
        const session = activeSession;
        if (!session) return;
        if (isApiCanvasAgentSession(session)) {
            await apiRunner.stopApiAgent(session);
            return;
        }
        abortSession(session.id);
    };

    useEffect(() => {
        if (!initialRequest || consumedInitialRequestRef.current === initialRequest) return;
        consumedInitialRequestRef.current = initialRequest;
        onInitialRequestConsumed?.();
        void sendMessage(initialRequest.prompt, initialRequest.references, initialRequest.skills, initialRequest.skills.length > 0);
    }, [initialRequest, onInitialRequestConsumed]);

    // 推荐独立于编辑器：不附带草稿引用、Skill 或额外指令，复用正常发送与审批路径。
    const submitSuggestion = async (text: string) => {
        if (isRunning || !text.trim() || !activeSession || activeSessionIdRef.current !== activeSession.id) return;
        const current = sessionsRef.current.find((item) => item.id === activeSession.id);
        if (!current || current.messages.at(-1)?.id !== messages.at(-1)?.id) return;
        await sendMessage(text, [], [], false, true);
    };

    const submit = async (nextPrompt = panelStore.getState().prompt, referenceIds = panelStore.getState().composerReferenceIds) => {
        const text = nextPrompt.trim();
        if ((!text && !panelStore.getState().selectedSkills.length) || isRunning) return;
        await sendMessage(text, resolveReferences(referenceIds));
    };

    const retryMessage = (message: CanvasAssistantMessage) => {
        const index = messages.findIndex((item) => item.id === message.id);
        const user = messages.slice(0, index).findLast((item) => item.role === "user");
        if (user) void sendMessage(user.text, user.references, user.skills || [], user.skillsSelected);
    };

    return {
        codex: codexRunner.codex,
        switchMode,
        codexModel: codexRunner.codexModel,
        codexEffort: codexRunner.codexEffort,
        showCodexConnection: codexRunner.showCodexConnection,
        sendMessage,
        submit,
        submitSuggestion,
        retryMessage,
        reloadMessage: apiRunner.reloadMessage,
        removeSessions: sessionCleanup.removeSessions,
        stopAgent,
    };
}
