import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { nanoid } from "nanoid";

import { refreshRemoteCanvasProject } from "@/shared/runtime-bridge";
import { resolveImageUrl, uploadImage } from "@/shared/media/image-storage";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type Position } from "@/shared/types/canvas";
import { connectionPolicy } from "../../../connection/policy";
import type { CanvasInteractionMode } from "../../../interaction/interaction-machine";
import { getCanvasNodesBounds } from "../../../viewport/geometry";
import type { CanvasCompareImageItem } from "../../components/canvas-image-compare-modal";
import type { CanvasCollageImageItem } from "../../../media/domain/image-collage";
import type { PanoramaFourViewItem } from "../../components/canvas-panorama-viewer";
import { batchDownloadCanvasNodesMedia, copyImageUrlAsPngToClipboard } from "../../utils/canvas-media-clipboard";
import { getNextDirectorOutputY, imageMetadata } from "../../utils/canvas-node-helpers";
import { fitNodeSize } from "../../utils/canvas-node-size";
import type { CanvasRestoreHistoryResult } from "@/shared/api/canvas-history";
import type { CanvasPageState } from "./use-canvas-page-state";
import type { useCanvasViewport } from "./use-canvas-viewport";
import type { useCanvasImports } from "./use-canvas-imports";

type CanvasExtraToolsDeps = Pick<
    CanvasPageState,
    | "message"
    | "projectId"
    | "effectiveConfig"
    | "nodes"
    | "nodesRef"
    | "connectionsRef"
    | "selectedNodeIds"
    | "selectedNodeIdsRef"
    | "setConnections"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "commitProjectPatch"
    | "batchConnectActive"
    | "setBatchConnectActive"
    | "interactionMode"
    | "cancelInteractionMode"
> & Partial<Pick<CanvasPageState, "referencePickerNodeId" | "setDialogNodeId" | "currentProject">>;

/** Escape 优先退场的活跃交互模态（优先于专注模式与清空选区）。 */
const ESCAPE_PRIORITY_INTERACTION_MODES: ReadonlySet<CanvasInteractionMode> = new Set<CanvasInteractionMode>([
    "batchConnecting",
    "pickingReference",
    "pendingConnectionMenu",
    "contextMenu",
    "creatingNode",
]);

type CanvasExtraToolsExtras = {
    getCanvasCenter: ReturnType<typeof useCanvasViewport>["getCanvasCenter"];
    createImageFileNode: ReturnType<typeof useCanvasImports>["createImageFileNode"];
    /** 由组合根注入单源媒体下载端口（统一兑现 imageOutputFormat 转码与跨平台安全命名）。 */
    downloadNodeMedia?: (node: CanvasNodeData) => Promise<void>;
};

function isValidImageNode(node: CanvasNodeData): boolean {
    return (
        node.type === CanvasNodeType.Image &&
        Boolean(node.metadata?.content || node.metadata?.storageKey || node.metadata?.previewContent)
    );
}

function isDownloadableMediaNode(node: CanvasNodeData): boolean {
    const hasMedia = Boolean(node.metadata?.content || node.metadata?.storageKey || node.metadata?.previewContent);
    if (!hasMedia) return false;
    return (
        node.type === CanvasNodeType.Image ||
        node.type === CanvasNodeType.Panorama ||
        node.type === CanvasNodeType.Video ||
        node.type === CanvasNodeType.Audio
    );
}

/**
 * 画布扩展工具集合：
 * 集中管理历史版本抽屉、节点搜索弹窗、专注模式、批量连线、多图对比/拼图、剪贴板/批量下载与全景视角导出，
 * 避免状态与回调散落到主画布页面容器中。
 */
