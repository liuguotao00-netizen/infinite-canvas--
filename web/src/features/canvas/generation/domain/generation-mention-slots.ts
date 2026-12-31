/**
 * 画布生成上下文纯域 Mention 槽位重写与锚点合同展开工具（L1 纯域，零 React / DOM / 网络依赖）：
 * - 统一收口 `@[node:id]` / `@图片N` 槽位索引、边界判定、锚点卡多槽位合同展开、首尾帧槽位匹配与提示词拼装；
 * - 供 `workspace/canvas-generation-context.ts` 单源消费，将 L2 编排文件维持在安全行数水位内。
 */
import { imageReferenceLabel } from "@/shared/lib/image-reference-prompt";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import type { GenerationSpec, ReferenceBinding } from "../../lib/generation-contract.generated";
import type { ResolvedGenerationInputs } from "./effective-inputs";
import { normalizeFrameSlotRef } from "./node-input-expansion";

export type NodeGenerationInput = {
    /** 永远为真实画布节点 ID。 */
    nodeId: string;
    /** 节点内结构化槽位标识（如商品卡图片 ID、角色卡造型 ID 或 `"character-voice"`）。 */
    slotId?: string;
    /** 真实源节点 ID，供合同/引用追踪与 pairedText 回溯。 */
    sourceNodeId?: string;
    type: "text" | "image" | "video" | "audio";
    title: string;
    text?: string;
    /** 锚点卡随视觉/音频参考图同步注入下游提示词的结构化锁定描述。 */
    pairedText?: string;
    image?: ReferenceImage;
    video?: ReferenceVideo;
    audio?: ReferenceAudio;
};

export const GENERATION_MENTION_PATTERN = /@\[node:([^\]]+)\]|@(图片|视频|音频|文本)([1-9]\d*)/g;

/** 仅用于本次调用内存索引的槽位唯一键，绝不写入持久化 metadata。 */
export function inputInstanceKey(input: { nodeId?: string; slotId?: string; type?: string; kind?: string }): string {
    const id = input.nodeId || "";
    const kind = input.type || input.kind || "";
    return input.slotId ? `${id}#${kind}#${input.slotId}` : `${id}#${kind}`;
}

export function findMatchingInput(
    inputs: readonly NodeGenerationInput[],
    reference: { nodeId?: string; slotId?: string; kind?: string } | undefined,
): NodeGenerationInput | undefined {
    if (!reference?.nodeId) return undefined;
    if (reference.slotId) {
        const exact = inputs.find(
            (item) =>
                item.nodeId === reference.nodeId &&
                item.slotId === reference.slotId &&
                (!reference.kind || item.type === reference.kind),
        );
        if (exact) return exact;
    }
    if (reference.kind) {
        const byKind = inputs.find((item) => item.nodeId === reference.nodeId && item.type === reference.kind);
        if (byKind) return byKind;
    }
    return inputs.find((item) => item.nodeId === reference.nodeId);
}

export function matchesFrameSelection(
    input: NodeGenerationInput,
    frame: { nodeId: string; slotId?: string } | null,
    inputs: readonly NodeGenerationInput[],
): boolean {
    if (!frame || input.type !== "image" || input.nodeId !== frame.nodeId) return false;
    if (frame.slotId) {
        const hasExactSlot = inputs.some(
            (candidate) => candidate.type === "image" && candidate.nodeId === frame.nodeId && candidate.slotId === frame.slotId,
        );
        if (hasExactSlot) return input.slotId === frame.slotId;
    }
    const firstImageOfNode = inputs.find((candidate) => candidate.type === "image" && candidate.nodeId === frame.nodeId);
    return firstImageOfNode === input;
}

/**
 * 统一拼装主提示词、上游文本块与锚点卡随图附带的锁定描述（pairedText）：
 * - 按输入顺序去重拼接，避免同一锚点卡多图展开时重复注入相同文本。
 */
export function buildPromptWithInputs(
    prompt: string,
    textBlocks: readonly (string | undefined)[],
    pairedTexts: readonly (string | undefined)[] = [],
): string {
    const seen = new Set<string>();
    const extras: string[] = [];
    for (const raw of [...textBlocks, ...pairedTexts]) {
        const cleaned = raw?.trim();
        if (!cleaned || seen.has(cleaned)) continue;
        seen.add(cleaned);
        extras.push(cleaned);
    }
    if (!extras.length) return prompt;
    return prompt.trim() ? `${prompt}\n\n${extras.join("\n\n")}` : extras.join("\n\n");
}

