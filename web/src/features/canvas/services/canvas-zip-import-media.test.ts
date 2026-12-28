// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    uploadBlobViaServer: vi.fn(),
    fetchPublicStorageConfig: vi.fn(),
    readImageMeta: vi.fn(),
    mediaStore: new Map<string, Blob>(),
    imageStore: new Map<string, Blob>(),
    accountId: "user-e2e",
}));

// 只 mock 最底层服务端上传 API 与存储配置，完整贯通 importCanvasZipFile -> uploadMediaFile/uploadImage -> autoSyncToCloudResult。
vi.mock("@/shared/media/chunk-upload", () => ({
    uploadBlobViaServer: (...args: unknown[]) => mocks.uploadBlobViaServer(...args),
}));

vi.mock("@/shared/api/storage-config", () => ({
    fetchPublicStorageConfig: () => mocks.fetchPublicStorageConfig(),
    clearPublicStorageConfigCache: vi.fn(),
}));

vi.mock("@/shared/auth/session-snapshot", () => ({
    currentAccountId: () => mocks.accountId,
    getAuthUserSnapshot: () => ({ id: mocks.accountId, role: "user" }),
}));

vi.mock("@/shared/lib/user-scope", () => ({
    getActiveUserScope: () => `user:${mocks.accountId}`,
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
import { createZip } from "@/shared/lib/zip";
import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";
import { importCanvasZipFile } from "./canvas-zip-import";

function makeMediaZip(kind: "video" | "audio"): Promise<Blob> {
    const isVideo = kind === "video";
    const bytes = isVideo ? new Uint8Array([0, 0, 0, 24, 102, 116, 121, 112]) : new Uint8Array([73, 68, 51, 3, 0, 0]);
    const path = isVideo ? "projects/p-media/files/clip.mp4" : "projects/p-media/files/voice.mp3";
    const mimeType = isVideo ? "video/mp4" : "audio/mpeg";
    const storageKey = isVideo ? "resource:old-vid-1" : "resource:old-aud-1";
    const project: CanvasProject = {
        id: "p-media",
        title: isVideo ? "视频画布" : "音频画布",
        createdAt: "2026-01-01T00:00:00.000Z",
        updatedAt: "2026-01-01T00:00:00.000Z",
        nodes: [
            {
                id: "n-media",
                type: isVideo ? CanvasNodeType.Video : CanvasNodeType.Audio,
                title: isVideo ? "视频节点" : "音频节点",
                position: { x: 0, y: 0 },
                width: 420,
                height: 236,
                metadata: { storageKey, content: `/api/resources/${isVideo ? "old-vid-1" : "old-aud-1"}/file` } as never,
            },
        ],
        connections: [],
        chatSessions: [],
        activeChatId: null,
        agentConfig: null,
        autoTitlePending: false,
        backgroundMode: "lines",
        showImageInfo: true,
        viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 280 },
        agentPanel: { open: false, width: 390 },
    };

    return createZip([
        {
            name: "projects.json",
            data: JSON.stringify({
                app: "mfncanvas",
                version: 3,
                exportedAt: "2026-12-28T00:00:00Z",
                projects: [
                    {
                        project,
                        files: [{ storageKey, path, mimeType, bytes: bytes.byteLength }],
                    },
                ],
            }),
        },
        { name: path, data: bytes },
    ]);
}

describe("importCanvasZipFile 非图片媒体真实上传链端到端错误透传 (P0-1)", () => {
    let createObjectUrlSpy: ReturnType<typeof vi.spyOn>;
    let revokeObjectUrlSpy: ReturnType<typeof vi.spyOn>;
    let createElementSpy: ReturnType<typeof vi.spyOn>;

    beforeEach(() => {
        mocks.uploadBlobViaServer.mockReset();
        mocks.fetchPublicStorageConfig.mockReset().mockResolvedValue({ mode: "server_s3" });
        mocks.readImageMeta.mockReset().mockResolvedValue({ width: 320, height: 240, mimeType: "image/png" });
        mocks.mediaStore.clear();
        mocks.imageStore.clear();

        let seq = 0;
        createObjectUrlSpy = vi.spyOn(URL, "createObjectURL").mockImplementation(() => `blob:e2e-${++seq}`);
        revokeObjectUrlSpy = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined);

        const originalCreateElement = document.createElement.bind(document);
        createElementSpy = vi.spyOn(document, "createElement").mockImplementation(((tagName: string, options?: ElementCreationOptions) => {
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
    });

    afterEach(() => {
        createObjectUrlSpy.mockRestore();
        revokeObjectUrlSpy.mockRestore();
        createElementSpy.mockRestore();
    });

    test.each([
        ["video" as const, "HTTP 401 未认证", new ApiError("服务端上传失败", 401, "unauthorized"), /401/],
        ["video" as const, "HTTP 403 禁止上传", new ApiError("Forbidden", 403, "forbidden"), /403|Forbidden/i],
        ["audio" as const, "HTTP 413 体积超限", new ApiError("服务端上传失败", 413, "payload_too_large"), /413/],
        ["audio" as const, "存储配额已满", new ApiError("存储空间配额已满", 403, "storage_quota_exceeded"), /配额/],
    ])("ZIP 内 %s 遇 %s 必中止导入并抛出清晰错误，绝不静默降级", async (kind, _label, error, pattern) => {
        const zip = await makeMediaZip(kind);
        mocks.uploadBlobViaServer.mockRejectedValueOnce(error);

        await expect(importCanvasZipFile(zip)).rejects.toThrow(pattern);
        expect(mocks.uploadBlobViaServer).toHaveBeenCalledTimes(1);
    });

    test("ZIP 内视频遇普通瞬时网络抖动允许降级本地，且云端上传成功时正常重写 resource 键", async () => {
        const zip = await makeMediaZip("video");
        mocks.uploadBlobViaServer.mockRejectedValueOnce(new ApiError("上传连接失败，请检查网络", 0));
        const offlineFallback = await importCanvasZipFile(zip);
        const fallbackMeta = offlineFallback.projects[0]?.nodes[0]?.metadata as Record<string, unknown>;
        expect(String(fallbackMeta.storageKey)).toMatch(/^video:user:user-e2e:/);

        mocks.uploadBlobViaServer.mockResolvedValueOnce({
            id: "res-vid-new",
            storageKey: "resource:res-vid-new",
            url: "/api/resources/res-vid-new/file",
            bytes: 8,
            mimeType: "video/mp4",
        });
        const synced = await importCanvasZipFile(zip);
        const syncedMeta = synced.projects[0]?.nodes[0]?.metadata as Record<string, unknown>;
        expect(syncedMeta.storageKey).toBe("resource:res-vid-new");
        expect(syncedMeta.content).toBe("/api/resources/res-vid-new/file");
    });
});
