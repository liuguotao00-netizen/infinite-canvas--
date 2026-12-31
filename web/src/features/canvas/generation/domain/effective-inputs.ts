import type { GenerationSpec, ReferenceBinding } from "@/features/canvas/lib/generation-contract.generated";
import type { CanvasConnection, CanvasNodeData } from "@/shared/types/canvas";
import { CanvasNodeType } from "@/shared/types/canvas";
import { canvasNodeMediaIdentity, normalizeCanvasMediaResourceKey } from "@/features/canvas/lib/canvas-node-asset";
import { readBakedColorGradeMedia, resolveColorGradeUpstreamVisual } from "./node-input-expansion";

type EffectiveInputKind = "image" | "video" | "audio" | "text";
type EffectiveInputRole = ReferenceBinding["role"];
type EffectiveInputResolution = ReferenceBinding["resolution"];

/** 候选资源：来自连线、@ 引用或显式配置，不等于最终有效输入。 */
export type EffectiveInputCandidate = {
    nodeId?: string;
    /** 节点内结构化槽位标识（如商品卡图片 ID 或 `"character-voice"`），配合真实 nodeId 替代 `::` 伪 ID。 */
    slotId?: string;
    /** 稳定资源身份，例如 resource:<id>；临时地址不构成身份。 */
    resourceId?: string;
    kind: EffectiveInputKind;
    /** 提示词令牌使用的序号标签，例如 图片1；仅用于匹配 @ 引用。 */
    label?: string;
    role?: EffectiveInputRole;
    resolution?: EffectiveInputResolution;
    order?: number;
    title?: string;
    storageKey?: string;
    url?: string;
    dataUrl?: string;
    text?: string;
    naturalWidth?: number;
    naturalHeight?: number;
    durationMs?: number;
};

/** 解析后的实际输入：保留角色、顺序、来源与版本解析方式，可复用于面板、报价和任务。 */
export type EffectiveInput = {
    bindingId: string;
    role: EffectiveInputRole;
    kind: EffectiveInputKind;
    order: number;
    resolution: EffectiveInputResolution;
    origin: "binding" | "mention" | "connection";
    nodeId?: string;
    slotId?: string;
    resourceId?: string;
    title?: string;
    storageKey?: string;
    url?: string;
    dataUrl?: string;
    text?: string;
    naturalWidth?: number;
    naturalHeight?: number;
    durationMs?: number;
};

type EffectiveInputIssueCode =
    | "unresolved-mention"
    | "missing-binding-source"
    | "missing-media"
    | "missing-text"
    | "invalid-role"
    | "duplicate-binding-order"
    | "input-not-allowed";

type EffectiveInputIssue = {
    code: EffectiveInputIssueCode;
    message: string;
    bindingId?: string;
    nodeId?: string;
};

type EffectiveInputCounts = {
    image: number;
    video: number;
    audio: number;
    text: number;
};

export type ResolvedGenerationInputs = {
    references: EffectiveInput[];
    firstFrame?: EffectiveInput;
    lastFrame?: EffectiveInput;
    counts: EffectiveInputCounts;
    issues: EffectiveInputIssue[];
};

function labelPrefix(kind: EffectiveInputKind) {
    if (kind === "image") return "图片";
    if (kind === "video") return "视频";
    if (kind === "audio") return "音频";
    return "文本";
}

function nodeText(node: CanvasNodeData) {
    if (node.type !== "text") return undefined;
    const value = typeof node.metadata?.content === "string" ? node.metadata.content : "";
    const trimmed = value.trim();
    return trimmed || undefined;
}

