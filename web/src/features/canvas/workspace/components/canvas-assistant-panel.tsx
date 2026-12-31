import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import { useQuery } from "@tanstack/react-query";
import { motion } from "motion/react";

import { extractSelectedAnchorCardsForBrief } from "@/features/canvas/lib/canvas-anchor-cards";
import {
    readCanvasAgentCameraFollow,
    subscribeCanvasAgentCameraFollow,
} from "@/features/canvas/lib/canvas-agent-camera-follow";
import {
    buildAgentDebugExport,
    downloadAgentDebugExport,
} from "@/features/canvas/lib/canvas-agent-debug-export";
import { canvasAgentUserErrorMessage } from "@/features/canvas/lib/canvas-agent-error";
import { buildVisualQaPrompt, isInspectableImageNode, type VisualQaModeHint } from "@/features/canvas/lib/canvas-visual-qa-prompt";
import { getAgentPermission, type CanvasAgentPermissionMode } from "@/features/canvas/services/api/agent-control";
import { canvasAmbientColorMask, canvasGlassPanelSurface, CANVAS_GLASS_BACKDROP_CLASS } from "@/shared/lib/canvas-theme";
import { useKnowledgeStore } from "@/shared/stores/use-knowledge-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { CanvasNodeType } from "@/shared/types/canvas";
import { markToolEventsUndone } from "../agent/core/agent-canvas-undo";
import { CanvasSessionDeleteModal } from "../agent/ui/assistant-ui-history";
import { CanvasAssistantApiChat } from "../agent/ui/assistant-ui-thread";
import { CanvasMediaBatchBar } from "../agent/ui/canvas-media-batch-bar";
import { latestAgentMediaBatch } from "../agent/core/server-events/media-batch-progress";
import { CanvasAssistantCanvasPreview } from "./canvas-assistant-canvas-preview";
import { CanvasAssistantComposer } from "./canvas-assistant-composer";
import type { CanvasPromptChipInputActions } from "../shared/canvas-prompt-chip-input";
import { CanvasAssistantPanelHeader } from "./canvas-assistant-panel-header";
import { CanvasAssistantSettingsModal } from "./canvas-assistant-settings-modal";
import type { CanvasAssistantPanelProps } from "./canvas-assistant-types";
import { CanvasPermissionControl } from "./canvas-permission-control";
import { useAssistantPanelResize } from "./use-assistant-panel-resize";
import { useCanvasAssistantAgent } from "./use-canvas-assistant-agent";
import { useCanvasAssistantSessionActions } from "./use-canvas-assistant-session-actions";
import { useCanvasAssistantState } from "./use-canvas-assistant-state";

import "./canvas-assistant-panel.css";

const PANEL_MOTION_SECONDS = 0.5;
const NARROW_VIEWPORT_BREAKPOINT_PX = 1024;

function readIsNarrowViewport(): boolean {
    if (typeof window === "undefined") return false;
    if (typeof window.matchMedia === "function") {
        return window.matchMedia(`(max-width: ${NARROW_VIEWPORT_BREAKPOINT_PX - 1}px)`).matches;
    }
    return window.innerWidth < NARROW_VIEWPORT_BREAKPOINT_PX;
}

/**
 * 画布助手面板入口（瘦身骨架）：
 * 组合本地状态、会话操作与批量媒体进度条 `<CanvasMediaBatchBar />`。
 */
