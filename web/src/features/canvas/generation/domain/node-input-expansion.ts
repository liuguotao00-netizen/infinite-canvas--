/**
 * 画布节点多模态输入展开 L1 纯域引擎（零 React / DOM / 网络 / Store 依赖）：
 * - 单源负责将上游画布节点（角色卡、商品卡、图片/全景/媒体转换、调色节点、视频、音频、文本）
 *   按目标节点模态（`text` / `audio` / `video` / `image`）展开为规范化的 `ExpandedNodeInput[]`；
 * - 由 `workspace/canvas-generation-context.ts` 与 `workspace/utils/canvas-resource-references.ts` 共同消费，
 *   根治角色卡声音画像（`compileCharacterVoicePrompt`）在两处展开逻辑中的漂移。
 */
import {
    compileCharacterCardPrompt,
    compileCharacterVoicePrompt,
    compileProductCardPrompt,
    getAnchorCardActiveImages,
    normalizeCharacterCardData,
    normalizeProductCardData,
    productImageAngleLabel,
} from "../../lib/canvas-anchor-cards";
import {
    extractCanvasNodePrimaryVisual,
    type CanvasNodeVisualSource,
} from "../../lib/canvas-node-visual";
import { isNeutralColorGrade, normalizeColorGrade } from "../../media/domain/color-grade";
import type { ReferenceImage } from "@/shared/types/image";
import {
    CanvasNodeType,
    type CanvasColorGrade,
    type CanvasConnection,
    type CanvasNodeData,
} from "@/shared/types/canvas";

export type ExpandedInputKind = "image" | "video" | "audio" | "text";

type TargetGenerationModality = "text" | "audio" | "video" | "image";

/** 角色卡绑定音色的结构化槽位常量。 */
export const CHARACTER_VOICE_AUDIO_SLOT = "character-voice" as const;

/** 解析首尾帧节点引用：支持结构化 `(nodeId, slotId)` 与 `#` 槽位格式 `${nodeId}#${slotId}`。 */
export function normalizeFrameSlotRef(
    rawNodeId?: string,
    explicitSlotId?: string,
): { nodeId: string; slotId?: string } | null {
    const trimmed = rawNodeId?.trim();
    if (!trimmed) return null;
    const explicit = explicitSlotId?.trim() || undefined;
    const hashIdx = trimmed.indexOf("#");
    if (hashIdx > 0) {
        const nodeId = trimmed.slice(0, hashIdx).trim();
        const hashSlot = trimmed.slice(hashIdx + 1).trim() || undefined;
        return nodeId ? { nodeId, ...(explicit ?? hashSlot ? { slotId: explicit ?? hashSlot } : {}) } : null;
    }
    return { nodeId: trimmed, ...(explicit ? { slotId: explicit } : {}) };
}

/** 解析参考音频节点引用：支持结构化 `(nodeId, slot)` 与 `#` 槽位格式 `${nodeId}#character-voice`。 */
export function normalizeAudioSlotRef(
    rawNodeId?: string,
    explicitSlot?: "character-voice",
): { nodeId: string; slot?: "character-voice" } | null {
    const trimmed = rawNodeId?.trim();
    if (!trimmed) return null;
    const hashIdx = trimmed.indexOf("#");
    if (hashIdx > 0) {
        const nodeId = trimmed.slice(0, hashIdx).trim();
        const hashSlot = trimmed.slice(hashIdx + 1).trim();
        const slot = explicitSlot ?? (hashSlot === CHARACTER_VOICE_AUDIO_SLOT ? CHARACTER_VOICE_AUDIO_SLOT : undefined);
        return nodeId ? { nodeId, ...(slot ? { slot } : {}) } : null;
    }
    return { nodeId: trimmed, ...(explicitSlot ? { slot: explicitSlot } : {}) };
}

/** 调色参考图离屏烘焙元数据（供组合根注入的 L2 `color-grade-bake` 适配器消费）。 */
export type ColorGradeBakeMeta = {
    sourceUrl: string;
    grade: CanvasColorGrade;
};

/** 调色参考图离屏烘焙端口（由组合根 `canvas-client-page.tsx` 注入）。 */
export type ColorGradeBakePort = (
    image: ReferenceImage,
    meta: ColorGradeBakeMeta,
) => Promise<ReferenceImage>;