/** 将画布节点投影为候选资源；主媒体身份取稳定资源键，支持 MediaConversion 主图与 ColorGrade 烘焙/上游结果。 */
export function effectiveInputCandidateFromNode(
    node: CanvasNodeData,
    context?: { allNodes?: readonly CanvasNodeData[]; connections?: readonly CanvasConnection[] },
): EffectiveInputCandidate | undefined {
    if (node.type === CanvasNodeType.Text) {
        const text = nodeText(node);
        if (!text) return undefined;
        return { nodeId: node.id, kind: "text", title: node.title, text };
    }
    if (node.type === CanvasNodeType.Video) {
        const candidate = mediaCandidate(node, "video");
        return candidate;
    }
    if (node.type === CanvasNodeType.Audio) return mediaCandidate(node, "audio");
    if (
        node.type === CanvasNodeType.Image ||
        node.type === CanvasNodeType.Panorama ||
        node.type === CanvasNodeType.MediaConversion
    ) {
        return mediaCandidate(node, "image");
    }
    if (node.type === CanvasNodeType.ColorGrade) {
        const baked = readBakedColorGradeMedia(node);
        if (baked) {
            const resourceId = normalizeCanvasMediaResourceKey(baked.storageKey || baked.content);
            return {
                nodeId: node.id,
                kind: "image",
                ...(resourceId ? { resourceId } : {}),
                ...(baked.storageKey ? { storageKey: baked.storageKey } : {}),
                ...(baked.content ? { url: baked.content, ...(baked.content.startsWith("data:") ? { dataUrl: baked.content } : {}) } : {}),
                title: node.title,
                naturalWidth: node.metadata?.naturalWidth,
                naturalHeight: node.metadata?.naturalHeight,
            };
        }
        if (context?.allNodes?.length && context?.connections?.length) {
            const upstream = resolveColorGradeUpstreamVisual(node, context.allNodes, context.connections);
            if (upstream) {
                const url = upstream.visual.content || upstream.visual.previewUrl || "";
                const resourceId = normalizeCanvasMediaResourceKey(upstream.visual.storageKey || url);
                return {
                    nodeId: node.id,
                    kind: "image",
                    ...(resourceId ? { resourceId } : {}),
                    ...(upstream.visual.storageKey ? { storageKey: upstream.visual.storageKey } : {}),
                    ...(url ? { url } : {}),
                    title: node.title,
                };
            }
        }
    }
    return undefined;
}

function mediaCandidate(node: CanvasNodeData, kind: "image" | "video" | "audio"): EffectiveInputCandidate | undefined {
    const identity = canvasNodeMediaIdentity(node);
    if (!identity.media) return undefined;
    const metadata = node.metadata;
    const url = metadata?.content?.trim() || "";
    const storageKey = metadata?.storageKey?.trim() || "";
    if (!url && !storageKey) return undefined;
    return {
        nodeId: node.id,
        kind,
        resourceId: identity.resourceKey,
        storageKey: storageKey || undefined,
        url: url || undefined,
        title: node.title,
        naturalWidth: metadata?.naturalWidth,
        naturalHeight: metadata?.naturalHeight,
        durationMs: metadata?.durationMs,
    };
}

function normalizeResourceId(value?: string) {
    const raw = value?.trim();
    if (!raw) return undefined;
    if (raw.startsWith("resource:")) return raw;
    return `resource:${raw}`;
}

function stableResourceKey(candidate: EffectiveInputCandidate) {
    if (candidate.kind === "text") return undefined;
    return normalizeResourceId(candidate.resourceId || candidate.storageKey);
}

function hasPayload(candidate: EffectiveInputCandidate) {
    return candidate.kind === "text" ? Boolean(candidate.text?.trim()) : Boolean(candidate.url?.trim() || candidate.storageKey?.trim() || candidate.dataUrl?.trim());
}

function resolveRole(
    candidate: EffectiveInputCandidate,
    binding: ReferenceBinding | undefined,
    firstFrameNodeId?: string,
    lastFrameNodeId?: string,
    firstFrameSlotId?: string,
    lastFrameSlotId?: string,
): EffectiveInputRole {
    if (binding) return binding.role;
    if (candidate.role) return candidate.role;
    if (candidate.kind === "image" && candidate.nodeId) {
        if (candidate.nodeId === firstFrameNodeId && (!firstFrameSlotId || candidate.slotId === firstFrameSlotId)) return "first-frame";
        if (candidate.nodeId === lastFrameNodeId && (!lastFrameSlotId || candidate.slotId === lastFrameSlotId)) return "last-frame";
    }
    return candidate.kind === "text" ? "source-text" : "reference";
}

