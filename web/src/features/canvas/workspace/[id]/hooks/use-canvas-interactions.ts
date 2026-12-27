import { useCallback, useEffect, useRef, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent } from "react";
import { useCanvasConnection } from "./use-canvas-connection";

import { useCanvasStore } from "@/features/canvas";
import { bringCanvasNodeToFront } from "@/features/canvas/lib/canvas-node-stack-order";
import { deleteCanvasProjectsWithRemoteSync } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasAgentConfig, type CanvasAssistantSession } from "@/shared/types/canvas";
import { createCanvasNode } from "../../utils/canvas-node-helpers";
import { classifyClipboardUrl } from "../../utils/canvas-clipboard";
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
    | "setMaskEditNodeId"
    | "setTitleEditing"
    | "titleDraft"
    | "setTitleDraft"
    | "setIsNodeDragging"
    | "setDropTargetGroupId"
    | "referencePickerNodeId"
    | "resolvedAgentConfig"
    | "connectionsRef"
    | "selectedNodeIdsRef"
    | "viewportRef"
    | "selectionBoxRef"
    | "projectId"
    | "commitProjectPatch"
>;
type CanvasViewportActions = ReturnType<typeof useCanvasViewport>;
type CanvasNodeActions = ReturnType<typeof useCanvasNodeActions>;
type CanvasImportActions = ReturnType<typeof useCanvasImports>;
type CanvasInteractionsExtras = {
    viewport: Pick<CanvasViewportActions, "screenToCanvas" | "getCanvasCenter" | "zoomCanvasIn" | "zoomCanvasOut" | "zoomToActualSize" | "fitCanvasContent" | "fitCanvasSelection">;
    nodeActions: Pick<CanvasNodeActions, "deleteNodes" | "deleteConnection" | "createGroupFromSelection" | "deselectCanvas">;
    editor: CanvasEditor;
    imports: Pick<CanvasImportActions, "createImageFileNode" | "createVideoFileNode">;
};

/** 剪贴板、快捷键、连线拖拽、画布鼠标与顶部/侧栏 UI 交互动作。 */
export function useCanvasInteractions(page: CanvasInteractionsDeps, extras: CanvasInteractionsExtras) {
    const { message, navigate, historyPausedRef, containerRef, rafRef, nodeDraggingRef, alignmentContextRef, dragRef, cleanupAssetImages, createProject, renameProject, currentProject, nodesRef, setNodes, setConnections, setChatSessions, setActiveChatId, setAgentConfig, setSelectedNodeIds, setAgentReferenceNodeClick, selectedConnectionId, setSelectedConnectionId, setHoveredNodeId, setNodeStackOrder, setSelectionBox, setContextMenu, setNodeCreatePosition, setToolbarNodeId, nodeImageSettingsOpen, setDialogNodeId, setInfoNodeId, setCropNodeId, setMaskEditNodeId, setTitleEditing, titleDraft, setTitleDraft, setIsNodeDragging, setDropTargetGroupId, referencePickerNodeId, resolvedAgentConfig, connectionsRef, selectedNodeIdsRef, viewportRef, selectionBoxRef, projectId, commitProjectPatch } = page;
    const { screenToCanvas, getCanvasCenter, zoomCanvasIn, zoomCanvasOut, zoomToActualSize, fitCanvasContent, fitCanvasSelection } = extras.viewport;
    const { deleteNodes, deleteConnection, createGroupFromSelection, deselectCanvas } = extras.nodeActions;
    const { editor } = extras;
    const { createImageFileNode, createVideoFileNode } = extras.imports;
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
                deleteConnection: () => {
                    if (selectedConnectionId) deleteConnection(selectedConnectionId);
                },
            }),
        [createGroupFromSelection, deleteConnection, editor, fitCanvasContent, fitCanvasSelection, selectedConnectionId, zoomCanvasIn, zoomCanvasOut, zoomToActualSize],
    );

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


    const bringNodeToFront = useCallback((nodeId: string) => {
        setNodeStackOrder((current) => bringCanvasNodeToFront(current, nodeId));
    }, []);
    const { startCanvasSelection, handleNodeMouseDown } = useCanvasSelectionController({
        interaction: editor.interaction,
        projectId,
        containerRef,
        dragRef,
        alignmentContextRef,
        rafRef,
        nodeDraggingRef,
        historyPausedRef,
        viewportRef,
        nodesRef,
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
        setMaskEditNodeId,
        copySelectedNodes,
        pasteCopiedNodes,
        pasteSystemClipboard,
        deleteNodes,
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
        ...connection,
        createAndOpenProject,
        deleteCurrentProject,
        handleCanvasMouseDown,
        handleNodeMouseDown,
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
