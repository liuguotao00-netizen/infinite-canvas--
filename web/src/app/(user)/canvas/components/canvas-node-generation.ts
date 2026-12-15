import type { ChatCompletionMessage } from "@/services/api/image";
import { imageReferenceLabel } from "@/lib/image-reference-prompt";
import type { ReferenceImage } from "@/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/types/media";
import type { VideoElementItem, VideoElementReference, VideoMultiPromptItem } from "@/stores/use-config-store";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "../types";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";
import { getGenerationResourceNodes } from "../utils/canvas-resource-references";
import { canvasVideoFrameIssue, canvasVideoReferenceMode, videoMediaMentionIssue } from "../utils/canvas-video-reference-mode";

export type NodeGenerationContext = {
    prompt: string;
    referenceImages: ReferenceImage[];
    firstFrame: ReferenceImage | null;
    lastFrame: ReferenceImage | null;
    referenceVideos: ReferenceVideo[];
    referenceAudios: ReferenceAudio[];
    videoMultiPrompt: VideoMultiPromptItem[];
    videoElementList: VideoElementItem[];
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

export function buildNodeGenerationContext(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[], prompt: string): NodeGenerationContext {
    const inputs = buildNodeGenerationInputs(nodeId, nodes, connections);
    const sourceNode = nodes.find((node) => node.id === nodeId);
    const useConnectedImages = sourceNode?.type === CanvasNodeType.Config && (sourceNode.metadata?.generationMode ?? "image") === "image";
    const videoOptionsNode = useConnectedImages ? undefined : sourceNode;
    if (sourceNode?.type === CanvasNodeType.Config && Boolean(sourceNode.metadata?.composerContent?.trim())) {
        const useReferenceOrder = connections.some((connection) => connection.toNodeId === nodeId && connection.referenceOrder !== undefined);
        return buildComposerGenerationContext(inputs, prompt, videoOptionsNode, useConnectedImages, useReferenceOrder);
    }

    const advanced = buildCanvasVideoAdvancedContext(videoOptionsNode, inputs);
    const upstreamText = sourceNode?.metadata?.excludeUpstreamText? "": inputs
            .filter((input) => !advanced.textNodeIds.has(input.nodeId))
            .map((input) => input.text)
            .filter(Boolean)
            .join("\n\n");
    const referenceImages = inputs.filter((input) => !advanced.referenceNodeIds.has(input.nodeId)).map((input) => input.image).filter((image): image is ReferenceImage => Boolean(image));
    const referenceVideos = inputs.filter((input) => !advanced.referenceNodeIds.has(input.nodeId)).map((input) => input.video).filter((video): video is ReferenceVideo => Boolean(video));
    const referenceAudios = inputs.filter((input) => !advanced.referenceNodeIds.has(input.nodeId)).map((input) => input.audio).filter((audio): audio is ReferenceAudio => Boolean(audio));
    const frameReferences = readFrameReferences(videoOptionsNode, inputs);
    const frameNodeIds = new Set([frameReferences.firstFrame?.id, frameReferences.lastFrame?.id].filter((id): id is string => Boolean(id)));
    const effectiveReferenceImages = referenceImages.filter((image) => !frameNodeIds.has(image.id));

    return applyVideoReferenceModeFilter(sourceNode, {
        prompt: upstreamText ? `${prompt}\n\n${upstreamText}` : prompt,
        referenceImages: [...advanced.klingImageReferences, ...effectiveReferenceImages],
        firstFrame: frameReferences.firstFrame,
        lastFrame: frameReferences.lastFrame,
        referenceVideos,
        referenceAudios,
        videoMultiPrompt: advanced.videoMultiPrompt,
        videoElementList: advanced.videoElementList,
        textCount: inputs.filter((input) => input.type === "text").length,
        imageCount: referenceImages.length,
        videoCount: referenceVideos.length,
        audioCount: referenceAudios.length,
    });
}

function buildComposerGenerationContext(inputs: NodeGenerationInput[], prompt: string, videoOptionsNode: CanvasNodeData | undefined, useConnectedImages: boolean, useReferenceOrder: boolean): NodeGenerationContext {
    const advanced = buildCanvasVideoAdvancedContext(videoOptionsNode, inputs);
    const inputByNodeId = new Map(inputs.map((input) => [input.nodeId, input]));
    const connectedImages = useConnectedImages ? inputs.flatMap(({ image }) => image ? [image] : []) : [];
    const selectedInputs: NodeGenerationInput[] = [];
    const labelByNodeId = new Map<string, string>(connectedImages.map((image, index) => [image.id, imageReferenceLabel(index)]));
    const textBlocks: string[] = [];
    const counts = { image: useReferenceOrder ? advanced.klingImageReferences.length : 0, video: 0, audio: 0, text: 0 };
    const frameReferences = readFrameReferences(videoOptionsNode, inputs);
    const referencePattern = /@\[node:([^\]]+)\]/g;
    const referencedIds = new Set(Array.from(prompt.matchAll(referencePattern), (match) => match[1]));
    const referencedInputs = useReferenceOrder
        ? inputs.filter((input) => referencedIds.has(input.nodeId))
        : Array.from(referencedIds, (id) => inputByNodeId.get(id));

    const videoRefMode = videoOptionsNode?.type === CanvasNodeType.Video ? canvasVideoReferenceMode(videoOptionsNode, false) : undefined;
    const frameOnlyIds = [frameReferences.firstFrame?.id, frameReferences.lastFrame?.id].filter((id): id is string => Boolean(id));
    for (const input of referencedInputs) {
        if (!input) continue;
        const id = input.nodeId;
        if (videoRefMode === "text" && input.type !== "text") throw new Error(videoMediaMentionIssue("text"));
        if (videoRefMode === "frames" && input.type !== "text" && !frameOnlyIds.includes(id)) throw new Error(videoMediaMentionIssue("frames"));
        if (labelByNodeId.has(id) || advanced.textNodeIds.has(id) || advanced.referenceNodeIds.has(id)) continue;
        if (useReferenceOrder && (id === frameReferences.firstFrame?.id || id === frameReferences.lastFrame?.id)) {
            labelByNodeId.set(id, id === frameReferences.firstFrame?.id ? "首帧" : "尾帧");
            continue;
        }
        const label = generationLabel(input.type, counts[input.type]++);
        labelByNodeId.set(id, label);
        if (input.type === "text") textBlocks.push(`【${label}】\n${input.text || ""}`);
        else selectedInputs.push(input);
    }

    let nextPrompt = prompt.replace(referencePattern, (_, id: string) => {
        const label = labelByNodeId.get(id) || "";
        return label && inputByNodeId.get(id)?.type === "text" ? `【${label}】` : label;
    });
    if (textBlocks.length) nextPrompt = `${nextPrompt.trim()}\n\n${textBlocks.join("\n\n")}`;
    const referenceImages = useConnectedImages ? connectedImages : selectedInputs.map((input) => input.image).filter((image): image is ReferenceImage => Boolean(image));
    const referenceVideos = selectedInputs.filter((input) => !advanced.referenceNodeIds.has(input.nodeId)).map((input) => input.video).filter((video): video is ReferenceVideo => Boolean(video));
    const referenceAudios = selectedInputs.filter((input) => !advanced.referenceNodeIds.has(input.nodeId)).map((input) => input.audio).filter((audio): audio is ReferenceAudio => Boolean(audio));
    const frameNodeIds = new Set([frameReferences.firstFrame?.id, frameReferences.lastFrame?.id].filter((id): id is string => Boolean(id)));
    const effectiveReferenceImages = referenceImages.filter((image) => !frameNodeIds.has(image.id));

    if (!referencedIds.size && !useConnectedImages) {
        return applyVideoReferenceModeFilter(videoOptionsNode, {
            prompt,
            referenceImages: advanced.klingImageReferences,
            firstFrame: frameReferences.firstFrame,
            lastFrame: frameReferences.lastFrame,
            referenceVideos: [],
            referenceAudios: [],
            videoMultiPrompt: advanced.videoMultiPrompt,
            videoElementList: advanced.videoElementList,
            textCount: 0,
            imageCount: 0,
            videoCount: 0,
            audioCount: 0,
        });
    }

    return applyVideoReferenceModeFilter(videoOptionsNode, {
        prompt: nextPrompt,
        referenceImages: [...advanced.klingImageReferences, ...effectiveReferenceImages],
        firstFrame: frameReferences.firstFrame,
        lastFrame: frameReferences.lastFrame,
        referenceVideos,
        referenceAudios,
        videoMultiPrompt: advanced.videoMultiPrompt,
        videoElementList: advanced.videoElementList,
        textCount: counts.text,
        imageCount: referenceImages.length,
        videoCount: referenceVideos.length,
        audioCount: referenceAudios.length,
    });
}

