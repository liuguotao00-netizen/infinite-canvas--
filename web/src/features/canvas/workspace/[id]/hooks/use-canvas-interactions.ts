"use client";

import { useCallback, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent } from "react";
import { nanoid } from "nanoid";

import { useCanvasStore } from "@/features/canvas";
import { deleteCanvasProjectsWithRemoteSync } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasAgentConfig, type CanvasAssistantSession, type ConnectionHandle } from "@/shared/types/canvas";
import { getGenerationCount } from "../../canvas-generation-task-sync";import { createCanvasNode, getConnectionTargetAnchor, isHiddenBatchChild, normalizeConnection } from "../../utils/canvas-node-helpers";
import { useCanvasClipboard } from "../use-canvas-clipboard";
import { useCanvasDrag } from "../use-canvas-drag";
import { useCanvasShortcuts } from "../use-canvas-shortcuts";
import { CONNECTION_HANDLE_HIT_RADIUS, CONNECTION_NODE_HIT_PADDING, NODE_STATUS_SUCCESS, type ConnectionDropTarget, type PendingConnectionCreate } from "../canvas-page-shared";
import type { CanvasPageState } from "./use-canvas-page-state";
import type { useCanvasViewport } from "./use-canvas-viewport";
import type { useCanvasNodeActions } from "./use-canvas-node-actions";
import type { useCanvasHistory } from "./use-canvas-history";
import type { useCanvasImports } from "./use-canvas-imports";

type CanvasInteractionsDeps = Pick<CanvasPageState,
    | "message"
    | "navigate"
    | "historyPausedRef"
    | "rafRef"
    | "nodeDraggingRef"
    | "alignmentContextRef"
    | "dragRef"
    | "effectiveConfig"
    | "cleanupAssetImages"
    | "createProject"
    | "renameProject"
    | "deleteProjects"
    | "currentProject"
    | "nodesRef"
    | "setNodes"
    | "setConnections"
    | "setChatSessions"
    | "setActiveChatId"
    | "setAgentConfig"
    | "size"
    | "setSelectedNodeIds"
    | "setAgentReferenceNodeClick"
    | "selectedConnectionId"
    | "setSelectedConnectionId"
    | "setHoveredNodeId"
    | "setConnectionTargetNodeId"
    | "setPendingConnectionCreate"
    | "setMouseWorld"
    | "setSelectionBox"
    | "setContextMenu"
    | "setNodeCreatePosition"
    | "setToolbarNodeId"
    | "nodeImageSettingsOpen"
    | "setDialogNodeId"
    | "setInfoNodeId"
    | "setCropNodeId"
    | "setMaskEditNodeId"
    | "setTitleEditing"
    | "titleDraft"
    | "setTitleDraft"
    | "setIsNodeDragging"
    | "setDropTargetGroupId"
    | "setAlignmentGuides"
    | "referencePickerNodeId"
    | "resolvedAgentConfig"
    | "connectionsRef"
    | "selectedNodeIdsRef"
    | "viewportRef"
    | "connectingParamsRef"
    | "connectionTargetNodeIdRef"
    | "selectionBoxRef"
    | "pendingConnectionCreateRef"
    | "projectId"
>;
type CanvasViewportActions = ReturnType<typeof useCanvasViewport>;
type CanvasNodeActions = ReturnType<typeof useCanvasNodeActions>;
type CanvasHistoryActions = ReturnType<typeof useCanvasHistory>;
type CanvasImportActions = ReturnType<typeof useCanvasImports>;
type CanvasInteractionsExtras = {
    viewport: Pick<CanvasViewportActions, "screenToCanvas" | "getCanvasCenter" | "zoomCanvasIn" | "zoomCanvasOut" | "zoomToActualSize" | "fitCanvasContent">;
    nodeActions: Pick<CanvasNodeActions, "setConnecting" | "cancelPendingConnectionCreate" | "deleteNodes" | "deleteConnection" | "createGroupFromSelection">;
    history: Pick<CanvasHistoryActions, "undoCanvas" | "redoCanvas">;
    imports: Pick<CanvasImportActions, "createImageFileNode" | "createVideoFileNode">;
};

