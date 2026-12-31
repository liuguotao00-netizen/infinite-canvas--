import { type ReactNode, useCallback, useEffect, useMemo, useRef } from "react";
import { useStore } from "zustand";
import {
    AssistantRuntimeProvider,
    ThreadPrimitive,
    useAssistantDataUI,
    useAssistantToolUI,
    useExternalStoreRuntime,
    type AssistantRuntime,
    type AppendMessage,
    type ExternalStoreThreadListAdapter,
    type ThreadMessageLike,
} from "@assistant-ui/react";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { CanvasAgentMemoryUpdate, CanvasAssistantMessage, CanvasAssistantSession } from "@/shared/types/canvas";
import type { CanvasAgentActionDecision } from "@/features/canvas/types/canvas-agent-work";
import type { CanvasAgentProtocolIssue } from "@/shared/types/canvas-agent";
import type { CanvasApprovalCardModel } from "../core/canvas-approval-policy";
import { createAssistantPanelStore, type AssistantPanelStore, type EphemeralMessageOverlay } from "../hooks/assistant-panel-store";
import { projectInteractionHistory } from "./canvas-interaction-history";
import { CanvasInteractionCard } from "./canvas-interaction-card";
import { fixedInteraction } from "../core/canvas-interaction-projection";
import { CanvasSessionHistory } from "./assistant-ui-history";
import { CanvasThreadBody } from "./assistant-ui-thread-body";
import { CanvasAssistantApiContext } from "./assistant-ui-context";
import { CanvasToolUI } from "./assistant-ui-tool-ui";
import {
    CanvasMemoryUpdatesPart,
    CanvasProtocolIssuesPart,
    CanvasRunStatusPart,
} from "./assistant-ui-data-parts";
import { CANVAS_AGENT_GENERATED_TOOL_SCHEMAS } from "../canvas-agent-tool-schemas.generated";
import { buildCanvasAgentSuggestions, toAssistantThreadMessages, type CanvasApprovalPartBinding, type CanvasRunStatusData } from "../core/assistant-ui-adapter";
import { createCanvasApprovalAdapter, type CreatedCanvasApprovalAdapter } from "../core/assistant-ui-approval-adapter";
import { useCanvasInteraction } from "../hooks/use-canvas-interaction";
import { useMemoryCandidates } from "../hooks/use-memory-candidates";
import { CanvasMemoryCandidateCard } from "./canvas-memory-candidate-card";

function appendText(message: AppendMessage) {
    return message.content
        .filter((part): part is Extract<typeof part, { type: "text" }> => part.type === "text")
        .map((part) => part.text)
        .join("\n")
        .trim();
}

function CanvasRunStatusDataUI({ data }: { data: CanvasRunStatusData }) {
    return <CanvasRunStatusPart data={data} />;
}
function CanvasMemoryUpdatesDataUI({ data }: { data: { updates: CanvasAgentMemoryUpdate[] } }) {
    return <CanvasMemoryUpdatesPart data={data} />;
}
function CanvasProtocolIssuesDataUI({ data }: { data: { issues: CanvasAgentProtocolIssue[] } }) {
    return <CanvasProtocolIssuesPart data={data} />;
}

const DATA_UI_RENDERERS = [
    { name: "canvas-run-status", render: CanvasRunStatusDataUI },
    { name: "canvas-memory-updates", render: CanvasMemoryUpdatesDataUI },
    { name: "canvas-protocol-issues", render: CanvasProtocolIssuesDataUI },
] as const;

function DataUIRegistration({ name, render }: { name: string; render: (props: { data: never }) => ReactNode }) {
    useAssistantDataUI({ name, render: render as never });
    return null;
}

function ToolUIRegistration({ toolName }: { toolName: string }) {
    useAssistantToolUI({ toolName, render: CanvasToolUI as never });
    return null;
}

/** 将业务 Tool UI/data part 注册到 assistant-ui 官方 registry；不再注册消息内审批工作卡。 */
function CanvasAssistantPartRegistrations() {
    return (
        <>
            {DATA_UI_RENDERERS.map((item) => <DataUIRegistration key={item.name} name={item.name} render={item.render as never} />)}
            {CANVAS_AGENT_GENERATED_TOOL_SCHEMAS.map((schema) => <ToolUIRegistration key={schema.function.name} toolName={schema.function.name} />)}
        </>
    );
}

