import { catalogImageProfile } from "@/lib/model-image-capability";
import { imageLayerDecomposition } from "@/lib/catalog-capability";
import type { AiConfig } from "@/stores/use-config-store";
import type { CanvasNodeData, CanvasNodeMetadata } from "@/app/(user)/canvas/types";

export const MAX_IMAGE_LAYERS = 32;
export const MAX_LAYER_PIXELS = 16_777_216;
export const MAX_GROUP_PIXELS = 67_108_864;
export const IMAGE_LAYER_REGION_INSTRUCTIONS =
    "若目标含 <bbox>左 上 右 下</bbox>，它是整张参考图的 0–1000 相对坐标，不是像素：像素 x=坐标×参考图宽度/1000，像素 y=坐标×参考图高度/1000。区域只用于定位本层，不能把该区域裁成新画布、居中或放大；保持原始画布和对象位置。";

export type ImageLayerGeneration = { prompt: string; background: "opaque" | "transparent" };

export function parseImageLayerGeneration(value: unknown, index: number): ImageLayerGeneration {
    if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error(`规划第 ${index + 1} 层缺少独立生成参数，未提交拆图任务`);
    const item = value as Record<string, unknown>;
    if (typeof item.prompt !== "string" || !item.prompt.trim() || item.prompt.length > 3200) throw new Error(`规划第 ${index + 1} 层的独立提示词无效，未提交拆图任务`);
    const background = index === 0 ? "opaque" : "transparent";
    if (item.background !== background) throw new Error(`规划第 ${index + 1} 层的透明度参数与图层角色冲突，未提交拆图任务`);
    if (Object.keys(item).some((key) => key !== "prompt" && key !== "background")) throw new Error(`规划第 ${index + 1} 层包含不支持的生成参数，未提交拆图任务`);
    return { prompt: item.prompt.trim(), background };
}

export function imageLayerGenerationConfig(config: AiConfig, generation: ImageLayerGeneration, index: number): AiConfig {
    const validated = parseImageLayerGeneration(generation, index);
    return { ...config, count: "1", imageParameters: { ...config.imageParameters, transparentBackground: String(validated.background === "transparent") } };
}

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

export function hasUsableLayerTransparency(info: LayerRasterInfo) {
    return info.transparent && (info.transparentPixels === undefined || info.transparentPixels >= Math.max(1, Math.ceil(info.width * info.height * 0.001)));
}

export function validateImageLayerOutput(info: LayerRasterInfo) {
    if (!info.nonempty) throw new Error("提取结果是完全透明的空图层");
}

export function validateImageLayerRole(info: LayerRasterInfo, index: number) {
    if (!info.nonempty) throw new Error("提取结果是完全透明的空图层");
    if (index === 0 && info.opaque !== true) throw new Error("背景底图仍含透明或半透明像素，未形成完整不透明场景；请单独重新生成背景，不会自动付费重试");
    if (index > 0 && !hasUsableLayerTransparency(info)) throw new Error("对象图层未返回有效的真实透明背景，棋盘格、纯色或零散透明像素不能作为去背景结果");
}

export function validateLayerRasters(layers: LayerRasterInfo[]) {
    if (layers.length < 2) throw new Error("拆层至少需要两张独立图片，单张拼版图不能作为图层结果");
    if (layers.length > MAX_IMAGE_LAYERS) throw new Error(`图层数量超过 ${MAX_IMAGE_LAYERS} 层处理上限`);
    const { width, height } = layers[0];
    if (layers.some((layer) => !layer.nonempty)) throw new Error("拆层结果包含完全透明的空图层");
    if (layers.some((layer) => layer.width !== width || layer.height !== height)) throw new Error("图层尺寸不一致，无法确定合成坐标；请使用同尺寸透明图层输出");
    if (width * height > MAX_LAYER_PIXELS || width * height * layers.length > MAX_GROUP_PIXELS) throw new Error("图层总像素量超过处理上限");
    const opaque = layers.flatMap((layer, index) => (layer.transparent ? [] : [index]));
    if (opaque.length !== 1) return layers.map((_, index) => index);
    return [...opaque, ...layers.flatMap((layer, index) => (layer.transparent ? [index] : []))];
}

export function supportsLayerDecomposition(config: AiConfig, model: string) {
    const profile = catalogImageProfile(config, model, config.imageChannelId);
    return imageLayerDecomposition(profile);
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

export function reorderLayer(node: CanvasNodeData, layerNodeId: string, direction: number): CanvasNodeData {
    const group = node.metadata?.imageLayerGroup;
    if (!group) return node;
    const layers = group.layers.map((layer) => ({ ...layer }));
    const index = layers.findIndex((layer) => layer.nodeId === layerNodeId);
    const target = index + direction;
    if (index < 0 || target < 0 || target >= layers.length) return node;
    [layers[index], layers[target]] = [layers[target], layers[index]];
    return { ...node, metadata: { ...node.metadata, imageLayerGroup: { ...group, layers, compositeStatus: "updating", compositeError: undefined } } };
}

export function toggleLayerVisible(node: CanvasNodeData, layerNodeId: string): CanvasNodeData {
    const group = node.metadata?.imageLayerGroup;
    if (!group) return node;
    return {
        ...node,
        metadata: {
            ...node.metadata,
            imageLayerGroup: {
                ...group,
                layers: group.layers.map((layer) => (layer.nodeId === layerNodeId ? { ...layer, visible: !layer.visible } : layer)),
                compositeStatus: "updating",
            },
        },
    };
}