function roleAllowed(kind: EffectiveInputKind, role: EffectiveInputRole) {
    if (role === "source-text") return kind === "text";
    if (role === "first-frame" || role === "last-frame" || role === "mask") return kind === "image";
    return true;
}

function candidateLabelMap(candidates: readonly EffectiveInputCandidate[]) {
    const counts: EffectiveInputCounts = { image: 0, video: 0, audio: 0, text: 0 };
    const byLabel = new Map<string, EffectiveInputCandidate>();
    for (const candidate of candidates) {
        const index = counts[candidate.kind]++;
        const label = candidate.label?.trim().replace(/^@/, "") || `${labelPrefix(candidate.kind)}${index + 1}`;
        if (!byLabel.has(label)) byLabel.set(label, candidate);
    }
    return byLabel;
}

type Mention = { token: string; nodeId?: string; label?: string; index: number };

function scanMentions(prompt: string, candidates: readonly EffectiveInputCandidate[]): { mentions: Mention[]; unresolved: Mention[]; hasExplicit: boolean } {
    const byLabel = candidateLabelMap(candidates);
    const nodeIdSet = new Set(candidates.map((candidate) => candidate.nodeId).filter((id): id is string => Boolean(id)));
    const pattern = /@\[node:([^\]]+)\]|@(图片|视频|音频|文本)([1-9]\d*)/g;
    const mentions: Mention[] = [];
    const unresolved: Mention[] = [];
    for (const match of prompt.matchAll(pattern)) {
        const index = match.index ?? 0;
        if (match[1]) {
            if (nodeIdSet.has(match[1])) mentions.push({ token: match[0], nodeId: match[1], index });
            else unresolved.push({ token: match[0], nodeId: match[1], index });
            continue;
        }
        const label = `${match[2]}${match[3]}`;
        if (byLabel.has(label)) mentions.push({ token: match[0], label, index });
        else unresolved.push({ token: match[0], label, index });
    }
    mentions.sort((left, right) => left.index - right.index);
    return { mentions, unresolved, hasExplicit: mentions.length > 0 || unresolved.length > 0 };
}

type RuntimeReferenceBinding = ReferenceBinding & { slotId?: string };

function matchingCandidate(candidates: readonly EffectiveInputCandidate[], binding: RuntimeReferenceBinding) {
    const resourceId = normalizeResourceId(binding.resourceId);
    if (binding.nodeId && binding.slotId) {
        const exactSlot = candidates.find(
            (candidate) =>
                candidate.nodeId === binding.nodeId &&
                candidate.slotId === binding.slotId &&
                candidate.kind === binding.mediaType,
        );
        if (exactSlot) return exactSlot;
    }
    if (binding.nodeId && resourceId) {
        const exactResource = candidates.find(
            (candidate) =>
                candidate.nodeId === binding.nodeId &&
                candidate.kind === binding.mediaType &&
                normalizeResourceId(candidate.resourceId || candidate.storageKey) === resourceId,
        );
        if (exactResource) return exactResource;
    }
    return candidates.find((candidate) => {
        if (binding.nodeId && candidate.nodeId === binding.nodeId) {
            if (!binding.mediaType || candidate.kind === binding.mediaType) return true;
        }
        if (resourceId && normalizeResourceId(candidate.resourceId || candidate.storageKey) === resourceId) return true;
        return false;
    });
}

function buildEffectiveInput(
    candidate: EffectiveInputCandidate,
    input: { bindingId: string; role: EffectiveInputRole; order: number; resolution: EffectiveInputResolution; origin: EffectiveInput["origin"] },
): EffectiveInput {
    return {
        bindingId: input.bindingId,
        role: input.role,
        kind: candidate.kind,
        order: input.order,
        resolution: input.resolution,
        origin: input.origin,
        ...(candidate.nodeId ? { nodeId: candidate.nodeId } : {}),
        ...(candidate.slotId ? { slotId: candidate.slotId } : {}),
        ...(stableResourceKey(candidate) ? { resourceId: stableResourceKey(candidate) } : {}),
        ...(candidate.title ? { title: candidate.title } : {}),
        ...(candidate.storageKey ? { storageKey: candidate.storageKey } : {}),
        ...(candidate.url ? { url: candidate.url } : {}),
        ...(candidate.dataUrl ? { dataUrl: candidate.dataUrl } : {}),
        ...(candidate.kind === "text" && candidate.text ? { text: candidate.text } : {}),
        ...(candidate.naturalWidth !== undefined ? { naturalWidth: candidate.naturalWidth } : {}),
        ...(candidate.naturalHeight !== undefined ? { naturalHeight: candidate.naturalHeight } : {}),
        ...(candidate.durationMs !== undefined ? { durationMs: candidate.durationMs } : {}),
    };
}

