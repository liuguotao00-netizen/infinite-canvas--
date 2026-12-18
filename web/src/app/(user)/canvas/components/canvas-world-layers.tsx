"use client";

import type { MouseEvent as ReactMouseEvent, ReactNode } from "react";

import { ActiveConnectionPath, ConnectionPath } from "./canvas-connections";
import { CanvasNode } from "./canvas-node";
import { isHiddenBatchConnectionEndpoint } from "../utils/canvas-node-helpers";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";
import { isCanvasReferenceNode } from "../utils/canvas-resource-references";
import type { CanvasNodeRenderLOD } from "@/lib/canvas/canvas-node-lod";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type ConnectionHandle, type Position } from "@/types/canvas";

const NODE_STATUS_LOADING = "loading";
const NODE_STATUS_SUCCESS = "success";

export function CanvasWorldLayers({
    nodes,
    visibleNodes,
    visibleNodeIds,
    visibleConnections,
    gestureNodes = [],
    nodeById,
    nodeRenderLODById,
    viewportScale,
    selectedNodeIds,
    relatedNodeIds,
    relatedConnectionIds,
    activeNodeId,
    selectedConnectionId,
    connectionTargetNodeId,
    connectingParams,
    mouseWorld,
    referencePickerNodeId,
    referenceConnectedNodeIds,
    dialogNodeId,
    selectionBoxActive,
    batchChildCountById,
    groupChildCountById,
    dropTargetGroupId,
    collapsingBatchIds,
    openingBatchIds,
    batchMotionById,
    showImageInfo,
    mentionReferencesByNodeId,
    canvasNow,
    nodeDragging,
    renderPanel,
    renderNodeContent,
    onSelectConnection,
    onConnectionContextMenu,
    onNodeMouseDown,
    onNodeHoverStart,
    onNodeHoverEnd,
    onConnectStart,
    onNodeResize,
    onNodeContentChange,
    onNodeTitleChange,
    onToggleBatch,
    onSetBatchPrimary,
    onRetryNode,
    onUploadNode,
    convertDraftForNode,
    isConvertingDraft,
    onViewImage,
    onOpenMediaVersions,
    onSelectReference,
    onNodeContextMenu,
}: {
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
}) {
    const renderedNodes = gestureNodes.length ? [...visibleNodes, ...gestureNodes.filter((node) => !visibleNodeIds.has(node.id))] : visibleNodes;
    const renderedNodeIds = gestureNodes.length ? new Set([...visibleNodeIds, ...gestureNodes.map((node) => node.id)]) : visibleNodeIds;
    const gestureIds = gestureNodes.length ? new Set(gestureNodes.map((node) => node.id)) : null;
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
                                onSelect={() => onSelectConnection(connection.id)}
                                onContextMenu={(event) => onConnectionContextMenu(event, connection)}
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
                    renderPanel={renderPanel}
                    renderNodeContent={renderNodeContent}
                    onMouseDown={onNodeMouseDown}
                    onHoverStart={(nodeId) => {
                        if (nodeDragging) return;
                        onNodeHoverStart(nodeId);
                    }}
                    onHoverEnd={onNodeHoverEnd}
                    onConnectStart={onConnectStart}
                    onResize={onNodeResize}
                    onContentChange={onNodeContentChange}
                    onTitleChange={onNodeTitleChange}
                    onToggleBatch={onToggleBatch}
                    onSetBatchPrimary={onSetBatchPrimary}
                    onRetry={onRetryNode}
                    onUpload={onUploadNode}
                    onConvertDraft={convertDraftForNode(node)}
                    isConvertingDraft={isConvertingDraft(node)}
                    onViewImage={onViewImage}
                    onOpenMediaVersions={onOpenMediaVersions}
                    onSelectReference={onSelectReference}
                    onContextMenu={onNodeContextMenu}
                />
            ))}
        </>
    );
}
