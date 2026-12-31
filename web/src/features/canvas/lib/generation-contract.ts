import { parseImageParameters } from "@/shared/lib/image-parameters";
import { catalogModelCostFor, channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasNodeData, CanvasNodeMetadata } from "@/shared/types/canvas";
import { GENERATION_CONTRACT_VERSION, GENERATION_LIMITS, GENERATION_OPTION_FIELDS, type GenerationSpec, type ModelSelection, type Options, type ReferenceBinding } from "./generation-contract.generated";

function canvasGenerationMode(mode: string): GenerationSpec["mode"] | undefined {
    return mode === "image" || mode === "video" || mode === "audio" ? mode : undefined;
}

export function nodeCanvasGenerationMode(node: Pick<CanvasNodeData, "type" | "metadata">) {
    if (node.type === "config") return canvasGenerationMode(String(node.metadata?.generationMode || ""));
    return canvasGenerationMode(String(node.type));
}

class GenerationSpecFieldError extends Error {
    constructor(readonly path: string, message: string) {
        super(`生成参数 ${path}：${message}`);
    }
}

function fieldError(path: string, message: string): never {
    throw new GenerationSpecFieldError(path, message);
}

function object(value: unknown, path: string): Record<string, unknown> {
    if (!value || typeof value !== "object" || Array.isArray(value)) return fieldError(path, "必须是对象");
    return value as Record<string, unknown>;
}

function allowKeys(value: Record<string, unknown>, keys: string[], path: string) {
    const unexpected = Object.keys(value).find((key) => !keys.includes(key));
    if (unexpected) fieldError(path, "包含不支持的字段，请更新生成配置");
}

function optionValue(value: unknown, kind: string, path: string) {
    if (kind === "boolean") {
        if (value === true || value === "true") return true;
        if (value === false || value === "false") return false;
    } else if (kind === "number") {
        const number = typeof value === "number" ? value : typeof value === "string" && /^-?\d+(?:\.\d+)?(?:e[+-]?\d+)?$/i.test(value) ? Number(value) : NaN;
        if (Number.isFinite(number)) return number;
    } else if (typeof value === "string") return value;
    return fieldError(path, `必须是${kind === "boolean" ? "布尔值" : kind === "number" ? "有限数值" : "文本"}`);
}

