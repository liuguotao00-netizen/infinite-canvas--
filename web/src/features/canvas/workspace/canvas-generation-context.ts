/**
 * 画布工作区生成上下文编排层（L2）：
 * - 委托 `generation/domain/node-input-expansion.ts` 完成单源多模态展开；
 * - 负责生成合同（`generationSpec`）锚点绑定展开、`@` 引用解析、消息构建与资源水合（含组合根注入的调色离屏烘焙端口）。
 */
import type { ChatCompletionMessage } from "@/shared/api/image";
import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import { imageToDataUrl } from "@/shared/media/image-storage";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import {
    effectiveInputCandidateFromNode,
    resolveGenerationInputs,
    type EffectiveInputCandidate,
    type ResolvedGenerationInputs,
} from "../generation/domain/effective-inputs";
import {
    assertResolvableGenerationMentions,
    buildPromptWithInputs,
    collectResolvedPairedTexts,
    expandSpecAnchorBindings,
    findMatchingInput,
    GENERATION_MENTION_PATTERN,
    generationLabel,
    generationSlotEntries,
    hasMentionBoundary,
    hasResolvableGenerationMention,
    inputInstanceKey,
    isAnchorCardInput,
    matchesFrameSelection,
    normalizeGenerationNodeMentionTokens,
    resolveGenerationMention,
    type NodeGenerationInput,
} from "../generation/domain/generation-mention-slots";
import {
    expandCanvasNodeToInputs,
    normalizeFrameSlotRef,
    readCanonicalNodePrompt,
    type ColorGradeBakeMeta,
    type ColorGradeBakePort,
    type ExpandedNodeInput,
} from "../generation/domain/node-input-expansion";
import { getAnchorCardActiveImages, normalizeCharacterCardData } from "../lib/canvas-anchor-cards";
import { normalizeCanvasMediaResourceKey } from "../lib/canvas-node-asset";
import { readNodeGenerationSpec, type GenerationSpecExtras } from "../lib/generation-contract";
import type { GenerationSpec, ReferenceBinding } from "../lib/generation-contract.generated";
import {
    getContextResourceNodes,
    getGenerationResourceNodes,
    getMentionResourceNodes,
} from "./utils/canvas-resource-references";
import {
    canvasVideoFrameIssue,
    canvasVideoReferenceMode,
    videoMediaMentionIssue,
} from "./utils/canvas-video-reference-mode";

export { buildPromptWithInputs, type NodeGenerationInput };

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

const pendingColorGradeBakes = new WeakMap<ReferenceImage, ColorGradeBakeMeta>();