function identityOf(input: EffectiveInput) {
    const base = input.resourceId || input.storageKey || input.nodeId || input.bindingId;
    return input.slotId ? `${base}#${input.slotId}` : base;
}

function countsOf(references: readonly EffectiveInput[]): EffectiveInputCounts {
    const counts: EffectiveInputCounts = { image: 0, video: 0, audio: 0, text: 0 };
    for (const reference of references) counts[reference.kind]++;
    return counts;
}

type ResolveGenerationInputsInput = {
    prompt: string;
    candidates: readonly EffectiveInputCandidate[];
    spec?: GenerationSpec;
    firstFrameNodeId?: string;
    firstFrameSlotId?: string;
    lastFrameNodeId?: string;
    lastFrameSlotId?: string;
    videoReferenceMode?: "all" | "text" | "frames";
};

/**
 * 唯一有效输入解析器：把候选、显式 @ 引用、连线输入与已确认合同解析成实际引用。
 * 规则：
 * - 已确认合同绑定优先，绑定就是实际输入；
 * - 否则提示词存在 @ 引用时只使用被引用资源，否则使用全部连线候选；
 * - 首尾帧、蒙版、文本来源与普通参考按角色区分，同角色同资源去重，首尾帧不与普通参考合并；
 * - 标签、显示顺序和临时 URL 不参与资源身份判断；
 * - 候选 ≠ 有效输入；解析本身不提交任务、不产生费用。
 */
