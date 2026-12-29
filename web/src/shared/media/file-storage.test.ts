// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    uploadBlobViaServer: vi.fn(),
    fetchPublicStorageConfig: vi.fn(),
    readImageMeta: vi.fn(),
    mediaStore: new Map<string, Blob>(),
    imageStore: new Map<string, Blob>(),
    accountId: "user-1",
    authRole: "user",
}));

vi.mock("@/shared/media/chunk-upload", () => ({
    uploadBlobViaServer: (...args: unknown[]) => mocks.uploadBlobViaServer(...args),
}));

vi.mock("@/shared/api/storage-config", () => ({
    fetchPublicStorageConfig: () => mocks.fetchPublicStorageConfig(),
    clearPublicStorageConfigCache: vi.fn(),
}));

vi.mock("@/shared/auth/session-snapshot", () => ({
    currentAccountId: () => mocks.accountId,
    getAuthUserSnapshot: () => (mocks.accountId ? { id: mocks.accountId, role: mocks.authRole } : null),
}));

vi.mock("@/shared/lib/user-scope", () => ({
    getActiveUserScope: () => `user:${mocks.accountId || "guest"}`,
}));

vi.mock("@/shared/lib/image-utils", () => ({
    readImageMeta: (...args: unknown[]) => mocks.readImageMeta(...args),
    detectedImageMime: () => "image/png",
    imageExtension: () => "png",
    imageMime: (mime?: string) => mime || "image/png",
}));

vi.mock("@/shared/media/media-store", async () => {
    const actual = await vi.importActual<typeof import("@/shared/media/media-store")>("@/shared/media/media-store");
    return {
        ...actual,
        mediaBlobStore: {
            getItem: vi.fn(async (key: string) => mocks.mediaStore.get(key) ?? null),
            setItem: vi.fn(async (key: string, blob: Blob) => {
                mocks.mediaStore.set(key, blob);
                return blob;
            }),
            removeItem: vi.fn(async (key: string) => {
                mocks.mediaStore.delete(key);
            }),
            removeItems: vi.fn(async (keys: readonly string[]) => {
                keys.forEach((k) => mocks.mediaStore.delete(k));
            }),
            listKeys: vi.fn(async () => [...mocks.mediaStore.keys()]),
        },
        imageBlobStore: {
            getItem: vi.fn(async (key: string) => mocks.imageStore.get(key) ?? null),
            setItem: vi.fn(async (key: string, blob: Blob) => {
                mocks.imageStore.set(key, blob);
                return blob;
            }),
            removeItem: vi.fn(async (key: string) => {
                mocks.imageStore.delete(key);
            }),
            removeItems: vi.fn(async (keys: readonly string[]) => {
                keys.forEach((k) => mocks.imageStore.delete(k));
            }),
            listKeys: vi.fn(async () => [...mocks.imageStore.keys()]),
        },
    };
});

import { ApiError } from "@/shared/api/client";
import { cleanupUnusedMedia, probeUploadMediaMeta, uploadMediaFile } from "./file-storage";
import { autoSyncToCloud, autoSyncToCloudResult, STORAGE_SYNC_FAILED_EVENT, uploadImage } from "./image-storage";

function stubMediaMetadataProbe() {
    const originalCreateElement = document.createElement.bind(document);
    return vi.spyOn(document, "createElement").mockImplementation(((tagName: string, options?: ElementCreationOptions) => {
        const element = originalCreateElement(tagName, options);
        const lower = tagName.toLowerCase();
        if (lower === "video" || lower === "audio") {
            Object.defineProperty(element, "src", {
                configurable: true,
                set() {
                    queueMicrotask(() => {
                        (element as HTMLMediaElement).onerror?.(new Event("error") as never);
                    });
                },
            });
        }
        return element;
    }) as typeof document.createElement);
}