export function buildNodeGenerationContext(
    nodeId: string,
    nodes: CanvasNodeData[],
    connections: CanvasConnection[],
    prompt: string,
): NodeGenerationContext {
    const connectedInputs = buildNodeGenerationInputs(nodeId, nodes, connections);
    const mentionInputs = buildNodeMentionGenerationInputs(nodeId, nodes, connections);
    const nodeById = new Map(nodes.map((item) => [item.id, item]));
    const sourceNode = nodeById.get(nodeId);
    const useConnectedImages =
        sourceNode?.type === CanvasNodeType.Config && (sourceNode.metadata?.generationMode ?? "image") === "image";
    const videoOptionsNode = useConnectedImages ? undefined : sourceNode;
    assertResolvableGenerationMentions(prompt, mentionInputs);
    const sourceSpec = sourceNode ? readNodeGenerationSpec(sourceNode) : undefined;
    if (sourceSpec?.referenceBindings?.length) {
        // 已确认的生成合同绑定优先于提示词/连线推断；绑定源缺失或角色冲突直接拒绝。
        // 当 textInputMode === "prompt-only" 时：严格跳过普通文本节点（role === "source-text"），但完整保留锚点卡一致性锁定词（pairedTexts）与全部激活参考图。
        const effectiveSpec = expandSpecAnchorBindings(sourceSpec, mentionInputs, nodeById, videoOptionsNode);
        const { resolved } = resolveContextInputs(mentionInputs, nodes, videoOptionsNode, "", effectiveSpec);
        const skipPlainSourceText =
            sourceSpec.textInputMode === "prompt-only" || Boolean(sourceNode?.metadata?.excludeUpstreamText);
        const textBlocks: string[] = [];
        const anchorFallbackTexts: string[] = [];
        let plainTextIndex = 0;
        for (const reference of resolved.references) {
            if (reference.role !== "source-text" || reference.kind !== "text") continue;
            const input = findMatchingInput(mentionInputs, reference);
            if (!input?.text) continue;
            if (isAnchorCardInput(input, nodeById)) {
                anchorFallbackTexts.push(input.text);
                continue;
            }
            plainTextIndex += 1;
            if (!skipPlainSourceText) {
                textBlocks.push(`【文本${plainTextIndex}】\n${input.text}`);
            }
        }
        const pairedTexts = [...anchorFallbackTexts, ...collectResolvedPairedTexts(resolved, mentionInputs)];
        const nextPrompt = buildPromptWithInputs(prompt.trim(), textBlocks, pairedTexts);
        return contextFromResolved(nextPrompt, resolved, mentionInputs, videoOptionsNode);
    }
    const hasExplicitResourceMention = hasResolvableGenerationMention(prompt, mentionInputs);
    if (
        hasExplicitResourceMention ||
        (sourceNode?.type === CanvasNodeType.Config && Boolean(sourceNode.metadata?.composerContent?.trim()))
    ) {
        return buildComposerGenerationContext(mentionInputs, nodes, prompt, videoOptionsNode, useConnectedImages);
    }

    const { resolved } = resolveContextInputs(connectedInputs, nodes, videoOptionsNode, "");
    const excludeUpstreamText = Boolean(sourceNode?.metadata?.excludeUpstreamText);
    const isPromptOnly = sourceSpec?.textInputMode === "prompt-only";
    const textBlocks =
        excludeUpstreamText || isPromptOnly
            ? []
            : connectedInputs.filter((input) => !isAnchorCardInput(input, nodeById)).map((input) => input.text);
    const anchorTextInputs = excludeUpstreamText
        ? []
        : connectedInputs
              .filter((input) => input.type === "text" && isAnchorCardInput(input, nodeById))
              .map((input) => input.text);
    const pairedTexts = excludeUpstreamText
        ? []
        : [...anchorTextInputs, ...collectResolvedPairedTexts(resolved, connectedInputs)];
    const nextPrompt = buildPromptWithInputs(prompt, textBlocks, pairedTexts);
    return contextFromResolved(nextPrompt, resolved, connectedInputs, videoOptionsNode);
}

/**
 * 为目标媒体生成节点解析或保留 `generationSpec` 的 `referenceBindings` 与 `textInputMode`：
 * 1. 原地重试或覆盖空占位/既有节点时，优先完整保留原节点已有的 `textInputMode` 与有效的 `referenceBindings`；
 * 2. 若原节点尚无 `referenceBindings`，且当前提示词不含显式 `@` 选择性引用、目标节点存在真实连线上游资源，
 *    则按当前有效连线引用顺序生成规范 `ReferenceBinding[]`，确保后续重试契约与后端 Agent 完全一致。
 */
