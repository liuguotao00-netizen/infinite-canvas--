import { getProxyUrl, imageToDataUrl, loadCorsSafeImageElement, uploadImage } from "@/shared/media/image-storage";
import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import type { ChatCompletionMessage } from "@/shared/api/image";
import { imageReferenceLabel } from "@/shared/lib/image-reference-prompt";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import { CanvasNodeType, type CanvasColorGrade, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { colorGradeCssFilter, isNeutralColorGrade, normalizeColorGrade } from "../../media/domain/color-grade";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";
import { canvasNodePrompt, getGenerationResourceNodes, getMentionResourceNodes } from "../utils/canvas-resource-references";
import { canvasVideoFrameIssue, canvasVideoReferenceMode, videoMediaMentionIssue } from "../utils/canvas-video-reference-mode";
import { readNodeGenerationSpec } from "../../lib/generation-contract";
import { effectiveInputCandidateFromNode, resolveGenerationInputs, type EffectiveInputCandidate, type ResolvedGenerationInputs } from "../../generation/domain/effective-inputs";

export type NodeGenerationContext = {
    prompt: string;
    referenceImages: ReferenceImage[];
    firstFrame: ReferenceImage | null;
    lastFrame: ReferenceImage | null;
    mask: ReferenceImage | null;
    referenceVideos: ReferenceVideo[];
    referenceAudios: ReferenceAudio[];
    textCount: number;
    imageCount: number;
    videoCount: number;
    audioCount: number;
};

export type NodeGenerationInput = {
    nodeId: string;
    type: "text" | "image" | "video" | "audio";
    title: string;
    text?: string;
    image?: ReferenceImage;
    video?: ReferenceVideo;
    audio?: ReferenceAudio;
};

const GENERATION_MENTION_PATTERN = /@\[node:([^\]]+)\]|@(图片|视频|音频|文本)([1-9]\d*)/g;

export function buildNodeGenerationContext(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[], prompt: string): NodeGenerationContext {
    const connectedInputs = buildNodeGenerationInputs(nodeId, nodes, connections);
    const mentionInputs = buildNodeMentionGenerationInputs(nodeId, nodes, connections);
    const sourceNode = nodes.find((node) => node.id === nodeId);
    const useConnectedImages = sourceNode?.type === CanvasNodeType.Config && (sourceNode.metadata?.generationMode ?? "image") === "image";
    const videoOptionsNode = useConnectedImages ? undefined : sourceNode;
    assertResolvableGenerationMentions(prompt, mentionInputs);
    const sourceSpec = sourceNode ? readNodeGenerationSpec(sourceNode) : undefined;
    if (sourceSpec?.referenceBindings?.length) {
        // 已确认的生成合同绑定优先于提示词/连线推断；绑定源缺失或角色冲突直接拒绝。
        const { resolved } = resolveContextInputs(mentionInputs, nodes, videoOptionsNode, "", sourceSpec);
        const inputByNodeId = new Map(mentionInputs.map((input) => [input.nodeId, input]));
        const textBlocks = resolved.references
            .filter((reference) => reference.role === "source-text" && reference.kind === "text")
            .map((reference, index) => {
                const input = reference.nodeId ? inputByNodeId.get(reference.nodeId) : undefined;
                return input?.text ? `【文本${index + 1}】\n${input.text}` : "";
            })
            .filter(Boolean);
        const nextPrompt = textBlocks.length ? `${prompt.trim()}\n\n${textBlocks.join("\n\n")}` : prompt;
        return contextFromResolved(nextPrompt, resolved, mentionInputs, videoOptionsNode);
    }
    const hasExplicitResourceMention = hasResolvableGenerationMention(prompt, mentionInputs);
    if (hasExplicitResourceMention || (sourceNode?.type === CanvasNodeType.Config && Boolean(sourceNode.metadata?.composerContent?.trim()))) {
        return buildComposerGenerationContext(mentionInputs, nodes, prompt, videoOptionsNode, useConnectedImages);
    }

    const upstreamText = sourceNode?.metadata?.excludeUpstreamText ? "" : connectedInputs
        .map((input) => input.text)
        .filter(Boolean)
        .join("\n\n");
    const nextPrompt = upstreamText ? `${prompt}\n\n${upstreamText}` : prompt;
    const { resolved } = resolveContextInputs(connectedInputs, nodes, videoOptionsNode, "");
    return contextFromResolved(nextPrompt, resolved, connectedInputs, videoOptionsNode);
}

