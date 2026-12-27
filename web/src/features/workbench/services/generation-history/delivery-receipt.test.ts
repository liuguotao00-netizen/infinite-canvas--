import { expect, test, vi } from "vitest";

vi.mock("@/shared/lib/scoped-idb-store", () => ({
    createScopedIdbStore: () => ({
        getItem: async () => null,
        setItem: async (_key: string, value: unknown) => value,
        keys: async () => [],
        iterate: async () => undefined,
        removeItem: async () => undefined,
        clear: async () => undefined,
    }),
}));

import type { CanvasImageTask } from "@/shared/api/image";
import { imageLogFromTask } from "./image-history";
import type { GenerationLog } from "./image-workbench-types";
import { videoFromTaskResponse } from "./video-history-merge";

function baseLog(): GenerationLog {
    return {
        id: "log-1",
        createdAt: 1,
        title: "测试生图",
        prompt: "一只猫",
        time: "12:00",
        model: "image-model",
        config: { model: "image-model", imageModel: "image-model", activeChannelId: "", imageChannelId: "", quality: "auto", size: "1024x1024", count: "1" },
        references: [],
        durationMs: 0,
        successCount: 0,
        failCount: 0,
        imageCount: 0,
        size: "1024x1024",
        quality: "auto",
        status: "生成中",
        images: [],
        thumbnails: [],
        errors: [],
        categoryIds: [],
    };
}

test("工作台图片任务写回结果附带稳定交付回执，重放得到同一回执键", () => {
    const task: CanvasImageTask = {
        id: "image-task-1",
        status: "completed",
        url: "https://cdn.example/image.png?sig=one",
        imageStorage: [{ url: "https://cdn.example/image.png?sig=one", storageKey: "resource:img-1", width: 1024, height: 1024, bytes: 128, mimeType: "image/png" }],
        startedAt: new Date().toISOString(),
    };
    const first = imageLogFromTask(baseLog(), task);
    const replay = imageLogFromTask(baseLog(), { ...task, url: "https://cdn.example/image.png?sig=two", imageStorage: [{ ...task.imageStorage![0]!, url: "https://cdn.example/image.png?sig=two" }] });
    expect(first.status).toBe("成功");
    expect(replay.status).toBe("成功");
    const firstReceipt = first.images[0].deliveryReceipt;
    expect(firstReceipt).toMatchObject({
        sourceKind: "task",
        taskId: "image-task-1",
        outputIndex: 0,
        targetNodeId: "workbench:log-1",
        intent: "asset-only",
        resourceKey: "resource:img-1",
    });
    expect(replay.images[0].deliveryReceipt?.receiptKey).toBe(firstReceipt?.receiptKey);
});

test("工作台视频任务写回结果附带交付回执并按稳定资源身份去重", () => {
    const first = videoFromTaskResponse({ id: "video-task-1", status: "completed", url: "https://cdn.example/video.mp4?token=a", storageKey: "resource:video-1", size: "1280x720" }, 5_000);
    const replay = videoFromTaskResponse({ id: "video-task-1", status: "completed", url: "https://cdn.example/video.mp4?token=b", storageKey: "resource:video-1", size: "1280x720" }, 5_000);
    expect(first.deliveryReceipt).toMatchObject({
        sourceKind: "task",
        taskId: "video-task-1",
        outputIndex: 0,
        targetNodeId: "workbench:video:video-task-1",
        intent: "asset-only",
        resourceKey: "resource:video-1",
    });
    expect(replay.deliveryReceipt?.receiptKey).toBe(first.deliveryReceipt?.receiptKey);
});
