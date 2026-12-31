import { createStore, type StoreApi } from "zustand/vanilla";

import type { CanvasAssistantMessage } from "@/shared/types/canvas";
import type { SessionCleanupFailure } from "../core/canvas-agent-session";

export type AssistantPanelView = "chat" | "history";

/** 纯内存流式叠加补丁：仅驻留局部 panelStore 驱动打字机/思考流渲染，绝不写回全局 CanvasStore，避免整张画布重渲染与 IDB/云同步风暴。 */
export type EphemeralMessageOverlay = {
    messageId: string;
    runId?: string;
    patch: Partial<CanvasAssistantMessage>;
};

type AssistantPanelStoreState = {
    view: AssistantPanelView;
    prompt: string;
    composerReferenceIds: string[];
    removedReferenceIds: ReadonlySet<string>;
    lastSessionId: string | null;
    runningSessionIds: ReadonlySet<string>;
    checkedChatIds: string[];
    deleteChatIds: string[];
    deleteFailures: SessionCleanupFailure[];
    deletingChats: boolean;
    settingsOpen: boolean;
    closing: boolean;
    resizing: boolean;
    /** 按 sessionId 隔离的纯内存流式消息叠加层（仅聊天线程消费，不触发画布文档更新）。 */
    ephemeralOverlays: Record<string, EphemeralMessageOverlay>;

    setView: (view: AssistantPanelView) => void;
    setPrompt: (prompt: string) => void;
    setComposerReferenceIds: (ids: string[]) => void;
    setRemovedReferenceIds: (
        updater: ReadonlySet<string> | ((current: ReadonlySet<string>) => ReadonlySet<string>),
    ) => void;
    rememberSessionId: (sessionId: string) => void;
    isSessionRunning: (sessionId: string | null | undefined) => boolean;
    markSessionRunning: (sessionId: string, running: boolean) => void;
    resetRunningSessions: () => void;
    setEphemeralOverlay: (sessionId: string, overlay: EphemeralMessageOverlay) => void;
    clearEphemeralOverlay: (sessionId: string) => void;
    clearAllEphemeralOverlays: () => void;
    setCheckedChatIds: (updater: string[] | ((current: string[]) => string[])) => void;
    setDeleteChatIds: (updater: string[] | ((current: string[]) => string[])) => void;
    setDeleteFailures: (
        updater: SessionCleanupFailure[] | ((current: SessionCleanupFailure[]) => SessionCleanupFailure[]),
    ) => void;
    setDeletingChats: (deleting: boolean) => void;
    setSettingsOpen: (open: boolean) => void;
    setClosing: (closing: boolean) => void;
    setResizing: (resizing: boolean) => void;
    pruneVisibleSessions: (visibleSessionIds: ReadonlySet<string>) => void;
};

export type AssistantPanelStore = StoreApi<AssistantPanelStoreState>;

/** 创建按面板/画布实例隔离的局部 Zustand Store，避免跨画布或跨测试全局污染。 */
export function createAssistantPanelStore(): AssistantPanelStore {
    return createStore<AssistantPanelStoreState>()((set, get) => ({
        view: "chat",
        prompt: "",
        composerReferenceIds: [],
        removedReferenceIds: new Set<string>(),
        lastSessionId: null,
        runningSessionIds: new Set<string>(),
        checkedChatIds: [],
        deleteChatIds: [],
        deleteFailures: [],
        deletingChats: false,
        settingsOpen: false,
        closing: false,
        resizing: false,
        ephemeralOverlays: {},

        setView: (view) => set({ view }),
        setPrompt: (prompt) => set({ prompt }),
        setComposerReferenceIds: (composerReferenceIds) => set({ composerReferenceIds }),
        setRemovedReferenceIds: (updater) =>
            set((state) => ({
                removedReferenceIds: typeof updater === "function" ? updater(state.removedReferenceIds) : updater,
            })),
        rememberSessionId: (sessionId) => {
            if (!sessionId || get().lastSessionId === sessionId) return;
            set({ lastSessionId: sessionId });
        },
        isSessionRunning: (sessionId) => Boolean(sessionId && get().runningSessionIds.has(sessionId)),
        markSessionRunning: (sessionId, running) => {
            if (!sessionId) return;
            const current = get().runningSessionIds;
            if (current.has(sessionId) === running) return;
            const next = new Set(current);
            if (running) next.add(sessionId);
            else next.delete(sessionId);
            set({ runningSessionIds: next });
        },
        resetRunningSessions: () => {
            const state = get();
            if (state.runningSessionIds.size > 0 || Object.keys(state.ephemeralOverlays).length > 0) {
                set({ runningSessionIds: new Set<string>(), ephemeralOverlays: {} });
            }
        },
        setEphemeralOverlay: (sessionId, overlay) => {
            if (!sessionId) return;
            set((state) => ({
                ephemeralOverlays: { ...state.ephemeralOverlays, [sessionId]: overlay },
            }));
        },
        clearEphemeralOverlay: (sessionId) => {
            if (!sessionId || !(sessionId in get().ephemeralOverlays)) return;
            set((state) => {
                if (!(sessionId in state.ephemeralOverlays)) return state;
                const next = { ...state.ephemeralOverlays };
                delete next[sessionId];
                return { ephemeralOverlays: next };
            });
        },
        clearAllEphemeralOverlays: () => {
            if (Object.keys(get().ephemeralOverlays).length === 0) return;
            set({ ephemeralOverlays: {} });
        },
        setCheckedChatIds: (updater) =>
            set((state) => ({
                checkedChatIds: typeof updater === "function" ? updater(state.checkedChatIds) : updater,
            })),
        setDeleteChatIds: (updater) =>
            set((state) => ({
                deleteChatIds: typeof updater === "function" ? updater(state.deleteChatIds) : updater,
            })),
        setDeleteFailures: (updater) =>
            set((state) => ({
                deleteFailures: typeof updater === "function" ? updater(state.deleteFailures) : updater,
            })),
        setDeletingChats: (deletingChats) => set({ deletingChats }),
        setSettingsOpen: (settingsOpen) => set({ settingsOpen }),
        setClosing: (closing) => set({ closing }),
        setResizing: (resizing) => set({ resizing }),
        pruneVisibleSessions: (visibleIds) => {
            const state = get();
            const nextChecked = state.checkedChatIds.filter((id) => visibleIds.has(id));
            const nextDelete = state.deleteChatIds.filter((id) => visibleIds.has(id));
            const nextFailures = state.deleteFailures.filter((failure) => visibleIds.has(failure.sessionId));
            const overlayKeys = Object.keys(state.ephemeralOverlays);
            const hasStaleOverlay = overlayKeys.some((id) => !visibleIds.has(id));
            if (
                nextChecked.length === state.checkedChatIds.length &&
                nextDelete.length === state.deleteChatIds.length &&
                nextFailures.length === state.deleteFailures.length &&
                !hasStaleOverlay
            ) {
                return;
            }
            const nextOverlays = hasStaleOverlay
                ? Object.fromEntries(overlayKeys.filter((id) => visibleIds.has(id)).map((id) => [id, state.ephemeralOverlays[id]!]))
                : state.ephemeralOverlays;
            set({
                checkedChatIds: nextChecked,
                deleteChatIds: nextDelete,
                deleteFailures: nextFailures,
                ...(hasStaleOverlay ? { ephemeralOverlays: nextOverlays } : {}),
            });
        },
    }));
}
