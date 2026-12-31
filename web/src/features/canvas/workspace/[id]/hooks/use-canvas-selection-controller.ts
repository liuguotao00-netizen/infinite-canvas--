import { useCallback, useEffect, useRef, type Dispatch, type MutableRefObject, type PointerEvent as ReactPointerEvent, type SetStateAction } from "react";

import {
    applyCanvasAlignmentGuides,
    applyCanvasNodeDragPreview,
    applyCanvasNodeSelectionPreview,
    applyCanvasSelectionPreview,
    type CanvasNodeDragPreview,
} from "@/features/canvas/viewport/live";
import type { InteractionCoordinator, PointerSample } from "@/features/canvas/interaction/coordinator";
import {
    applyCanvasSelectionStrategy,
    canvasSelectionHitsBounds,
    createCanvasSelectionBounds,
    createCanvasSelectionSpatialIndexCache,
    getCanvasHiddenNodeIds,
    resolveCanvasSelectionHitMode,
    resolveCanvasSelectionPreviewDelta,
    resolveCanvasSelectionStrategy,
} from "@/features/canvas/lib/canvas-selection";
import { addNodesToStack, isStackGroupNode } from "@/features/canvas/lib/canvas-stack";
import { canvasNodeBounds, type CanvasSpatialIndex } from "@/features/canvas/lib/canvas-spatial-index";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { subscribeCanvasRealtime } from "@/features/canvas/services/canvas-realtime";
import { nodeSupportsBottomPanel } from "@/features/canvas/editor/node-registry";
import type { CanvasNodeData, ContextMenuState, Position, SelectionBox, ViewportTransform } from "@/shared/types/canvas";
import { CanvasNodeType } from "@/shared/types/canvas";
import {
    calculateCanvasAlignment,
    createCanvasAlignmentContext,
    type CanvasAlignmentBounds,
    type CanvasAlignmentContext,
    type CanvasAlignmentOverlay,
} from "../../utils/canvas-alignment";
import {
    buildCanvasGroupDropIndex,
    findContainingGroupId,
    findGroupDropTargetFromIndex,
    getHiddenNodeIdsByCollapsedGroups,
    getNodeBounds,
    snapNodesIntoGroup,
    type CanvasGroupDropIndex,
} from "../../utils/canvas-group";
import { isHiddenBatchChild } from "../../utils/canvas-node-helpers";

type DragState = {
    isDraggingNode: boolean;
    hasMoved: boolean;
    startX: number;
    startY: number;
    initialSelectedNodes: { id: string; x: number; y: number }[];
    clickedGroupId: string | null;
};

type SelectionGestureState = { phase: "idle" } | { phase: "pending" | "selecting"; initialSelection: Set<string>; selection: SelectionBox };

type UseCanvasSelectionControllerOptions = {
    interaction: InteractionCoordinator;
    projectId: string;
    isDraftProject?: boolean;
    containerRef: MutableRefObject<HTMLDivElement | null>;
    dragRef: MutableRefObject<DragState>;
    alignmentContextRef: MutableRefObject<CanvasAlignmentContext | null>;
    rafRef: MutableRefObject<number | null>;
    nodeDraggingRef: MutableRefObject<boolean>;
    historyPausedRef: MutableRefObject<boolean>;
    viewportRef: MutableRefObject<ViewportTransform>;
    nodesRef: MutableRefObject<CanvasNodeData[]>;
    connectionsRef?: MutableRefObject<Array<{ id: string; fromNodeId: string; toNodeId: string }>>;
    spatialIndexRef?: MutableRefObject<CanvasSpatialIndex<string> | null>;
    nodeByIdRef?: MutableRefObject<ReadonlyMap<string, CanvasNodeData> | null>;
    selectedNodeIdsRef: MutableRefObject<Set<string>>;
    selectionBoxRef: MutableRefObject<SelectionBox | null>;
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    setContextMenu: Dispatch<SetStateAction<ContextMenuState | null>>;
    setHoveredNodeId: Dispatch<SetStateAction<string | null>>;
    setToolbarNodeId: Dispatch<SetStateAction<string | null>>;
    setDialogNodeId: Dispatch<SetStateAction<string | null>>;
    setAgentReferenceNodeClick: Dispatch<SetStateAction<{ nodeId: string | null; version: number }>>;
    setIsNodeDragging: Dispatch<SetStateAction<boolean>>;
    setDropTargetGroupId: Dispatch<SetStateAction<string | null>>;
    setSelectionBox: Dispatch<SetStateAction<SelectionBox | null>>;
    onDeselect: () => void;
    onNodeBringToFront: (nodeId: string) => void;
    onWarning?: (text: string) => void;
    screenToCanvas: (clientX: number, clientY: number) => { x: number; y: number };
};