const IDENTITY_CONVERT_MESSAGE = (message: ThreadMessageLike) => message;
const FALLBACK_EMPTY_PANEL_STORE = createAssistantPanelStore();

/** 仅在末尾流式消息叠加纯内存 overlay；未命中或其余历史消息 100% 保持原引用不变。 */
function applyEphemeralOverlay(
    messages: CanvasAssistantMessage[],
    overlay: EphemeralMessageOverlay | undefined,
): CanvasAssistantMessage[] {
    if (!overlay || !messages.length) return messages;
    let targetIndex = -1;
    for (let i = messages.length - 1; i >= 0; i -= 1) {
        if (messages[i]?.id === overlay.messageId) {
            targetIndex = i;
            break;
        }
    }
    if (targetIndex < 0) return messages;
    const next = messages.slice();
    next[targetIndex] = {
        ...messages[targetIndex]!,
        ...overlay.patch,
        ...(overlay.runId ? { runId: overlay.runId } : {}),
    };
    return next;
}

type CanvasAssistantApiChatProps = {
    runtime?: "api" | "external";
    view: "chat" | "history";
    projectId: string;
    conversationId: string;
    isDraftProject?: boolean;
    /** 局部面板 Store：仅线程内部订阅当前会话的纯内存流式叠加层，避免外层面板与 Composer 随打字机重渲染。 */
    panelStore?: AssistantPanelStore;
    messages: CanvasAssistantMessage[];
    isRunning: boolean;
    selectedNodeIds: Set<string>;
    sessions: CanvasAssistantSession[];
    activeSessionId: string | null;
    onFocusNode: (nodeId: string) => void;
    onFocusNodes?: (nodeIds: string[]) => void;
    onSubmitPrompt: (text: string) => Promise<void> | void;
    onReloadMessage: (parentId: string | null, sourceId: string) => Promise<void> | void;
    onSwitchSession: (sessionId: string) => Promise<void> | void;
    onNewSession: () => Promise<void> | void;
    onRenameSession: (sessionId: string, title: string) => Promise<void> | void;
    onDeleteSession: (sessionId: string) => void;
    checkedSessionIds: string[];
    onCheckedSessionIdsChange: (ids: string[]) => void;
    onRequestBatchDelete: (ids: string[]) => void;
    onCancel: () => Promise<void> | void;
    onMarkToolEventUndone?: (messageId: string, stepId: string) => void;
    composer?: ReactNode;
};