export function collectResolvedPairedTexts(
    resolved: ResolvedGenerationInputs,
    inputs: readonly NodeGenerationInput[],
): string[] {
    const primaryPairedBySourceId = new Map<string, string>();
    for (const input of inputs) {
        const originId = input.sourceNodeId || input.nodeId;
        if (originId && input.pairedText?.trim() && !primaryPairedBySourceId.has(originId)) {
            primaryPairedBySourceId.set(originId, input.pairedText.trim());
        }
    }
    const seen = new Set<string>();
    const out: string[] = [];
    for (const reference of resolved.references) {
        const input = findMatchingInput(inputs, reference);
        if (!input) continue;
        const originId = input.sourceNodeId || input.nodeId;
        const paired = input.pairedText?.trim() || (originId ? primaryPairedBySourceId.get(originId) : undefined);
        if (!paired || seen.has(paired)) continue;
        seen.add(paired);
        out.push(paired);
    }
    return out;
}

export function isAnchorCardInput(
    input: NodeGenerationInput | undefined,
    nodeById: ReadonlyMap<string, CanvasNodeData>,
): boolean {
    if (!input) return false;
    const origin = nodeById.get(input.sourceNodeId || input.nodeId);
    return origin?.type === CanvasNodeType.Product || origin?.type === CanvasNodeType.Character;
}

type RuntimeReferenceBinding = ReferenceBinding & { slotId?: string };

/**
 * 将生成合同中指向锚点卡（`product` / `character`）的单节点绑定在内存中按当前激活槽位动态展开：
 * - 商品卡按 `activeImageIds` 顺序展开全部 1~5 张激活参考图（无图草稿时平滑映射为文本锚点），保持真实 `nodeId` + 结构化 `slotId`；
 * - 角色卡在视频模式下同步展开当前造型图与绑定音色样本；
 * - 若绑定角色为 `first-frame` / `last-frame`，严格保留其帧角色并按 `firstFrameSlotId` / `lastFrameSlotId` 精准绑定目标槽位；
 * - 仅用于运行时有效输入解析，不篡改持久化的节点 `generationSpec`。
 */
