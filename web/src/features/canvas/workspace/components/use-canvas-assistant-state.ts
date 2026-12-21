"use client";

import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import { App } from "antd";

import { canvasThemes } from "@/shared/lib/canvas-theme";

import { useAssetStore } from "@/features/asset-state";

import { useConfigStore, useEffectiveConfig } from "@/shared/stores/use-config-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";

import { type CanvasAgentSkillSelection, type CanvasAssistantSession } from "@/shared/types/canvas";

import { buildAllCanvasResourceReferences } from "../utils/canvas-resource-references";

import type { CanvasAssistantPanelProps, CodexConfirmation, PendingDeleteConfirmation } from "./canvas-assistant-types";
import { createSession, nodeToReference } from "./canvas-assistant-helpers";

/**
 * 画布助手面板状态 Hook：集中管理会话/草稿/引用/弹层等本地状态与派生值，
 * 供会话操作 Hook、Agent 执行 Hook 与主面板共享同一份状态视图。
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
    const abortRef = useRef<AbortController | null>(null);
    const consumedInitialRequestRef = useRef<typeof initialRequest>(null);
    const pendingDeleteRef = useRef<PendingDeleteConfirmation | null>(null);
    const messageListRef = useRef<HTMLDivElement>(null);
    const followMessagesRef = useRef(true);
    const consumedReferenceNodeClickVersionRef = useRef(0);
    const [view, setView] = useState<"chat" | "history" | "connect">("chat");
    const [prompt, setPrompt] = useState("");
    const [isRunning, setIsRunning] = useState(false);
    const [replyPreview, setReplyPreview] = useState<{ id: string; text: string } | null>(null);
    const [checkedChatIds, setCheckedChatIds] = useState<string[]>([]);
    const [deleteChatIds, setDeleteChatIds] = useState<string[]>([]);
    const [settingsOpen, setSettingsOpen] = useState(false);
    const [closing, setClosing] = useState(false);
    const [resizing, setResizing] = useState(false);
    const [composerReferenceIds, setComposerReferenceIds] = useState<string[]>([]);
    const [selectedSkills, setSelectedSkills] = useState<CanvasAgentSkillSelection[]>([]);
    const [removedReferenceIds, setRemovedReferenceIds] = useState<Set<string>>(new Set());
    const [pendingDelete, setPendingDelete] = useState<PendingDeleteConfirmation | null>(null);
    const [codexConfirmations, setCodexConfirmations] = useState<CodexConfirmation[]>([]);
    const [initialSession] = useState(() => createSession(mode));
    const lastSessionIds = useRef<Partial<Record<"api" | "codex", string>>>({});
    const drafts = useRef<Partial<Record<"api" | "codex", { prompt: string; references: string[]; skills: CanvasAgentSkillSelection[] }>>>({});
    const safeSessions = sessions.length ? sessions : [initialSession];
    const visibleSessions = safeSessions.filter((session) => (session.provider || "api") === mode);
    const rememberedId = lastSessionIds.current[mode] || activeSessionId;
    const resolvedActiveSessionId = visibleSessions.find((session) => session.id === rememberedId)?.id || visibleSessions[0]?.id || null;
    const sessionsRef = useRef<CanvasAssistantSession[]>(safeSessions);
    const activeSessionIdRef = useRef<string | null>(resolvedActiveSessionId);

    useEffect(() => {
        sessionsRef.current = safeSessions;
        activeSessionIdRef.current = resolvedActiveSessionId;
    }, [resolvedActiveSessionId, sessions]);

    useEffect(
        () => () => {
            abortRef.current?.abort();
            pendingDeleteRef.current?.resolve(false);
            pendingDeleteRef.current = null;
        },
        [canvasId],
    );

    const activeSession = visibleSessions.find((session) => session.id === resolvedActiveSessionId) || visibleSessions[0] || null;
    const historySessions = visibleSessions.filter((session) => session.messages.length > 0);
    const messages = activeSession?.messages || [];
    const displayedMessages = replyPreview ? messages.map((message) => (message.id === replyPreview.id ? { ...message, text: replyPreview.text } : message)) : messages;
    const hasMessages = messages.length > 0;
    const selectedNodeKey = useMemo(() => Array.from(selectedNodeIds).sort().join(","), [selectedNodeIds]);

    const resourceReferences = useMemo(() => buildAllCanvasResourceReferences(nodes), [nodes]);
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
    const pendingReferences = useMemo(() => {
        const pendingClickNodeId = referenceNodeClick.version > consumedReferenceNodeClickVersionRef.current ? referenceNodeClick.nodeId : null;
        return resourceReferences.filter((reference) => selectedNodeIds.has(reference.nodeId) && ((!composerReferenceIds.includes(reference.nodeId) && !removedReferenceIds.has(reference.nodeId)) || reference.nodeId === pendingClickNodeId));
    }, [composerReferenceIds, referenceNodeClick, removedReferenceIds, resourceReferences, selectedNodeIds]);
    const iconButtonStyle = { color: theme.node.muted };

    return {
        ...props,
        colorTheme,
        theme,
        effectiveConfig,
        isAiConfigReady,
        cleanupImages,
        appMessage,
        mode,
        abortRef,
        consumedInitialRequestRef,
        pendingDeleteRef,
        messageListRef,
        followMessagesRef,
        consumedReferenceNodeClickVersionRef,
        view,
        setView,
        prompt,
        setPrompt,
        isRunning,
        setIsRunning,
        replyPreview,
        setReplyPreview,
        checkedChatIds,
        setCheckedChatIds,
        deleteChatIds,
        setDeleteChatIds,
        settingsOpen,
        setSettingsOpen,
        closing,
        setClosing,
        resizing,
        setResizing,
        composerReferenceIds,
        setComposerReferenceIds,
        selectedSkills,
        setSelectedSkills,
        removedReferenceIds,
        setRemovedReferenceIds,
        pendingDelete,
        setPendingDelete,
        codexConfirmations,
        setCodexConfirmations,
        initialSession,
        lastSessionIds,
        drafts,
        safeSessions,
        visibleSessions,
        rememberedId,
        resolvedActiveSessionId,
        sessionsRef,
        activeSessionIdRef,
        activeSession,
        historySessions,
        messages,
        displayedMessages,
        hasMessages,
        selectedNodeKey,
        resourceReferences,
        resourceReferenceById,
        nodeById,
        videoNodesRef,
        resolveReferences,
        composerReferences,
        pendingReferences,
        iconButtonStyle,
    };
}

export type CanvasAssistantState = ReturnType<typeof useCanvasAssistantState>;
