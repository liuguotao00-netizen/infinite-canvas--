import assert from "node:assert/strict";
import { describe, expect, test, vi } from "vitest";

import { createGenerationRuntime } from "./generation-runtime";
import {
    classifyGenerationRuntimeStatus,
    generationTaskCompletedStatus,
    generationTaskFailedStatus,
    generationTaskStoppedStatus,
    workbenchLogPollableStatus,
    workbenchLogRuntimeStatus,
    workbenchLogStoppedStatus,
} from "@/shared/lib/generation-task-status";
import { pollTaskUntilTerminal } from "@/shared/lib/task-polling";

// 类型契约引用（确保公开类型持续被消费方/测试引用，避免误删）。


describe("shared/generation-runtime（xstate 唯一生成状态机）", () => {
    test("任务状态统一归约为 loading/success/error/stopped 四态", () => {
        assert.equal(classifyGenerationRuntimeStatus(undefined), "loading");
        assert.equal(classifyGenerationRuntimeStatus("running"), "loading");
        assert.equal(classifyGenerationRuntimeStatus("completed"), "success");
        assert.equal(classifyGenerationRuntimeStatus("FAILED"), "error");
        assert.equal(classifyGenerationRuntimeStatus("cancelled"), "stopped");
        assert.equal(classifyGenerationRuntimeStatus("stopped"), "stopped");

        assert.equal(generationTaskCompletedStatus("succeeded"), true);
        assert.equal(generationTaskFailedStatus("error"), true);
        assert.equal(generationTaskFailedStatus("stopped"), false);
        assert.equal(generationTaskFailedStatus("cancelled"), false);
        assert.equal(generationTaskStoppedStatus("cancelled"), true);
        assert.equal(generationTaskStoppedStatus("stopped"), true);
    });

    test("版本登记与旋转会丢弃旧轮询结果", () => {
        const runtime = createGenerationRuntime();
        const first = runtime.begin("project:node", "task-1");
        assert.equal(first.status, "loading");
        assert.equal(first.version, 1);

        const second = runtime.rotate("project:node");
        assert.equal(second.version, 2);
        assert.equal(runtime.isCurrent("project:node", first.version), false);

        // 旧任务结果不能覆盖新任务。
        assert.equal(runtime.settle("project:node", first.version, { status: "failed", error: "旧错误" }), undefined);
        assert.equal(runtime.get("project:node")?.status, "loading");

        const settled = runtime.settle("project:node", second.version, { status: "failed", error: "上游失败" });
        assert.equal(settled?.status, "error");
        assert.equal(settled?.error, "上游失败");
        assert.equal(runtime.isCurrent("project:node", second.version), true);
    });

    test("已提交成功后错误不会把任务降级", () => {
        const runtime = createGenerationRuntime();
        const entry = runtime.begin("project:node", "task-1");

        assert.equal(runtime.commit("project:node", entry.version, "task-1"), true);
        assert.equal(runtime.get("project:node")?.status, "success");
        assert.equal(runtime.get("project:node")?.acked, true);

        const afterError = runtime.settle("project:node", entry.version, { status: "failed", error: "落盘后的网络错误" });
        assert.equal(afterError?.status, "success");
        assert.equal(afterError?.error, undefined);

        // 非当前版本提交不生效。
        assert.equal(runtime.commit("project:node", entry.version - 1), false);
    });

    test("停止与按任务 ID 结算会推进版本并阻止在途结果", () => {
        const runtime = createGenerationRuntime();
        const entry = runtime.begin("project:node-a", "task-a");
        const stopped = runtime.stop("project:node-a");
        assert.equal(stopped?.status, "stopped");
        assert.equal(stopped?.version, entry.version + 1);
        // 旧版本结算被丢弃。
        assert.equal(runtime.settle("project:node-a", entry.version, { status: "completed" }), undefined);

        const next = runtime.begin("project:node-b", "task-b");
        const settled = runtime.settleTaskId("task-b", { status: "completed", taskId: "task-b" });
        assert.equal(settled?.status, "success");
        assert.equal(settled?.version, next.version);
        assert.equal(runtime.settleTaskId("missing-task", { status: "completed" }), undefined);
    });

    test("track 对同一任务复用版本，任务变化时开启新版本", () => {
        const runtime = createGenerationRuntime();
        const first = runtime.track("project:node", "task-1");
        const duplicate = runtime.track("project:node", "task-1");
        assert.equal(duplicate.version, first.version);

        const rotated = runtime.track("project:node", "task-2");
        assert.equal(rotated.version, first.version + 1);
        assert.equal(runtime.isCurrent("project:node", first.version), false);

        // 终态后再次轮询同一任务会重新开始，避免节点重新 loading 后被旧终态挡住。
        runtime.settle("project:node", rotated.version, { status: "failed", error: "失败" });
        const restarted = runtime.track("project:node", "task-2");
        assert.equal(restarted.version, rotated.version + 1);
        assert.equal(restarted.status, "loading");
    });

    test("无媒体失败任务通过 pollOnce 仍写回终态并停止 loading", async () => {
        const runtime = createGenerationRuntime();
        const applied: string[] = [];
        const outcome = await runtime.pollOnce<void, { id: string; status: string; error?: string }>({
            key: "canvas:node-failed",
            taskId: "task-failed",
            request: undefined,
            taskPort: {
                poll: async () => ({ id: "task-failed", status: "failed", error: "上游失败" }),
                status: (task) => task.status,
            },
            onResult: (task) => { applied.push(`failed:${task.id}`); },
        });
        assert.equal(outcome.status, "error");
        assert.deepEqual(applied, ["failed:task-failed"]);
        // 失败任务没有媒体也不能停留在 loading。
        assert.equal(runtime.get("canvas:node-failed")?.status, "error");
        assert.equal(runtime.get("canvas:node-failed")?.error, "上游失败");
    });

    test("轮询成功先执行落盘副作用再 ACK 锁定 success，后续错误不回退", async () => {
        const runtime = createGenerationRuntime();
        const applied: string[] = [];
        const outcome = await runtime.pollOnce<void, { id: string; status: string }>({
            key: "canvas:node-ok",
            taskId: "task-ok",
            request: undefined,
            taskPort: {
                poll: async () => ({ id: "task-ok", status: "completed" }),
                status: (task) => task.status,
            },
            effectKey: "task-ok:node-ok",
            onResult: async (task) => { applied.push(task.id); },
        });
        assert.equal(outcome.status, "success");
        assert.equal(runtime.get("canvas:node-ok")?.status, "success");
        assert.equal(runtime.get("canvas:node-ok")?.acked, true);
        assert.deepEqual(applied, ["task-ok"]);

        const stale = runtime.settle("canvas:node-ok", 1, { status: "failed", error: "迟到错误" });
        assert.equal(stale?.status, "success");
    });

    test("幂等落盘：同一 effectKey 重复 ACK 只执行一次副作用", async () => {
        const runtime = createGenerationRuntime();
        const entry = runtime.begin("workbench:task", "task-idem");
        const effect = vi.fn(async () => undefined);

        const first = await runtime.ack("workbench:task", entry.version, "task-idem", effect, "effect:1");
        const second = await runtime.ack("workbench:task", entry.version, "task-idem", effect, "effect:1");
        assert.equal(first, true);
        assert.equal(second, true);
        expect(effect).toHaveBeenCalledTimes(1);
        assert.equal(runtime.get("workbench:task")?.status, "success");
    });

    test("取消竞态：stop/cancel 中止在途轮询，迟到结果被丢弃", async () => {
        const runtime = createGenerationRuntime();
        let resolvePoll: (value: { id: string; status: string }) => void = () => undefined;
        const effect = vi.fn();
        const polling = runtime.pollOnce<void, { id: string; status: string }>({
            key: "canvas:node-cancel",
            taskId: "task-cancel",
            request: undefined,
            taskPort: {
                poll: (_request, signal) => new Promise((resolve, reject) => {
                    resolvePoll = resolve;
                    signal.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true });
                }),
                status: (task) => task.status,
            },
            onResult: effect,
        });
        await Promise.resolve();
        const stopped = runtime.cancel("canvas:node-cancel");
        assert.equal(stopped?.status, "stopped");
        resolvePoll({ id: "task-cancel", status: "completed" });
        const outcome = await polling;
        assert.equal(outcome.status, "discarded");
        expect(effect).not.toHaveBeenCalled();
        assert.equal(runtime.get("canvas:node-cancel")?.status, "stopped");
    });

    test("版本旋转后旧任务迟到成功结果不落盘", async () => {
        const runtime = createGenerationRuntime();
        let resolveOld: (value: { id: string; status: string }) => void = () => undefined;
        const effect = vi.fn();
        const oldPolling = runtime.pollOnce<void, { id: string; status: string }>({
            key: "canvas:node-race",
            taskId: "task-old",
            request: undefined,
            taskPort: {
                poll: () => new Promise((resolve) => { resolveOld = resolve; }),
                status: (task) => task.status,
            },
            onResult: effect,
        });
        await Promise.resolve();
        runtime.rotate("canvas:node-race");
        resolveOld({ id: "task-old", status: "completed" });
        const outcome = await oldPolling;
        assert.equal(outcome.status, "discarded");
        expect(effect).not.toHaveBeenCalled();
        assert.equal(runtime.get("canvas:node-race")?.status, "loading");
    });

    test("画布与工作台可共享同一运行时能力（端口与任务轮询解耦）", async () => {
        const canvasPorts = { canvas: { getProjects: () => [] } };
        const canvasRuntime = createGenerationRuntime({ ports: canvasPorts as never });
        const workbenchRuntime = createGenerationRuntime();
        assert.equal(canvasRuntime.ports, canvasPorts);

        const canvasOutcome = await canvasRuntime.pollOnce<void, { id: string; status: string }>({
            key: "canvas:c1",
            taskId: "task-1",
            request: undefined,
            taskPort: { poll: async () => ({ id: "task-1", status: "succeeded" }), status: (task) => task.status },
            onResult: () => undefined,
        });
        const workbenchOutcome = await workbenchRuntime.pollOnce<void, { id: string; status: string }>({
            key: "workbench:w1",
            taskId: "task-2",
            request: undefined,
            taskPort: { poll: async () => ({ id: "task-2", status: "failed" }), status: (task) => task.status },
            onResult: () => undefined,
        });
        assert.equal(canvasOutcome.status, "success");
        assert.equal(workbenchOutcome.status, "error");
        assert.equal(canvasRuntime.get("canvas:c1")?.status, "success");
        assert.equal(workbenchRuntime.get("workbench:w1")?.status, "error");
    });
});

