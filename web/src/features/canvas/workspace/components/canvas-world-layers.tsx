import { memo, useCallback, useMemo, useRef, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent, type ReactNode } from "react";

import { ConnectionPath } from "./canvas-connections";
import { CanvasNode } from "./canvas-node";
import { isHiddenBatchConnectionEndpoint } from "../utils/canvas-node-helpers";
import { isCanvasReferenceNode } from "../utils/canvas-resource-references";
import type { CanvasNodeRenderLOD } from "@/features/canvas/lib/canvas-node-lod";
import type { CanvasConnectionApproach } from "@/features/canvas/lib/canvas-connection-tilt";
import { sortCanvasNodesByStackOrder, type CanvasNodeStackOrder } from "@/features/canvas/lib/canvas-node-stack-order";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type ConnectionHandle, type Position } from "@/shared/types/canvas";

const EMPTY_NODES: CanvasNodeData[] = [];
const EMPTY_MENTION_REFERENCES: CanvasResourceReference[] = [];
const EMPTY_STRING_SET: ReadonlySet<string> = new Set();

type CanvasWorldLayersProps = {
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
    connectionTargetNodeId: string | null;
    connectionApproach: CanvasConnectionApproach;
    nodeStackOrder: CanvasNodeStackOrder;
    connectingParams: ConnectionHandle | null;
    referencePickerNodeId: string | null;
    referenceConnectedNodeIds: ReadonlySet<string>;
    dialogNodeId: string | null;
    selectionBoxActive: boolean;
    readOnly?: boolean;
    batchChildCountById: Map<string, number>;
    groupChildCountById: Map<string, number>;
    dropTargetGroupId: string | null;
    collapsingBatchIds: ReadonlySet<string>;
    openingBatchIds: ReadonlySet<string>;
    batchMotionById: Map<string, { x: number; y: number; index: number }>;
    showImageInfo: boolean;
    mentionReferencesByNodeId: Map<string, CanvasResourceReference[]>;
    nodeDragging: boolean;
    convertingDraftTaskIds?: ReadonlySet<string>;
    renderPanel: (node: CanvasNodeData) => ReactNode;
    renderNodeContent: (node: CanvasNodeData) => ReactNode;
    onSelectConnection: (connectionId: string) => void;
    onConnectionContextMenu: (event: ReactMouseEvent<SVGPathElement>, connection: CanvasConnection) => void;
    onNodeMouseDown: (event: ReactPointerEvent, nodeId: string) => void;
    onNodeHoverStart: (nodeId: string) => void;
    onNodeHoverEnd: (nodeId: string) => void;
    onConnectStart: (event: ReactPointerEvent, nodeId: string, handleType: "source" | "target") => void;
    onNodeResize: (nodeId: string, width: number, height: number, position?: Position, loadedNode?: CanvasNodeData) => void;
    onNodeContentChange: (nodeId: string, content: string) => void;
    onNodeTitleChange: (nodeId: string, title: string) => void;
    onToggleBatch: (nodeId: string) => void;
    onSetBatchPrimary: (node: CanvasNodeData) => void;
    onRetryNode: (node: CanvasNodeData) => void;
    onUploadNode: (node: CanvasNodeData) => void;
    canConvertDraft: (node: CanvasNodeData) => boolean;
    onConvertDraft: (node: CanvasNodeData) => Promise<void>;
    onViewImage: (node: CanvasNodeData) => void;
    onOpenMediaVersions: (node: CanvasNodeData) => void;
    onOpenTextEditor: (node: CanvasNodeData) => void;
    onSelectReference: (nodeId: string) => void;
    onNodeContextMenu: (event: ReactMouseEvent, nodeId: string) => void;
};

/**
 * 画布世界层（连线 + 节点）：
 * 节点拖动期间由 viewport/live 直接写 DOM translate，由 Leafer 图形层同步受影响连线；
 * 静态 SVG 只保留命中路径并隐藏视觉描边，不逐帧重算全部连线。
 */
