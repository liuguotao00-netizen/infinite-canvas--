import { useCallback } from "react";
import { nanoid } from "nanoid";

import { deleteStoredImages, uploadImage, type UploadedImage } from "@/shared/media/image-storage";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { normalizePortraitTextureSettings } from "../../../media/domain/portrait-texture";
import { buildUniformGridSplitParams, isValidGridSplit, layoutGridSplitCells, type GridSplitSize } from "../../../media/domain/grid-split";
import { getGenerationCount } from "../../canvas-generation-task-sync";
import type { CanvasImageCropRect } from "../../components/canvas-node-crop-dialog";
import { appendMediaRecipeStep, createDerivedMediaRecipe, imageCropToPixelRect } from "../../../media/domain/media-recipe";
import type { CanvasImageSplitParams } from "../../components/canvas-node-split-dialog";
import type { CanvasImageUpscaleParams } from "../../components/canvas-node-upscale-dialog";
import { getNodeSpec } from "@/features/canvas/editor/node-registry";
import { createCanvasNode, imageMetadata } from "../../utils/canvas-node-helpers";
import type { PanoramaConfigConfirmPayload } from "../../components/canvas-panorama-config-modal";
import { PANORAMA_IMAGE_SIZE } from "../../utils/canvas-panorama";
import { canvasNodePrompt } from "../../utils/canvas-resource-references";
import { buildSharedRemoveBackgroundPrompt } from "@/shared/lib/image-reference-prompt";
import { selectTransparentBackgroundRemovalModel } from "@/shared/lib/model-image-capability";
import {
    buildOutpaintPrompt,
    computeOutpaintLayout,
} from "../../../media/domain/image-outpaint";
import type { CanvasOutpaintConfirmPayload } from "../../components/canvas-node-outpaint-dialog";
import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import { fitNodeSize } from "../../utils/canvas-node-size";
import type { CanvasSession } from "./use-canvas-editor";
import { NODE_STATUS_SUCCESS } from "../canvas-page-shared";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasImageEditDeps = Pick<CanvasPageState,
    | "message"
    | "effectiveConfig"
    | "nodesRef"
    | "setNodes"
    | "setConnections"
    | "commitProjectPatch"
    | "size"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setHoveredNodeId"
    | "setToolbarNodeId"
    | "setDialogNodeId"
    | "setCropNodeId"
    | "setOutpaintNodeId"
    | "setSplitNodeId"
    | "setUpscaleNodeId"
    | "connectionsRef"
    | "projectId"
>;

type CanvasImageEditExtras = {
    executeGeneration?: (nodeId: string, mode: "image" | "text" | "video" | "audio", prompt: string) => Promise<void> | void;
};

