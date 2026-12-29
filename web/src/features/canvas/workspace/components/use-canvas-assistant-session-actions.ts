import { useEffect, type MutableRefObject } from "react";

import { displayPromptSummary } from "@/features/canvas/lib/canvas-mention-display";
import { flushCanvasStorePersistence } from "@/features/canvas";
import { MAX_CANVAS_AGENT_SKILLS } from "@/shared/constant/canvas";
import {
    type CanvasAssistantMessage,
    type CanvasAssistantSession,
} from "@/shared/types/canvas";

import type { AssistantPanelMode, AssistantPanelStore } from "../agent/hooks/assistant-panel-store";
import { persistSessionRename } from "../agent/core/canvas-agent-session";
import { createSession } from "./canvas-assistant-helpers";

type CanvasAssistantSessionActionsInput = {
    panelStore: AssistantPanelStore;
    appMessage: { warning: (content: string) => void };
    mode: AssistantPanelMode;
    activeSession: CanvasAssistantSession | null;
    sessionsRef: MutableRefObject<CanvasAssistantSession[]>;
    activeSessionIdRef: MutableRefObject<string | null>;
    selectedNodeKey: string;
    onSessionsChange: (sessions: CanvasAssistantSession[], activeSessionId: string | null) => void;
};

/** 会话列表与消息更新基础操作（窄端口，直接协作局部 panelStore）。 */
export function useCanvasAssistantSessionActions(input: CanvasAssistantSessionActionsInput) {
    const {
        panelStore,
        appMessage,
        mode,
        activeSession,
        sessionsRef,
        activeSessionIdRef,
        selectedNodeKey,
        onSessionsChange,
    } = input;

    useEffect(() => {
        panelStore.getState().setRemovedReferenceIds(new Set());
    }, [panelStore, selectedNodeKey]);

    /** 仅更新 React/Store 内存态，完整保留 agent_delta 实时打字机文本与思考流；落盘与云同步由存储出口统一投影。 */
    const commitSessions = (nextSessions: CanvasAssistantSession[], nextActiveSessionId = activeSessionIdRef.current) => {
        sessionsRef.current = nextSessions;
        activeSessionIdRef.current = nextActiveSessionId;
        const selected = nextSessions.find((session) => session.id === nextActiveSessionId);
        if (selected) panelStore.getState().rememberSessionId(selected.provider, selected.id);
        onSessionsChange(nextSessions, nextActiveSessionId);
    };

    const updateSession = (sessionId: string, updater: (session: CanvasAssistantSession) => CanvasAssistantSession) => {
        commitSessions(sessionsRef.current.map((session) => (session.id === sessionId ? updater(session) : session)));
    };

    const renameSession = async (sessionId: string, title: string) => {
        const session = sessionsRef.current.find((item) => item.id === sessionId);
        if (!session) throw new Error("会话不存在");
        const originalTitle = session.title;
        const originalUpdatedAt = session.updatedAt;
        await persistSessionRename({
            title,
            currentTitle: originalTitle,
            applyTitle: (nextTitle) => updateSession(sessionId, (current) => ({
                ...current,
                title: nextTitle,
                updatedAt: nextTitle === originalTitle ? originalUpdatedAt : new Date().toISOString(),
            })),
            persist: flushCanvasStorePersistence,
        });
    };

    const appendMessage = (sessionId: string, message: CanvasAssistantMessage) => {
        updateSession(sessionId, (session) => ({
            ...session,
            title: session.messages.length ? session.title : displayPromptSummary(message.text).slice(0, 28),
            messages: [...session.messages, message],
            updatedAt: new Date().toISOString(),
        }));
    };

    const updateMessage = (
        sessionId: string,
        messageId: string,
        patch: Partial<CanvasAssistantMessage> | ((message: CanvasAssistantMessage) => Partial<CanvasAssistantMessage>),
    ) => {
        updateSession(sessionId, (session) => ({
            ...session,
            messages: session.messages.map((message) => (
                message.id === messageId
                    ? { ...message, ...(typeof patch === "function" ? patch(message) : patch) }
                    : message
            )),
            updatedAt: new Date().toISOString(),
        }));
    };

    /** 单次原子提交消息与会话元数据，避免一条权威事件触发两次画布 Store 更新与双倍持久化投影。 */
    const updateSessionAndMessage = (
        sessionId: string,
        messageId: string | undefined,
        messagePatch: Partial<CanvasAssistantMessage> | ((message: CanvasAssistantMessage) => Partial<CanvasAssistantMessage>),
        sessionUpdater: (session: CanvasAssistantSession) => CanvasAssistantSession,
    ) => {
        updateSession(sessionId, (session) => {
            const withMessage = messageId
                ? {
                    ...session,
                    messages: session.messages.map((message) => (
                        message.id === messageId
                            ? { ...message, ...(typeof messagePatch === "function" ? messagePatch(message) : messagePatch) }
                            : message
                    )),
                }
                : session;
            return sessionUpdater(withMessage);
        });
    };

    const startChatSession = () => {
        if (activeSession && activeSession.messages.length === 0) {
            commitSessions(sessionsRef.current, activeSession.id);
            return;
        }
        const session = createSession(mode);
        commitSessions([session, ...sessionsRef.current], session.id);
    };

    const setSessionPinnedSkillIds = (updater: (current: string[]) => string[]) => {
        const target = activeSession || createSession(mode);
        const currentIds = target.pinnedSkillIds || [];
        const nextIds = Array.from(new Set(updater(currentIds).map((id) => id.trim()).filter(Boolean)));
        if (nextIds.length > MAX_CANVAS_AGENT_SKILLS) {
            appMessage.warning(`每个对话最多固定 ${MAX_CANVAS_AGENT_SKILLS} 个技能`);
            return;
        }
        const existsInList = sessionsRef.current.some((item) => item.id === target.id);
        const now = new Date().toISOString();
        if (!existsInList) {
            commitSessions([{ ...target, pinnedSkillIds: nextIds, updatedAt: now }, ...sessionsRef.current], target.id);
            return;
        }
        updateSession(target.id, (current) => ({
            ...current,
            pinnedSkillIds: nextIds,
            updatedAt: now,
        }));
    };

    const togglePinnedSkill = (skillId: string) => {
        const clean = skillId.trim();
        if (!clean) return;
        // 技能固定改为单选：再次点击已选技能取消固定，点击其他技能直接替换。
        setSessionPinnedSkillIds((current) => (current.includes(clean) ? [] : [clean]));
    };

    const removePinnedSkill = (skillId: string) => {
        const clean = skillId.trim();
        if (!clean) return;
        setSessionPinnedSkillIds((current) => current.filter((id) => id !== clean));
    };

    return {
        commitSessions,
        updateSession,
        renameSession,
        appendMessage,
        updateMessage,
        updateSessionAndMessage,
        startChatSession,
        togglePinnedSkill,
        removePinnedSkill,
    };
}

export type CanvasAssistantSessionActions = ReturnType<typeof useCanvasAssistantSessionActions>;