const NON_DRAGGABLE_TARGET = 'input, textarea, select, button, a[href], [contenteditable]:not([contenteditable="false"]), [role="textbox"], [data-canvas-no-drag]';

function translateAlignmentBounds(bounds: CanvasAlignmentBounds, offset: Position): CanvasAlignmentBounds {
    return {
        left: bounds.left + offset.x,
        top: bounds.top + offset.y,
        right: bounds.right + offset.x,
        bottom: bounds.bottom + offset.y,
    };
}

function hasAlignmentOverlay(overlay: CanvasAlignmentOverlay): boolean {
    return overlay.lines.length > 0 || overlay.spacings.length > 0;
}

/** 节点选择/拖拽统一控制器：事件只记录坐标，预览与命中在 rAF 内执行，松手才提交 React 状态与文档。 */
export function useCanvasSelectionController({
    interaction,
    projectId,
    isDraftProject = false,
    containerRef,
    dragRef,
    alignmentContextRef,
    rafRef,
    nodeDraggingRef,
    historyPausedRef,
    viewportRef,
    nodesRef,
    connectionsRef,
    spatialIndexRef,
    nodeByIdRef,
    selectedNodeIdsRef,
    selectionBoxRef,
    setNodes,
    setSelectedNodeIds,
    setSelectedConnectionId,
    setContextMenu,
    setHoveredNodeId,
    setToolbarNodeId,
    setDialogNodeId,
    setAgentReferenceNodeClick,
    setIsNodeDragging,
    setDropTargetGroupId,
    setSelectionBox,
    onDeselect,
    onNodeBringToFront,
    onWarning,
    screenToCanvas,
}: UseCanvasSelectionControllerOptions) {
    const pendingNodeDragRef = useRef<Position>({ x: 0, y: 0 });
    const lastFrameDropCheckRef = useRef(0);
    const frameDropIndexRef = useRef<CanvasGroupDropIndex | null>(null);
    const draggedNodesRef = useRef<CanvasNodeData[]>([]);
    const draggedNodeIdsRef = useRef<string[]>([]);
    const draggedRenderNodeIdSetRef = useRef<Set<string>>(new Set());
    const startWorldRef = useRef<Position>({ x: 0, y: 0 });
    const clickOpensPanelRef = useRef(true);
    const clickedSingleNodeIdRef = useRef<string | null>(null);
    const dragAltActiveRef = useRef(false);
    const dragAltCleanupRef = useRef<(() => void) | null>(null);

    const stopDragAltListeners = useCallback(() => {
        dragAltCleanupRef.current?.();
        dragAltCleanupRef.current = null;
        dragAltActiveRef.current = false;
    }, []);

    useEffect(() => () => stopDragAltListeners(), [stopDragAltListeners]);

    const applyCurrentDragPreview = useCallback(() => {
        if (!dragRef.current.isDraggingNode || !dragRef.current.hasMoved) return;
        const rawOffset = pendingNodeDragRef.current;
        const context = alignmentContextRef.current;
        let latest = rawOffset;
        let overlay: CanvasAlignmentOverlay | null = null;
        if (!dragAltActiveRef.current && context) {
            const aligned = calculateCanvasAlignment(translateAlignmentBounds(context.movingBounds, rawOffset), context, viewportRef.current.k);
            latest = { x: rawOffset.x + aligned.delta.x, y: rawOffset.y + aligned.delta.y };
            overlay = hasAlignmentOverlay(aligned.overlay) ? aligned.overlay : null;
        }
        const now = performance.now();
        if (now - lastFrameDropCheckRef.current >= 100) {
            lastFrameDropCheckRef.current = now;
            const targetGroup = findGroupDropTargetFromIndex(frameDropIndexRef.current, draggedNodesRef.current, new Set(draggedNodeIdsRef.current), latest);
            setDropTargetGroupId(targetGroup?.id || null);
        }
        const preview: CanvasNodeDragPreview = {
            ...latest,
            nodeIds: draggedRenderNodeIdSetRef.current,
        };
        applyCanvasNodeDragPreview(containerRef.current, preview);
        applyCanvasAlignmentGuides(containerRef.current, overlay);
    }, [alignmentContextRef, containerRef, dragRef, setDropTargetGroupId, viewportRef]);

    const startDragAltListeners = useCallback(
        (initialAlt: boolean) => {
            stopDragAltListeners();
            dragAltActiveRef.current = initialAlt;
            const onKeyDown = (keyboardEvent: KeyboardEvent) => {
                if (keyboardEvent.key !== "Alt" || dragAltActiveRef.current) return;
                dragAltActiveRef.current = true;
                applyCurrentDragPreview();
            };
            const onKeyUp = (keyboardEvent: KeyboardEvent) => {
                if (keyboardEvent.key !== "Alt" || !dragAltActiveRef.current) return;
                dragAltActiveRef.current = false;
                applyCurrentDragPreview();
            };
            const onBlur = () => {
                if (!dragAltActiveRef.current) return;
                dragAltActiveRef.current = false;
            };
            window.addEventListener("keydown", onKeyDown);
            window.addEventListener("keyup", onKeyUp);
            window.addEventListener("blur", onBlur);
            dragAltCleanupRef.current = () => {
                window.removeEventListener("keydown", onKeyDown);
                window.removeEventListener("keyup", onKeyUp);
                window.removeEventListener("blur", onBlur);
            };
        },
        [applyCurrentDragPreview, stopDragAltListeners],
    );

    const selectionGestureRef = useRef<SelectionGestureState>({ phase: "idle" });
    const selectionFrameRef = useRef<number | null>(null);
    const pendingSelectionPointRef = useRef<Position | null>(null);
    const spatialIndexCacheRef = useRef(createCanvasSelectionSpatialIndexCache());
    const clearSelectionGesture = useCallback(() => {
        selectionGestureRef.current = { phase: "idle" };
        pendingSelectionPointRef.current = null;
        if (selectionFrameRef.current !== null) cancelAnimationFrame(selectionFrameRef.current);
        selectionFrameRef.current = null;
        applyCanvasNodeSelectionPreview(containerRef.current, null);
        applyCanvasSelectionPreview(containerRef.current, null);
        selectionBoxRef.current = null;
        setSelectionBox(null);
    }, [containerRef, selectionBoxRef, setSelectionBox]);

    const cancelSelectionGesture = useCallback(() => {
        const gesture = selectionGestureRef.current;
        const initialSelection = gesture.phase === "idle" ? null : gesture.initialSelection;
        clearSelectionGesture();
        if (!initialSelection) return;
        const restored = new Set(initialSelection);
        if (restored.size === selectedNodeIdsRef.current.size && [...restored].every((id) => selectedNodeIdsRef.current.has(id))) return;
        selectedNodeIdsRef.current = restored;
        setSelectedNodeIds(restored);
    }, [clearSelectionGesture, selectedNodeIdsRef, setSelectedNodeIds]);

    const handlers = useRef<{
        move(point: PointerSample): void;
        up(point: PointerSample): void;
        abort(): void;
    } | null>(null);
    const begin = useCallback((kind: "selection" | "drag", event: ReactPointerEvent) => {
        const { pointerId, currentTarget } = event;
        const release = () => {
            try {
                if (currentTarget.hasPointerCapture?.(pointerId)) currentTarget.releasePointerCapture(pointerId);
            } catch {
                // 合成或已释放指针忽略异常，不阻断租约回收。
            }
        };
        const lease = interaction.begin(kind, pointerId, {
            move: (p) => handlers.current?.move(p),
            up(p) {
                if (!lease?.end()) return;
                release();
                handlers.current?.up(p);
            },
            cancel() { release(); handlers.current?.abort(); },
        });
        if (lease && kind === "selection") {
            try {
                currentTarget.setPointerCapture?.(pointerId);
            } catch {
                // 部分合成指针事件不支持 capture，保持租约由 window 监听收尾避免卡死。
            }
        }
        return lease;
    }, [interaction]);

    const startCanvasSelection = useCallback(
        (event: ReactPointerEvent<HTMLDivElement>) => {
            if (event.button !== 0) return;
            if (!event.isPrimary || !begin("selection", event)) return;
            setSelectedConnectionId(null);
            const world = screenToCanvas(event.clientX, event.clientY);
            const strategy = resolveCanvasSelectionStrategy(event);
            const initialSelection = new Set(selectedNodeIdsRef.current);
            const selection: SelectionBox = {
                startWorldX: world.x,
                startWorldY: world.y,
                currentWorldX: world.x,
                currentWorldY: world.y,
                strategy,
                hitMode: "contain",
                initialSelectedNodeIds: [...initialSelection],
            };
            selectionGestureRef.current = { phase: "pending", initialSelection, selection };
            spatialIndexCacheRef.current.get(nodesRef.current);
        },
        [begin, nodesRef, screenToCanvas, selectedNodeIdsRef, setSelectedConnectionId],
    );

    const handleNodeMouseDown = useCallback(
        (event: ReactPointerEvent, nodeId: string) => {
            if (event.button !== 0) return;
            event.stopPropagation();
            if (event.target instanceof Element && event.target.closest(NON_DRAGGABLE_TARGET)) return;
            if (event.target instanceof Node && event.currentTarget instanceof Node && !event.currentTarget.contains(event.target)) return;

            if (!event.isPrimary || (interaction.current && interaction.current.kind !== "wheel")) return;
            const currentNodes = nodesRef.current;
            const clickedNode = currentNodes.find((node) => node.id === nodeId);
            onNodeBringToFront(nodeId);
            setAgentReferenceNodeClick((current) => ({ nodeId, version: current.version + 1 }));
            setContextMenu(null);
            setHoveredNodeId(null);
            setToolbarNodeId(null);
            setSelectedConnectionId(null);
            if (!nodeSupportsBottomPanel(clickedNode?.type)) setDialogNodeId(null);

            const nextSelected = new Set(selectedNodeIdsRef.current);
            const isSubtract = event.altKey;
            const isMulti = !isSubtract && (event.shiftKey || event.metaKey || event.ctrlKey);
            clickOpensPanelRef.current = !isSubtract && !isMulti;
            if (isSubtract) nextSelected.delete(nodeId);
            else if (isMulti) {
                if (nextSelected.has(nodeId)) nextSelected.delete(nodeId);
                else nextSelected.add(nodeId);
            } else if (!nextSelected.has(nodeId)) {
                nextSelected.clear();
                nextSelected.add(nodeId);
            }
            selectedNodeIdsRef.current = nextSelected;
            setSelectedNodeIds(nextSelected);
            const singleTarget = nextSelected.size === 1 && nextSelected.has(nodeId);
            setToolbarNodeId(singleTarget ? nodeId : null);
            // 拖动新目标不能在松开后重新挂载前一个节点的编辑面板。
            setDialogNodeId((current) => singleTarget && current === nodeId ? current : null);
            if ((isSubtract || isMulti) && !nextSelected.has(nodeId)) return;

            if (clickedNode?.metadata?.locked) {
                // 锁定节点仅在单选且该节点类型支持底部面板时打开下方只读/属性面板，多选与无底部面板节点（如 Group / 角色卡 / 商品卡）不误开面板。
                setDialogNodeId(singleTarget && nodeSupportsBottomPanel(clickedNode.type) ? nodeId : null);
                return;
            }

            const dragIds = new Set(nextSelected);
            currentNodes.forEach((node) => {
                if (!nextSelected.has(node.id) || node.metadata?.locked) return;
                node.metadata?.batchChildIds?.forEach((childId) => dragIds.add(childId));
                if (node.type === CanvasNodeType.Group) {
                    currentNodes.forEach((child) => {
                        if (child.metadata?.groupId === node.id) dragIds.add(child.id);
                    });
                }
            });
            currentNodes.forEach((node) => {
                if (dragIds.has(node.id)) node.metadata?.batchChildIds?.forEach((childId) => dragIds.add(childId));
            });
            const initialSelectedNodes = currentNodes
                .filter((node) => dragIds.has(node.id) && !node.metadata?.locked)
                .map((node) => ({ id: node.id, x: node.position.x, y: node.position.y }));
            if (!initialSelectedNodes.length || !begin("drag", event)) return;
            // 单选节点（含携带 batchChildIds 的批量图根节点）记录单击目标，松手未拖动时可正常打开节点面板。
            clickedSingleNodeIdRef.current = singleTarget ? nodeId : null;

            const world = screenToCanvas(event.clientX, event.clientY);
            dragRef.current = {
                isDraggingNode: true,
                hasMoved: false,
                startX: event.clientX,
                startY: event.clientY,
                clickedGroupId: clickedNode?.type === CanvasNodeType.Group ? nodeId : null,
                initialSelectedNodes,
            };
            startWorldRef.current = world;
            pendingNodeDragRef.current = { x: 0, y: 0 };
            draggedNodeIdsRef.current = initialSelectedNodes.map((item) => item.id);
            draggedNodesRef.current = currentNodes.filter((node) => dragIds.has(node.id) && !node.metadata?.locked);
            draggedRenderNodeIdSetRef.current = new Set(initialSelectedNodes.map((item) => item.id));
            frameDropIndexRef.current = buildCanvasGroupDropIndex(currentNodes);
            const collapsedHiddenIds = getHiddenNodeIdsByCollapsedGroups(currentNodes);
            // 折叠组拖拽时隐藏子节点需同步平移，但构造对齐包围盒必须排除隐藏子节点，避免包围盒被拉高与幽灵吸附。
            const visibleMovingNodes = currentNodes.filter(
                (node) => dragIds.has(node.id) && !node.metadata?.locked && !collapsedHiddenIds.has(node.id) && !isHiddenBatchChild(node, currentNodes),
            );
            const container = containerRef.current;
            const viewportSize = container && container.clientWidth > 0 && container.clientHeight > 0
                ? { width: container.clientWidth, height: container.clientHeight }
                : null;
            alignmentContextRef.current = createCanvasAlignmentContext(currentNodes, dragIds, {
                spatialIndex: spatialIndexRef?.current ?? null,
                nodeById: nodeByIdRef?.current ?? null,
                viewport: viewportRef.current,
                viewportSize,
                activeBounds: visibleMovingNodes.length ? getNodeBounds(visibleMovingNodes) : null,
                hiddenIds: collapsedHiddenIds,
            });
            startDragAltListeners(Boolean(event.altKey));
            lastFrameDropCheckRef.current = 0;
            historyPausedRef.current = true;
            nodeDraggingRef.current = true;
            setIsNodeDragging(true);
            const initialPreview: CanvasNodeDragPreview = { x: 0, y: 0, nodeIds: draggedRenderNodeIdSetRef.current };
            applyCanvasNodeDragPreview(containerRef.current, initialPreview);
            applyCanvasAlignmentGuides(containerRef.current, null);
        },
        [
            begin, interaction,
            alignmentContextRef,
            containerRef,
            dragRef,
            historyPausedRef,
            nodeByIdRef,
            nodeDraggingRef,
            nodesRef,
            onNodeBringToFront,
            screenToCanvas,
            selectedNodeIdsRef,
            setAgentReferenceNodeClick,
            setContextMenu,
            setDialogNodeId,
            setHoveredNodeId,
            setIsNodeDragging,
            setSelectedConnectionId,
            setSelectedNodeIds,
            setToolbarNodeId,
            spatialIndexRef,
            startDragAltListeners,
            viewportRef,
        ],
    );

    const finishNodeDrag = useCallback(
        (clientX?: number, clientY?: number, cancelled = false, altKey?: boolean) => {
            if (rafRef.current !== null) {
                cancelAnimationFrame(rafRef.current);
                rafRef.current = null;
            }
            const altDisabled = typeof altKey === "boolean" ? altKey : dragAltActiveRef.current;
            stopDragAltListeners();
            if (!dragRef.current.isDraggingNode) {
                applyCanvasNodeDragPreview(containerRef.current, null);
                applyCanvasAlignmentGuides(containerRef.current, null);
                setDropTargetGroupId(null);
                return;
            }

            const singleClickedId = clickedSingleNodeIdRef.current;
            clickedSingleNodeIdRef.current = null;
            const wasClick = !cancelled && clickOpensPanelRef.current && !dragRef.current.hasMoved && Boolean(singleClickedId);
            const clickedNodeId = dragRef.current.clickedGroupId || singleClickedId || dragRef.current.initialSelectedNodes[0]?.id;
            const currentViewport = viewportRef.current;
            const world = cancelled || clientX == null || clientY == null ? startWorldRef.current : screenToCanvas(clientX, clientY);
            const rawOffset = { x: world.x - startWorldRef.current.x, y: world.y - startWorldRef.current.y };
            const context = alignmentContextRef.current;
            let dx = rawOffset.x;
            let dy = rawOffset.y;
            if (!altDisabled && context) {
                const aligned = calculateCanvasAlignment(translateAlignmentBounds(context.movingBounds, rawOffset), context, currentViewport.k);
                dx = rawOffset.x + aligned.delta.x;
                dy = rawOffset.y + aligned.delta.y;
            }
            const shouldCommit = !cancelled && dragRef.current.hasMoved && clientX != null && clientY != null && (dx !== 0 || dy !== 0);
            const initialPositions = dragRef.current.initialSelectedNodes;
            const initialById = new Map(initialPositions.map((item) => [item.id, item]));

            historyPausedRef.current = false;
            nodeDraggingRef.current = false;
            applyCanvasNodeDragPreview(containerRef.current, null);
            applyCanvasAlignmentGuides(containerRef.current, null);
            setIsNodeDragging(false);
            if (shouldCommit) {
                const movedIds = new Set(draggedNodeIdsRef.current);
                const currentNodes = nodesRef.current;
                const positioned = currentNodes.map((node) => {
                    const initial = initialById.get(node.id);
                    if (!initial || node.metadata?.locked) return node;
                    const nextPosition = { x: initial.x + dx, y: initial.y + dy };
                    if (node.position.x === nextPosition.x && node.position.y === nextPosition.y) return node;
                    return { ...node, position: nextPosition };
                });
                const targetGroup = findGroupDropTargetFromIndex(
                    frameDropIndexRef.current,
                    draggedNodesRef.current,
                    movedIds,
                    { x: dx, y: dy },
                );
                if (targetGroup && isStackGroupNode(targetGroup)) {
                    // 先保留混合选区位移后的 positioned，再执行入堆；严禁在 setNodes updater 内部调用 setSelectedNodeIds 等副作用。
                    const added = addNodesToStack(positioned, targetGroup.id, Array.from(movedIds));
                    if (added.ok) {
                        nodesRef.current = added.nodes;
                        runWithCanvasChangeOrigin({ kind: "local-structure", entry: "drag" }, () => {
                            setNodes(added.nodes);
                        });
                        const nextSel = new Set([targetGroup.id]);
                        selectedNodeIdsRef.current = nextSel;
                        setSelectedNodeIds(nextSel);
                        const hiddenIds = getCanvasHiddenNodeIds(added.nodes);
                        setHoveredNodeId((cur) => (cur && hiddenIds.has(cur) ? null : cur));
                        setToolbarNodeId((cur) => (cur && hiddenIds.has(cur) ? null : cur));
                        setDialogNodeId((cur) => (cur && hiddenIds.has(cur) ? null : cur));
                        setSelectedConnectionId((cur) => {
                            if (!cur) return cur;
                            const conn = connectionsRef?.current.find((c) => c.id === cur);
                            if (!conn) return cur;
                            return hiddenIds.has(conn.fromNodeId) || hiddenIds.has(conn.toNodeId) ? null : cur;
                        });
                    } else {
                        // 入叠失败（如超出 50 节点上限）仍保留用户松手位置，避免节点意外弹回拖拽起点。
                        nodesRef.current = positioned;
                        runWithCanvasChangeOrigin({ kind: "local-structure", entry: "drag" }, () => {
                            setNodes(positioned);
                        });
                        if (added.reason) {
                            onWarning?.(added.reason);
                        }
                    }
                } else {
                    const nextNodes = targetGroup
                        ? snapNodesIntoGroup(movedIds, positioned, targetGroup)
                        : positioned.map((node) => {
                              if (node.metadata?.locked || !movedIds.has(node.id) || node.type === CanvasNodeType.Group) return node;
                              // 跟随父分组整体平移的子节点（含折叠态隐藏子节点）保持原 groupId，避免被折叠态高度误判脱组。
                              if (node.metadata?.groupId && movedIds.has(node.metadata.groupId)) return node;
                              const groupId = findContainingGroupId(node, positioned);
                              if (node.metadata?.groupId === groupId) return node;
                              return { ...node, metadata: { ...node.metadata, groupId } };
                          });
                    nodesRef.current = nextNodes;
                    runWithCanvasChangeOrigin({ kind: "local-structure", entry: "drag" }, () => {
                        setNodes(nextNodes);
                    });
                }
            }

            dragRef.current.isDraggingNode = false;
            dragRef.current.hasMoved = false;
            dragRef.current.clickedGroupId = null;
            dragRef.current.initialSelectedNodes = [];
            alignmentContextRef.current = null;
            frameDropIndexRef.current = null;
            draggedNodesRef.current = [];
            draggedNodeIdsRef.current = [];
            draggedRenderNodeIdSetRef.current = new Set();
            setDropTargetGroupId(null);
            if (wasClick && clickedNodeId) {
                const clickedNode = nodesRef.current.find((node) => node.id === clickedNodeId);
                setDialogNodeId(nodeSupportsBottomPanel(clickedNode?.type) ? clickedNodeId : null);
            }
        },
        [alignmentContextRef, connectionsRef, containerRef, dragRef, historyPausedRef, nodeDraggingRef, nodesRef, onWarning, rafRef, screenToCanvas, selectedNodeIdsRef, setDialogNodeId, setDropTargetGroupId, setHoveredNodeId, setIsNodeDragging, setNodes, setSelectedConnectionId, setSelectedNodeIds, setToolbarNodeId, stopDragAltListeners, viewportRef],
    );

    const handleNodeDragMove = useCallback(
        (event: PointerSample) => {
            if (!dragRef.current.isDraggingNode) return;
            if (typeof event.altKey === "boolean") dragAltActiveRef.current = event.altKey;
            const world = screenToCanvas(event.x, event.y);
            pendingNodeDragRef.current = { x: world.x - startWorldRef.current.x, y: world.y - startWorldRef.current.y };
            if (Math.abs(event.x - dragRef.current.startX) > 3 || Math.abs(event.y - dragRef.current.startY) > 3) dragRef.current.hasMoved = true;
            if (!dragRef.current.hasMoved) return;
            if (rafRef.current !== null) return;

            const lease = interaction.current;
            rafRef.current = requestAnimationFrame(() => {
                if (!lease?.active()) return;
                rafRef.current = null;
                applyCurrentDragPreview();
            });
        },
        [applyCurrentDragPreview, dragRef, interaction, rafRef, screenToCanvas],
    );

    const updateSelectionPreview = useCallback(
        (world: Position, commit: boolean) => {
            let gesture = selectionGestureRef.current;
            if (gesture.phase === "idle") return false;
            let selection = gesture.selection;
            if (gesture.phase === "pending") {
                const threshold = 4 / Math.max(viewportRef.current.k, 0.05);
                if (Math.hypot(world.x - selection.startWorldX, world.y - selection.startWorldY) < threshold) return false;
                selection = { ...selection, currentWorldX: world.x, currentWorldY: world.y, hitMode: resolveCanvasSelectionHitMode(selection.startWorldX, world.x) };
                gesture = { phase: "selecting", initialSelection: gesture.initialSelection, selection };
                selectionGestureRef.current = gesture;
                selectionBoxRef.current = selection;
                setSelectionBox(selection);
            }
            const bounds = createCanvasSelectionBounds(selection.startWorldX, selection.startWorldY, world.x, world.y);
            selection = { ...selection, currentWorldX: world.x, currentWorldY: world.y, hitMode: resolveCanvasSelectionHitMode(selection.startWorldX, world.x) };
            selectionGestureRef.current = { phase: "selecting", initialSelection: gesture.initialSelection, selection };
            selectionBoxRef.current = selection;
            applyCanvasSelectionPreview(containerRef.current, selection);
            const queryBounds = { ...bounds, right: Math.max(bounds.right, bounds.left + 0.01), bottom: Math.max(bounds.bottom, bounds.top + 0.01) };
            const hitNodeIds = new Set(
                spatialIndexCacheRef.current
                    .get(nodesRef.current)
                    .query(queryBounds)
                    .filter((node) => canvasSelectionHitsBounds(queryBounds, canvasNodeBounds(node), selection.hitMode))
                    .map((node) => node.id),
            );
            applyCanvasNodeSelectionPreview(containerRef.current, resolveCanvasSelectionPreviewDelta(gesture.initialSelection, hitNodeIds, selection.strategy));
            if (!commit) return true;
            const nextSelected = applyCanvasSelectionStrategy(gesture.initialSelection, hitNodeIds, selection.strategy);
            const same = nextSelected.size === selectedNodeIdsRef.current.size && [...nextSelected].every((id) => selectedNodeIdsRef.current.has(id));
            if (!same) {
                selectedNodeIdsRef.current = nextSelected;
                setSelectedNodeIds(nextSelected);
            }
            return true;
        },
        [containerRef, nodesRef, selectionBoxRef, selectedNodeIdsRef, setSelectedNodeIds, setSelectionBox, viewportRef],
    );

    const finishSelection = useCallback(
        (clientX: number, clientY: number) => {
            const gesture = selectionGestureRef.current;
            const hadPending = gesture.phase !== "idle";
            const strategy = gesture.phase === "idle" ? null : gesture.selection.strategy;
            if (selectionFrameRef.current !== null) cancelAnimationFrame(selectionFrameRef.current);
            selectionFrameRef.current = null;
            const wasSelecting = hadPending && updateSelectionPreview(screenToCanvas(clientX, clientY), true);
            clearSelectionGesture();
            if (hadPending && !wasSelecting && strategy === "replace") onDeselect();
        },
        [clearSelectionGesture, onDeselect, screenToCanvas, updateSelectionPreview],
    );

    handlers.current = {
        move(p) {
            if (dragRef.current.isDraggingNode) return handleNodeDragMove(p);
            pendingSelectionPointRef.current = screenToCanvas(p.x, p.y);
            if (selectionFrameRef.current !== null) return;
            const lease = interaction.current;
            selectionFrameRef.current = requestAnimationFrame(() => {
                if (!lease?.active()) return;
                selectionFrameRef.current = null;
                const world = pendingSelectionPointRef.current;
                if (world) updateSelectionPreview(world, false);
            });
        },
        up(p) {
            if (dragRef.current.isDraggingNode) {
                if (Math.abs(p.x - dragRef.current.startX) > 3 || Math.abs(p.y - dragRef.current.startY) > 3) {
                    dragRef.current.hasMoved = true;
                }
                finishNodeDrag(p.x, p.y, false, p.altKey);
            } else finishSelection(p.x, p.y);
        },
        abort() {
            if (dragRef.current.isDraggingNode) finishNodeDrag(undefined, undefined, true);
            else cancelSelectionGesture();
        },
    };
    useEffect(() => {
        if (isDraftProject) return;
        let wasConnected = false;
        return subscribeCanvasRealtime(projectId, (state, event) => {
            // 首次连接失败或重连中不能打断本地拖拽；只有已建立连接后掉线才取消当前手势。
            if (event !== "connection") return;
            if (wasConnected && !state.connected && interaction.current?.kind === "drag") interaction.cancel();
            wasConnected = state.connected;
        });
    }, [interaction, isDraftProject, projectId]);

    return { startCanvasSelection, handleNodeMouseDown };
}