/** 图片裁剪/扩图/去背景/切分/放大与文本节点生图配置等编辑动作。 */
export function useCanvasImageEditActions(page: CanvasImageEditDeps, { editor, media, signal, renderOutpaintGuide }: CanvasSession, extras?: CanvasImageEditExtras) {
    const { message, effectiveConfig, nodesRef, commitProjectPatch, setSelectedNodeIds, setSelectedConnectionId, setHoveredNodeId, setToolbarNodeId, setDialogNodeId, setCropNodeId, setOutpaintNodeId, setSplitNodeId, setUpscaleNodeId, connectionsRef, projectId } = page;
    const executeGeneration = extras?.executeGeneration;

    const cropImageNode = useCallback(async (node: CanvasNodeData, crop: CanvasImageCropRect) => {
        const image = await media.crop(node, crop);
        const width = Math.min(node.width, Math.max(220, image.width));
        const childId = nanoid();
        const sourceWidth = node.metadata?.naturalWidth || Math.max(1, Math.round(image.width / Math.max(crop.width, 0.0001)));
        const sourceHeight = node.metadata?.naturalHeight || Math.max(1, Math.round(image.height / Math.max(crop.height, 0.0001)));
        const cropStep = { id: `crop-${childId}`, kind: "crop" as const, rect: imageCropToPixelRect(crop, { width: sourceWidth, height: sourceHeight }) };
        const recipe = node.metadata?.mediaRecipe ? appendMediaRecipeStep(node.metadata.mediaRecipe, cropStep) : createDerivedMediaRecipe({ ...node, metadata: { ...node.metadata, naturalWidth: sourceWidth, naturalHeight: sourceHeight } }, cropStep);
        const child: CanvasNodeData = {
            id: childId,
            type: CanvasNodeType.Image,
            title: "Cropped Image",
            position: { x: node.position.x + node.width + 96, y: node.position.y },
            width,
            height: width * (image.height / image.width),
            metadata: {
                ...imageMetadata(image),
                composerContent: canvasNodePrompt(node),
                mediaRecipe: recipe,
            },
        };
        if (!editor.appendDerived(node, [child])) return;
        setSelectedNodeIds(new Set([childId]));
        setDialogNodeId(childId);
        setCropNodeId(null);
    }, [projectId]);


    const splitImageNode = useCallback(
        async (node: CanvasNodeData, params: CanvasImageSplitParams) => {
            setSplitNodeId(null);
            const hideSplitLoading = message.loading("正在处理切图...", 0);
            let uploadedImages: UploadedImage[] = [];

            try {
                const pieces = await media.split(node, params);
                if (signal.aborted) return;
                const startX = node.position.x + node.width + 96;
                const startY = node.position.y;
                const uploadResults = await Promise.allSettled(
                    pieces.map(async (piece) => {
                        const image = await uploadImage(piece.dataUrl);
                        return { piece, image, size: fitNodeSize(image.width, image.height) };
                    }),
                );
                const uploadedPieces = uploadResults.flatMap((result) => result.status === "fulfilled" ? [result.value] : []);
                uploadedImages = uploadedPieces.map(({ image }) => image);
                const failedUpload = uploadResults.find((result) => result.status === "rejected");

                if (failedUpload?.status === "rejected") throw failedUpload.reason;

                const positions = layoutGridSplitCells(
                    { x: startX, y: startY },
                    uploadedPieces.map(({ piece, size }) => ({
                        row: piece.row,
                        column: piece.column,
                        width: size.width,
                        height: size.height,
                    })),
                );
                const childNodes = uploadedPieces.map(({ piece, image, size }, index) => {
                    const id = nanoid();
                    return {
                        id,
                        type: CanvasNodeType.Image,
                        title: `${node.title || "图片"} ${piece.row + 1}-${piece.column + 1}`,
                        position: positions[index] || { x: startX, y: startY },
                        width: size.width,
                        height: size.height,
                        metadata: {
                            ...imageMetadata(image),
                            composerContent: canvasNodePrompt(node),
                        },
                    } satisfies CanvasNodeData;
                });

                if (!editor.appendDerived(node, childNodes)) throw new Error("原图已变更，未添加切图");
                setSelectedNodeIds(new Set(childNodes.map((child) => child.id)));
                setSelectedConnectionId(null);
                setDialogNodeId(null);
                uploadedImages = [];
                message.success(`已切分为 ${childNodes.length} 个子节点`);
            } catch (error) {
                let cleanupFailed = false;

                if (uploadedImages.length) {
                    try {
                        await deleteStoredImages(uploadedImages.map((image) => image.storageKey));
                    } catch {
                        cleanupFailed = true;
                    }
                }

                const errorMessage = error instanceof Error ? error.message : "切图失败";
                message.error(cleanupFailed ? `${errorMessage}；部分临时图片清理失败` : errorMessage);
            } finally {
                hideSplitLoading();
            }
        },
        [message, projectId],
    );

    const upscaleImageNode = useCallback(async (node: CanvasNodeData, params: CanvasImageUpscaleParams) => {
        setUpscaleNodeId(null);
        const hideLoading = message.loading("正在放大图片...", 0);
        try {
            const image = await media.upscale(node, params);
            const size = fitNodeSize(image.width, image.height);
            const childId = nanoid();
            const child: CanvasNodeData = {
                id: childId,
                type: CanvasNodeType.Image,
                title: "Upscaled Image",
                position: { x: node.position.x + node.width + 96, y: node.position.y },
                width: size.width,
                height: size.height,
                metadata: {
                    ...imageMetadata(image),
                    composerContent: canvasNodePrompt(node),
                },
            };
            if (!editor.appendDerived(node, [child])) return;
            setSelectedNodeIds(new Set([childId]));
            setDialogNodeId(childId);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "图片放大失败");
        } finally {
            hideLoading();
        }
    }, [message, projectId]);

    const generateImageFromTextNode = useCallback(
        (node: CanvasNodeData) => {
            const prompt = canvasNodePrompt(node);
            if (!prompt) {
                message.warning("文本节点为空，无法生图");
                return;
            }
            const sourceNode = nodesRef.current.find((item) => item.id === node.id);
            if (!sourceNode) return;
            const nodeSize = getNodeSpec(CanvasNodeType.Config);
            const configNode = createCanvasNode(
                CanvasNodeType.Config,
                {
                    x: sourceNode.position.x + sourceNode.width + 96 + nodeSize.width / 2,
                    y: sourceNode.position.y + sourceNode.height / 2,
                },
                {
                    prompt: "",
                    model: effectiveConfig.imageModel || effectiveConfig.model,
                    size: effectiveConfig.size,
                    count: getGenerationCount(effectiveConfig.canvasImageCount || effectiveConfig.count),
                },
            );
            const connection = { id: nanoid(), fromNodeId: sourceNode.id, toNodeId: configNode.id };
            const nextNodes = nodesRef.current.map((item) => (item.id === sourceNode.id ? { ...item, metadata: { ...item.metadata, content: prompt, richText: undefined, prompt, status: NODE_STATUS_SUCCESS } } : item)).concat(configNode);
            const nextConnections = [...connectionsRef.current, connection];
            nodesRef.current = nextNodes;
            connectionsRef.current = nextConnections;
            commitProjectPatch({ nodes: nextNodes, connections: nextConnections });
            setSelectedNodeIds(new Set([configNode.id]));
            setSelectedConnectionId(null);
            setDialogNodeId(configNode.id);
        },
        [effectiveConfig.canvasImageCount, effectiveConfig.count, effectiveConfig.imageModel, effectiveConfig.model, effectiveConfig.size, message],
    );

    const generateAudioFromTextNode = useCallback(
        (node: CanvasNodeData) => {
            const prompt = canvasNodePrompt(node);
            if (!prompt) {
                message.warning("文本节点为空，无法转语音");
                return;
            }
            const sourceNode = nodesRef.current.find((item) => item.id === node.id);
            if (!sourceNode) return;
            const nodeSize = getNodeSpec(CanvasNodeType.Audio);
            const audioNode = createCanvasNode(
                CanvasNodeType.Audio,
                {
                    x: sourceNode.position.x + sourceNode.width + 96 + nodeSize.width / 2,
                    y: sourceNode.position.y + sourceNode.height / 2,
                },
                {
                    prompt,
                    model: effectiveConfig.audioModel || effectiveConfig.model,
                },
            );
            const connection = { id: nanoid(), fromNodeId: sourceNode.id, toNodeId: audioNode.id };
            const nextNodes = nodesRef.current
                .map((item) =>
                    item.id === sourceNode.id
                        ? { ...item, metadata: { ...item.metadata, content: prompt, richText: undefined, prompt, status: NODE_STATUS_SUCCESS } }
                        : item,
                )
                .concat(audioNode);
            const nextConnections = [...connectionsRef.current, connection];
            nodesRef.current = nextNodes;
            connectionsRef.current = nextConnections;
            commitProjectPatch({ nodes: nextNodes, connections: nextConnections });
            setSelectedNodeIds(new Set([audioNode.id]));
            setSelectedConnectionId(null);
            setDialogNodeId(audioNode.id);
        },
        [effectiveConfig.audioModel, effectiveConfig.model, message],
    );

    const createPanoramaFromImageNode = useCallback(
        (node: CanvasNodeData, config?: PanoramaConfigConfirmPayload) => {
            const sourceNode = nodesRef.current.find((item) => item.id === node.id);
            if (!sourceNode) return;
            const nodeSize = getNodeSpec(CanvasNodeType.Panorama);
            const persistedProjection = config?.projection === "cylinder" ? "cylinder" : "equirectangular";
            const isDirectImage = config?.sourceMode === "image";
            const panoramaNode = createCanvasNode(
                CanvasNodeType.Panorama,
                {
                    x: sourceNode.position.x + sourceNode.width + 96 + nodeSize.width / 2,
                    y: sourceNode.position.y + sourceNode.height / 2,
                },
                {
                    model: effectiveConfig.imageModel || effectiveConfig.model,
                    size: PANORAMA_IMAGE_SIZE,
                    count: getGenerationCount(effectiveConfig.canvasImageCount || effectiveConfig.count),
                    panoramaProjection: persistedProjection,
                    ...(config?.prompt ? { prompt: config.prompt, panoramaSourcePrompt: config.prompt } : {}),
                },
            );
            const refIds = config?.referenceNodeIds?.length ? config.referenceNodeIds : [sourceNode.id];
            const extraConnections = refIds
                .filter((id) => id !== sourceNode.id && nodesRef.current.some((item) => item.id === id))
                .map((fromNodeId) => ({ id: nanoid(), fromNodeId, toNodeId: panoramaNode.id }));
            const primaryFromId = refIds[0] && nodesRef.current.some((item) => item.id === refIds[0]) ? refIds[0] : sourceNode.id;
            const connection = { id: nanoid(), fromNodeId: primaryFromId, toNodeId: panoramaNode.id };
            const nextNodes = [...nodesRef.current, panoramaNode];
            const nextConnections = [...connectionsRef.current, connection, ...extraConnections];
            nodesRef.current = nextNodes;
            connectionsRef.current = nextConnections;
            commitProjectPatch({ nodes: nextNodes, connections: nextConnections });
            setSelectedNodeIds(new Set([panoramaNode.id]));
            setSelectedConnectionId(null);
            // 图片直出模式直接连线进入查看器，不弹生成提示词框；AI 补全模式打开提示词面板方便直接生成。
            setDialogNodeId(isDirectImage ? null : panoramaNode.id);
        },
        [effectiveConfig.canvasImageCount, effectiveConfig.count, effectiveConfig.imageModel, effectiveConfig.model],
    );

    const openPortraitTextureEditor = useCallback(
        (node: CanvasNodeData) => {
            if (node.type !== CanvasNodeType.Image || (!node.metadata?.content && !node.metadata?.storageKey)) {
                message.warning("请先提供可用的图片再进行人像质感微调");
                return;
            }
            const sourceNode = nodesRef.current.find((item) => item.id === node.id) ?? node;
            const childId = nanoid();
            const portraitTexture = normalizePortraitTextureSettings(sourceNode.metadata?.portraitTexture);
            const child: CanvasNodeData = {
                id: childId,
                type: CanvasNodeType.Image,
                title: `${sourceNode.title || "图片"} · 人像质感`,
                position: { x: sourceNode.position.x + sourceNode.width + 96, y: sourceNode.position.y },
                width: sourceNode.width,
                height: sourceNode.height,
                metadata: {
                    prompt: "",
                    composerContent: "",
                    model: effectiveConfig.imageModel || effectiveConfig.model,
                    size: effectiveConfig.size,
                    count: 1,
                    manualTitle: true,
                    workflowKind: "portrait-texture",
                    portraitTexture,
                },
            };
            const connection = { id: nanoid(), fromNodeId: sourceNode.id, toNodeId: childId };
            const nextNodes = [...nodesRef.current, child];
            const nextConnections = [...connectionsRef.current, connection];
            nodesRef.current = nextNodes;
            connectionsRef.current = nextConnections;
            commitProjectPatch({ nodes: nextNodes, connections: nextConnections });
            setHoveredNodeId(null);
            setToolbarNodeId(null);
            setSelectedNodeIds(new Set([childId]));
            setSelectedConnectionId(null);
            setDialogNodeId(childId);
        },
        [commitProjectPatch, connectionsRef, effectiveConfig.imageModel, effectiveConfig.model, effectiveConfig.size, message, nodesRef, setDialogNodeId, setHoveredNodeId, setSelectedConnectionId, setSelectedNodeIds, setToolbarNodeId],
    );

    const quickSplitImageNode = useCallback(
        async (node: CanvasNodeData, grid: GridSplitSize) => {
            if (!isValidGridSplit(grid)) return;
            await splitImageNode(node, buildUniformGridSplitParams(grid));
        },
        [splitImageNode],
    );

    const removeImageBackground = useCallback(
        (node: CanvasNodeData) => {
            if (node.metadata?.locked) {
                message.warning("节点已锁定，无法去背景");
                return;
            }
            const sourceNode = nodesRef.current.find((item) => item.id === node.id) ?? node;
            const model = selectTransparentBackgroundRemovalModel(effectiveConfig) || effectiveConfig.imageModel || effectiveConfig.model;
            if (!model) {
                message.warning("当前暂无可用的去背景或图片编辑模型，请先配置模型");
                return;
            }
            const prompt = buildSharedRemoveBackgroundPrompt();
            const childId = nanoid();
            const child: CanvasNodeData = {
                id: childId,
                type: CanvasNodeType.Image,
                title: `${sourceNode.title || "图片"} · 去背景`,
                position: { x: sourceNode.position.x + sourceNode.width + 96, y: sourceNode.position.y },
                width: sourceNode.width,
                height: sourceNode.height,
                metadata: {
                    prompt,
                    composerContent: prompt,
                    model,
                    size: sourceNode.metadata?.size || effectiveConfig.size,
                    count: 1,
                    transparentBackground: "true",
                    imageOutputFormat: "png",
                    manualTitle: true,
                },
            };
            const connection = { id: nanoid(), fromNodeId: sourceNode.id, toNodeId: childId };
            const nextNodes = [...nodesRef.current, child];
            const nextConnections = [...connectionsRef.current, connection];
            nodesRef.current = nextNodes;
            connectionsRef.current = nextConnections;
            commitProjectPatch({ nodes: nextNodes, connections: nextConnections });
            setHoveredNodeId(null);
            setToolbarNodeId(null);
            setSelectedNodeIds(new Set([childId]));
            setSelectedConnectionId(null);
            if (executeGeneration) {
                void executeGeneration(childId, "image", prompt);
            } else {
                setDialogNodeId(childId);
            }
        },
        [commitProjectPatch, connectionsRef, effectiveConfig, executeGeneration, message, nodesRef, setDialogNodeId, setHoveredNodeId, setSelectedConnectionId, setSelectedNodeIds, setToolbarNodeId],
    );

    const outpaintImageNode = useCallback(
        async (node: CanvasNodeData, params: CanvasOutpaintConfirmPayload) => {
            if (node.metadata?.locked) {
                message.warning("节点已锁定，无法进行智能扩图");
                return;
            }
            const sourceNode = nodesRef.current.find((item) => item.id === node.id) ?? node;
            const model = params.model || effectiveConfig.imageModel || effectiveConfig.model;
            if (!model) {
                message.warning("当前暂无可用的图片生成模型，请先配置模型");
                return;
            }
            const naturalWidth = sourceNode.metadata?.naturalWidth || sourceNode.width;
            const naturalHeight = sourceNode.metadata?.naturalHeight || sourceNode.height;
            const layout = computeOutpaintLayout(naturalWidth, naturalHeight, params);
            if (!layout.hasExpansion) {
                message.info("请至少选择一个扩展方向");
                return;
            }
            const sourceResourceId = resourceIdFromStorageKey(sourceNode.metadata?.storageKey);
            const sourceUrl =
                sourceNode.metadata?.content?.trim() ||
                (sourceResourceId ? resourceFileUrl(sourceResourceId, undefined, { proxy: true }) : "");
            // 尝试经组合根注入的 L2 适配器离屏合成带透明留白的扩展底图；失败时优雅回退原图直连。
            const guide = sourceUrl && renderOutpaintGuide
                ? await renderOutpaintGuide(sourceUrl, naturalWidth, naturalHeight, params)
                : null;
            const prompt = buildOutpaintPrompt(params);
            const fitted = fitNodeSize(layout.canvasWidth, layout.canvasHeight);
            const outpaintStep = {
                id: nanoid(),
                kind: "composite" as const,
                size: { width: layout.canvasWidth, height: layout.canvasHeight },
                layers: [
                    {
                        source: {
                            kind: "image" as const,
                            ...(sourceResourceId ? { resourceId: sourceResourceId } : {}),
                            width: naturalWidth,
                            height: naturalHeight,
                        },
                        x: layout.offsetX,
                        y: layout.offsetY,
                    },
                ],
            };
            const mediaRecipe = sourceNode.metadata?.mediaRecipe
                ? appendMediaRecipeStep(sourceNode.metadata.mediaRecipe, outpaintStep)
                : createDerivedMediaRecipe(
                      { ...sourceNode, metadata: { ...sourceNode.metadata, naturalWidth, naturalHeight } },
                      outpaintStep,
                  );
            const childId = nanoid();
            const child: CanvasNodeData = {
                id: childId,
                type: CanvasNodeType.Image,
                title: `${sourceNode.title || "图片"} · 扩图`,
                position: { x: sourceNode.position.x + sourceNode.width + 96, y: sourceNode.position.y },
                width: fitted.width,
                height: fitted.height,
                metadata: {
                    prompt,
                    composerContent: prompt,
                    model,
                    ...(params.channelId ? { channelId: params.channelId } : {}),
                    size: layout.targetAspectRatio,
                    count: 1,
                    manualTitle: true,
                    ...(guide?.url ? { previewContent: guide.url } : {}),
                    ...(mediaRecipe ? { mediaRecipe } : {}),
                },
            };
            const connection = { id: nanoid(), fromNodeId: sourceNode.id, toNodeId: childId };
            const nextNodes = [...nodesRef.current, child];
            const nextConnections = [...connectionsRef.current, connection];
            nodesRef.current = nextNodes;
            connectionsRef.current = nextConnections;
            commitProjectPatch({ nodes: nextNodes, connections: nextConnections });
            setOutpaintNodeId(null);
            setHoveredNodeId(null);
            setToolbarNodeId(null);
            setSelectedNodeIds(new Set([childId]));
            setSelectedConnectionId(null);
            if (executeGeneration) {
                void executeGeneration(childId, "image", prompt);
            } else {
                setDialogNodeId(childId);
            }
        },
        [commitProjectPatch, connectionsRef, effectiveConfig.imageModel, effectiveConfig.model, executeGeneration, message, nodesRef, renderOutpaintGuide, setDialogNodeId, setHoveredNodeId, setOutpaintNodeId, setSelectedConnectionId, setSelectedNodeIds, setToolbarNodeId],
    );

    return {
        cropImageNode,
        outpaintImageNode,
        removeImageBackground,
        splitImageNode,
        quickSplitImageNode,
        upscaleImageNode,
        generateImageFromTextNode,
        generateAudioFromTextNode,
        createPanoramaFromImageNode,
        openPortraitTextureEditor,
    };
}

export type CanvasImageEditModel = ReturnType<typeof useCanvasImageEditActions>;
