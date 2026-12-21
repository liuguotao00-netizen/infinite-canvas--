"use client";

import { memo, useCallback, useMemo, useRef, type MouseEvent as ReactMouseEvent, type ReactNode } from "react";

import { ActiveConnectionPath, ConnectionPath } from "./canvas-connections";
import { CanvasNode } from "./canvas-node";
import { isHiddenBatchConnectionEndpoint } from "../utils/canvas-node-helpers";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";
import { isCanvasReferenceNode } from "../utils/canvas-resource-references";
import type { CanvasNodeRenderLOD } from "@/features/canvas/lib/canvas-node-lod";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type ConnectionHandle, type Position } from "@/shared/types/canvas";

const NODE_STATUS_LOADING = "loading";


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
    connectingParams: ConnectionHandle | null;
    mouseWorld: Position;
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
    canvasNow: number;
    nodeDragging: boolean;
    renderPanel: (node: CanvasNodeData) => ReactNode;
    renderNodeContent: (node: CanvasNodeData) => ReactNode;
    onSelectConnection: (connectionId: string) => void;
    onConnectionContextMenu: (event: ReactMouseEvent<SVGPathElement>, connection: CanvasConnection) => void;
    onNodeMouseDown: (event: ReactMouseEvent, nodeId: string) => void;
    onNodeHoverStart: (nodeId: string) => void;
    onNodeHoverEnd: (nodeId: string) => void;
    onConnectStart: (event: ReactMouseEvent, nodeId: string, handleType: "source" | "target") => void;
    onNodeResize: (nodeId: string, width: number, height: number, position?: Position, loadedNode?: CanvasNodeData) => void;
    onNodeContentChange: (nodeId: string, content: string) => void;
    onNodeTitleChange: (nodeId: string, title: string) => void;
    onToggleBatch: (nodeId: string) => void;
    onSetBatchPrimary: (node: CanvasNodeData) => void;
    onRetryNode: (node: CanvasNodeData) => void;
    onUploadNode: (node: CanvasNodeData) => void;
    convertDraftForNode: (node: CanvasNodeData) => ((node: CanvasNodeData) => Promise<void>) | undefined;
    isConvertingDraft: (node: CanvasNodeData) => boolean;
    onViewImage: (node: CanvasNodeData) => void;
    onOpenMediaVersions: (node: CanvasNodeData) => void;
    onSelectReference: (nodeId: string) => void;
    onNodeContextMenu: (event: ReactMouseEvent, nodeId: string) => void;
};

/**
 * 画布世界层（连线 + 节点）：
 * - 所有传给 CanvasNode 的回调都通过 ref 稳定化，避免父级每次重渲染生成新函数导致 CanvasNode memo 失效；
 * - renderPanel/renderNodeContent 同样以稳定包装转发到最新实现；
 * - 支持只读模式（分享页）与参考选择状态透传，LOD/全量分支保持一致。
 */