test("beginRun/bindTaskId 复用同一版本，cancel 同时中止提交与轮询控制器", async () => {
    const runtime = createGenerationRuntime();
    const run = runtime.beginRun("canvas:node-run", "client_task");
    const polled = new AbortController();
    const polling = runtime.pollOnce<void, { id: string; status: string }>({
        key: "canvas:node-run",
        taskId: "client_task",
        request: undefined,
        taskPort: {
            poll: (_request, signal) => new Promise((resolve, reject) => {
                polled.signal.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true });
                signal.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true });
            }),
            status: (task) => task.status,
        },
    });
    // 提交返回服务端任务 ID 后绑定不递增版本，后续轮询 track 复用同一版本。
    expect(runtime.bindTaskId("canvas:node-run", run.entry.version, "server_task")).toBe(true);
    expect(runtime.track("canvas:node-run", "server_task").version).toBe(run.entry.version);
    expect(runtime.isPolling("canvas:node-run")).toBe(true);
    // 同一 key 已在轮询时重复触发会被丢弃，由运行时统一维护轮询状态。
    const duplicate = await runtime.pollOnce<void, { id: string; status: string }>({
        key: "canvas:node-run",
        taskId: "server_task",
        request: undefined,
        taskPort: { poll: async () => ({ id: "server_task", status: "running" }), status: (task) => task.status },
    });
    expect(duplicate.status).toBe("discarded");
    const stopped = runtime.cancel("canvas:node-run");
    expect(stopped?.status).toBe("stopped");
    expect(run.controller.signal.aborted).toBe(true);
    expect(runtime.isPolling("canvas:node-run")).toBe(false);
    expect((await polling).status).toBe("discarded");
    expect(polled.signal.aborted).toBe(false);
});