/** 统一会话组合根：API 与外部 Agent 共用同一套 assistant-ui 线程、80 行虚拟化、ActionBar、历史列表与固定交互宿主。 */
export function CanvasAssistantApiChat({
    runtime: agentRuntime = "api",
    view, projectId, conversationId, isDraftProject = false, panelStore, messages, isRunning, selectedNodeIds, sessions, activeSessionId,
    onFocusNode, onFocusNodes, onSubmitPrompt, onReloadMessage, onSwitchSession, onNewSession, onRenameSession, onDeleteSession,
    checkedSessionIds, onCheckedSessionIdsChange, onRequestBatchDelete, onCancel, onMarkToolEventUndone, composer,
}: CanvasAssistantApiChatProps) {
    const account = useUserStore((state) => state.user?.id);
    const ephemeralOverlay = useStore(
        panelStore ?? FALLBACK_EMPTY_PANEL_STORE,
        useCallback((state) => state.ephemeralOverlays[conversationId], [conversationId]),
    );
    const effectiveMessages = useMemo(
        () => applyEphemeralOverlay(messages, ephemeralOverlay),
        [messages, ephemeralOverlay],
    );
    const interaction = useCanvasInteraction({
        projectId,
        conversationId,
        runtime: agentRuntime,
        enabled: view === "chat",
        isDraftProject,
        messages,
    });
    const memoryCandidates = useMemoryCandidates({
        userId: account,
        projectId,
        isDraftProject,
        enabled: view === "chat" && agentRuntime === "api",
        isRunning,
    });
    const interactionRef = useRef(interaction);
    interactionRef.current = interaction;
    const messagesRef = useRef(messages);
    messagesRef.current = messages;
    const onReloadRef = useRef(onReloadMessage);
    onReloadRef.current = onReloadMessage;
    const onSubmitPromptRef = useRef(onSubmitPrompt);
    onSubmitPromptRef.current = onSubmitPrompt;
    const onCancelRef = useRef(onCancel);
    onCancelRef.current = onCancel;
    const runtimeRef = useRef<AssistantRuntime | null>(null);
    const approvalAdapterRef = useRef<CreatedCanvasApprovalAdapter | null>(null);
    if (!approvalAdapterRef.current) {
        approvalAdapterRef.current = createCanvasApprovalAdapter({
            getRuntime: () => runtimeRef.current,
            getCurrentPending: (identity, decision) => interactionRef.current.checkPendingDecision(identity, decision),
            submit: (identity, decision, reason) => interactionRef.current.submitDecision({ purpose: "first", identity, decision, reason }),
        });
    }

    const pendingIdentity = interaction.resolution.pending?.identity;
    const pendingSummary = interaction.resolution.pending?.summary;
    const recoveredTool = interaction.recoveredTool;
    const approvalBinding = useMemo<CanvasApprovalPartBinding | null>(() => {
        if (!pendingIdentity) return null;
        return {
            runId: pendingIdentity.runId,
            callId: pendingIdentity.callId,
            approvalId: pendingIdentity.approvalId,
            prompt: pendingSummary || "待确认画布操作",
            ...(recoveredTool ? { recoveredTool } : {}),
        };
    }, [pendingIdentity, pendingSummary, recoveredTool]);
    const threadMessages = useMemo<ThreadMessageLike[]>(
        () => toAssistantThreadMessages(effectiveMessages, { approval: approvalBinding }),
        [effectiveMessages, approvalBinding],
    );
    const reloadDisabled = isRunning || Boolean(interaction.waiting && ["waiting", "ready", "resuming", "resumed"].includes(interaction.waiting.status));
    const hasPendingInteraction = fixedInteraction(interaction).visible || Boolean(interaction.waiting && ["waiting", "ready", "resuming"].includes(interaction.waiting.status));
    const blocked = isRunning || hasPendingInteraction || activeSessionId !== conversationId;
    const suggestions = useMemo(() => buildCanvasAgentSuggestions(messages, selectedNodeIds.size > 0, blocked), [messages, selectedNodeIds.size, blocked]);
    const history = useMemo(() => projectInteractionHistory(interaction, messages), [interaction, messages]);
    const getRunToolEvents = useCallback((runId: string | undefined, messageId: string) => {
        const list = messagesRef.current;
        if (runId) {
            return list
                .filter((message) => message.role === "assistant" && message.runId === runId)
                .flatMap((message) => message.toolEvents || []);
        }
        return list.find((message) => message.id === messageId)?.toolEvents || [];
    }, []);
    const handleFocusNodes = useCallback((nodeIds: string[]) => {
        if (onFocusNodes) {
            onFocusNodes(nodeIds);
            return;
        }
        if (nodeIds[0]) onFocusNode(nodeIds[0]);
    }, [onFocusNode, onFocusNodes]);

    const contextValue = useMemo(() => ({
        projectId,
        conversationId,
        account,
        selectedNodeCount: selectedNodeIds.size,
        onFocusNode,
        onFocusNodes: handleFocusNodes,
        reloadDisabled,
        hasPendingInteraction,
        history,
        getRunToolEvents,
        onMarkToolEventUndone,
    }), [projectId, conversationId, account, selectedNodeIds.size, onFocusNode, handleFocusNodes, reloadDisabled, hasPendingInteraction, history, getRunToolEvents, onMarkToolEventUndone]);

    const threadListAdapter = useMemo<ExternalStoreThreadListAdapter>(() => ({
        threadId: activeSessionId || undefined,
        threads: sessions.map((session) => ({ status: "regular" as const, id: session.id, title: session.title || "新对话" })),
        onSwitchToNewThread: () => onNewSession(),
        onSwitchToThread: (threadId) => onSwitchSession(threadId),
        onRename: (threadId, title) => onRenameSession(threadId, title),
        onDelete: (threadId) => onDeleteSession(threadId),
    }), [activeSessionId, sessions, onNewSession, onSwitchSession, onRenameSession, onDeleteSession]);

    const handleNew = useCallback(async (message: AppendMessage) => {
        const text = appendText(message);
        if (!text) return;
        await onSubmitPromptRef.current(text);
    }, []);
    const handleReload = useCallback(async (parentId: string | null, config: { sourceId?: unknown }) => {
        const sourceId = typeof config.sourceId === "string" ? config.sourceId : "";
        if (!sourceId) throw new Error("缺少原助手消息标识，无法重新生成");
        await onReloadRef.current(parentId, sourceId);
    }, []);
    const handleRespondToToolApproval = useCallback(async (options: Parameters<CreatedCanvasApprovalAdapter["handleToolApprovalResponse"]>[0]) => {
        const adapter = approvalAdapterRef.current;
        if (!adapter) throw new Error("审批适配器尚未就绪");
        await adapter.handleToolApprovalResponse(options);
    }, []);
    const handleCancel = useCallback(async () => {
        await onCancelRef.current();
    }, []);

    const runtime = useExternalStoreRuntime<ThreadMessageLike>({
        messages: threadMessages,
        convertMessage: IDENTITY_CONVERT_MESSAGE,
        isRunning,
        suggestions,
        adapters: { threadList: threadListAdapter },
        onNew: handleNew,
        onReload: handleReload,
        onRespondToToolApproval: handleRespondToToolApproval,
        onCancel: handleCancel,
    });
    runtimeRef.current = runtime;

    useEffect(() => {
        approvalAdapterRef.current?.reset();
        return () => { approvalAdapterRef.current?.reset(); };
    }, [projectId, conversationId, account]);

    const handleDecide = useCallback(async (model: CanvasApprovalCardModel, decision: CanvasAgentActionDecision, reason?: string) => {
        if (model.kind === "pending" && model.identity && (decision === "approved" || decision === "rejected")) {
            if (agentRuntime === "api") {
                const adapter = approvalAdapterRef.current;
                if (!adapter) throw new Error("审批适配器尚未就绪");
                await adapter.requestDecision({ identity: model.identity, decision, reason });
                return;
            }
            await interactionRef.current.submitDecision({ purpose: "first", identity: model.identity, decision, reason });
            return;
        }
        if (model.kind !== "resumable" && model.kind !== "recoverable") throw new Error("审批阶段已变化");
        const purpose = model.kind === "resumable" ? "resume" : "observe";
        await interactionRef.current.submitDecision({ purpose, approvalId: model.card.approval.approvalId });
    }, [agentRuntime]);

    return (
        <CanvasAssistantApiContext.Provider value={contextValue}>
            <AssistantRuntimeProvider runtime={runtime}>
                <CanvasAssistantPartRegistrations />
                {view === "history" ? (
                    <CanvasSessionHistory
                        sessions={sessions}
                        activeSessionId={activeSessionId}
                        isRunning={isRunning}
                        checkedIds={checkedSessionIds}
                        onCheckedIdsChange={onCheckedSessionIdsChange}
                        onSwitchSession={onSwitchSession}
                        onRenameSession={onRenameSession}
                        onDeleteSession={onDeleteSession}
                        onRequestBatchDelete={onRequestBatchDelete}
                    />
                ) : (
                    <div className="flex min-h-0 flex-1 flex-col">
                        <ThreadPrimitive.Root className="relative flex min-h-0 flex-1 flex-col">
                            <CanvasThreadBody conversationId={conversationId} isRunning={isRunning} />
                            <CanvasInteractionCard controller={interaction} onDecide={handleDecide} onResync={interaction.resync} onFocusNode={onFocusNode} />
                            {!isRunning && !hasPendingInteraction ? (
                                <CanvasMemoryCandidateCard
                                    candidates={memoryCandidates.candidates}
                                    busy={memoryCandidates.busy}
                                    error={memoryCandidates.error}
                                    onConfirm={memoryCandidates.confirm}
                                    onDismiss={memoryCandidates.dismiss}
                                />
                            ) : null}
                        </ThreadPrimitive.Root>
                        {composer}
                    </div>
                )}
            </AssistantRuntimeProvider>
        </CanvasAssistantApiContext.Provider>
    );
}