type CanvasVideoAdvancedContext = {
    textNodeIds: Set<string>;
    referenceNodeIds: Set<string>;
    klingImageReferences: ReferenceImage[];
    videoMultiPrompt: VideoMultiPromptItem[];
    videoElementList: VideoElementItem[];
};

function buildCanvasVideoAdvancedContext(sourceNode: CanvasNodeData | undefined, inputs: NodeGenerationInput[]): CanvasVideoAdvancedContext {
    const inputByNodeId = new Map(inputs.map((input) => [input.nodeId, input]));
    const textNodeIds = new Set<string>();
    const referenceNodeIds = new Set<string>();
    const klingImageReferences = (sourceNode?.metadata?.klingImageNodeIds || [])
        .map((nodeId) => {
            referenceNodeIds.add(nodeId);
            return inputByNodeId.get(nodeId)?.image || null;
        })
        .filter((image): image is ReferenceImage => Boolean(image));
    const videoMultiPrompt = (sourceNode?.metadata?.klingMultiPrompt || [])
        .map((item) => {
            const nodeId = item.textNodeId || "";
            const input = inputByNodeId.get(nodeId);
            if (!nodeId || input?.type !== "text" || !input.text) return null;
            textNodeIds.add(nodeId);
            return { prompt: input.text, duration: item.duration || "1" };
        })
        .filter((item): item is VideoMultiPromptItem => Boolean(item));
    const videoElementList = (sourceNode?.metadata?.klingElementList || [])
        .slice(0, 3)
        .map((item) => {
            const references = (item.nodeIds || [])
                .slice(0, 4)
                .map((nodeId) => {
                    referenceNodeIds.add(nodeId);
                    return inputToElementReference(inputByNodeId.get(nodeId));
                })
                .filter((reference): reference is VideoElementReference => Boolean(reference));
            return references.length ? { name: item.name || "", description: item.description || "", references } : null;
        })
        .filter((item): item is VideoElementItem => Boolean(item));
    return { textNodeIds, referenceNodeIds, klingImageReferences, videoMultiPrompt, videoElementList };
}

