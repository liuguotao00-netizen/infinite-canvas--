import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    uploadImage: vi.fn(),
    uploadMediaFile: vi.fn(),
    scope: "user-current",
}));

vi.mock("@/shared/media/image-storage", () => ({
    uploadImage: mocks.uploadImage,
}));
vi.mock("@/shared/media/file-storage", () => ({
    uploadMediaFile: mocks.uploadMediaFile,
}));
vi.mock("@/shared/lib/user-scope", () => ({
    getActiveUserScope: () => mocks.scope,
}));

import { createZip } from "@/shared/lib/zip";
import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";
import { importCanvasZipFile } from "./canvas-zip-import";

function baseProject(id: string, nodes: CanvasProject["nodes"], extra: Partial<CanvasProject> = {}): CanvasProject {
    return {
        id,
        title: `画布-${id}`,
        revision: 99,
        remoteContentHash: "stale-hash",
        createdAt: "2026-01-01T00:00:00.000Z",
        updatedAt: "2026-01-01T00:00:00.000Z",
        nodes,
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
        ...extra,
    };
}

beforeEach(() => {
    mocks.scope = "user-current";
    mocks.uploadImage.mockReset();
    mocks.uploadMediaFile.mockReset();
});

describe("importCanvasZipFile", () => {
    test("重传云端与本地媒体为当前账号新资源，递归重写全部引用并彻底清洗跨账号与运行态脏字段", async () => {
        const imgBytes = new Uint8Array([137, 80, 78, 71]);
        const audBytes = new Uint8Array([73, 68, 51, 3]);
        const p1 = baseProject(
            "p-old-1",
            [
                {
                    id: "node-img",
                    type: CanvasNodeType.Image,
                    title: "跨账号图片",
                    position: { x: 0, y: 0 },
                    width: 420,
                    height: 236,
                    metadata: {
                        storageKey: "resource:old-img-1",
                        content: "/api/resources/old-img-1/file",
                        previewContent: "blob:https://old.example/stale-preview",
                        assetId: "old-account-asset-1",
                        status: "loading",
                        fileUploadProgress: 70,
                        progress: 50,
                        taskId: "old-task-1",
                        taskStatus: "running",
                        clientTaskId: "old-client-task",
                        deliveryReceipt: {
                            receiptKey: "r-old",
                            sourceKind: "task",
                            outputIndex: 0,
                            targetNodeId: "node-img",
                            intent: "replace",
                            createdAt: "2026-01-01T00:00:00Z",
                        },
                        generationFailure: { code: "SENSITIVE" },
                        mediaVersions: [
                            {
                                id: "v1",
                                kind: "image",
                                createdAt: "2026-01-01T00:00:00Z",
                                media: {
                                    storageKey: "resource:old-img-1",
                                    content: "/api/resources/old-img-1/file",
                                    previewContent: "",
                                    assetId: "old-version-asset",
                                },
                            },
                        ],
                        referenceImages: [
                            {
                                id: "ref-1",
                                name: "参考图",
                                type: "image/png",
                                storageKey: "resource:old-img-1",
                                dataUrl: "blob:stale",
                                url: "/api/resources/old-img-1/file",
                                assetId: "old-ref-asset",
                            },
                        ],
                        inputSnapshot: {
                            fingerprint: "fp-1",
                            prompt: "cat",
                            entries: [
                                { role: "reference", order: 0, kind: "image", resourceId: "old-img-1", resolution: "snapshot" },
                            ],
                        },
                    } as never,
                },
                {
                    id: "node-audio",
                    type: CanvasNodeType.Audio,
                    title: "配音",
                    position: { x: 500, y: 0 },
                    width: 340,
                    height: 160,
                    metadata: {
                        storageKey: "resource:old-aud-1",
                        content: "",
                        status: "stopping",
                        error: "上次失败",
                    } as never,
                },
                {
                    id: "node-orphan",
                    type: CanvasNodeType.Image,
                    title: "未打包孤立断链节点",
                    position: { x: 900, y: 0 },
                    width: 420,
                    height: 236,
                    metadata: {
                        storageKey: "resource:unpacked-orphan-999",
                        content: "/api/resources/unpacked-orphan-999/file",
                        previewContent: "/api/resources/unpacked-orphan-999/file",
                        assetId: "orphan-asset",
                        status: "running",
                    } as never,
                },
            ],
            {
                connectionStyle: null as never,
                chatSessions: [
                    {
                        id: "chat-1",
                        title: "历史对话",
                        provider: "codex",
                        codexThreadId: "thread-old",
                        codexServiceId: "svc-old",
                        messages: [
                            {
                                id: "m1",
                                role: "user",
                                content: "看看图",
                                images: [
                                    {
                                        id: "ci-1",
                                        storageKey: "resource:old-img-1",
                                        url: "/api/resources/old-img-1/file",
                                        assetId: "old-chat-asset",
                                    },
                                ],
                            },
                        ],
                    } as never,
                ],
            },
        );
        // 第二个画布共享同一个 resource:old-img-1
        const p2 = baseProject("p-old-2", [
            {
                id: "node-shared",
                type: CanvasNodeType.Image,
                title: "共享图片",
                position: { x: 0, y: 0 },
                width: 420,
                height: 236,
                metadata: {
                    storageKey: "resource:old-img-1",
                    content: "/api/resources/old-img-1/file",
                    assetId: "old-account-asset-2",
                } as never,
            },
        ]);

        const manifest = {
            app: "mfncanvas",
            version: 3,
            exportedAt: "2026-12-28T00:00:00Z",
            projects: [
                {
                    project: p1,
                    files: [
                        { storageKey: "resource:old-img-1", path: "projects/p-old-1/files/resource_old-img-1.png", mimeType: "image/png", bytes: imgBytes.byteLength },
                        { storageKey: "resource:old-aud-1", path: "projects/p-old-1/files/resource_old-aud-1.mp3", mimeType: "audio/mpeg", bytes: audBytes.byteLength },
                    ],
                },
                {
                    project: p2,
                    files: [
                        { storageKey: "resource:old-img-1", path: "projects/p-old-2/files/resource_old-img-1.png", mimeType: "image/png", bytes: imgBytes.byteLength },
                    ],
                },
            ],
        };
        const zip = await createZip([
            { name: "projects.json", data: JSON.stringify(manifest) },
            { name: "projects/p-old-1/files/resource_old-img-1.png", data: imgBytes },
            { name: "projects/p-old-1/files/resource_old-aud-1.mp3", data: audBytes },
            { name: "projects/p-old-2/files/resource_old-img-1.png", data: imgBytes },
        ]);

        mocks.uploadImage.mockResolvedValueOnce({
            storageKey: "resource:new-img-99",
            url: "/api/resources/new-img-99/file",
            width: 100,
            height: 100,
            bytes: imgBytes.byteLength,
            mimeType: "image/png",
        });
        mocks.uploadMediaFile.mockResolvedValueOnce({
            storageKey: "resource:new-aud-88",
            url: "/api/resources/new-aud-88/file",
            bytes: audBytes.byteLength,
            mimeType: "audio/mpeg",
        });

        const result = await importCanvasZipFile(zip);

        // 共享资源去重仅上传一次，音频自动走 uploadMediaFile("audio")
        expect(mocks.uploadImage).toHaveBeenCalledTimes(1);
        expect(mocks.uploadMediaFile).toHaveBeenCalledTimes(1);
        expect(mocks.uploadMediaFile.mock.calls[0]?.[1]).toBe("audio");
        expect(result.uploadedFiles).toBe(2);
        expect(result.projects).toHaveLength(2);

        const imported1 = result.projects[0]!;
        expect(imported1.revision).toBeUndefined();
        expect(imported1.remoteContentHash).toBeUndefined();
        expect(Object.prototype.hasOwnProperty.call(imported1, "connectionStyle")).toBe(false);

        const imgMeta = imported1.nodes[0]?.metadata as Record<string, unknown>;
        expect(imgMeta.storageKey).toBe("resource:new-img-99");
        expect(imgMeta.content).toBe("/api/resources/new-img-99/file");
        expect(imgMeta.previewContent).toBe("/api/resources/new-img-99/file");
        expect(imgMeta.assetId).toBeUndefined();
        expect(imgMeta.status).toBe("success");
        expect(imgMeta.fileUploadProgress).toBeUndefined();
        expect(imgMeta.progress).toBeUndefined();
        expect(imgMeta.taskId).toBeUndefined();
        expect(imgMeta.taskStatus).toBeUndefined();
        expect(imgMeta.clientTaskId).toBeUndefined();
        expect(imgMeta.deliveryReceipt).toBeUndefined();
        expect(imgMeta.generationFailure).toBeUndefined();

        const versions = imgMeta.mediaVersions as Array<{ media: Record<string, unknown> }>;
        expect(versions[0]?.media.storageKey).toBe("resource:new-img-99");
        expect(versions[0]?.media.content).toBe("/api/resources/new-img-99/file");
        expect(versions[0]?.media.previewContent).toBe("/api/resources/new-img-99/file");
        expect(versions[0]?.media.assetId).toBeUndefined();

        const refs = imgMeta.referenceImages as Array<Record<string, unknown>>;
        expect(refs[0]?.storageKey).toBe("resource:new-img-99");
        expect(refs[0]?.dataUrl).toBe("/api/resources/new-img-99/file");
        expect(refs[0]?.url).toBe("/api/resources/new-img-99/file");
        expect(refs[0]?.assetId).toBeUndefined();

        const snapshot = imgMeta.inputSnapshot as { entries: Array<{ resourceId?: string }> };
        expect(snapshot.entries[0]?.resourceId).toBe("new-img-99");

        const audMeta = imported1.nodes[1]?.metadata as Record<string, unknown>;
        expect(audMeta.storageKey).toBe("resource:new-aud-88");
        expect(audMeta.content).toBe("/api/resources/new-aud-88/file");
        expect(audMeta.status).toBe("success");
        expect(audMeta.error).toBeUndefined();

        // 孤立未打包的旧账号 resource: 断链已彻底剥离，状态复位为 idle
        const orphanMeta = imported1.nodes[2]?.metadata as Record<string, unknown>;
        expect(orphanMeta.storageKey).toBeUndefined();
        expect(orphanMeta.content).toBeUndefined();
        expect(orphanMeta.previewContent).toBeUndefined();
        expect(orphanMeta.assetId).toBeUndefined();
        expect(orphanMeta.status).toBe("idle");

        // 会话附件也被重写并剥离旧 assetId 与 codexThreadId
        const chatSession = imported1.chatSessions[0] as unknown as { codexThreadId?: string; messages: Array<{ images: Array<Record<string, unknown>> }> };
        expect(chatSession.codexThreadId).toBeUndefined();
        expect(chatSession.messages[0]?.images[0]?.storageKey).toBe("resource:new-img-99");
        expect(chatSession.messages[0]?.images[0]?.url).toBe("/api/resources/new-img-99/file");
        expect(chatSession.messages[0]?.images[0]?.assetId).toBeUndefined();

        // 第二个共享资源的画布同样重写为新资源键并清除旧 assetId
        const sharedMeta = result.projects[1]?.nodes[0]?.metadata as Record<string, unknown>;
        expect(sharedMeta.storageKey).toBe("resource:new-img-99");
        expect(sharedMeta.content).toBe("/api/resources/new-img-99/file");
        expect(sharedMeta.assetId).toBeUndefined();
    });

    test("离线/未开云存储时降级落入当前账号 scope 本地键并重写引用", async () => {
        const imgBytes = new Uint8Array([1, 2, 3]);
        const p = baseProject("p-offline", [
            {
                id: "n1",
                type: CanvasNodeType.Image,
                title: "离线图",
                position: { x: 0, y: 0 },
                width: 200,
                height: 200,
                metadata: { storageKey: "image:old-user:abc", content: "blob:old", assetId: "old-a" } as never,
            },
        ]);
        const zip = await createZip([
            {
                name: "projects.json",
                data: JSON.stringify({
                    app: "mfncanvas",
                    version: 3,
                    exportedAt: "2026-12-28T00:00:00Z",
                    projects: [
                        {
                            project: p,
                            files: [{ storageKey: "image:old-user:abc", path: "projects/p-offline/files/img.png", mimeType: "image/png", bytes: 3 }],
                        },
                    ],
                }),
            },
            { name: "projects/p-offline/files/img.png", data: imgBytes },
        ]);

        mocks.uploadImage.mockResolvedValueOnce({
            storageKey: "image:user-current:local-new",
            url: "blob:local-new",
            width: 200,
            height: 200,
            bytes: 3,
            mimeType: "image/png",
        });

        const result = await importCanvasZipFile(zip);
        const meta = result.projects[0]?.nodes[0]?.metadata as Record<string, unknown>;
        expect(meta.storageKey).toBe("image:user-current:local-new");
        expect(meta.content).toBe("blob:local-new");
        expect(meta.assetId).toBeUndefined();
    });

    test("遇到 401 或存储配额满等致命错误时显式抛出中止导入，绝不产出半残画布", async () => {
        const imgBytes = new Uint8Array([1, 2, 3]);
        const p = baseProject("p-quota", [
            {
                id: "n1",
                type: CanvasNodeType.Image,
                title: "图",
                position: { x: 0, y: 0 },
                width: 100,
                height: 100,
                metadata: { storageKey: "resource:old-1" } as never,
            },
        ]);
        const zip = await createZip([
            {
                name: "projects.json",
                data: JSON.stringify({
                    app: "mfncanvas",
                    version: 3,
                    exportedAt: "2026-12-28T00:00:00Z",
                    projects: [
                        {
                            project: p,
                            files: [{ storageKey: "resource:old-1", path: "projects/p-quota/files/img.png", mimeType: "image/png", bytes: 3 }],
                        },
                    ],
                }),
            },
            { name: "projects/p-quota/files/img.png", data: imgBytes },
        ]);

        mocks.uploadImage.mockRejectedValueOnce(new Error("存储空间配额已满"));
        await expect(importCanvasZipFile(zip)).rejects.toThrow(/配额/);

        mocks.uploadImage.mockResolvedValueOnce({
            storageKey: "image:user-current:fallback",
            url: "blob:fallback",
            width: 100,
            height: 100,
            bytes: 3,
            mimeType: "image/png",
            pendingRemoteUpload: true,
            remoteUploadError: "HTTP 401 Unauthorized",
        });
        await expect(importCanvasZipFile(zip)).rejects.toThrow(/401/);
    });

    test("后台无关上传派发全局 STORAGE_SYNC_FAILED_EVENT 时绝不误杀正在进行的 ZIP 导入", async () => {
        const imgBytes = new Uint8Array([1, 2, 3]);
        const p = baseProject("p-isolated", [
            {
                id: "n1",
                type: CanvasNodeType.Image,
                title: "正常导入图",
                position: { x: 0, y: 0 },
                width: 100,
                height: 100,
                metadata: { storageKey: "resource:old-iso-1" } as never,
            },
        ]);
        const zip = await createZip([
            {
                name: "projects.json",
                data: JSON.stringify({
                    app: "mfncanvas",
                    version: 3,
                    exportedAt: "2026-12-28T00:00:00Z",
                    projects: [
                        {
                            project: p,
                            files: [{ storageKey: "resource:old-iso-1", path: "projects/p-isolated/files/img.png", mimeType: "image/png", bytes: 3 }],
                        },
                    ],
                }),
            },
            { name: "projects/p-isolated/files/img.png", data: imgBytes },
        ]);

        mocks.uploadImage.mockImplementationOnce(async () => {
            // 模拟后台另一个上传任务向全局 window 广播致命同步失败事件
            if (typeof window !== "undefined") {
                window.dispatchEvent(new CustomEvent("mfncanvas:storage-sync-failed", { detail: "HTTP 401 Unauthorized" }));
            }
            return {
                storageKey: "resource:new-iso-1",
                url: "/api/resources/new-iso-1/file",
                width: 100,
                height: 100,
                bytes: 3,
                mimeType: "image/png",
            };
        });

        const result = await importCanvasZipFile(zip);
        expect(result.uploadedFiles).toBe(1);
        expect((result.projects[0]?.nodes[0]?.metadata as Record<string, unknown>).storageKey).toBe("resource:new-iso-1");
    });

    test("重写 metadata.mask 与 metadata.references 为新账号存储键、剥离未打包跨账号断链并联动清理悬空 edit 及全部 videoDraft* 瞬态", async () => {
        const imgBytes = new Uint8Array([137, 80, 78, 71]);
        const p = baseProject("p-mask-draft", [
            {
                id: "node-edit-packed",
                type: CanvasNodeType.Image,
                title: "完整打包的区域编辑图",
                position: { x: 0, y: 0 },
                width: 300,
                height: 300,
                metadata: {
                    storageKey: "resource:old-main",
                    content: "/api/resources/old-main/file",
                    generationType: "edit",
                    mask: "resource:old-mask",
                    references: [
                        "resource:old-ref",
                        "image:other-user:unpacked-local-ref",
                        "resource:unpacked-cross-account-ref",
                        "https://public.example.com/keep.png",
                    ],
                    mediaVersions: [
                        {
                            id: "v-mask",
                            number: 1,
                            createdAt: "2026-01-01T00:00:00.000Z",
                            source: "generate",
                            media: { storageKey: "resource:old-main", content: "/api/resources/old-main/file" },
                            generation: {
                                mask: "resource:old-mask",
                                references: ["/api/resources/old-ref/file", "resource:unpacked-version-ref"],
                            },
                        },
                    ],
                } as never,
            },
            {
                id: "node-edit-orphaned",
                type: CanvasNodeType.Image,
                title: "跨账号未打包参考与蒙版",
                position: { x: 360, y: 0 },
                width: 300,
                height: 300,
                metadata: {
                    storageKey: "resource:old-main",
                    content: "/api/resources/old-main/file",
                    generationType: "edit",
                    mask: "resource:unpacked-old-mask",
                    references: ["resource:unpacked-old-ref", "image:other-user:stale-local", "blob:https://old.example/x"],
                } as never,
            },
            {
                id: "node-video-draft",
                type: CanvasNodeType.Video,
                title: "历史样片视频",
                position: { x: 720, y: 0 },
                width: 360,
                height: 220,
                metadata: {
                    storageKey: "resource:old-main",
                    content: "/api/resources/old-main/file",
                    status: "loading",
                    taskBackend: "account",
                    videoDraft: true,
                    videoDraftStage: "draft_ready",
                    videoDraftSourceTaskId: "old-draft-task-1",
                    videoDraftResolution: "1080p",
                    videoDraftError: "升级超时",
                    videoDraftReferenceOnly: true,
                    prompt: "保留视频提示词",
                } as never,
            },
        ]);

        const zip = await createZip([
            {
                name: "projects.json",
                data: JSON.stringify({
                    app: "mfncanvas",
                    version: 3,
                    exportedAt: "2026-12-28T00:00:00Z",
                    projects: [
                        {
                            project: p,
                            files: [
                                { storageKey: "resource:old-main", path: "projects/p-mask-draft/files/main.png", mimeType: "image/png", bytes: imgBytes.byteLength },
                                { storageKey: "resource:old-mask", path: "projects/p-mask-draft/files/mask.png", mimeType: "image/png", bytes: imgBytes.byteLength },
                                { storageKey: "resource:old-ref", path: "projects/p-mask-draft/files/ref.png", mimeType: "image/png", bytes: imgBytes.byteLength },
                            ],
                        },
                    ],
                }),
            },
            { name: "projects/p-mask-draft/files/main.png", data: imgBytes },
            { name: "projects/p-mask-draft/files/mask.png", data: imgBytes },
            { name: "projects/p-mask-draft/files/ref.png", data: imgBytes },
        ]);

        mocks.uploadImage.mockImplementation(async (input: Blob) => {
            const name = input instanceof File ? input.name : "img.png";
            if (name.includes("mask")) {
                return { storageKey: "resource:new-mask", url: "/api/resources/new-mask/file", width: 100, height: 100, bytes: imgBytes.byteLength, mimeType: "image/png" };
            }
            if (name.includes("ref")) {
                return { storageKey: "resource:new-ref", url: "/api/resources/new-ref/file", width: 100, height: 100, bytes: imgBytes.byteLength, mimeType: "image/png" };
            }
            return { storageKey: "resource:new-main", url: "/api/resources/new-main/file", width: 100, height: 100, bytes: imgBytes.byteLength, mimeType: "image/png" };
        });

        const result = await importCanvasZipFile(zip);
        const imported = result.projects[0]!;

        // 1. 打包的 mask 与 references 准确重写为新账号 storageKey，未打包项被剥离，仍有有效参考时保留 generationType="edit"
        const packedMeta = imported.nodes[0]?.metadata as Record<string, unknown>;
        expect(packedMeta.mask).toBe("resource:new-mask");
        expect(packedMeta.references).toEqual(["resource:new-ref", "https://public.example.com/keep.png"]);
        expect(packedMeta.generationType).toBe("edit");
        const packedVersions = packedMeta.mediaVersions as Array<{ generation?: { mask?: string; references?: string[] } }>;
        expect(packedVersions[0]?.generation?.mask).toBe("resource:new-mask");
        expect(packedVersions[0]?.generation?.references).toEqual(["resource:new-ref"]);

        // 2. 未打包的跨账号 mask 与 references 彻底剥离，且无剩余有效参考时同步删除 generationType="edit"
        const orphanMeta = imported.nodes[1]?.metadata as Record<string, unknown>;
        expect(orphanMeta.mask).toBeUndefined();
        expect(orphanMeta.references).toBeUndefined();
        expect(orphanMeta.generationType).toBeUndefined();

        // 3. 全部 6 个 videoDraft* 与 taskBackend 瞬态字段彻底清空，仅保留业务提示词
        const videoMeta = imported.nodes[2]?.metadata as Record<string, unknown>;
        expect(videoMeta.status).toBe("success");
        expect(videoMeta.prompt).toBe("保留视频提示词");
        expect(videoMeta.taskBackend).toBeUndefined();
        expect(videoMeta.videoDraft).toBeUndefined();
        expect(videoMeta.videoDraftStage).toBeUndefined();
        expect(videoMeta.videoDraftSourceTaskId).toBeUndefined();
        expect(videoMeta.videoDraftResolution).toBeUndefined();
        expect(videoMeta.videoDraftError).toBeUndefined();
        expect(videoMeta.videoDraftReferenceOnly).toBeUndefined();
    });
});
