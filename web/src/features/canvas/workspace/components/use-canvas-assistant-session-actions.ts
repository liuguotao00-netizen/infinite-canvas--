import { useEffect, type MutableRefObject, type PointerEvent as ReactPointerEvent } from "react";

import { displayPromptSummary } from "@/features/canvas/lib/canvas-mention-display";
import { flushCanvasStorePersistence } from "@/features/canvas";
import { MAX_CANVAS_AGENT_SKILLS } from "@/shared/constant/canvas";
import {
    type CanvasAgentSkillSelection,
    type CanvasAssistantMessage,
    type CanvasAssistantSession,
} from "@/shared/types/canvas";

import type { AssistantPanelMode, AssistantPanelStore } from "../agent/assistant-panel-store";
import { persistSessionRename, projectSessionForStorage } from "../agent/canvas-agent-session";
import { createSession } from "./canvas-assistant-helpers";

const PANEL_MOTION_MS = 500;

type CanvasAssistantSessionActionsInput = {
    panelStore: AssistantPanelStore;
    appMessage: { warning: (content: string) => void };
    mode: AssistantPanelMode;
    activeSession: CanvasAssistantSession | null;
    sessionsRef: MutableRefObject<CanvasAssistantSession[]>;
    activeSessionIdRef: MutableRefObject<string | null>;
    selectedNodeKey: string;
    onSessionsChange: (sessions: CanvasAssistantSession[], activeSessionId: string | null) => void;
    onWidthChange: (width: number) => void;
    onCollapseStart: () => void;
    onCollapse: () => void;
};

/** 会话列表、消息更新与面板尺寸/折叠等基础操作（窄端口，直接协作局部 panelStore）。 */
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
        onWidthChange,
        onCollapseStart,
        onCollapse,
    } = input;

    useEffect(() => {
        panelStore.getState().setRemovedReferenceIds(new Set());
    }, [panelStore, selectedNodeKey]);

    const commitSessions = (nextSessions: CanvasAssistantSession[], nextActiveSessionId = activeSessionIdRef.current) => {
        const projected = nextSessions.map(projectSessionForStorage);
        sessionsRef.current = projected;
        activeSessionIdRef.current = nextActiveSessionId;
        const selected = projected.find((session) => session.id === nextActiveSessionId);
        if (selected) panelStore.getState().rememberSessionId(selected.provider, selected.id);
        onSessionsChange(projected, nextActiveSessionId);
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

    const startChatSession = () => {
        panelStore.getState().setSelectedSkills([]);
        if (activeSession && activeSession.messages.length === 0) {
            commitSessions(sessionsRef.current, activeSession.id);
            return;
        }
        const session = createSession(mode);
        commitSessions([session, ...sessionsRef.current], session.id);
    };

    const selectComposerSkill = (skill: CanvasAgentSkillSelection) => {
        const selectedSkills = panelStore.getState().selectedSkills;
        const existingIndex = selectedSkills.findIndex((selected) => selected.id === skill.id && selected.source === skill.source);
        if (existingIndex >= 0) {
            panelStore.getState().setSelectedSkills(selectedSkills.map((selected, index) => (index === existingIndex ? skill : selected)));
            return;
        }
        if (selectedSkills.length >= MAX_CANVAS_AGENT_SKILLS) {
            appMessage.warning(`最多选择 ${MAX_CANVAS_AGENT_SKILLS} 个 Skill`);
            return;
        }
        panelStore.getState().setSelectedSkills([...selectedSkills, skill]);
    };

    const removeComposerSkill = (id: string, source: CanvasAgentSkillSelection["source"]) => {
        panelStore.getState().setSelectedSkills((current) => current.filter((skill) => skill.id !== id || skill.source !== source));
    };

    const startResize = (event: ReactPointerEvent<HTMLButtonElement>) => {
        event.preventDefault();
        event.stopPropagation();
        const target = event.currentTarget;
        const pointerId = event.pointerId;
        target.setPointerCapture(pointerId);
        const move = (moveEvent: PointerEvent) => {
            if (moveEvent.pointerId !== pointerId) return;
            onWidthChange(Math.min(760, Math.max(320, window.innerWidth - moveEvent.clientX)));
        };
        const stop = (upEvent: PointerEvent) => {
            if (upEvent.pointerId !== pointerId) return;
            panelStore.getState().setResizing(false);
            document.body.style.cursor = "";
            document.body.style.userSelect = "";
            target.removeEventListener("pointermove", move);
            target.removeEventListener("pointerup", stop);
            target.removeEventListener("pointercancel", stop);
            try {
                target.releasePointerCapture(pointerId);
            } catch {
                /* already released */
            }
        };
        panelStore.getState().setResizing(true);
        document.body.style.cursor = "col-resize";
        document.body.style.userSelect = "none";
        target.addEventListener("pointermove", move);
        target.addEventListener("pointerup", stop);
        target.addEventListener("pointercancel", stop);
    };

    const collapse = () => {
        panelStore.getState().setClosing(true);
        onCollapseStart();
        window.setTimeout(onCollapse, PANEL_MOTION_MS);
    };

    return {
        commitSessions,
        updateSession,
        renameSession,
        appendMessage,
        updateMessage,
        startChatSession,
        selectComposerSkill,
        removeComposerSkill,
        startResize,
        collapse,
    };
}

export type CanvasAssistantSessionActions = ReturnType<typeof useCanvasAssistantSessionActions>;
