import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { motion } from "motion/react";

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
import { canvasGlassPanelSurface, CANVAS_GLASS_BACKDROP_CLASS } from "@/shared/lib/canvas-theme";
import { useKnowledgeStore } from "@/shared/stores/use-knowledge-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { markToolEventsUndone } from "../agent/core/agent-canvas-undo";
import { CanvasSessionDeleteModal } from "../agent/ui/assistant-ui-history";
import { CanvasAssistantApiChat } from "../agent/ui/assistant-ui-thread";
import { isCodexCanvasAgentSession } from "../agent/core/canvas-agent-session";
import { CanvasMediaBatchBar } from "../agent/ui/canvas-media-batch-bar";
import { latestAgentMediaBatch } from "../agent/core/server-events/media-batch-progress";
import { CodexConfirmationDialog, CodexControlsBar } from "./canvas-assistant-agent-dialogs";
import { CanvasAssistantComposer } from "./canvas-assistant-composer";
import type { CanvasPromptChipInputActions } from "../shared/canvas-prompt-chip-input";
import { CanvasAssistantPanelHeader } from "./canvas-assistant-panel-header";
import { CanvasAssistantSettingsModal } from "./canvas-assistant-settings-modal";
import { CanvasAssistantStatusStrip } from "./canvas-assistant-status-strip";
import type { CanvasAssistantPanelProps } from "./canvas-assistant-types";
import { CanvasCodexConnectView } from "./canvas-codex-connect-view";
import { CanvasPermissionControl } from "./canvas-permission-control";
import { useAssistantPanelResize } from "./use-assistant-panel-resize";
import { useCanvasAssistantAgent } from "./use-canvas-assistant-agent";
import { useCanvasAssistantSessionActions } from "./use-canvas-assistant-session-actions";
import { useCanvasAssistantState } from "./use-canvas-assistant-state";

import "./canvas-assistant-panel.css";

const PANEL_MOTION_SECONDS = 0.5;

/**
 * 画布助手面板入口（瘦身骨架）：
 * 组合本地状态、会话操作、顶部状态条 `<CanvasAssistantStatusStrip />` 与批量媒体进度条 `<CanvasMediaBatchBar />`。
 */
