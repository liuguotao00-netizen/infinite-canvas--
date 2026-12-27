import { requestResponse } from "@/shared/api/client";
import { inspectLayerAlpha, MAX_GROUP_PIXELS, MAX_IMAGE_LAYERS, MAX_LAYER_PIXELS, validateImageLayerOutput, type LayerRasterInfo } from "@/features/canvas/lib/canvas-image-layers";
import { withResourceProxy } from "@/shared/api/resources";
import { getImageBlob } from "@/shared/media/image-storage";
import type { CanvasNodeData, CanvasNodeMetadata } from "@/shared/types/canvas";

type LayerInput = { dataUrl: string; storageKey?: string; width?: number; height?: number; bytes?: number; mimeType?: string };
type DecodedLayer = { bitmap: ImageBitmap; blob: Blob; info: LayerRasterInfo };

export async function decodeLayer(input: LayerInput): Promise<DecodedLayer> {
    let blob = input.storageKey ? await getImageBlob(input.storageKey) : null;
    if (!blob) {
        const response = await requestResponse(withResourceProxy(input.dataUrl));
        if (!response.ok) throw new Error("无法读取完整图层资源");
        blob = await response.blob();
    }
    const bitmap = await createImageBitmap(blob);
    try {
        if (bitmap.width * bitmap.height > MAX_LAYER_PIXELS) throw new Error("图层尺寸超过处理上限");
        const canvas = document.createElement("canvas");
        canvas.width = bitmap.width;
        canvas.height = bitmap.height;
        const context = canvas.getContext("2d", { willReadFrequently: true });
        if (!context) throw new Error("浏览器不支持图层合成");
        context.drawImage(bitmap, 0, 0);
        const info = inspectLayerAlpha(bitmap.width, bitmap.height, context.getImageData(0, 0, bitmap.width, bitmap.height).data);
        canvas.width = canvas.height = 0;
        return { bitmap, blob, info };
    } catch (error) {
        bitmap.close();
        throw error;
    }
}

function pngBlob(canvas: HTMLCanvasElement) {
    return new Promise<Blob>((resolve, reject) => canvas.toBlob((blob) => (blob ? resolve(blob) : reject(new Error("图层合成 PNG 失败"))), "image/png"));
}

/** 验收所有输出后一次提交；失败时不留下部分画布图层。 */


/** 编辑、删除、调整顺序后用同一组坐标重建合成图，画布展开位置不参与。 */
export async function composeCanvasImageLayerGroup(group: NonNullable<CanvasNodeMetadata["imageLayerGroup"]>, nodes: CanvasNodeData[]) {
    const firstVisible = group.layers.find((layer) => layer.visible) || group.layers[0];
    const firstNode = firstVisible ? nodes.find((item) => item.id === firstVisible.nodeId) : undefined;
    const width = group.width || firstNode?.metadata?.naturalWidth || 0;
    const height = group.height || firstNode?.metadata?.naturalHeight || 0;
    if (!Number.isSafeInteger(width) || !Number.isSafeInteger(height) || width <= 0 || height <= 0 || width * height > MAX_LAYER_PIXELS) throw new Error("图层组合成尺寸无效");
    if (group.layers.length > MAX_IMAGE_LAYERS || width * height * group.layers.length > MAX_GROUP_PIXELS || group.layers.some((layer) => (layer.x != null && !Number.isFinite(layer.x)) || (layer.y != null && !Number.isFinite(layer.y))))
        throw new Error("图层组合成参数无效或超过处理上限");
    const canvas = document.createElement("canvas");
    canvas.width = width;
    canvas.height = height;
    const context = canvas.getContext("2d");
    if (!context) throw new Error("浏览器不支持图层合成");
    for (const layer of group.layers) {
        if (!layer.visible) continue;
        const node = nodes.find((item) => item.id === layer.nodeId);
        if (!node?.metadata?.content) throw new Error("图层资源缺失，无法更新合成图");
        const decoded = await decodeLayer({ dataUrl: node.metadata.content, storageKey: node.metadata.storageKey });
        try {
            if (decoded.info.width !== width || decoded.info.height !== height) throw new Error("编辑后的图层尺寸与图层组不一致，无法合成");
            if (node.metadata.imageLayer?.kind) validateImageLayerOutput(decoded.info);
            context.drawImage(decoded.bitmap, layer.x ?? 0, layer.y ?? 0);
        } finally {
            decoded.bitmap.close();
        }
    }
    const blob = await pngBlob(canvas);
    canvas.width = canvas.height = 0;
    return blob;
}
