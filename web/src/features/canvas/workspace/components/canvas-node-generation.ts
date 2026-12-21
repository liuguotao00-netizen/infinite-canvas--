import { imageToDataUrl } from "@/shared/media/image-storage";
import type { ChatCompletionMessage } from "@/shared/api/image";
import { imageReferenceLabel } from "@/shared/lib/image-reference-prompt";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";
import { canvasNodePrompt, getGenerationResourceNodes, getMentionResourceNodes } from "../utils/canvas-resource-references";
import { canvasVideoFrameIssue, canvasVideoReferenceMode, videoMediaMentionIssue } from "../utils/canvas-video-reference-mode";

export type NodeGenerationContext = {
    prompt: string;
    referenceImages: ReferenceImage[];
    firstFrame: ReferenceImage | null;
    lastFrame: ReferenceImage | null;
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
    const hasExplicitResourceMention = hasResolvableGenerationMention(prompt, mentionInputs);
    if (hasExplicitResourceMention || (sourceNode?.type === CanvasNodeType.Config && Boolean(sourceNode.metadata?.composerContent?.trim()))) {
        return buildComposerGenerationContext(mentionInputs, prompt, videoOptionsNode, useConnectedImages);
    }

    const upstreamText = sourceNode?.metadata?.excludeUpstreamText? "": connectedInputs
            .map((input) => input.text)
            .filter(Boolean)
            .join("\n\n");
    const referenceImages = connectedInputs.map((input) => input.image).filter((image): image is ReferenceImage => Boolean(image));
    const referenceVideos = connectedInputs.map((input) => input.video).filter((video): video is ReferenceVideo => Boolean(video));
    const referenceAudios = connectedInputs.map((input) => input.audio).filter((audio): audio is ReferenceAudio => Boolean(audio));
    const frameReferences = readFrameReferences(videoOptionsNode, connectedInputs);
    const frameNodeIds = new Set([frameReferences.firstFrame?.id, frameReferences.lastFrame?.id].filter((id): id is string => Boolean(id)));
    const effectiveReferenceImages = referenceImages.filter((image) => !frameNodeIds.has(image.id));

    return applyVideoReferenceModeFilter(sourceNode, {
        prompt: upstreamText ? `${prompt}\n\n${upstreamText}` : prompt,
        referenceImages: effectiveReferenceImages,
        firstFrame: frameReferences.firstFrame,
        lastFrame: frameReferences.lastFrame,
        referenceVideos,
        referenceAudios,
        textCount: connectedInputs.filter((input) => input.type === "text").length,
        imageCount: referenceImages.length,
        videoCount: referenceVideos.length,
        audioCount: referenceAudios.length,
    });
}

function buildComposerGenerationContext(inputs: NodeGenerationInput[], prompt: string, videoOptionsNode: CanvasNodeData | undefined, useConnectedImages: boolean): NodeGenerationContext {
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
    const referenceImages = useConnectedImages ? connectedImages : selectedInputs.map((input) => input.image).filter((image): image is ReferenceImage => Boolean(image));
    const referenceVideos = selectedInputs.map((input) => input.video).filter((video): video is ReferenceVideo => Boolean(video));
    const referenceAudios = selectedInputs.map((input) => input.audio).filter((audio): audio is ReferenceAudio => Boolean(audio));
    const frameNodeIds = new Set([frameReferences.firstFrame?.id, frameReferences.lastFrame?.id].filter((id): id is string => Boolean(id)));
    const effectiveReferenceImages = referenceImages.filter((image) => !frameNodeIds.has(image.id));

    if (!mentions.length && !useConnectedImages) {
        return applyVideoReferenceModeFilter(videoOptionsNode, {
            prompt,
            referenceImages: [],
            firstFrame: frameReferences.firstFrame,
            lastFrame: frameReferences.lastFrame,
            referenceVideos: [],
            referenceAudios: [],
            textCount: 0,
            imageCount: 0,
            videoCount: 0,
            audioCount: 0,
        });
    }

    return applyVideoReferenceModeFilter(videoOptionsNode, {
        prompt: nextPrompt,
        referenceImages: effectiveReferenceImages,
        firstFrame: frameReferences.firstFrame,
        lastFrame: frameReferences.lastFrame,
        referenceVideos,
        referenceAudios,
        textCount: counts.text,
        imageCount: referenceImages.length,
        videoCount: referenceVideos.length,
        audioCount: referenceAudios.length,
    });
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
    return buildGenerationInputs(getGenerationResourceNodes(nodeId, nodes, connections));
}