function validateGenerationSpec(value: unknown): GenerationSpec {
    const raw = object(value, "generationSpec");
    allowKeys(raw, ["version", "mode", "prompt", "modelSelection", "options", "referenceBindings", "textInputMode"], "generationSpec");
    if (raw.version !== GENERATION_CONTRACT_VERSION) fieldError("generationSpec.version", "合同版本不受支持");
    const mode = typeof raw.mode === "string" ? canvasGenerationMode(raw.mode) : undefined;
    if (!mode) fieldError("mode", "不支持的生成模式");
    if (typeof raw.prompt !== "string" || Array.from(raw.prompt).length > GENERATION_LIMITS.prompt) fieldError("prompt", "提示词无效或超出长度限制");
    if (raw.textInputMode !== "prompt-only" && raw.textInputMode !== "append-sources") fieldError("textInputMode", "未知文本输入模式");
    let modelSelection: ModelSelection | undefined;
    if (raw.modelSelection !== undefined) {
        const selection = object(raw.modelSelection, "modelSelection");
        if (selection.kind === "channel") {
            allowKeys(selection, ["kind", "channelId", "modelKey"], "modelSelection");
            if (typeof selection.logicalModelId === "string" && selection.logicalModelId.trim()) fieldError("modelSelection", "渠道选择与逻辑模型互斥");
            if (typeof selection.channelId !== "string" || !selection.channelId.trim() || typeof selection.modelKey !== "string" || !selection.modelKey.trim()) fieldError("modelSelection", "渠道与模型标识不能为空");
            modelSelection = { kind: "channel", channelId: selection.channelId, modelKey: selection.modelKey };
        } else if (selection.kind === "logical") {
            allowKeys(selection, ["kind", "logicalModelId"], "modelSelection");
            if (typeof selection.channelId === "string" && selection.channelId.trim()) fieldError("modelSelection", "逻辑模型选择与渠道字段互斥");
            if (typeof selection.modelKey === "string" && selection.modelKey.trim()) fieldError("modelSelection", "逻辑模型选择与渠道字段互斥");
            if (typeof selection.logicalModelId !== "string" || !selection.logicalModelId.trim()) fieldError("modelSelection", "逻辑模型标识不能为空");
            modelSelection = { kind: "logical", logicalModelId: selection.logicalModelId };
        } else fieldError("modelSelection.kind", "未知模型选择类型");
    }
    const rawOptions = object(raw.options, "options");
    allowKeys(
        rawOptions,
        GENERATION_OPTION_FIELDS.map((field) => field.name),
        "options",
    );
    const options: Record<string, unknown> = {};
    for (const field of GENERATION_OPTION_FIELDS) {
        const current = rawOptions[field.name];
        if (current === undefined) continue;
        if (!(field.modes as readonly string[]).includes(mode)) fieldError(`options.${field.name}`, "不适用于当前模式");
        options[field.name] = optionValue(current, field.kind, `options.${field.name}`);
    }
    if (typeof options.durationSeconds === "number" && options.durationSeconds < 0) fieldError("options.durationSeconds", "不能为负数");
    if (typeof options.count === "number" && (!Number.isSafeInteger(options.count) || options.count < 1)) fieldError("options.count", "必须为正整数");
    if (!Array.isArray(raw.referenceBindings)) fieldError("referenceBindings", "必须是数组");
    const ids = new Set<string>();
    const orders = new Set<number>();
    const referenceBindings = raw.referenceBindings.map((value, index): ReferenceBinding => {
        const ref = object(value, `referenceBindings[${index}]`);
        allowKeys(ref, ["id", "nodeId", "resourceId", "transientId", "mediaType", "role", "order", "resolution"], "referenceBindings");
        if (typeof ref.id !== "string" || !ref.id || ids.has(ref.id)) fieldError("referenceBindings.id", "必须有效且唯一");
        if (typeof ref.order !== "number" || !Number.isSafeInteger(ref.order) || ref.order < 0 || orders.has(ref.order)) fieldError("referenceBindings.order", "必须有效且唯一");
        for (const key of ["nodeId", "resourceId", "transientId"]) if (ref[key] !== undefined && (typeof ref[key] !== "string" || !ref[key])) fieldError(`referenceBindings[${index}].${key}`, "必须是有效标识");
        if (!ref.nodeId && !ref.resourceId && !ref.transientId) fieldError(`referenceBindings[${index}]`, "缺少引用来源");
        if (ref.transientId && (ref.nodeId || ref.resourceId)) fieldError(`referenceBindings[${index}]`, "临时引用不能混用其他来源");
        if (!["image", "video", "audio", "text"].includes(String(ref.mediaType))) fieldError(`referenceBindings[${index}].mediaType`, "未知参考类型");
        if (!["reference", "source-text", "first-frame", "last-frame", "mask"].includes(String(ref.role))) fieldError(`referenceBindings[${index}].role`, "未知参考角色");
        if (ref.role === "source-text" && ref.mediaType !== "text") fieldError(`referenceBindings[${index}].role`, "文本来源必须引用文本");
        if (["first-frame", "last-frame", "mask"].includes(String(ref.role)) && ref.mediaType !== "image") fieldError(`referenceBindings[${index}].role`, "帧和遮罩必须引用图片");
        if (ref.resolution !== "latest" && ref.resolution !== "snapshot") fieldError(`referenceBindings[${index}].resolution`, "未知解析策略");
        ids.add(ref.id);
        orders.add(ref.order);
        return ref as unknown as ReferenceBinding;
    });
    return { version: GENERATION_CONTRACT_VERSION, mode, prompt: raw.prompt, options, modelSelection, referenceBindings, textInputMode: raw.textInputMode } as GenerationSpec;
}