export function resolveGenerationInputs(input: ResolveGenerationInputsInput): ResolvedGenerationInputs {
    const prompt = input.prompt || "";
    const candidates = input.candidates;
    const references: EffectiveInput[] = [];
    const issues: EffectiveInputIssue[] = [];
    const seen = new Set<string>();

    const push = (candidate: EffectiveInputCandidate, meta: Parameters<typeof buildEffectiveInput>[1]) => {
        const effective = buildEffectiveInput(candidate, meta);
        const key = `${effective.role}:${identityOf(effective)}`;
        if (seen.has(key)) return;
        seen.add(key);
        references.push(effective);
    };

    if (input.spec?.referenceBindings?.length) {
        const orders = new Set<number>();
        const bindings = [...input.spec.referenceBindings].sort((left, right) => left.order - right.order);
        for (const binding of bindings) {
            if (orders.has(binding.order)) {
                issues.push({ code: "duplicate-binding-order", message: `引用顺序 ${binding.order} 重复`, bindingId: binding.id });
                continue;
            }
            orders.add(binding.order);
            const candidate = matchingCandidate(candidates, binding);
            if (!candidate) {
                issues.push({
                    code: "missing-binding-source",
                    message: `引用 ${binding.id} 的来源资源不可用`,
                    bindingId: binding.id,
                    ...(binding.nodeId ? { nodeId: binding.nodeId } : {}),
                });
                continue;
            }
            if (!roleAllowed(candidate.kind, binding.role) || candidate.kind !== binding.mediaType) {
                issues.push({ code: "invalid-role", message: `引用 ${binding.id} 的角色与资源类型不匹配`, bindingId: binding.id, ...(candidate.nodeId ? { nodeId: candidate.nodeId } : {}) });
                continue;
            }
            if (!hasPayload(candidate)) {
                issues.push({
                    code: candidate.kind === "text" ? "missing-text" : "missing-media",
                    message: candidate.kind === "text" ? `引用 ${binding.id} 的文本为空` : `引用 ${binding.id} 的媒体原件不可用`,
                    bindingId: binding.id,
                    ...(candidate.nodeId ? { nodeId: candidate.nodeId } : {}),
                });
                continue;
            }
            push(candidate, { bindingId: binding.id, role: binding.role, order: binding.order, resolution: binding.resolution, origin: "binding" });
        }
    } else {
        const mentions = scanMentions(prompt, candidates);
        for (const unresolved of mentions.unresolved) {
            issues.push({ code: "unresolved-mention", message: `提示词中的 ${unresolved.token} 没有对应的画布资源`, ...(unresolved.nodeId ? { nodeId: unresolved.nodeId } : {}) });
        }
        const selected: Array<{ candidate: EffectiveInputCandidate; origin: EffectiveInput["origin"] }> = [];
        if (mentions.hasExplicit) {
            for (const mention of mentions.mentions) {
                const candidate = mention.nodeId
                    ? candidates.find((item) => item.nodeId === mention.nodeId)
                    : candidateLabelMap(candidates).get(mention.label || "");
                if (candidate && !selected.some((item) => item.candidate.nodeId === candidate.nodeId && item.candidate.resourceId === candidate.resourceId)) selected.push({ candidate, origin: "mention" });
            }
        } else {
            for (const candidate of candidates) selected.push({ candidate, origin: "connection" });
        }
        selected.forEach(({ candidate, origin }, index) => {
            const role = resolveRole(
                candidate,
                undefined,
                input.firstFrameNodeId,
                input.lastFrameNodeId,
                input.firstFrameSlotId,
                input.lastFrameSlotId,
            );
            if (!roleAllowed(candidate.kind, role)) {
                issues.push({ code: "invalid-role", message: `第 ${index + 1} 个引用的角色与资源类型不匹配`, ...(candidate.nodeId ? { nodeId: candidate.nodeId } : {}) });
                return;
            }
            if (!hasPayload(candidate)) {
                issues.push({
                    code: candidate.kind === "text" ? "missing-text" : "missing-media",
                    message: candidate.kind === "text" ? "引用的文本为空" : "引用的媒体原件不可用",
                    ...(candidate.nodeId ? { nodeId: candidate.nodeId } : {}),
                });
                return;
            }
            push(candidate, {
                bindingId: candidate.nodeId ? `ref:${candidate.nodeId}` : `ref:${index + 1}`,
                role,
                order: candidate.order ?? index,
                resolution: candidate.resolution ?? "latest",
                origin,
            });
        });
    }

    const mode = input.videoReferenceMode;
    const accepted = mode === "text" || mode === "frames"
        ? references.filter((reference) => {
              const isText = reference.kind === "text" || reference.role === "source-text";
              const isFrame = reference.role === "first-frame" || reference.role === "last-frame";
              const allowed = mode === "text" ? isText : isText || isFrame;
              if (!allowed) {
                  issues.push({
                      code: "input-not-allowed",
                      message: mode === "text" ? "当前视频模式只接受文本输入" : "当前视频模式只接受首尾帧图片",
                      ...(reference.nodeId ? { nodeId: reference.nodeId } : {}),
                  });
              }
              return allowed;
          })
        : references;

    const sorted = [...accepted].sort((left, right) => left.order - right.order);
    const firstFrame = sorted.find((item) => item.role === "first-frame");
    const lastFrame = sorted.find((item) => item.role === "last-frame");
    return {
        references: sorted,
        ...(firstFrame ? { firstFrame } : {}),
        ...(lastFrame ? { lastFrame } : {}),
        counts: countsOf(sorted),
        issues,
    };
}

/** 有效输入稳定指纹：布局、标签、临时 URL 不参与，角色顺序与实际资源版本参与。 */
export function effectiveInputFingerprint(inputs: Pick<ResolvedGenerationInputs, "references">): string {
    return JSON.stringify(
        inputs.references.map((reference) => [
            reference.role,
            reference.order,
            reference.kind,
            reference.resourceId || reference.nodeId || "",
            reference.resolution,
            reference.kind === "text" ? reference.text || "" : "",
        ]),
    );
}