export type ExpandedNodeInput = {
    /** 永远为真实画布节点 ID，严禁拼接 `::` 伪节点 ID。 */
    nodeId: string;
    /** 节点内结构化槽位标识（如商品卡图片 ID、角色卡造型 ID 或 `"character-voice"`）。 */
    slotId?: string;
    /** 真实源节点 ID（始终指向原始画布节点 ID）。 */
    sourceNodeId?: string;
    kind: ExpandedInputKind;
    title: string;
    /** 文本输入的正文内容。 */
    text?: string;
    /** 锚点卡随视觉/音频参考同步注入下游提示词的结构化锁定描述。 */
    pairedText?: string;
    previewUrl?: string;
    previewSource?: string;
    storageKey?: string;
    mimeType?: string;
    fileName?: string;
    bytes?: number;
    width?: number;
    height?: number;
    durationMs?: number;
    /** 若当前输入由非中性无损调色节点产出，附带调色上游与参数供编排层登记烘焙。 */
    colorGradeSource?: {
        upstreamStorageKey?: string;
        upstreamContent?: string;
        upstreamPreviewContent?: string;
        grade: CanvasColorGrade;
    };
};

function isVisualImageNodeType(type?: CanvasNodeType): boolean {
    return type === CanvasNodeType.Image || type === CanvasNodeType.Panorama;
}

/** 判定目标生成节点的期望输入模态。 */
function resolveTargetGenerationModality(targetNode?: CanvasNodeData): TargetGenerationModality {
    if (
        targetNode?.type === CanvasNodeType.Text ||
        (targetNode?.type === CanvasNodeType.Config && targetNode.metadata?.generationMode === "text")
    ) {
        return "text";
    }
    if (
        targetNode?.type === CanvasNodeType.Audio ||
        (targetNode?.type === CanvasNodeType.Config && targetNode.metadata?.generationMode === "audio")
    ) {
        return "audio";
    }
    if (
        targetNode?.type === CanvasNodeType.Video ||
        (targetNode?.type === CanvasNodeType.Config && targetNode.metadata?.generationMode === "video")
    ) {
        return "video";
    }
    return "image";
}

/** 提取画布节点的规范提示词文本（纯域，供展开器与引用列表单源复用）。 */
export function readCanonicalNodePrompt(node: CanvasNodeData): string {
    if (node.type === CanvasNodeType.Text) return String(node.metadata?.content || "").trim();
    if (node.type === CanvasNodeType.Character) {
        const compiled = compileCharacterCardPrompt(normalizeCharacterCardData(node.metadata?.characterCard));
        return compiled || String(node.metadata?.content || "").trim();
    }
    if (node.type === CanvasNodeType.Product) {
        const compiled = compileProductCardPrompt(normalizeProductCardData(node.metadata?.productCard));
        return compiled || String(node.metadata?.content || "").trim();
    }
    return String(node.metadata?.composerContent || node.metadata?.prompt || "").trim();
}

/** 读取无损调色节点已烘焙的显式结果（如 `resultDataUrl` / `content` / `storageKey`）。 */
export function readBakedColorGradeMedia(node: CanvasNodeData): { storageKey?: string; content?: string; previewUrl?: string; mimeType?: string } | null {
    if (node.type !== CanvasNodeType.ColorGrade) return null;
    const metadata = node.metadata;
    const extra = (metadata || {}) as Record<string, unknown>;
    const resultDataUrl = typeof extra.resultDataUrl === "string" ? extra.resultDataUrl.trim() : "";
    const content = metadata?.content?.trim() || "";
    const previewContent = metadata?.previewContent?.trim() || "";
    const storageKey = metadata?.storageKey?.trim() || "";
    const resolvedContent = content || resultDataUrl;
    if (!resolvedContent && !storageKey && !previewContent) return null;
    return {
        ...(storageKey ? { storageKey } : {}),
        ...(resolvedContent ? { content: resolvedContent } : {}),
        previewUrl: previewContent || resolvedContent || undefined,
        mimeType: metadata?.mimeType || "image/png",
    };
}

/** 查找无损调色节点连入的首个有效上游视觉节点（基于 12 节点视觉提取器单源实现，自动连通角色卡/商品卡与预处理图）。 */
export function resolveColorGradeUpstreamVisual(
    node: CanvasNodeData,
    allNodes: readonly CanvasNodeData[],
    connections: readonly CanvasConnection[],
): { node: CanvasNodeData; visual: CanvasNodeVisualSource } | null {
    const incomingIds = connections.filter((edge) => edge.toNodeId === node.id).map((edge) => edge.fromNodeId);
    if (!incomingIds.length) return null;
    const byId = new Map(allNodes.map((item) => [item.id, item]));
    for (const sourceId of incomingIds) {
        const candidate = byId.get(sourceId);
        if (!candidate) continue;
        const visual = extractCanvasNodePrimaryVisual(candidate);
        if (visual && (visual.content || visual.previewUrl || visual.storageKey)) {
            return { node: candidate, visual };
        }
    }
    return null;
}

