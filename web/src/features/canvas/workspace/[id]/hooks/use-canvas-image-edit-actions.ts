import { useCallback } from "react";
import { nanoid } from "nanoid";

import { deleteStoredImages, uploadImage, type UploadedImage } from "@/shared/media/image-storage";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { getGenerationCount } from "../../canvas-generation-task-sync";
import type { CanvasImageCropRect } from "../../components/canvas-node-crop-dialog";
import { appendMediaRecipeStep, createDerivedMediaRecipe, imageCropToPixelRect } from "../../../media/domain/media-recipe";
import type { CanvasImageSplitParams } from "../../components/canvas-node-split-dialog";
import type { CanvasImageUpscaleParams } from "../../components/canvas-node-upscale-dialog";
import { getNodeSpec } from "@/features/canvas/editor/node-registry";
import { createCanvasNode, imageMetadata } from "../../utils/canvas-node-helpers";
import { canvasNodePrompt } from "../../utils/canvas-resource-references";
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
    | "setDialogNodeId"
    | "setCropNodeId"
    | "setSplitNodeId"
    | "setUpscaleNodeId"
    | "connectionsRef"
    | "projectId"
>;

/** 图片裁剪/切分/放大与文本节点生图配置等编辑动作。 */
export function useCanvasImageEditActions(page: CanvasImageEditDeps, { editor, media, signal }: CanvasSession) {
    const { message, effectiveConfig, nodesRef, commitProjectPatch, setSelectedNodeIds, setSelectedConnectionId, setDialogNodeId, setCropNodeId, setSplitNodeId, setUpscaleNodeId, connectionsRef, projectId } = page;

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
                const rows = params.horizontalLines.length + 1;
                const columns = params.verticalLines.length + 1;
                const gap = 16;
                const cellWidth = node.width / columns;
                const cellHeight = node.height / rows;
                const startX = node.position.x + node.width + 96;
                const startY = node.position.y;
                const uploadResults = await Promise.allSettled(
                    pieces.map(async (piece) => ({
                        piece,
                        image: await uploadImage(piece.dataUrl),
                    })),
                );
                const uploadedPieces = uploadResults.flatMap((result) => result.status === "fulfilled" ? [result.value] : []);
                uploadedImages = uploadedPieces.map(({ image }) => image);
                const failedUpload = uploadResults.find((result) => result.status === "rejected");

                if (failedUpload?.status === "rejected") throw failedUpload.reason;

                const childNodes = uploadedPieces.map(({ piece, image }) => {
                    const id = nanoid();
                    return {
                        id,
                        type: CanvasNodeType.Image,
                        title: `${node.title || "图片"} ${piece.row + 1}-${piece.column + 1}`,
                        position: { x: startX + piece.column * (cellWidth + gap), y: startY + piece.row * (cellHeight + gap) },
                        width: cellWidth,
                        height: cellHeight,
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

    return {
        cropImageNode,
        splitImageNode,
        upscaleImageNode,
        generateImageFromTextNode,
    };
}

export type CanvasImageEditModel = ReturnType<typeof useCanvasImageEditActions>;
