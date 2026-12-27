import { describe, expect, it } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import {
    buildRunConfig,
    buildSeriesPromptDraftRequest,
    createBlankWorkflow,
    createDefaultInputValues,
    createVariable,
    describeModelSelection,
    inferVariableOptions,
    normalizeAgentDraft,
    normalizeSeriesDraft,
    normalizeVariable,
    normalizeWorkflow,
    parseSeriesPromptDrafts,
    parseVariableOptions,
    renderWorkflowPrompt,
    resolveWorkflowRuntime,
    seriesDraftStorageKey,
} from "./workflow-model";

const sampleConfig: AiConfig = {
    ...defaultConfig,
    model: "img-pro",
    imageModel: "img-pro",
    textModel: "gpt-4.1",
    imageChannelId: "ch-a",
    activeChannelId: "ch-a",
    models: ["img-pro", "img-lite"],
    publicChannels: [
        { id: "ch-a", name: "主渠道", models: ["img-pro"] },
        { id: "ch-b", name: "备用渠道", models: ["img-lite", "img-pro"] },
    ],
};

describe("features/workflows/lib/workflow-model", () => {
    it("normalizeWorkflow 保留现役 imageOutputFormat 字段并修正非法枚举", () => {
        const blank = createBlankWorkflow(sampleConfig);
        const normalized = normalizeWorkflow({
            ...blank,
            catalog: "legacy-invalid" as never,
            mode: "unknown-mode" as never,
            config: {
                ...blank.config,
                imageOutputFormat: "png",
            } as typeof blank.config & { imageOutputFormat: string },
        });
        expect((normalized.config as Record<string, unknown>).imageOutputFormat).toBe("png");
        expect(normalized.catalog).toBe("personal");
        expect(normalized.mode).toBe("single_image");
        expect(normalized.editable).toBe(true);
    });

    it("createBlankWorkflow 区分单图与多图系列模式的默认变量与模板", () => {
        const single = createBlankWorkflow(sampleConfig, "single_image");
        expect(single.mode).toBe("single_image");
        expect(single.variables.map((item) => item.key)).toEqual(["product_name", "selling_points"]);

        const series = createBlankWorkflow(sampleConfig, "multi_image_series");
        expect(series.mode).toBe("multi_image_series");
        expect(series.variables.map((item) => item.key)).toEqual(["topic", "style", "platform"]);
        expect(series.config.promptTemplate).toContain("{{topic}}");
        expect(series.seriesConfig.targetCount).toBe("4");
    });

    it("normalizeVariable 清洗非法变量名并解析选项列表", () => {
        const normalized = normalizeVariable({
            id: "v-1",
            key: "product name/主图",
            label: "",
            type: "select",
            required: true,
            defaultValue: null as unknown as string,
            options: "极简 / 科技\n复古" as unknown as string[],
        });
        expect(normalized.key).toBe("product_name___");
        expect(normalized.label).toBe("product_name___");
        expect(normalized.defaultValue).toBe("");
        expect(normalized.options).toEqual(["极简", "科技", "复古"]);
        expect(parseVariableOptions(" A / B \n C / ")).toEqual(["A", "B", "C"]);
        expect(inferVariableOptions({ ...normalized, defaultValue: "暖色", placeholder: "冷色" })).toEqual(["暖色", "冷色", "极简", "科技", "复古"]);
    });

    it("createDefaultInputValues 与 renderWorkflowPrompt 正确处理默认值、布尔与负向提示词", () => {
        const workflow = normalizeWorkflow({
            ...createBlankWorkflow(sampleConfig),
            variables: [
                { ...createVariable("brand", "品牌"), defaultValue: "影策" },
                { ...createVariable("hd", "高清模式", "boolean"), defaultValue: "" },
                { ...createVariable("scene", "场景"), defaultValue: "海边" },
            ],
            config: {
                ...createBlankWorkflow(sampleConfig).config,
                promptTemplate: "品牌：{{ brand }}，场景：{{scene}}，高清：{{hd}}，未定义：{{missing}}",
                negativePrompt: "低清晰度、水印",
            },
        });

        const defaults = createDefaultInputValues(workflow);
        expect(defaults).toEqual({ brand: "影策", hd: "false", scene: "海边" });

        const rendered = renderWorkflowPrompt(workflow, { ...defaults, hd: "true" });
        expect(rendered).toBe("品牌：影策，场景：海边，高清：开启，未定义：\n\n避免：低清晰度、水印");

        const renderedOff = renderWorkflowPrompt(
            { ...workflow, config: { ...workflow.config, negativePrompt: "   " } },
            { brand: "星图", hd: "false", scene: "都市" },
        );
        expect(renderedOff).toBe("品牌：星图，场景：都市，高清：关闭，未定义：");
    });

    it("normalizeAgentDraft 补全草稿默认字段并生成唯一 ID", () => {
        const workflow = normalizeAgentDraft(
            {
                name: "电商详情图",
                mode: "multi_image_series",
                variables: [{ id: "", key: "sku title", label: "商品名", type: "text", required: true, defaultValue: "", options: [] }],
            },
            sampleConfig,
        );
        expect(workflow.id).toBeTruthy();
        expect(workflow.name).toBe("电商详情图");
        expect(workflow.mode).toBe("multi_image_series");
        expect(workflow.variables[0].key).toBe("sku_title");
        expect(workflow.variables[0].id).toBeTruthy();
    });

    it("buildSeriesPromptDraftRequest 与 parseSeriesPromptDrafts 覆盖 JSON、降级分行与兜底生成", () => {
        const workflow = createBlankWorkflow(sampleConfig, "multi_image_series");
        const reqText = buildSeriesPromptDraftRequest(workflow, "夏日冷萃咖啡海报", 3, { topic: "冷萃", empty: "   " });
        expect(reqText).toContain("目标张数：3");
        expect(reqText).toContain("- topic: 冷萃");
        expect(reqText).not.toContain("- empty:");

        const fromJson = parseSeriesPromptDrafts(
            '```json\n{"items":[{"title":"封面","prompt":"图1"},{"prompt":"图2"},{"title":"空","prompt":"  "},{"title":"图4","prompt":"超出截断"}]}\n```',
            2,
            "兜底",
        );
        expect(fromJson).toHaveLength(2);
        expect(fromJson[0]).toMatchObject({ title: "封面", prompt: "图1", status: "draft" });
        expect(fromJson[1]).toMatchObject({ title: "第 2 张", prompt: "图2", status: "draft" });

        const fromLines = parseSeriesPromptDrafts("1. 晨光特写\n- 材质微距\n3、使用场景", 2, "兜底");
        expect(fromLines.map((item) => item.prompt)).toEqual(["晨光特写", "材质微距"]);

        const fallback = parseSeriesPromptDrafts("   ", 2, "基础画面");
        expect(fallback).toHaveLength(2);
        expect(fallback[0].prompt).toContain("基础画面");

        expect(seriesDraftStorageKey("wf-1")).toBe("mfncanvas:series-drafts:wf-1");
        expect(normalizeSeriesDraft({ id: "", title: "", prompt: "p", status: "running" })).toMatchObject({
            title: "未命名",
            status: "draft",
            resultIds: [],
        });
    });

    it("resolveWorkflowRuntime、describeModelSelection 与 buildRunConfig 正确解析模型与渠道回退", () => {
        const wfValid = normalizeWorkflow({
            ...createBlankWorkflow(sampleConfig),
            config: { ...createBlankWorkflow(sampleConfig).config, imageModel: "img-lite", imageChannelId: "ch-b", systemPrompt: "专用提示" },
        });
        const resolvedValid = resolveWorkflowRuntime(wfValid, sampleConfig);
        expect(resolvedValid).toEqual({ model: "img-lite", channelId: "ch-b" });

        // 工作流引用已下线模型时安全回退到基础配置模型与渠道。
        const wfRemoved = normalizeWorkflow({
            ...createBlankWorkflow(sampleConfig),
            config: { ...createBlankWorkflow(sampleConfig).config, imageModel: "deprecated-model", imageChannelId: "ch-missing" },
        });
        expect(resolveWorkflowRuntime(wfRemoved, sampleConfig)).toEqual({ model: "img-pro", channelId: "ch-a" });

        expect(describeModelSelection(sampleConfig, "img-lite", "ch-a")).toEqual({ channelName: "备用渠道", modelName: "img-lite" });

        const runConfig = buildRunConfig(sampleConfig, wfValid.config, resolvedValid);
        expect(runConfig.model).toBe("img-lite");
        expect(runConfig.imageChannelId).toBe("ch-b");
        expect(runConfig.activeChannelId).toBe("ch-b");
        expect(runConfig.systemPrompts.image).toBe("专用提示");
    });
});
