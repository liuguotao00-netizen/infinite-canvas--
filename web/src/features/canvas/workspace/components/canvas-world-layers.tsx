import { memo, useCallback, useEffect, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent, type ReactNode, type RefObject } from "react";

import { ConnectionPath } from "./canvas-connections";
import { CanvasNode } from "./canvas-node";
import { CanvasNodeErrorBoundary } from "./canvas-node-error-boundary";
import { isHiddenBatchConnectionEndpoint } from "../utils/canvas-node-helpers";
import { getCanvasHiddenNodeIds } from "../utils/canvas-group";
import { isCanvasReferenceNode } from "../utils/canvas-resource-references";
import type { CanvasNodeRenderLOD } from "@/features/canvas/lib/canvas-node-lod";
import { CANVAS_CONNECTION_HIT_BLOCKER_SELECTOR, type CanvasConnectionStyle } from "@/features/canvas/lib/canvas-connection-geometry";
import type { CanvasConnectionApproach } from "@/features/canvas/lib/canvas-connection-tilt";
import { sortCanvasNodesByStackOrder, type CanvasNodeStackOrder } from "@/features/canvas/lib/canvas-node-stack-order";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import type { PanoramaFourViewItem } from "./canvas-panorama-viewer";
import { CanvasNodeType, type CanvasConnection, type CanvasGroupAccentColor, type CanvasGroupFolderStyle, type CanvasNodeData, type CanvasNodeMetadata, type ConnectionHandle, type Position } from "@/shared/types/canvas";

const EMPTY_NODES: CanvasNodeData[] = [];
const EMPTY_CONNECTIONS: CanvasConnection[] = [];
const EMPTY_MENTION_REFERENCES: CanvasResourceReference[] = [];
const CONNECTION_HOVER_BLOCKER_SELECTOR =
    `${CANVAS_CONNECTION_HIT_BLOCKER_SELECTOR},[data-resize-handle],[data-connection-create-menu],.ant-modal,.ant-popover,.ant-dropdown,[role='menu'],[role='dialog']`;

