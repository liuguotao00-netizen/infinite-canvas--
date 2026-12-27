/**
 * 画布操作意图与冲突策略：声明字段类别与合并/冲突处理方式。
 * 仅描述业务规则（纯函数），不访问网络、Store 或文档。
 */

type MutationIntentKind = "layout" | "text" | "generation-config" | "reference" | "selection" | "lock" | "delete" | "version-switch" | "paste" | "structure";

type MutationFieldClass = "layout" | "text" | "generation" | "selection" | "lock" | "structure" | "other";

type ConflictStrategy = "merge-text" | "independent-field" | "conflict";

type ConflictPolicy = {
    fieldClass: MutationFieldClass;
    strategy: ConflictStrategy;
    /** 同一字段两端都修改时必须记录冲突，不得静默覆盖。 */
    requiresConflict: boolean;
    winner: "local" | "durable";
    intent: MutationIntentKind;
};

const LAYOUT_PATHS = new Set(["position", "position.x", "position.y", "width", "height", "rotation", "zIndex", "parentId", "position.x.y"]);
const TEXT_PATHS = new Set([
    "title",
    "metadata.prompt",
    "metadata.composerContent",
    "metadata.content",
    "metadata.richText",
    "metadata.generationSpec.prompt",
    "metadata.panoramaSourcePrompt",
    "metadata.panoramaFinalPrompt",
]);
const LOCK_PATHS = new Set(["metadata.locked"]);
const GENERATION_PREFIXES = [
    "metadata.generationSpec",
    "metadata.model",
    "metadata.channelId",
    "metadata.logicalModelId",
    "metadata.size",
    "metadata.quality",
    "metadata.imageResolution",
    "metadata.imageParameters",
    "metadata.transparentBackground",
    "metadata.count",
    "metadata.seconds",
    "metadata.vquality",
    "metadata.mode",
    "metadata.generationMode",
    "metadata.generationType",
    "metadata.negativePrompt",
    "metadata.generateAudio",
    "metadata.watermark",
    "metadata.audio",
];
const SELECTION_PREFIXES = [
    "metadata.currentMediaVersionId",
    "metadata.mediaVersions",
    "metadata.storageKey",
    "metadata.assetId",
    "metadata.previewContent",
    "metadata.naturalWidth",
    "metadata.naturalHeight",
    "metadata.bytes",
    "metadata.mimeType",
    "metadata.durationMs",
    "metadata.references",
    "metadata.firstFrameNodeId",
    "metadata.lastFrameNodeId",
    "metadata.regionMaskNodeId",
    "metadata.referenceAudioNodeId",
    "metadata.imageLayerGroup",
    "metadata.primaryImageId",
    "metadata.batchChildIds",
];
const STRUCTURE_PREFIXES = ["metadata.groupId", "metadata.batchRootId", "metadata.isBatchRoot", "metadata.imageLayer", "metadata.parentId", "type", "id"];

function matchesPrefix(path: string, prefixes: readonly string[]) {
    return prefixes.some((prefix) => path === prefix || path.startsWith(`${prefix}.`));
}

/** 按字段路径归类：布局、文案、生成配置、来源/版本选择、锁定与结构。 */
export function classifyMutationField(path: string, nodeType?: string): MutationFieldClass {
    const normalized = path.trim();
    if (normalized === "metadata.content") {
        return nodeType === "text" || nodeType === "markdown" || nodeType === "script" ? "text" : "selection";
    }
    if (normalized === "position" || normalized.startsWith("position.") || LAYOUT_PATHS.has(normalized)) return "layout";
    if (LOCK_PATHS.has(normalized)) return "lock";
    if (matchesPrefix(normalized, STRUCTURE_PREFIXES)) return "structure";
    if (matchesPrefix(normalized, SELECTION_PREFIXES)) return "selection";
    if (matchesPrefix(normalized, GENERATION_PREFIXES)) return "generation";
    if (TEXT_PATHS.has(normalized)) return "text";
    return "other";
}

/** 字段类别对应的操作意图，用于冲突说明与撤销/重放分组。 */
export function intentKindForField(path: string, nodeType?: string): MutationIntentKind {
    switch (classifyMutationField(path, nodeType)) {
        case "layout":
            return "layout";
        case "text":
            return "text";
        case "generation":
            return "generation-config";
        case "selection":
            return "version-switch";
        case "lock":
            return "lock";
        case "structure":
            return "structure";
        default:
            return "layout";
    }
}

/**
 * 解析字段冲突策略：
 * - 文案走三方文本合并；
 * - 布局字段彼此独立，不同字段可并行合并；
 * - 锁定/版本选择/来源替换/生成配置同一字段分叉必须记录冲突，按合并策略保留一侧并提示差异。
 */
export function resolveFieldConflictPolicy(path: string, ctx: { policy: "document" | "local-edits"; preference: "durable" | "local"; nodeType?: string }): ConflictPolicy {
    const fieldClass = classifyMutationField(path, ctx.nodeType);
    const intent = intentKindForField(path, ctx.nodeType);
    const strategy: ConflictStrategy = fieldClass === "text" ? "merge-text" : fieldClass === "layout" || fieldClass === "other" ? "independent-field" : "conflict";
    return {
        fieldClass,
        strategy,
        requiresConflict: strategy === "conflict" || fieldClass === "layout" || fieldClass === "text" || fieldClass === "other",
        winner: ctx.preference,
        intent,
    };
}