test("轮询进行中结果仍回调 apply 更新实时进度，但不结算终态", async () => {
    const runtime = createGenerationRuntime();
    const applied: string[] = [];
    const outcome = await runtime.pollOnce<void, { id: string; status: string; progress?: number }>({
        key: "canvas:node-progress",
        taskId: "task-progress",
        request: undefined,
        taskPort: {
            poll: async () => ({ id: "task-progress", status: "running", progress: 42 }),
            status: (task) => task.status,
        },
        onResult: (task) => {
            applied.push(`${task.id}:${task.progress}`);
        },
    });
    expect(outcome.status).toBe("loading");
    expect(applied).toEqual(["task-progress:42"]);
    expect(runtime.get("canvas:node-progress")?.status).toBe("loading");
});

test("complete 为画布与工作台提供同一终态结算/幂等 ACK 入口", async () => {
    const runtime = createGenerationRuntime();
    const effect = vi.fn(async () => undefined);
    // 画布式成功结果：apply 落盘后 ACK 锁定 success。
    const canvasEntry = runtime.beginRun("canvas:node-x", "task-x").entry;
    const canvasOutcome = await runtime.complete({
        key: "canvas:node-x",
        version: canvasEntry.version,
        taskId: "task-x",
        result: { id: "task-x", status: "succeeded" },
        status: (result) => result.status,
        effectKey: "task-x:node-x",
        apply: effect,
    });
    expect(canvasOutcome.status).toBe("success");
    expect(effect).toHaveBeenCalledTimes(1);
    expect(runtime.get("canvas:node-x")?.acked).toBe(true);
    // 工作台式失败结果：apply 写回失败日志后结算 error，不锁定 success。
    const workbenchEntry = runtime.beginRun("workbench:log-y", "task-y").entry;
    const workbenchEffect = vi.fn(async () => undefined);
    const workbenchOutcome = await runtime.complete({
        key: "workbench:log-y",
        version: workbenchEntry.version,
        taskId: "task-y",
        result: { id: "task-y", status: "failed", error: "上游失败" },
        status: (result) => result.status,
        apply: workbenchEffect,
    });
    expect(workbenchOutcome.status).toBe("error");
    expect(workbenchEffect).toHaveBeenCalledTimes(1);
    expect(runtime.get("workbench:log-y")?.status).toBe("error");
    expect(runtime.get("workbench:log-y")?.error).toBe("上游失败");
});

