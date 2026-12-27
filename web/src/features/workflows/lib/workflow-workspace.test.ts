import { describe, expect, it } from "vitest";

import { defaultConfig } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";
import { createBlankWorkflow } from "./workflow-model";
import {
    buildImageHistoryLog,
    isDisposableReferenceFile,
    recordToWorkflow,
    referenceUsedByWorkflowTask,
    serializeHistoryLog,
    workflowToRecord,
    type WorkflowTask,
} from "./workflow-workspace";

describe("features/workflows/lib/workflow-workspace", () => {
    it("buildImageHistoryLog 与 serializeHistoryLog 正确统计状态并剥离非 HTTP dataUrl", () => {
        const workflow = { ...createBlankWorkflow(defaultConfig), id: "wf-1", name: "产品海报" };
        const log = buildImageHistoryLog({
            id: "log-1",
            workflow,
            prompt: "生成海报",
            config: workflow.config,
            model: "img-pro",
            images: [
                { id: "i1", dataUrl: "https://cdn.example.com/1.png", storageKey: "resource:r1", durationMs: 1200, width: 1024, height: 1024, bytes: 100, mimeType: "image/png" },
                { id: "i2", dataUrl: "data:image/png;base64,AAAA", storageKey: "resource:r2", durationMs: 1300, width: 1024, height: 1024, bytes: 200, mimeType: "image/png" },
            ],
            durationMs: 2500,
            inputs: { product_name: "咖啡机" },
            references: [],
            categoryIds: ["cat-1"],
            seriesTitle: "封面图",
            seriesIndex: 0,
            status: "成功",
        });

        expect(log.title).toBe("产品海报 · 封面图");
        expect(log.successCount).toBe(2);
        expect(log.failCount).toBe(0);
        expect(log.imageCount).toBe(2);
        expect(log.workflowInputs).toEqual({ product_name: "咖啡机", seriesTitle: "封面图", seriesIndex: 0 });

        const serialized = serializeHistoryLog(log);
        expect(serialized.images.map((item) => item.dataUrl)).toEqual(["https://cdn.example.com/1.png", ""]);
        expect(serialized.thumbnails).toEqual(["https://cdn.example.com/1.png", ""]);

        const failedLog = buildImageHistoryLog({
            workflow,
            prompt: "失败测试",
            config: workflow.config,
            model: "img-pro",
            images: [],
            durationMs: 300,
            inputs: {},
            references: [],
            categoryIds: [],
            status: "失败",
        });
        expect(failedLog.successCount).toBe(0);
        expect(failedLog.failCount).toBe(1);
    });

    it("isDisposableReferenceFile 与 referenceUsedByWorkflowTask 准确识别临时参考图与占用状态", () => {
        const uploaded = { id: "ref-1", name: "a.png", dataUrl: "", storageKey: "resource:r1", source: "upload" } as unknown as ReferenceImage;
        const pasted = { id: "ref-2", name: "b.png", dataUrl: "", storageKey: "resource:r2", source: "clipboard" } as unknown as ReferenceImage;
        const library = { id: "ref-3", name: "c.png", dataUrl: "", storageKey: "resource:r3", source: "asset" } as unknown as ReferenceImage;

        expect(isDisposableReferenceFile(uploaded)).toBe(true);
        expect(isDisposableReferenceFile(pasted)).toBe(true);
        expect(isDisposableReferenceFile(library)).toBe(false);

        const tasks: WorkflowTask[] = [
            {
                id: "t-1",
                status: "running",
                workflowId: "wf-1",
                workflowName: "海报",
                prompt: "p",
                inputs: {},
                references: [uploaded],
                model: "img-pro",
                config: createBlankWorkflow(defaultConfig).config,
                count: 1,
                startedAt: Date.now(),
                images: [],
            },
        ];
        expect(referenceUsedByWorkflowTask(uploaded, tasks)).toBe(true);
        expect(referenceUsedByWorkflowTask(pasted, tasks)).toBe(false);
    });

    it("workflowToRecord 与 recordToWorkflow 双向无损转换元数据与时间戳", () => {
        const base = createBlankWorkflow(defaultConfig, "multi_image_series");
        const createdAt = Date.parse("2026-12-20T08:00:00.000Z");
        const updatedAt = Date.parse("2026-12-21T09:30:00.000Z");
        const workflow = {
            ...base,
            id: "wf-roundtrip",
            name: "品牌视觉套图",
            category: "营销",
            description: "用于生成活动套图",
            createdAt,
            updatedAt,
            lastRunAt: updatedAt,
        };

        const record = workflowToRecord(workflow);
        expect(record.id).toBe("wf-roundtrip");
        expect(record.createdAt).toBe("2026-12-20T08:00:00.000Z");
        expect(record.updatedAt).toBe("2026-12-21T09:30:00.000Z");
        expect(record.lastRunAt).toBe("2026-12-21T09:30:00.000Z");

        const restored = recordToWorkflow({ ...record, name: "覆盖名称", ownerDisplayName: "设计师", editable: false });
        expect(restored.id).toBe("wf-roundtrip");
        expect(restored.name).toBe("覆盖名称");
        expect(restored.ownerDisplayName).toBe("设计师");
        expect(restored.editable).toBe(false);
        expect(restored.createdAt).toBe(createdAt);
        expect(restored.updatedAt).toBe(updatedAt);
    });
});