function buildEffectiveCandidates(inputs: NodeGenerationInput[], nodes: CanvasNodeData[], firstFrameNodeId?: string, lastFrameNodeId?: string): EffectiveInputCandidate[] {
    const candidates: EffectiveInputCandidate[] = [];
    inputs.forEach((input, index) => {
        const node = nodes.find((candidate) => candidate.id === input.nodeId);
        let base = node ? effectiveInputCandidateFromNode(node) : undefined;
        // 无损调色节点自身不持久化 content，当上游解析出有效视觉图时补齐候选投影。
        if (!base && node?.type === CanvasNodeType.ColorGrade && input.image) {
            base = {
                nodeId: node.id,
                kind: "image",
                title: node.title,
                storageKey: input.image.storageKey,
                url: input.image.url || input.image.dataUrl,
                dataUrl: input.image.dataUrl,
            };
        }
        if (!base) return;
        const roles = input.type === "image"
            ? [input.nodeId === firstFrameNodeId ? "first-frame" : null, input.nodeId === lastFrameNodeId ? "last-frame" : null].filter((role): role is "first-frame" | "last-frame" => Boolean(role))
            : [];
        if (roles.length) {
            for (const role of roles) candidates.push({ ...base, role, order: index });
            return;
        }
        candidates.push({ ...base, order: index });
    });
    return candidates;
}

function resolveContextInputs(
    inputs: NodeGenerationInput[],
    nodes: CanvasNodeData[],
    videoOptionsNode: CanvasNodeData | undefined,
    prompt: string,
    spec?: NonNullable<ReturnType<typeof readNodeGenerationSpec>>,
) {
    const firstFrameNodeId = videoOptionsNode?.metadata?.firstFrameNodeId;
    const lastFrameNodeId = videoOptionsNode?.metadata?.lastFrameNodeId;
    const candidates = buildEffectiveCandidates(inputs, nodes, firstFrameNodeId, lastFrameNodeId);
    const videoMode = videoOptionsNode?.type === CanvasNodeType.Video
        ? canvasVideoReferenceMode(videoOptionsNode, inputs.some((input) => input.type !== "text") || Boolean(firstFrameNodeId || lastFrameNodeId))
        : undefined;
    const resolved = resolveGenerationInputs({
        prompt,
        candidates,
        ...(spec ? { spec } : {}),
        firstFrameNodeId,
        lastFrameNodeId,
        ...(videoMode === "text" || videoMode === "frames" ? { videoReferenceMode: videoMode } : {}),
    });
    const blocking = resolved.issues.filter((issue) => issue.code !== "input-not-allowed");
    if (blocking.length) throw new Error(blocking.map((issue) => issue.message).join("；"));
    if (videoMode === "frames") {
        const frameIds = [resolved.firstFrame?.nodeId, resolved.lastFrame?.nodeId].filter((id): id is string => Boolean(id));
        const issue = canvasVideoFrameIssue(videoOptionsNode?.metadata, frameIds);
        if (issue) throw new Error(issue);
    }
    return { resolved, candidates };
}

function contextFromResolved(
    prompt: string,
    resolved: ResolvedGenerationInputs,
    inputs: NodeGenerationInput[],
    videoOptionsNode: CanvasNodeData | undefined,
): NodeGenerationContext {
    const inputByNodeId = new Map(inputs.map((input) => [input.nodeId, input]));
    const imageFor = (nodeId?: string) => (nodeId ? inputByNodeId.get(nodeId)?.image || null : null);
    const imageForRef = (reference: { nodeId?: string } | undefined) => imageFor(reference?.nodeId);
    const referenceImages: ReferenceImage[] = [];
    const referenceVideos: ReferenceVideo[] = [];
    const referenceAudios: ReferenceAudio[] = [];
    for (const reference of resolved.references) {
        if (reference.role !== "reference") continue;
        const input = reference.nodeId ? inputByNodeId.get(reference.nodeId) : undefined;
        if (!input) continue;
        if (reference.kind === "image" && input.image) referenceImages.push(input.image);
        else if (reference.kind === "video" && input.video) referenceVideos.push(input.video);
        else if (reference.kind === "audio" && input.audio) referenceAudios.push(input.audio);
    }
    const maskReference = resolved.references.find((reference) => reference.role === "mask" && reference.kind === "image");
    const maskImage = imageForRef(maskReference);
    const firstFrame = imageForRef(resolved.firstFrame);
    const lastFrame = imageForRef(resolved.lastFrame);
    const mask = maskImage ? { ...maskImage, role: "mask" as const } : null;
    const baseContext = {
        prompt,
        referenceImages,
        firstFrame,
        lastFrame,
        mask,
        referenceVideos,
        referenceAudios,
        textCount: resolved.counts.text,
        imageCount: resolved.counts.image,
        videoCount: resolved.counts.video,
        audioCount: resolved.counts.audio,
    };
    return baseContext;
}

