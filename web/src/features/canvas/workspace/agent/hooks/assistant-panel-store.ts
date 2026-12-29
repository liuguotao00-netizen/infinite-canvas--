import { createStore, type StoreApi } from "zustand/vanilla";
import { nanoid } from "nanoid";

import type {
    CanvasAgentConfig,
    CanvasAssistantMessage,
    CanvasAssistantSession,
} from "@/shared/types/canvas";

import { isCodexCanvasAgentSession, type SessionCleanupFailure } from "../core/canvas-agent-session";

export type AssistantPanelMode = "api" | "codex";
export type AssistantPanelView = "chat" | "history" | "connect";

/** 纯内存流式叠加补丁：仅驻留局部 panelStore 驱动打字机/思考流渲染，绝不写回全局 CanvasStore，避免整张画布重渲染与 IDB/云同步风暴。 */
export type EphemeralMessageOverlay = {
    messageId: string;
    runId?: string;
    patch: Partial<CanvasAssistantMessage>;
};

export type CodexApprovalQuestion = {
    id: string;
    question: string;
    options?: Array<{ label: string; description?: string }>;
};

type CodexConfirmationDecision =
    | { accepted: false }
    | { accepted: true; answers?: Record<string, { answers: string[] }> };

/** 纯数据化的 Codex 授权/表单确认请求队列项（绝不存 ReactNode，表单 state 由对话框组件自持）。 */
export type CodexConfirmationRequest = {
    id: string;
    kind: "questions" | "approval";
    title: string;
    okText: string;
    cancelText: string;
    danger?: boolean;
    questions?: CodexApprovalQuestion[];
    params: Record<string, unknown>;
    resolve: (decision: CodexConfirmationDecision) => void;
};

type AssistantDraftSnapshot = {
    prompt: string;
    references: string[];
};

type SwitchModeInput = {
    sessions: CanvasAssistantSession[];
    activeSessionId: string | null;
    isRunning: boolean;
    commitSessions: (sessions: CanvasAssistantSession[], nextActiveSessionId: string | null) => void;
    onAgentConfigChange: (patch: Partial<CanvasAgentConfig>) => void;
};

type AssistantPanelStoreState = {
    mode: AssistantPanelMode;
    view: AssistantPanelView;
    prompt: string;
    composerReferenceIds: string[];
    removedReferenceIds: ReadonlySet<string>;
    drafts: Partial<Record<AssistantPanelMode, AssistantDraftSnapshot>>;
    lastSessionIds: Partial<Record<AssistantPanelMode, string>>;
    runningSessionIds: ReadonlySet<string>;
    checkedChatIds: string[];
    deleteChatIds: string[];
    deleteFailures: SessionCleanupFailure[];
    deletingChats: boolean;
    settingsOpen: boolean;
    closing: boolean;
    resizing: boolean;
    codexConfirmations: CodexConfirmationRequest[];
    /** 按 sessionId 隔离的纯内存流式消息叠加层（仅聊天线程消费，不触发画布文档更新）。 */
    ephemeralOverlays: Record<string, EphemeralMessageOverlay>;

    syncMode: (mode: AssistantPanelMode) => void;
    setView: (view: AssistantPanelView) => void;
    setPrompt: (prompt: string) => void;
    setComposerReferenceIds: (ids: string[]) => void;
    setRemovedReferenceIds: (
        updater: ReadonlySet<string> | ((current: ReadonlySet<string>) => ReadonlySet<string>),
    ) => void;
    rememberSessionId: (provider: AssistantPanelMode, sessionId: string) => void;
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
    /** 模式切换动作（0 依赖 codexRunner）：保存当前模式草稿/活跃会话并恢复目标模式草稿。 */
    switchMode: (input: SwitchModeInput) => void;
    enqueueCodexConfirmation: (
        request: Omit<CodexConfirmationRequest, "id" | "resolve">,
        signal: AbortSignal,
    ) => Promise<CodexConfirmationDecision>;
    clearCodexConfirmations: () => void;
};

export type AssistantPanelStore = StoreApi<AssistantPanelStoreState>;

