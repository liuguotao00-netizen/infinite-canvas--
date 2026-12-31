import { useCallback, useEffect, useRef, type MouseEvent as ReactMouseEvent, type MutableRefObject, type PointerEvent as ReactPointerEvent } from "react";
import { useCanvasConnection } from "./use-canvas-connection";

import { canvasDraftNavigationState, useCanvasStore } from "@/features/canvas";
import { CANVAS_CONNECTION_HIT_BLOCKER_SELECTOR, CANVAS_CONNECTION_HIT_TOLERANCE_PX, hitTestCanvasConnections } from "@/features/canvas/lib/canvas-connection-geometry";
import { bringCanvasNodeToFront } from "@/features/canvas/lib/canvas-node-stack-order";
import type { CanvasSpatialIndex } from "@/features/canvas/lib/canvas-spatial-index";
import { getCanvasLiveViewport } from "@/features/canvas/viewport/live";
import { deleteCanvasProjectsWithRemoteSync, hasRemoteUserDataSyncSession, saveRemoteCanvasIfDirty } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasAgentConfig, type CanvasAssistantSession, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { createCanvasNode } from "../../utils/canvas-node-helpers";
import { classifyClipboardUrl, parseCanvasClipboardToken } from "../../utils/canvas-clipboard";
import { readImageMeta } from "@/shared/lib/image-utils";
import { useCanvasClipboard } from "../use-canvas-clipboard";
import { useCanvasSelectionController } from "./use-canvas-selection-controller";
import { registerCanvasShortcutCommands } from "../canvas-shortcut-commands";
import { useCanvasShortcuts } from "../use-canvas-shortcuts";
import { NODE_STATUS_SUCCESS } from "../canvas-page-shared";
import type { CanvasPageState } from "./use-canvas-page-state";
import type { useCanvasViewport } from "./use-canvas-viewport";
import type { useCanvasNodeActions } from "./use-canvas-node-actions";
import type { CanvasEditor } from "../../../editor/canvas-editor";
import type { useCanvasImports } from "./use-canvas-imports";
import type { CanvasExtraToolsModel } from "./use-canvas-extra-tools";

type CanvasInteractionsDeps = Pick<CanvasPageState,
    | "message"
    | "navigate"
    | "historyPausedRef"
    | "containerRef"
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
    | "isDraftProject"
    | "nodesRef"
    | "setNodes"
    | "setConnections"
    | "setConnectingParams"
    | "setChatSessions"
    | "setActiveChatId"
    | "setAgentConfig"
    | "size"
    | "setSelectedNodeIds"
    | "setAgentReferenceNodeClick"
    | "selectedConnectionId"
    | "setSelectedConnectionId"
    | "connectionStyle"
    | "setHoveredNodeId"
    | "setConnectionTargetNodeId"
    | "setConnectionApproach"
    | "setNodeStackOrder"
    | "setPendingConnectionCreate"
    | "setSelectionBox"
    | "setContextMenu"
    | "setNodeCreatePosition"
    | "setToolbarNodeId"
    | "nodeImageSettingsOpen"
    | "setDialogNodeId"
    | "setInfoNodeId"
    | "setCropNodeId"
    | "setTitleEditing"
    | "titleDraft"
    | "setTitleDraft"
    | "setIsNodeDragging"
    | "setDropTargetGroupId"
    | "cancelInteractionMode"
    | "referencePickerNodeId"
    | "resolvedAgentConfig"
    | "connectionsRef"
    | "selectedNodeIdsRef"
    | "viewportRef"
    | "selectionBoxRef"
    | "projectId"
    | "commitProjectPatch"
