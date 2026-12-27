import { expect, test } from "vitest";
import {
    appendMediaRecipeStep,
    createDerivedMediaRecipe,
    imageCropToPixelRect,
    imageRegionToPixelRect,
    localReplayPlan,
    mediaRecipeSourceFromNode,
    readjustLocalRecipeStep,
    recipeCostBreakdown,
    resolveLocalGeometry,
    rotatePixelGeometry,
    validateMediaRecipe,
    type MediaRecipe,
    type MediaRecipeSource,
} from "./media-recipe";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const source: MediaRecipeSource = { kind: "image", resourceId: "resource:poster", versionId: "v1", width: 2400, height: 1600 };

test("原图区域相对坐标换算为像素：左上向下取整、右下向上取整且不含右边界", () => {
    expect(imageRegionToPixelRect({ bbox: [100, 100, 300, 250], shape: "rect" }, { width: 2400, height: 1600 })).toEqual({ x: 240, y: 160, width: 480, height: 240 });
    expect(imageRegionToPixelRect({ bbox: [0, 0, 1000, 1000], shape: "rect" }, { width: 13, height: 7 })).toEqual({ x: 0, y: 0, width: 13, height: 7 });
    expect(() => imageRegionToPixelRect({ bbox: [0, 0, 1000, 1000], shape: "rect" }, { width: 0, height: 10 })).toThrow("原件尺寸无效");
    expect(() => imageRegionToPixelRect({ bbox: [999, 0, 1000, 1000], shape: "rect" }, { width: 1, height: 10 })).toThrow("原图提取区域无效");
});

test("顺时针四分之一转、半转映射矩形与画布尺寸，转回原位一致", () => {
    const size = { width: 100, height: 50 };
    const rect = { x: 10, y: 5, width: 20, height: 10 };
    const turn1 = rotatePixelGeometry(size, rect, 1);
    expect(turn1).toEqual({ size: { width: 50, height: 100 }, rect: { x: 35, y: 10, width: 10, height: 20 } });
    const back3 = rotatePixelGeometry(turn1.size, turn1.rect, 3);
    expect(back3).toEqual({ size, rect });
    const turn2 = rotatePixelGeometry(size, rect, 2);
    expect(turn2).toEqual({ size, rect: { x: 70, y: 35, width: 20, height: 10 } });
    expect(rotatePixelGeometry(size, rect, 3)).toEqual({ size: { width: 50, height: 100 }, rect: { x: 5, y: 70, width: 10, height: 20 } });
});

test("配方校验本地与 AI 步骤结构，不执行像素操作", () => {
    const recipe: MediaRecipe = {
        id: "r",
        source,
        steps: [
            { id: "crop", kind: "crop", rect: { x: 10, y: 10, width: 100, height: 50 } },
            { id: "rotate", kind: "rotate", quarterTurns: 1 },
            { id: "region", kind: "region", region: { bbox: [0, 0, 100, 100], shape: "ellipse" } },
        ],
    };
    expect(validateMediaRecipe(recipe)).toEqual([]);
    expect(validateMediaRecipe({ ...recipe, source: { kind: "image" } }).map((issue) => issue.code)).toEqual(["missing-source"]);
    expect(validateMediaRecipe({ ...recipe, steps: [...recipe.steps, { id: "crop", kind: "rotate", quarterTurns: 2 }] }).map((issue) => issue.code)).toEqual(["duplicate-step"]);
    const video: MediaRecipe = {
        id: "v",
        source: { kind: "video", resourceId: "resource:video", durationMs: 3000, width: 1920, height: 1080 },
        steps: [
            { id: "f1", kind: "frame", timeMs: 4000 },
            { id: "ai", kind: "ai", action: "text-edit", output: { kind: "image" } },
            { id: "comp", kind: "composite", size: { width: 0, height: 100 }, layers: [] },
        ],
    };
    expect(validateMediaRecipe(video).map((issue) => issue.code)).toEqual(["invalid-frame", "missing-ai-output", "invalid-composite"]);
});