function buildNodeMentionGenerationInputs(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]): NodeGenerationInput[] {
    return buildGenerationInputs(getMentionResourceNodes(nodeId, nodes, connections));
}

function buildGenerationInputs(resourceNodes: CanvasNodeData[]): NodeGenerationInput[] {
    return resourceNodes.flatMap((node): NodeGenerationInput[] => {
        const image = readReferenceImage(node);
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

export function buildNodeChatMessages(context: NodeGenerationContext): ChatCompletionMessage[] {
    const mediaParts = [
        ...context.referenceImages.map((image) => ({ type: "image_url" as const, image_url: { url: image.dataUrl || image.url || "" } })),
        ...context.referenceVideos.map((video) => ({ type: "text" as const, text: `[参考视频] ${video.url || video.name || ""}`.trim() })),
    ].filter((part) => (part.type === "image_url" ? Boolean(part.image_url.url) : Boolean(part.text)));
    if (!mediaParts.length) {
        return [{ role: "user", content: context.prompt }];
    }

    return [
        {
            role: "user",
            content: [{ type: "text" as const, text: context.prompt }, ...mediaParts],
        },
    ];
}

export async function hydrateNodeGenerationContext(context: NodeGenerationContext) {
    const hydrateImage = async (image: ReferenceImage) => {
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

function readReferenceImage(node: CanvasNodeData): ReferenceImage | null {
    if (!isCanvasImageNodeType(node.type) || !node.metadata?.content) return null;
    return {
        id: node.id,
        name: `image-${node.id}.png`,
        type: node.metadata.mimeType || "image/png",
        dataUrl: node.metadata.content,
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

function applyVideoReferenceModeFilter(node: CanvasNodeData | undefined, context: NodeGenerationContext): NodeGenerationContext {
    if (node?.type !== CanvasNodeType.Video) return context;
    const hasMedia = context.imageCount + context.videoCount + context.audioCount > 0 || Boolean(context.firstFrame || context.lastFrame);
    const mode = canvasVideoReferenceMode(node, hasMedia);
    if (mode === "frames") {
        const imageIds = [context.firstFrame?.id, context.lastFrame?.id].filter((id): id is string => Boolean(id));
        const issue = canvasVideoFrameIssue(node.metadata, imageIds);
        if (issue) throw new Error(issue);
    }
    if (!mode || mode === "all") return context;
    if (mode === "text") {
        return {
            ...context,
            referenceImages: [],
            firstFrame: null,
            lastFrame: null,
            referenceVideos: [],
            referenceAudios: [],
            imageCount: 0,
            videoCount: 0,
            audioCount: 0,
        };
    }
    return {
        ...context,
        referenceImages: [],
        referenceVideos: [],
        referenceAudios: [],
        videoCount: 0,
        audioCount: 0,
        imageCount: (context.firstFrame ? 1 : 0) + (context.lastFrame ? 1 : 0),
    };
}

function readReferenceVideo(node: CanvasNodeData): ReferenceVideo | null {
    if (node.type !== CanvasNodeType.Video || !node.metadata?.content) return null;
    return {
        id: node.id,
        name: `video-${node.id}.mp4`,
        type: node.metadata.mimeType || "video/mp4",
        url: node.metadata.content,
        storageKey: node.metadata.storageKey,
        bytes: node.metadata.bytes,
        width: node.metadata.naturalWidth,
        height: node.metadata.naturalHeight,
        durationMs: node.metadata.durationMs,
    };
}

function readReferenceAudio(node: CanvasNodeData): ReferenceAudio | null {
    if (node.type !== CanvasNodeType.Audio || !node.metadata?.content) return null;
    return {
        id: node.id,
        name: `audio-${node.id}.mp3`,
        type: node.metadata.mimeType || "audio/mpeg",
        url: node.metadata.content,
        storageKey: node.metadata.storageKey,
        durationMs: node.metadata.durationMs,
    };
}
