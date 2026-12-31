import { useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type Dispatch, type SetStateAction } from "react";
import { createActor, type ActorRefFrom } from "xstate";

import { DEFAULT_CANVAS_AGENT_PANEL, DEFAULT_CANVAS_SIDE_PANEL } from "@/features/canvas";
import type { AssetPickerTab } from "@/features/assets";
import {
    canvasInteractionMachine,
    readCanvasInteractionState,
    type CanvasInteractionContext,
    type CanvasInteractionEvent,
    type CanvasInteractionMode,
} from "@/features/canvas/interaction/interaction-machine";
import type {
    CanvasAssistantReference,
    CanvasConnection,
    CanvasPendingAgentRequest,
    ConnectionHandle,
    ContextMenuState,
    InsertAssetPayload,
    Position,
    SelectionBox,
    ViewportTransform,
} from "@/shared/types/canvas";
import type { CanvasAlignmentContext } from "../../utils/canvas-alignment";
import { readCanvasHideNodeConnections } from "../../utils/canvas-connection-visibility";
import type { CanvasConnectionApproach } from "@/features/canvas/lib/canvas-connection-tilt";
import type { CanvasNodeStackOrder } from "@/features/canvas/lib/canvas-node-stack-order";
import type { CanvasFloatingNavTab } from "../../components/canvas-floating-nav";
import type { PendingPanoramaImport } from "../use-canvas-file-node-upload";
import type { PendingConnectionCreate } from "@/features/canvas/connection/draft";

type InteractionActor = ActorRefFrom<typeof canvasInteractionMachine>;

function resolveStateAction<T>(action: SetStateAction<T>, current: T): T {
    return typeof action === "function" ? (action as (prev: T) => T)(current) : action;
}

type UseCanvasUiStoreOptions = {
    onLeavePendingConnectionMenu?: () => void;
};