describe("autoSyncToCloudResult 与 uploadMediaFile / uploadImage 错误透传同构", () => {
    let createObjectUrlSpy: ReturnType<typeof vi.spyOn>;
    let revokeObjectUrlSpy: ReturnType<typeof vi.spyOn>;
    let createElementSpy: ReturnType<typeof vi.spyOn>;

    beforeEach(() => {
        mocks.uploadBlobViaServer.mockReset();
        mocks.fetchPublicStorageConfig.mockReset().mockResolvedValue({ mode: "server_s3" });
        mocks.readImageMeta.mockReset().mockResolvedValue({ width: 320, height: 240, mimeType: "image/png" });
        mocks.mediaStore.clear();
        mocks.imageStore.clear();
        mocks.accountId = "user-1";
        mocks.authRole = "user";

        let seq = 0;
        createObjectUrlSpy = vi.spyOn(URL, "createObjectURL").mockImplementation(() => `blob:test-${++seq}`);
        revokeObjectUrlSpy = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined);
        createElementSpy = stubMediaMetadataProbe();
    });

    afterEach(() => {
        createObjectUrlSpy.mockRestore();
        revokeObjectUrlSpy.mockRestore();
        createElementSpy.mockRestore();
    });

    test("autoSyncToCloudResult 暴露真实 error 且保留 STORAGE_SYNC_FAILED_EVENT，同时 autoSyncToCloud 维持返回 null", async () => {
        const events: string[] = [];
        const onFailed = (event: Event) => events.push((event as CustomEvent<string>).detail);
        window.addEventListener(STORAGE_SYNC_FAILED_EVENT, onFailed);
        try {
            const err = new ApiError("HTTP 401 Unauthorized", 401, "unauthorized");
            const detailed = await autoSyncToCloudResult("sync-err-1", async () => {
                throw err;
            });
            expect(detailed.value).toBeNull();
            expect(detailed.error).toBe(err);
            expect(events).toEqual(["HTTP 401 Unauthorized"]);

            const simple = await autoSyncToCloud("sync-err-2", async () => {
                throw new Error("网络超时");
            });
            expect(simple).toBeNull();
            expect(events).toEqual(["HTTP 401 Unauthorized", "网络超时"]);
        } finally {
            window.removeEventListener(STORAGE_SYNC_FAILED_EVENT, onFailed);
        }
    });

    test("uploadMediaFile 与 uploadImage 对永久错误（配额满/无权限）均直接抛出，不降级落本地", async () => {
        const videoBlob = new File([new Uint8Array([0, 0, 0, 24])], "clip.mp4", { type: "video/mp4" });
        const imgBlob = new File([new Uint8Array([137, 80, 78, 71])], "pic.png", { type: "image/png" });

        mocks.uploadBlobViaServer.mockRejectedValueOnce(new ApiError("存储空间配额已满", 403, "storage_quota_exceeded"));
        await expect(uploadMediaFile(videoBlob, "video")).rejects.toThrow(/配额/);
        expect(mocks.mediaStore.size).toBe(0);

        mocks.uploadBlobViaServer.mockRejectedValueOnce(new ApiError("存储空间配额已满", 403, "storage_quota_exceeded"));
        await expect(uploadImage(imgBlob)).rejects.toThrow(/配额/);
        expect(mocks.imageStore.size).toBe(0);
    });

    test("uploadMediaFile 与 uploadImage 对 401/413/网络失败均真实透传 remoteUploadError 与 remoteUploadStatus 并触发失败事件", async () => {
        const events: string[] = [];
        const onFailed = (event: Event) => events.push((event as CustomEvent<string>).detail);
        window.addEventListener(STORAGE_SYNC_FAILED_EVENT, onFailed);
        try {
            const audioBlob = new File([new Uint8Array([73, 68, 51, 3])], "voice.mp3", { type: "audio/mpeg" });
            const imgBlob = new File([new Uint8Array([137, 80, 78, 71])], "pic.png", { type: "image/png" });

            mocks.uploadBlobViaServer.mockRejectedValueOnce(new ApiError("Payload Too Large", 413, "payload_too_large"));
            const audioUploaded = await uploadMediaFile(audioBlob, "audio");
            expect(audioUploaded.pendingRemoteUpload).toBe(true);
            expect(audioUploaded.remoteUploadError).toBe("Payload Too Large");
            expect(audioUploaded.remoteUploadStatus).toBe(413);
            expect(mocks.mediaStore.has(audioUploaded.storageKey)).toBe(true);

            mocks.uploadBlobViaServer.mockRejectedValueOnce(new ApiError("Unauthorized", 401, "unauthorized"));
            const imgUploaded = await uploadImage(imgBlob);
            expect(imgUploaded.pendingRemoteUpload).toBe(true);
            expect(imgUploaded.remoteUploadError).toBe("Unauthorized");
            expect(imgUploaded.remoteUploadStatus).toBe(401);
            expect(mocks.imageStore.has(imgUploaded.storageKey)).toBe(true);

            expect(events).toEqual(["Payload Too Large", "Unauthorized"]);
        } finally {
            window.removeEventListener(STORAGE_SYNC_FAILED_EVENT, onFailed);
        }
    });

    test("probeUploadMediaMeta 视频探测在成功与超时场景下均执行 pause + removeAttribute('src') + load 硬释放", async () => {
        createElementSpy.mockRestore();
        const originalCreateElement = document.createElement.bind(document);
        const createdVideos: HTMLVideoElement[] = [];
        let mode: "loaded" | "hang" = "loaded";
        createElementSpy = vi.spyOn(document, "createElement").mockImplementation(((tagName: string, options?: ElementCreationOptions) => {
            const element = originalCreateElement(tagName, options);
            if (tagName.toLowerCase() === "video") {
                const video = element as HTMLVideoElement;
                createdVideos.push(video);
                Object.defineProperty(video, "videoWidth", { configurable: true, value: 1920 });
                Object.defineProperty(video, "videoHeight", { configurable: true, value: 1080 });
                Object.defineProperty(video, "duration", { configurable: true, value: 6.4 });
                Object.defineProperty(video, "pause", { configurable: true, value: vi.fn() });
                Object.defineProperty(video, "load", { configurable: true, value: vi.fn() });
                vi.spyOn(video, "removeAttribute");
                Object.defineProperty(video, "src", {
                    configurable: true,
                    set() {
                        if (mode === "loaded") {
                            queueMicrotask(() => {
                                video.onloadedmetadata?.(new Event("loadedmetadata") as never);
                            });
                        }
                    },
                });
            }
            return element;
        }) as typeof document.createElement);

        const videoBlob = new File([new Uint8Array([0, 0, 0, 24])], "demo.mp4", { type: "video/mp4" });
        const loadedMeta = await probeUploadMediaMeta(videoBlob, "blob:loaded");
        expect(loadedMeta).toEqual({ width: 1920, height: 1080, durationMs: 6400 });
        const firstVideo = createdVideos[0]!;
        expect(firstVideo.pause).toHaveBeenCalled();
        expect(firstVideo.removeAttribute).toHaveBeenCalledWith("src");
        expect(firstVideo.load).toHaveBeenCalled();

        // 超时场景：不永久悬挂，15s 后兜底返回并完整硬释放解码器
        vi.useFakeTimers();
        try {
            mode = "hang";
            const pending = probeUploadMediaMeta(videoBlob, "blob:hang");
            vi.advanceTimersByTime(15_000);
            const timeoutMeta = await pending;
            expect(timeoutMeta).toEqual({ width: 1920, height: 1080, durationMs: 6400 });
            const hangVideo = createdVideos[1]!;
            expect(hangVideo.pause).toHaveBeenCalled();
            expect(hangVideo.removeAttribute).toHaveBeenCalledWith("src");
            expect(hangVideo.load).toHaveBeenCalled();
        } finally {
            vi.useRealTimers();
        }
    });

    test("cleanupUnusedMedia 对称收集裸字符串存储键（标准前缀与当前作用域扩展前缀），不误删已引用媒体", async () => {
        mocks.mediaStore.set("video:user:user-1:bare-video", new Blob(["v"]));
        mocks.mediaStore.set("audio:user:user-1:bare-audio", new Blob(["a"]));
        mocks.mediaStore.set("file:user:user-1:bare-file", new Blob(["f"]));
        mocks.mediaStore.set("image:user:user-1:bare-image", new Blob(["i"]));
        mocks.mediaStore.set("asset-video:user:user-1:bare-scoped", new Blob(["av"]));
        mocks.mediaStore.set("video:user:user-1:obj-used", new Blob(["o"]));
        mocks.mediaStore.set("video:user:user-1:orphan-stale", new Blob(["stale"]));
        mocks.mediaStore.set("video:user:user-2:other-scope", new Blob(["other"]));

        await cleanupUnusedMedia({
            rawKeys: [
                "video:user:user-1:bare-video",
                "audio:user:user-1:bare-audio",
                "file:user:user-1:bare-file",
                "image:user:user-1:bare-image",
                "asset-video:user:user-1:bare-scoped",
                "https://cdn.example/video:user:user-1:orphan-stale",
                "描述文案: video:user:user-1:orphan-stale",
            ],
            nested: {
                node: { storageKey: "video:user:user-1:obj-used" },
            },
        });

        expect(mocks.mediaStore.has("video:user:user-1:bare-video")).toBe(true);
        expect(mocks.mediaStore.has("audio:user:user-1:bare-audio")).toBe(true);
        expect(mocks.mediaStore.has("file:user:user-1:bare-file")).toBe(true);
        expect(mocks.mediaStore.has("image:user:user-1:bare-image")).toBe(true);
        expect(mocks.mediaStore.has("asset-video:user:user-1:bare-scoped")).toBe(true);
        expect(mocks.mediaStore.has("video:user:user-1:obj-used")).toBe(true);
        expect(mocks.mediaStore.has("video:user:user-2:other-scope")).toBe(true);
        expect(mocks.mediaStore.has("video:user:user-1:orphan-stale")).toBe(false);
    });
});
