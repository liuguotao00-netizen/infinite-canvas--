import { beforeEach, expect, test, vi } from "vitest";

const runCanvasTextTask = vi.hoisted(() => vi.fn());
const uploadImage = vi.hoisted(() => vi.fn());
const getImageBlob = vi.hoisted(() => vi.fn());
const uploadMediaFile = vi.hoisted(() => vi.fn());
const getMediaBlob = vi.hoisted(() => vi.fn());

vi.mock("@/shared/api/generation-task/generation-task", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/generation-task/generation-task")>("@/shared/api/generation-task/generation-task");
    return { ...actual, runCanvasTextTask };
});
vi.mock("@/shared/media/image-storage", async () => {
    const actual = await vi.importActual<typeof import("@/shared/media/image-storage")>("@/shared/media/image-storage");
    return { ...actual, uploadImage, getImageBlob };
});
vi.mock("@/shared/media/file-storage", async () => {
    const actual = await vi.importActual<typeof import("@/shared/media/file-storage")>("@/shared/media/file-storage");
    return { ...actual, uploadMediaFile, getMediaBlob };
});

import { requestImageQuestion, type ChatCompletionMessage } from "./image";
import { defaultConfig } from "@/shared/lib/model-config-pure";

function mediaParts(messages: unknown[]) {
    const user = (messages as ChatCompletionMessage[]).find((message) => message.role === "user");
    const content = user?.content;
    return Array.isArray(content) ? content : [];
}

beforeEach(() => {
    runCanvasTextTask.mockReset();
    runCanvasTextTask.mockResolvedValue({ id: "text-task", text: "完成" });
    uploadImage.mockReset();
    uploadImage.mockResolvedValue({ url: "/api/resources/new-image/file", storageKey: "resource:new-image", mimeType: "image/png", bytes: 3 });
    getImageBlob.mockReset();
    uploadMediaFile.mockReset();
    getMediaBlob.mockReset();
});

test("文本消息正文与视频说明分开，参考媒体由请求层只组装一次", async () => {
    const messages: ChatCompletionMessage[] = [
        {
            role: "user",
            content: [
                { type: "text", text: "请根据参考生成" },
                { type: "text", text: "[参考视频] demo.mp4" },
            ],
        },
    ];
    const referenceImages = [
        { id: "local", name: "local.png", type: "image/png", dataUrl: "data:image/png;base64,QUJD" },
        { id: "existing", name: "existing.png", type: "image/png", dataUrl: "", storageKey: "resource:existing" },
        { id: "duplicate", name: "existing-copy.png", type: "image/png", dataUrl: "", storageKey: "resource:existing" },
    ];
    const referenceVideos = [{ id: "video", name: "demo.mp4", type: "video/mp4", url: "", storageKey: "resource:video" }];

    await requestImageQuestion(defaultConfig, messages, () => {}, undefined, { referenceImages, referenceVideos });

    const sent = runCanvasTextTask.mock.calls[0][0].messages as ChatCompletionMessage[];
    const parts = mediaParts(sent);
    const textParts = parts.filter((part) => part.type === "text");
    const imageParts = parts.filter((part) => part.type === "image_url");
    const videoParts = parts.filter((part) => part.type === "video_url");
    expect(textParts.map((part) => ("text" in part ? part.text : ""))).toEqual(["请根据参考生成", "[参考视频] demo.mp4"]);
    expect(imageParts).toEqual([
        { type: "image_url", image_url: { url: "", storageKey: "resource:new-image" } },
        { type: "image_url", image_url: { url: "", storageKey: "resource:existing" } },
    ]);
    expect(videoParts).toEqual([{ type: "video_url", video_url: { url: "", storageKey: "resource:video" } }]);
    const serialized = JSON.stringify(sent);
    expect(serialized).not.toContain("data:image/png;base64,QUJD");
    expect(uploadImage).toHaveBeenCalledTimes(1);
});

test("已有历史消息包含同一资源时不重复追加媒体 part", async () => {
    const messages: ChatCompletionMessage[] = [
        {
            role: "user",
            content: [
                { type: "text", text: "已有图片" },
                { type: "image_url", image_url: { url: "", storageKey: "resource:existing" } },
            ],
        },
    ];
    await requestImageQuestion(defaultConfig, messages, () => {}, undefined, {
        referenceImages: [{ url: "", dataUrl: "", storageKey: "resource:existing" }],
    });
    const parts = mediaParts(runCanvasTextTask.mock.calls[0][0].messages);
    expect(parts.filter((part) => part.type === "image_url")).toHaveLength(1);
});

test("文本任务错误保留可重试与错误码信息到上层 UI", async () => {
    const failure = Object.assign(new Error("文本模型输出被截断或未完整返回"), { code: "output_incomplete", retryable: false });
    runCanvasTextTask.mockRejectedValueOnce(failure);
    await expect(requestImageQuestion(defaultConfig, [{ role: "user", content: "生成" }], () => {})).rejects.toMatchObject({
        message: "文本模型输出被截断或未完整返回",
        code: "output_incomplete",
        retryable: false,
    });
});