function buildComposerGenerationContext(inputs: NodeGenerationInput[], nodes: CanvasNodeData[], prompt: string, videoOptionsNode: CanvasNodeData | undefined, useConnectedImages: boolean): NodeGenerationContext {
    const connectedImages = useConnectedImages ? inputs.flatMap(({ image }) => image ? [image] : []) : [];
    const normalizedPrompt = normalizeGenerationNodeMentionTokens(prompt, inputs);
    const slotInputByToken = new Map(generationSlotEntries(inputs).map(({ token, input }) => [token, input]));
    const nodeInputById = new Map(inputs.map((input) => [input.nodeId, input]));
    const mentions = [...normalizedPrompt.matchAll(GENERATION_MENTION_PATTERN)].flatMap((match) => {
        if (match[2] && !hasMentionBoundary(normalizedPrompt, (match.index || 0) + match[0].length)) return [];
        return [{ match, input: resolveGenerationMention(normalizedPrompt, match, slotInputByToken, nodeInputById) }];
    });
    const selectedIds = new Set(connectedImages.map((image) => image.id));
    const frameReferences = readFrameReferences(videoOptionsNode, inputs);
    const videoRefMode = videoOptionsNode?.type === CanvasNodeType.Video ? canvasVideoReferenceMode(videoOptionsNode, false) : undefined;
    const frameOnlyIds = [frameReferences.firstFrame?.id, frameReferences.lastFrame?.id].filter((id): id is string => Boolean(id));
    for (const { input } of mentions) {
        if (!input) continue;
        if (videoRefMode === "text" && input.type !== "text") throw new Error(videoMediaMentionIssue("text"));
        if (videoRefMode === "frames" && input.type !== "text" && !frameOnlyIds.includes(input.nodeId)) throw new Error(videoMediaMentionIssue("frames"));
        selectedIds.add(input.nodeId);
    }
    const selected = inputs.filter((input) => selectedIds.has(input.nodeId));
    const counts = { image: 0, video: 0, audio: 0, text: 0 };
    const labelByNodeId = new Map<string, string>();
    const textBlocks: string[] = [];
    const selectedInputs: NodeGenerationInput[] = [];
    for (const input of selected) {
        if (input.nodeId === frameReferences.firstFrame?.id || input.nodeId === frameReferences.lastFrame?.id) {
            labelByNodeId.set(input.nodeId, input.nodeId === frameReferences.firstFrame?.id ? "首帧" : "尾帧");
            continue;
        }
        const label = generationLabel(input.type, counts[input.type]++);
        labelByNodeId.set(input.nodeId, label);
        if (input.type === "text") textBlocks.push(`【${label}】\n${input.text || ""}`);
        else selectedInputs.push(input);
    }

    let lastIndex = 0;
    let nextPrompt = "";
    for (const { match, input } of mentions) {
        const index = match.index!;
        nextPrompt += normalizedPrompt.slice(lastIndex, index);
        const label = input ? labelByNodeId.get(input.nodeId) : undefined;
        nextPrompt += label ? (input?.type === "text" ? `【${label}】` : `@${label}`) : match[0];
        lastIndex = index + match[0].length;
    }
    nextPrompt += normalizedPrompt.slice(lastIndex);
    if (textBlocks.length) nextPrompt = `${nextPrompt.trim()}\n\n${textBlocks.join("\n\n")}`;
    const selectedNodeIds = new Set(selectedInputs.map((input) => input.nodeId));
    const frameInputs = inputs.filter((input) => input.type === "image" && (input.nodeId === frameReferences.firstFrame?.id || input.nodeId === frameReferences.lastFrame?.id));
    const resolverInputs = [...selectedInputs, ...frameInputs.filter((input) => !selectedNodeIds.has(input.nodeId))];
    const { resolved } = resolveContextInputs(resolverInputs, nodes, videoOptionsNode, "");
    return contextFromResolved(nextPrompt, resolved, resolverInputs, videoOptionsNode);
}

