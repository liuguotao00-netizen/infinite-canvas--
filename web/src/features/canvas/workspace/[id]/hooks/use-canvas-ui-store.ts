"use client";

import { useRef, useState } from "react";

import { DEFAULT_CANVAS_AGENT_PANEL, DEFAULT_CANVAS_SIDE_PANEL } from "@/features/canvas";
import type { AssetPickerTab } from "@/features/assets";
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
import type { CanvasAlignmentContext, CanvasAlignmentGuides } from "../../utils/canvas-alignment";
import { readCanvasHideNodeConnections } from "../../utils/canvas-connection-visibility";
import type { CanvasFloatingNavTab } from "../../components/canvas-floating-nav";
import type { PendingPanoramaImport } from "../use-canvas-file-node-upload";
import type { PendingConnectionCreate } from "../canvas-page-shared";

/** 画布选择/UI 面板域：选择集、视口交互、侧栏/工具栏/悬浮面板与指针引用同步。 */
export function useCanvasUiStore() {
    const containerRef = useRef<HTMLDivElement>(null);
    const imageInputRef = useRef<HTMLInputElement>(null);
    const assetInsertPositionRef = useRef<Position | null>(null);
    const draggedAssetPayloadRef = useRef<InsertAssetPayload | null>(null);
    const uploadTargetRef = useRef<{ nodeId?: string; position?: Position } | null>(null);
    const focusAnimationRef = useRef<number | null>(null);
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

    const [initialAgentRequest, setInitialAgentRequest] = useState<{ prompt: CanvasPendingAgentRequest["prompt"]; references: CanvasAssistantReference[]; skills: CanvasPendingAgentRequest["skills"] } | null>(null);
    const [viewport, setViewport] = useState<ViewportTransform>({ x: 0, y: 0, k: 1 });
    const [canvasTool, setCanvasTool] = useState<"select" | "pan">("select");
    const [size, setSize] = useState({ width: 1200, height: 720 });
    const [miniMapOpen, setMiniMapOpen] = useState(true);
    const [selectedNodeIds, setSelectedNodeIds] = useState<Set<string>>(new Set());
    const [agentReferenceNodeClick, setAgentReferenceNodeClick] = useState<{ nodeId: string | null; version: number }>({ nodeId: null, version: 0 });
    const [selectedConnectionId, setSelectedConnectionId] = useState<string | null>(null);
    const [hoveredNodeId, setHoveredNodeId] = useState<string | null>(null);
    const [connectingParams, setConnectingParams] = useState<ConnectionHandle | null>(null);
    const [connectionTargetNodeId, setConnectionTargetNodeId] = useState<string | null>(null);
    const [pendingConnectionCreate, setPendingConnectionCreate] = useState<PendingConnectionCreate | null>(null);
    const [mouseWorld, setMouseWorld] = useState<Position>({ x: 0, y: 0 });
    const [selectionBox, setSelectionBox] = useState<SelectionBox | null>(null);
    const [contextMenu, setContextMenu] = useState<ContextMenuState | null>(null);
    const [nodeCreatePosition, setNodeCreatePosition] = useState<Position | null>(null);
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
    const [isNodeDragging, setIsNodeDragging] = useState(false);
    const [dropTargetGroupId, setDropTargetGroupId] = useState<string | null>(null);
    const [alignmentGuides, setAlignmentGuides] = useState<CanvasAlignmentGuides>({});
    const [referencePickerNodeId, setReferencePickerNodeId] = useState<string | null>(null);

    const connectionsRef = useRef<CanvasConnection[]>([]);
    const selectedNodeIdsRef = useRef(selectedNodeIds);
    const viewportRef = useRef(viewport);
    const connectingParamsRef = useRef(connectingParams);
    const connectionTargetNodeIdRef = useRef(connectionTargetNodeId);
    const selectionBoxRef = useRef(selectionBox);
    const pendingConnectionCreateRef = useRef(pendingConnectionCreate);

    return {
        containerRef,
        imageInputRef,
        assetInsertPositionRef,
        draggedAssetPayloadRef,
        uploadTargetRef,
        focusAnimationRef,
        rafRef,
        uploadingMediaNodeIdsRef,
        uploadingImageNodeIdsRef,
        nodeDraggingRef,
        alignmentContextRef,
        dragRef,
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
        agentReferenceNodeClick,
        setAgentReferenceNodeClick,
        selectedConnectionId,
        setSelectedConnectionId,
        hoveredNodeId,
        setHoveredNodeId,
        connectingParams,
        setConnectingParams,
        connectionTargetNodeId,
        setConnectionTargetNodeId,
        pendingConnectionCreate,
        setPendingConnectionCreate,
        mouseWorld,
        setMouseWorld,
        selectionBox,
        setSelectionBox,
        contextMenu,
        setContextMenu,
        nodeCreatePosition,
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
        isNodeDragging,
        setIsNodeDragging,
        dropTargetGroupId,
        setDropTargetGroupId,
        alignmentGuides,
        setAlignmentGuides,
        referencePickerNodeId,
        setReferencePickerNodeId,
        connectionsRef,
        selectedNodeIdsRef,
        viewportRef,
        connectingParamsRef,
        connectionTargetNodeIdRef,
        selectionBoxRef,
        pendingConnectionCreateRef,
    } as const;
}

export type CanvasUiStore = ReturnType<typeof useCanvasUiStore>;
