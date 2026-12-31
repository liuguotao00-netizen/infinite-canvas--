import assert from "node:assert/strict";
import { describe, it } from "vitest";
import { resolveApprovalHeading } from "./canvas-approval-presentation";
import type { CanvasApprovalCardModel } from "./canvas-approval-policy";

function makePendingCanvasModel(tool: string): CanvasApprovalCardModel {
    return {
        kind: "pending",
        card: {
            intent: {
                id: "intent-1",
                stage: "canvas",
                tool,
                version: 1,
                digest: "d1",
                revision: 1,
                command: "{}",
                runtime: "api",
                createdAt: "2026-01-01T00:00:00Z",
            },
            approval: {
                id: "apv-1",
                status: "pending",
                createdAt: "2026-01-01T00:00:00Z",
            },
            attempt: {
                id: "att-1",
                state: "ready",
            },
        },
        previews: [],
    } as unknown as CanvasApprovalCardModel;
}

describe("canvas-approval-presentation anchor card verbs", () => {
    it("为锚点卡相关画布写工具生成准确中文审批标题与按钮文案", () => {
        const place = resolveApprovalHeading(makePendingCanvasModel("place_anchor_card"), undefined, "林晚");
        assert.equal(place.title, "放置资产卡 · 林晚");
        assert.equal(place.primary, "同意执行");
        assert.equal(place.danger, false);

        const upsertChar = resolveApprovalHeading(makePendingCanvasModel("upsert_character_card_node"), undefined, "林晚");
        assert.equal(upsertChar.title, "保存角色卡 · 林晚");
        assert.equal(upsertChar.primary, "同意执行");

        const upsertProd = resolveApprovalHeading(makePendingCanvasModel("upsert_product_card_node"), undefined, "极光保温杯");
        assert.equal(upsertProd.title, "保存商品卡 · 极光保温杯");
        assert.equal(upsertProd.primary, "同意执行");
    });

    it("为 stage=bridge 本机设备操作生成高辨识中文审批标题与危险态", () => {
        const submitModel: CanvasApprovalCardModel = {
            ...makePendingCanvasModel("bridge_submit_job"),
            card: {
                ...makePendingCanvasModel("bridge_submit_job").card,
                intent: {
                    ...makePendingCanvasModel("bridge_submit_job").card.intent,
                    stage: "bridge",
                    tool: "bridge_submit_job",
                },
            },
        };
        const submitHeading = resolveApprovalHeading(
            submitModel,
            { preview: { title: "提交本机 Bridge 任务 · mcp.call" } },
            "blender/render_scene",
        );
        assert.equal(submitHeading.title, "提交本机 Bridge 任务 · mcp.call");
        assert.equal(submitHeading.primary, "批准本机执行");
        assert.equal(submitHeading.danger, false);

        const cancelModel: CanvasApprovalCardModel = {
            ...makePendingCanvasModel("bridge_cancel_job"),
            card: {
                ...makePendingCanvasModel("bridge_cancel_job").card,
                intent: {
                    ...makePendingCanvasModel("bridge_cancel_job").card.intent,
                    stage: "bridge",
                    tool: "bridge_cancel_job",
                },
            },
        };
        const cancelHeading = resolveApprovalHeading(cancelModel, undefined, "job_123");
        assert.equal(cancelHeading.title, "取消本机任务 · job_123");
        assert.equal(cancelHeading.primary, "确认取消任务");
        assert.equal(cancelHeading.danger, true);
    });
});
