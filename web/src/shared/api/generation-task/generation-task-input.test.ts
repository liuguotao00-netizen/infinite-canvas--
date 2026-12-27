import { beforeEach, describe, expect, it, vi } from "vitest";

const getMediaBlob = vi.fn();
const uploadMediaFile = vi.fn();

vi.mock("@/shared/media/file-storage", () => ({
    getMediaBlob: (...args: unknown[]) => getMediaBlob(...args),
    uploadMediaFile: (...args: unknown[]) => uploadMediaFile(...args),
}));

import { defaultConfig } from "@/shared/lib/model-config-pure";
import { backendGenerationTaskInput, prepareBackendImageReference, prepareBackendMediaReference, withTaskProvider } from "@/shared/api/generation-task/generation-task-input";

beforeEach(() => {
    getMediaBlob.mockReset();
    uploadMediaFile.mockReset();
});

describe("withTaskProvider（系统渠道单轨）", () => {
    it("任务请求只携带系统渠道字段，不发送本地渠道凭据", () => {
        const config = {
            ...defaultConfig,
            model: "demo-model",
            imageChannelId: "channel-1",
            publicChannels: [{ id: "channel-1", name: "系统渠道", models: ["demo-model"] }],
        };
        const payload = withTaskProvider(config, "demo-model", {
            channelId: "legacy-channel",
            baseUrl: "https://local.example",
            apiKey: "sk-secret",
            secretKey: "secret",
            headers: { Authorization: "Bearer secret" },
            interfaceType: "openai-image",
            prompt: "hello",
        });
        expect(payload.channelId).toBe("channel-1");
        expect(payload.model).toBe("demo-model");
        expect(payload.prompt).toBe("hello");
        expect("baseUrl" in payload).toBe(false);
        expect("apiKey" in payload).toBe(false);
        expect("secretKey" in payload).toBe(false);
        expect("headers" in payload).toBe(false);
        expect("interfaceType" in payload).toBe(false);
        expect(JSON.stringify(payload)).not.toContain("sk-secret");
    });

    it("已持久化参考资源剥离 data URL，任务载荷只保留轻量引用", async () => {
        const preparedImage = await prepareBackendImageReference({
            storageKey: "resource:abc",
            dataUrl: "data:image/png;base64,AAAA",
            url: "data:image/png;base64,AAAA",
        });
        expect(preparedImage).toMatchObject({ storageKey: "resource:abc", dataUrl: "" });
        expect(preparedImage.url).toBeUndefined();
        const preparedVideo = await prepareBackendMediaReference({ storageKey: "resource:vid", dataUrl: "data:video/mp4;base64,BBBB", url: "data:video/mp4;base64,BBBB" });
        expect(preparedVideo).toMatchObject({ storageKey: "resource:vid", dataUrl: "" });
        expect(preparedVideo.url).toBeUndefined();

        const config = {
            ...defaultConfig,
            model: "demo-model",
            videoModel: "demo-model",
            videoChannelId: "channel-1",
            activeChannelId: "channel-1",
            publicChannels: [{ id: "channel-1", name: "系统渠道", models: ["demo-model"] }],
        };
        const body = backendGenerationTaskInput(config, "video", "生成", {
            type: "video",
            refs: {
                references: [{ storageKey: "resource:abc", url: "data:image/png;base64,AAAA" }],
                firstFrame: { storageKey: "resource:frame", dataUrl: "data:image/png;base64,CCCC" },
                videoReferences: [{ storageKey: "resource:vid", url: "data:video/mp4;base64,BBBB" }],
            },
        });
        const serialized = JSON.stringify(body.input);
        expect(serialized).not.toContain("data:image");
        expect(serialized).not.toContain("data:video");
        expect((body.input?.referenceImages as Array<Record<string, unknown>>)[0]).toMatchObject({ storageKey: "resource:abc" });
        expect((body.input?.referenceVideos as Array<Record<string, unknown>>)[0]).toMatchObject({ storageKey: "resource:vid" });
    });

    it("prepareBackendMediaReference 上传本地音视频后完整回填 width/height/durationMs 并透传至任务输入", async () => {
        const videoBlob = new Blob(["video-bytes"], { type: "video/mp4" });
        getMediaBlob.mockResolvedValueOnce(videoBlob);
        uploadMediaFile.mockResolvedValueOnce({
            url: "https://cdn.example/video.mp4",
            storageKey: "resource:video-meta-1",
            bytes: 2048,
            mimeType: "video/mp4",
            width: 1920,
            height: 1080,
            durationMs: 6500,
        });

        const preparedVideo = await prepareBackendMediaReference({
            id: "v1",
            name: "clip.mp4",
            storageKey: "local:video-1",
            url: "blob:http://localhost/local-video",
        });

        expect(preparedVideo).toMatchObject({
            id: "v1",
            name: "clip.mp4",
            storageKey: "resource:video-meta-1",
            dataUrl: "",
            type: "video/mp4",
            bytes: 2048,
            width: 1920,
            height: 1080,
            durationMs: 6500,
        });
        expect(preparedVideo.url).toBeUndefined();

        uploadMediaFile.mockResolvedValueOnce({
            url: "https://cdn.example/audio.mp3",
            storageKey: "resource:audio-meta-1",
            bytes: 1024,
            mimeType: "audio/mpeg",
            durationMs: 4200,
        });

        const preparedAudio = await prepareBackendMediaReference({
            id: "a1",
            name: "voice.mp3",
            dataUrl: "data:audio/mpeg;base64,AAAA",
        });
        expect(preparedAudio).toMatchObject({
            storageKey: "resource:audio-meta-1",
            bytes: 1024,
            type: "audio/mpeg",
            durationMs: 4200,
        });

        const config = {
            ...defaultConfig,
            model: "demo-video-model",
            videoModel: "demo-video-model",
            videoChannelId: "channel-1",
            activeChannelId: "channel-1",
            publicChannels: [{ id: "channel-1", name: "系统渠道", models: ["demo-video-model"] }],
        };
        const body = backendGenerationTaskInput(config, "video", "参考音视频生成", {
            type: "video",
            refs: {
                videoReferences: [preparedVideo],
                audioReferences: [preparedAudio],
            },
        });
        expect((body.input?.referenceVideos as Array<Record<string, unknown>>)[0]).toMatchObject({
            storageKey: "resource:video-meta-1",
            width: 1920,
            height: 1080,
            durationMs: 6500,
        });
        expect((body.input?.referenceAudios as Array<Record<string, unknown>>)[0]).toMatchObject({
            storageKey: "resource:audio-meta-1",
            durationMs: 4200,
        });
    });
});
