import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import { recordReplacedMediaVersion } from "@/features/canvas/lib/canvas-media-versions";
import type { MediaRecipe, MediaRecipeSource } from "@/shared/types/media-recipe";

export type ImageQuarterTurns = 0 | 1 | 2 | 3;
export type ImageRotationDirection = -1 | 0 | 1;
export type CanvasImageRotation = NonNullable<CanvasNodeMetadata["imageRotation"]>;
export type RotationImage = CanvasImageRotation["original"];

function sameResource(left: RotationImage | undefined, right: RotationImage) {
    if (!left) return false;
    return left.storageKey && right.storageKey ? left.storageKey === right.storageKey : left.content === right.content;
}

/** Replacing an image starts a new rotation source even if the upload retained unrelated metadata. */
export function currentImageRotation(node: CanvasNodeData): CanvasImageRotation | undefined {
    const saved = node.metadata?.imageRotation;
    if (!saved) return undefined;
    const active = saved.quarterTurns === 0 ? saved.original : saved.variants?.[saved.quarterTurns];
    return sameResource(active, { content: node.metadata?.content || "", storageKey: node.metadata?.storageKey, width: 0, height: 0 }) ? saved : undefined;
}

export function canRotateCanvasImage(node: CanvasNodeData) {
    return (
        node.type === CanvasNodeType.Image &&
        Boolean(node.metadata?.content || node.metadata?.storageKey) &&
        node.metadata?.status !== "loading" &&
        !node.metadata?.fileUpload &&
        !node.metadata?.imageLayerGroup &&
        !node.metadata?.imageLayer &&
        !node.metadata?.layerExtraction
    );
}

export function nextImageQuarterTurns(current: ImageQuarterTurns, direction: ImageRotationDirection): ImageQuarterTurns {
    return direction === 0 ? 0 : (((current + direction + 4) % 4) as ImageQuarterTurns);
}

export function imageRotationSourceKey(node: CanvasNodeData) {
    return `${node.metadata?.storageKey || node.metadata?.content || ""}:${currentImageRotation(node)?.quarterTurns || 0}`;
}

function rotationRecipeSource(node: CanvasNodeData, rotation: CanvasImageRotation): MediaRecipeSource {
    const original = rotation.original;
    const storageKey = original.storageKey?.trim() || "";
    const content = original.content?.trim() || "";
    const resourceId = storageKey.startsWith("resource:") ? storageKey : !storageKey && content && !content.startsWith("data:") && !content.startsWith("blob:") ? content : undefined;
    const localKey = !resourceId ? storageKey || `local:${node.id}` : undefined;
    return {
        kind: "image",
        ...(resourceId ? { resourceId } : {}),
        ...(localKey ? { localKey } : {}),
        ...(original.width ? { width: original.width } : {}),
        ...(original.height ? { height: original.height } : {}),
    };
}

function rotationMediaRecipe(node: CanvasNodeData, rotation: CanvasImageRotation): MediaRecipe {
    const existing = node.metadata?.mediaRecipe;
    const source = existing?.source || rotationRecipeSource(node, rotation);
    const baseSteps = existing?.steps || [];
    const withoutTrailingRotate = baseSteps.at(-1)?.kind === "rotate" ? baseSteps.slice(0, -1) : baseSteps;
    const steps = rotation.quarterTurns
        ? [...withoutTrailingRotate, { id: `rotate-${rotation.quarterTurns}`, kind: "rotate" as const, quarterTurns: rotation.quarterTurns }]
        : withoutTrailingRotate;
    return { id: existing?.id || `recipe-${node.id}`, source, steps };
}

/** The new file replaces this node only. Task records and previously generated output nodes remain immutable. */
export function applyCanvasImageRotation(node: CanvasNodeData, rotation: CanvasImageRotation): CanvasNodeData {
    const image = rotation.quarterTurns === 0 ? rotation.original : rotation.variants?.[rotation.quarterTurns];
    if (!image) throw new Error("旋转后的图片资源缺失");
    const currentTurns = currentImageRotation(node)?.quarterTurns || 0;
    const swapped = (rotation.quarterTurns - currentTurns) % 2 !== 0;
    const width = swapped ? node.height : node.width;
    const height = swapped ? node.width : node.height;
    const rotated: CanvasNodeData = {
        ...node,
        width,
        height,
        position: { x: node.position.x + (node.width - width) / 2, y: node.position.y + (node.height - height) / 2 },
        metadata: {
            ...node.metadata,
            status: "success",
            errorDetails: undefined,
            content: image.content,
            storageKey: image.storageKey,
            naturalWidth: image.width,
            naturalHeight: image.height,
            bytes: image.bytes,
            mimeType: image.mimeType,
            assetId: undefined,
            imageRotation: rotation,
            mediaRecipe: rotationMediaRecipe(node, rotation),
        },
    };
    // 旋转后的资源是新文件：把旋转前的媒体记为历史版本，并让当前版本指向新资源，避免版本徽标失配。
    return recordReplacedMediaVersion(node, rotated, "upload");
}

export function commitCanvasImageRotation(nodes: CanvasNodeData[], nodeId: string, expectedSourceKey: string, rotation: CanvasImageRotation) {
    const source = nodes.find((node) => node.id === nodeId);
    if (!source || !canRotateCanvasImage(source) || imageRotationSourceKey(source) !== expectedSourceKey) return nodes;
    return nodes.map((node) => (node.id === nodeId ? applyCanvasImageRotation(node, rotation) : node));
}