type CanvasWorldLayersProps = {
    projectId?: string;
    containerRef?: RefObject<HTMLDivElement | null>;
    nodes: CanvasNodeData[];
    visibleNodes: CanvasNodeData[];
    visibleNodeIds: ReadonlySet<string>;
    visibleConnections: CanvasConnection[];
    gestureNodes?: CanvasNodeData[];
    nodeById: Map<string, CanvasNodeData>;
    nodeRenderLODById: Map<string, CanvasNodeRenderLOD>;
    viewportScale: number;
    selectedNodeIds: ReadonlySet<string>;
    relatedNodeIds: ReadonlySet<string>;
    relatedConnectionIds: ReadonlySet<string>;
    activeNodeId: string | null;
    selectedConnectionId: string | null;
    hoveredConnectionId?: string | null;
    hitTestConnection?: (clientX: number, clientY: number) => string | null;
    connectionStyle?: CanvasConnectionStyle;
    reconnectingConnectionId?: string | null;
    connectionTargetNodeId: string | null;
    connectionApproach: CanvasConnectionApproach;
    nodeStackOrder: CanvasNodeStackOrder;
    connectingParams: ConnectionHandle | null;
    referencePickerNodeId: string | null;
    referenceConnectedNodeIds: ReadonlySet<string>;
    dialogNodeId: string | null;
    /** 当前打开面板节点的受控宽度覆盖（例如视频样片升成片精简模式 300px）。 */
    panelWidth?: number;
    /** 全屏预览打开时强制卸载主画布视频槽位，严格维持单解码器红线。 */
    fullscreenPreviewOpen?: boolean;
    selectionBoxActive: boolean;
    readOnly?: boolean;
    batchChildCountById: Map<string, number>;
    groupChildCountById: Map<string, number>;
    groupCoverNodesById?: Map<string, CanvasNodeData[]>;
    dropTargetGroupId: string | null;
    collapsingBatchIds: ReadonlySet<string>;
    openingBatchIds: ReadonlySet<string>;
    batchMotionById: Map<string, { x: number; y: number; index: number }>;
    showImageInfo: boolean;
    connectedNodesByNodeId?: Map<string, CanvasNodeData[]>;
    mentionReferencesByNodeId: Map<string, CanvasResourceReference[]>;
    nodeDragging: boolean;
    renderPanel: (node: CanvasNodeData) => ReactNode;
    renderNodeContent: (node: CanvasNodeData) => ReactNode;
    onSelectConnection: (connectionId: string) => void;
    onConnectionContextMenu: (event: ReactMouseEvent<SVGPathElement>, connection: CanvasConnection) => void;
    onReconnectStart?: (event: ReactPointerEvent<SVGCircleElement>, connection: CanvasConnection, movedEnd: "source" | "target") => void;
    onNodeMouseDown: (event: ReactPointerEvent, nodeId: string) => void;
    onNodeHoverStart: (nodeId: string) => void;
    onNodeHoverEnd: (nodeId: string) => void;
    onConnectStart: (event: ReactPointerEvent, nodeId: string, handleType: "source" | "target") => void;
    onNodeResize: (nodeId: string, width: number, height: number, position?: Position, loadedNode?: CanvasNodeData) => void;
    onNodeContentChange: (nodeId: string, content: string) => void;
    onUpdateNodeMetadata?: (nodeId: string, patch: Partial<CanvasNodeMetadata>) => void;
    onNodeTitleChange: (nodeId: string, title: string) => void;
    onToggleGroupCollapsed?: (groupId: string) => void;
    onOpenStackFocus?: (stackId: string) => void;
    onConvertNoteToText?: (noteId: string) => void;
    onChangeGroupAccentColor?: (groupId: string, color: CanvasGroupAccentColor) => void;
    onChangeGroupFolderStyle?: (groupId: string, style: CanvasGroupFolderStyle) => void;
    onToggleBatch: (nodeId: string) => void;
    onSetBatchPrimary: (node: CanvasNodeData) => void;
    onRetryNode: (node: CanvasNodeData) => void;
    onUploadNode: (node: CanvasNodeData) => void;
    onViewImage: (node: CanvasNodeData) => void;
    onCapturePanoramaView?: (node: CanvasNodeData, blob: Blob) => void | Promise<void>;
    onExportPanoramaFourViews?: (node: CanvasNodeData, views: PanoramaFourViewItem[]) => void | Promise<void>;
    onOpenMediaVersions: (node: CanvasNodeData) => void;
    onOpenTextEditor: (node: CanvasNodeData) => void;
    onEditAnchorCard?: (node: CanvasNodeData) => void;
    anchorCardRemoteRevisions?: Readonly<Record<string, number>>;
    onSelectReference: (nodeId: string) => void;
    onNodeContextMenu: (event: ReactMouseEvent, nodeId: string) => void;
    onRemoveNode?: (nodeId: string) => void;
};

/**
 * 画布世界层（连线活跃覆盖层 + 节点）：
 * - 静态普通连线全由 Leafer 图形层绘制，悬停/点击/右键通过空间索引纯数学几何命中；
 * - SVG 仅挂载活跃子集（hovered / selected / reconnecting / related），常态 0 条连线 DOM，
 *   保留 100% 关联流光与端点重连手柄。
 */