function CanvasWorldLayersImpl(props: CanvasWorldLayersProps) {
    const { nodes, visibleNodes, visibleNodeIds, visibleConnections, gestureNodes = [], nodeById, nodeRenderLODById, viewportScale, selectedNodeIds, relatedNodeIds, relatedConnectionIds, activeNodeId, selectedConnectionId, connectionTargetNodeId, connectingParams, mouseWorld, referencePickerNodeId, referenceConnectedNodeIds, dialogNodeId, selectionBoxActive, readOnly = false, batchChildCountById, groupChildCountById, dropTargetGroupId, collapsingBatchIds, openingBatchIds, batchMotionById, showImageInfo, mentionReferencesByNodeId, canvasNow, convertDraftForNode, isConvertingDraft } = props;

    // 回调 ref：保证传给 CanvasNode 的 handler 身份稳定，同时始终调用最新 props 实现。
    const handlersRef = useRef(props);
    handlersRef.current = props;

    const handleSelectConnection = useCallback((connectionId: string) => handlersRef.current.onSelectConnection(connectionId), []);
    const handleConnectionContextMenu = useCallback((event: ReactMouseEvent<SVGPathElement>, connection: CanvasConnection) => handlersRef.current.onConnectionContextMenu(event, connection), []);
    const handleNodeMouseDown = useCallback((event: ReactMouseEvent, nodeId: string) => handlersRef.current.onNodeMouseDown(event, nodeId), []);
    const handleNodeHoverStart = useCallback((nodeId: string) => {
        if (handlersRef.current.nodeDragging) return;
        handlersRef.current.onNodeHoverStart(nodeId);
    }, []);
    const handleNodeHoverEnd = useCallback((nodeId: string) => handlersRef.current.onNodeHoverEnd(nodeId), []);
    const handleConnectStart = useCallback((event: ReactMouseEvent, nodeId: string, handleType: "source" | "target") => handlersRef.current.onConnectStart(event, nodeId, handleType), []);
    const handleNodeResize = useCallback((nodeId: string, width: number, height: number, position?: Position, loadedNode?: CanvasNodeData) => handlersRef.current.onNodeResize(nodeId, width, height, position, loadedNode), []);
    const handleNodeContentChange = useCallback((nodeId: string, content: string) => handlersRef.current.onNodeContentChange(nodeId, content), []);
    const handleNodeTitleChange = useCallback((nodeId: string, title: string) => handlersRef.current.onNodeTitleChange(nodeId, title), []);
    const handleToggleBatch = useCallback((nodeId: string) => handlersRef.current.onToggleBatch(nodeId), []);
    const handleSetBatchPrimary = useCallback((node: CanvasNodeData) => handlersRef.current.onSetBatchPrimary(node), []);
    const handleRetryNode = useCallback((node: CanvasNodeData) => handlersRef.current.onRetryNode(node), []);
    const handleUploadNode = useCallback((node: CanvasNodeData) => handlersRef.current.onUploadNode(node), []);
    const handleViewImage = useCallback((node: CanvasNodeData) => handlersRef.current.onViewImage(node), []);
    const handleOpenMediaVersions = useCallback((node: CanvasNodeData) => handlersRef.current.onOpenMediaVersions(node), []);
    const handleSelectReference = useCallback((nodeId: string) => handlersRef.current.onSelectReference(nodeId), []);
    const handleNodeContextMenu = useCallback((event: ReactMouseEvent, nodeId: string) => handlersRef.current.onNodeContextMenu(event, nodeId), []);
    const stableRenderPanel = useCallback((node: CanvasNodeData) => handlersRef.current.renderPanel(node), []);
    const stableRenderNodeContent = useCallback((node: CanvasNodeData) => handlersRef.current.renderNodeContent(node), []);

    const renderedNodes = useMemo(
        () => (gestureNodes.length ? [...visibleNodes, ...gestureNodes.filter((node) => !visibleNodeIds.has(node.id))] : visibleNodes),
        [gestureNodes, visibleNodeIds, visibleNodes],
    );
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
                                onSelect={handleSelectConnection}
                                onContextMenu={handleConnectionContextMenu}
                            />
                        );
                    })}
                {connectingParams ? <ActiveConnectionPath node={nodeById.get(connectingParams.nodeId)} handle={connectingParams} mouseWorld={mouseWorld} target={connectionTargetNodeId ? nodeById.get(connectionTargetNodeId) : undefined} /> : null}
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
                    isConnecting={Boolean(connectingParams)}
                    referenceSelectionState={!referencePickerNodeId ? undefined : node.id === referencePickerNodeId ? "target" : referenceConnectedNodeIds.has(node.id) || !isCanvasReferenceNode(node) ? "disabled" : "available"}
                    readOnly={readOnly}
                    showPanel={dialogNodeId === node.id && !selectionBoxActive}
                    batchCount={batchChildCountById.get(node.id) || 0}
                    groupChildCount={groupChildCountById.get(node.id) || 0}
                    isGroupDropTarget={dropTargetGroupId === node.id}
                    batchExpanded={Boolean(node.metadata?.imageBatchExpanded)}
                    batchClosing={Boolean(node.metadata?.batchRootId && collapsingBatchIds.has(node.metadata.batchRootId))}
                    batchOpening={openingBatchIds.has(node.id)}
                    batchRecovering={collapsingBatchIds.has(node.id)}
                    batchMotion={batchMotionById.get(node.id)}
                    showImageInfo={showImageInfo}
                    mentionReferences={mentionReferencesByNodeId.get(node.id) || []}
                    now={node.metadata?.status === NODE_STATUS_LOADING && !node.metadata.content && (node.type === CanvasNodeType.Video || isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Audio) ? canvasNow : undefined}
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
                    onConvertDraft={convertDraftForNode(node)}
                    isConvertingDraft={isConvertingDraft(node)}
                    onViewImage={handleViewImage}
                    onOpenMediaVersions={handleOpenMediaVersions}
                    onSelectReference={handleSelectReference}
                    onContextMenu={handleNodeContextMenu}
                />
            ))}
        </>
    );
}

export const CanvasWorldLayers = memo(CanvasWorldLayersImpl);