export function resolveGenerationSpecExtrasForTarget(input: {
    mode: GenerationSpec["mode"];
    targetNode?: CanvasNodeData;
    targetNodeId: string;
    nodes: CanvasNodeData[];
    connections: CanvasConnection[];
    preserveExistingSpec?: boolean;
    rawPrompt?: string;
}): Required<GenerationSpecExtras> {
    const existingSpec =
        input.preserveExistingSpec && input.targetNode ? readNodeGenerationSpec(input.targetNode) : undefined;
    const matchedSpec = existingSpec?.mode === input.mode ? existingSpec : undefined;
    const textInputMode: GenerationSpec["textInputMode"] =
        matchedSpec?.textInputMode ?? (input.mode === "video" ? "prompt-only" : "append-sources");

    const connectedNodes = getContextResourceNodes(input.targetNodeId, input.nodes, input.connections);
    const connectedNodeIdSet = new Set(connectedNodes.map((node) => node.id));
    if (input.targetNode) connectedNodeIdSet.add(input.targetNode.id);

    const firstFrame = input.mode === "video"
        ? normalizeFrameSlotRef(input.targetNode?.metadata?.firstFrameNodeId, input.targetNode?.metadata?.firstFrameSlotId)
        : null;
    const lastFrame = input.mode === "video"
        ? normalizeFrameSlotRef(input.targetNode?.metadata?.lastFrameNodeId, input.targetNode?.metadata?.lastFrameSlotId)
        : null;

    if (matchedSpec && matchedSpec.referenceBindings.length > 0) {
        const boundRootIds = new Set(
            matchedSpec.referenceBindings
                .map((b) => normalizeFrameSlotRef(b.nodeId)?.nodeId)
                .filter((id): id is string => Boolean(id)),
        );
        const allBoundStillConnected = matchedSpec.referenceBindings.every((b) => {
            const realId = normalizeFrameSlotRef(b.nodeId)?.nodeId;
            return !realId || connectedNodeIdSet.has(realId);
        });
        const hasUnboundNewConnection = connectedNodes.some((node) => !boundRootIds.has(node.id));
        const specFirstId = matchedSpec.referenceBindings.find((b) => b.role === "first-frame")?.nodeId;
        const specLastId = matchedSpec.referenceBindings.find((b) => b.role === "last-frame")?.nodeId;
        const frameSelectionMatches =
            input.mode !== "video" ||
            ((normalizeFrameSlotRef(specFirstId)?.nodeId ?? undefined) === firstFrame?.nodeId &&
                (normalizeFrameSlotRef(specLastId)?.nodeId ?? undefined) === lastFrame?.nodeId);
        if (allBoundStillConnected && !hasUnboundNewConnection && frameSelectionMatches) {
            return {
                referenceBindings: matchedSpec.referenceBindings.map((b) => ({
                    ...b,
                    ...(b.nodeId ? { nodeId: normalizeFrameSlotRef(b.nodeId)?.nodeId ?? b.nodeId } : {}),
                })),
                textInputMode,
            };
        }
        if (connectedNodes.length === 0 && !allBoundStillConnected) {
            return { referenceBindings: [], textInputMode };
        }
    }

    const promptText = (input.rawPrompt ?? "").trim();
    if (promptText) {
        const mentionInputs = buildNodeMentionGenerationInputs(input.targetNodeId, input.nodes, input.connections);
        if (hasResolvableGenerationMention(promptText, mentionInputs)) {
            return { referenceBindings: [], textInputMode };
        }
    }

    if (connectedNodes.length === 0) {
        return { referenceBindings: [], textInputMode };
    }

    const firstFrameNodeId = firstFrame?.nodeId;
    const lastFrameNodeId = lastFrame?.nodeId;
    const bindings: ReferenceBinding[] = [];
    const usedIds = new Set<string>();
    const pushBinding = (
        preferredId: string,
        nodeId: string,
        mediaType: ReferenceBinding["mediaType"],
        role: ReferenceBinding["role"],
        resolution: ReferenceBinding["resolution"] = "latest",
    ) => {
        let id = preferredId;
        let seq = 1;
        while (usedIds.has(id)) {
            seq += 1;
            id = `${preferredId}#${seq}`;
        }
        usedIds.add(id);
        bindings.push({
            id,
            nodeId,
            mediaType,
            role,
            order: bindings.length,
            resolution,
        });
    };

    const existingByNodeId = new Map<string, ReferenceBinding>();
    for (const b of matchedSpec?.referenceBindings ?? []) {
        const realId = normalizeFrameSlotRef(b.nodeId)?.nodeId;
        if (realId && !existingByNodeId.has(realId)) {
            existingByNodeId.set(realId, b);
        }
    }

    const emitImageOrFrameBinding = (
        upstreamId: string,
        prev: ReferenceBinding | undefined,
        resolution: ReferenceBinding["resolution"],
    ) => {
        let emittedFrame = false;
        if (upstreamId === firstFrameNodeId) {
            pushBinding(`${upstreamId}:first-frame`, upstreamId, "image", "first-frame", resolution);
            emittedFrame = true;
        }
        if (upstreamId === lastFrameNodeId) {
            pushBinding(`${upstreamId}:last-frame`, upstreamId, "image", "last-frame", resolution);
            emittedFrame = true;
        }
        if (!emittedFrame) {
            const role = prev?.role === "mask" ? "mask" : "reference";
            pushBinding(prev?.id ?? upstreamId, upstreamId, "image", role, resolution);
        }
    };

    for (const upstream of connectedNodes) {
        const prev = existingByNodeId.get(upstream.id);
        const resolution = prev?.resolution ?? "latest";
        if (upstream.type === CanvasNodeType.Product) {
            const activeImgs = getAnchorCardActiveImages(upstream);
            if (activeImgs.length > 0) {
                emitImageOrFrameBinding(upstream.id, prev, resolution);
            } else if (readCanonicalNodePrompt(upstream)) {
                pushBinding(prev?.id ?? upstream.id, upstream.id, "text", "source-text", resolution);
            }
            continue;
        }
        if (upstream.type === CanvasNodeType.Character) {
            const activeImgs = getAnchorCardActiveImages(upstream);
            const charCard = normalizeCharacterCardData(upstream.metadata?.characterCard);
            const hasVoice = Boolean(charCard.voiceSampleResourceKey || charCard.voiceSampleUrl);
            if (input.mode === "audio" && hasVoice) {
                pushBinding(prev?.id ?? upstream.id, upstream.id, "audio", "reference", resolution);
            } else if (activeImgs.length > 0) {
                emitImageOrFrameBinding(upstream.id, prev, resolution);
            } else if (readCanonicalNodePrompt(upstream)) {
                pushBinding(prev?.id ?? upstream.id, upstream.id, "text", "source-text", resolution);
            }
            continue;
        }
        const expanded = expandCanvasNodeToInputs(upstream, {
            allNodes: input.nodes,
            connections: input.connections,
            targetNode: input.targetNode,
            includeColorGrade: true,
            includeMediaConversion: true,
        });
        const first = expanded[0];
        if (!first) continue;
        if (first.kind === "image") {
            emitImageOrFrameBinding(upstream.id, prev, resolution);
            continue;
        }
        if (first.kind === "video") {
            pushBinding(prev?.id ?? upstream.id, upstream.id, "video", "reference", resolution);
            continue;
        }
        if (first.kind === "audio") {
            pushBinding(prev?.id ?? upstream.id, upstream.id, "audio", "reference", resolution);
            continue;
        }
        if (first.kind === "text") {
            pushBinding(prev?.id ?? upstream.id, upstream.id, "text", "source-text", resolution);
        }
    }

    return { referenceBindings: bindings, textInputMode };
}