function CanvasWorldLayersImpl(props: CanvasWorldLayersProps) {
    const {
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
        connectionTargetNodeId,
        connectionApproach,
        nodeStackOrder,
        connectingParams,
        referencePickerNodeId,
        referenceConnectedNodeIds,
        dialogNodeId,
        selectionBoxActive,
        readOnly = false,
        batchChildCountById,
        groupChildCountById,
        dropTargetGroupId,
        collapsingBatchIds,
        openingBatchIds,
        batchMotionById,
        showImageInfo,
        mentionReferencesByNodeId,
        nodeDragging,
        convertingDraftTaskIds = EMPTY_STRING_SET,
        canConvertDraft,
    } = props;

    // 回调 ref：保证传给 CanvasNode 的 handler 身份稳定，同时始终调用最新 props 实现，避免击穿 React.memo。
    const handlersRef = useRef(props);
    handlersRef.current = props;

    const handleSelectConnection = useCallback((connectionId: string) => handlersRef.current.onSelectConnection(connectionId), []);
    const handleConnectionContextMenu = useCallback((event: ReactMouseEvent<SVGPathElement>, connection: CanvasConnection) => handlersRef.current.onConnectionContextMenu(event, connection), []);
    const handleNodeMouseDown = useCallback((event: ReactPointerEvent, nodeId: string) => handlersRef.current.onNodeMouseDown(event, nodeId), []);
    const handleNodeHoverStart = useCallback((nodeId: string) => {
        if (handlersRef.current.nodeDragging) return;
        handlersRef.current.onNodeHoverStart(nodeId);
    }, []);
    const handleNodeHoverEnd = useCallback((nodeId: string) => handlersRef.current.onNodeHoverEnd(nodeId), []);
    const handleConnectStart = useCallback((event: ReactPointerEvent, nodeId: string, handleType: "source" | "target") => handlersRef.current.onConnectStart(event, nodeId, handleType), []);
    const handleNodeResize = useCallback((nodeId: string, width: number, height: number, position?: Position, loadedNode?: CanvasNodeData) => handlersRef.current.onNodeResize(nodeId, width, height, position, loadedNode), []);
    const handleNodeContentChange = useCallback((nodeId: string, content: string) => handlersRef.current.onNodeContentChange(nodeId, content), []);
    const handleNodeTitleChange = useCallback((nodeId: string, title: string) => handlersRef.current.onNodeTitleChange(nodeId, title), []);
    const handleToggleBatch = useCallback((nodeId: string) => handlersRef.current.onToggleBatch(nodeId), []);
    const handleSetBatchPrimary = useCallback((node: CanvasNodeData) => handlersRef.current.onSetBatchPrimary(node), []);
    const handleRetryNode = useCallback((node: CanvasNodeData) => handlersRef.current.onRetryNode(node), []);
    const handleUploadNode = useCallback((node: CanvasNodeData) => handlersRef.current.onUploadNode(node), []);
    const handleConvertDraft = useCallback((node: CanvasNodeData) => handlersRef.current.onConvertDraft(node), []);
    const handleViewImage = useCallback((node: CanvasNodeData) => handlersRef.current.onViewImage(node), []);
    const handleOpenMediaVersions = useCallback((node: CanvasNodeData) => handlersRef.current.onOpenMediaVersions(node), []);
    const handleOpenTextEditor = useCallback((node: CanvasNodeData) => handlersRef.current.onOpenTextEditor(node), []);
    const handleSelectReference = useCallback((nodeId: string) => handlersRef.current.onSelectReference(nodeId), []);
    const handleNodeContextMenu = useCallback((event: ReactMouseEvent, nodeId: string) => handlersRef.current.onNodeContextMenu(event, nodeId), []);
    const stableRenderPanel = useCallback((node: CanvasNodeData) => handlersRef.current.renderPanel(node), []);
    const stableRenderNodeContent = useCallback((node: CanvasNodeData) => handlersRef.current.renderNodeContent(node), []);

    const renderedNodes = useMemo(() => {
        const nodesToRender = gestureNodes.length ? [...visibleNodes, ...gestureNodes.filter((node) => !visibleNodeIds.has(node.id))] : visibleNodes;
        const groups = nodesToRender.filter((node) => node.type === CanvasNodeType.Group);
        const regular = nodesToRender.filter((node) => node.type !== CanvasNodeType.Group);
        return [...groups, ...sortCanvasNodesByStackOrder(regular, nodeStackOrder)];
    }, [gestureNodes, nodeStackOrder, visibleNodeIds, visibleNodes]);
    const renderedNodeIds = useMemo(
        () => (gestureNodes.length ? new Set([...visibleNodeIds, ...gestureNodes.map((node) => node.id)]) : visibleNodeIds),
        [gestureNodes, visibleNodeIds],
    );
    const gestureIds = useMemo(() => (gestureNodes.length ? new Set(gestureNodes.map((node) => node.id)) : null), [gestureNodes]);

    return (
        <>
            <svg className="absolute left-0 top-0 h-[10000px] w-[10000px] overflow-visible" style={{ pointerEvents: "none", transform: "translateZ(0)", zIndex: 6 }}>
                {visibleConnections
                    .filter((connection) => {
                        const from = nodeById.get(connection.fromNodeId);
                        const to = nodeById.get(connection.toNodeId);
                        return Boolean(from && to && (renderedNodeIds.has(connection.fromNodeId) || renderedNodeIds.has(connection.toNodeId)) && !isHiddenBatchConnectionEndpoint(from, nodes) && !isHiddenBatchConnectionEndpoint(to, nodes));
                    })
                    .map((connection) => {
                        const from = nodeById.get(connection.fromNodeId);
                        const to = nodeById.get(connection.toNodeId);
                        if (!from || !to) return null;
                        return (
                            <ConnectionPath
                                key={connection.id}
                                connection={connection}
                                from={from}
                                to={to}
                                active={selectedConnectionId === connection.id || relatedConnectionIds.has(connection.id)}
                                visualMode="hover-only"
                                hideVisual={nodeDragging}
                                onSelect={handleSelectConnection}
                                onContextMenu={handleConnectionContextMenu}
                            />
                        );
                    })}
            </svg>
            {renderedNodes.map((node) => (
                <CanvasNode
                    key={node.id}
                    data={node}
                    scale={viewportScale}
                    renderLOD={gestureIds?.has(node.id) ? "preview" : nodeRenderLODById.get(node.id) || "full"}
                    isSelected={selectedNodeIds.has(node.id)}
                    isRelated={relatedNodeIds.has(node.id)}
                    isFocusRelated={activeNodeId === node.id}
                    isConnectionTarget={connectionTargetNodeId === node.id}
                    connectionApproach={connectionTargetNodeId === node.id ? connectionApproach?.point : undefined}
                    isConnecting={Boolean(connectingParams)}
                    referenceSelectionState={!referencePickerNodeId ? undefined : node.id === referencePickerNodeId ? "target" : referenceConnectedNodeIds.has(node.id) || !isCanvasReferenceNode(node) ? "disabled" : "available"}
                    readOnly={readOnly}
                    showPanel={dialogNodeId === node.id && !selectionBoxActive && !nodeDragging}
                    batchCount={batchChildCountById.get(node.id) || 0}
                    groupChildCount={groupChildCountById.get(node.id) || 0}
                    isGroupDropTarget={dropTargetGroupId === node.id}
                    batchExpanded={Boolean(node.metadata?.imageBatchExpanded)}
                    batchClosing={Boolean(node.metadata?.batchRootId && collapsingBatchIds.has(node.metadata.batchRootId))}
                    batchOpening={openingBatchIds.has(node.id)}
                    batchRecovering={collapsingBatchIds.has(node.id)}
                    batchMotion={batchMotionById.get(node.id)}
                    showImageInfo={showImageInfo}
                    mentionReferences={mentionReferencesByNodeId.get(node.id) ?? EMPTY_MENTION_REFERENCES}
                    renderPanel={stableRenderPanel}
                    renderNodeContent={stableRenderNodeContent}
                    onMouseDown={handleNodeMouseDown}
                    onHoverStart={handleNodeHoverStart}
                    onHoverEnd={handleNodeHoverEnd}
                    onConnectStart={handleConnectStart}
                    onResize={handleNodeResize}
                    onContentChange={handleNodeContentChange}
                    onTitleChange={handleNodeTitleChange}
                    onToggleBatch={handleToggleBatch}
                    onSetBatchPrimary={handleSetBatchPrimary}
                    onRetry={handleRetryNode}
                    onUpload={handleUploadNode}
                    onConvertDraft={canConvertDraft(node) ? handleConvertDraft : undefined}
                    isConvertingDraft={Boolean(node.metadata?.videoDraft && node.metadata.videoDraftSourceTaskId && convertingDraftTaskIds.has(node.metadata.videoDraftSourceTaskId))}
                    onViewImage={handleViewImage}
                    onOpenMediaVersions={handleOpenMediaVersions}
                    onOpenTextEditor={handleOpenTextEditor}
                    onSelectReference={handleSelectReference}
                    onContextMenu={handleNodeContextMenu}
                />
            ))}
        </>
    );
}

export const CanvasWorldLayers = memo(CanvasWorldLayersImpl);