/** 跨端生成合同校验入口：返回规范生成参数与节点投影，或拒绝字段路径；不修改任何文档。 */
export function parseGenerationSpec(value: unknown):
    | { ok: true; spec: GenerationSpec; metadata: CanvasNodeMetadata }
    | { ok: false; path: string; message: string } {
    try {
        const spec = validateGenerationSpec(value);
        return { ok: true, spec, metadata: generationSpecMetadata(spec) };
    } catch (error) {
        return {
            ok: false,
            path: error instanceof GenerationSpecFieldError ? error.path : "",
            message: error instanceof Error ? error.message : "生成参数无效",
        };
    }
}

/** 只读已写入的 generationSpec。缺失或校验失败返回 undefined，不从扁平 metadata 回填。 */
export function readNodeGenerationSpec(node: Pick<CanvasNodeData, "type" | "metadata">): GenerationSpec | undefined {
    const mode = nodeCanvasGenerationMode(node);
    if (!mode) return undefined;
    const rawStored = node.metadata?.generationSpec;
    if (!rawStored || typeof rawStored !== "object" || Array.isArray(rawStored)) return undefined;
    const parsed = parseGenerationSpec(rawStored);
    if (!parsed.ok || parsed.spec.mode !== mode) return undefined;
    return parsed.spec;
}

/** 图/视/音节点缺少有效 generationSpec 时，生成入口必须停，不能创建任务。 */
export function missingNodeGenerationSpec(node: Pick<CanvasNodeData, "type" | "metadata"> | undefined): string | undefined {
    if (!node || !nodeCanvasGenerationMode(node)) return undefined;
    if (readNodeGenerationSpec(node)) return undefined;
    return "缺少有效的生成参数，无法创建任务";
}

function emptyGenerationSpec(mode: GenerationSpec["mode"], prompt = ""): GenerationSpec {
    return validateGenerationSpec({
        version: GENERATION_CONTRACT_VERSION,
        mode,
        prompt,
        options: {},
        referenceBindings: [],
        textInputMode: mode === "video" ? "prompt-only" : "append-sources",
    });
}

export function canonicalGenerationMetadata(node: CanvasNodeData, mode: string): CanvasNodeMetadata {
    if (!canvasGenerationMode(mode)) return { ...node.metadata };
    try {
        const spec = readNodeGenerationSpec(node);
        return spec?.mode === mode ? { ...node.metadata, ...generationSpecMetadata(spec) } : { ...node.metadata };
    } catch {
        return { ...node.metadata };
    }
}

function selectionForConfig(config: AiConfig): ModelSelection | undefined {
    const model = String(config.model || "").trim();
    if (!model) return undefined;
    const channelId = channelIdForActiveModel(config).trim();
    const logicalModelId = catalogModelCostFor(config, model, channelId)?.logicalModelId?.trim();
    if (logicalModelId) return { kind: "logical", logicalModelId };
    if (!channelId) return undefined;
    return { kind: "channel", channelId, modelKey: model };
}

function specFromConfig(mode: GenerationSpec["mode"], prompt: string, config: AiConfig, referenceBindings: ReferenceBinding[] = [], textInputMode: GenerationSpec["textInputMode"] = "prompt-only"): GenerationSpec {
    const options: Record<string, unknown> = {};
    for (const field of GENERATION_OPTION_FIELDS) {
        if (!(field.modes as readonly string[]).includes(mode)) continue;
        let value: unknown = config[field.task as keyof AiConfig];
        if (field.name === "imageParameters" && value && typeof value === "object") value = JSON.stringify(value);
        if (value !== undefined && value !== null && (value !== "" || field.name === "audioVoice")) options[field.name] = optionValue(value, field.kind, field.task);
    }
    return validateGenerationSpec({ version: GENERATION_CONTRACT_VERSION, mode, prompt, modelSelection: selectionForConfig(config), options, referenceBindings, textInputMode });
}

export type GenerationSpecExtras = {
    referenceBindings?: ReferenceBinding[];
    textInputMode?: GenerationSpec["textInputMode"];
};