export function useCanvasExtraTools(page: CanvasExtraToolsDeps, extras: CanvasExtraToolsExtras) {
    const {
        message,
        projectId,
        currentProject,
        effectiveConfig,
        nodes,
        nodesRef,
        connectionsRef,
        selectedNodeIds,
        selectedNodeIdsRef,
        setConnections,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setDialogNodeId,
        commitProjectPatch,
        batchConnectActive,
        setBatchConnectActive,
        referencePickerNodeId,
        interactionMode,
        cancelInteractionMode,
    } = page;
    const { getCanvasCenter, createImageFileNode, downloadNodeMedia } = extras;

    const [historyOpen, setHistoryOpen] = useState(false);
    const [searchOpen, setSearchOpen] = useState(false);
    const [focusMode, setFocusMode] = useState(false);
    const [compareOpen, setCompareOpen] = useState(false);
    const [collageOpen, setCollageOpen] = useState(false);
    const collageSubmittingRef = useRef(false);
    const setCollageSubmitting = useCallback((submitting: boolean) => {
        collageSubmittingRef.current = submitting;
    }, []);

    // 选区清空时立即退出批量连线态，杜绝 0 选区僵尸提示条滞留。
    useEffect(() => {
        if (batchConnectActive && selectedNodeIds.size === 0) {
            setBatchConnectActive(false);
        }
    }, [batchConnectActive, selectedNodeIds.size, setBatchConnectActive]);

    const handleHistoryRestored = useCallback(
        async (result: CanvasRestoreHistoryResult) => {
            try {
                await refreshRemoteCanvasProject(projectId, result.revision);
            } catch (error) {
                console.error("Refresh canvas after history restore failed:", error);
                message.warning("历史版本已回滚，但刷新远端画布失败，请手动刷新页面");
            }
        },
        [message, projectId],
    );

    const toggleFocusMode = useCallback(() => {
        setFocusMode((current) => !current);
    }, []);

    const startBatchConnect = useCallback(() => {
        if (selectedNodeIdsRef.current.size < 2) {
            message.warning("请先选中至少 2 个节点后再进入批量连线模式");
            return;
        }
        setBatchConnectActive(true);
    }, [message, selectedNodeIdsRef, setBatchConnectActive]);

    const cancelBatchConnect = useCallback(() => {
        setBatchConnectActive(false);
    }, [setBatchConnectActive]);

    const completeBatchConnect = useCallback(
        (targetNodeId: string) => {
            const sourceIds = Array.from(selectedNodeIdsRef.current).filter((id) => id !== targetNodeId);
            if (!sourceIds.length) {
                setBatchConnectActive(false);
                message.warning("请选择选区之外的目标节点");
                return;
            }
            const currentNodes = nodesRef.current;
            const workingConnections: CanvasConnection[] = [...connectionsRef.current];
            const added: CanvasConnection[] = [];
            for (const sourceId of sourceIds) {
                const result = connectionPolicy(
                    { nodes: currentNodes, connections: workingConnections },
                    { nodeId: sourceId, handleType: "source" },
                    targetNodeId,
                    effectiveConfig,
                );
                if (typeof result === "string") continue;
                const nextEdge: CanvasConnection = {
                    id: nanoid(),
                    fromNodeId: result.fromNodeId,
                    toNodeId: result.toNodeId,
                };
                workingConnections.push(nextEdge);
                added.push(nextEdge);
            }
            setBatchConnectActive(false);
            if (!added.length) {
                message.warning("选中节点与目标节点之间没有可建立的合法连线");
                return;
            }
            setConnections((prev) => [...prev, ...added]);
            message.success(`已批量建立 ${added.length} 条连线`);
        },
        [connectionsRef, effectiveConfig, message, nodesRef, selectedNodeIdsRef, setBatchConnectActive, setConnections],
    );

    // 统一 Escape 退场优先级：模态弹窗（对比/拼图/搜索） > 活跃交互模态（含引用选择返回输入框） > 专注模式。
    const handleEscapePriority = useCallback((): boolean => {
        if (compareOpen) {
            setCompareOpen(false);
            return true;
        }
        if (collageOpen) {
            if (!collageSubmittingRef.current) setCollageOpen(false);
            return true;
        }
        if (searchOpen) {
            setSearchOpen(false);
            return true;
        }
        if (interactionMode === "pickingReference") {
            const targetId = referencePickerNodeId;
            cancelInteractionMode();
            if (targetId) {
                setSelectedNodeIds(new Set([targetId]));
                setDialogNodeId?.(targetId);
            }
            return true;
        }
        if (ESCAPE_PRIORITY_INTERACTION_MODES.has(interactionMode)) {
            cancelInteractionMode();
            return true;
        }
        if (focusMode) {
            setFocusMode(false);
            return true;
        }
        return false;
    }, [
        cancelInteractionMode,
        collageOpen,
        compareOpen,
        focusMode,
        interactionMode,
        referencePickerNodeId,
        searchOpen,
        setDialogNodeId,
        setSelectedNodeIds,
    ]);

    const selectedValidImageNodes = useMemo(
        () => nodes.filter((node) => selectedNodeIds.has(node.id) && isValidImageNode(node)),
        [nodes, selectedNodeIds],
    );

    const compareImageItems = useMemo<CanvasCompareImageItem[]>(
        () =>
            selectedValidImageNodes.map((node) => ({
                id: node.id,
                title: node.title || "图片节点",
                src: node.metadata?.content || node.metadata?.previewContent || "",
                storageKey: node.metadata?.storageKey,
                width: node.metadata?.naturalWidth,
                height: node.metadata?.naturalHeight,
                model: node.metadata?.model,
            })),
        [selectedValidImageNodes],
    );

    const collageImageItems = useMemo<CanvasCollageImageItem[]>(
        () =>
            selectedValidImageNodes.map((node) => ({
                id: node.id,
                title: node.title || "图片节点",
                src: node.metadata?.content || node.metadata?.previewContent || "",
                storageKey: node.metadata?.storageKey,
                width: node.metadata?.naturalWidth,
                height: node.metadata?.naturalHeight,
            })),
        [selectedValidImageNodes],
    );

    // 选中有效图片不足 2 张时自动复位受控态，杜绝之后任意选 2 张图触发僵尸弹窗重弹。
    useEffect(() => {
        if (compareOpen && compareImageItems.length < 2) {
            setCompareOpen(false);
        }
    }, [compareImageItems.length, compareOpen]);

    useEffect(() => {
        if (collageOpen && collageImageItems.length < 2) {
            setCollageOpen(false);
        }
    }, [collageImageItems.length, collageOpen]);

    const handleConfirmCollage = useCallback(
        async (blob: Blob, width: number, height: number) => {
            const selectedNodes = nodesRef.current.filter((node) => selectedNodeIdsRef.current.has(node.id));
            const bounds = selectedNodes.length ? getCanvasNodesBounds(selectedNodes) : null;
            const fitted = fitNodeSize(width, height);
            const targetPosition: Position = bounds
                ? {
                      x: bounds.right + 96 + fitted.width / 2,
                      y: (bounds.top + bounds.bottom) / 2,
                  }
                : getCanvasCenter();
            const file = new File([blob], `collage-${Date.now()}.png`, { type: "image/png" });
            setCollageOpen(false);
            await createImageFileNode(file, targetPosition, false, "已生成拼图节点");
        },
        [createImageFileNode, getCanvasCenter, nodesRef, selectedNodeIdsRef],
    );

    const handleCopyNodeImagePng = useCallback(
        async (node: CanvasNodeData) => {
            const hide = message.loading("正在复制图片（PNG）...", 0);
            try {
                const rawSrc = node.metadata?.content || node.metadata?.previewContent || "";
                const resolved = (await resolveImageUrl(node.metadata?.storageKey, rawSrc)) || rawSrc;
                if (!resolved) {
                    message.warning("该图片节点暂无可复制内容");
                    return;
                }
                await copyImageUrlAsPngToClipboard(resolved);
                message.success("已复制图片（PNG）到剪贴板");
            } catch (error) {
                message.error(error instanceof Error ? error.message : "复制图片到剪贴板失败");
            } finally {
                hide();
            }
        },
        [message],
    );

    const handleBatchDownloadSelectionMedia = useCallback(
        async (fallbackNode?: CanvasNodeData | null) => {
            const selectedNodes = nodesRef.current.filter((node) => selectedNodeIdsRef.current.has(node.id));
            const targets =
                selectedNodes.length >= 2 && (!fallbackNode || selectedNodeIdsRef.current.has(fallbackNode.id))
                    ? selectedNodes
                    : fallbackNode
                      ? [fallbackNode]
                      : selectedNodes;
            const downloadable = targets.filter(isDownloadableMediaNode);
            if (!downloadable.length) {
                message.warning("当前选区没有可下载的媒体文件");
                return;
            }
            const hide = message.loading(`正在批量下载 ${downloadable.length} 个媒体文件...`, 0);
            try {
                const result = await batchDownloadCanvasNodesMedia(downloadable, {
                    projectTitle: currentProject?.title,
                    downloadNode: downloadNodeMedia,
                });
                if (result.downloaded > 0) {
                    message.success(
                        result.skipped > 0
                            ? `已下载 ${result.downloaded} 个媒体文件（跳过 ${result.skipped} 个）`
                            : `已批量下载 ${result.downloaded} 个媒体文件`,
                    );
                } else {
                    message.warning("未能下载选区内的媒体文件");
                }
            } catch (error) {
                message.error(error instanceof Error ? error.message : "批量下载选区媒体失败");
            } finally {
                hide();
            }
        },
        [currentProject?.title, downloadNodeMedia, message, nodesRef, selectedNodeIdsRef],
    );

    const handlePanoramaCaptureCurrentView = useCallback(
        async (sourceNode: CanvasNodeData, blob: Blob) => {
            const hide = message.loading("正在导出当前全景视角...", 0);
            try {
                const fileName = `${sourceNode.title || "全景图"}-视角.png`;
                const file = new File([blob], fileName, { type: "image/png" });
                const uploaded = await uploadImage(file);
                const size = fitNodeSize(uploaded.width, uploaded.height);
                const y = getNextDirectorOutputY(sourceNode, nodesRef.current, connectionsRef.current);
                const derivedNode: CanvasNodeData = {
                    id: nanoid(),
                    type: CanvasNodeType.Image,
                    title: fileName.replace(/\.png$/i, ""),
                    position: { x: sourceNode.position.x + sourceNode.width + 96, y },
                    width: size.width,
                    height: size.height,
                    metadata: { ...imageMetadata(uploaded), originalFileName: fileName },
                };
                commitProjectPatch({
                    nodes: [...nodesRef.current, derivedNode],
                    connections: [
                        ...connectionsRef.current,
                        { id: nanoid(), fromNodeId: sourceNode.id, toNodeId: derivedNode.id },
                    ],
                });
                setSelectedNodeIds(new Set([derivedNode.id]));
                setSelectedConnectionId(null);
                message.success("已导出当前全景视角为图片节点");
            } catch (error) {
                console.error("Export panorama current view failed:", error);
                message.error("导出全景当前视角失败");
            } finally {
                hide();
            }
        },
        [commitProjectPatch, connectionsRef, message, nodesRef, setSelectedConnectionId, setSelectedNodeIds],
    );

    const handlePanoramaExportFourViews = useCallback(
        async (sourceNode: CanvasNodeData, views: PanoramaFourViewItem[]) => {
            if (!views.length) return;
            const hide = message.loading(`正在导出 ${views.length} 向全景视图...`, 0);
            try {
                const uploadedItems = await Promise.all(
                    views.map(async (view) => {
                        const fileName = `${sourceNode.title || "全景图"}-${view.label}.png`;
                        const file = new File([view.blob], fileName, { type: "image/png" });
                        const uploaded = await uploadImage(file);
                        return {
                            id: nanoid(),
                            title: `${sourceNode.title || "全景图"} · ${view.label}`,
                            fileName,
                            size: fitNodeSize(uploaded.width, uploaded.height),
                            metadata: { ...imageMetadata(uploaded), originalFileName: fileName },
                        };
                    }),
                );
                let y = getNextDirectorOutputY(sourceNode, nodesRef.current, connectionsRef.current);
                const derivedNodes = uploadedItems.map((item) => {
                    const node: CanvasNodeData = {
                        id: item.id,
                        type: CanvasNodeType.Image,
                        title: item.title,
                        position: { x: sourceNode.position.x + sourceNode.width + 96, y },
                        width: item.size.width,
                        height: item.size.height,
                        metadata: item.metadata,
                    };
                    y += node.height + 36;
                    return node;
                });
                commitProjectPatch({
                    nodes: [...nodesRef.current, ...derivedNodes],
                    connections: [
                        ...connectionsRef.current,
                        ...derivedNodes.map((node) => ({
                            id: nanoid(),
                            fromNodeId: sourceNode.id,
                            toNodeId: node.id,
                        })),
                    ],
                });
                setSelectedNodeIds(new Set(derivedNodes.map((node) => node.id)));
                setSelectedConnectionId(null);
                message.success(`已导出 ${derivedNodes.length} 张全景视角图片节点`);
            } catch (error) {
                console.error("Export panorama four views failed:", error);
                message.error("导出全景四向视图失败");
            } finally {
                hide();
            }
        },
        [commitProjectPatch, connectionsRef, message, nodesRef, setSelectedConnectionId, setSelectedNodeIds],
    );

    return {
        historyOpen,
        setHistoryOpen,
        handleHistoryRestored,
        searchOpen,
        setSearchOpen,
        focusMode,
        setFocusMode,
        toggleFocusMode,
        batchConnectActive,
        startBatchConnect,
        cancelBatchConnect,
        completeBatchConnect,
        handleEscapePriority,
        compareOpen,
        setCompareOpen,
        collageOpen,
        setCollageOpen,
        setCollageSubmitting,
        compareImageItems,
        collageImageItems,
        handleConfirmCollage,
        handleCopyNodeImagePng,
        handleBatchDownloadSelectionMedia,
        handlePanoramaCaptureCurrentView,
        handlePanoramaExportFourViews,
    };
}

export type CanvasExtraToolsModel = ReturnType<typeof useCanvasExtraTools>;