function CanvasWorldLayersImpl(props: CanvasWorldLayersProps) {
    const {
        projectId,
        containerRef,
        nodes,
        visibleNodes,
        visibleNodeIds,
        visibleConnections,
        gestureNodes = EMPTY_NODES,
        nodeById,
        nodeRenderLODById,
        viewportScale,
        selectedNodeIds,
        relatedNodeIds,
        relatedConnectionIds,
        activeNodeId,
        selectedConnectionId,
        hoveredConnectionId: controlledHoveredConnectionId,
        hitTestConnection,
        connectionStyle = "bezier",
        reconnectingConnectionId = null,
        connectionTargetNodeId,
        connectionApproach,
        nodeStackOrder,
        connectingParams,
        referencePickerNodeId,
        referenceConnectedNodeIds,
        dialogNodeId,
        fullscreenPreviewOpen = false,
        selectionBoxActive,
        readOnly = false,
        batchChildCountById,
        groupChildCountById,
        groupCoverNodesById,
        dropTargetGroupId,
        collapsingBatchIds,
        openingBatchIds,
        batchMotionById,
        showImageInfo,
        connectedNodesByNodeId,
        mentionReferencesByNodeId,
        nodeDragging,
    } = props;

    // 回调 ref：保证传给 CanvasNode 的 handler 身份稳定，同时始终调用最新 props 实现，避免击穿 React.memo。
    const handlersRef = useRef(props);
    handlersRef.current = props;

    const handleSelectConnection = useCallback((connectionId: string) => handlersRef.current.onSelectConnection(connectionId), []);
    const handleConnectionContextMenu = useCallback((event: ReactMouseEvent<SVGPathElement>, connection: CanvasConnection) => handlersRef.current.onConnectionContextMenu(event, connection), []);
    const handleReconnectStart = useCallback(
        (event: ReactPointerEvent<SVGCircleElement>, connection: CanvasConnection, movedEnd: "source" | "target") =>
            handlersRef.current.onReconnectStart?.(event, connection, movedEnd),
        [],
    );
    const handleNodeMouseDown = useCallback((event: ReactPointerEvent, nodeId: string) => handlersRef.current.onNodeMouseDown(event, nodeId), []);
    const handleNodeHoverStart = useCallback((nodeId: string) => {
        if (handlersRef.current.nodeDragging) return;
        handlersRef.current.onNodeHoverStart(nodeId);
    }, []);
    const handleNodeHoverEnd = useCallback((nodeId: string) => handlersRef.current.onNodeHoverEnd(nodeId), []);
    const handleConnectStart = useCallback((event: ReactPointerEvent, nodeId: string, handleType: "source" | "target") => handlersRef.current.onConnectStart(event, nodeId, handleType), []);
    const handleNodeResize = useCallback((nodeId: string, width: number, height: number, position?: Position, loadedNode?: CanvasNodeData) => handlersRef.current.onNodeResize(nodeId, width, height, position, loadedNode), []);
    const handleNodeContentChange = useCallback((nodeId: string, content: string) => handlersRef.current.onNodeContentChange(nodeId, content), []);
    const handleUpdateNodeMetadata = useCallback(
        (nodeId: string, patch: Partial<CanvasNodeMetadata>) => handlersRef.current.onUpdateNodeMetadata?.(nodeId, patch),
        [],
    );
    const handleNodeTitleChange = useCallback((nodeId: string, title: string) => handlersRef.current.onNodeTitleChange(nodeId, title), []);
    const handleToggleGroupCollapsed = useCallback((groupId: string) => handlersRef.current.onToggleGroupCollapsed?.(groupId), []);
    const handleOpenStackFocus = useCallback((stackId: string) => handlersRef.current.onOpenStackFocus?.(stackId), []);
    const handleConvertNoteToText = useCallback((noteId: string) => handlersRef.current.onConvertNoteToText?.(noteId), []);
    const handleChangeGroupAccentColor = useCallback((groupId: string, color: CanvasGroupAccentColor) => handlersRef.current.onChangeGroupAccentColor?.(groupId, color), []);
    const handleChangeGroupFolderStyle = useCallback((groupId: string, style: CanvasGroupFolderStyle) => handlersRef.current.onChangeGroupFolderStyle?.(groupId, style), []);
    const handleToggleBatch = useCallback((nodeId: string) => handlersRef.current.onToggleBatch(nodeId), []);
    const handleSetBatchPrimary = useCallback((node: CanvasNodeData) => handlersRef.current.onSetBatchPrimary(node), []);
    const handleRetryNode = useCallback((node: CanvasNodeData) => handlersRef.current.onRetryNode(node), []);
    const handleUploadNode = useCallback((node: CanvasNodeData) => handlersRef.current.onUploadNode(node), []);
    const handleViewImage = useCallback((node: CanvasNodeData) => {
        setActiveVideoNodeId(null);
        handlersRef.current.onViewImage(node);
    }, []);
    const handleCapturePanoramaView = useCallback((node: CanvasNodeData, blob: Blob) => handlersRef.current.onCapturePanoramaView?.(node, blob), []);
    const handleExportPanoramaFourViews = useCallback((node: CanvasNodeData, views: PanoramaFourViewItem[]) => handlersRef.current.onExportPanoramaFourViews?.(node, views), []);
    const handleOpenMediaVersions = useCallback((node: CanvasNodeData) => handlersRef.current.onOpenMediaVersions(node), []);
    const handleOpenTextEditor = useCallback((node: CanvasNodeData) => handlersRef.current.onOpenTextEditor(node), []);
    const handleEditAnchorCard = useCallback((node: CanvasNodeData) => handlersRef.current.onEditAnchorCard?.(node), []);
    const handleSelectReference = useCallback((nodeId: string) => handlersRef.current.onSelectReference(nodeId), []);
    const handleNodeContextMenu = useCallback((event: ReactMouseEvent, nodeId: string) => handlersRef.current.onNodeContextMenu(event, nodeId), []);
    const handleRemoveNode = useCallback((nodeId: string) => handlersRef.current.onRemoveNode?.(nodeId), []);

    const hiddenNodeIds = useMemo(() => getCanvasHiddenNodeIds(nodes, collapsingBatchIds), [collapsingBatchIds, nodes]);
    const strictHiddenNodeIds = useMemo(() => getCanvasHiddenNodeIds(nodes), [nodes]);
    const hoverSuspended = readOnly || nodeDragging || Boolean(connectingParams) || selectionBoxActive || Boolean(reconnectingConnectionId);
    const [internalHoveredConnectionId, setInternalHoveredConnectionId] = useState<string | null>(null);
    const activeHoveredConnectionId = hoverSuspended
        ? null
        : (controlledHoveredConnectionId !== undefined ? controlledHoveredConnectionId : internalHoveredConnectionId);

    // rAF 节流连线悬停数学几何命中：节点/控件/平移/拖拽期间自动跳过，平时 0 次无效重渲染。
    useEffect(() => {
        const container = containerRef?.current;
        if (!container || !hitTestConnection || controlledHoveredConnectionId !== undefined || hoverSuspended) {
            setInternalHoveredConnectionId(null);
            return;
        }
        let rafId: number | null = null;
        let pendingPoint: { x: number; y: number } | null = null;

        const cancelPending = () => {
            if (rafId !== null) {
                cancelAnimationFrame(rafId);
                rafId = null;
            }
            pendingPoint = null;
        };

        const handlePointerMove = (event: PointerEvent) => {
            if (
                event.buttons !== 0 ||
                container.dataset.canvasViewportInteracting === "true" ||
                container.dataset.canvasNodeDragging === "true"
            ) {
                cancelPending();
                setInternalHoveredConnectionId((current) => (current === null ? current : null));
                return;
            }
            const target = event.target instanceof Element ? event.target : null;
            const reconnectHandle = target?.closest<HTMLElement>("[data-connection-reconnect-handle]");
            if (reconnectHandle) {
                // 指针移到重连手柄上时保持该边激活，避免卸载正在操作的重连手柄。
                cancelPending();
                const handleConnId = reconnectHandle.dataset.connectionId || null;
                if (handleConnId) {
                    setInternalHoveredConnectionId((current) => (current === handleConnId ? current : handleConnId));
                }
                return;
            }
            if (target?.closest(CONNECTION_HOVER_BLOCKER_SELECTOR)) {
                cancelPending();
                setInternalHoveredConnectionId((current) => (current === null ? current : null));
                return;
            }
            pendingPoint = { x: event.clientX, y: event.clientY };
            if (rafId !== null) return;
            rafId = requestAnimationFrame(() => {
                rafId = null;
                const sample = pendingPoint;
                pendingPoint = null;
                if (!sample) return;
                const hitId = handlersRef.current.hitTestConnection?.(sample.x, sample.y) ?? null;
                setInternalHoveredConnectionId((current) => (current === hitId ? current : hitId));
            });
        };

        const handlePointerLeave = () => {
            cancelPending();
            setInternalHoveredConnectionId((current) => (current === null ? current : null));
        };

        container.addEventListener("pointermove", handlePointerMove);
        container.addEventListener("pointerleave", handlePointerLeave);
        return () => {
            cancelPending();
            container.removeEventListener("pointermove", handlePointerMove);
            container.removeEventListener("pointerleave", handlePointerLeave);
        };
    }, [containerRef, controlledHoveredConnectionId, hitTestConnection, hoverSuspended]);

    // 悬停命中连线时通过容器 data 属性切换 pointer 手型，避免触发外层 InfiniteCanvas 重渲染。
    useEffect(() => {
        const container = containerRef?.current;
        if (!container) return;
        if (activeHoveredConnectionId) container.dataset.canvasConnectionHover = "true";
        else delete container.dataset.canvasConnectionHover;
        return () => {
            delete container.dataset.canvasConnectionHover;
        };
    }, [activeHoveredConnectionId, containerRef]);

    // 单实例主画布视频激活槽位：全画布恒定最多 1 个视频节点挂载 <video> 解码器。
    const [activeVideoNodeId, setActiveVideoNodeId] = useState<string | null>(null);
    const handleActivateVideo = useCallback((nodeId: string) => {
        setActiveVideoNodeId(nodeId);
    }, []);
    const handleDeactivateVideo = useCallback((nodeId: string) => {
        setActiveVideoNodeId((current) => (current === nodeId ? null : current));
    }, []);

    useEffect(() => {
        if (fullscreenPreviewOpen) {
            setActiveVideoNodeId(null);
            return;
        }
        if (!activeVideoNodeId) return;
        if (!nodeById.has(activeVideoNodeId) || strictHiddenNodeIds.has(activeVideoNodeId)) {
            setActiveVideoNodeId(null);
        }
    }, [activeVideoNodeId, fullscreenPreviewOpen, nodeById, strictHiddenNodeIds]);

    const renderedNodes = useMemo(() => {
        const merged = gestureNodes.length ? [...visibleNodes, ...gestureNodes.filter((node) => !visibleNodeIds.has(node.id))] : visibleNodes;
        const nodesToRender = hiddenNodeIds.size ? merged.filter((node) => !hiddenNodeIds.has(node.id)) : merged;
        const groups = nodesToRender.filter((node) => node.type === CanvasNodeType.Group);
        const regular = nodesToRender.filter((node) => node.type !== CanvasNodeType.Group);
        return [...groups, ...sortCanvasNodesByStackOrder(regular, nodeStackOrder)];
    }, [gestureNodes, hiddenNodeIds, nodeStackOrder, visibleNodeIds, visibleNodes]);
    const gestureIds = useMemo(() => (gestureNodes.length ? new Set(gestureNodes.map((node) => node.id)) : null), [gestureNodes]);

    const activeOverlayConnections = useMemo(() => {
        if (
            !activeHoveredConnectionId &&
            !selectedConnectionId &&
            !reconnectingConnectionId &&
            relatedConnectionIds.size === 0
        ) {
            return EMPTY_CONNECTIONS;
        }
        return visibleConnections.filter((connection) => {
            if (
                connection.id !== activeHoveredConnectionId &&
                connection.id !== selectedConnectionId &&
                connection.id !== reconnectingConnectionId &&
                !relatedConnectionIds.has(connection.id)
            ) {
                return false;
            }
            if (strictHiddenNodeIds.has(connection.fromNodeId) || strictHiddenNodeIds.has(connection.toNodeId)) return false;
            const from = nodeById.get(connection.fromNodeId);
            const to = nodeById.get(connection.toNodeId);
            return Boolean(from && to && !isHiddenBatchConnectionEndpoint(from, nodes) && !isHiddenBatchConnectionEndpoint(to, nodes));
        });
    }, [
        activeHoveredConnectionId,
        nodeById,
        nodes,
        reconnectingConnectionId,
        relatedConnectionIds,
        selectedConnectionId,
        strictHiddenNodeIds,
        visibleConnections,
    ]);

    return (
        <>
            <svg className="absolute left-0 top-0 h-[10000px] w-[10000px] overflow-visible" style={{ pointerEvents: "none", transform: "translateZ(0)", zIndex: 6 }}>
                {activeOverlayConnections.map((connection) => {
                    const from = nodeById.get(connection.fromNodeId);
                    const to = nodeById.get(connection.toNodeId);
                    if (!from || !to) return null;
                    return (
                        <ConnectionPath
                            key={connection.id}
                            connection={connection}
                            from={from}
                            to={to}
                            active={
                                activeHoveredConnectionId === connection.id ||
                                selectedConnectionId === connection.id ||
                                relatedConnectionIds.has(connection.id)
                            }
                            connectionStyle={connectionStyle}
                            reconnecting={reconnectingConnectionId === connection.id}
                            readOnly={readOnly}
                            visualMode="hover-only"
                            hideVisual={nodeDragging}
                            onSelect={handleSelectConnection}
                            onContextMenu={handleConnectionContextMenu}
                            onReconnectStart={props.onReconnectStart ? handleReconnectStart : undefined}
                        />
                    );
                })}
            </svg>
            {renderedNodes.map((node) => (
                <CanvasNodeErrorBoundary
                    key={node.id}
                    node={node}
                    projectId={projectId}
                    readOnly={readOnly}
                    onRemoveNode={props.onRemoveNode ? handleRemoveNode : undefined}
                >
                    <CanvasNode
                        data={node}
                        scale={viewportScale}
                        renderLOD={gestureIds?.has(node.id) ? "preview" : nodeRenderLODById.get(node.id) || "full"}
                        mediaActive={!fullscreenPreviewOpen && activeVideoNodeId === node.id}
                        onMediaPlayRequest={handleActivateVideo}
                        onMediaDeactivate={handleDeactivateVideo}
                        isSelected={selectedNodeIds.has(node.id)}
                        isRelated={relatedNodeIds.has(node.id)}
                        isFocusRelated={activeNodeId === node.id}
                        isConnectionTarget={connectionTargetNodeId === node.id}
                        connectionApproach={connectionTargetNodeId === node.id ? connectionApproach?.point : undefined}
                        isConnecting={Boolean(connectingParams)}
                        referenceSelectionState={!referencePickerNodeId ? undefined : node.id === referencePickerNodeId ? "target" : referenceConnectedNodeIds.has(node.id) || !isCanvasReferenceNode(node) ? "disabled" : "available"}
                        readOnly={readOnly}
                        showPanel={dialogNodeId === node.id && !selectionBoxActive && !nodeDragging}
                        panelWidth={dialogNodeId === node.id ? props.panelWidth : undefined}
                        batchCount={batchChildCountById.get(node.id) || 0}
                        groupChildCount={groupChildCountById.get(node.id) || 0}
                        groupCoverNodes={groupCoverNodesById?.get(node.id) ?? EMPTY_NODES}
                        isGroupDropTarget={dropTargetGroupId === node.id}
                        batchExpanded={Boolean(node.metadata?.imageBatchExpanded)}
                        batchClosing={Boolean(node.metadata?.batchRootId && collapsingBatchIds.has(node.metadata.batchRootId))}
                        batchOpening={openingBatchIds.has(node.id)}
                        batchRecovering={collapsingBatchIds.has(node.id)}
                        batchMotion={batchMotionById.get(node.id)}
                        showImageInfo={showImageInfo}
                        connectedNodes={connectedNodesByNodeId?.get(node.id) ?? EMPTY_NODES}
                        mentionReferences={mentionReferencesByNodeId.get(node.id) ?? EMPTY_MENTION_REFERENCES}
                        renderPanel={props.renderPanel}
                        renderNodeContent={props.renderNodeContent}
                        onMouseDown={handleNodeMouseDown}
                        onHoverStart={handleNodeHoverStart}
                        onHoverEnd={handleNodeHoverEnd}
                        onConnectStart={handleConnectStart}
                        onResize={handleNodeResize}
                        onContentChange={handleNodeContentChange}
                        onUpdateNodeMetadata={props.onUpdateNodeMetadata ? handleUpdateNodeMetadata : undefined}
                        onTitleChange={handleNodeTitleChange}
                        onToggleGroupCollapsed={handleToggleGroupCollapsed}
                        onOpenStackFocus={props.onOpenStackFocus ? handleOpenStackFocus : undefined}
                        onConvertNoteToText={props.onConvertNoteToText ? handleConvertNoteToText : undefined}
                        onChangeGroupAccentColor={handleChangeGroupAccentColor}
                        onChangeGroupFolderStyle={props.onChangeGroupFolderStyle ? handleChangeGroupFolderStyle : undefined}
                        onToggleBatch={handleToggleBatch}
                        onSetBatchPrimary={handleSetBatchPrimary}
                        onRetry={handleRetryNode}
                        onUpload={handleUploadNode}
                        onViewImage={handleViewImage}
                        onCapturePanoramaView={props.onCapturePanoramaView ? handleCapturePanoramaView : undefined}
                        onExportPanoramaFourViews={props.onExportPanoramaFourViews ? handleExportPanoramaFourViews : undefined}
                        onOpenMediaVersions={handleOpenMediaVersions}
                        onOpenTextEditor={handleOpenTextEditor}
                        onEditAnchorCard={props.onEditAnchorCard ? handleEditAnchorCard : undefined}
                        anchorCardRemoteRevision={
                            node.metadata?.sourceCardId
                                ? props.anchorCardRemoteRevisions?.[node.metadata.sourceCardId]
                                : undefined
                        }
                        onSelectReference={handleSelectReference}
                        onContextMenu={handleNodeContextMenu}
                    />
                </CanvasNodeErrorBoundary>
            ))}
        </>
    );
}

export const CanvasWorldLayers = memo(CanvasWorldLayersImpl);
