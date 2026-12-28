import { useEffect, useRef } from "react";
import { History, Bot, ArrowLeftRight, PanelRightClose, PlugZap, Plus, Settings2 } from "lucide-react";
import { Button, InputNumber, Modal, Tooltip } from "antd";
import { motion } from "motion/react";

import { canvasGlassPanelSurface, CANVAS_GLASS_BACKDROP_CLASS } from "@/shared/lib/canvas-theme";
import { AgentProfileEditor } from "@/shared/components/agent-memory/agent-profile-editor";
import { useUserStore } from "@/shared/stores/use-user-store";
import { CanvasPermissionControl } from "./canvas-permission-control";
import { CanvasAssistantComposer } from "./canvas-assistant-composer";
import { CanvasCodexConnectView } from "./canvas-codex-connect-view";
import { CodexConfirmationDialog, CodexControlsBar } from "./canvas-assistant-agent-dialogs";

import type { CanvasAssistantPanelProps } from "./canvas-assistant-types";
import { useCanvasAssistantState } from "./use-canvas-assistant-state";
import { useCanvasAssistantSessionActions } from "./use-canvas-assistant-session-actions";
import { useCanvasAssistantAgent } from "./use-canvas-assistant-agent";
import { isCodexCanvasAgentSession } from "../agent/canvas-agent-session";
import { markToolEventsUndone } from "../agent/agent-canvas-undo";
import { CanvasAssistantApiChat } from "../agent/assistant-ui-thread";
import { CanvasSessionDeleteModal } from "../agent/assistant-ui-history";
import { canvasAgentUserErrorMessage } from "@/features/canvas/lib/canvas-agent-error";
import { TooltipIconButton } from "@/features/canvas/workspace/assistant-ui/elements/tooltip-icon-button";

import "./canvas-assistant-panel.css";

const PANEL_MOTION_MS = 500;
const PANEL_MOTION_SECONDS = PANEL_MOTION_MS / 1000;

/**
 * 画布助手面板入口：组合本地状态、会话操作与 Agent 执行 Hook，负责渲染面板骨架、Codex 控件/确认对话框与消息区域。
 */