function buildEffectiveCandidates(
    inputs: NodeGenerationInput[],
    nodes: CanvasNodeData[],
    firstFrame: { nodeId: string; slotId?: string } | null,
    lastFrame: { nodeId: string; slotId?: string } | null,
): EffectiveInputCandidate[] {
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
        // 角色卡 / 商品卡（含多图商品卡与角色音色槽位）以真实 nodeId + 结构化 slotId 投影为标准候选。
        const originNode =
            node ?? (input.sourceNodeId ? nodes.find((candidate) => candidate.id === input.sourceNodeId) : undefined);
        if (!base && (originNode?.type === CanvasNodeType.Character || originNode?.type === CanvasNodeType.Product)) {
            if (input.type === "image" && input.image) {
                base = {
                    nodeId: input.nodeId,
                    ...(input.slotId ? { slotId: input.slotId } : {}),
                    kind: "image",
                    title: input.title,
                    resourceId: normalizeCanvasMediaResourceKey(
                        input.image.storageKey || input.image.url || input.image.dataUrl,
                    ),
                    storageKey: input.image.storageKey,
                    url: input.image.url || input.image.dataUrl,
                    dataUrl: input.image.dataUrl,
                };
            } else if (input.type === "audio" && input.audio) {
                base = {
                    nodeId: input.nodeId,
                    ...(input.slotId ? { slotId: input.slotId } : {}),
                    kind: "audio",
                    title: input.title,
                    resourceId: normalizeCanvasMediaResourceKey(input.audio.storageKey || input.audio.url),
                    storageKey: input.audio.storageKey,
                    url: input.audio.url,
                };
            } else if (input.type === "text" && input.text) {
                base = {
                    nodeId: input.nodeId,
                    ...(input.slotId ? { slotId: input.slotId } : {}),
                    kind: "text",
                    title: input.title,
                    text: input.text,
                };
            }
        }
        if (!base) return;
        const roles =
            input.type === "image"
                ? [
                      matchesFrameSelection(input, firstFrame, inputs) ? "first-frame" : null,
                      matchesFrameSelection(input, lastFrame, inputs) ? "last-frame" : null,
                  ].filter((role): role is "first-frame" | "last-frame" => Boolean(role))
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
    const firstFrame = normalizeFrameSlotRef(
        videoOptionsNode?.metadata?.firstFrameNodeId,
        videoOptionsNode?.metadata?.firstFrameSlotId,
    );
    const lastFrame = normalizeFrameSlotRef(
        videoOptionsNode?.metadata?.lastFrameNodeId,
        videoOptionsNode?.metadata?.lastFrameSlotId,
    );
    const candidates = buildEffectiveCandidates(inputs, nodes, firstFrame, lastFrame);
    const videoMode =
        videoOptionsNode?.type === CanvasNodeType.Video
            ? canvasVideoReferenceMode(
                  videoOptionsNode,
                  inputs.some((input) => input.type !== "text") || Boolean(firstFrame || lastFrame),
              )
            : undefined;
    const resolved = resolveGenerationInputs({
        prompt,
        candidates,
        ...(spec ? { spec } : {}),
        firstFrameNodeId: firstFrame?.nodeId,
        firstFrameSlotId: firstFrame?.slotId,
        lastFrameNodeId: lastFrame?.nodeId,
        lastFrameSlotId: lastFrame?.slotId,
        ...(videoMode === "text" || videoMode === "frames" ? { videoReferenceMode: videoMode } : {}),
    });
    const blocking = resolved.issues.filter((issue) => issue.code !== "input-not-allowed");
    if (blocking.length) throw new Error(blocking.map((issue) => issue.message).join("；"));
    if (videoMode === "frames") {
        const frameIds = [resolved.firstFrame?.nodeId, resolved.lastFrame?.nodeId].filter((id): id is string =>
            Boolean(id),
        );
        const issue = canvasVideoFrameIssue(videoOptionsNode?.metadata, frameIds);
        if (issue) throw new Error(issue);
    }
    return { resolved, candidates };
}

