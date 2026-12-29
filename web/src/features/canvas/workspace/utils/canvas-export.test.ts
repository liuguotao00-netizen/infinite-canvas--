import assert from "node:assert/strict";
import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    saveAs: vi.fn(),
    getImageBlob: vi.fn(),
    getMediaBlob: vi.fn(),
    getResourceBlob: vi.fn(),
}));

vi.mock("file-saver", () => ({ saveAs: mocks.saveAs }));
vi.mock("@/shared/media/image-storage", () => ({ getImageBlob: mocks.getImageBlob }));
vi.mock("@/shared/media/file-storage", () => ({ getMediaBlob: mocks.getMediaBlob }));
vi.mock("@/shared/api/resources", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/shared/api/resources")>();
    return {
        ...actual,
        getResourceBlob: mocks.getResourceBlob,
    };
});

import { readZip } from "@/shared/lib/zip";
import type { CanvasProject } from "@/shared/types/canvas";
import { exportCanvasProjects, parseCanvasExportFile } from "./canvas-export";

function project(id = "canvas-1", metadata: Record<string, unknown> = {}, type = "image"): CanvasProject {
    return {
        id,
        title: "画布",
        createdAt: "2026-01-01T00:00:00.000Z",
        updatedAt: "2026-01-01T00:00:00.000Z",
        nodes: [{ id: "node-1", type: type as never, title: "节点", position: { x: 0, y: 0 }, width: 100, height: 100, metadata }],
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
}

beforeEach(() => {
    mocks.saveAs.mockReset();
    mocks.getImageBlob.mockReset();
    mocks.getMediaBlob.mockReset();
    mocks.getResourceBlob.mockReset();
});

describe("parseCanvasExportFile", () => {
    test("仅接受 v3 合同、合法资源路径与双格式 storageKey（云端 resource:<id> 与本地三段键）", () => {
        const valid = parseCanvasExportFile({
            app: "mfncanvas",
            version: 3,
            exportedAt: "2026-01-01T00:00:00.000Z",
            projects: [{
                project: project(),
                files: [
                    { storageKey: "image:user-1:abc", path: "projects/canvas-1/files/image_user-1_abc.png", mimeType: "image/png", bytes: 12 },
                    { storageKey: "resource:res_01-ABC", path: "projects/canvas-1/files/resource_res_01-ABC.png", mimeType: "image/png", bytes: 24 },
                ],
            }],
        });
        assert.equal(valid.version, 3);
        assert.equal(valid.projects[0]?.files.length, 2);

        assert.throws(() => parseCanvasExportFile({ app: "mfncanvas", version: 2, projects: [] }), /版本不受支持/);
        assert.throws(
            () => parseCanvasExportFile({
                app: "mfncanvas",
                version: 3,
                projects: [{ project: project(), files: [{ storageKey: "invalid-key", path: "projects/canvas-1/files/bad.png", mimeType: "image/png", bytes: 12 }] }],
            }),
            /存储键无效/,
        );
        assert.throws(
            () => parseCanvasExportFile({
                app: "mfncanvas",
                version: 3,
                projects: [{ project: project(), files: [{ storageKey: "image:user-1:abc", path: "projects/canvas-1/files/../../evil.png", mimeType: "image/png", bytes: 12 }] }],
            }),
            /路径无效/,
        );
    });

    test("多画布共享同一云端 resource:<id> 校验通过；单画布重复 storageKey 或包级重复路径拒绝", () => {
        const shared = parseCanvasExportFile({
            app: "mfncanvas",
            version: 3,
            exportedAt: "2026-01-01T00:00:00.000Z",
            projects: [
                {
                    project: project("canvas-1"),
                    files: [{ storageKey: "resource:shared-1", path: "projects/canvas-1/files/resource_shared-1.png", mimeType: "image/png", bytes: 8 }],
                },
                {
                    project: project("canvas-2"),
                    files: [{ storageKey: "resource:shared-1", path: "projects/canvas-2/files/resource_shared-1.png", mimeType: "image/png", bytes: 8 }],
                },
            ],
        });
        assert.equal(shared.projects.length, 2);

        assert.throws(
            () => parseCanvasExportFile({
                app: "mfncanvas",
                version: 3,
                exportedAt: "2026-01-01T00:00:00.000Z",
                projects: [{
                    project: project("canvas-1"),
                    files: [
                        { storageKey: "resource:dup-1", path: "projects/canvas-1/files/a.png", mimeType: "image/png", bytes: 8 },
                        { storageKey: "resource:dup-1", path: "projects/canvas-1/files/b.png", mimeType: "image/png", bytes: 8 },
                    ],
                }],
            }),
            /重复资源/,
        );
    });
});

describe("exportCanvasProjects", () => {
    test("云端 resource:<id> 缓存未命中时回退直调 getResourceBlob，并正确补齐 5 类音频扩展名", async () => {
        const audioSamples = [
            { key: "resource:aud-mp3", mime: "audio/mpeg", ext: "mp3" },
            { key: "resource:aud-wav", mime: "audio/wav", ext: "wav" },
            { key: "resource:aud-ogg", mime: "audio/ogg", ext: "ogg" },
            { key: "resource:aud-m4a", mime: "audio/mp4", ext: "m4a" },
            { key: "resource:aud-webm", mime: "audio/webm", ext: "webm" },
        ];
        const p: CanvasProject = {
            ...project("canvas-audio"),
            nodes: audioSamples.map((sample, idx) => ({
                id: `a-${idx}`,
                type: "audio" as never,
                title: `音频 ${idx}`,
                position: { x: idx * 20, y: 0 },
                width: 200,
                height: 80,
                metadata: { storageKey: sample.key },
            })),
        };
        mocks.getMediaBlob.mockResolvedValue(null);
        mocks.getResourceBlob.mockImplementation(async (key: string) => {
            const found = audioSamples.find((item) => item.key === key);
            return found ? new Blob([new Uint8Array([1, 2, 3, 4])], { type: found.mime }) : null;
        });

        await exportCanvasProjects([p], "音频测试");

        expect(mocks.getResourceBlob).toHaveBeenCalledTimes(audioSamples.length);
        expect(mocks.saveAs).toHaveBeenCalledTimes(1);
        const [zipBlob, fileName] = mocks.saveAs.mock.calls[0] as [Blob, string];
        expect(fileName).toBe("音频测试.zip");
        const unzipped = await readZip(zipBlob);
        const manifest = parseCanvasExportFile(JSON.parse(await unzipped.get("projects.json")!.text()));
        for (const sample of audioSamples) {
            const entry = manifest.projects[0]?.files.find((file) => file.storageKey === sample.key);
            expect(entry).toBeDefined();
            expect(entry?.path.endsWith(`.${sample.ext}`)).toBe(true);
            expect(unzipped.has(entry!.path)).toBe(true);
        }
    });

    test("资源缺失或拉取失败时显式抛错中止，绝不静默产出残缺 ZIP", async () => {
        const p = project("canvas-broken", { storageKey: "resource:missing-1" });
        mocks.getMediaBlob.mockResolvedValueOnce(null);
        mocks.getResourceBlob.mockRejectedValueOnce(new Error("资源读取失败（404）"));

        await expect(exportCanvasProjects([p], "残缺包")).rejects.toThrow(/resource:missing-1.*资源读取失败（404）/);
        expect(mocks.saveAs).not.toHaveBeenCalled();
    });

    test("打包节点 metadata.mask、metadata.references 与版本快照中的云端/本地存储键，并忽略外链与 blob URL", async () => {
        const p = project("canvas-mask-refs", {
            storageKey: "resource:main-img",
            mask: "resource:region-mask-1",
            references: [
                "resource:ref-cloud-1",
                "image:user-1:ref-local-1",
                "/api/resources/ref-url-2/file",
                "https://cdn.example.com:8443/public-ref.png",
                "blob:https://app.example.com/transient-uuid",
            ],
            mediaVersions: [
                {
                    id: "v1",
                    number: 1,
                    createdAt: "2026-01-01T00:00:00.000Z",
                    source: "generate",
                    media: { storageKey: "resource:main-img" },
                    generation: {
                        mask: "image:user-1:version-mask-2",
                        references: ["resource:version-ref-2"],
                    },
                },
            ],
        });

        const pngBlob = new Blob([new Uint8Array([137, 80, 78, 71])], { type: "image/png" });
        mocks.getImageBlob.mockImplementation(async (key: string) =>
            key === "image:user-1:ref-local-1" || key === "image:user-1:version-mask-2" ? pngBlob : null,
        );
        mocks.getMediaBlob.mockResolvedValue(null);
        mocks.getResourceBlob.mockImplementation(async (key: string) =>
            ["resource:main-img", "resource:region-mask-1", "resource:ref-cloud-1", "resource:ref-url-2", "resource:version-ref-2"].includes(key)
                ? pngBlob
                : null,
        );

        await exportCanvasProjects([p], "蒙版与参考图导出");

        expect(mocks.saveAs).toHaveBeenCalledTimes(1);
        const [zipBlob] = mocks.saveAs.mock.calls[0] as [Blob, string];
        const unzipped = await readZip(zipBlob);
        const manifest = parseCanvasExportFile(JSON.parse(await unzipped.get("projects.json")!.text()));
        const exportedKeys = new Set(manifest.projects[0]?.files.map((item) => item.storageKey));

        expect(exportedKeys).toEqual(
            new Set([
                "resource:main-img",
                "resource:region-mask-1",
                "resource:ref-cloud-1",
                "image:user-1:ref-local-1",
                "resource:ref-url-2",
                "image:user-1:version-mask-2",
                "resource:version-ref-2",
            ]),
        );
        for (const item of manifest.projects[0]!.files) {
            expect(unzipped.has(item.path)).toBe(true);
        }
    });
});