export type NodeResourceLookupContext = {
    allNodes?: readonly CanvasNodeData[];
    connections?: readonly CanvasConnection[];
};

/** 判定普通节点在引用列表中的主资源类型（用于判断是否为可引用节点，支持 MediaConversion 与有效 ColorGrade）。 */
export function resolveNodePrimaryResourceKind(
    node: CanvasNodeData,
    context?: NodeResourceLookupContext,
): ExpandedInputKind | null {
    if (node.type === CanvasNodeType.Character) {
        if (getAnchorCardActiveImages(node).length > 0) return "image";
        const card = normalizeCharacterCardData(node.metadata?.characterCard);
        if (compileCharacterCardPrompt(card) || String(node.metadata?.content || "").trim()) return "text";
        if (card.voiceSampleResourceKey || card.voiceSampleUrl || card.voiceId) return "audio";
        return null;
    }
    if (node.type === CanvasNodeType.Product) {
        if (getAnchorCardActiveImages(node).length > 0) return "image";
        const card = normalizeProductCardData(node.metadata?.productCard);
        if (compileCharacterCardPromptOrEmpty(card) || String(node.metadata?.content || "").trim()) return "text";
        return null;
    }
    if (node.type === CanvasNodeType.MediaConversion && (node.metadata?.content || node.metadata?.storageKey)) {
        return "image";
    }
    if (node.type === CanvasNodeType.ColorGrade) {
        if (readBakedColorGradeMedia(node)) return "image";
        if (
            context?.allNodes?.length &&
            context?.connections?.length &&
            resolveColorGradeUpstreamVisual(node, context.allNodes, context.connections)
        ) {
            return "image";
        }
        return null;
    }
    if (isVisualImageNodeType(node.type) && (node.metadata?.content || node.metadata?.storageKey)) return "image";
    if (node.type === CanvasNodeType.Video && (node.metadata?.content || node.metadata?.storageKey)) return "video";
    if (node.type === CanvasNodeType.Audio && (node.metadata?.content || node.metadata?.storageKey)) return "audio";
    if (node.type === CanvasNodeType.Text && readCanonicalNodePrompt(node)) return "text";
    return null;
}

function compileCharacterCardPromptOrEmpty(card: ReturnType<typeof normalizeProductCardData>): string {
    return compileProductCardPrompt(card);
}