export function CanvasAssistantPanel(props: CanvasAssistantPanelProps) {
    const messageListRef = useRef<HTMLDivElement>(null);
    const promptActionsRef = useRef<CanvasPromptChipInputActions | null>(null);
    const deleteConfirmingRef = useRef(false);
    const [dismissedBatchId, setDismissedBatchId] = useState<string | null>(null);
    /** 记录本次停留当前会话期间观测到处于活跃态的批次 ID，避免切会话后历史已完成批次反复重弹。 */
    const [liveBatchState, setLiveBatchState] = useState<{ sessionId: string | null; ids: string[] }>({
        sessionId: null,
        ids: [],
    });

    const state = useCanvasAssistantState(props);
    const sessionActions = useCanvasAssistantSessionActions({
        panelStore: state.panelStore,
        appMessage: state.appMessage,
        mode: state.mode,
        activeSession: state.activeSession,
        sessionsRef: state.sessionsRef,
        activeSessionIdRef: state.activeSessionIdRef,
        selectedNodeKey: state.selectedNodeKey,
        onSessionsChange: state.onSessionsChange,
    });
    const {
        startResize,
        collapse,
        canDock,
        isFloating,
        floatingBounds,
        toggleDockMode,
        startFloatingMove,
        startFloatingResize,
    } = useAssistantPanelResize({
        panelStore: state.panelStore,
        width: state.width,
        onWidthChange: state.onWidthChange,
        onCollapseStart: state.onCollapseStart,
        onCollapse: state.onCollapse,
    });
    const agent = useCanvasAssistantAgent({
        state,
        sessionActions,
    });
    const profileUserId = useUserStore((store) => store.user?.id ?? "");
    const cameraFollowEnabled = useSyncExternalStore(
        subscribeCanvasAgentCameraFollow,
        readCanvasAgentCameraFollow,
        () => true,
    );

    useEffect(() => {
        setDismissedBatchId(null);
    }, [state.resolvedActiveSessionId, state.view, agent.showCodexConnection]);

    useEffect(() => {
        if (state.view !== "chat" || agent.showCodexConnection) return;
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
    }, [agent.showCodexConnection, state.referenceNodeClick, state.resourceReferences, state.view]);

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
                return { sessionId: id, provider: session?.provider === "codex" ? "codex" : "api", title: session?.title || "新对话", stage: "platform_delete", targetId: id, message };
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
                canvasId: props.canvasId, isDraftProject: props.isDraftProject, mode: state.mode, isRunning: state.isRunning,
                cameraFollowEnabled, agentConfig: state.agentConfig, activeSession: state.activeSession,
                displayedMessages: exportMessages, sessions: state.visibleSessions, nodes: props.nodes, selectedNodeIds: state.selectedNodeIds,
                codexSummary: state.mode === "codex" ? { status: agent.codex.status, model: agent.codexModel?.model, effort: agent.codexEffort, pendingConfirmations: state.codexConfirmations.length } : undefined,
            });
            state.appMessage.success(`已导出脱敏诊断包：${downloadAgentDebugExport(payload, props.canvasId)}`);
        } catch (error) {
            state.appMessage.error(error instanceof Error && error.message ? error.message : "导出调试诊断包失败");
        }
    };

    const { background, borderColor, color } = canvasGlassPanelSurface(state.colorTheme);
    const panelBg = state.colorTheme === "dark" ? "#0d0d10" : background;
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
    const codexControls = state.mode === "codex" ? (
        <CodexControlsBar
            models={agent.codex.models} selectedModel={agent.codexModel} selectedEffort={agent.codexEffort}
            isRunning={state.isRunning} textColor={state.theme.node.text}
            onSelectModel={(key) => state.onAgentConfigChange({ codexModel: key, codexEffort: undefined })}
            onSelectEffort={(key) => state.onAgentConfigChange({ codexEffort: key })}
        />
    ) : undefined;

    const selectedImageReferences = useMemo(
        () => state.resourceReferences.filter(
            (reference) => reference.kind === "image" && state.selectedNodeIds.has(reference.nodeId),
        ),
        [state.resourceReferences, state.selectedNodeIds],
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
        const preset = useKnowledgeStore.getState().getMountPref(props.canvasId).preset;
        const modeHint: VisualQaModeHint =
            preset === "short_drama"
                ? "short_drama"
                : preset === "ecommerce_main" || preset === "ecommerce_detail"
                    ? "ecommerce"
                    : "auto";
        const qa = buildVisualQaPrompt({
            targetNodeIds,
            nodes: props.nodes,
            connections: props.connections,
            modeHint,
        });
        void agent.sendMessage(qa.prompt, state.resolveReferences(qa.referenceNodeIds), undefined, true);
    };

    const composerView = state.view === "chat" && !agent.showCodexConnection ? (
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
                prompt={state.prompt} isRunning={state.isRunning} codexControls={codexControls}
                contextUsage={state.mode === "codex" ? (isCodexCanvasAgentSession(state.activeSession) && state.activeSession.contextUsage?.threadId === state.activeSession.codexThreadId ? state.activeSession.contextUsage : undefined) : undefined}
                apiContextUsage={state.mode === "api" && state.activeSession?.provider === "api" ? state.activeSession.contextUsage : undefined}
                sessionThinkingLevel={state.activeSession?.provider === "api" ? state.activeSession.thinkingLevel : undefined}
                references={state.composerReferences} availableReferences={state.resourceReferences} pendingReferences={state.pendingReferences}
                selectedImageReferences={selectedImageReferences}
                inspectableImageNodeIds={selectedInspectableNodeIds}
                pinnedSkillIds={state.pinnedSkillIds} agentConfig={state.agentConfig} onAgentConfigChange={state.onAgentConfigChange}
                onPromptChange={state.setPrompt} onTogglePinnedSkill={sessionActions.togglePinnedSkill} onRemovePinnedSkill={sessionActions.removePinnedSkill}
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
                onOpenUpload={state.onOpenUpload} onOpenAssets={state.onOpenAssets} onPasteImage={state.onPasteImage}
                permissionControl={state.activeSession ? <CanvasPermissionControl key={`permission-${profileUserId}:${props.canvasId}:${state.activeSession.id}`} projectId={props.canvasId} conversationId={state.activeSession.id} isDraftProject={props.isDraftProject} /> : null}
                assistantUi={true}
            />
        </>
    ) : null;

    const panelInner = (
        <>
            {!isFloating ? (
                <button type="button" className="canvas-agent-panel-resizer" onPointerDown={startResize} aria-label="调整右侧面板宽度" />
            ) : null}
            <CanvasAssistantPanelHeader
                colorTheme={state.colorTheme} mode={state.mode} view={state.view} showCodexConnection={agent.showCodexConnection}
                activeSession={state.activeSession} resolvedActiveSessionId={state.resolvedActiveSessionId}
                isRunning={state.isRunning} hasMessages={state.hasMessages}
                isFloating={isFloating} canDock={canDock} iconButtonStyle={state.iconButtonStyle}
                onSwitchMode={agent.switchMode} onToggleDockMode={toggleDockMode} onHeaderPointerDown={startFloatingMove}
                onRenameSession={sessionActions.renameSession}
                onOpenConnect={() => { state.setView("connect"); messageListRef.current?.scrollTo({ top: 0 }); }}
                onToggleHistory={() => state.setView(state.view === "history" ? "chat" : "history")}
                onNewChat={() => { sessionActions.startChatSession(); state.setView("chat"); }}
                onOpenSettings={() => state.setSettingsOpen(true)} onCollapse={collapse}
                onRenameError={(msg) => state.appMessage.error(msg)}
            />
            {state.view === "chat" && !agent.showCodexConnection ? (
                <CanvasAssistantStatusStrip
                    colorTheme={state.colorTheme} isDraftProject={props.isDraftProject}
                    isRunning={state.isRunning} messages={state.displayedMessages}
                    panelStore={state.panelStore} sessionId={state.resolvedActiveSessionId}
                    onStop={() => void agent.stopAgent()}
                />
            ) : null}

            {agent.showCodexConnection ? (
                <div ref={messageListRef} className="min-h-0 flex-1 overflow-y-auto px-4 py-4">
                    <CanvasCodexConnectView agent={agent.codex} onChat={() => state.setView("chat")} />
                </div>
            ) : (
                <div className="flex min-h-0 flex-1 flex-col">
                    {state.activeSession ? (
                        <CanvasAssistantApiChat
                            runtime={state.mode === "api" ? "api" : "external"}
                            view={state.view === "history" ? "history" : "chat"}
                            projectId={props.canvasId} conversationId={state.activeSession.id} isDraftProject={props.isDraftProject}
                            panelStore={state.panelStore}
                            messages={state.displayedMessages} isRunning={state.isRunning} selectedNodeIds={state.selectedNodeIds}
                            sessions={state.visibleSessions}
                            activeSessionId={state.resolvedActiveSessionId}
                            onFocusNode={state.onFocusNode} onFocusNodes={state.onFocusNodes} onSubmitPrompt={agent.submitSuggestion}
                            onReloadMessage={async (parentId, sourceId) => {
                                if (state.mode !== "api") {
                                    const target = state.displayedMessages.find((item) => item.id === sourceId);
                                    if (target) agent.retryMessage(target);
                                    return;
                                }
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
                            checkedSessionIds={state.checkedChatIds} onCheckedSessionIdsChange={state.setCheckedChatIds}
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
            )}

            {state.mode === "codex" && state.codexConfirmations.length ? (
                <div className="max-h-[50%] shrink-0 space-y-2 overflow-y-auto pb-2">
                    {state.codexConfirmations.map((confirmation) => <CodexConfirmationDialog key={confirmation.id} confirmation={confirmation} />)}
                </div>
            ) : null}

            {isFloating ? (
                <button
                    type="button"
                    aria-label="调整浮动窗口尺寸"
                    onPointerDown={startFloatingResize}
                    className="absolute bottom-0 right-0 z-20 size-4 cursor-nwse-resize rounded-br-2xl"
                />
            ) : null}

            <CanvasAssistantSettingsModal
                open={state.settingsOpen} colorTheme={state.colorTheme} mode={state.mode} canvasId={props.canvasId}
                isDraftProject={props.isDraftProject} profileUserId={profileUserId} cameraFollowEnabled={cameraFollowEnabled}
                agentConfig={state.agentConfig} onAgentConfigChange={state.onAgentConfigChange}
                onExportDiagnostics={handleExportDiagnostics} onClose={() => state.setSettingsOpen(false)}
            />
            <CanvasSessionDeleteModal
                open={state.deleteChatIds.length > 0 && deleteTargetSessions.length > 0}
                sessions={deleteTargetSessions} activeSessionId={state.resolvedActiveSessionId}
                isRunning={state.isRunning} failures={state.deleteFailures} deleting={state.deletingChats}
                onCancel={closeDeleteDialog} onConfirm={() => void confirmDeleteSessions()}
            />
        </>
    );

    if (isFloating) {
        return (
            <motion.aside
                data-canvas-agent-panel
                data-agent-dock-mode="floating"
                data-canvas-no-zoom
                initial={{ opacity: 0, scale: 0.96 }}
                animate={{ opacity: state.closing ? 0 : 1, scale: state.closing ? 0.96 : 1 }}
                transition={{ duration: 0.2 }}
                className={`fixed z-40 flex flex-col overflow-hidden rounded-2xl border shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={{
                    left: floatingBounds.x,
                    top: floatingBounds.y,
                    width: floatingBounds.width,
                    height: floatingBounds.height,
                    background: panelBg,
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
                style={{ width: state.width, background: panelBg, borderColor, color }}
            >
                {panelInner}
            </motion.aside>
        </motion.div>
    );
}