test("重放本地步骤从原件或最近 AI 产物开始，绝不越过 AI 步骤重新调用模型", () => {
    const localOnly: MediaRecipe = { id: "r1", source, steps: [{ id: "crop", kind: "crop", rect: { x: 0, y: 0, width: 100, height: 50 } }] };
    const plan = localReplayPlan(localOnly);
    expect(plan.source).toEqual(source);
    expect(plan.steps.map((step) => step.id)).toEqual(["crop"]);

    const output: MediaRecipeSource = { kind: "image", resourceId: "resource:edited", versionId: "v2", width: 800, height: 600 };
    const mixed: MediaRecipe = {
        id: "r2",
        source,
        steps: [
            { id: "crop", kind: "crop", rect: { x: 0, y: 0, width: 100, height: 50 } },
            { id: "edit", kind: "ai", action: "text-edit", output, receiptId: "receipt:1" },
            { id: "rot", kind: "rotate", quarterTurns: 2 },
            { id: "crop2", kind: "crop", rect: { x: 1, y: 2, width: 30, height: 40 } },
        ],
    };
    expect(localReplayPlan(mixed)).toEqual({
        source: output,
        steps: [
            { id: "rot", kind: "rotate", quarterTurns: 2 },
            { id: "crop2", kind: "crop", rect: { x: 1, y: 2, width: 30, height: 40 } },
        ],
    });
    const endingAi: MediaRecipe = { ...mixed, steps: mixed.steps.slice(0, 2) };
    expect(localReplayPlan(endingAi)).toEqual({ source: output, steps: [] });
    expect(recipeCostBreakdown(mixed)).toEqual({ localSteps: 3, aiSteps: 1, replaysFromOriginal: false });
    expect(recipeCostBreakdown(localOnly)).toMatchObject({ localSteps: 1, aiSteps: 0 });
});

test("重调裁剪从原件语义重新记录，丢弃失效的下游坐标步骤，不允许改写 AI 历史", () => {
    const recipe: MediaRecipe = {
        id: "r",
        source,
        steps: [
            { id: "crop", kind: "crop", rect: { x: 0, y: 0, width: 100, height: 50 } },
            { id: "rot", kind: "rotate", quarterTurns: 1 },
            { id: "later", kind: "crop", rect: { x: 0, y: 0, width: 50, height: 50 } },
        ],
    };
    const next = { id: "crop", kind: "crop" as const, rect: { x: 20, y: 30, width: 400, height: 200 } };
    const adjusted = readjustLocalRecipeStep(recipe, "crop", next);
    expect(adjusted.recipe.steps).toEqual([next]);
    expect(adjusted.droppedStepIds).toEqual(["rot", "later"]);
    expect(adjusted.recipe.source).toEqual(source);
    expect(recipe.steps).toHaveLength(3);
    expect(() => readjustLocalRecipeStep(recipe, "crop", { id: "crop", kind: "ai", action: "inpaint", output: source })).toThrow("本地步骤");
    expect(() => readjustLocalRecipeStep(recipe, "crop", { ...next, id: "other" })).toThrow("原标识");
});

test("可推导几何按顺序应用旋转、裁剪并丢弃越界坐标", () => {
    expect(resolveLocalGeometry(source, [{ id: "r", kind: "rotate", quarterTurns: 1 }, { id: "c", kind: "crop", rect: { x: 0, y: 0, width: 800, height: 1200 } }])).toEqual({
        width: 800,
        height: 1200,
    });
    expect(resolveLocalGeometry(source, [{ id: "c", kind: "crop", rect: { x: 1500, y: 0, width: 2000, height: 100 } }])).toBeUndefined();
    expect(resolveLocalGeometry(source, [{ id: "a", kind: "ai", action: "text-edit", output: { kind: "image", resourceId: "resource:out", width: 640, height: 480 } }])).toEqual({
        width: 640,
        height: 480,
    });
});

test("从原件裁剪配方记录像素矩形并支持重调裁剪丢弃下游步骤", () => {
    const node: CanvasNodeData = {
        id: "img",
        type: CanvasNodeType.Image,
        title: "原图",
        position: { x: 0, y: 0 },
        width: 400,
        height: 300,
        metadata: { content: "https://cdn.example/orig.png", storageKey: "resource:orig", naturalWidth: 2400, naturalHeight: 1600, currentMediaVersionId: "v1" },
    };
    const crop = imageCropToPixelRect({ x: 0.1, y: 0.2, width: 0.25, height: 0.3 }, { width: 2400, height: 1600 });
    expect(crop).toEqual({ x: 240, y: 320, width: 600, height: 480 });
    const recipe = createDerivedMediaRecipe(node, { id: "crop-1", kind: "crop", rect: crop });
    expect(mediaRecipeSourceFromNode(node)).toMatchObject({ kind: "image", resourceId: "resource:orig", versionId: "v1", width: 2400, height: 1600 });
    expect(validateMediaRecipe(recipe)).toEqual([]);
    const withRotate = appendMediaRecipeStep(recipe, { id: "rotate-1", kind: "rotate", quarterTurns: 1 });
    const readjusted = readjustLocalRecipeStep(withRotate, "crop-1", { id: "crop-1", kind: "crop", rect: { x: 100, y: 100, width: 500, height: 400 } });
    expect(readjusted.recipe.steps.map((step) => step.id)).toEqual(["crop-1"]);
    expect(readjusted.droppedStepIds).toEqual(["rotate-1"]);
});
