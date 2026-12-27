import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";

type Failure = NonNullable<CanvasNodeMetadata["generationFailure"]>;
type PromptCarrier = Pick<CanvasNodeData, "metadata"> | CanvasNodeMetadata | undefined;

const CONTENT_MODERATION_ERROR_CODE = "sensitive_words_detected";
const MODERATION_PATTERN = /content_filter|content_filtered|moderation|content_policy|sensitive_words_detected|内容审核|safety/i;

function promptText(value: unknown): string {
    return typeof value === "string" ? value : "";
}

function rawErrorMessage(error: unknown): string {
    if (error instanceof Error) return error.message;
    if (typeof error === "string") return error;
    return "";
}

/** 与影策同一提示词指纹：只用于识别“原样重试”，不是安全或鉴权用途。 */
export function generationPromptFingerprint(value: string) {
    const normalized = value.trim().replace(/\s+/g, " ");
    let hash = 2166136261;
    for (let index = 0; index < normalized.length; index += 1) {
        hash ^= normalized.charCodeAt(index);
        hash = Math.imul(hash, 16777619);
    }
    return `${normalized.length}:${(hash >>> 0).toString(36)}`;
}

function promptMetadata(node: PromptCarrier): CanvasNodeMetadata | undefined {
    if (!node) return undefined;
    const carrier = node as { metadata?: CanvasNodeMetadata };
    return Object.prototype.hasOwnProperty.call(node, "metadata") ? carrier.metadata : (node as CanvasNodeMetadata);
}

/** 节点当前提示词：优先 canonical generationSpec，其次组装区/扁平提示词。 */
export function generationPrompt(node: PromptCarrier) {
    const metadata = promptMetadata(node);
    const specPrompt = metadata?.generationSpec?.prompt;
    if (typeof specPrompt === "string") return specPrompt;
    if (typeof metadata?.composerContent === "string") return metadata.composerContent;
    return promptText(metadata?.prompt);
}

type FailureErrorInput = {
    reason?: unknown;
    code?: unknown;
    retryClass?: unknown;
    retryable?: unknown;
    canRetry?: unknown;
    safeMessage?: unknown;
    message?: unknown;
    promptFingerprint?: unknown;
};

/** 只读规范结构化判定（ApiError 的 reason/retryable 与任务 TaskFacts 的 code/canRetry）；审核与需对账失败禁止再次收费提交。 */
export function generationFailure(error: unknown, prompt?: string): Failure {
    const raw: FailureErrorInput = typeof error === "object" && error ? (error as FailureErrorInput) : {};
    const reason = typeof raw.reason === "string" ? raw.reason.trim() : "";
    const code = (reason || (typeof raw.code === "string" ? raw.code.trim() : "")).toLowerCase();
    const retryClass = typeof raw.retryClass === "string" ? raw.retryClass.toLowerCase().trim() : "";
    const message = [raw.safeMessage, raw.message, rawErrorMessage(error)].filter((item): item is string => typeof item === "string" && Boolean(item)).join(" ");
    const moderation = MODERATION_PATTERN.test(`${code} ${retryClass} ${message}`);
    const blocked = moderation || /reconcile/.test(`${code} ${retryClass}`);
    const retryable = typeof raw.retryable === "boolean" ? raw.retryable : typeof raw.canRetry === "boolean" ? raw.canRetry : undefined;
    const storedFingerprint = typeof raw.promptFingerprint === "string" && raw.promptFingerprint.trim() ? raw.promptFingerprint.trim() : undefined;
    const failure: Failure = {
        ...(code || moderation ? { code: code || CONTENT_MODERATION_ERROR_CODE } : {}),
        ...(blocked ? { retryable: false } : retryable !== undefined ? { retryable } : {}),
    };
    if (moderation) failure.promptFingerprint = storedFingerprint ?? generationPromptFingerprint(prompt ?? "");
    else if (storedFingerprint) failure.promptFingerprint = storedFingerprint;
    return failure;
}

export function isModerationFailure(failure: Failure | undefined) {
    return MODERATION_PATTERN.test(`${failure?.code || ""}`);
}

