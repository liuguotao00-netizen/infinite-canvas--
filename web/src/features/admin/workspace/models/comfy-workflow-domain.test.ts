import { describe, expect, it } from "vitest";

import {
    COMFY_INPUT_CN_DICT,
    COMFY_NODE_CN_DICT,
    alignWorkflowFieldTypeToInt,
    buildFieldMappingFromInput,
    computeWorkflowGraphLayers,
    inferWorkflowFieldControl,
    isComfyNodeConnection,
    parseComfyWorkflowNodes,
    resolveWorkflowFieldControlType,
    translateComfyInputName,
    translateComfyNodeType,
} from "./comfy-workflow-domain";
import { buildWorkflowFieldValuesPayload, getCustomExposedWorkflowFields } from "@/shared/lib/workflow-fields";

describe("comfy-workflow-domain", () => {
    it("内置 35+ 节点类型与 35+ 输入参数中文词典，并正确翻译与回退", () => {
        expect(Object.keys(COMFY_NODE_CN_DICT).length).toBeGreaterThanOrEqual(35);
        expect(Object.keys(COMFY_INPUT_CN_DICT).length).toBeGreaterThanOrEqual(35);

        expect(translateComfyNodeType("KSampler")).toBe("K 采样器");
        expect(translateComfyNodeType("CLIPTextEncodeFlux")).toBe("Flux 文本提示词编码");
        expect(translateComfyNodeType("LoraLoader")).toBe("LoRA 微调模型加载器");
        expect(translateComfyNodeType("CustomUnknownNode")).toBe("CustomUnknownNode");

        expect(translateComfyInputName("steps")).toBe("采样步数");
        expect(translateComfyInputName("strength_model")).toBe("LoRA 模型权重");
        expect(translateComfyInputName("sampler_name")).toBe("采样器算法");
        expect(translateComfyInputName("my_custom_param")).toBe("my_custom_param");
    });

    it("准确识别并过滤节点连线输入，只暴露可配置标量参数", () => {
        expect(isComfyNodeConnection(["4", 0])).toBe(true);
        expect(isComfyNodeConnection([4, 0])).toBe(false);
        expect(isComfyNodeConnection(["4", "0"])).toBe(false);
        expect(isComfyNodeConnection(["4", 0, 1])).toBe(false);
        expect(isComfyNodeConnection("plain-text")).toBe(false);

        const workflow = {
            "4": {
                class_type: "CheckpointLoaderSimple",
                inputs: { ckpt_name: "sd_xl_base_1.0.safetensors" },
            },
            "6": {
                class_type: "CLIPTextEncode",
                inputs: { text: "a cinematic portrait", clip: ["4", 1] },
            },
            "3": {
                class_type: "KSampler",
                inputs: {
                    model: ["4", 0],
                    positive: ["6", 0],
                    seed: 123456,
                    steps: 20,
                    cfg: 7.5,
                    sampler_name: "euler",
                    denoise: 1,
                },
            },
        };

        const parsed = parseComfyWorkflowNodes(workflow);
        const ksampler = parsed.find((n) => n.nodeId === "3");
        expect(ksampler).toBeDefined();
        expect(ksampler?.chineseName).toBe("K 采样器");
        expect(ksampler?.connections).toHaveLength(2);
        expect(ksampler?.inputs.map((i) => i.fieldName)).toEqual(["seed", "steps", "cfg", "sampler_name", "denoise"]);
    });

    it("按 DAG 拓扑计算分层坐标，并安全兜底环与孤立节点", () => {
        const workflow = {
            "1": { class_type: "CheckpointLoaderSimple", inputs: { ckpt_name: "base.safetensors" } },
            "2": { class_type: "CLIPTextEncode", inputs: { text: "hello", clip: ["1", 1] } },
            "3": { class_type: "KSampler", inputs: { model: ["1", 0], positive: ["2", 0], steps: 20 } },
            "4": { class_type: "SaveImage", inputs: { images: ["3", 0], filename_prefix: "out" } },
            "9": { class_type: "LoadImage", inputs: { image: "ref.png" } },
        };

        const layout = computeWorkflowGraphLayers(workflow);
        const byId = new Map(layout.nodes.map((n) => [n.nodeId, n]));

        expect(byId.get("1")?.layer).toBe(0);
        expect(byId.get("9")?.layer).toBe(0);
        expect(byId.get("2")?.layer).toBe(1);
        expect(byId.get("3")?.layer).toBe(2);
        expect(byId.get("4")?.layer).toBe(3);
        expect(byId.get("3")!.x).toBeGreaterThan(byId.get("2")!.x);
        expect(layout.edges).toHaveLength(4);
        expect(layout.width).toBeGreaterThan(0);
        expect(layout.height).toBeGreaterThan(0);
    });

    it("智能推断控件类型、推荐槽位与随机种子，并构建标准 WorkflowFieldMapping", () => {
        const promptInferred = inferWorkflowFieldControl("CLIPTextEncode", "text", "a cat");
        expect(promptInferred.controlType).toBe("textarea");
        expect(promptInferred.suggestedSource).toBe("prompt");

        const imageInferred = inferWorkflowFieldControl("LoadImage", "image", "input.png");
        expect(imageInferred.controlType).toBe("image");
        expect(imageInferred.suggestedSource).toBe("referenceImage");

        const seedInferred = inferWorkflowFieldControl("KSampler", "seed", 42);
        expect(seedInferred.controlType).toBe("number");
        expect(seedInferred.fieldType).toBe("INT");
        expect(seedInferred.step).toBe(1);
        expect(seedInferred.randomRecommended).toBe(true);

        const loraInferred = inferWorkflowFieldControl("LoraLoader", "strength_model", 0.8);
        expect(loraInferred.controlType).toBe("slider");
        expect(loraInferred.fieldType).toBe("NUMBER");
        expect(loraInferred.min).toBe(0);
        expect(loraInferred.max).toBe(2);

        const samplerInferred = inferWorkflowFieldControl("KSampler", "sampler_name", "dpmpp_2m");
        expect(samplerInferred.controlType).toBe("select");
        expect(samplerInferred.options).toContain("dpmpp_2m");

        const boolInferred = inferWorkflowFieldControl("CustomNode", "enable_hires", true);
        expect(boolInferred.controlType).toBe("boolean");
        expect(boolInferred.fieldType).toBe("BOOLEAN");

        const mapping = buildFieldMappingFromInput(
            { nodeId: "10", classType: "LoraLoader" },
            { fieldName: "strength_model", rawValue: 0.8, ...loraInferred },
        );
        expect(resolveWorkflowFieldControlType(mapping)).toBe("slider");
    });

    it("getCustomExposedWorkflowFields 与 buildWorkflowFieldValuesPayload 遵循后端 ResolveWorkflowFields 契约", () => {
        const capabilityConfig = {
            workflow: {
                kind: "workflow",
                fields: [
                    { nodeId: "6", fieldName: "text", source: "prompt", enabled: true },
                    { nodeId: "3", fieldName: "steps", fieldType: "NUMBER", fieldValue: 20, min: 1, max: 50, enabled: true },
                    { nodeId: "3", fieldName: "seed", fieldType: "NUMBER", randomEnabled: true, enabled: true },
                    { nodeId: "8", fieldName: "disabled_param", enabled: false },
                ],
            },
        };

        const customFields = getCustomExposedWorkflowFields(capabilityConfig);
        expect(customFields.map((f) => `${f.nodeId}:${f.fieldName}`)).toEqual(["3:steps", "3:seed"]);

        const payload = buildWorkflowFieldValuesPayload(customFields, {
            "field:3:steps": 30,
            "field:3:seed": 999,
            "field:99:stale": "ignored",
        });
        expect(payload).toEqual({ "field:3:steps": 30 });
    });

    it("正确区分整数参数与浮点参数，并在 NUMBER -> INT 切换时自动取整与对齐步进", () => {
        for (const name of [
            "seed",
            "noise_seed",
            "steps",
            "width",
            "height",
            "batch_size",
            "frames",
            "frame_rate",
            "video_frames",
            "start_at_step",
            "end_at_step",
            "clip_skip",
        ]) {
            const inferred = inferWorkflowFieldControl("CustomNode", name, 16);
            expect(inferred.fieldType, name).toBe("INT");
            expect(inferred.step, name).toBe(1);
        }

        // 原始 JSON 字面量为整数且非已知浮点参数时也推断为 INT
        const customInt = inferWorkflowFieldControl("CustomNode", "tile_size", 512);
        expect(customInt.fieldType).toBe("INT");
        expect(customInt.step).toBe(1);

        // 已知浮点参数即使字面量为整数也不误判为 INT
        for (const name of ["cfg", "denoise", "strength_clip", "lora_weight", "weight", "scale"]) {
            const inferred = inferWorkflowFieldControl("CustomNode", name, 1);
            expect(inferred.fieldType, name).toBe("NUMBER");
        }

        // 原始 JSON 字面量为小数时保持 NUMBER
        const customFloat = inferWorkflowFieldControl("CustomNode", "alpha_ratio", 0.35);
        expect(customFloat.fieldType).toBe("NUMBER");

        // NUMBER -> INT 切换时对 defaultValue/fieldValue/min/max 取整，并将小数步进对齐为 1
        const aligned = alignWorkflowFieldTypeToInt({
            nodeId: "3",
            fieldName: "steps",
            fieldType: "NUMBER",
            fieldValue: 19.6,
            defaultValue: 20.4,
            min: 1.2,
            max: 49.8,
            step: 0.5,
        });
        expect(aligned).toEqual({
            fieldType: "INT",
            fieldValue: 20,
            defaultValue: 20,
            min: 1,
            max: 50,
            step: 1,
        });
    });
});