function normalizeGenerationNodeMentionTokens(prompt: string, inputs: NodeGenerationInput[]) {
    const labelByNodeId = new Map(generationSlotEntries(inputs).map(({ input, label }) => [input.nodeId, label]));
    return prompt.replace(/@\[node:([^\]]+)\]/g, (token, nodeId: string) => {
        const label = labelByNodeId.get(nodeId);
        return label ? `@${label}` : token;
    });
}

function hasResolvableGenerationMention(prompt: string, inputs: NodeGenerationInput[]) {
    return inspectGenerationMentions(prompt, inputs).hasResolved;
}

function assertResolvableGenerationMentions(prompt: string, inputs: NodeGenerationInput[]) {
    const { unresolved } = inspectGenerationMentions(prompt, inputs);
    if (unresolved.length) throw new Error(`提示词中的 ${unresolved.join("、")} 没有对应的画布资源，请重新选择引用后再生成`);
}

function inspectGenerationMentions(prompt: string, inputs: NodeGenerationInput[]) {
    const normalizedPrompt = normalizeGenerationNodeMentionTokens(prompt, inputs);
    const slotInputByToken = new Map(generationSlotEntries(inputs).map(({ token, input }) => [token, input]));
    const nodeInputById = new Map(inputs.map((input) => [input.nodeId, input]));
    const unresolved = new Set<string>();
    let hasResolved = false;
    for (const match of normalizedPrompt.matchAll(GENERATION_MENTION_PATTERN)) {
        if (match[2] && !hasMentionBoundary(normalizedPrompt, (match.index || 0) + match[0].length)) continue;
        if (resolveGenerationMention(normalizedPrompt, match, slotInputByToken, nodeInputById)) hasResolved = true;
        else unresolved.add(match[0]);
    }
    return { hasResolved, unresolved: [...unresolved] };
}

function generationSlotEntries(inputs: NodeGenerationInput[]) {
    const counts = { image: 0, video: 0, audio: 0, text: 0 };
    return inputs.map((input) => {
        const label = generationLabel(input.type, counts[input.type]++);
        return { input, label, token: `@${label}` };
    });
}

function resolveGenerationMention(prompt: string, match: RegExpMatchArray, slotInputByToken: Map<string, NodeGenerationInput>, nodeInputById: Map<string, NodeGenerationInput>) {
    if (match[2]) {
        const end = (match.index || 0) + match[0].length;
        return hasMentionBoundary(prompt, end) ? slotInputByToken.get(match[0]) : undefined;
    }
    if (match[1]) return nodeInputById.get(match[1]);
    return undefined;
}

function hasMentionBoundary(value: string, index: number) {
    const char = value[index];
    return !char || !/[0-9]/.test(char);
}

export function buildNodeGenerationInputs(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]): NodeGenerationInput[] {
    return buildGenerationInputs(getGenerationResourceNodes(nodeId, nodes, connections), nodes, connections);
}

function buildNodeMentionGenerationInputs(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]): NodeGenerationInput[] {
    return buildGenerationInputs(getMentionResourceNodes(nodeId, nodes, connections), nodes, connections);
}

function buildGenerationInputs(
    resourceNodes: CanvasNodeData[],
    allNodes: CanvasNodeData[],
    connections: CanvasConnection[],
): NodeGenerationInput[] {
    return resourceNodes.flatMap((node): NodeGenerationInput[] => {
        const image = readReferenceImage(node, allNodes, connections);
        if (image) return [{ nodeId: node.id, type: "image" as const, title: node.title, image }];
        const video = readReferenceVideo(node);
        if (video) return [{ nodeId: node.id, type: "video" as const, title: node.title, video }];
        const audio = readReferenceAudio(node);
        if (audio) return [{ nodeId: node.id, type: "audio" as const, title: node.title, audio }];
        const text = readNodeTextInput(node);
        if (text) return [{ nodeId: node.id, type: "text" as const, title: node.title, text }];
        return [];
    });
}

