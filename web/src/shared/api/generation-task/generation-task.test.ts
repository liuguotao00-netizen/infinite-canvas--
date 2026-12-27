import { beforeEach, describe, expect, test, vi } from "vitest";

const apiGet = vi.fn();

vi.mock("@/shared/api/client", () => ({
    apiGet: (...args: unknown[]) => apiGet(...args),
    apiPost: vi.fn(),
    apiDelete: vi.fn(),
    requestResponse: vi.fn(),
}));

import { listGenerationTasks, pollGenerationTask } from "./generation-task";

beforeEach(() => {
    apiGet.mockReset();
});

describe("pollGenerationTask 与 listGenerationTasks", () => {
    test("轮询持续回调 onProgress 并在进入终态后返回任务结果", async () => {
        let calls = 0;
        apiGet.mockImplementation(async () => {
            calls += 1;
            if (calls < 3) {
                return {
                    type: "canvas_image",
                    task: { id: "task-poll-1", status: "running", progress: calls * 30 },
                };
            }
            return {
                type: "canvas_image",
                task: { id: "task-poll-1", status: "succeeded", progress: 100 },
            };
        });

        const progressEvents: Array<{ status: string; progress?: number }> = [];
        const finished = await pollGenerationTask("task-poll-1", undefined, {
            attempts: 5,
            intervalMs: 1,
            onProgress: (task) => {
                progressEvents.push({ status: task.status, progress: task.progress });
            },
        });

        expect(finished.task.status).toBe("succeeded");
        expect(calls).toBe(3);
        expect(progressEvents).toEqual([
            { status: "running", progress: 30 },
            { status: "running", progress: 60 },
            { status: "succeeded", progress: 100 },
        ]);
    });

    test("非终态任务超过默认尝试次数后明确超时报错", async () => {
        apiGet.mockResolvedValue({
            type: "canvas_image",
            task: { id: "task-normal-timeout", status: "running" },
        });

        await expect(
            pollGenerationTask("task-normal-timeout", undefined, { attempts: 2, intervalMs: 1 }),
        ).rejects.toThrow("任务轮询超时");
    });

    test("listGenerationTasks 原生透传服务端 projectId/sources/types/activeOnly/status 过滤与取消信号", async () => {
        const controller = new AbortController();
        apiGet.mockResolvedValue([
            { id: "t1", type: "canvas_image", source: "image-workbench", status: "running", projectId: "p1" },
        ]);

        const tasks = await listGenerationTasks(
            {
                limit: 30,
                types: ["canvas_image"],
                sources: ["image-workbench"],
                statuses: ["running", "queued"],
                activeOnly: true,
                projectId: "p1",
            },
            controller.signal,
        );

        expect(tasks.map((task) => task.id)).toEqual(["t1"]);
        expect(apiGet).toHaveBeenCalledWith(
            "/api/v1/tasks",
            {
                type: ["canvas_image"],
                source: ["image-workbench"],
                status: ["running", "queued"],
                activeOnly: true,
                limit: 30,
                projectId: "p1",
            },
            controller.signal,
        );
    });
});