/** 画布选择/UI 面板域：选择集、视口交互、侧栏/工具栏/悬浮面板、xstate 互斥交互模态与指针引用同步。 */
export function useCanvasUiStore(options?: UseCanvasUiStoreOptions) {
    const containerRef = useRef<HTMLDivElement>(null);
    const imageInputRef = useRef<HTMLInputElement>(null);
    const assetInsertPositionRef = useRef<Position | null>(null);
    const assetLinkTargetNodeIdRef = useRef<string | null>(null);
    const draggedAssetPayloadRef = useRef<InsertAssetPayload | null>(null);
    const uploadTargetRef = useRef<{ nodeId?: string; position?: Position } | null>(null);
    const rafRef = useRef<number | null>(null);
    const uploadingMediaNodeIdsRef = useRef(new Set<string>());
    const uploadingImageNodeIdsRef = useRef(new Set<string>());
    const nodeDraggingRef = useRef(false);
    const alignmentContextRef = useRef<CanvasAlignmentContext | null>(null);
    const dragRef = useRef<{
        isDraggingNode: boolean;
        hasMoved: boolean;
        startX: number;
        startY: number;
        initialSelectedNodes: { id: string; x: number; y: number }[];
        clickedGroupId: string | null;
    }>({
        isDraggingNode: false,
        hasMoved: false,
        clickedGroupId: null,
        startX: 0,
        startY: 0,
        initialSelectedNodes: [],
    });

    // 当 xstate 从 pendingConnectionMenu 离开到任意其他状态时，统一触发清理回调释放外部手势租约（如 connection-menu）。
    const optionLeavePendingMenuRef = useRef(options?.onLeavePendingConnectionMenu);
    const leavePendingMenuHandlersRef = useRef(new Set<() => void>());
    useLayoutEffect(() => {
        optionLeavePendingMenuRef.current = options?.onLeavePendingConnectionMenu;
    }, [options?.onLeavePendingConnectionMenu]);

    const registerPendingConnectionMenuLeaveHandler = useCallback((handler: () => void) => {
        leavePendingMenuHandlersRef.current.add(handler);
        return () => {
            leavePendingMenuHandlersRef.current.delete(handler);
        };
    }, []);

    // React StrictMode 会执行「挂载 -> cleanup 停机 -> 二次挂载」；
    // 通过检查 snapshot.status === "active" 按需重建已停止的 actor，绝不向已停机 actor 发送事件。
    const interactionActorRef = useRef<InteractionActor | null>(null);
    const ensureInteractionActor = useCallback((): InteractionActor => {
        const current = interactionActorRef.current;
        if (current && current.getSnapshot().status === "active") return current;
        const next = createActor(canvasInteractionMachine).start();
        let prevMode: CanvasInteractionMode = readCanvasInteractionState(next.getSnapshot()).interactionMode;
        next.subscribe((snapshot) => {
            const nextMode = readCanvasInteractionState(snapshot).interactionMode;
            const leftPendingMenu = prevMode === "pendingConnectionMenu" && nextMode !== "pendingConnectionMenu";
            prevMode = nextMode;
            if (!leftPendingMenu) return;
            optionLeavePendingMenuRef.current?.();
            for (const handler of [...leavePendingMenuHandlersRef.current]) {
                handler();
            }
        });
        interactionActorRef.current = next;
        return next;
    }, []);

    useEffect(() => {
        const actor = ensureInteractionActor();
        return () => {
            actor.stop();
            if (interactionActorRef.current === actor) interactionActorRef.current = null;
        };
    }, [ensureInteractionActor]);

    const subscribeInteraction = useCallback(
        (listener: () => void) => {
            const subscription = ensureInteractionActor().subscribe(listener);
            return () => subscription.unsubscribe();
        },
        [ensureInteractionActor],
    );
    const getInteractionSnapshot = useCallback(
        () => ensureInteractionActor().getSnapshot(),
        [ensureInteractionActor],
    );
    const interactionSnapshot = useSyncExternalStore(
        subscribeInteraction,
        getInteractionSnapshot,
        getInteractionSnapshot,
    );
    const interaction = readCanvasInteractionState(interactionSnapshot);
    const interactionMode: CanvasInteractionMode = interaction.interactionMode;

    const readInteractionContextField = useCallback(
        <K extends keyof CanvasInteractionContext>(key: K): CanvasInteractionContext[K] =>
            ensureInteractionActor().getSnapshot().context[key],
        [ensureInteractionActor],
    );
    const sendInteraction = useCallback(
        (event: CanvasInteractionEvent) => {
            ensureInteractionActor().send(event);
        },
        [ensureInteractionActor],
    );

    const setConnectingParams = useCallback(
        (value: ConnectionHandle | null, reconnectingConnectionId: string | null = null) => {
            const snapshot = ensureInteractionActor().getSnapshot();
            if (
                Object.is(value, snapshot.context.connectingParams) &&
                (value === null ? snapshot.context.reconnectingConnectionId === null : reconnectingConnectionId === snapshot.context.reconnectingConnectionId)
            ) {
                return;
            }
            sendInteraction({
                type: "SET_CONNECTING",
                value,
                reconnectingConnectionId: value ? reconnectingConnectionId : null,
            });
        },
        [ensureInteractionActor, sendInteraction],
    );
    const setConnectionTargetNodeId: Dispatch<SetStateAction<string | null>> = useCallback(
        (action) => {
            const current = readInteractionContextField("connectionTargetNodeId");
            const next = resolveStateAction(action, current);
            if (Object.is(next, current)) return;
            sendInteraction({ type: "SET_CONNECTION_TARGET", nodeId: next });
        },
        [readInteractionContextField, sendInteraction],
    );
    const setConnectionApproach: Dispatch<SetStateAction<CanvasConnectionApproach>> = useCallback(
        (action) => {
            const current = readInteractionContextField("connectionApproach");
            const next = resolveStateAction(action, current);
            if (Object.is(next, current)) return;
            sendInteraction({ type: "SET_CONNECTION_APPROACH", value: next });
        },
        [readInteractionContextField, sendInteraction],
    );
    const setPendingConnectionCreate: Dispatch<SetStateAction<PendingConnectionCreate | null>> = useCallback(
        (action) => {
            const current = readInteractionContextField("pendingConnectionCreate");
            const next = resolveStateAction(action, current);
            if (Object.is(next, current)) return;
            sendInteraction({ type: "SET_PENDING_CONNECTION_CREATE", value: next });
        },
        [readInteractionContextField, sendInteraction],
    );
    const setSelectionBox: Dispatch<SetStateAction<SelectionBox | null>> = useCallback(
        (action) => {
            const current = readInteractionContextField("selectionBox");
            const next = resolveStateAction(action, current);
            if (Object.is(next, current)) return;
            sendInteraction({ type: "SET_SELECTION_BOX", value: next });
        },
        [readInteractionContextField, sendInteraction],
    );
    const setContextMenu: Dispatch<SetStateAction<ContextMenuState | null>> = useCallback(
        (action) => {
            const current = readInteractionContextField("contextMenu");
            const next = resolveStateAction(action, current);
            if (Object.is(next, current)) return;
            sendInteraction({ type: "SET_CONTEXT_MENU", value: next });
        },
        [readInteractionContextField, sendInteraction],
    );
    const setNodeCreatePosition: Dispatch<SetStateAction<Position | null>> = useCallback(
        (action) => {
            const current = readInteractionContextField("nodeCreatePosition");
            const next = resolveStateAction(action, current);
            if (Object.is(next, current)) return;
            sendInteraction({ type: "SET_NODE_CREATE_POSITION", value: next });
        },
        [readInteractionContextField, sendInteraction],
    );
    const setIsNodeDragging: Dispatch<SetStateAction<boolean>> = useCallback(
        (action) => {
            const current = readCanvasInteractionState(ensureInteractionActor().getSnapshot()).isNodeDragging;
            const next = resolveStateAction(action, current);
            if (Object.is(next, current)) return;
            sendInteraction({ type: "SET_NODE_DRAGGING", active: next });
        },
        [ensureInteractionActor, sendInteraction],
    );
    const setDropTargetGroupId: Dispatch<SetStateAction<string | null>> = useCallback(
        (action) => {
            const current = readInteractionContextField("dropTargetGroupId");
            const next = resolveStateAction(action, current);
            if (Object.is(next, current)) return;
            sendInteraction({ type: "SET_DROP_TARGET_GROUP", groupId: next });
        },
        [readInteractionContextField, sendInteraction],
    );
    const setReferencePickerNodeId: Dispatch<SetStateAction<string | null>> = useCallback(
        (action) => {
            const current = readInteractionContextField("referencePickerNodeId");
            const next = resolveStateAction(action, current);
            if (Object.is(next, current)) return;
            sendInteraction({ type: "SET_REFERENCE_PICKER", nodeId: next });
        },
        [readInteractionContextField, sendInteraction],
    );
    const setBatchConnectActive: Dispatch<SetStateAction<boolean>> = useCallback(
        (action) => {
            const current = readCanvasInteractionState(ensureInteractionActor().getSnapshot()).batchConnectActive;
            const next = resolveStateAction(action, current);
            if (Object.is(next, current)) return;
            sendInteraction({ type: "SET_BATCH_CONNECT", active: next });
        },
        [ensureInteractionActor, sendInteraction],
    );
    const cancelInteractionMode = useCallback(() => {
        sendInteraction({ type: "CANCEL_INTERACTION" });
    }, [sendInteraction]);

    const [initialAgentRequest, setInitialAgentRequest] = useState<{ prompt: CanvasPendingAgentRequest["prompt"]; references: CanvasAssistantReference[]; pinnedSkillIds: CanvasPendingAgentRequest["pinnedSkillIds"] } | null>(null);
    const [viewport, setViewport] = useState<ViewportTransform>({ x: 0, y: 0, k: 1 });
    const [canvasTool, setCanvasTool] = useState<"select" | "pan">("select");
    const [size, setSize] = useState({ width: 1200, height: 720 });
    const [miniMapOpen, setMiniMapOpen] = useState(true);
    const [selectedNodeIds, setSelectedNodeIds] = useState<Set<string>>(new Set());
    const [nodeStackOrder, setNodeStackOrder] = useState<CanvasNodeStackOrder>([]);
    const [agentReferenceNodeClick, setAgentReferenceNodeClick] = useState<{
        nodeId: string | null;
        nodeIds?: string[];
        insertDirectly?: boolean;
        version: number;
    }>({ nodeId: null, version: 0 });
    const [selectedConnectionId, setSelectedConnectionId] = useState<string | null>(null);
    const [hoveredNodeId, setHoveredNodeId] = useState<string | null>(null);
    const [hideNodeConnections, setHideNodeConnections] = useState(readCanvasHideNodeConnections);
    const [sidePanel, setSidePanel] = useState(() => DEFAULT_CANVAS_SIDE_PANEL);
    const [sidePanelTab, setSidePanelTab] = useState<CanvasFloatingNavTab>("canvas");
    const [shortcutsOpen, setShortcutsOpen] = useState(false);
    const [clearConfirmOpen, setClearConfirmOpen] = useState(false);
    const [assetPickerOpen, setAssetPickerOpen] = useState(false);
    const [assetPickerTab, setAssetPickerTab] = useState<AssetPickerTab>("my-assets");
    const [pendingPanoramaImport, setPendingPanoramaImport] = useState<PendingPanoramaImport | null>(null);
    const [toolbarNodeId, setToolbarNodeId] = useState<string | null>(null);
    const [nodeImageSettingsOpen, setNodeImageSettingsOpen] = useState(false);
    const [agentPanel, setAgentPanel] = useState(DEFAULT_CANVAS_AGENT_PANEL);
    const [assistantMounted, setAssistantMounted] = useState(false);
    const [collapsingBatchIds, setCollapsingBatchIds] = useState<Set<string>>(new Set());
    const [openingBatchIds, setOpeningBatchIds] = useState<Set<string>>(new Set());

    const connectionsRef = useRef<CanvasConnection[]>([]);
    const selectedNodeIdsRef = useRef(selectedNodeIds);
    const viewportRef = useRef(viewport);
    const selectionBoxRef = useRef(interaction.selectionBox);

    useLayoutEffect(() => {
        selectionBoxRef.current = interaction.selectionBox;
    }, [interaction.selectionBox]);

    return {
        containerRef,
        imageInputRef,
        assetInsertPositionRef,
        assetLinkTargetNodeIdRef,
        draggedAssetPayloadRef,
        uploadTargetRef,
        rafRef,
        uploadingMediaNodeIdsRef,
        uploadingImageNodeIdsRef,
        nodeDraggingRef,
        alignmentContextRef,
        dragRef,
        interactionMode,
        cancelInteractionMode,
        registerPendingConnectionMenuLeaveHandler,
        batchConnectActive: interaction.batchConnectActive,
        setBatchConnectActive,
        initialAgentRequest,
        setInitialAgentRequest,
        viewport,
        setViewport,
        canvasTool,
        setCanvasTool,
        size,
        setSize,
        miniMapOpen,
        setMiniMapOpen,
        selectedNodeIds,
        setSelectedNodeIds,
        nodeStackOrder,
        setNodeStackOrder,
        agentReferenceNodeClick,
        setAgentReferenceNodeClick,
        selectedConnectionId,
        setSelectedConnectionId,
        reconnectingConnectionId: interaction.reconnectingConnectionId,
        hoveredNodeId,
        setHoveredNodeId,
        connectingParams: interaction.connectingParams,
        setConnectingParams,
        connectionTargetNodeId: interaction.connectionTargetNodeId,
        setConnectionTargetNodeId,
        connectionApproach: interaction.connectionApproach,
        setConnectionApproach,
        pendingConnectionCreate: interaction.pendingConnectionCreate,
        setPendingConnectionCreate,
        selectionBox: interaction.selectionBox,
        setSelectionBox,
        contextMenu: interaction.contextMenu,
        setContextMenu,
        nodeCreatePosition: interaction.nodeCreatePosition,
        setNodeCreatePosition,
        hideNodeConnections,
        setHideNodeConnections,
        sidePanel,
        setSidePanel,
        sidePanelTab,
        setSidePanelTab,
        shortcutsOpen,
        setShortcutsOpen,
        clearConfirmOpen,
        setClearConfirmOpen,
        assetPickerOpen,
        setAssetPickerOpen,
        assetPickerTab,
        setAssetPickerTab,
        pendingPanoramaImport,
        setPendingPanoramaImport,
        toolbarNodeId,
        setToolbarNodeId,
        nodeImageSettingsOpen,
        setNodeImageSettingsOpen,
        agentPanel,
        setAgentPanel,
        assistantMounted,
        setAssistantMounted,
        collapsingBatchIds,
        setCollapsingBatchIds,
        openingBatchIds,
        setOpeningBatchIds,
        isNodeDragging: interaction.isNodeDragging,
        setIsNodeDragging,
        dropTargetGroupId: interaction.dropTargetGroupId,
        setDropTargetGroupId,
        referencePickerNodeId: interaction.referencePickerNodeId,
        setReferencePickerNodeId,
        connectionsRef,
        selectedNodeIdsRef,
        viewportRef,
        selectionBoxRef,
    } as const;
}

export type CanvasUiStore = ReturnType<typeof useCanvasUiStore>;