/**
 * 构建文本对话消息：这里只负责正文与视频说明文本，媒体分片统一由图像请求层按有效输入组装一次，
 * 避免同一张图片既出现在消息里又被参考列表追加；视频说明文本与真实视频媒体分片保持分离。
 */
export function buildNodeChatMessages(context: NodeGenerationContext): ChatCompletionMessage[] {
    const videoNotes = context.referenceVideos
        .map((video) => {
            const label = video.url && !video.url.startsWith("data:") ? video.url : video.name || video.storageKey || "";
            return label ? `[参考视频] ${label}`.trim() : "";
        })
        .filter(Boolean);
    if (!videoNotes.length) {
        return [{ role: "user", content: context.prompt }];
    }
    return [
        {
            role: "user",
            content: [{ type: "text" as const, text: context.prompt }, ...videoNotes.map((text) => ({ type: "text" as const, text }))],
        },
    ];
}

type ColorGradeBakeMeta = { sourceUrl: string; grade: CanvasColorGrade };
const pendingColorGradeBakes = new WeakMap<ReferenceImage, ColorGradeBakeMeta>();
const bakedColorGradeCache = new Map<string, { url: string; storageKey: string; type: string }>();

async function bakeColorGradeReference(image: ReferenceImage, meta: ColorGradeBakeMeta): Promise<ReferenceImage> {
    const key = `${meta.sourceUrl}|${meta.grade.brightness}|${meta.grade.contrast}|${meta.grade.saturate}|${meta.grade.hueRotate}`;
    const cached = bakedColorGradeCache.get(key);
    if (cached) {
        return { ...image, dataUrl: "", url: cached.url, storageKey: cached.storageKey, type: cached.type };
    }
    const safeUrl =
        meta.sourceUrl.startsWith("/") || meta.sourceUrl.startsWith("data:") || meta.sourceUrl.startsWith("blob:")
            ? meta.sourceUrl
            : getProxyUrl(meta.sourceUrl);
    const controller = new AbortController();
    const loaded = await loadCorsSafeImageElement(safeUrl, controller.signal);
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, loaded.naturalWidth || loaded.width);
    canvas.height = Math.max(1, loaded.naturalHeight || loaded.height);
    const ctx = canvas.getContext("2d");
    if (!ctx || !("filter" in ctx)) {
        throw new Error("当前浏览器不支持导出调色参考图，请换用新版 Chrome / Edge");
    }
    ctx.filter = colorGradeCssFilter(meta.grade);
    ctx.drawImage(loaded, 0, 0, canvas.width, canvas.height);
    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/png"));
    canvas.width = 0;
    canvas.height = 0;
    if (!blob) throw new Error("调色参考图烘焙失败");
    const uploaded = await uploadImage(new File([blob], `colorgrade-${image.id}.png`, { type: "image/png" }));
    const result = { url: uploaded.url, storageKey: uploaded.storageKey, type: uploaded.mimeType || "image/png" };
    bakedColorGradeCache.set(key, result);
    return { ...image, dataUrl: "", url: result.url, storageKey: result.storageKey, type: result.type };
}