/** 审核失败且提示词指纹未变化（或无指纹）时禁止重试；指纹变化后放行。 */
export function unchangedModeratedPrompt(metadata: CanvasNodeMetadata | undefined, prompt: string) {
    const failure = metadata?.generationFailure;
    const moderation = isModerationFailure(failure) || MODERATION_PATTERN.test(metadata?.errorDetails || "");
    if (!moderation) return false;
    if (!failure?.promptFingerprint) return true;
    return failure.promptFingerprint === generationPromptFingerprint(prompt);
}

export function canRetryGeneration(node: CanvasNodeData) {
    if (node.metadata?.locked || node.metadata?.fileUpload || node.metadata?.isBatchRoot) return false;
    if (node.metadata?.status !== "stopped" && node.metadata?.status !== "error") return false;
    const failure = node.metadata?.generationFailure;
    if (failure?.retryable !== false) return true;
    return Boolean(isModerationFailure(failure) && failure.promptFingerprint && failure.promptFingerprint !== generationPromptFingerprint(generationPrompt(node)));
}

export type GenerationRunIntent = "retry" | "recompute";

type GenerationAdmission = { allowed: boolean; reason?: string };

/**
 * 失败重试与主动重算的准入规则分离，共用同一执行器：
 * - retry：仅失败/已停止且可重试的节点；
 * - recompute：成功节点可在输入变化后主动按当前输入重算，但锁定/运行中/缺少媒体或模型仍拒绝。
 */
export function generationRunAdmission(node: CanvasNodeData | undefined, intent: GenerationRunIntent): GenerationAdmission {
    if (!node) return { allowed: false, reason: "节点不存在" };
    const metadata = node.metadata;
    if (metadata?.locked) return { allowed: false, reason: "节点已锁定，请先解锁" };
    if (metadata?.fileUpload) return { allowed: false, reason: "媒体正在上传，请稍后" };
    const status = metadata?.status;
    if (status === "loading" || status === "stopping") return { allowed: false, reason: "节点任务进行中" };
    if (intent === "retry") {
        if (metadata?.isBatchRoot) return { allowed: false, reason: "请选择具体失败项重试" };
        if (status !== "stopped" && status !== "error") return { allowed: false, reason: "仅失败或已停止的任务可重试" };
        if (!canRetryGeneration(node)) return { allowed: false, reason: metadata?.generationFailure?.retryable === false ? "当前失败不可自动重试" : "当前节点不满足重试条件" };
        return { allowed: true };
    }
    if (node.type !== CanvasNodeType.Image && node.type !== CanvasNodeType.Panorama && node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Audio && node.type !== CanvasNodeType.Text) {
        return { allowed: false, reason: "该节点类型不支持自动重算" };
    }
    if (node.type !== CanvasNodeType.Text && !(metadata?.content?.trim() || metadata?.storageKey?.trim())) {
        return { allowed: false, reason: "节点缺少可用媒体，待重新配置" };
    }
    const prompt = generationPrompt(node);
    if (node.type !== CanvasNodeType.Image && node.type !== CanvasNodeType.Panorama && !prompt.trim()) {
        return { allowed: false, reason: "缺少提示词，待补充后报价" };
    }
    if (!metadata?.model && !metadata?.logicalModelId && !metadata?.generationSpec) {
        return { allowed: false, reason: "缺少模型配置，待重新报价" };
    }
    return { allowed: true };
}

/** 双向校验批次关系，根的主图投影永远不计为一次任务，删除/脱离/重复成员不参与重试。 */
export function summarizeBatch(root: CanvasNodeData, nodes: readonly CanvasNodeData[]) {
    const ids = new Set(root.metadata?.isBatchRoot ? root.metadata.batchChildIds : []);
    const children = nodes.filter((node) => ids.has(node.id) && node.id !== root.id && node.metadata?.batchRootId === root.id);
    const failures = children.filter((node) => node.metadata?.status === "error");
    const retryable = root.metadata?.locked ? [] : failures.filter(canRetryGeneration);
    return { total: children.length, failed: failures.length, retryable };
}