function expandCharacterCard(node: CanvasNodeData, modality: TargetGenerationModality): ExpandedNodeInput[] {
    const card = normalizeCharacterCardData(node.metadata?.characterCard);
    const compiled = compileCharacterCardPrompt(card) || String(node.metadata?.content || "").trim();
    const voicePrompt = compileCharacterVoicePrompt(card);
    const title = card.name || node.title || "角色卡";
    const hasVoiceSample = Boolean(card.voiceSampleResourceKey || card.voiceSampleUrl);
    const voicePreviewSource = `char-audio:${card.voiceId || ""}:${card.voiceSampleResourceKey || card.voiceSampleUrl || ""}`;

    const makeVoiceAudio = (pairedText?: string, fallbackVoiceTitle = false): ExpandedNodeInput => ({
        nodeId: node.id,
        slotId: CHARACTER_VOICE_AUDIO_SLOT,
        sourceNodeId: node.id,
        kind: "audio",
        title: card.voiceName ? `${title} · ${card.voiceName}` : fallbackVoiceTitle ? `${title} · 声音` : title,
        fileName: `character-voice-${node.id}.mp3`,
        mimeType: "audio/mpeg",
        previewUrl: card.voiceSampleUrl,
        previewSource: voicePreviewSource,
        storageKey: card.voiceSampleResourceKey,
        ...(pairedText ? { pairedText } : {}),
    });

    const activeImage = getAnchorCardActiveImages(node)[0];

    // P1-28：文本节点接入角色卡时，若存在激活造型图则一并展开供多模态视觉大模型看图，并通过 pairedText 注入结构化档案。
    if (modality === "text") {
        const mergedText = [compiled, voicePrompt].filter(Boolean).join("\n\n");
        if (activeImage) {
            return [
                {
                    nodeId: node.id,
                    slotId: activeImage.id,
                    sourceNodeId: node.id,
                    kind: "image",
                    title: activeImage.label ? `${title} · ${activeImage.label}` : title,
                    fileName: `character-${node.id}-${activeImage.id}.png`,
                    mimeType: "image/png",
                    previewUrl: activeImage.previewUrl,
                    previewSource: `char:${card.selectedOutfitId || ""}:${activeImage.storageKey || activeImage.previewUrl || ""}`,
                    storageKey: activeImage.storageKey,
                    ...(mergedText ? { pairedText: mergedText } : {}),
                },
            ];
        }
        return mergedText
            ? [{ nodeId: node.id, sourceNodeId: node.id, kind: "text", title, text: mergedText }]
            : [];
    }

    if (modality === "audio") {
        const mergedAudioText = [compiled, voicePrompt].filter(Boolean).join("\n\n");
        if (hasVoiceSample) {
            return [makeVoiceAudio(mergedAudioText || undefined)];
        }
        return mergedAudioText
            ? [{ nodeId: node.id, sourceNodeId: node.id, kind: "text", title, text: mergedAudioText }]
            : [];
    }

    const isVideoTarget = modality === "video";
    const outputs: ExpandedNodeInput[] = [];
    if (activeImage) {
        const imagePaired =
            compiled && isVideoTarget && !hasVoiceSample && voicePrompt
                ? `${compiled}\n\n${voicePrompt}`
                : compiled || undefined;
        outputs.push({
            nodeId: node.id,
            slotId: activeImage.id,
            sourceNodeId: node.id,
            kind: "image",
            title: activeImage.label ? `${title} · ${activeImage.label}` : title,
            fileName: `character-${node.id}-${activeImage.id}.png`,
            mimeType: "image/png",
            previewUrl: activeImage.previewUrl,
            previewSource: `char:${card.selectedOutfitId || ""}:${activeImage.storageKey || activeImage.previewUrl || ""}`,
            storageKey: activeImage.storageKey,
            ...(imagePaired ? { pairedText: imagePaired } : {}),
        });
    }
    // 视频节点引用角色卡时，一并注入角色绑定的声音样本与声音画像，采用真实 nodeId + slotId="character-voice" 零魔法字符串。
    if (isVideoTarget && hasVoiceSample) {
        const voicePaired = outputs.length > 0 ? voicePrompt : [compiled, voicePrompt].filter(Boolean).join("\n\n");
        outputs.push(makeVoiceAudio(voicePaired || undefined, outputs.length > 0));
    }
    if (outputs.length > 0) return outputs;

    const fallbackText = isVideoTarget ? [compiled, voicePrompt].filter(Boolean).join("\n\n") : compiled;
    return fallbackText
        ? [{ nodeId: node.id, sourceNodeId: node.id, kind: "text", title, text: fallbackText }]
        : [];
}

function expandProductCard(node: CanvasNodeData, modality: TargetGenerationModality): ExpandedNodeInput[] {
    const card = normalizeProductCardData(node.metadata?.productCard);
    const title = card.name || node.title || "商品卡";
    const compiledPrompt = compileProductCardPrompt(card) || String(node.metadata?.content || "").trim();
    const activeImages = getAnchorCardActiveImages(node);

    // 文本与视觉模态统一按激活商品图展开（多图使用真实 nodeId + 结构化 slotId=img.id）。
    if (activeImages.length > 0) {
        return activeImages.map((img, index) => {
            const angleLabel = img.label || productImageAngleLabel(img.angle);
            return {
                nodeId: node.id,
                slotId: img.id,
                sourceNodeId: node.id,
                kind: "image",
                title: activeImages.length > 1 ? `${title} · ${angleLabel}` : title,
                fileName: `product-${node.id}-${img.id}.png`,
                mimeType: "image/png",
                previewUrl: img.previewUrl,
                previewSource: `prod:${img.id}:${img.storageKey || img.previewUrl || ""}`,
                storageKey: img.storageKey,
                ...(index === 0 && compiledPrompt ? { pairedText: compiledPrompt } : {}),
            };
        });
    }

    if (modality === "text" || compiledPrompt) {
        return compiledPrompt
            ? [{ nodeId: node.id, sourceNodeId: node.id, kind: "text", title, text: compiledPrompt }]
            : [];
    }

    return [];
}

/**
 * 按目标节点模态展开单个上游画布节点为规范输入条目（单源实现）。
 */
