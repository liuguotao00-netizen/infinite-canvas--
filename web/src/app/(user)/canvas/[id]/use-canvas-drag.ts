"use client";

import { useCallback, useEffect, type Dispatch, type MutableRefObject, type SetStateAction } from "react";

import type { CanvasConnection, CanvasNodeData, ConnectionHandle, ContextMenuState, SelectionBox, ViewportTransform } from "@/types/canvas";
import { CanvasNodeType } from "@/types/canvas";
import { calculateCanvasAlignment, createCanvasAlignmentContext, type CanvasAlignmentContext, type CanvasAlignmentGuides } from "../utils/canvas-alignment";
import { findContainingGroupId, findGroupDropTarget, snapNodesIntoGroup } from "../utils/canvas-group";
import { isHiddenBatchChild } from "../utils/canvas-node-helpers";

type PendingConnectionCreate = {
    connection: ConnectionHandle;
    position: { x: number; y: number };
};

type DragState = {
    isDraggingNode: boolean;
    hasMoved: boolean;
    startX: number;
    startY: number;
    initialSelectedNodes: { id: string; x: number; y: number }[];
    clickedGroupId: string | null;
};

type UseCanvasDragOptions = {
    dragRef: MutableRefObject<DragState>;
    alignmentContextRef: MutableRefObject<CanvasAlignmentContext | null>;
    rafRef: MutableRefObject<number | null>;
    nodeDraggingRef: MutableRefObject<boolean>;
    historyPausedRef: MutableRefObject<boolean>;
    viewportRef: MutableRefObject<ViewportTransform>;
    nodesRef: MutableRefObject<CanvasNodeData[]>;
    selectedNodeIdsRef: MutableRefObject<Set<string>>;
    selectionBoxRef: MutableRefObject<SelectionBox | null>;
    connectingParamsRef: MutableRefObject<ConnectionHandle | null>;
    pendingConnectionCreateRef: MutableRefObject<PendingConnectionCreate | null>;
    connectionTargetNodeIdRef: MutableRefObject<string | null>;
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    setContextMenu: Dispatch<SetStateAction<ContextMenuState | null>>;
    setHoveredNodeId: Dispatch<SetStateAction<string | null>>;
    setToolbarNodeId: Dispatch<SetStateAction<string | null>>;
    setDialogNodeId: Dispatch<SetStateAction<string | null>>;
    setAgentReferenceNodeClick: Dispatch<SetStateAction<{ nodeId: string | null; version: number }>>;
    setIsNodeDragging: Dispatch<SetStateAction<boolean>>;
    setAlignmentGuides: Dispatch<SetStateAction<CanvasAlignmentGuides>>;
    setDropTargetGroupId: Dispatch<SetStateAction<string | null>>;
    setSelectionBox: Dispatch<SetStateAction<SelectionBox | null>>;
    setConnectionTargetNodeId: Dispatch<SetStateAction<string | null>>;
    setMouseWorld: Dispatch<SetStateAction<{ x: number; y: number }>>;
    setPendingConnectionCreate: Dispatch<SetStateAction<PendingConnectionCreate | null>>;
    screenToCanvas: (clientX: number, clientY: number) => { x: number; y: number };
    getConnectionDropTarget: (clientX: number, clientY: number, current: ConnectionHandle) => { nodeId: string | null; isNearNode: boolean };
    connectNodes: (current: ConnectionHandle, targetNodeId: string) => void;
    setConnecting: (next: ConnectionHandle | null) => void;
};

