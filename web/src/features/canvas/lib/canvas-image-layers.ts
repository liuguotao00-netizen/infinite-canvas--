import type { CanvasNodeData, CanvasNodeMetadata } from "@/shared/types/canvas";

export const MAX_IMAGE_LAYERS = 32;
export const MAX_LAYER_PIXELS = 16_777_216;
export const MAX_GROUP_PIXELS = 67_108_864;

export type LayerRasterInfo = { width: number; height: number; transparent: boolean; nonempty: boolean; opaque?: boolean; transparentPixels?: number };

export function inspectLayerAlpha(width: number, height: number, rgba: Uint8ClampedArray): LayerRasterInfo {
    if (!Number.isSafeInteger(width) || !Number.isSafeInteger(height) || width <= 0 || height <= 0 || width * height > MAX_LAYER_PIXELS || rgba.length !== width * height * 4) {
        throw new Error("图层尺寸无效或超过处理上限");
    }
    let transparent = false;
    let nonempty = false;
    let opaque = true;
    let transparentPixels = 0;
    for (let index = 3; index < rgba.length; index += 4) {
        if (rgba[index] === 0) {
            transparent = true;
            transparentPixels += 1;
        }
        if (rgba[index] > 0) nonempty = true;
        if (rgba[index] !== 255) opaque = false;
    }
    return { width, height, transparent, nonempty, opaque, transparentPixels };
}

export function validateImageLayerOutput(info: LayerRasterInfo) {
    if (!info.nonempty) throw new Error("提取结果是完全透明的空图层");
}

export function parseExperimentalLayerTargets(text: string) {
    const targets = text
        .split(/\r?\n/)
        .map((value) => value.trim())
        .filter(Boolean);
    if (targets.length < 2 || targets.length > 8) throw new Error("拆层需填写 2–8 层，每行一层；第一层为背景底图");
    if (new Set(targets).size !== targets.length) throw new Error("拆层目标不能重复");
    return targets;
}

export function layerGroupFromChildren(rootId: string, childIds: string[]) {
    return {
        layers: childIds.map((nodeId) => ({ nodeId, visible: true, x: 0, y: 0 })),
        compositeStatus: "idle" as const,
    };
}

export function imageLayerCompositeSignature(group: NonNullable<CanvasNodeMetadata["imageLayerGroup"]>, nodes: CanvasNodeData[]) {
    const byId = new Map(nodes.map((node) => [node.id, node]));
    return JSON.stringify([
        group.width,
        group.height,
        group.layers.map((layer) => {
            const node = byId.get(layer.nodeId);
            return [layer.nodeId, layer.x, layer.y, layer.visible, node?.metadata?.storageKey || node?.metadata?.content || "", node?.metadata?.naturalWidth, node?.metadata?.naturalHeight];
        }),
    ]);
}