export function expandSpecAnchorBindings(
    spec: GenerationSpec,
    inputs: readonly NodeGenerationInput[],
    nodeById: ReadonlyMap<string, CanvasNodeData>,
    videoOptionsNode?: CanvasNodeData,
): GenerationSpec {
    if (!spec.referenceBindings.length) return spec;
    const firstFrame = normalizeFrameSlotRef(
        videoOptionsNode?.metadata?.firstFrameNodeId,
        videoOptionsNode?.metadata?.firstFrameSlotId,
    );
    const lastFrame = normalizeFrameSlotRef(
        videoOptionsNode?.metadata?.lastFrameNodeId,
        videoOptionsNode?.metadata?.lastFrameSlotId,
    );
    const sorted = [...spec.referenceBindings].sort((left, right) => left.order - right.order);
    let mutated = false;
    const expanded: RuntimeReferenceBinding[] = [];
    const usedIds = new Set<string>();
    const allocId = (preferred: string) => {
        let candidateId = preferred;
        let suffix = 1;
        while (usedIds.has(candidateId)) {
            suffix += 1;
            candidateId = `${preferred}#${suffix}`;
        }
        usedIds.add(candidateId);
        return candidateId;
    };

    for (const binding of sorted) {
        const ref = normalizeFrameSlotRef(binding.nodeId);
        const realNodeId = ref?.nodeId ?? binding.nodeId;
        const originNode = realNodeId ? nodeById.get(realNodeId) : undefined;
        const isAnchor =
            originNode?.type === CanvasNodeType.Product || originNode?.type === CanvasNodeType.Character;
        if (!isAnchor || !realNodeId) {
            expanded.push({
                ...binding,
                id: allocId(binding.id),
                order: expanded.length,
            });
            continue;
        }
        if (binding.role === "first-frame" || binding.role === "last-frame") {
            const targetFrame = binding.role === "first-frame" ? firstFrame : lastFrame;
            const slotId = targetFrame?.nodeId === realNodeId ? targetFrame.slotId ?? ref?.slotId : ref?.slotId;
            const matched =
                inputs.find(
                    (item) =>
                        item.type === "image" &&
                        item.nodeId === realNodeId &&
                        (!slotId || item.slotId === slotId),
                ) ?? inputs.find((item) => item.type === "image" && item.nodeId === realNodeId);
            mutated = true;
            expanded.push({
                ...binding,
                id: allocId(binding.id),
                nodeId: realNodeId,
                ...(matched?.slotId ? { slotId: matched.slotId } : slotId ? { slotId } : {}),
                order: expanded.length,
            });
            continue;
        }
        if (binding.role !== "reference" && binding.role !== "source-text") {
            expanded.push({
                ...binding,
                id: allocId(binding.id),
                nodeId: realNodeId,
                order: expanded.length,
            });
            continue;
        }
        const anchorInputs = inputs.filter(
            (item) => (item.sourceNodeId || item.nodeId) === realNodeId,
        );
        if (!anchorInputs.length) {
            expanded.push({
                ...binding,
                id: allocId(binding.id),
                nodeId: realNodeId,
                order: expanded.length,
            });
            continue;
        }
        mutated = true;
        for (let idx = 0; idx < anchorInputs.length; idx++) {
            const item = anchorInputs[idx]!;
            const mediaType = item.type;
            const role: ReferenceBinding["role"] = mediaType === "text" ? "source-text" : "reference";
            expanded.push({
                id: allocId(idx === 0 ? binding.id : `${binding.id}#${item.slotId || idx}`),
                nodeId: item.nodeId,
                ...(item.slotId ? { slotId: item.slotId } : {}),
                mediaType,
                role,
                order: expanded.length,
                resolution: binding.resolution,
            });
        }
    }
    return mutated ? { ...spec, referenceBindings: expanded } : spec;
}

export function generationLabel(type: NodeGenerationInput["type"], index: number): string {
    if (type === "image") return imageReferenceLabel(index);
    if (type === "video") return `视频${index + 1}`;
    if (type === "audio") return `音频${index + 1}`;
    return `文本${index + 1}`;
}

export function generationSlotEntries(inputs: NodeGenerationInput[]) {
    const counts = { image: 0, video: 0, audio: 0, text: 0 };
    return inputs.map((input) => {
        const label = generationLabel(input.type, counts[input.type]++);
        return { input, label, token: `@${label}` };
    });
}

export function hasMentionBoundary(value: string, index: number): boolean {
    const char = value[index];
    return !char || !/[0-9]/.test(char);
}

export function resolveGenerationMention(
    prompt: string,
    match: RegExpMatchArray,
    slotInputByToken: Map<string, NodeGenerationInput>,
    nodeInputById: Map<string, NodeGenerationInput>,
): NodeGenerationInput | undefined {
    if (match[2]) {
        const end = (match.index || 0) + match[0].length;
        return hasMentionBoundary(prompt, end) ? slotInputByToken.get(match[0]) : undefined;
    }
    if (match[1]) return nodeInputById.get(match[1]);
    return undefined;
}

export function normalizeGenerationNodeMentionTokens(prompt: string, inputs: NodeGenerationInput[]): string {
    const labelByNodeId = new Map(generationSlotEntries(inputs).map(({ input, label }) => [input.nodeId, label]));
    return prompt.replace(/@\[node:([^\]]+)\]/g, (token, nodeId: string) => {
        const label = labelByNodeId.get(nodeId);
        return label ? `@${label}` : token;
    });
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

export function hasResolvableGenerationMention(prompt: string, inputs: NodeGenerationInput[]): boolean {
    return inspectGenerationMentions(prompt, inputs).hasResolved;
}

export function assertResolvableGenerationMentions(prompt: string, inputs: NodeGenerationInput[]): void {
    const { unresolved } = inspectGenerationMentions(prompt, inputs);
    if (unresolved.length) {
        throw new Error(`提示词中的 ${unresolved.join("、")} 没有对应的画布资源，请重新选择引用后再生成`);
    }
}
