import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useStore } from "zustand";
import { App } from "antd";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useAssetStore } from "@/features/asset-state";
import { useConfigStore, useEffectiveConfig } from "@/shared/stores/use-config-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasAssistantSession } from "@/shared/types/canvas";

import { reuseCanvasReferenceList } from "@/features/canvas/lib/canvas-render-memo";
import { buildAllCanvasResourceReferences, type CanvasResourceReference } from "../utils/canvas-resource-references";
import { createAssistantPanelStore, type AssistantPanelStore } from "../agent/hooks/assistant-panel-store";
import { normalizeAssistantSessions } from "../agent/core/canvas-agent-session";
import { createSession, nodeToReference } from "./canvas-assistant-helpers";
import type { CanvasAssistantPanelProps } from "./canvas-assistant-types";

/**
 * 画布助手面板状态 Hook：
 * - 创建局部 Zustand `panelStore` 托管草稿/模式/视图/运行态/纯数据 Codex 确认队列；
 * - 派生当前画布的会话、引用、节点索引与主题视图。
 */
export function useCanvasAssistantState(props: CanvasAssistantPanelProps) {
    const { canvasId, nodes, selectedNodeIds, referenceNodeClick, sessions, activeSessionId, agentConfig, initialRequest } = props;
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const effectiveConfig = useEffectiveConfig();
    const isAiConfigReady = useConfigStore((state) => state.isAiConfigReady);
    const cleanupImages = useAssetStore((state) => state.cleanupImages);
    const { message: appMessage } = App.useApp();
    const mode = agentConfig.mode || "api";

    const [panelStore] = useState<AssistantPanelStore>(() => createAssistantPanelStore(mode));

    useEffect(() => {
        panelStore.getState().syncMode(mode);
    }, [mode, panelStore]);

    const view = useStore(panelStore, (s) => s.view);
    const prompt = useStore(panelStore, (s) => s.prompt);
    const composerReferenceIds = useStore(panelStore, (s) => s.composerReferenceIds);
    const removedReferenceIds = useStore(panelStore, (s) => s.removedReferenceIds);
    const lastSessionIds = useStore(panelStore, (s) => s.lastSessionIds);
    const runningSessionIds = useStore(panelStore, (s) => s.runningSessionIds);
    const checkedChatIds = useStore(panelStore, (s) => s.checkedChatIds);
    const deleteChatIds = useStore(panelStore, (s) => s.deleteChatIds);
    const deleteFailures = useStore(panelStore, (s) => s.deleteFailures);
    const deletingChats = useStore(panelStore, (s) => s.deletingChats);
    const settingsOpen = useStore(panelStore, (s) => s.settingsOpen);
    const closing = useStore(panelStore, (s) => s.closing);
    const resizing = useStore(panelStore, (s) => s.resizing);
    const codexConfirmations = useStore(panelStore, (s) => s.codexConfirmations);

    const sessionAbortsRef = useRef(new Map<string, AbortController>());
    const consumedInitialRequestRef = useRef<typeof initialRequest>(null);
    const consumedReferenceNodeClickVersionRef = useRef(0);
    const [initialSession] = useState(() => createSession(mode));

    const normalizedSessions = useMemo(() => normalizeAssistantSessions(sessions), [sessions]);
    const safeSessions = useMemo(
        () => (normalizedSessions.length ? normalizedSessions : [initialSession]),
        [initialSession, normalizedSessions],
    );
    const visibleSessions = useMemo(
        () => safeSessions.filter((session) => session.provider === mode),
        [mode, safeSessions],
    );
    const activeInMode = visibleSessions.find((session) => session.id === activeSessionId)?.id;
    const rememberedInMode = visibleSessions.find((session) => session.id === lastSessionIds[mode])?.id;
    const resolvedActiveSessionId = activeInMode || rememberedInMode || visibleSessions[0]?.id || null;
    const sessionsRef = useRef<CanvasAssistantSession[]>(safeSessions);
    const activeSessionIdRef = useRef<string | null>(resolvedActiveSessionId);

    useLayoutEffect(() => {
        sessionsRef.current = safeSessions;
        activeSessionIdRef.current = resolvedActiveSessionId;
    }, [resolvedActiveSessionId, safeSessions]);

    const isSessionRunning = useCallback(
        (sessionId: string | null | undefined) => panelStore.getState().isSessionRunning(sessionId),
        [panelStore],
    );
    const markSessionRunning = useCallback(
        (sessionId: string, running: boolean) => panelStore.getState().markSessionRunning(sessionId, running),
        [panelStore],
    );
    const setSessionAbort = useCallback((sessionId: string, controller: AbortController | null) => {
        if (!sessionId) return;
        if (controller) sessionAbortsRef.current.set(sessionId, controller);
        else sessionAbortsRef.current.delete(sessionId);
    }, []);
    const abortSession = useCallback((sessionId: string) => {
        const controller = sessionAbortsRef.current.get(sessionId);
        if (!controller) return;
        sessionAbortsRef.current.delete(sessionId);
        controller.abort();
    }, []);

    useEffect(
        () => () => {
            for (const controller of sessionAbortsRef.current.values()) controller.abort();
            sessionAbortsRef.current.clear();
            panelStore.getState().resetRunningSessions();
            panelStore.getState().clearCodexConfirmations();
        },
        [canvasId, panelStore],
    );

    const visibleSessionKey = visibleSessions.map((session) => session.id).join("|");
    useEffect(() => {
        const visibleIds = new Set(visibleSessionKey ? visibleSessionKey.split("|") : []);
        panelStore.getState().pruneVisibleSessions(visibleIds);
    }, [panelStore, visibleSessionKey]);

    const activeSession = visibleSessions.find((session) => session.id === resolvedActiveSessionId) || visibleSessions[0] || null;
    const pinnedSkillIds = useMemo(() => activeSession?.pinnedSkillIds || [], [activeSession?.pinnedSkillIds]);
    const isRunning = Boolean(activeSession && runningSessionIds.has(activeSession.id));
    const messages = activeSession?.messages || [];
    const hasMessages = messages.length > 0;
    const selectedNodeKey = useMemo(() => Array.from(selectedNodeIds).sort().join(","), [selectedNodeIds]);

    const prevResourceReferencesRef = useRef<CanvasResourceReference[] | undefined>(undefined);
    const resourceReferences = useMemo(() => {
        const stable = reuseCanvasReferenceList(prevResourceReferencesRef.current, buildAllCanvasResourceReferences(nodes));
        prevResourceReferencesRef.current = stable;
        return stable;
    }, [nodes]);
    const resourceReferenceById = useMemo(() => new Map(resourceReferences.map((reference) => [reference.nodeId, reference])), [resourceReferences]);
    const nodeById = useMemo(() => new Map(nodes.map((node) => [node.id, node])), [nodes]);
    const videoNodesRef = useRef(nodeById);
    useLayoutEffect(() => {
        videoNodesRef.current = nodeById;
    }, [nodeById]);

    const resolveReferences = useCallback(
        (ids: string[]) =>
            ids.flatMap((id) => {
                const node = nodeById.get(id);
                const resource = resourceReferenceById.get(id);
                const reference = node && resource ? nodeToReference(node, resource) : null;
                return reference ? [reference] : [];
            }),
        [nodeById, resourceReferenceById],
    );
    const composerReferences = useMemo(() => resolveReferences(composerReferenceIds), [composerReferenceIds, resolveReferences]);
    const prevPendingReferencesRef = useRef<CanvasResourceReference[] | undefined>(undefined);
    const pendingReferences = useMemo(() => {
        const pendingClickNodeId = referenceNodeClick.version > consumedReferenceNodeClickVersionRef.current ? referenceNodeClick.nodeId : null;
        const nextPending = resourceReferences.filter(
            (reference) =>
                selectedNodeIds.has(reference.nodeId)
                && ((!composerReferenceIds.includes(reference.nodeId) && !removedReferenceIds.has(reference.nodeId)) || reference.nodeId === pendingClickNodeId),
        );
        const stable = reuseCanvasReferenceList(prevPendingReferencesRef.current, nextPending);
        prevPendingReferencesRef.current = stable;
        return stable;
    }, [composerReferenceIds, referenceNodeClick, removedReferenceIds, resourceReferences, selectedNodeIds]);

    const iconButtonStyle = useMemo(() => ({ color: theme.node.muted }), [theme.node.muted]);

    const storeActions = panelStore.getState();

    return {
        panelStore,
        canvasId,
        nodes,
        selectedNodeIds,
        referenceNodeClick,
        agentConfig,
        width: props.width,
        onWidthChange: props.onWidthChange,
        onFocusNode: props.onFocusNode,
        onFocusNodes: props.onFocusNodes,
        onSessionsChange: props.onSessionsChange,
        onAgentConfigChange: props.onAgentConfigChange,
        onPasteImage: props.onPasteImage,
        onOpenUpload: props.onOpenUpload,
        onOpenAssets: props.onOpenAssets,
        getAgentContext: props.getAgentContext,
        onCollapseStart: props.onCollapseStart,
        onCollapse: props.onCollapse,
        initialRequest,
        onInitialRequestConsumed: props.onInitialRequestConsumed,

        colorTheme,
        theme,
        effectiveConfig,
        isAiConfigReady,
        cleanupImages,
        appMessage,
        mode,
        sessionAbortsRef,
        runningSessionIds,
        isSessionRunning,
        markSessionRunning,
        setSessionAbort,
        abortSession,
        consumedInitialRequestRef,
        consumedReferenceNodeClickVersionRef,

        view,
        setView: storeActions.setView,
        isDraftProject: Boolean(props.isDraftProject),
        prompt,
        setPrompt: storeActions.setPrompt,
        isRunning,
        checkedChatIds,
        setCheckedChatIds: storeActions.setCheckedChatIds,
        deleteChatIds,
        setDeleteChatIds: storeActions.setDeleteChatIds,
        deleteFailures,
        setDeleteFailures: storeActions.setDeleteFailures,
        deletingChats,
        setDeletingChats: storeActions.setDeletingChats,
        settingsOpen,
        setSettingsOpen: storeActions.setSettingsOpen,
        closing,
        setClosing: storeActions.setClosing,
        resizing,
        setResizing: storeActions.setResizing,
        composerReferenceIds,
        setComposerReferenceIds: storeActions.setComposerReferenceIds,
        pinnedSkillIds,
        removedReferenceIds,
        setRemovedReferenceIds: storeActions.setRemovedReferenceIds,
        codexConfirmations,

        safeSessions,
        visibleSessions,
        resolvedActiveSessionId,
        sessionsRef,
        activeSessionIdRef,
        activeSession,
        messages,
        displayedMessages: messages,
        hasMessages,
        selectedNodeKey,
        resourceReferences,
        nodeById,
        videoNodesRef,
        resolveReferences,
        composerReferences,
        pendingReferences,
        iconButtonStyle,
    };
}

export type CanvasAssistantState = ReturnType<typeof useCanvasAssistantState>;