function contextFromResolved(
    prompt: string,
    resolved: ResolvedGenerationInputs,
    inputs: NodeGenerationInput[],
    _videoOptionsNode: CanvasNodeData | undefined,
): NodeGenerationContext {
    const imageForRef = (reference: { nodeId?: string; slotId?: string; kind?: string } | undefined) =>
        findMatchingInput(inputs, reference)?.image || null;
    const referenceImages: ReferenceImage[] = [];
    const referenceVideos: ReferenceVideo[] = [];
    const referenceAudios: ReferenceAudio[] = [];
    for (const reference of resolved.references) {
        if (reference.role !== "reference") continue;
        const input = findMatchingInput(inputs, reference);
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
    return {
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
}

function buildComposerGenerationContext(
    inputs: NodeGenerationInput[],
    nodes: CanvasNodeData[],
    prompt: string,
    videoOptionsNode: CanvasNodeData | undefined,
    useConnectedImages: boolean,
): NodeGenerationContext {
    const connectedInputs = useConnectedImages ? inputs.filter((item) => Boolean(item.image)) : [];
    const normalizedPrompt = normalizeGenerationNodeMentionTokens(prompt, inputs);
    const slotInputByToken = new Map(generationSlotEntries(inputs).map(({ token, input }) => [token, input]));
    const nodeInputById = new Map<string, NodeGenerationInput>();
    for (const item of inputs) {
        if (!nodeInputById.has(item.nodeId)) nodeInputById.set(item.nodeId, item);
        nodeInputById.set(inputInstanceKey(item), item);
    }
    const mentions = [...normalizedPrompt.matchAll(GENERATION_MENTION_PATTERN)].flatMap((match) => {
        if (match[2] && !hasMentionBoundary(normalizedPrompt, (match.index || 0) + match[0].length)) return [];
        return [{ match, input: resolveGenerationMention(normalizedPrompt, match, slotInputByToken, nodeInputById) }];
    });
    const selectedKeys = new Set(connectedInputs.map(inputInstanceKey));
    const firstFrame = normalizeFrameSlotRef(
        videoOptionsNode?.metadata?.firstFrameNodeId,
        videoOptionsNode?.metadata?.firstFrameSlotId,
    );
    const lastFrame = normalizeFrameSlotRef(
        videoOptionsNode?.metadata?.lastFrameNodeId,
        videoOptionsNode?.metadata?.lastFrameSlotId,
    );
    const frameReferences = readFrameReferences(videoOptionsNode, inputs);
    const hasMediaInput =
        inputs.some((input) => input.type !== "text") ||
        Boolean(firstFrame || lastFrame);
    const videoRefMode =
        videoOptionsNode?.type === CanvasNodeType.Video
            ? canvasVideoReferenceMode(videoOptionsNode, hasMediaInput)
            : undefined;
    const isFrameInput = (input: NodeGenerationInput) =>
        matchesFrameSelection(input, firstFrame, inputs) || matchesFrameSelection(input, lastFrame, inputs);
    for (const { input } of mentions) {
        if (!input) continue;
        if (videoRefMode === "text" && input.type !== "text") throw new Error(videoMediaMentionIssue("text"));
        if (videoRefMode === "frames" && input.type !== "text" && !isFrameInput(input))
            throw new Error(videoMediaMentionIssue("frames"));
        selectedKeys.add(inputInstanceKey(input));
    }
    const selected = inputs.filter((input) => selectedKeys.has(inputInstanceKey(input)));
    const counts = { image: 0, video: 0, audio: 0, text: 0 };
    const labelByInputKey = new Map<string, string>();
    const textBlocks: string[] = [];
    const selectedInputs: NodeGenerationInput[] = [];
    for (const input of selected) {
        const key = inputInstanceKey(input);
        if (matchesFrameSelection(input, firstFrame, inputs) || matchesFrameSelection(input, lastFrame, inputs)) {
            labelByInputKey.set(key, matchesFrameSelection(input, firstFrame, inputs) ? "首帧" : "尾帧");
            continue;
        }
        const label = generationLabel(input.type, counts[input.type]++);
        labelByInputKey.set(key, label);
        if (input.type === "text") textBlocks.push(`【${label}】\n${input.text || ""}`);
        else selectedInputs.push(input);
    }

    let lastIndex = 0;
    let nextPrompt = "";
    for (const { match, input } of mentions) {
        const index = match.index!;
        nextPrompt += normalizedPrompt.slice(lastIndex, index);
        const label = input ? labelByInputKey.get(inputInstanceKey(input)) : undefined;
        nextPrompt += label ? (input?.type === "text" ? `【${label}】` : `@${label}`) : match[0];
        lastIndex = index + match[0].length;
    }
    nextPrompt += normalizedPrompt.slice(lastIndex);
    const selectedInputKeys = new Set(selectedInputs.map(inputInstanceKey));
    const frameInputs = inputs.filter(
        (input) =>
            input.type === "image" &&
            (matchesFrameSelection(input, firstFrame, inputs) || matchesFrameSelection(input, lastFrame, inputs)),
    );
    const resolverInputs = [...selectedInputs, ...frameInputs.filter((input) => !selectedInputKeys.has(inputInstanceKey(input)))];
    void frameReferences;
    const { resolved } = resolveContextInputs(resolverInputs, nodes, videoOptionsNode, "");
    const pairedTexts = collectResolvedPairedTexts(resolved, inputs);
    nextPrompt = buildPromptWithInputs(nextPrompt.trim(), textBlocks, pairedTexts);
    return contextFromResolved(nextPrompt, resolved, resolverInputs, videoOptionsNode);
}

function mapExpandedToNodeGenerationInput(item: ExpandedNodeInput): NodeGenerationInput {
    if (item.kind === "image") {
        const image: ReferenceImage = {
            id: item.nodeId,
            name: item.fileName || `image-${item.nodeId}.png`,
            type: item.mimeType || "image/png",
            dataUrl: item.previewUrl || "",
            storageKey: item.storageKey,
        };
        if (item.colorGradeSource) {
            const resId = resourceIdFromStorageKey(item.colorGradeSource.upstreamStorageKey);
            const sourceUrl = resId
                ? resourceFileUrl(resId, undefined, { proxy: true })
                : item.colorGradeSource.upstreamContent || item.colorGradeSource.upstreamPreviewContent || "";
            if (sourceUrl) {
                pendingColorGradeBakes.set(image, { sourceUrl, grade: item.colorGradeSource.grade });
            }
        }
        return {
            nodeId: item.nodeId,
            ...(item.slotId ? { slotId: item.slotId } : {}),
            ...(item.sourceNodeId ? { sourceNodeId: item.sourceNodeId } : {}),
            type: "image",
            title: item.title,
            image,
            ...(item.pairedText ? { pairedText: item.pairedText } : {}),
        };
    }
    if (item.kind === "video") {
        return {
            nodeId: item.nodeId,
            ...(item.slotId ? { slotId: item.slotId } : {}),
            ...(item.sourceNodeId ? { sourceNodeId: item.sourceNodeId } : {}),
            type: "video",
            title: item.title,
            video: {
                id: item.nodeId,
                name: item.fileName || `video-${item.nodeId}.mp4`,
                type: item.mimeType || "video/mp4",
                url: item.previewUrl || "",
                storageKey: item.storageKey,
                bytes: item.bytes,
                width: item.width,
                height: item.height,
                durationMs: item.durationMs,
            },
            ...(item.pairedText ? { pairedText: item.pairedText } : {}),
        };
    }
    if (item.kind === "audio") {
        return {
            nodeId: item.nodeId,
            ...(item.slotId ? { slotId: item.slotId } : {}),
            ...(item.sourceNodeId ? { sourceNodeId: item.sourceNodeId } : {}),
            type: "audio",
            title: item.title,
            audio: {
                id: item.nodeId,
                name: item.fileName || `audio-${item.nodeId}.mp3`,
                type: item.mimeType || "audio/mpeg",
                url: item.previewUrl || "",
                storageKey: item.storageKey,
                durationMs: item.durationMs,
            },
            ...(item.pairedText ? { pairedText: item.pairedText } : {}),
        };
    }
    return {
        nodeId: item.nodeId,
        ...(item.slotId ? { slotId: item.slotId } : {}),
        ...(item.sourceNodeId ? { sourceNodeId: item.sourceNodeId } : {}),
        type: "text",
        title: item.title,
        text: item.text,
    };
}

function buildGenerationInputs(
    resourceNodes: CanvasNodeData[],
    allNodes: CanvasNodeData[],
    connections: CanvasConnection[],
    targetNode?: CanvasNodeData,
): NodeGenerationInput[] {
    return resourceNodes.flatMap((node) =>
        expandCanvasNodeToInputs(node, {
            allNodes,
            connections,
            targetNode,
            includeColorGrade: true,
            includeMediaConversion: true,
        }).map(mapExpandedToNodeGenerationInput),
    );
}

export function buildNodeGenerationInputs(
    nodeId: string,
    nodes: CanvasNodeData[],
    connections: CanvasConnection[],
): NodeGenerationInput[] {
    const targetNode = nodes.find((node) => node.id === nodeId);
    return buildGenerationInputs(getGenerationResourceNodes(nodeId, nodes, connections), nodes, connections, targetNode);
}

function buildNodeMentionGenerationInputs(
    nodeId: string,
    nodes: CanvasNodeData[],
    connections: CanvasConnection[],
): NodeGenerationInput[] {
    const targetNode = nodes.find((node) => node.id === nodeId);
    return buildGenerationInputs(getMentionResourceNodes(nodeId, nodes, connections), nodes, connections, targetNode);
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
            content: [
                { type: "text" as const, text: context.prompt },
                ...videoNotes.map((text) => ({ type: "text" as const, text })),
            ],
        },
    ];
}

