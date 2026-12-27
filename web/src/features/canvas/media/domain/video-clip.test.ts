import { expect, test } from "vitest";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { buildContainer } from "./video-test-fixture";
import { buildVideoSegmentTrimArgs, planVideoSegmentRegenerate, validateVideoClipRange, videoSegmentModels, videoSegmentOperations } from "./video-clip";

test("片段范围校验有限数值、最小长度和时长上界", () => {
    expect(validateVideoClipRange({ startMs: 1000.4, endMs: 3000.6 }, 5000)).toEqual({ startMs: 1000, endMs: 3001 });
    expect(() => validateVideoClipRange({ startMs: Number.NaN, endMs: 1000 })).toThrow("有效数值");
    expect(() => validateVideoClipRange({ startMs: -1, endMs: 1000 })).toThrow("不能小于 0");
    expect(() => validateVideoClipRange({ startMs: 1000, endMs: 1000 })).toThrow("晚于开始时间");
    expect(() => validateVideoClipRange({ startMs: 1000, endMs: 1050 })).toThrow("0.1 秒");
    expect(() => validateVideoClipRange({ startMs: 0, endMs: 6000 }, 5000)).toThrow("超过视频时长");
    expect(buildVideoSegmentTrimArgs("1", "2")[0]).toBe("-i");
    expect(buildVideoSegmentTrimArgs("1", "2")).toEqual(expect.arrayContaining(["-ss", "1", "-t", "2", "-c:v", "libx264"]));
});

test("参考片段模型按参考视频能力与模式筛选，并生成待生成节点参数", () => {
    const config = buildContainer();
    expect(videoSegmentModels(config)).toEqual(["gen"]);
    expect(videoSegmentOperations(config, "gen")).toEqual(["reference_to_video"]);
    const plan = planVideoSegmentRegenerate({
        config,
        source: { id: "v1", title: "原视频", metadata: {} },
        range: { startMs: 1000, endMs: 3200 },
        durationMs: 5000,
        model: "gen",
        operation: "reference_to_video",
        prompt: "  重新生成  ",
    });
    expect(plan).toMatchObject({
        model: "gen",
        operation: "reference_to_video",
        prompt: "重新生成",
        seconds: "4",
        size: "16:9",
        clipTitle: "原视频 片段",
        targetTitle: "原视频 · 参考视频生成",
        clipPrompt: "从「原视频」截取的参考片段",
    });
    expect(plan.config).toMatchObject({ model: "gen", videoModel: "gen", videoMode: "reference_to_video", videoChannelId: "ch" });
    const defaultPrompt = planVideoSegmentRegenerate({ config, source: { id: "v1", title: "", metadata: {} }, range: { startMs: 1000, endMs: 3200 }, durationMs: 5000, model: "gen", operation: "reference_to_video" });
    expect(defaultPrompt.prompt).toBe("保持画面主体与镜头，重新生成这一段视频");
});

test("不支持参考视频或不支持所选模式的模型会被拒绝", () => {
    const config = buildContainer();
    expect(() => planVideoSegmentRegenerate({ config, source: { id: "v1", title: "v", metadata: {} }, range: { startMs: 0, endMs: 1000 }, durationMs: 5000, model: "enhance-1", operation: "reference_to_video" })).toThrow("没有可用");
    expect(() => planVideoSegmentRegenerate({ config, source: { id: "v1", title: "v", metadata: {} }, range: { startMs: 0, endMs: 1000 }, durationMs: 5000, model: "gen", operation: "extend" })).toThrow("不支持所选生成模式");
    const noModel: AiConfig = { ...defaultConfig, models: [], publicChannels: [] };
    expect(videoSegmentModels(noModel)).toEqual([]);
});