> & Partial<Pick<CanvasPageState, "agentPanel" | "setAgentPanel" | "setAssistantMounted" | "setShortcutsOpen">>;
type CanvasViewportActions = ReturnType<typeof useCanvasViewport>;
type CanvasNodeActions = ReturnType<typeof useCanvasNodeActions>;
type CanvasImportActions = ReturnType<typeof useCanvasImports>;
type CanvasInteractionsExtras = {
    viewport: Pick<CanvasViewportActions, "screenToCanvas" | "getCanvasCenter" | "zoomCanvasIn" | "zoomCanvasOut" | "zoomToActualSize" | "fitCanvasContent" | "fitCanvasSelection">;
    nodeActions: Pick<CanvasNodeActions, "deleteNodes" | "deleteConnection" | "createGroupFromSelection" | "deselectCanvas"> & Partial<Pick<CanvasNodeActions, "duplicateNode">>;
    stackActions?: { createStackFromSelection: () => string | null };
    editor: CanvasEditor;
    imports: Pick<CanvasImportActions, "createImageFileNode" | "createVideoFileNode">;
    extraTools?: Pick<CanvasExtraToolsModel, "setSearchOpen" | "toggleFocusMode" | "startBatchConnect" | "handleEscapePriority">;
    spatialIndexRef?: MutableRefObject<CanvasSpatialIndex<string> | null>;
    nodeByIdRef?: MutableRefObject<ReadonlyMap<string, CanvasNodeData> | null>;
    connectionSpatialIndexRef?: MutableRefObject<CanvasSpatialIndex<{ connection: CanvasConnection; fromId: string; toId: string }> | null>;
    visibleConnectionsByIdRef?: MutableRefObject<ReadonlyMap<string, CanvasConnection> | null>;
};