/** 水合生成上下文中的参考图片：若为非中性无损调色图则调用组合根注入的离屏烘焙端口。 */
export async function hydrateNodeGenerationContext(
    context: NodeGenerationContext,
    bakeColorGrade?: ColorGradeBakePort,
): Promise<NodeGenerationContext> {
    const hydrateImage = async (image: ReferenceImage) => {
        const bakeMeta = pendingColorGradeBakes.get(image);
        if (bakeMeta) {
            if (!bakeColorGrade) {
                throw new Error("当前环境未注入调色参考图烘焙端口");
            }
            return bakeColorGrade(image, bakeMeta);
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

function readFrameReferences(node: CanvasNodeData | undefined, inputs: NodeGenerationInput[]) {
    const firstFrame = normalizeFrameSlotRef(node?.metadata?.firstFrameNodeId, node?.metadata?.firstFrameSlotId);
    const lastFrame = normalizeFrameSlotRef(node?.metadata?.lastFrameNodeId, node?.metadata?.lastFrameSlotId);
    return {
        firstFrame: firstFrame ? inputs.find((item) => matchesFrameSelection(item, firstFrame, inputs))?.image || null : null,
        lastFrame: lastFrame ? inputs.find((item) => matchesFrameSelection(item, lastFrame, inputs))?.image || null : null,
    };
}