test("pollTaskUntilTerminal 统一轮询循环：终态返回、进行中重试、超时/取消明确报错", async () => {
    let calls = 0;
    const terminal = await pollTaskUntilTerminal({
        taskId: "task-poll",
        intervalMs: 1,
        attempts: 4,
        fetchTask: async () => {
            calls += 1;
            return { id: "task-poll", status: calls >= 2 ? "completed" : "running" };
        },
        status: (result) => result.status,
    });
    expect(terminal.status).toBe("completed");
    expect(calls).toBe(2);

    await expect(
        pollTaskUntilTerminal({
            taskId: "task-timeout",
            intervalMs: 1,
            attempts: 2,
            fetchTask: async () => ({ id: "task-timeout", status: "running" }),
            status: (result) => result.status,
        }),
    ).rejects.toThrow("任务轮询超时");

    const controller = new AbortController();
    controller.abort();
    await expect(
        pollTaskUntilTerminal({
            taskId: "task-abort",
            signal: controller.signal,
            fetchTask: async () => {
                throw new Error("不应发起请求");
            },
            status: (result: { status?: string }) => result.status,
        }),
    ).rejects.toMatchObject({ name: "AbortError" });
});

test("claimPoll 由运行时统一占位去重并在停止时中止在途轮询", () => {
    const runtime = createGenerationRuntime();
    runtime.begin("canvas:poll-node", "task-poll-node");
    const controller = runtime.claimPoll("canvas:poll-node");
    expect(controller).not.toBeNull();
    expect(runtime.isPolling("canvas:poll-node")).toBe(true);
    expect(runtime.claimPoll("canvas:poll-node")).toBeNull();

    runtime.stop("canvas:poll-node");
    expect(controller?.signal.aborted).toBe(true);
    runtime.releasePoll("canvas:poll-node", controller!);
    expect(runtime.isPolling("canvas:poll-node")).toBe(false);

    const external = new AbortController();
    const linked = runtime.claimPoll("canvas:linked", external.signal);
    external.abort();
    expect(linked?.signal.aborted).toBe(true);
    runtime.releasePoll("canvas:linked", linked!);
});

test("工作台中文日志状态统一映射到 runtime 四态", () => {
    expect(workbenchLogRuntimeStatus("生成中")).toBe("loading");
    expect(workbenchLogRuntimeStatus("停止中")).toBe("stopped");
    expect(workbenchLogRuntimeStatus("已停止")).toBe("stopped");
    expect(workbenchLogRuntimeStatus("成功")).toBe("success");
    expect(workbenchLogRuntimeStatus("失败")).toBe("error");
    expect(workbenchLogPollableStatus("生成中")).toBe(true);
    expect(workbenchLogPollableStatus("停止中")).toBe(false);
    expect(workbenchLogStoppedStatus("已停止")).toBe(true);
});
