
import { beforeEach, expect, test, vi } from "vitest";

const listUnifiedTasks = vi.fn();
const getGenerationTask = vi.fn();

vi.mock("@/shared/api/generation-task/generation-task", () => ({
    listGenerationTasks: (...args: unknown[]) => listUnifiedTasks(...args),
    getGenerationTask: (...args: unknown[]) => getGenerationTask(...args),
}));

import { listGenerationTasks, queryGenerationTask } from "./task-center";

beforeEach(() => {
    listUnifiedTasks.mockReset();
    getGenerationTask.mockReset();
});

test("listGenerationTasks 透传服务端 projectId/activeOnly/status 过滤与取消信号，不做客户端截断过滤", async () => {
    const controller = new AbortController();
    listUnifiedTasks.mockResolvedValue([
        { id: "t1", type: "canvas_image", status: "running", projectId: "p1", createdAt: "2026-01-01" },
    ]);

    const tasks = await listGenerationTasks(30, { projectId: "p1", activeOnly: true, statuses: ["running", "queued"] }, controller.signal);

    expect(tasks.map((task) => task.id)).toEqual(["t1"]);
    expect(listUnifiedTasks).toHaveBeenCalledWith(
        expect.objectContaining({ limit: 30, projectId: "p1", activeOnly: true, statuses: ["running", "queued"] }),
        controller.signal,
    );
});

test("listGenerationTasks 普通列表不附带 activeOnly/status 参数", async () => {
    listUnifiedTasks.mockResolvedValue([]);
    await listGenerationTasks(20, { projectId: "p1" });
    expect(listUnifiedTasks).toHaveBeenCalledWith(expect.objectContaining({ limit: 20, projectId: "p1" }), undefined);
    const params = listUnifiedTasks.mock.calls[0]?.[0] as Record<string, unknown>;
    expect("activeOnly" in params).toBe(false);
    expect("statuses" in params).toBe(false);
});

test("queryGenerationTask 透传 AbortSignal", async () => {
    const controller = new AbortController();
    getGenerationTask.mockResolvedValue({ task: { id: "t1", type: "canvas_image", status: "running", projectId: "p1", createdAt: "2026-01-01" } });

    const task = await queryGenerationTask("t1", { signal: controller.signal });

    expect(task.id).toBe("t1");
    expect(task.projectId).toBe("p1");
    expect(getGenerationTask).toHaveBeenCalledWith("t1", controller.signal);
});
