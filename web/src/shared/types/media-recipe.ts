export type MediaRecipeRegion = {
    bbox: [number, number, number, number];
    shape: "rect" | "rounded-rect" | "ellipse";
    radiusRatio?: number;
};

type MediaRecipeKind = "image" | "video" | "audio";

/** 不可变原件引用；versionId 表示确认时固定的资源版本，缺少时仍可复用稳定资源身份。 */
export type MediaRecipeSource = {
    kind: MediaRecipeKind;
    resourceId?: string;
    versionId?: string;
    localKey?: string;
    width?: number;
    height?: number;
    durationMs?: number;
};

export type MediaRecipePixelSize = { width: number; height: number };
export type MediaRecipePixelRect = { x: number; y: number; width: number; height: number };

type MediaRecipeCropStep = { id: string; kind: "crop"; rect: MediaRecipePixelRect };
type MediaRecipeRotateStep = { id: string; kind: "rotate"; quarterTurns: 1 | 2 | 3 };
type MediaRecipeRegionStep = { id: string; kind: "region"; region: MediaRecipeRegion };
type MediaRecipeFrameStep = { id: string; kind: "frame"; timeMs: number };
type MediaRecipeCompositeLayer = { source: MediaRecipeSource; x: number; y: number; opacity?: number };
type MediaRecipeCompositeStep = { id: string; kind: "composite"; size: MediaRecipePixelSize; layers: MediaRecipeCompositeLayer[] };
/** AI 步骤只记录真实已存在的产物和回执；重放本地配方时不得重新调用模型。 */
export type MediaRecipeAIStep = {
    id: string;
    kind: "ai";
    action: "text-edit" | "inpaint" | "layer-generate" | "remove-background";
    output: MediaRecipeSource;
    receiptId?: string;
};
export type MediaRecipeStep =
    | MediaRecipeCropStep
    | MediaRecipeRotateStep
    | MediaRecipeRegionStep
    | MediaRecipeFrameStep
    | MediaRecipeCompositeStep
    | MediaRecipeAIStep;

/** 一次编辑的配方：原件 + 有序操作；配方保存后可重调本地步骤而不重复扣费。 */
export type MediaRecipe = {
    id: string;
    source: MediaRecipeSource;
    steps: MediaRecipeStep[];
};
