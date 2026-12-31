import { expect, test } from "vitest";
import { workWaitingStatusLabel } from "./canvas-agent-work";

test("等待调用状态中文标签覆盖审批、表单与单/批量媒体各阶段", () => {
    expect(workWaitingStatusLabel(null)).toBe("");
    expect(
        workWaitingStatusLabel({
            id: "w1",
            runtime: "api",
            kind: "approval",
            runId: "r",
            callId: "c",
            tool: "generate_image",
            formId: "a",
            formVersion: 1,
            status: "waiting",
            canResume: false,
        }),
    ).toContain("等待审批确认");
    expect(
        workWaitingStatusLabel({
            id: "w2",
            runtime: "api",
            kind: "form",
            runId: "r",
            callId: "c",
            tool: "present_choices",
            formId: "f",
            formVersion: 1,
            status: "ready",
            canResume: true,
        }),
    ).toContain("答案已提交");
    expect(
        workWaitingStatusLabel(
            {
                id: "w3",
                runtime: "api",
                kind: "form",
                runId: "r",
                callId: "c",
                tool: "present_choices",
                formId: "f",
                formVersion: 1,
                status: "ready",
                canResume: true,
            },
            "rejected",
        ),
    ).toContain("拒绝结果");
    expect(
        workWaitingStatusLabel({
            id: "w4",
            runtime: "api",
            kind: "media_batch",
            runId: "r",
            callId: "c",
            tool: "generate_media_batch",
            formId: "b",
            formVersion: 1,
            status: "waiting",
            canResume: false,
        }),
    ).toContain("等待媒体生成完成");
    expect(
        workWaitingStatusLabel({
            id: "w5",
            runtime: "api",
            kind: "approval",
            runId: "r",
            callId: "c",
            tool: "bridge_submit_job",
            formId: "a",
            formVersion: 1,
            status: "resuming",
            canResume: false,
        }),
    ).toContain("正在恢复");
});