/** 剪贴板、快捷键、连线拖拽、画布鼠标与顶部/侧栏 UI 交互动作。 */
export function useCanvasInteractions(page: CanvasInteractionsDeps, extras: CanvasInteractionsExtras) {
    const { message, navigate, historyPausedRef, rafRef, nodeDraggingRef, alignmentContextRef, dragRef, effectiveConfig, cleanupAssetImages, createProject, renameProject, currentProject, nodesRef, setNodes, setConnections, setChatSessions, setActiveChatId, setAgentConfig, setSelectedNodeIds, setAgentReferenceNodeClick, selectedConnectionId, setSelectedConnectionId, setHoveredNodeId, setConnectionTargetNodeId, setPendingConnectionCreate, setMouseWorld, setSelectionBox, setContextMenu, setNodeCreatePosition, setToolbarNodeId, nodeImageSettingsOpen, setDialogNodeId, setInfoNodeId, setCropNodeId, setMaskEditNodeId, setTitleEditing, titleDraft, setTitleDraft, setIsNodeDragging, setDropTargetGroupId, setAlignmentGuides, referencePickerNodeId, resolvedAgentConfig, connectionsRef, selectedNodeIdsRef, viewportRef, connectingParamsRef, connectionTargetNodeIdRef, selectionBoxRef, pendingConnectionCreateRef, projectId } = page;
    const { screenToCanvas, getCanvasCenter, zoomCanvasIn, zoomCanvasOut, zoomToActualSize, fitCanvasContent } = extras.viewport;
    const { setConnecting, cancelPendingConnectionCreate, deleteNodes, deleteConnection, createGroupFromSelection } = extras.nodeActions;
    const { undoCanvas, redoCanvas } = extras.history;
    const { createImageFileNode, createVideoFileNode } = extras.imports;

    const { clipboardRef, copySelectedNodes, pasteCopiedNodes } = useCanvasClipboard({
        selectedNodeIdsRef,
        nodesRef,
        connectionsRef,
        getCanvasCenter,
        setNodes,
        setConnections,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setContextMenu,
        setDialogNodeId,
    });

    const keepNodeToolbar = useCallback(
        (nodeId: string) => {
            if (nodeDraggingRef.current || nodeImageSettingsOpen || !selectedNodeIdsRef.current.has(nodeId)) return;
            setToolbarNodeId(nodeId);
        },
        [nodeImageSettingsOpen],
    );

    const hideNodeToolbar = useCallback(() => { }, []);

    const connectNodes = useCallback(
        (current: ConnectionHandle, targetNodeId: string) => {
            if (current.nodeId === targetNodeId) return;

            const connection = normalizeConnection(current.nodeId, targetNodeId, nodesRef.current, current.handleType);
            if (!connection) {
                message.warning("配置节点之间不能连接");
                return;
            }
            const { fromNodeId, toNodeId } = connection;
            const exists = connectionsRef.current.some((conn) => conn.fromNodeId === fromNodeId && conn.toNodeId === toNodeId);
            if (!exists) {
                setConnections((prev) => [...prev, { id: `conn-${Date.now()}`, fromNodeId, toNodeId }]);
            }
            setContextMenu(null);
        },
        [message],
    );

    const createConnectedNode = useCallback(
        (type: CanvasNodeType, pending: PendingConnectionCreate) => {
            const metadata = type === CanvasNodeType.Config
                ? { model: effectiveConfig.imageModel || effectiveConfig.model, size: effectiveConfig.size, count: getGenerationCount(effectiveConfig.canvasImageCount || effectiveConfig.count) }
                : undefined;
            const newNode = createCanvasNode(type, pending.position, metadata);
            const connection = normalizeConnection(pending.connection.nodeId, newNode.id, [...nodesRef.current, newNode], pending.connection.handleType);
            if (!connection) {
                message.warning("配置节点之间不能连接");
                return;
            }
            setNodes((prev) => [...prev, newNode]);
            setConnections((prev) => [...prev, { id: nanoid(), ...connection }]);
            setSelectedNodeIds(new Set([newNode.id]));
            setSelectedConnectionId(null);
            if (type !== CanvasNodeType.Text && type !== CanvasNodeType.Audio && type !== CanvasNodeType.Director) setDialogNodeId(newNode.id);
            setPendingConnectionCreate(null);
            setConnecting(null);
        },
        [effectiveConfig.canvasImageCount, effectiveConfig.count, effectiveConfig.imageModel, effectiveConfig.model, effectiveConfig.size, message, setConnecting],
    );


    const getConnectionDropTarget = useCallback(
        (clientX: number, clientY: number, current: ConnectionHandle): ConnectionDropTarget => {
            const world = screenToCanvas(clientX, clientY);
            const scale = Math.max(viewportRef.current.k, 0.05);
            const padding = CONNECTION_NODE_HIT_PADDING / scale;
            const handleRadius = CONNECTION_HANDLE_HIT_RADIUS / scale;
            let isNearNode = false;
            let bestNodeId: string | null = null;
            let bestPriority = Number.POSITIVE_INFINITY;

            [...nodesRef.current]
                .filter((node) => !isHiddenBatchChild(node, nodesRef.current))
                .reverse()
                .forEach((node) => {
                    const anchor = getConnectionTargetAnchor(node, current);
                    const dx = world.x - anchor.x;
                    const dy = world.y - anchor.y;
                    const hitsHandle = dx * dx + dy * dy <= handleRadius * handleRadius;
                    const hitsInside = world.x >= node.position.x && world.x <= node.position.x + node.width && world.y >= node.position.y && world.y <= node.position.y + node.height;
                    const hitsExpanded = world.x >= node.position.x - padding && world.x <= node.position.x + node.width + padding && world.y >= node.position.y - padding && world.y <= node.position.y + node.height + padding;

                    if (!hitsHandle && !hitsInside && !hitsExpanded) return;
                    isNearNode = true;
                    if (node.id === current.nodeId || !normalizeConnection(current.nodeId, node.id, nodesRef.current, current.handleType)) return;

                    const priority = hitsInside ? 0 : hitsHandle ? 1 : 2;
                    if (priority < bestPriority) {
                        bestNodeId = node.id;
                        bestPriority = priority;
                    }
                });

            return { nodeId: bestNodeId, isNearNode };
        },
        [screenToCanvas],
    );

    const createAndOpenProject = useCallback(() => {
        const id = createProject(`没烦恼创作 ${useCanvasStore.getState().projects.length + 1}`);
        navigate(`/canvas/${id}`);
    }, [createProject, navigate]);

    const deleteCurrentProject = useCallback(() => {
        void deleteCanvasProjectsWithRemoteSync([projectId])
            .then(() => {
                cleanupAssetImages();
                navigate("/canvas");
            })
            .catch((error) => {
                message.error(error instanceof Error ? `删除失败，已保留待同步删除记录：${error.message}` : "删除失败，已保留待同步删除记录");
            });
    }, [cleanupAssetImages, message, projectId, navigate]);


    const handleCanvasMouseDown = useCallback(
        (event: ReactPointerEvent<HTMLDivElement>) => {
            setContextMenu(null);
            setNodeCreatePosition(null);
            setHoveredNodeId(null);
            setToolbarNodeId(null);
            setDialogNodeId(null);
            if (pendingConnectionCreateRef.current) cancelPendingConnectionCreate();
            if (event.button !== 0) return;
            setAgentReferenceNodeClick((current) => ({ ...current, nodeId: null }));

            const world = screenToCanvas(event.clientX, event.clientY);
            const nextSelectionBox = {
                startWorldX: world.x,
                startWorldY: world.y,
                currentWorldX: world.x,
                currentWorldY: world.y,
                additive: event.shiftKey,
                initialSelectedNodeIds: event.shiftKey ? Array.from(selectedNodeIdsRef.current) : [],
            };
            selectionBoxRef.current = nextSelectionBox;
            setSelectionBox(nextSelectionBox);
            if (!event.shiftKey) {
                setSelectedNodeIds(new Set());
            }

            setSelectedConnectionId(null);
        },
        [cancelPendingConnectionCreate, screenToCanvas],
    );

    const { handleNodeMouseDown, finishNodeDrag, handleGlobalMouseMove, handleGlobalPointerMove, handleGlobalMouseUp } = useCanvasDrag({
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
    });

    const createTextNodeFromClipboard = useCallback(
        (text: string) => {
            const trimmed = text.trim();
            if (!trimmed) return false;

            const node = {
                ...createCanvasNode(CanvasNodeType.Text, getCanvasCenter(), { content: trimmed, status: NODE_STATUS_SUCCESS }),
                title: trimmed.slice(0, 32) || "剪切板文本",
            };

            setNodes((prev) => [...prev, node]);
            setSelectedNodeIds(new Set([node.id]));
            setSelectedConnectionId(null);
            setContextMenu(null);
            setDialogNodeId(node.id);
            return true;
        },
        [getCanvasCenter],
    );

    const pasteSystemClipboard = useCallback(async (data: DataTransfer) => {
        let files = Array.from(data.files);
        const text = data.getData("text/plain");
        if (data.types.some((type) => type.startsWith("image/")) && navigator.clipboard?.read) {
            try {
                const items = await navigator.clipboard.read();
                const imageItem = items.find((item) => item.types.some((type) => type.startsWith("image/")));
                const imageType = imageItem?.types.find((type) => type.startsWith("image/"));
                if (imageItem && imageType) {
                    const blob = await imageItem.getType(imageType);
                    files = [new File([blob], "clipboard-image.png", { type: imageType })];
                }
            } catch {
                if (!files.length && !text.trim()) {
                    message.warning("读取剪贴板图片失败");
                    return;
                }
            }
        }

        const mediaFiles = files.filter((file) => file.size > 0 && (file.type.startsWith("image/") || file.type.startsWith("video/")));
        if (mediaFiles.length !== files.length) message.warning("仅支持粘贴非空的图片和视频文件");
        if (mediaFiles.length) {
            const center = getCanvasCenter();
            mediaFiles.forEach((file, index) => {
                const position = { x: center.x + index * 48, y: center.y + index * 48 };
                const task = file.type.startsWith("video/") ? createVideoFileNode(file, position) : createImageFileNode(file, position, false, "已从剪切板添加图片");
                void task.catch((error) => message.error(error instanceof Error ? error.message : "文件导入失败"));
            });
            return;
        }

        if (createTextNodeFromClipboard(text)) message.success("已从剪切板添加文本");
        else if (!files.length) message.warning("剪贴板中没有可粘贴的文本、图片或视频");
    }, [createImageFileNode, createTextNodeFromClipboard, createVideoFileNode, getCanvasCenter, message]);

    useCanvasShortcuts({
        selectedNodeIdsRef,
        nodesRef,
        clipboardRef,
        selectedConnectionId,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setContextMenu,
        setSelectionBox,
        setNodeCreatePosition,
        setConnecting,
        setHoveredNodeId,
        setToolbarNodeId,
        setDialogNodeId,
        setInfoNodeId,
        setCropNodeId,
        setMaskEditNodeId,
        setPendingConnectionCreate,
        copySelectedNodes,
        pasteCopiedNodes,
        pasteSystemClipboard,
        undoCanvas,
        redoCanvas,
        createGroupFromSelection,
        deleteNodes,
        deleteConnection,
        zoomCanvasIn,
        zoomCanvasOut,
        zoomToActualSize,
        fitCanvasContent,
    });

    const handleConnectStart = useCallback(
        (event: ReactMouseEvent, nodeId: string, handleType: "source" | "target") => {
            event.stopPropagation();
            setMouseWorld(screenToCanvas(event.clientX, event.clientY));
            setConnecting({ nodeId, handleType });
            connectionTargetNodeIdRef.current = null;
            setConnectionTargetNodeId(null);
            setSelectedConnectionId(null);
        },
        [screenToCanvas, setConnecting],
    );

    const handleAssistantSessionsChange = useCallback((sessions: CanvasAssistantSession[], activeId: string | null) => {
        setChatSessions(sessions);
        setActiveChatId(activeId);
    }, []);

    const handleAgentConfigChange = useCallback((patch: Partial<CanvasAgentConfig>) => {
        setAgentConfig((current) => ({ ...(current || resolvedAgentConfig), ...patch }));
    }, [resolvedAgentConfig]);

    const startTitleEditing = useCallback(() => {
        setTitleDraft(currentProject?.title || "未命名画布");
        setTitleEditing(true);
    }, [currentProject?.title]);

    const finishTitleEditing = useCallback(() => {
        const nextTitle = titleDraft.trim();
        if (nextTitle) renameProject(projectId, nextTitle);
        setTitleEditing(false);
    }, [projectId, renameProject, titleDraft]);

    const handleCanvasContextMenu = useCallback((event: ReactMouseEvent) => {
        const target = event.target as HTMLElement;
        if (target.closest("[data-node-id],[data-connection-id]")) return;
        event.preventDefault();
    }, []);

    const handleCanvasDoubleClick = useCallback(
        (event: ReactMouseEvent) => {
            if (referencePickerNodeId) return;
            setContextMenu(null);
            setNodeCreatePosition(screenToCanvas(event.clientX, event.clientY));
        },
        [referencePickerNodeId, screenToCanvas],
    );

    return {
        clipboardRef,
        copySelectedNodes,
        pasteCopiedNodes,
        keepNodeToolbar,
        hideNodeToolbar,
        connectNodes,
        createConnectedNode,
        getConnectionDropTarget,
        createAndOpenProject,
        deleteCurrentProject,
        handleCanvasMouseDown,
        handleNodeMouseDown,
        finishNodeDrag,
        handleGlobalMouseMove,
        handleGlobalPointerMove,
        handleGlobalMouseUp,
        createTextNodeFromClipboard,
        pasteSystemClipboard,
        handleConnectStart,
        handleAssistantSessionsChange,
        handleAgentConfigChange,
        startTitleEditing,
        finishTitleEditing,
        handleCanvasContextMenu,
        handleCanvasDoubleClick,
    };
}

export type CanvasInteractionsModel = ReturnType<typeof useCanvasInteractions>;
