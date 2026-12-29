import { describe, expect, test } from "vitest";

import {
    IMAGE_REGION_COLOR,
    buildRegionEditPrompt,
    clampRegion,
    minImageEditRegionSide,
    missingRegionReferences,
    moveRegion,
    nextRegionIndex,
    regionFromPoints,
    regionMentionLabel,
    regionMentionToken,
    resizeRegion,
    resolveRegionEditSubmissionStrategy,
    syncRegionPrompt,
    type ImageEditRegion,
} from "./image-region-edit";

const SIZE = { width: 1000, height: 800 };

describe("media/domain/image-region-edit", () => {
    test("导出固定蓝框色、最小边长与标签令牌", () => {
        expect(IMAGE_REGION_COLOR).toBe("#2f7cf6");
        expect(minImageEditRegionSide({ width: 1000, height: 800 })).toBe(8);
        expect(minImageEditRegionSide({ width: 2000, height: 1500 })).toBe(15);
        expect(minImageEditRegionSide({ width: 400, height: 300 })).toBe(8);
        expect(regionMentionLabel(3)).toBe("区域3");
        expect(regionMentionToken(3)).toBe("@区域3");
    });

    test("nextRegionIndex 单调递增，删除中间框后不复用旧号", () => {
        expect(nextRegionIndex([])).toBe(1);
        const regions: ImageEditRegion[] = [
            { index: 1, x: 10, y: 10, width: 100, height: 100 },
            { index: 3, x: 200, y: 100, width: 120, height: 80 },
        ];
        expect(nextRegionIndex(regions)).toBe(4);
    });

    test("regionFromPoints 归一化任意方向起止点并裁切到图内", () => {
        expect(regionFromPoints({ x: 300.4, y: 200.6 }, { x: 100.2, y: 50.1 }, SIZE)).toEqual({
            x: 100,
            y: 50,
            width: 200,
            height: 151,
        });
        expect(regionFromPoints({ x: -50, y: -20 }, { x: 1200, y: 950 }, SIZE)).toEqual({
            x: 0,
            y: 0,
            width: 1000,
            height: 800,
        });
    });

    test("clampRegion 约束越界坐标与过小/过大尺寸", () => {
        expect(
            clampRegion({ index: 1, x: -20, y: 780, width: 4, height: 2 }, SIZE),
        ).toEqual({
            index: 1,
            x: 0,
            y: 780,
            width: 8,
            height: 8,
        });
        expect(
            clampRegion({ index: 2, x: 950, y: 750, width: 200, height: 150 }, SIZE),
        ).toEqual({
            index: 2,
            x: 800,
            y: 650,
            width: 200,
            height: 150,
        });
        expect(
            clampRegion({ index: 3, x: 10, y: 10, width: 5000, height: 5000 }, SIZE),
        ).toEqual({
            index: 3,
            x: 0,
            y: 0,
            width: 1000,
            height: 800,
        });
    });

    test("moveRegion 保持宽高不变并贴边停留在图内", () => {
        const box: ImageEditRegion = { index: 1, x: 100, y: 100, width: 200, height: 150 };
        expect(moveRegion(box, 50, -40, SIZE)).toEqual({ index: 1, x: 150, y: 60, width: 200, height: 150 });
        expect(moveRegion(box, -500, -500, SIZE)).toEqual({ index: 1, x: 0, y: 0, width: 200, height: 150 });
        expect(moveRegion(box, 2000, 2000, SIZE)).toEqual({ index: 1, x: 800, y: 650, width: 200, height: 150 });
    });

    test("resizeRegion 支持四角缩放、最小边下限且不越界不翻转", () => {
        const box: ImageEditRegion = { index: 1, x: 200, y: 200, width: 300, height: 200 };
        // 右下角拉大
        expect(resizeRegion(box, "se", { x: 600, y: 500 }, SIZE)).toEqual({
            index: 1,
            x: 200,
            y: 200,
            width: 400,
            height: 300,
        });
        // 左上角往右下拖过对角，停在最小边长 8x8 不翻转
        expect(resizeRegion(box, "nw", { x: 700, y: 700 }, SIZE)).toEqual({
            index: 1,
            x: 492,
            y: 392,
            width: 8,
            height: 8,
        });
        // 右上角拖出画布外被钳制
        expect(resizeRegion(box, "ne", { x: 1200, y: -40 }, SIZE)).toEqual({
            index: 1,
            x: 200,
            y: 0,
            width: 800,
            height: 400,
        });
        // 左下角缩放
        expect(resizeRegion(box, "sw", { x: 100, y: 550 }, SIZE)).toEqual({
            index: 1,
            x: 100,
            y: 200,
            width: 400,
            height: 350,
        });
    });

    test("syncRegionPrompt 新增自动换行追加 @区域N，删除/撤销清理整行与残留 token 且不误伤多位编号", () => {
        const r1: ImageEditRegion = { index: 1, x: 0, y: 0, width: 100, height: 100 };
        const r2: ImageEditRegion = { index: 2, x: 200, y: 0, width: 100, height: 100 };
        const r10: ImageEditRegion = { index: 10, x: 400, y: 0, width: 100, height: 100 };

        // 首次添加
        const p1 = syncRegionPrompt("", [], [r1]);
        expect(p1).toBe("@区域1 ");

        // 继续添加
        const p2 = syncRegionPrompt("@区域1 换成蓝天", [r1], [r1, r2]);
        expect(p2).toBe("@区域1 换成蓝天\n@区域2 ");

        // 删除 r1，保留 r10（不能误伤 @区域10），同时移除行内残留 @区域1
        const p3 = syncRegionPrompt("@区域1 换成蓝天\n把 @区域1 的颜色同步给 @区域10\n@区域10 提亮", [r1, r10], [r10]);
        expect(p3).toBe("把 的颜色同步给 @区域10\n@区域10 提亮");

        // 已有引用的新增不重复追加
        expect(syncRegionPrompt("保留 @区域2 风格", [r1], [r1, r2])).toBe("保留 @区域2 风格");
    });

    test("missingRegionReferences 检测提示词中不存在的区域编号", () => {
        const regions: ImageEditRegion[] = [{ index: 2, x: 0, y: 0, width: 100, height: 100 }];
        expect(missingRegionReferences("修改 @区域3、@区域1 和 @区域2，重复 @区域1", regions)).toEqual([1, 3]);
        expect(missingRegionReferences("修改 @区域2 细节", regions)).toEqual([]);
    });

    test("buildRegionEditPrompt 按 annotatedReference 与 mask 分流并保留 1 位小数百分比", () => {
        const regions: ImageEditRegion[] = [
            { index: 2, x: 333, y: 125, width: 250, height: 400 },
            { index: 1, x: 50, y: 80, width: 200, height: 160 },
        ];
        const dualWithMask = buildRegionEditPrompt({
            prompt: "@区域1 改为霓虹招牌\n@区域2 换成木门",
            regions,
            size: SIZE,
            annotatedReference: true,
            mask: true,
        });
        expect(dualWithMask).toBe(
            [
                "图片区域编辑。第一张参考图是原图；第二张参考图是在原图上画了蓝色编号矩形框的标注图，框线和编号只用于标示位置。",
                "蒙版透明部分与全部框选区域一致。",
                "区域位置（相对原图宽高的百分比，原点在左上角）：",
                "区域1：左 5%，上 10%，宽 20%，高 20%",
                "区域2：左 33.3%，上 15.6%，宽 25%，高 50%",
                "修改要求：",
                "【区域1】 改为霓虹招牌",
                "【区域2】 换成木门",
                "只修改上述区域内的内容，区域外的构图、主体、光影、色彩和细节保持原图不变；最终图片中不要出现任何框线、编号或标注痕迹。",
            ].join("\n"),
        );

        const singleNoMask = buildRegionEditPrompt({
            prompt: "  修改 @区域1 的光线  ",
            regions: [regions[1]],
            size: SIZE,
            annotatedReference: false,
            mask: false,
        });
        expect(singleNoMask).toContain("图片区域编辑。参考图是原图。");
        expect(singleNoMask).not.toContain("蒙版透明部分");
        expect(singleNoMask).toContain("修改 【区域1】 的光线");
    });

    test("resolveRegionEditSubmissionStrategy 按模型能力纯裁决提交策略", () => {
        expect(
            resolveRegionEditSubmissionStrategy({ available: false, maxReferenceImages: 4, supportsMask: true, maxOutputs: 4 }),
        ).toEqual({
            canSubmit: false,
            useAnnotatedReference: false,
            useMask: false,
            maxOutputs: 0,
            reason: "未找到所选图片模型的能力描述",
        });

        expect(
            resolveRegionEditSubmissionStrategy({ maxReferenceImages: 0, supportsMask: false, maxOutputs: 2 }),
        ).toMatchObject({
            canSubmit: false,
            useAnnotatedReference: false,
            useMask: false,
        });

        // 仅支持单参考图 + 支持蒙版：不发蓝色标注图，但发透明蒙版
        expect(
            resolveRegionEditSubmissionStrategy({ maxReferenceImages: 1, supportsMask: true, maxOutputs: 2 }),
        ).toEqual({
            canSubmit: true,
            useAnnotatedReference: false,
            useMask: true,
            maxOutputs: 2,
            reason: "",
        });

        // 支持多参考图 + 不支持蒙版：发原图 + 蓝色编号标注图，不发蒙版
        expect(
            resolveRegionEditSubmissionStrategy({ maxReferenceImages: 4, supportsMask: false, maxOutputs: 4 }),
        ).toEqual({
            canSubmit: true,
            useAnnotatedReference: true,
            useMask: false,
            maxOutputs: 4,
            reason: "",
        });
    });
});