export function CanvasAssistantPanel(props: CanvasAssistantPanelProps) {
    const messageListRef = useRef<HTMLDivElement>(null);
    const followMessagesRef = useRef(true);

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
        onWidthChange: state.onWidthChange,
        onCollapseStart: state.onCollapseStart,
        onCollapse: state.onCollapse,
    });
    const agentActions = useCanvasAssistantAgent({
        state,
        sessionActions,
        onBeforeMessageAppend: () => {
            followMessagesRef.current = true;
        },
    });
    const profileUserId = useUserStore((store) => store.user?.id ?? "");

    const {
        activeSession,
        agentConfig,
        appMessage,
        checkedChatIds,
        closing,
        codexConfirmations,
        colorTheme,
        composerReferenceIds,
        composerReferences,
        consumedReferenceNodeClickVersionRef,
        deleteChatIds,
        deleteFailures,
        deletingChats,
        displayedMessages,
        hasMessages,
        iconButtonStyle,
        isRunning,
        mode,
        onAgentConfigChange,
        onFocusNode,
        onOpenAssets,
        onOpenUpload,
        onPasteImage,
        pendingReferences,
        prompt,
        referenceNodeClick,
        resizing,
        resolvedActiveSessionId,
        resourceReferences,
        selectedNodeIds,
        selectedSkills,
        sessionsRef,
        setCheckedChatIds,
        setComposerReferenceIds,
        setDeleteChatIds,
        setDeleteFailures,
        setDeletingChats,
        setPrompt,
        setRemovedReferenceIds,
        setSelectedSkills,
        setSettingsOpen,
        setView,
        settingsOpen,
        theme,
        view,
        visibleSessions,
        width,
    } = state;
    const {
        collapse,
        commitSessions,
        removeComposerSkill,
        renameSession,
        selectComposerSkill,
        startChatSession,
        startResize,
        updateMessage,
    } = sessionActions;
    const {
        codex,
        codexEffort,
        codexModel,
        reloadMessage,
        removeSessions,
        retryMessage,
        showCodexConnection,
        stopAgent,
        submit,
        submitSuggestion,
        switchMode,
    } = agentActions;

    // 自动跟随滚动归属于面板自身，与会话清理协调器解耦。
    useEffect(() => {
        followMessagesRef.current = true;
    }, [resolvedActiveSessionId, view, showCodexConnection]);

    useEffect(() => {
        if (view !== "chat" || showCodexConnection) return;
        const frame = window.requestAnimationFrame(() => {
            const element = messageListRef.current;
            if (element && followMessagesRef.current) element.scrollTop = element.scrollHeight;
        });
        return () => window.cancelAnimationFrame(frame);
    }, [displayedMessages, view, showCodexConnection, resolvedActiveSessionId]);

    const deleteTargetSessions = visibleSessions.filter((session) => deleteChatIds.includes(session.id));
    const deleteConfirmingRef = useRef(false);
    const closeDeleteDialog = () => {
        if (deletingChats || deleteConfirmingRef.current) return;
        setDeleteChatIds([]);
        setDeleteFailures([]);
    };
    const confirmDeleteSessions = async () => {
        if (deleteConfirmingRef.current || deletingChats || !deleteChatIds.length) return;
        deleteConfirmingRef.current = true;
        const ids = deleteChatIds;
        setDeletingChats(true);
        setDeleteFailures([]);
        try {
            const result = await removeSessions(ids);
            if (!result.failures.length) {
                setDeleteChatIds([]);
                setDeleteFailures([]);
                if (result.removedSessionIds.length) appMessage.success(`已删除 ${result.removedSessionIds.length} 个会话`);
                return;
            }
            const failedIds = Array.from(new Set(result.failures.map((failure) => failure.sessionId)));
            setDeleteChatIds(failedIds);
            setDeleteFailures(result.failures);
            appMessage.error(`已删除 ${result.removedSessionIds.length} 个会话，${failedIds.length} 个失败，可重试`);
        } catch (error) {
            const message = error instanceof Error && error.message ? error.message : "删除会话失败";
            setDeleteFailures(ids.map((id) => {
                const session = visibleSessions.find((item) => item.id === id);
                return {
                    sessionId: id,
                    provider: session?.provider === "codex" ? "codex" : "api",
                    title: session?.title || "新对话",
                    stage: "platform_delete",
                    targetId: id,
                    message,
                };
            }));
            appMessage.error(message);
        } finally {
            deleteConfirmingRef.current = false;
            setDeletingChats(false);
        }
    };
    const { background, borderColor, color } = canvasGlassPanelSurface(colorTheme);

    const codexControls = mode === "codex" ? (
        <CodexControlsBar
            models={codex.models}
            selectedModel={codexModel}
            selectedEffort={codexEffort}
            isRunning={isRunning}
            textColor={theme.node.text}
            onSelectModel={(key) => onAgentConfigChange({ codexModel: key, codexEffort: undefined })}
            onSelectEffort={(key) => onAgentConfigChange({ codexEffort: key })}
        />
    ) : undefined;

    const composerView = view === "chat" && !showCodexConnection ? (
        <CanvasAssistantComposer
            prompt={prompt}
            isRunning={isRunning}
            codexControls={codexControls}
            contextUsage={mode === "codex" ? (isCodexCanvasAgentSession(activeSession) && activeSession.contextUsage?.threadId === activeSession.codexThreadId ? activeSession.contextUsage : undefined) : undefined}
            apiContextUsage={mode === "api" && activeSession?.provider === "api" ? activeSession.contextUsage : undefined}
            sessionThinkingLevel={activeSession?.provider === "api" ? activeSession.thinkingLevel : undefined}
            references={composerReferences}
            availableReferences={resourceReferences}
            pendingReferences={pendingReferences}
            selectedSkills={selectedSkills}
            agentConfig={agentConfig}
            onAgentConfigChange={onAgentConfigChange}
            onPromptChange={setPrompt}
            onSkillSelect={selectComposerSkill}
            onSkillRemove={removeComposerSkill}
            onReferenceIdsChange={(ids) => {
                consumedReferenceNodeClickVersionRef.current = referenceNodeClick.version;
                const removedSelectedIds = composerReferenceIds.filter((id) => selectedNodeIds.has(id) && !ids.includes(id));
                if (removedSelectedIds.length) setRemovedReferenceIds((previous) => new Set([...previous, ...removedSelectedIds]));
                setComposerReferenceIds(ids);
            }}
            onSubmit={submit}
            onStop={() => void stopAgent()}
            onOpenUpload={onOpenUpload}
            onOpenAssets={onOpenAssets}
            onPasteImage={onPasteImage}
            permissionControl={activeSession ? <CanvasPermissionControl key={`permission-${profileUserId}:${props.canvasId}:${activeSession.id}`} projectId={props.canvasId} conversationId={activeSession.id} isDraftProject={props.isDraftProject} /> : null}
            assistantUi={true}
        />
    ) : null;

    return (
        <motion.div
            className="flex shrink-0"
            initial={{ width: 0, opacity: 0 }}
            animate={{ width: closing ? 0 : width + 1, opacity: closing ? 0 : 1 }}
            transition={{ duration: resizing ? 0 : PANEL_MOTION_SECONDS, ease: [0.22, 1, 0.36, 1] }}
            style={{ overflow: "clip", pointerEvents: closing ? "none" : undefined }}
        >
            <motion.aside
                data-canvas-agent-panel
                className={`canvas-agent-panel-dock relative flex shrink-0 flex-col ${CANVAS_GLASS_BACKDROP_CLASS}`}
                initial={{ x: 48 }}
                animate={{ x: closing ? 28 : 0 }}
                transition={{ duration: resizing ? 0 : PANEL_MOTION_SECONDS, ease: [0.22, 1, 0.36, 1] }}
                style={{ width, background, borderColor, color }}
            >
                <button type="button" className="canvas-agent-panel-resizer" onPointerDown={startResize} aria-label="调整右侧面板宽度" />
                <div className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-3" style={{ borderColor: theme.node.stroke }}>
                    <div className="flex items-center gap-2 text-sm font-medium">
                        <Bot className="size-4" />
                        {view === "history" ? "历史记录" : mode === "codex" ? "外部 Agent" : "创作 Agent"}
                        <Tooltip title={mode === "codex" ? "切换回创作 Agent" : "切换到外部 Agent"}>
                            <Button size="small" className="!h-7 !rounded-md !px-2.5 !shadow-none" style={{ font: "inherit", color: theme.node.text, background: "transparent", borderColor: theme.node.stroke }} icon={<ArrowLeftRight className="size-3.5" />} disabled={isRunning} onClick={switchMode}>{mode === "codex" ? "创作 Agent" : "外部 Agent"}</Button>
                        </Tooltip>
                    </div>
                    <div className="flex items-center gap-1">
                        {mode === "codex" ? (
                            <TooltipIconButton tooltip="连接教程" side="bottom" style={iconButtonStyle} disabled={isRunning} onClick={() => { setView("connect"); messageListRef.current?.scrollTo({ top: 0 }); }}>
                                <PlugZap className="size-4" />
                            </TooltipIconButton>
                        ) : null}
                        <TooltipIconButton tooltip={view === "history" ? "返回对话" : "历史记录"} side="bottom" style={iconButtonStyle} onClick={() => setView(view === "history" ? "chat" : "history")}>
                            <History className="size-4" />
                        </TooltipIconButton>
                        <TooltipIconButton
                            tooltip="新对话"
                            side="bottom"
                            style={iconButtonStyle}
                            disabled={!hasMessages}
                            onClick={() => {
                                startChatSession();
                                setView("chat");
                            }}
                        >
                            <Plus className="size-4" />
                        </TooltipIconButton>
                        {mode !== "codex" ? (
                            <TooltipIconButton tooltip="Agent 设置" side="bottom" style={iconButtonStyle} onClick={() => setSettingsOpen(true)}>
                                <Settings2 className="size-4" />
                            </TooltipIconButton>
                        ) : null}
                        <TooltipIconButton tooltip="收起对话" side="bottom" style={iconButtonStyle} onClick={collapse}>
                            <PanelRightClose className="size-4" />
                        </TooltipIconButton>
                    </div>
                </div>

                {showCodexConnection ? (
                    <div ref={messageListRef} className="min-h-0 flex-1 overflow-y-auto px-4 py-4">
                        <CanvasCodexConnectView agent={codex} onChat={() => setView("chat")} />
                    </div>
                ) : (
                    <div className="flex min-h-0 flex-1 flex-col">
                        {activeSession ? (
                            <CanvasAssistantApiChat
                                runtime={mode === "api" ? "api" : "external"}
                                view={view === "history" ? "history" : "chat"}
                                projectId={props.canvasId}
                                conversationId={activeSession.id}
                                isDraftProject={props.isDraftProject}
                                messages={displayedMessages}
                                isRunning={isRunning}
                                selectedNodeIds={selectedNodeIds}
                                sessions={visibleSessions.filter((session) => session.provider === mode)}
                                activeSessionId={resolvedActiveSessionId}
                                onFocusNode={onFocusNode}
                                onSubmitPrompt={submitSuggestion}
                                onReloadMessage={async (parentId, sourceId) => {
                                    if (mode !== "api") {
                                        const target = displayedMessages.find((item) => item.id === sourceId);
                                        if (target) retryMessage(target);
                                        return;
                                    }
                                    try {
                                        await reloadMessage(parentId, sourceId);
                                    } catch (error) {
                                        appMessage.error(canvasAgentUserErrorMessage(error, "重新生成失败"));
                                        throw error;
                                    }
                                }}
                                onSwitchSession={(sessionId) => {
                                    commitSessions(sessionsRef.current, sessionId);
                                    setSelectedSkills([]);
                                    setView("chat");
                                }}
                                onNewSession={() => {
                                    startChatSession();
                                    setView("chat");
                                }}
                                onRenameSession={renameSession}
                                onDeleteSession={(sessionId) => {
                                    setDeleteFailures([]);
                                    setDeleteChatIds([sessionId]);
                                }}
                                checkedSessionIds={checkedChatIds}
                                onCheckedSessionIdsChange={setCheckedChatIds}
                                onRequestBatchDelete={(ids) => {
                                    setDeleteFailures([]);
                                    setDeleteChatIds(ids);
                                }}
                                onCancel={() => stopAgent()}
                                onMarkToolEventUndone={(messageId, stepId) => {
                                    updateMessage(activeSession.id, messageId, (message) => ({
                                        toolEvents: markToolEventsUndone(message.toolEvents || [], stepId, message.runId),
                                    }));
                                }}
                                composer={composerView}
                            />
                        ) : null}
                    </div>
                )}

                {mode === "codex" && codexConfirmations.length ? (
                    <div className="max-h-[50%] shrink-0 space-y-2 overflow-y-auto pb-2">
                        {codexConfirmations.map((confirmation) => (
                            <CodexConfirmationDialog key={confirmation.id} confirmation={confirmation} />
                        ))}
                    </div>
                ) : null}

                <Modal
                    title="Agent 设置"
                    open={mode !== "codex" && settingsOpen}
                    centered
                    width={640}
                    onCancel={() => setSettingsOpen(false)}
                    footer={<Button type="primary" onClick={() => setSettingsOpen(false)}>完成</Button>}
                >
                    {mode !== "codex" ? <div className="flex items-center justify-between gap-6 py-2">
                        <div className="min-w-0">
                            <div className="text-sm font-medium">本轮积分上限</div>
                            <div className="mt-1 text-xs leading-5 opacity-55">限制单轮 Agent 累计预授权/实收积分（必填且大于 0，默认 200，上限 1,000,000）；外部 Agent（Codex/MCP）的会话预算请在权限菜单的「设置会话预算」中配置；需要每次人工确认请将权限切换为「审批」</div>
                        </div>
                        <InputNumber className="!w-28" min={1} max={1_000_000} precision={0} value={typeof agentConfig.maxCredits === "number" && agentConfig.maxCredits > 0 ? agentConfig.maxCredits : 200} onChange={(value) => onAgentConfigChange({ maxCredits: typeof value === "number" && value >= 1 ? Math.min(1_000_000, Math.floor(value)) : 200 })} />
                    </div> : null}
                    {mode !== "codex" ? <div className="flex items-center justify-between gap-6 py-2">
                        <div className="min-w-0">
                            <div className="text-sm font-medium">最大步数</div>
                            <div className="mt-1 text-xs leading-5 opacity-55">单轮模型调用最大步数，0 表示不限制步数（系统保留 9999 步安全上限防死循环），正数最大 9999 步</div>
                        </div>
                        <InputNumber className="!w-28" min={0} max={9999} precision={0} value={agentConfig.maxSteps ?? 0} onChange={(value) => onAgentConfigChange({ maxSteps: typeof value === "number" && value >= 0 ? Math.min(9999, Math.floor(value)) : 0 })} />
                    </div> : null}
                    {mode !== "codex" ? <div className="flex items-center justify-between gap-6 py-2">
                        <div className="min-w-0">
                            <div className="text-sm font-medium">最大生成任务数</div>
                            <div className="mt-1 text-xs leading-5 opacity-55">单轮允许提交的图片/视频/音频生成数量，0 表示不限制；自动模式也不会越过此上限</div>
                        </div>
                        <InputNumber className="!w-28" min={0} max={9999} precision={0} value={agentConfig.maxGenerationTasks ?? 0} onChange={(value) => onAgentConfigChange({ maxGenerationTasks: typeof value === "number" && value >= 0 ? Math.min(9999, Math.floor(value)) : 0 })} />
                    </div> : null}
                    {mode !== "codex" ? <div className="flex items-center justify-between gap-6 py-2">
                        <div className="min-w-0">
                            <div className="text-sm font-medium">最大视频秒数</div>
                            <div className="mt-1 text-xs leading-5 opacity-55">单轮累计视频生成秒数（分析帧时长不计入），0 表示不限制；自动模式也不会越过此上限</div>
                        </div>
                        <InputNumber className="!w-28" min={0} max={9999} precision={0} value={agentConfig.maxVideoSeconds ?? 0} onChange={(value) => onAgentConfigChange({ maxVideoSeconds: typeof value === "number" && value >= 0 ? Math.min(9999, Math.floor(value)) : 0 })} />
                    </div> : null}
                    {mode !== "codex" && profileUserId ? (
                        <div className="mt-2 border-t pt-3" style={{ borderColor: theme.node.stroke }}>
                            {props.isDraftProject ? (
                                <div>
                                    <div className="text-sm font-medium">当前画布长期偏好</div>
                                    <div className="mt-1 text-xs leading-5 opacity-55">添加内容创建画布后，可配置当前画布专属的 API 服务端 Agent 长期偏好。</div>
                                </div>
                            ) : (
                                <AgentProfileEditor
                                    userId={profileUserId}
                                    canvasId={props.canvasId}
                                    scope="canvas"
                                    title="当前画布长期偏好"
                                    description="仅影响当前画布的 API 服务端 Agent；与用户级长期偏好合并时，本画布层优先。"
                                    active={settingsOpen}
                                />
                            )}
                        </div>
                    ) : null}
                </Modal>

                <CanvasSessionDeleteModal
                    open={deleteChatIds.length > 0 && deleteTargetSessions.length > 0}
                    sessions={deleteTargetSessions}
                    activeSessionId={resolvedActiveSessionId}
                    isRunning={isRunning}
                    failures={deleteFailures}
                    deleting={deletingChats}
                    onCancel={closeDeleteDialog}
                    onConfirm={() => void confirmDeleteSessions()}
                />
            </motion.aside>
        </motion.div>
    );
}
