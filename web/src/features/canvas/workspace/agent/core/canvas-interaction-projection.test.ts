import { describe, expect, it } from "vitest";

import type { CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";
import { workWaitingStatusLabel } from "./canvas-agent-work";
import type { CanvasApprovalResolution, CanvasApprovalScope } from "./canvas-approval-policy";
import { fixedInteraction } from "./canvas-interaction-projection";

const SCOPE: CanvasApprovalScope = {
    account: "user-1",
    projectId: "proj-1",
    conversationId: "conv-1",
    runtime: "api",
};

const EMPTY_RESOLUTION: CanvasApprovalResolution = {
    cards: [],
    status: "none",
    needsReread: false,
    needsRunRecovery: false,
    canAnswerForm: false,
};

describe("canvas-interaction-projection（后台媒体等待不误报等待信息不一致）", () => {
    it("waiting.kind 为 media 或 media_batch 时，fixedInteraction 不触发 review 报错且文案语义准确", () => {
        for (const kind of ["media", "media_batch"] as const) {
            const waiting: NonNullable<CanvasAgentWork["waiting"]> = {
                id: "wc-1",
                runId: "run-1",
                callId: "call-1",
                tool: "edit_image",
                kind,
                formId: "approval-1",
                formVersion: 1,
                runtime: "api",
                status: "waiting",
                canResume: false,
            };
            const result = fixedInteraction({
                scope: SCOPE,
                resolution: EMPTY_RESOLUTION,
                work: { version: 1, waiting, steps: [] } as unknown as CanvasAgentWork,
                actions: [],
            });

            expect(result.review).toBeUndefined();
            expect(result.visible).toBe(false);
            expect(workWaitingStatusLabel(waiting)).toContain("等待媒体生成完成");
        }
    });

    it("waiting.kind 为 form 但表单数据缺失时，仍保留等待信息不一致提示", () => {
        const waiting: NonNullable<CanvasAgentWork["waiting"]> = {
            id: "wc-2",
            runId: "run-1",
            callId: "call-2",
            tool: "present_choices",
            kind: "form",
            formId: "form-1",
            formVersion: 1,
            runtime: "api",
            status: "waiting",
            canResume: false,
        };
        const result = fixedInteraction({
            scope: SCOPE,
            resolution: EMPTY_RESOLUTION,
            work: { version: 1, waiting, steps: [] } as unknown as CanvasAgentWork,
            actions: [],
        });

        expect(result.review).toBe("等待信息不一致，请重新同步");
        expect(result.visible).toBe(true);
    });
});