function inputToElementReference(input: NodeGenerationInput | undefined): VideoElementReference | null {
    if (input?.image) return { id: input.nodeId, kind: "image", name: input.image.name, type: input.image.type, dataUrl: input.image.dataUrl, storageKey: input.image.storageKey };
    if (input?.video) return { id: input.nodeId, kind: "video", name: input.video.name, type: input.video.type, url: input.video.url, storageKey: input.video.storageKey, bytes: input.video.bytes, width: input.video.width, height: input.video.height, durationMs: input.video.durationMs };
    if (input?.audio) return { id: input.nodeId, kind: "audio", name: input.audio.name, type: input.audio.type, url: input.audio.url, storageKey: input.audio.storageKey, durationMs: input.audio.durationMs };
    return null;
}

export function buildNodeGenerationInputs(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]): NodeGenerationInput[] {
    return getGenerationResourceNodes(nodeId, nodes, connections).flatMap((node): NodeGenerationInput[] => {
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
    const { imageToDataUrl } = await import("@/services/image-storage");
    return {
        ...context,
        referenceImages: await Promise.all(context.referenceImages.map(hydrateImage)),
        firstFrame: context.firstFrame ? await hydrateImage(context.firstFrame) : null,
        lastFrame: context.lastFrame ? await hydrateImage(context.lastFrame) : null,
    };
}

function readNodeTextInput(node: CanvasNodeData) {
    if (node.type === CanvasNodeType.Text) return node.metadata?.content || node.metadata?.prompt || "";
    return node.metadata?.prompt || "";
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
    const startId = node?.metadata?.videoStartFrameNodeId || node?.metadata?.firstFrameNodeId;
    const endId = node?.metadata?.videoEndFrameNodeId || node?.metadata?.lastFrameNodeId;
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