export function CanvasAssistantPanel(props: CanvasAssistantPanelProps) {
    const promptActionsRef = useRef<CanvasPromptChipInputActions | null>(null);
    const deleteConfirmingRef = useRef(false);
    const [dismissedBatchId, setDismissedBatchId] = useState<string | null>(null);
    const [isNarrowViewport, setIsNarrowViewport] = useState<boolean>(readIsNarrowViewport);
    useEffect(() => {
        if (typeof window === "undefined") return;
        const onChange = () => setIsNarrowViewport(readIsNarrowViewport());
        if (typeof window.matchMedia === "function") {
            const mediaQuery = window.matchMedia(`(max-width: ${NARROW_VIEWPORT_BREAKPOINT_PX - 1}px)`);
            onChange();
            mediaQuery.addEventListener?.("change", onChange);
            return () => mediaQuery.removeEventListener?.("change", onChange);
        }
        window.addEventListener("resize", onChange);
        return () => window.removeEventListener("resize", onChange);
    }, []);
    /** 记录本次停留当前会话期间观测到处于活跃态的批次 ID，避免切会话后历史已完成批次反复重弹。 */
    const [liveBatchState, setLiveBatchState] = useState<{ sessionId: string | null; ids: string[] }>({
        sessionId: null,
        ids: [],
    });

    const state = useCanvasAssistantState(props);
    const sessionActions = useCanvasAssistantSessionActions({
        panelStore: state.panelStore,
        appMessage: state.appMessage,
        activeSession: state.activeSession,
        sessionsRef: state.sessionsRef,
        activeSessionIdRef: state.activeSessionIdRef,
        selectedNodeKey: state.selectedNodeKey,
        onSessionsChange: state.onSessionsChange,
    });
    const {
        startResize,
        collapse,
        isExpanded,
        previewOpen,
        toggleExpanded,
        exitExpanded,
        openPreview,
        closePreview,
    } = useAssistantPanelResize({
        panelStore: state.panelStore,
        onWidthChange: state.onWidthChange,
        onCollapseStart: state.onCollapseStart,
        onCollapse: state.onCollapse,
    });

    // 全屏态按 Esc 快捷退出回到右侧停靠。
    useEffect(() => {
        if (!isExpanded) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key !== "Escape" || event.defaultPrevented) return;
            const target = event.target as HTMLElement | null;
            if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.isContentEditable)) return;
            exitExpanded();
        };
        window.addEventListener("keydown", onKeyDown);
        return () => window.removeEventListener("keydown", onKeyDown);
    }, [exitExpanded, isExpanded]);
    const agent = useCanvasAssistantAgent({
        state,
        sessionActions,
    });
    const profileUserId = useUserStore((store) => store.user?.id ?? "");
    const activeConversationId = state.activeSession?.id ?? "";
    const permissionQuery = useQuery({
        queryKey: ["canvas-permission", profileUserId || undefined, props.canvasId, activeConversationId],
        enabled: Boolean(profileUserId && activeConversationId && props.canvasId && !props.isDraftProject),
        queryFn: ({ signal }) => getAgentPermission(props.canvasId, activeConversationId, signal),
    });
    const sessionPermissionMode: CanvasAgentPermissionMode = permissionQuery.data?.mode ?? "request_approval";
    const cameraFollowEnabled = useSyncExternalStore(
        subscribeCanvasAgentCameraFollow,
        readCanvasAgentCameraFollow,
        () => true,
    );

    useEffect(() => {
        setDismissedBatchId(null);
    }, [state.resolvedActiveSessionId, state.view]);

    useEffect(() => {
        if (state.view !== "chat") return;
        const click = state.referenceNodeClick;
        if (!click.insertDirectly || click.version <= state.consumedReferenceNodeClickVersionRef.current) return;
        const ids = Array.from(new Set((click.nodeIds?.length ? click.nodeIds : click.nodeId ? [click.nodeId] : []).filter(Boolean)));
        if (!ids.length) return;
        const runInsert = () => {
            const actions = promptActionsRef.current;
            if (!actions) return false;
            state.consumedReferenceNodeClickVersionRef.current = click.version;
            state.setRemovedReferenceIds((previous) => {
                if (!ids.some((id) => previous.has(id))) return previous;
                const next = new Set(previous);
                for (const id of ids) next.delete(id);
                return next;
            });
            for (const id of ids) {
                const ref = state.resourceReferences.find((item) => item.nodeId === id);
                if (ref) actions.insertReference(ref);
            }
            actions.focus();
            return true;
        };
        if (runInsert()) return;
        const frame = window.requestAnimationFrame(() => {
            runInsert();
        });
        return () => window.cancelAnimationFrame(frame);
    }, [state.referenceNodeClick, state.resourceReferences, state.view]);

    const deleteTargetSessions = useMemo(
        () => state.visibleSessions.filter((session) => state.deleteChatIds.includes(session.id)),
        [state.deleteChatIds, state.visibleSessions],
    );
    const closeDeleteDialog = () => {
        if (state.deletingChats || deleteConfirmingRef.current) return;
        state.setDeleteChatIds([]);
        state.setDeleteFailures([]);
    };
    const confirmDeleteSessions = async () => {
        if (deleteConfirmingRef.current || state.deletingChats || !state.deleteChatIds.length) return;
        deleteConfirmingRef.current = true;
        const ids = state.deleteChatIds;
        state.setDeletingChats(true);
        state.setDeleteFailures([]);
        try {
            const result = await agent.removeSessions(ids);
            if (!result.failures.length) {
                state.setDeleteChatIds([]);
                state.setDeleteFailures([]);
                if (result.removedSessionIds.length) state.appMessage.success(`已删除 ${result.removedSessionIds.length} 个会话`);
                return;
            }
            const failedIds = Array.from(new Set(result.failures.map((failure) => failure.sessionId)));
            state.setDeleteChatIds(failedIds);
            state.setDeleteFailures(result.failures);
            state.appMessage.error(`已删除 ${result.removedSessionIds.length} 个会话，${failedIds.length} 个失败，可重试`);
        } catch (error) {
            const message = error instanceof Error && error.message ? error.message : "删除会话失败";
            state.setDeleteFailures(ids.map((id) => {
                const session = state.visibleSessions.find((item) => item.id === id);
                return { sessionId: id, provider: "api", title: session?.title || "新对话", stage: "platform_delete", targetId: id, message };
            }));
            state.appMessage.error(message);
        } finally {
            deleteConfirmingRef.current = false;
            state.setDeletingChats(false);
        }
    };

    const handleExportDiagnostics = () => {
        try {
            const overlay = state.resolvedActiveSessionId
                ? state.panelStore.getState().ephemeralOverlays[state.resolvedActiveSessionId]
                : undefined;
            const exportMessages = overlay
                ? state.displayedMessages.map((msg) => (msg.id === overlay.messageId ? { ...msg, ...overlay.patch } : msg))
                : state.displayedMessages;
            const payload = buildAgentDebugExport({
                canvasId: props.canvasId,
                isDraftProject: props.isDraftProject,
                isRunning: state.isRunning,
                cameraFollowEnabled,
                agentConfig: state.agentConfig,
                activeSession: state.activeSession,
                displayedMessages: exportMessages,
                sessions: state.visibleSessions,
                nodes: props.nodes,
                selectedNodeIds: state.selectedNodeIds,
            });
            state.appMessage.success(`已导出脱敏诊断包：${downloadAgentDebugExport(payload, props.canvasId)}`);
        } catch (error) {
            state.appMessage.error(error instanceof Error && error.message ? error.message : "导出调试诊断包失败");
        }
    };

    const { borderColor, color } = canvasGlassPanelSurface(state.colorTheme);
    const dockBackdropClass = state.colorTheme === "dark" ? "" : CANVAS_GLASS_BACKDROP_CLASS;
    const activeMediaBatch = useMemo(() => latestAgentMediaBatch(state.displayedMessages), [state.displayedMessages]);
    const liveBatchIdsForSession = liveBatchState.sessionId === state.resolvedActiveSessionId ? liveBatchState.ids : [];
    const activeBatchId = activeMediaBatch?.batchId;
    const activeBatchPhase = activeMediaBatch?.phase;

    useEffect(() => {
        if (!activeBatchId || !activeBatchPhase || activeBatchPhase === "done") return;
        setLiveBatchState((previous) => {
            if (previous.sessionId === state.resolvedActiveSessionId && previous.ids.includes(activeBatchId)) {
                return previous;
            }
            const base = previous.sessionId === state.resolvedActiveSessionId ? previous.ids : [];
            return { sessionId: state.resolvedActiveSessionId, ids: [...base, activeBatchId] };
        });
    }, [activeBatchId, activeBatchPhase, state.resolvedActiveSessionId]);

    const shouldShowMediaBatch = Boolean(
        activeMediaBatch
        && activeMediaBatch.batchId !== dismissedBatchId
        && (activeMediaBatch.phase !== "done" || liveBatchIdsForSession.includes(activeMediaBatch.batchId)),
    );
    const visibleMediaBatch = shouldShowMediaBatch ? activeMediaBatch : undefined;

    const selectedAnchorCards = useMemo(
        () => extractSelectedAnchorCardsForBrief(props.nodes, state.selectedNodeIds),
        [props.nodes, state.selectedNodeIds],
    );
    const selectedImageReferences = useMemo(
        () => state.resourceReferences.filter((reference) => {
            if (reference.kind !== "image") return false;
            if (!state.selectedNodeIds.has(reference.nodeId)) return false;
            const sourceNode = state.nodeById.get(reference.nodeId);
            return sourceNode?.type !== CanvasNodeType.Product && sourceNode?.type !== CanvasNodeType.Character;
        }),
        [state.nodeById, state.resourceReferences, state.selectedNodeIds],
    );
    const selectedInspectableNodeIds = useMemo(() => {
        const fromSelection = props.nodes
            .filter((node) => state.selectedNodeIds.has(node.id) && isInspectableImageNode(node))
            .map((node) => node.id);
        if (fromSelection.length) return fromSelection;
        return state.composerReferences
            .filter((ref) => isInspectableImageNode(state.nodeById.get(ref.id)))
            .map((ref) => ref.id);
    }, [props.nodes, state.composerReferences, state.nodeById, state.selectedNodeIds]);
    const handleVisualQa = (targetNodeIds: string[]) => {
        if (!targetNodeIds.length || state.isRunning) return;
        const pref = useKnowledgeStore.getState().getMountPref(props.canvasId);
        const activePresets = pref.autoSystem ? pref.presets : [];
        const hasEcommerce = activePresets.includes("ecommerce_main") || activePresets.includes("ecommerce_detail");
        const modeHint: VisualQaModeHint = hasEcommerce
            ? "ecommerce"
            : activePresets.includes("short_drama")
                ? "short_drama"
                : "auto";
        const qa = buildVisualQaPrompt({
            targetNodeIds,
            nodes: props.nodes,
            connections: props.connections,
            modeHint,
        });
        void agent.sendMessage(qa.prompt, state.resolveReferences(qa.referenceNodeIds), undefined, true);
    };

    const composerView = state.view === "chat" ? (
        <>
            {visibleMediaBatch ? (
                <CanvasMediaBatchBar
                    batch={visibleMediaBatch}
                    onFocusNode={state.onFocusNode}
                    onDismiss={() => setDismissedBatchId(visibleMediaBatch.batchId)}
                    actionsDisabled={state.isRunning}
                    onContinueBatch={() => {
                        void agent.sendMessage("继续生成剩余批次", [], undefined, true);
                    }}
                    onCancelBatch={() => {
                        void agent.sendMessage("取消未提交批次", [], undefined, true);
                    }}
                    onVisualQa={handleVisualQa}
                />
            ) : null}
            <CanvasAssistantComposer
                projectId={props.canvasId}
                externalPromptActionsRef={promptActionsRef}
                prompt={state.prompt}
                isRunning={state.isRunning}
                apiContextUsage={state.activeSession?.contextUsage}
                sessionThinkingLevel={state.activeSession?.thinkingLevel}
                references={state.composerReferences}
                availableReferences={state.resourceReferences}
                pendingReferences={state.pendingReferences}
                selectedImageReferences={selectedImageReferences}
                selectedProductCards={selectedAnchorCards.productCards}
                selectedCharacterCards={selectedAnchorCards.characterCards}
                permissionMode={sessionPermissionMode}
                inspectableImageNodeIds={selectedInspectableNodeIds}
                pinnedSkillIds={state.pinnedSkillIds}
                agentConfig={state.agentConfig}
                onAgentConfigChange={state.onAgentConfigChange}
                onPromptChange={state.setPrompt}
                onTogglePinnedSkill={sessionActions.togglePinnedSkill}
                onRemovePinnedSkill={sessionActions.removePinnedSkill}
                onReferenceIdsChange={(ids) => {
                    state.consumedReferenceNodeClickVersionRef.current = state.referenceNodeClick.version;
                    const removedSelectedIds = state.composerReferenceIds.filter((id) => state.selectedNodeIds.has(id) && !ids.includes(id));
                    if (removedSelectedIds.length) state.setRemovedReferenceIds((previous) => new Set([...previous, ...removedSelectedIds]));
                    state.setComposerReferenceIds(ids);
                }}
                onPendingReferenceRemove={(nodeId) => state.setRemovedReferenceIds((previous) => new Set([...previous, nodeId]))}
                onSubmit={agent.submit}
                onSubmitQuickPrompt={(quickPrompt, refIds) => {
                    void agent.sendMessage(quickPrompt, state.resolveReferences(refIds), undefined, true);
                }}
                onTriggerVisualQa={handleVisualQa}
                onStop={() => void agent.stopAgent()}
                onOpenUpload={state.onOpenUpload}
                onOpenAssets={state.onOpenAssets}
                onPasteImage={state.onPasteImage}
                permissionControl={state.activeSession ? <CanvasPermissionControl key={`permission-${profileUserId}:${props.canvasId}:${state.activeSession.id}`} projectId={props.canvasId} conversationId={state.activeSession.id} isDraftProject={props.isDraftProject} /> : null}
                bridgeControl={props.bridgeControl}
                assistantUi={true}
            />
        </>
    ) : null;

    const handleFocusNodeWithExit = (nodeId: string) => {
        if (isExpanded) exitExpanded();
        state.onFocusNode(nodeId);
    };
    const handleFocusNodesWithExit = (nodeIds: string[]) => {
        if (isExpanded) exitExpanded();
        state.onFocusNodes?.(nodeIds);
    };

    const panelInner = (
        <>
            {!isExpanded ? (
                <button type="button" className="canvas-agent-panel-resizer" onPointerDown={startResize} aria-label="调整右侧面板宽度" />
            ) : null}
            <CanvasAssistantPanelHeader
                colorTheme={state.colorTheme}
                view={state.view}
                activeSession={state.activeSession}
                resolvedActiveSessionId={state.resolvedActiveSessionId}
                hasMessages={state.hasMessages}
                isExpanded={isExpanded}
                previewOpen={previewOpen}
                iconButtonStyle={state.iconButtonStyle}
                onToggleExpanded={toggleExpanded}
                onOpenPreview={openPreview}
                onRenameSession={sessionActions.renameSession}
                onToggleHistory={() => state.setView(state.view === "history" ? "chat" : "history")}
                onNewChat={() => { sessionActions.startChatSession(); state.setView("chat"); }}
                onOpenSettings={() => state.setSettingsOpen(true)}
                onCollapse={collapse}
                onRenameError={(msg) => state.appMessage.error(msg)}
            />

            <div className={isExpanded ? "mx-auto flex min-h-0 w-full max-w-[780px] flex-1 flex-col" : "flex min-h-0 flex-1 flex-col"}>
                {state.activeSession ? (
                    <CanvasAssistantApiChat
                        runtime="api"
                        view={state.view === "history" ? "history" : "chat"}
                        projectId={props.canvasId}
                        conversationId={state.activeSession.id}
                        isDraftProject={props.isDraftProject}
                        panelStore={state.panelStore}
                        messages={state.displayedMessages}
                        isRunning={state.isRunning}
                        selectedNodeIds={state.selectedNodeIds}
                        sessions={state.visibleSessions}
                        activeSessionId={state.resolvedActiveSessionId}
                        onFocusNode={handleFocusNodeWithExit}
                        onFocusNodes={handleFocusNodesWithExit}
                        onSubmitPrompt={agent.submitSuggestion}
                        onReloadMessage={async (parentId, sourceId) => {
                            try {
                                await agent.reloadMessage(parentId, sourceId);
                            } catch (error) {
                                state.appMessage.error(canvasAgentUserErrorMessage(error, "重新生成失败"));
                                throw error;
                            }
                        }}
                        onSwitchSession={(sessionId) => { sessionActions.commitSessions(state.sessionsRef.current, sessionId); state.setView("chat"); }}
                        onNewSession={() => { sessionActions.startChatSession(); state.setView("chat"); }}
                        onRenameSession={sessionActions.renameSession}
                        onDeleteSession={(sessionId) => { state.setDeleteFailures([]); state.setDeleteChatIds([sessionId]); }}
                        checkedSessionIds={state.checkedChatIds}
                        onCheckedSessionIdsChange={state.setCheckedChatIds}
                        onRequestBatchDelete={(ids) => { state.setDeleteFailures([]); state.setDeleteChatIds(ids); }}
                        onCancel={() => agent.stopAgent()}
                        onMarkToolEventUndone={(messageId, stepId) => {
                            sessionActions.updateMessage(state.activeSession!.id, messageId, (message) => ({
                                toolEvents: markToolEventsUndone(message.toolEvents || [], stepId, message.runId),
                            }));
                        }}
                        composer={composerView}
                    />
                ) : null}
            </div>

            {isExpanded && previewOpen ? (
                <CanvasAssistantCanvasPreview
                    colorTheme={state.colorTheme}
                    nodes={props.nodes}
                    connections={props.connections ?? []}
                    onClose={closePreview}
                    onJumpToCanvas={(nodeId) => {
                        exitExpanded();
                        if (nodeId) {
                            window.setTimeout(() => state.onFocusNode(nodeId), 40);
                        } else if (props.nodes.length) {
                            window.setTimeout(() => state.onFocusNodes?.(props.nodes.map((n) => n.id)), 40);
                        }
                    }}
                />
            ) : null}

            <CanvasAssistantSettingsModal
                open={state.settingsOpen}
                colorTheme={state.colorTheme}
                canvasId={props.canvasId}
                isDraftProject={props.isDraftProject}
                profileUserId={profileUserId}
                cameraFollowEnabled={cameraFollowEnabled}
                agentConfig={state.agentConfig}
                onAgentConfigChange={state.onAgentConfigChange}
                onExportDiagnostics={handleExportDiagnostics}
                onClose={() => state.setSettingsOpen(false)}
            />
            <CanvasSessionDeleteModal
                open={state.deleteChatIds.length > 0 && deleteTargetSessions.length > 0}
                sessions={deleteTargetSessions} activeSessionId={state.resolvedActiveSessionId}
                isRunning={state.isRunning} failures={state.deleteFailures} deleting={state.deletingChats}
                onCancel={closeDeleteDialog} onConfirm={() => void confirmDeleteSessions()}
            />
        </>
    );

    const ambientMask = canvasAmbientColorMask(state.colorTheme);

    if (isExpanded) {
        const isDark = state.colorTheme === "dark";
        const expandedView = (
            <motion.aside
                data-canvas-agent-panel
                data-agent-dock-mode="expanded"
                data-canvas-no-zoom
                initial={{ opacity: 0 }}
                animate={{ opacity: state.closing ? 0 : 1 }}
                transition={{ duration: 0.18 }}
                className="fixed inset-0 z-[120] flex flex-col overflow-hidden"
                style={{
                    backgroundColor: isDark ? "#16161a" : "#ffffff",
                    backgroundImage: ambientMask,
                    color,
                    pointerEvents: state.closing ? "none" : undefined,
                }}
                onWheel={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
            >
                {panelInner}
            </motion.aside>
        );
        return typeof document !== "undefined" ? createPortal(expandedView, document.body) : expandedView;
    }

    if (isNarrowViewport) {
        return (
            <motion.aside
                data-canvas-agent-panel
                data-agent-dock-mode="overlay"
                data-canvas-no-zoom
                className={`canvas-agent-panel-dock fixed right-0 inset-y-0 z-40 flex max-w-full flex-col shadow-2xl ${dockBackdropClass}`}
                initial={{ x: "100%", opacity: 0 }}
                animate={{ x: state.closing ? "100%" : 0, opacity: state.closing ? 0 : 1 }}
                transition={{ duration: state.resizing ? 0 : PANEL_MOTION_SECONDS, ease: [0.22, 1, 0.36, 1] }}
                style={{
                    width: state.width,
                    backgroundColor: state.colorTheme === "dark" ? "#16161a" : "#ffffff",
                    backgroundImage: ambientMask,
                    borderColor,
                    color,
                    pointerEvents: state.closing ? "none" : undefined,
                }}
                onWheel={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
            >
                {panelInner}
            </motion.aside>
        );
    }

    return (
        <motion.div
            className="flex shrink-0"
            initial={{ width: 0, opacity: 0 }}
            animate={{ width: state.closing ? 0 : state.width + 1, opacity: state.closing ? 0 : 1 }}
            transition={{ duration: state.resizing ? 0 : PANEL_MOTION_SECONDS, ease: [0.22, 1, 0.36, 1] }}
            style={{ overflow: "clip", pointerEvents: state.closing ? "none" : undefined }}
        >
            <motion.aside
                data-canvas-agent-panel
                data-agent-dock-mode="docked"
                className={`canvas-agent-panel-dock relative flex shrink-0 flex-col ${dockBackdropClass}`}
                initial={{ x: 48 }}
                animate={{ x: state.closing ? 28 : 0 }}
                transition={{ duration: state.resizing ? 0 : PANEL_MOTION_SECONDS, ease: [0.22, 1, 0.36, 1] }}
                style={{
                    width: state.width,
                    backgroundColor: state.colorTheme === "dark" ? "#16161a" : "#ffffff",
                    backgroundImage: ambientMask,
                    borderColor,
                    color,
                }}
            >
                {panelInner}
            </motion.aside>
        </motion.div>
    );
}