/** 剪贴板、快捷键、连线拖拽、画布鼠标与顶部/侧栏 UI 交互动作。 */
export function useCanvasInteractions(page: CanvasInteractionsDeps, extras: CanvasInteractionsExtras) {
    const { message, navigate, historyPausedRef, containerRef, rafRef, nodeDraggingRef, alignmentContextRef, dragRef, cleanupAssetImages, createProject, renameProject, currentProject, isDraftProject, nodesRef, setNodes, setConnections, setChatSessions, setActiveChatId, setAgentConfig, setSelectedNodeIds, setAgentReferenceNodeClick, selectedConnectionId, setSelectedConnectionId, connectionStyle, setHoveredNodeId, setNodeStackOrder, setSelectionBox, setContextMenu, setNodeCreatePosition, setToolbarNodeId, nodeImageSettingsOpen, setDialogNodeId, setInfoNodeId, setCropNodeId, setTitleEditing, titleDraft, setTitleDraft, setIsNodeDragging, setDropTargetGroupId, cancelInteractionMode, referencePickerNodeId, resolvedAgentConfig, connectionsRef, selectedNodeIdsRef, viewportRef, selectionBoxRef, projectId, commitProjectPatch, agentPanel, setAgentPanel, setAssistantMounted, setShortcutsOpen } = page;
    const { screenToCanvas, getCanvasCenter, zoomCanvasIn, zoomCanvasOut, zoomToActualSize, fitCanvasContent, fitCanvasSelection } = extras.viewport;
    const { deleteNodes, deleteConnection, createGroupFromSelection, deselectCanvas, duplicateNode } = extras.nodeActions;
    const stackActions = extras.stackActions;
    const { editor, spatialIndexRef, nodeByIdRef, connectionSpatialIndexRef, visibleConnectionsByIdRef } = extras;
    const { createImageFileNode, createVideoFileNode } = extras.imports;
    const extraTools = extras.extraTools;
    const connectionStyleRef = useRef(connectionStyle);
    connectionStyleRef.current = connectionStyle;
    const agentPanelOpenRef = useRef(Boolean(agentPanel?.open));
    agentPanelOpenRef.current = Boolean(agentPanel?.open);

    const toggleAgentPanel = useCallback(() => {
        if (!setAgentPanel || !setAssistantMounted) return;
        const panel = document.querySelector<HTMLElement>("[data-canvas-agent-panel]");
        const focusedInsideAgent = Boolean(panel && document.activeElement && panel.contains(document.activeElement));
        if (agentPanelOpenRef.current && focusedInsideAgent) {
            setAgentPanel((current) => ({ ...current, open: false }));
            setAssistantMounted(false);
            return;
        }
        setAssistantMounted(true);
        setAgentPanel((current) => ({ ...current, open: true }));
        window.requestAnimationFrame(() => {
            const input = document.querySelector<HTMLElement>('[data-canvas-agent-panel] [contenteditable="true"], [data-canvas-agent-panel] textarea');
            input?.focus();
        });
    }, [setAgentPanel, setAssistantMounted]);

    const saveCanvasNow = useCallback(() => {
        if (!hasRemoteUserDataSyncSession() || isDraftProject) {
            message.success("画布已在本地保存");
            return;
        }
        void saveRemoteCanvasIfDirty(projectId)
            .then((saved) => {
                message.success(saved ? "画布已同步保存" : "画布已是最新状态");
            })
            .catch((error) => {
                message.error(error instanceof Error ? error.message : "画布保存失败");
            });
    }, [isDraftProject, message, projectId]);

    const openShortcutsModal = useCallback(() => {
        setShortcutsOpen?.((current) => !current);
    }, [setShortcutsOpen]);

    useEffect(
        () =>
            registerCanvasShortcutCommands(editor.tools, {
                zoomIn: zoomCanvasIn,
                zoomOut: zoomCanvasOut,
                zoomActual: zoomToActualSize,
                fitContent: fitCanvasContent,
                fitSelection: fitCanvasSelection,
                createGroup: () => {
                    createGroupFromSelection();
                },
                createStack: stackActions ? () => { stackActions.createStackFromSelection(); } : undefined,
                deleteConnection: () => {
                    if (selectedConnectionId) deleteConnection(selectedConnectionId);
                },
                searchNodes: extraTools ? () => extraTools.setSearchOpen(true) : undefined,
                toggleFocusMode: extraTools?.toggleFocusMode,
                startBatchConnect: extraTools?.startBatchConnect,
                toggleAgent: setAgentPanel && setAssistantMounted ? toggleAgentPanel : undefined,
                saveCanvas: saveCanvasNow,
                openShortcuts: setShortcutsOpen ? openShortcutsModal : undefined,
                duplicateVariant: duplicateNode
                    ? () => {
                          const selected = selectedNodeIdsRef.current;
                          if (selected.size !== 1) return;
                          const nodeId = selected.values().next().value as string;
                          const target = nodesRef.current.find((item) => item.id === nodeId);
                          if (!target?.metadata || target.type === CanvasNodeType.Group || target.type === CanvasNodeType.Director) return;
                          duplicateNode(nodeId, "variant");
                      }
                    : undefined,
            }),
        [createGroupFromSelection, deleteConnection, duplicateNode, editor, extraTools, fitCanvasContent, fitCanvasSelection, openShortcutsModal, saveCanvasNow, selectedConnectionId, setAgentPanel, setAssistantMounted, setShortcutsOpen, stackActions, toggleAgentPanel, zoomCanvasIn, zoomCanvasOut, zoomToActualSize],
    );

    const { clipboardRef, copyNodesToClipboard, copySelectedNodes, pasteCopiedNodes } = useCanvasClipboard({
        projectId,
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
        commitProjectPatch,
        onWarning: message.warning,
    });

    const toolbarHideTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const clearToolbarHideTimer = useCallback(() => {
        if (toolbarHideTimerRef.current === null) return;
        clearTimeout(toolbarHideTimerRef.current);
        toolbarHideTimerRef.current = null;
    }, []);

    const keepNodeToolbar = useCallback(
        (nodeId: string) => {
            if (nodeDraggingRef.current || nodeImageSettingsOpen || !selectedNodeIdsRef.current.has(nodeId)) return;
            clearToolbarHideTimer();
            setToolbarNodeId(nodeId);
        },
        [clearToolbarHideTimer, nodeImageSettingsOpen],
    );

    const hideNodeToolbar = useCallback(() => {
        clearToolbarHideTimer();
        toolbarHideTimerRef.current = setTimeout(() => {
            toolbarHideTimerRef.current = null;
            setToolbarNodeId((current) => {
                const selected = selectedNodeIdsRef.current;
                return nodeDraggingRef.current || nodeImageSettingsOpen || (current && selected.size === 1 && selected.has(current)) ? current : null;
            });
        }, 120);
    }, [clearToolbarHideTimer, nodeImageSettingsOpen]);

    useEffect(() => () => clearToolbarHideTimer(), [clearToolbarHideTimer]);

    const connection = useCanvasConnection(page, editor, screenToCanvas);

    const createAndOpenProject = useCallback(() => {
        const id = createProject(`没烦恼创作 ${useCanvasStore.getState().projects.length + 1}`);
        navigate(`/canvas/${id}`, { state: canvasDraftNavigationState(id) });
    }, [createProject, navigate]);

    const deleteCurrentProject = useCallback(() => {
        const store = useCanvasStore.getState();
        const isPersisted = store.projects.some((project) => project.id === projectId);
        const isDraft = isDraftProject || Object.prototype.hasOwnProperty.call(store.draftProjects, projectId);
        if (isDraft && !isPersisted) {
            // 未物化空白草稿直接同步清理内存草稿表与 history.state 草稿凭证，不发无谓的远端删草稿队列，避免浏览器后退复活。
            store.deleteProjects([projectId]);
            cleanupAssetImages();
            navigate("/canvas", { replace: true });
            return;
        }
        void deleteCanvasProjectsWithRemoteSync([projectId])
            .then(() => {
                cleanupAssetImages();
                navigate("/canvas");
            })
            .catch((error) => {
                message.error(error instanceof Error ? `删除失败，已保留待同步删除记录：${error.message}` : "删除失败，已保留待同步删除记录");
            });
    }, [cleanupAssetImages, isDraftProject, message, projectId, navigate]);


    const bringNodeToFront = useCallback((nodeId: string) => {
        setNodeStackOrder((current) => bringCanvasNodeToFront(current, nodeId));
    }, []);
    const { startCanvasSelection, handleNodeMouseDown } = useCanvasSelectionController({
        interaction: editor.interaction,
        projectId,
        isDraftProject,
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
        onDeselect: deselectCanvas,
        onNodeBringToFront: bringNodeToFront,
        onWarning: (text) => message.warning(text),
        screenToCanvas,
    });

    const handleCanvasMouseDown = useCallback(
        (event: ReactPointerEvent<HTMLDivElement>) => {
            setContextMenu(null);
            setNodeCreatePosition(null);
            setHoveredNodeId(null);
            setToolbarNodeId(null);
            setDialogNodeId(null);
            if (event.button !== 0) return;
            setAgentReferenceNodeClick((current) => ({ ...current, nodeId: null }));
            startCanvasSelection(event);
        },
        [setAgentReferenceNodeClick, setContextMenu, setDialogNodeId, setHoveredNodeId, setNodeCreatePosition, setToolbarNodeId, startCanvasSelection],
    );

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

        const urlMedia = classifyClipboardUrl(text);
        if (urlMedia) {
            const center = getCanvasCenter();
            if (urlMedia.kind === "share") {
                const node = { ...createCanvasNode(CanvasNodeType.Text, center, { content: urlMedia.url, status: NODE_STATUS_SUCCESS }), title: "画布分享链接" };
                setNodes((prev) => [...prev, node]);
                setSelectedNodeIds(new Set([node.id]));
                setSelectedConnectionId(null);
                setContextMenu(null);
                setDialogNodeId(node.id);
                message.success("已添加画布分享链接");
                return;
            }
            let width = urlMedia.kind === "video" ? 420 : 320;
            let height = urlMedia.kind === "video" ? 236 : 240;
            if (urlMedia.kind === "image") {
                try {
                    const meta = await readImageMeta(urlMedia.url);
                    if (meta.width > 0 && meta.height > 0) {
                        const scale = Math.min(1, 420 / meta.width, 420 / meta.height);
                        width = Math.max(1, Math.round(meta.width * scale));
                        height = Math.max(1, Math.round(meta.height * scale));
                    }
                } catch {
                    // 远程图片受跨域限制时保留默认尺寸与地址，由节点加载后再回读自然尺寸。
                }
            }
            const node = {
                ...createCanvasNode(urlMedia.kind === "video" ? CanvasNodeType.Video : CanvasNodeType.Image, center, {
                    content: urlMedia.url,
                    status: NODE_STATUS_SUCCESS,
                    ...(urlMedia.kind === "image" ? { naturalWidth: width, naturalHeight: height } : { mimeType: "video/mp4" }),
                }),
                title: urlMedia.kind === "video" ? "剪贴板视频" : "剪贴板图片",
                width,
                height,
            };
            setNodes((prev) => [...prev, node]);
            setSelectedNodeIds(new Set([node.id]));
            setSelectedConnectionId(null);
            setContextMenu(null);
            setDialogNodeId(node.id);
            message.success(urlMedia.kind === "video" ? "已从剪贴板添加视频地址" : "已从剪贴板添加图片地址");
            return;
        }
        if (createTextNodeFromClipboard(text)) message.success("已从剪切板添加文本");
        else if (!files.length) message.warning("剪贴板中没有可粘贴的文本、图片或视频");
    }, [createImageFileNode, createTextNodeFromClipboard, createVideoFileNode, getCanvasCenter, message]);

    /** 右键空白处「粘贴」统一入口：同时支持系统剪贴板图片/文本与画布内复制节点。 */
    const pasteFromClipboardAt = useCallback(
        async (worldPosition?: { x: number; y: number }) => {
            const targetPosition = worldPosition || getCanvasCenter();
            if (typeof navigator !== "undefined" && navigator.clipboard) {
                try {
                    if (typeof navigator.clipboard.read === "function") {
                        const items = await navigator.clipboard.read();
                        for (const item of items) {
                            const imageType = item.types.find((type) => type.startsWith("image/"));
                            if (imageType) {
                                const blob = await item.getType(imageType);
                                if (blob.size > 0) {
                                    const file = new File([blob], "clipboard-image.png", { type: imageType });
                                    await createImageFileNode(file, targetPosition, false, "已从剪切板添加图片");
                                    return;
                                }
                            }
                        }
                    }
                } catch {
                    // 浏览器未授予 clipboard.read 权限时降级读文本或画布内部剪贴板。
                }
                try {
                    if (typeof navigator.clipboard.readText === "function") {
                        const rawText = await navigator.clipboard.readText();
                        const token = parseCanvasClipboardToken({ getData: (type) => (type === "text/plain" ? rawText : "") });
                        if (token && pasteCopiedNodes(token, worldPosition)) return;
                        if (rawText.trim()) {
                            const node = {
                                ...createCanvasNode(CanvasNodeType.Text, targetPosition, { content: rawText.trim(), status: NODE_STATUS_SUCCESS }),
                                title: rawText.trim().slice(0, 32) || "剪切板文本",
                            };
                            setNodes((prev) => [...prev, node]);
                            setSelectedNodeIds(new Set([node.id]));
                            setSelectedConnectionId(null);
                            setContextMenu(null);
                            setDialogNodeId(node.id);
                            message.success("已从剪切板添加文本");
                            return;
                        }
                    }
                } catch {
                    // 读取系统文本被拒时回退到画布内存剪贴板。
                }
            }
            if (!pasteCopiedNodes(undefined, worldPosition)) {
                message.info("剪贴板暂无可粘贴的内容");
            }
        },
        [createImageFileNode, getCanvasCenter, message, pasteCopiedNodes, setContextMenu, setDialogNodeId, setNodes, setSelectedConnectionId, setSelectedNodeIds],
    );

    useCanvasShortcuts({
        selectedNodeIdsRef,
        nodesRef,
        clipboardRef,
        selectedConnectionId,
        setSelectedConnectionId,
        setContextMenu,
        setSelectionBox,
        setNodeCreatePosition,
        setHoveredNodeId,
        setToolbarNodeId,
        setDialogNodeId,
        setInfoNodeId,
        setCropNodeId,
        copySelectedNodes,
        pasteCopiedNodes,
        pasteSystemClipboard,
        deleteNodes,
        onEscapePriority: extraTools?.handleEscapePriority,
        cancelInteractionMode,
        editor,
        // 复制/粘贴事件仍带 ClipboardEvent/DataTransfer；键盘命令全部经注册表执行。
    });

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

    const hitTestConnection = useCallback(
        (clientX: number, clientY: number): string | null => {
            const container = containerRef.current;
            const connectionSpatialIndex = connectionSpatialIndexRef?.current;
            const connectionsById = visibleConnectionsByIdRef?.current;
            const nodeById = nodeByIdRef?.current;
            if (!container || !connectionSpatialIndex || !connectionsById || !nodeById || connectionsById.size === 0) {
                return null;
            }
            const rect = container.getBoundingClientRect();
            const liveViewport = getCanvasLiveViewport(container);
            const scale = Math.max(liveViewport.k || 1, 0.05);
            const point = {
                x: (clientX - rect.left - liveViewport.x) / scale,
                y: (clientY - rect.top - liveViewport.y) / scale,
            };
            return hitTestCanvasConnections({
                point,
                tolerance: CANVAS_CONNECTION_HIT_TOLERANCE_PX / scale,
                connectionSpatialIndex,
                connectionsById,
                nodeById,
                connectionStyle: connectionStyleRef.current,
            });
        },
        [connectionSpatialIndexRef, containerRef, nodeByIdRef, visibleConnectionsByIdRef],
    );

    const handleSelectConnection = useCallback(
        (connectionId: string) => {
            setSelectedConnectionId(connectionId);
            setSelectedNodeIds(new Set());
            setToolbarNodeId(null);
            setContextMenu(null);
        },
        [setContextMenu, setSelectedConnectionId, setSelectedNodeIds, setToolbarNodeId],
    );

    const handleCanvasContextMenu = useCallback(
        (event: ReactMouseEvent) => {
            const target = event.target as HTMLElement;
            if (target.closest(`${CANVAS_CONNECTION_HIT_BLOCKER_SELECTOR},[data-resize-handle],[data-connection-id],[data-connection-reconnect-handle]`)) return;
            const hitConnectionId = hitTestConnection(event.clientX, event.clientY);
            event.preventDefault();
            if (hitConnectionId) {
                setSelectedConnectionId(hitConnectionId);
                setSelectedNodeIds(new Set());
                setToolbarNodeId(null);
                setContextMenu({ type: "connection", x: event.clientX, y: event.clientY, connectionId: hitConnectionId });
                return;
            }
            setToolbarNodeId(null);
            setContextMenu({
                type: "canvas",
                x: event.clientX,
                y: event.clientY,
                worldPosition: screenToCanvas(event.clientX, event.clientY),
            });
        },
        [hitTestConnection, screenToCanvas, setContextMenu, setSelectedConnectionId, setSelectedNodeIds, setToolbarNodeId],
    );

    const handleCanvasDoubleClick = useCallback(
        (event: ReactMouseEvent) => {
            if (referencePickerNodeId) return;
            if (hitTestConnection(event.clientX, event.clientY)) return;
            setContextMenu(null);
            setNodeCreatePosition(screenToCanvas(event.clientX, event.clientY));
        },
        [hitTestConnection, referencePickerNodeId, screenToCanvas, setContextMenu, setNodeCreatePosition],
    );

    return {
        clipboardRef,
        copyNodesToClipboard,
        copySelectedNodes,
        pasteCopiedNodes,
        pasteFromClipboardAt,
        keepNodeToolbar,
        hideNodeToolbar,
        ...connection,
        createAndOpenProject,
        deleteCurrentProject,
        handleCanvasMouseDown,
        handleNodeMouseDown,
        handleSelectConnection,
        hitTestConnection,
        createTextNodeFromClipboard,
        pasteSystemClipboard,
        handleAssistantSessionsChange,
        handleAgentConfigChange,
        startTitleEditing,
        finishTitleEditing,
        handleCanvasContextMenu,
        handleCanvasDoubleClick,
    };
}

export type CanvasInteractionsModel = ReturnType<typeof useCanvasInteractions>;