export async function hydrateNodeGenerationContext(context: NodeGenerationContext) {
    const hydrateImage = async (image: ReferenceImage) => {
        const bakeMeta = pendingColorGradeBakes.get(image);
        if (bakeMeta) {
            return bakeColorGradeReference(image, bakeMeta);
        }
        const url = image.url || (/^https?:\/\//i.test(image.dataUrl) ? image.dataUrl : undefined);
        return url ? { ...image, url } : { ...image, dataUrl: await imageToDataUrl(image) };
    };
    return {
        ...context,
        referenceImages: await Promise.all(context.referenceImages.map(hydrateImage)),
        firstFrame: context.firstFrame ? await hydrateImage(context.firstFrame) : null,
        lastFrame: context.lastFrame ? await hydrateImage(context.lastFrame) : null,
    };
}

function readNodeTextInput(node: CanvasNodeData) {
    return canvasNodePrompt(node);
}

function generationLabel(type: NodeGenerationInput["type"], index: number) {
    if (type === "image") return imageReferenceLabel(index);
    if (type === "video") return `视频${index + 1}`;
    if (type === "audio") return `音频${index + 1}`;
    return `文本${index + 1}`;
}

function resolveColorGradeUpstreamVisual(
    node: CanvasNodeData,
    allNodes: CanvasNodeData[],
    connections: CanvasConnection[],
): CanvasNodeData | null {
    const incomingIds = connections.filter((edge) => edge.toNodeId === node.id).map((edge) => edge.fromNodeId);
    const byId = new Map(allNodes.map((item) => [item.id, item]));
    for (const sourceId of incomingIds) {
        const candidate = byId.get(sourceId);
        if (!candidate) continue;
        if (
            (isCanvasImageNodeType(candidate.type) || candidate.type === CanvasNodeType.MediaConversion) &&
            (candidate.metadata?.content || candidate.metadata?.storageKey)
        ) {
            return candidate;
        }
    }
    return null;
}

function readReferenceImage(
    node: CanvasNodeData,
    allNodes: CanvasNodeData[],
    connections: CanvasConnection[],
): ReferenceImage | null {
    if (node.type === CanvasNodeType.ColorGrade) {
        const upstream = resolveColorGradeUpstreamVisual(node, allNodes, connections);
        if (!upstream) return null;
        const grade = normalizeColorGrade(node.metadata?.colorGrade);
        const ref: ReferenceImage = {
            id: node.id,
            name: `colorgrade-${node.id}.png`,
            type: upstream.metadata?.mimeType || "image/png",
            dataUrl: upstream.metadata?.content || "",
            storageKey: upstream.metadata?.storageKey,
        };
        if (!isNeutralColorGrade(grade)) {
            const resId = resourceIdFromStorageKey(upstream.metadata?.storageKey);
            const sourceUrl = resId
                ? resourceFileUrl(resId, undefined, { proxy: true })
                : upstream.metadata?.content || upstream.metadata?.previewContent || "";
            if (sourceUrl) {
                pendingColorGradeBakes.set(ref, { sourceUrl, grade });
            }
        }
        return ref;
    }
    if (
        !(isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.MediaConversion) ||
        !(node.metadata?.content || node.metadata?.storageKey)
    ) {
        return null;
    }
    return {
        id: node.id,
        name: `image-${node.id}.png`,
        type: node.metadata.mimeType || "image/png",
        dataUrl: node.metadata.content || "",
        storageKey: node.metadata.storageKey,
    };
}

function readFrameReferences(node: CanvasNodeData | undefined, inputs: NodeGenerationInput[]) {
    const imageByNodeId = new Map(inputs.filter((input) => input.image).map((input) => [input.nodeId, input.image as ReferenceImage]));
    const startId = node?.metadata?.firstFrameNodeId;
    const endId = node?.metadata?.lastFrameNodeId;
    return {
        firstFrame: startId ? imageByNodeId.get(startId) || null : null,
        lastFrame: endId ? imageByNodeId.get(endId) || null : null,
    };
}

function readReferenceVideo(node: CanvasNodeData): ReferenceVideo | null {
    if (node.type !== CanvasNodeType.Video || !(node.metadata?.content || node.metadata?.storageKey)) return null;
    return {
        id: node.id,
        name: `video-${node.id}.mp4`,
        type: node.metadata.mimeType || "video/mp4",
        url: node.metadata.content || "",
        storageKey: node.metadata.storageKey,
        bytes: node.metadata.bytes,
        width: node.metadata.naturalWidth,
        height: node.metadata.naturalHeight,
        durationMs: node.metadata.durationMs,
    };
}

function readReferenceAudio(node: CanvasNodeData): ReferenceAudio | null {
    if (node.type !== CanvasNodeType.Audio || !(node.metadata?.content || node.metadata?.storageKey)) return null;
    return {
        id: node.id,
        name: `audio-${node.id}.mp3`,
        type: node.metadata.mimeType || "audio/mpeg",
        url: node.metadata.content || "",
        storageKey: node.metadata.storageKey,
        durationMs: node.metadata.durationMs,
    };
}