/** 画布节点拖拽、对齐吸附、框选与全局鼠标事件。 */
export function useCanvasDrag({
    dragRef,
    alignmentContextRef,
    rafRef,
    nodeDraggingRef,
    historyPausedRef,
    viewportRef,
    nodesRef,
    selectedNodeIdsRef,
    selectionBoxRef,
    connectingParamsRef,
    pendingConnectionCreateRef,
    connectionTargetNodeIdRef,
    setNodes,
    setSelectedNodeIds,
    setSelectedConnectionId,
    setContextMenu,
    setHoveredNodeId,
    setToolbarNodeId,
    setDialogNodeId,
    setAgentReferenceNodeClick,
    setIsNodeDragging,
    setAlignmentGuides,
    setDropTargetGroupId,
    setSelectionBox,
    setConnectionTargetNodeId,
    setMouseWorld,
    setPendingConnectionCreate,
    screenToCanvas,
    getConnectionDropTarget,
    connectNodes,
    setConnecting,
}: UseCanvasDragOptions) {
    const handleNodeMouseDown = useCallback(
        (event: React.MouseEvent, nodeId: string) => {
            if (event.button !== 0) return;
            event.stopPropagation();
            setAgentReferenceNodeClick((current) => ({ nodeId, version: current.version + 1 }));
            setContextMenu(null);
            setHoveredNodeId(null);
            setToolbarNodeId(null);
            setSelectedConnectionId(null);
            if (nodesRef.current.find((node) => node.id === nodeId)?.type === CanvasNodeType.Group) setDialogNodeId(null);

            const currentSelected = selectedNodeIdsRef.current;
            const currentNodes = nodesRef.current;
            const nextSelected = new Set(currentSelected);

            if (event.shiftKey || event.metaKey || event.ctrlKey) {
                if (nextSelected.has(nodeId)) {
                    nextSelected.delete(nodeId);
                } else {
                    nextSelected.add(nodeId);
                }
            } else if (!nextSelected.has(nodeId)) {
                nextSelected.clear();
                nextSelected.add(nodeId);
            }

            setSelectedNodeIds(nextSelected);
            setToolbarNodeId(nextSelected.size === 1 && nextSelected.has(nodeId) ? nodeId : null);
            const dragIds = new Set(nextSelected);
            currentNodes.forEach((node) => {
                if (!nextSelected.has(node.id)) return;
                node.metadata?.batchChildIds?.forEach((childId) => dragIds.add(childId));
                if (node.type === CanvasNodeType.Group) {
                    currentNodes.forEach((child) => {
                        if (child.metadata?.groupId === node.id) dragIds.add(child.id);
                    });
                }
            });
            dragRef.current = {
                isDraggingNode: true,
                hasMoved: false,
                clickedGroupId: currentNodes.find((node) => node.id === nodeId)?.type === CanvasNodeType.Group ? nodeId : null,
                startX: event.clientX,
                startY: event.clientY,
                initialSelectedNodes: currentNodes.filter((node) => dragIds.has(node.id)).map((node) => ({ id: node.id, x: node.position.x, y: node.position.y })),
            };
            alignmentContextRef.current = createCanvasAlignmentContext(
                currentNodes.filter((node) => !isHiddenBatchChild(node, currentNodes)),
                dragIds,
            );
            historyPausedRef.current = true;
            nodeDraggingRef.current = true;
            setIsNodeDragging(true);
            setAlignmentGuides({});
        },
        [
            alignmentContextRef,
            dragRef,
            historyPausedRef,
            nodeDraggingRef,
            nodesRef,
            selectedNodeIdsRef,
            setAgentReferenceNodeClick,
            setAlignmentGuides,
            setContextMenu,
            setDialogNodeId,
            setHoveredNodeId,
            setIsNodeDragging,
            setSelectedConnectionId,
            setSelectedNodeIds,
            setToolbarNodeId,
        ],
    );

    const finishNodeDrag = useCallback(
        (clientX?: number, clientY?: number) => {
            if (rafRef.current) {
                cancelAnimationFrame(rafRef.current);
                rafRef.current = null;
            }
            if (!dragRef.current.isDraggingNode) {
                setDropTargetGroupId(null);
                return;
            }

            const wasClick = !dragRef.current.hasMoved && dragRef.current.initialSelectedNodes.length === 1;
            const clickedNodeId = dragRef.current.clickedGroupId || dragRef.current.initialSelectedNodes[0]?.id;
            const currentViewport = viewportRef.current;
            const rawOffset = {
                x: clientX == null ? 0 : (clientX - dragRef.current.startX) / currentViewport.k,
                y: clientY == null ? 0 : (clientY - dragRef.current.startY) / currentViewport.k,
            };
            const { x: dx, y: dy } = calculateCanvasAlignment(alignmentContextRef.current, rawOffset, 7 / currentViewport.k).offset;
            const initialPositions = dragRef.current.initialSelectedNodes;

            historyPausedRef.current = false;
            nodeDraggingRef.current = false;
            setIsNodeDragging(false);
            if (dragRef.current.hasMoved && clientX != null && clientY != null) {
                const movedIds = new Set(initialPositions.map((item) => item.id));
                setNodes((prev) => {
                    const moved = prev.map((node) => {
                        const initial = initialPositions.find((item) => item.id === node.id);
                        return initial ? { ...node, position: { x: initial.x + dx, y: initial.y + dy } } : node;
                    });
                    const targetGroup = findGroupDropTarget(movedIds, moved);
                    if (targetGroup) return snapNodesIntoGroup(movedIds, moved, targetGroup);
                    return moved.map((node) => {
                        if (!movedIds.has(node.id) || node.type === CanvasNodeType.Group) return node;
                        const groupId = findContainingGroupId(node, moved);
                        return node.metadata?.groupId === groupId ? node : { ...node, metadata: { ...node.metadata, groupId } };
                    });
                });
            }

            dragRef.current.isDraggingNode = false;
            dragRef.current.hasMoved = false;
            dragRef.current.clickedGroupId = null;
            dragRef.current.initialSelectedNodes = [];
            alignmentContextRef.current = null;
            setDropTargetGroupId(null);
            setAlignmentGuides({});
            if (wasClick && clickedNodeId) {
                const clickedNode = nodesRef.current.find((node) => node.id === clickedNodeId);
                if (clickedNode?.type === CanvasNodeType.Group) {
                    setDialogNodeId(null);
                } else if (clickedNode?.type === CanvasNodeType.Text) {
                    setDialogNodeId((current) => (current === clickedNodeId ? current : null));
                } else {
                    setDialogNodeId(clickedNodeId);
                }
            }
        },
        [alignmentContextRef, dragRef, historyPausedRef, nodeDraggingRef, nodesRef, rafRef, setAlignmentGuides, setDialogNodeId, setDropTargetGroupId, setIsNodeDragging, setNodes, viewportRef],
    );

    const handleGlobalMouseMove = useCallback(
        (event: MouseEvent) => {
            const currentViewport = viewportRef.current;

            if (dragRef.current.isDraggingNode) {
                const rawOffset = {
                    x: (event.clientX - dragRef.current.startX) / currentViewport.k,
                    y: (event.clientY - dragRef.current.startY) / currentViewport.k,
                };
                const initialPositions = dragRef.current.initialSelectedNodes;
                if (Math.abs(event.clientX - dragRef.current.startX) > 3 || Math.abs(event.clientY - dragRef.current.startY) > 3) {
                    dragRef.current.hasMoved = true;
                }

                const aligned = calculateCanvasAlignment(alignmentContextRef.current, rawOffset, 7 / currentViewport.k);
                const { x: dx, y: dy } = aligned.offset;
                const nextGuides = dragRef.current.hasMoved ? aligned.guides : {};
                const movedIds = new Set(initialPositions.map((item) => item.id));
                const previewNodes = nodesRef.current.map((node) => {
                    const initial = initialPositions.find((item) => item.id === node.id);
                    return initial ? { ...node, position: { x: initial.x + dx, y: initial.y + dy } } : node;
                });
                setDropTargetGroupId(findGroupDropTarget(movedIds, previewNodes)?.id || null);

                if (rafRef.current) cancelAnimationFrame(rafRef.current);
                rafRef.current = requestAnimationFrame(() => {
                    setAlignmentGuides((current) => (current.vertical === nextGuides.vertical && current.horizontal === nextGuides.horizontal ? current : nextGuides));
                    setNodes((prev) =>
                        prev.map((node) => {
                            const initial = initialPositions.find((item) => item.id === node.id);
                            return initial ? { ...node, position: { x: initial.x + dx, y: initial.y + dy } } : node;
                        }),
                    );
                    rafRef.current = null;
                });
                return;
            }

            if (connectingParamsRef.current && !pendingConnectionCreateRef.current) {
                const dropTarget = getConnectionDropTarget(event.clientX, event.clientY, connectingParamsRef.current);
                connectionTargetNodeIdRef.current = dropTarget.nodeId;
                setConnectionTargetNodeId(dropTarget.nodeId);
                setMouseWorld(screenToCanvas(event.clientX, event.clientY));
            }
        },
        [
            alignmentContextRef,
            connectingParamsRef,
            connectionTargetNodeIdRef,
            dragRef,
            getConnectionDropTarget,
            nodesRef,
            pendingConnectionCreateRef,
            rafRef,
            screenToCanvas,
            setAlignmentGuides,
            setConnectionTargetNodeId,
            setDropTargetGroupId,
            setMouseWorld,
            setNodes,
            viewportRef,
        ],
    );

    const handleGlobalPointerMove = useCallback(
        (event: PointerEvent) => {
            const currentSelection = selectionBoxRef.current;
            if (!currentSelection) return;

            if (event.buttons === 0) {
                selectionBoxRef.current = null;
                setSelectionBox(null);
                return;
            }

            const world = screenToCanvas(event.clientX, event.clientY);
            const rectX = Math.min(currentSelection.startWorldX, world.x);
            const rectY = Math.min(currentSelection.startWorldY, world.y);
            const rectW = Math.abs(world.x - currentSelection.startWorldX);
            const rectH = Math.abs(world.y - currentSelection.startWorldY);
            const nextSelected = new Set<string>(currentSelection.additive ? currentSelection.initialSelectedNodeIds : []);

            nodesRef.current
                .filter((node) => !isHiddenBatchChild(node, nodesRef.current))
                .forEach((node) => {
                    const intersects = rectX < node.position.x + node.width && rectX + rectW > node.position.x && rectY < node.position.y + node.height && rectY + rectH > node.position.y;
                    if (intersects) nextSelected.add(node.id);
                });

            const nextSelectionBox = { ...currentSelection, currentWorldX: world.x, currentWorldY: world.y };
            selectionBoxRef.current = nextSelectionBox;
            setSelectionBox(nextSelectionBox);
            setSelectedNodeIds(nextSelected);
        },
        [nodesRef, screenToCanvas, selectionBoxRef, setSelectedNodeIds, setSelectionBox],
    );

    const handleGlobalMouseUp = useCallback(
        (event: MouseEvent) => {
            finishNodeDrag(event.clientX, event.clientY);

            selectionBoxRef.current = null;
            setSelectionBox(null);

            if (pendingConnectionCreateRef.current) return;

            const currentConnection = connectingParamsRef.current;
            if (currentConnection) {
                const dropTarget = getConnectionDropTarget(event.clientX, event.clientY, currentConnection);
                if (dropTarget.nodeId) {
                    connectNodes(currentConnection, dropTarget.nodeId);
                    setConnecting(null);
                } else if (dropTarget.isNearNode) {
                    setConnecting(null);
                } else {
                    setMouseWorld(screenToCanvas(event.clientX, event.clientY));
                    setPendingConnectionCreate({ connection: currentConnection, position: screenToCanvas(event.clientX, event.clientY) });
                }
            }
        },
        [connectNodes, connectingParamsRef, finishNodeDrag, getConnectionDropTarget, pendingConnectionCreateRef, screenToCanvas, selectionBoxRef, setConnecting, setMouseWorld, setPendingConnectionCreate, setSelectionBox],
    );

    useEffect(() => {
        const handlePointerUp = (event: PointerEvent) => finishNodeDrag(event.clientX, event.clientY);
        const cancelNodeDrag = () => finishNodeDrag();
        window.addEventListener("mousemove", handleGlobalMouseMove);
        window.addEventListener("mouseup", handleGlobalMouseUp);
        window.addEventListener("pointerup", handlePointerUp);
        window.addEventListener("pointercancel", cancelNodeDrag);
        window.addEventListener("blur", cancelNodeDrag);
        window.addEventListener("pointermove", handleGlobalPointerMove);
        return () => {
            window.removeEventListener("mousemove", handleGlobalMouseMove);
            window.removeEventListener("mouseup", handleGlobalMouseUp);
            window.removeEventListener("pointerup", handlePointerUp);
            window.removeEventListener("pointercancel", cancelNodeDrag);
            window.removeEventListener("blur", cancelNodeDrag);
            window.removeEventListener("pointermove", handleGlobalPointerMove);
        };
    }, [finishNodeDrag, handleGlobalMouseMove, handleGlobalMouseUp, handleGlobalPointerMove]);

    return { handleNodeMouseDown, finishNodeDrag, handleGlobalMouseMove, handleGlobalPointerMove, handleGlobalMouseUp };
}