/** 创建按面板/画布实例隔离的局部 Zustand Store，避免跨画布或跨测试全局污染。 */
export function createAssistantPanelStore(initialMode: AssistantPanelMode = "api"): AssistantPanelStore {
    return createStore<AssistantPanelStoreState>()((set, get) => ({
        mode: initialMode,
        view: "chat",
        prompt: "",
        composerReferenceIds: [],
        removedReferenceIds: new Set<string>(),
        drafts: {},
        lastSessionIds: {},
        runningSessionIds: new Set<string>(),
        checkedChatIds: [],
        deleteChatIds: [],
        deleteFailures: [],
        deletingChats: false,
        settingsOpen: false,
        closing: false,
        resizing: false,
        codexConfirmations: [],
        ephemeralOverlays: {},

        syncMode: (mode) => {
            if (get().mode !== mode) set({ mode });
        },
        setView: (view) => set({ view }),
        setPrompt: (prompt) => set({ prompt }),
        setComposerReferenceIds: (composerReferenceIds) => set({ composerReferenceIds }),
        setRemovedReferenceIds: (updater) =>
            set((state) => ({
                removedReferenceIds: typeof updater === "function" ? updater(state.removedReferenceIds) : updater,
            })),
        rememberSessionId: (provider, sessionId) => {
            if (!sessionId || get().lastSessionIds[provider] === sessionId) return;
            set((state) => ({
                lastSessionIds: { ...state.lastSessionIds, [provider]: sessionId },
            }));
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
                nextChecked.length === state.checkedChatIds.length
                && nextDelete.length === state.deleteChatIds.length
                && nextFailures.length === state.deleteFailures.length
                && !hasStaleOverlay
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
        switchMode: ({ sessions, activeSessionId, isRunning, commitSessions, onAgentConfigChange }) => {
            if (isRunning) return;
            const state = get();
            const currentMode = state.mode;
            const nextMode: AssistantPanelMode = currentMode === "api" ? "codex" : "api";
            const nextLastSessionIds = activeSessionId
                ? { ...state.lastSessionIds, [currentMode]: activeSessionId }
                : state.lastSessionIds;
            const nextDrafts: Partial<Record<AssistantPanelMode, AssistantDraftSnapshot>> = {
                ...state.drafts,
                [currentMode]: {
                    prompt: state.prompt,
                    references: state.composerReferenceIds,
                },
            };
            const targetSessions = sessions.filter(
                (session) => (isCodexCanvasAgentSession(session) ? "codex" : "api") === nextMode,
            );
            const targetActiveId =
                targetSessions.find((session) => session.id === nextLastSessionIds[nextMode])?.id
                || targetSessions[0]?.id
                || null;
            const restoredDraft = nextDrafts[nextMode];
            set({
                mode: nextMode,
                view: "chat",
                lastSessionIds: nextLastSessionIds,
                drafts: nextDrafts,
                prompt: restoredDraft?.prompt || "",
                composerReferenceIds: restoredDraft?.references || [],
                removedReferenceIds: new Set<string>(),
                checkedChatIds: [],
                deleteChatIds: [],
            });
            commitSessions(sessions, targetActiveId);
            onAgentConfigChange({ mode: nextMode });
        },
        enqueueCodexConfirmation: (request, signal) =>
            new Promise<CodexConfirmationDecision>((resolve) => {
                const id = nanoid();
                let settled = false;
                const finish = (decision: CodexConfirmationDecision) => {
                    if (settled) return;
                    settled = true;
                    signal.removeEventListener("abort", onAbort);
                    set((state) => ({
                        codexConfirmations: state.codexConfirmations.filter((item) => item.id !== id),
                    }));
                    resolve(decision);
                };
                const onAbort = () => finish({ accepted: false });
                if (signal.aborted) {
                    onAbort();
                    return;
                }
                const entry: CodexConfirmationRequest = {
                    ...request,
                    id,
                    resolve: finish,
                };
                set((state) => ({
                    codexConfirmations: [...state.codexConfirmations, entry],
                }));
                signal.addEventListener("abort", onAbort, { once: true });
            }),
        clearCodexConfirmations: () => {
            const pending = get().codexConfirmations;
            if (!pending.length) return;
            set({ codexConfirmations: [] });
            for (const item of pending) item.resolve({ accepted: false });
        },
    }));
}