export function metadataFromConfig(
    mode: GenerationSpec["mode"],
    prompt: string,
    config: AiConfig,
    specExtras?: GenerationSpecExtras,
): CanvasNodeMetadata {
    const workflowFieldValues =
        config.workflowFieldValues &&
        typeof config.workflowFieldValues === "object" &&
        !Array.isArray(config.workflowFieldValues) &&
        Object.keys(config.workflowFieldValues).length > 0
            ? { ...config.workflowFieldValues }
            : undefined;
    try {
        const referenceBindings = specExtras?.referenceBindings ?? [];
        const textInputMode = specExtras?.textInputMode ?? (mode === "video" ? "prompt-only" : "append-sources");
        return {
            ...generationSpecMetadata(specFromConfig(mode, prompt, config, referenceBindings, textInputMode)),
            ...(workflowFieldValues ? { workflowFieldValues } : {}),
        };
    } catch {
        return workflowFieldValues ? { workflowFieldValues } : {};
    }
}

function generationSpecMetadata(spec: GenerationSpec): CanvasNodeMetadata {
    const result: Record<string, unknown> = { generationSpec: spec, composerContent: spec.prompt, prompt: spec.prompt };
    for (const field of GENERATION_OPTION_FIELDS) {
        if (!(field.modes as readonly string[]).includes(spec.mode)) continue;
        const value = spec.options[field.name as keyof Options];
        if (value === undefined) continue;
        result[field.node] =
            field.node === "count"
                ? value
                : field.node === "imageParameters"
                  ? parseImageParameters(value)
                  : String(value);
    }
    if (spec.modelSelection?.kind === "channel") {
        result.model = spec.modelSelection.modelKey;
        result.channelId = spec.modelSelection.channelId;
    } else if (spec.modelSelection?.kind === "logical") {
        result.logicalModelId = spec.modelSelection.logicalModelId;
    }
    return result as CanvasNodeMetadata;
}

export function synchronizeGenerationSpec(node: CanvasNodeData, patch: Partial<CanvasNodeMetadata> = {}): CanvasNodeData {
    const metadata = { ...node.metadata, ...patch };
    const mode = nodeCanvasGenerationMode({ ...node, metadata });
    if (!mode) return { ...node, metadata };
    let current = readNodeGenerationSpec({ ...node, metadata: node.metadata });
    if (!current || current.mode !== mode) {
        try {
            const prompt = typeof patch.composerContent === "string"
                ? patch.composerContent
                : current?.prompt || (typeof node.metadata?.composerContent === "string" ? node.metadata.composerContent : typeof node.metadata?.prompt === "string" ? node.metadata.prompt : "");
            current = emptyGenerationSpec(mode, prompt);
        } catch {
            return { ...node, metadata };
        }
    }
    const next: GenerationSpec = { ...current, options: { ...current.options } };
    for (const field of GENERATION_OPTION_FIELDS) {
        if (!(field.modes as readonly string[]).includes(current.mode) || !Object.prototype.hasOwnProperty.call(patch, field.node)) continue;
        const value = patch[field.node as keyof CanvasNodeMetadata];
        if (value === undefined || value === null || (value === "" && field.name !== "audioVoice")) delete next.options[field.name as keyof Options];
        else if (field.name === "imageParameters" && typeof value === "object") next.options[field.name] = JSON.stringify(value);
        else next.options[field.name as keyof Options] = optionValue(value, field.kind, field.node) as never;
    }
    if (Object.prototype.hasOwnProperty.call(patch, "composerContent") && typeof patch.composerContent === "string") next.prompt = patch.composerContent;
    if (Object.prototype.hasOwnProperty.call(patch, "logicalModelId")) {
        const logicalModelId = String(patch.logicalModelId ?? "").trim();
        next.modelSelection = logicalModelId ? { kind: "logical", logicalModelId } : undefined;
    } else if (Object.prototype.hasOwnProperty.call(patch, "model") || Object.prototype.hasOwnProperty.call(patch, "channelId")) {
        const model = String(patch.model ?? metadata.model ?? "").trim();
        const channelId = String(patch.channelId ?? metadata.channelId ?? "").trim();
        next.modelSelection = model && channelId ? { kind: "channel", channelId, modelKey: model } : undefined;
    }
    try {
        return { ...node, metadata: { ...metadata, ...generationSpecMetadata(validateGenerationSpec(next)) } };
    } catch {
        return { ...node, metadata };
    }
}


