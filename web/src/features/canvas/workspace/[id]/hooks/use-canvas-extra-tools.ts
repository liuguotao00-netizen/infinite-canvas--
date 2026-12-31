import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { nanoid } from "nanoid";

import { refreshRemoteCanvasProject } from "@/shared/runtime-bridge";
import { uploadBlobViaServer } from "@/shared/media/chunk-upload";
import { downloadRemoteMedia, resolveMediaUrl } from "@/shared/media/file-storage";
import { resolveImageUrl, uploadImage } from "@/shared/media/image-storage";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type Position } from "@/shared/types/canvas";
import { buildCompareImageItem, type CanvasCompareImageItem } from "../../../lib/canvas-compare-source";
import { createExcalidrawDrawingFromImage } from "../../../lib/canvas-drawing-excalidraw-document";
import {
    bindCanvasDrawingStorageKey,
    loadOrHydrateCanvasDrawing,
    removeCanvasDrawing,
    saveCanvasDrawing,
    serializeCanvasDrawingSnapshot,
} from "../../../lib/canvas-drawing-storage";
import { recordReplacedMediaVersion } from "../../../lib/canvas-media-versions";
import { expandNodesWithStackMembers } from "../../../lib/canvas-stack";
import { connectionPolicy } from "../../../connection/policy";
import type { CanvasInteractionMode } from "../../../interaction/interaction-machine";
import { getCanvasNodesBounds } from "../../../viewport/geometry";
import type { CanvasDrawingSaveResult } from "../../components/canvas-drawing-excalidraw-editor";
import type { CanvasDrawingModalTarget } from "../../components/canvas-drawing-editor-modal";
import type { CanvasCollageImageItem } from "../../../media/domain/image-collage";
import type { PanoramaFourViewItem } from "../../components/canvas-panorama-viewer";
import { batchDownloadCanvasNodesMedia, copyImageUrlAsPngToClipboard } from "../../utils/canvas-media-clipboard";
import { replaceMediaMetadata } from "../../utils/canvas-media-replace";
import { getNextDirectorOutputY, imageMetadata } from "../../utils/canvas-node-helpers";
import { fitNodeSize } from "../../utils/canvas-node-size";
import type { CanvasRestoreHistoryResult } from "@/shared/api/canvas-history";
import type { CanvasPageState } from "./use-canvas-page-state";
import type { useCanvasViewport } from "./use-canvas-viewport";
import type { useCanvasImports } from "./use-canvas-imports";
import type { CanvasSession } from "./use-canvas-editor";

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
> & Partial<Pick<CanvasPageState, "referencePickerNodeId" | "setDialogNodeId" | "currentProject" | "setNodes">>;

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
    /** 由组合根注入同源图片加载器，供普通图片「转入草图画板」导出内嵌底图。 */
    loadAnnotationSourceImage?: CanvasSession["loadAnnotationSourceImage"];
};

function isValidImageNode(node: CanvasNodeData): boolean {
    return (
        node.type === CanvasNodeType.Image &&
        Boolean(node.metadata?.content || node.metadata?.storageKey || node.metadata?.previewContent)
    );
}

function isDownloadableMediaNode(node: CanvasNodeData): boolean {
    const extra = (node.metadata || {}) as Record<string, unknown>;
    const hasBakedColorGrade =
        node.type === CanvasNodeType.ColorGrade &&
        Boolean(
            node.metadata?.content ||
                node.metadata?.storageKey ||
                node.metadata?.previewContent ||
                (typeof extra.resultDataUrl === "string" && extra.resultDataUrl.trim()),
        );
    if (hasBakedColorGrade) return true;
    const hasMedia = Boolean(node.metadata?.content || node.metadata?.storageKey || node.metadata?.previewContent);
    if (!hasMedia) return false;
    return (
        node.type === CanvasNodeType.Image ||
        node.type === CanvasNodeType.Panorama ||
        node.type === CanvasNodeType.MediaConversion ||
        node.type === CanvasNodeType.Video ||
        node.type === CanvasNodeType.Audio
    );
}