export function expandCanvasNodeToInputs(
    node: CanvasNodeData,
    options: {
        allNodes?: readonly CanvasNodeData[];
        connections?: readonly CanvasConnection[];
        targetNode?: CanvasNodeData;
        includeColorGrade?: boolean;
        includeMediaConversion?: boolean;
    } = {},
): ExpandedNodeInput[] {
    const modality = resolveTargetGenerationModality(options.targetNode);
    if (node.type === CanvasNodeType.Character) return expandCharacterCard(node, modality);
    if (node.type === CanvasNodeType.Product) return expandProductCard(node, modality);

    if (options.includeColorGrade && node.type === CanvasNodeType.ColorGrade) {
        const baked = readBakedColorGradeMedia(node);
        const upstream = resolveColorGradeUpstreamVisual(
            node,
            options.allNodes ?? [],
            options.connections ?? [],
        );
        if (!upstream && !baked) return [];
        const grade = normalizeColorGrade(node.metadata?.colorGrade);
        if (upstream) {
            const visualUrl = baked?.previewUrl || upstream.visual.content || upstream.visual.previewUrl || "";
            return [
                {
                    nodeId: node.id,
                    kind: "image",
                    title: node.title,
                    fileName: `colorgrade-${node.id}.png`,
                    mimeType: baked?.mimeType || upstream.visual.mimeType || "image/png",
                    previewUrl: visualUrl,
                    storageKey: baked?.storageKey || upstream.visual.storageKey,
                    ...(!isNeutralColorGrade(grade)
                        ? {
                              colorGradeSource: {
                                  upstreamStorageKey: upstream.visual.storageKey,
                                  upstreamContent: upstream.visual.content || upstream.visual.previewUrl || undefined,
                                  upstreamPreviewContent: upstream.visual.previewUrl || upstream.visual.content || undefined,
                                  grade,
                              },
                          }
                        : {}),
                },
            ];
        }
        return [
            {
                nodeId: node.id,
                kind: "image",
                title: node.title,
                fileName: `colorgrade-${node.id}.png`,
                mimeType: baked!.mimeType || "image/png",
                previewUrl: baked!.previewUrl || baked!.content || "",
                storageKey: baked!.storageKey,
            },
        ];
    }

    const isImageLike =
        isVisualImageNodeType(node.type) ||
        (Boolean(options.includeMediaConversion) && node.type === CanvasNodeType.MediaConversion);
    if (isImageLike && (node.metadata?.content || node.metadata?.storageKey)) {
        return [
            {
                nodeId: node.id,
                kind: "image",
                title: node.title,
                fileName: `image-${node.id}.png`,
                mimeType: node.metadata.mimeType || "image/png",
                previewUrl: node.metadata.content || "",
                previewSource: `${node.metadata.primaryImageId || ""}:${node.metadata.taskId || ""}:${node.metadata.storageKey || node.metadata.content || ""}`,
                storageKey: node.metadata.storageKey,
            },
        ];
    }

    if (node.type === CanvasNodeType.Video && (node.metadata?.content || node.metadata?.storageKey)) {
        return [
            {
                nodeId: node.id,
                kind: "video",
                title: node.title,
                fileName: `video-${node.id}.mp4`,
                mimeType: node.metadata.mimeType || "video/mp4",
                previewUrl: node.metadata.content || "",
                previewSource: `${node.metadata.primaryImageId || ""}:${node.metadata.taskId || ""}:${node.metadata.storageKey || node.metadata.content || ""}`,
                storageKey: node.metadata.storageKey,
                bytes: node.metadata.bytes,
                width: node.metadata.naturalWidth,
                height: node.metadata.naturalHeight,
                durationMs: node.metadata.durationMs,
            },
        ];
    }

    if (node.type === CanvasNodeType.Audio && (node.metadata?.content || node.metadata?.storageKey)) {
        return [
            {
                nodeId: node.id,
                kind: "audio",
                title: node.title,
                fileName: `audio-${node.id}.mp3`,
                mimeType: node.metadata.mimeType || "audio/mpeg",
                previewUrl: node.metadata.content || "",
                previewSource: `${node.metadata.primaryImageId || ""}:${node.metadata.taskId || ""}:${node.metadata.storageKey || node.metadata.content || ""}`,
                storageKey: node.metadata.storageKey,
                durationMs: node.metadata.durationMs,
            },
        ];
    }

    const text = readCanonicalNodePrompt(node);
    if (node.type === CanvasNodeType.Text && text) {
        return [
            {
                nodeId: node.id,
                kind: "text",
                title: node.title,
                text,
            },
        ];
    }
    if (options.includeColorGrade && text) {
        // 兼容普通非媒体节点作为文本输入（例如 Config / Note）
        return [
            {
                nodeId: node.id,
                kind: "text",
                title: node.title,
                text,
            },
        ];
    }

    return [];
}
