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
import { uploadMediaFile } from "./file-storage";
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
});