function sanitizeDrawingFileName(title: string | undefined): string {
    const cleaned = (title || "sketch").replace(/[\\/:*?"<>|]+/g, "_").trim();
    return cleaned || "sketch";
}

async function renderNodeImageToDataUrl(
    node: CanvasNodeData,
    loader?: CanvasSession["loadAnnotationSourceImage"],
): Promise<{ dataUrl: string; width: number; height: number; mimeType: string }> {
    const rawSrc = node.metadata?.content || node.metadata?.previewContent || "";
    if (!loader) {
        if (rawSrc.startsWith("data:image/")) {
            return {
                dataUrl: rawSrc,
                width: node.metadata?.naturalWidth || node.width || 512,
                height: node.metadata?.naturalHeight || node.height || 512,
                mimeType: node.metadata?.mimeType || "image/png",
            };
        }
        throw new Error("当前环境不支持加载原图底图");
    }
    const loaded = await loader(rawSrc, node.metadata?.storageKey);
    try {
        if (loaded.dataUrl && loaded.dataUrl.startsWith("data:image/")) {
            return {
                dataUrl: loaded.dataUrl,
                width: loaded.width,
                height: loaded.height,
                mimeType: node.metadata?.mimeType || "image/png",
            };
        }
        const canvas = document.createElement("canvas");
        canvas.width = Math.max(1, Math.round(loaded.width));
        canvas.height = Math.max(1, Math.round(loaded.height));
        const context = canvas.getContext("2d");
        if (!context) throw new Error("无法创建离屏画布导出底图");
        context.drawImage(loaded.image, 0, 0, canvas.width, canvas.height);
        return {
            dataUrl: canvas.toDataURL("image/png"),
            width: canvas.width,
            height: canvas.height,
            mimeType: "image/png",
        };
    } finally {
        loaded.dispose();
    }
}

/**
 * 画布扩展工具集合：
 * 集中管理历史版本抽屉、节点搜索弹窗、专注模式、批量连线、多图/原图对比、姿势参考库、
 * Excalidraw 涂鸦草图画板、拼图、剪贴板/批量下载与全景视角导出，避免状态与回调散落到主画布页面容器中。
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
        setNodes,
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
    const { getCanvasCenter, createImageFileNode, downloadNodeMedia, loadAnnotationSourceImage } = extras;

    const [historyOpen, setHistoryOpen] = useState(false);
    const [searchOpen, setSearchOpen] = useState(false);
    const [focusMode, setFocusMode] = useState(false);
    const [compareOpenState, setCompareOpenState] = useState(false);
    const [compareOverrideItems, setCompareOverrideItems] = useState<CanvasCompareImageItem[] | null>(null);
    const [collageOpen, setCollageOpen] = useState(false);
    const [poseLibraryOpen, setPoseLibraryOpen] = useState(false);
    const [drawingModalState, setDrawingModalState] = useState<CanvasDrawingModalTarget | null>(null);

    const collageSubmittingRef = useRef(false);
    const setCollageSubmitting = useCallback((submitting: boolean) => {
        collageSubmittingRef.current = submitting;
    }, []);

    const drawingSavingRef = useRef(false);
    const setDrawingSaving = useCallback((saving: boolean) => {
        drawingSavingRef.current = saving;
    }, []);

    const setCompareOpen = useCallback((open: boolean) => {
        setCompareOpenState(open);
        if (!open) setCompareOverrideItems(null);
    }, []);

    const openCompareForPair = useCallback((beforeNode: CanvasNodeData, afterNode: CanvasNodeData) => {
        setCompareOverrideItems([buildCompareImageItem(beforeNode), buildCompareImageItem(afterNode)]);
        setCompareOpenState(true);
    }, []);

    const openNewDrawingBoard = useCallback(
        (position?: Position) => {
            setDrawingModalState({
                mode: "create",
                drawingId: nanoid(),
                position: position ?? getCanvasCenter(),
                title: "涂鸦草图",
            });
        },
        [getCanvasCenter],
    );

    const openDrawingBoardForNode = useCallback(
        async (node: CanvasNodeData) => {
            if (node.type !== CanvasNodeType.Image) return;
            const existingDrawingId = node.metadata?.drawingId?.trim();
            if (existingDrawingId) {
                const stored = await loadOrHydrateCanvasDrawing(
                    projectId,
                    existingDrawingId,
                    node.metadata?.drawingStorageKey,
                    async (storageKey) => {
                        const resolvedUrl = await resolveMediaUrl(storageKey, "", "application/json");
                        if (!resolvedUrl) return null;
                        const blob = await downloadRemoteMedia(resolvedUrl);
                        return blob.text();
                    },
                    node.metadata?.drawingRevision ?? 0,
                ).catch(() => null);
                let fallbackSnapshot: unknown;
                if (!stored && isValidImageNode(node)) {
                    try {
                        const rendered = await renderNodeImageToDataUrl(node, loadAnnotationSourceImage);
                        fallbackSnapshot = createExcalidrawDrawingFromImage({
                            ...rendered,
                            name: node.title,
                        }).snapshot;
                    } catch {
                        fallbackSnapshot = undefined;
                    }
                }
                setDrawingModalState({
                    mode: "edit",
                    nodeId: node.id,
                    drawingId: existingDrawingId,
                    revision: node.metadata?.drawingRevision ?? stored?.revision ?? 0,
                    title: node.title || "编辑涂鸦",
                    ...(fallbackSnapshot ? { fallbackSnapshot } : {}),
                });
                return;
            }

            const hide = message.loading("正在将图片导入草图画板...", 0);
            try {
                const rendered = await renderNodeImageToDataUrl(node, loadAnnotationSourceImage);
                const { snapshot } = createExcalidrawDrawingFromImage({
                    ...rendered,
                    name: node.title,
                });
                setDrawingModalState({
                    mode: "derive",
                    sourceNodeId: node.id,
                    drawingId: nanoid(),
                    title: `${node.title || "图片"} · 涂鸦草图`,
                    initialSnapshot: snapshot,
                });
            } catch (error) {
                message.error(error instanceof Error && error.message ? error.message : "导入原图到草图画板失败");
            } finally {
                hide();
            }
        },
        [loadAnnotationSourceImage, message, projectId],
    );

    const closeDrawingBoard = useCallback(() => {
        setDrawingModalState(null);
    }, []);

    const handleSaveDrawing = useCallback(
        async (target: CanvasDrawingModalTarget, result: CanvasDrawingSaveResult) => {
            if (!result.blob || result.shapeCount === 0) {
                if (target.mode === "create") {
                    await removeCanvasDrawing(projectId, target.drawingId).catch(() => undefined);
                } else if (target.mode === "edit") {
                    await saveCanvasDrawing(projectId, target.drawingId, result.snapshot, target.revision);
                }
                return;
            }

            const prevRevision = target.mode === "edit" ? target.revision : 0;
            const record = await saveCanvasDrawing(projectId, target.drawingId, result.snapshot, prevRevision);
            const fileName = `${sanitizeDrawingFileName(target.title)}.png`;
            const file = new File([result.blob], fileName, { type: "image/png" });
            const uploaded = await uploadImage(file);
            // 同步将 Excalidraw 矢量场景 JSON 直传 server_s3（受配额与 resource_references 托管），
            // 仅采纳真实云端 resource:<id> 键；离线/云端临时抖动直接降级保留本地 IDB，不写本地孤儿 Blob、不覆写旧云端键。
            let drawingStorageKey: string | undefined;
            try {
                const snapshotBlob = new Blob([serializeCanvasDrawingSnapshot(record.snapshot)], {
                    type: "application/json",
                });
                const uploadedScene = await uploadBlobViaServer(
                    snapshotBlob,
                    `${sanitizeDrawingFileName(target.title)}.drawing.json`,
                );
                const candidateKey = uploadedScene.storageKey?.trim();
                if (candidateKey && candidateKey.startsWith("resource:")) {
                    drawingStorageKey = candidateKey;
                    await bindCanvasDrawingStorageKey(projectId, target.drawingId, candidateKey).catch(() => undefined);
                }
            } catch {
                drawingStorageKey = undefined;
            }
            const naturalWidth = uploaded.width || result.width || 512;
            const naturalHeight = uploaded.height || result.height || 512;
            const fitted = fitNodeSize(naturalWidth, naturalHeight);
            const baseImageMeta = imageMetadata({ ...uploaded, width: naturalWidth, height: naturalHeight });

            if (target.mode === "create") {
                const nodeId = `image-${Date.now()}-${nanoid(6)}`;
                const createdNode: CanvasNodeData = {
                    id: nodeId,
                    type: CanvasNodeType.Image,
                    title: target.title || "涂鸦草图",
                    position: {
                        x: target.position.x - fitted.width / 2,
                        y: target.position.y - fitted.height / 2,
                    },
                    width: fitted.width,
                    height: fitted.height,
                    metadata: {
                        ...baseImageMeta,
                        originalFileName: fileName,
                        drawingId: target.drawingId,
                        ...(drawingStorageKey ? { drawingStorageKey } : {}),
                        drawingRevision: record.revision,
                        drawingShapeCount: record.shapeCount,
                    },
                };
                const nextNodes = [...nodesRef.current, createdNode];
                nodesRef.current = nextNodes;
                if (setNodes) setNodes(nextNodes);
                else commitProjectPatch({ nodes: nextNodes });
                setSelectedNodeIds(new Set([nodeId]));
                setSelectedConnectionId(null);
                // 连续点击保存后再关闭时转为原地更新，避免重复建多个草图节点。
                setDrawingModalState({
                    mode: "edit",
                    nodeId,
                    drawingId: target.drawingId,
                    revision: record.revision,
                    title: createdNode.title,
                });
                message.success("已保存涂鸦草图到画布");
                return;
            }

            if (target.mode === "edit") {
                const existing = nodesRef.current.find((item) => item.id === target.nodeId);
                if (!existing) {
                    message.warning("原草图节点已不存在");
                    return;
                }
                const nextDrawingStorageKey = drawingStorageKey ?? existing.metadata?.drawingStorageKey;
                const replacement: CanvasNodeData = {
                    ...existing,
                    width: existing.metadata?.freeResize ? existing.width : fitted.width,
                    height: existing.metadata?.freeResize ? existing.height : fitted.height,
                    metadata: {
                        ...replaceMediaMetadata(existing.metadata, baseImageMeta),
                        originalFileName: fileName,
                        drawingId: target.drawingId,
                        ...(nextDrawingStorageKey ? { drawingStorageKey: nextDrawingStorageKey } : {}),
                        drawingRevision: record.revision,
                        drawingShapeCount: record.shapeCount,
                    },
                };
                const updated = recordReplacedMediaVersion(existing, replacement, "upload");
                const nextNodes = nodesRef.current.map((item) => (item.id === target.nodeId ? updated : item));
                nodesRef.current = nextNodes;
                if (setNodes) setNodes(nextNodes);
                else commitProjectPatch({ nodes: nextNodes });
                setDrawingModalState({
                    ...target,
                    revision: record.revision,
                });
                message.success("已更新涂鸦草图并记入版本历史");
                return;
            }

            // mode === "derive"：在源图片右侧创建独立草图节点并建立上游连线（绝不修改原图）。
            const source = nodesRef.current.find((item) => item.id === target.sourceNodeId);
            const nodeId = `image-${Date.now()}-${nanoid(6)}`;
            const position: Position = source
                ? {
                      x: source.position.x + source.width + 96,
                      y: getNextDirectorOutputY(source, nodesRef.current, connectionsRef.current),
                  }
                : {
                      x: getCanvasCenter().x - fitted.width / 2,
                      y: getCanvasCenter().y - fitted.height / 2,
                  };
            const derivedNode: CanvasNodeData = {
                id: nodeId,
                type: CanvasNodeType.Image,
                title: target.title || `${source?.title || "图片"} · 涂鸦草图`,
                position,
                width: fitted.width,
                height: fitted.height,
                metadata: {
                    ...baseImageMeta,
                    originalFileName: fileName,
                    drawingId: target.drawingId,
                    ...(drawingStorageKey ? { drawingStorageKey } : {}),
                    drawingRevision: record.revision,
                    drawingShapeCount: record.shapeCount,
                },
            };
            const nextNodes = [...nodesRef.current, derivedNode];
            const nextConnections = source
                ? [...connectionsRef.current, { id: nanoid(), fromNodeId: source.id, toNodeId: nodeId }]
                : connectionsRef.current;
            commitProjectPatch({ nodes: nextNodes, connections: nextConnections });
            setSelectedNodeIds(new Set([nodeId]));
            setSelectedConnectionId(null);
            setDrawingModalState({
                mode: "edit",
                nodeId,
                drawingId: target.drawingId,
                revision: record.revision,
                title: derivedNode.title,
            });
            message.success("已基于原图保存为新涂鸦草图节点");
        },
        [
            commitProjectPatch,
            connectionsRef,
            getCanvasCenter,
            message,
            nodesRef,
            projectId,
            setNodes,
            setSelectedConnectionId,
            setSelectedNodeIds,
        ],
    );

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

    // 统一 Escape 退场优先级：模态弹窗（对比/拼图/姿势库/涂鸦画板/搜索） > 活跃交互模态（含引用选择返回输入框） > 专注模式。
    const handleEscapePriority = useCallback((): boolean => {
        if (compareOpenState) {
            setCompareOpen(false);
            return true;
        }
        if (collageOpen) {
            if (!collageSubmittingRef.current) setCollageOpen(false);
            return true;
        }
        if (poseLibraryOpen) {
            setPoseLibraryOpen(false);
            return true;
        }
        if (drawingModalState) {
            if (!drawingSavingRef.current) setDrawingModalState(null);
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
        compareOpenState,
        drawingModalState,
        focusMode,
        interactionMode,
        poseLibraryOpen,
        referencePickerNodeId,
        searchOpen,
        setCompareOpen,
        setDialogNodeId,
        setSelectedNodeIds,
    ]);

    const selectedValidImageNodes = useMemo(
        () => nodes.filter((node) => selectedNodeIds.has(node.id) && isValidImageNode(node)),
        [nodes, selectedNodeIds],
    );

    const selectedCompareImageItems = useMemo<CanvasCompareImageItem[]>(
        () => selectedValidImageNodes.map((node) => buildCompareImageItem(node)),
        [selectedValidImageNodes],
    );

    const compareImageItems = useMemo<CanvasCompareImageItem[]>(
        () => (compareOverrideItems && compareOverrideItems.length >= 2 ? compareOverrideItems : selectedCompareImageItems),
        [compareOverrideItems, selectedCompareImageItems],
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

    // 有效对比图片不足 2 张时自动复位受控态，杜绝之后任意选 2 张图触发僵尸弹窗重弹。
    useEffect(() => {
        if (compareOpenState && compareImageItems.length < 2) {
            setCompareOpen(false);
        }
    }, [compareImageItems.length, compareOpenState, setCompareOpen]);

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
            const rawTargets =
                selectedNodes.length >= 2 && (!fallbackNode || selectedNodeIdsRef.current.has(fallbackNode.id))
                    ? selectedNodes
                    : fallbackNode
                      ? [fallbackNode]
                      : selectedNodes;
            const targets = expandNodesWithStackMembers(nodesRef.current, rawTargets);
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
        compareOpen: compareOpenState,
        setCompareOpen,
        openCompareForPair,
        collageOpen,
        setCollageOpen,
        setCollageSubmitting,
        compareImageItems,
        collageImageItems,
        poseLibraryOpen,
        setPoseLibraryOpen,
        drawingModalState,
        openNewDrawingBoard,
        openDrawingBoardForNode,
        closeDrawingBoard,
        setDrawingSaving,
        handleSaveDrawing,
        handleConfirmCollage,
        handleCopyNodeImagePng,
        handleBatchDownloadSelectionMedia,
        handlePanoramaCaptureCurrentView,
        handlePanoramaExportFourViews,
    };
}

export type CanvasExtraToolsModel = ReturnType<typeof useCanvasExtraTools>;
