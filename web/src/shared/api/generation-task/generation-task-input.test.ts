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

    it("创建仅参考素材样片时透传 videoDraftReferenceOnly，升成片优先使用显式 finalizeResolution", () => {
        const config = {
            ...defaultConfig,
            model: "doubao-seedance-2-5-260628",
            videoModel: "doubao-seedance-2-5-260628",
            videoChannelId: "channel-1",
            activeChannelId: "channel-1",
            vquality: "720p",
            publicChannels: [{ id: "channel-1", name: "系统渠道", models: ["doubao-seedance-2-5-260628"] }],
        };

        const draftBody = backendGenerationTaskInput(config, "video", "生成样片", {
            type: "canvas_video",
            draft: true,
            draftResolution: "480p",
            videoDraftReferenceOnly: true,
            refs: { references: [{ storageKey: "resource:ref-1" }] },
        });
        expect(draftBody.input?.config).toMatchObject({ vquality: "480p" });
        expect("draft" in (draftBody.input?.config as Record<string, unknown>)).toBe(false);
        expect(draftBody.input?.metadata).toMatchObject({
            videoDraft: true,
            videoDraftReferenceOnly: true,
        });

        // 非样片模式不透传 videoDraftReferenceOnly
        const normalBody = backendGenerationTaskInput(config, "video", "正常视频", {
            type: "canvas_video",
            draft: false,
            videoDraftReferenceOnly: true,
        });
        expect((normalBody.input?.metadata as Record<string, unknown>)?.videoDraftReferenceOnly).toBeUndefined();

        // 升成片优先使用显式 finalizeResolution
        const finalizeBody = backendGenerationTaskInput(config, "video", "", {
            type: "canvas_video",
            draftTaskId: "task-draft-1",
            finalizeResolution: "1080p",
        });
        expect(finalizeBody.input?.config).toMatchObject({ vquality: "1080p" });
        expect(finalizeBody.input?.metadata).toMatchObject({ videoDraftSourceTaskId: "task-draft-1" });
    });

    it("逻辑模型创建样片与升成片时 capabilityOptions.vquality 必须与实际 generation.vquality 一致，不残留旧 UI 分辨率", () => {
        const config = {
            ...defaultConfig,
            model: "lm-seedance-25",
            videoModel: "lm-seedance-25",
            vquality: "1080p",
            videoSeconds: "5",
            size: "16:9",
            publicChannels: [
                {
                    id: "managed",
                    name: "前台模型",
                    models: ["lm-seedance-25"],
                    modelCosts: [
                        {
                            model: "lm-seedance-25",
                            capability: "video",
                            logicalModelId: "lm-seedance-25",
                            logicalCapabilitySpec: {
                                options: {
                                    size: { values: ["16:9"] },
                                    videoSeconds: { values: [5, 10] },
                                    vquality: { values: ["480p", "720p", "1080p", "4k"] },
                                },
                            },
                        },
                    ],
                },
            ],
        };

        // 创建 480p 样片：即使 UI config.vquality 为 1080p，capabilityOptions.vquality 也必须为 480p 且不含死字段 draft。
        const draftBody = backendGenerationTaskInput(config, "video", "创建样片", {
            type: "canvas_video",
            draft: true,
            draftResolution: "480p",
        });
        expect(draftBody.logicalModelId).toBe("lm-seedance-25");
        expect(draftBody.input?.config).toMatchObject({ vquality: "480p" });
        expect("draft" in (draftBody.input?.config as Record<string, unknown>)).toBe(false);
        expect(draftBody.input?.capabilityOptions).toMatchObject({ vquality: "480p" });

        // 升成片至 4k：capabilityOptions.vquality 必须与 finalizeResolution=4k 一致，不残留 1080p。
        const finalizeBody = backendGenerationTaskInput(config, "video", "", {
            type: "canvas_video",
            draftTaskId: "task-draft-99",
            finalizeResolution: "4k",
        });
        expect(finalizeBody.input?.config).toMatchObject({ vquality: "4k" });
        expect(finalizeBody.input?.capabilityOptions).toMatchObject({ vquality: "4k" });

        // 创建样片但未传 draftResolution 时，必须清空 generation.vquality 与 capabilityOptions.vquality，绝不残留 UI 1080p。
        const draftWithoutResolution = backendGenerationTaskInput(config, "video", "无预设分辨率样片", {
            type: "canvas_video",
            draft: true,
        });
        expect((draftWithoutResolution.input?.config as Record<string, unknown>).vquality).toBe("");
        expect((draftWithoutResolution.input?.capabilityOptions as Record<string, unknown>).vquality).toBeUndefined();
    });

    it("视频 enhance / user_select 帧率模式传精确整数 fpsBand 时自动写入 metadata.providerOptions[protocol].fps 且不覆盖显式值", () => {
        const protocol = "volcengine-mediakit-enhance-video";
        const enhanceConfig = {
            ...defaultConfig,
            model: "video-enhance-pro",
            videoModel: "video-enhance-pro",
            videoChannelId: "ch-enh",
            activeChannelId: "ch-enh",
            videoMode: "enhance",
            vquality: "1080p",
            fpsBand: "24",
            publicChannels: [
                {
                    id: "ch-enh",
                    name: "增强渠道",
                    models: ["video-enhance-pro"],
                    modelCosts: [
                        {
                            model: "video-enhance-pro",
                            capability: "video",
                            protocol,
                            capabilityConfig: {
                                version: 1,
                                video: {
                                    operations: ["enhance"],
                                    defaultOperation: "enhance",
                                    resolutions: ["1080p", "4k"],
                                    defaultResolution: "1080p",
                                    processing: { fpsPolicy: "user_select", fpsOptions: [24, 30, 60], maxSourceSeconds: 180 },
                                },
                            },
                        },
                    ],
                },
            ],
        };

        // 1. 显式 enhance 模式：将 fpsBand="24" 自动写入 providerOptions[protocol].fps = 24
        const enhanceBody = backendGenerationTaskInput(enhanceConfig, "video", "增强画质", {
            type: "canvas_video",
            refs: { videoReferences: [{ storageKey: "resource:src-v1", durationMs: 5000 }] },
        });
        expect((enhanceBody.input?.metadata as Record<string, unknown>)?.providerOptions).toEqual({
            [protocol]: { fps: 24 },
        });

        // 2. 经通用画布面板未切 videoMode（被推为 reference_to_video）但协议声明 fpsPolicy=user_select 时同样补齐精确 fps
        const inferredBody = backendGenerationTaskInput(
            { ...enhanceConfig, videoMode: "", fpsBand: "60" },
            "video",
            "通用面板增强",
            {
                type: "canvas_video",
                refs: { videoReferences: [{ storageKey: "resource:src-v1", durationMs: 5000 }] },
            },
        );
        expect((inferredBody.input?.metadata as Record<string, unknown>)?.providerOptions).toEqual({
            [protocol]: { fps: 60 },
        });

        // 3. 保留已有 bitrate_level 合并写入 fps，且不篡改调用方原始 taskMetadata 引用
        const existingMeta = { providerOptions: { [protocol]: { bitrate_level: "high" } } };
        const mergedBody = backendGenerationTaskInput(enhanceConfig, "video", "合并码率", {
            type: "canvas_video",
            taskMetadata: existingMeta,
            refs: { videoReferences: [{ storageKey: "resource:src-v1", durationMs: 5000 }] },
        });
        expect((mergedBody.input?.metadata as Record<string, unknown>)?.providerOptions).toEqual({
            [protocol]: { bitrate_level: "high", fps: 24 },
        });
        expect(existingMeta.providerOptions[protocol]).toEqual({ bitrate_level: "high" });

        // 4. 调用方已显式传入 providerOptions[protocol].fps 时不覆盖
        const explicitBody = backendGenerationTaskInput(enhanceConfig, "video", "显式帧率优先", {
            type: "canvas_video",
            taskMetadata: { providerOptions: { [protocol]: { fps: 30 } } },
            refs: { videoReferences: [{ storageKey: "resource:src-v1", durationMs: 5000 }] },
        });
        expect((explicitBody.input?.metadata as Record<string, unknown>)?.providerOptions).toEqual({
            [protocol]: { fps: 30 },
        });

        // 5. 档位字符串（le30）或 keep_source 模型绝不伪造非法 fps
        const bandOnlyBody = backendGenerationTaskInput({ ...enhanceConfig, fpsBand: "le30" }, "video", "档位不注入", {
            type: "canvas_video",
            refs: { videoReferences: [{ storageKey: "resource:src-v1", durationMs: 5000 }] },
        });
        expect((bandOnlyBody.input?.metadata as Record<string, unknown>)?.providerOptions).toBeUndefined();

        const keepSourceConfig = {
            ...enhanceConfig,
            publicChannels: [
                {
                    ...enhanceConfig.publicChannels[0],
                    modelCosts: [
                        {
                            ...enhanceConfig.publicChannels[0].modelCosts[0],
                            capabilityConfig: {
                                version: 1,
                                video: {
                                    operations: ["enhance"],
                                    defaultOperation: "enhance",
                                    resolutions: ["1080p", "4k"],
                                    defaultResolution: "1080p",
                                    processing: { fpsPolicy: "keep_source", maxSourceSeconds: 180 },
                                },
                            },
                        },
                    ],
                },
            ],
        };
        const keepSourceBody = backendGenerationTaskInput(keepSourceConfig, "video", "保持源帧率", {
            type: "canvas_video",
            refs: { videoReferences: [{ storageKey: "resource:src-v1", durationMs: 5000 }] },
        });
        expect((keepSourceBody.input?.metadata as Record<string, unknown>)?.providerOptions).toBeUndefined();
    });
});
