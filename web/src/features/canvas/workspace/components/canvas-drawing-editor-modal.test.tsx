// @vitest-environment jsdom
import "fake-indexeddb/auto";
import { forwardRef, useEffect, useImperativeHandle } from "react";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { resetIdbStoreConnections } from "@/shared/lib/idb-store";
import { setActiveUserScope } from "@/shared/lib/user-scope";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import {
    cloneCanvasDrawing,
    loadCanvasDrawing,
    loadOrHydrateCanvasDrawing,
    removeCanvasDrawing,
    saveCanvasDrawing,
    serializeCanvasDrawingSnapshot,
} from "@/features/canvas/lib/canvas-drawing-storage";
import type {
    CanvasDrawingEditorHandle,
    CanvasDrawingEditorProps,
    CanvasDrawingSaveResult,
} from "./canvas-drawing-excalidraw-editor";

const receivedSnapshots: unknown[] = [];
const mockSaveResultRef: { current: CanvasDrawingSaveResult } = {
    current: {
        snapshot: { elements: [{ id: "stroke-1", type: "freedraw", isDeleted: false }], appState: {}, files: {} },
        shapeCount: 1,
        blob: new Blob(["png-bytes"], { type: "image/png" }),
        width: 800,
        height: 600,
    },
};

vi.mock("./canvas-drawing-excalidraw-editor", () => ({
    CanvasDrawingExcalidrawEditor: forwardRef<CanvasDrawingEditorHandle, CanvasDrawingEditorProps>(
        function MockExcalidrawEditor({ snapshot, onReady }, ref) {
            receivedSnapshots.push(snapshot);
            useEffect(() => {
                onReady?.();
            }, [onReady]);
            useImperativeHandle(ref, () => ({
                createSave: async () => mockSaveResultRef.current,
            }));
            return <div data-testid="mock-excalidraw-editor">Excalidraw Mock</div>;
        },
    ),
}));

import { CanvasDrawingEditorModal, type CanvasDrawingModalTarget } from "./canvas-drawing-editor-modal";

describe("CanvasDrawingEditorModal 与 scoped-idb-store 涂鸦存储", () => {
    beforeEach(() => {
        receivedSnapshots.length = 0;
        useThemeStore.setState({ theme: "dark" });
        setActiveUserScope("user:drawing-test");
        vi.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => {
            cb(16);
            return 1;
        });
    });

    afterEach(async () => {
        cleanup();
        vi.restoreAllMocks();
        await removeCanvasDrawing("proj-1", "draw-1").catch(() => undefined);
        await removeCanvasDrawing("proj-1", "draw-2").catch(() => undefined);
        resetIdbStoreConnections();
    });

    test("懒加载编辑器挂载后可导出 PNG 保存，关闭时自动保存且编辑态能从 scoped-idb-store 二次恢复", async () => {
        const savedSnapshot = {
            elements: [{ id: "stroke-1", type: "freedraw", isDeleted: false }],
            appState: { viewBackgroundColor: "#ffffff" },
            files: {},
        };
        mockSaveResultRef.current = {
            snapshot: savedSnapshot,
            shapeCount: 1,
            blob: new Blob(["mock-png"], { type: "image/png" }),
            width: 1024,
            height: 768,
        };

        const createTarget: CanvasDrawingModalTarget = {
            mode: "create",
            drawingId: "draw-1",
            position: { x: 100, y: 200 },
            title: "分镜草图",
        };
        const onSave = vi.fn(async (target: CanvasDrawingModalTarget, result: CanvasDrawingSaveResult) => {
            await saveCanvasDrawing("proj-1", target.drawingId, result.snapshot, 0);
        });
        const onClose = vi.fn();

        const { unmount } = render(
            <CanvasDrawingEditorModal
                open={true}
                projectId="proj-1"
                target={createTarget}
                onClose={onClose}
                onSave={onSave}
            />,
        );

        expect(await screen.findByTestId("mock-excalidraw-editor")).toBeInTheDocument();

        // 点击关闭按钮触发自动保存并导出 PNG Blob
        fireEvent.click(screen.getByRole("button", { name: "保存并关闭画板" }));

        await waitFor(() => {
            expect(onSave).toHaveBeenCalledTimes(1);
            const [, savedResult] = onSave.mock.calls[0]!;
            expect(savedResult.blob).toBeInstanceOf(Blob);
            expect(savedResult.width).toBe(1024);
            expect(savedResult.height).toBe(768);
            expect(onClose).toHaveBeenCalledTimes(1);
        });
        unmount();

        // 二次打开 edit 模式，验证从 scoped-idb-store 恢复上次保存的矢量快照
        receivedSnapshots.length = 0;
        const editTarget: CanvasDrawingModalTarget = {
            mode: "edit",
            nodeId: "node-1",
            drawingId: "draw-1",
            revision: 1,
            title: "分镜草图",
        };
        render(
            <CanvasDrawingEditorModal
                open={true}
                projectId="proj-1"
                target={editTarget}
                onClose={vi.fn()}
                onSave={vi.fn().mockResolvedValue(undefined)}
            />,
        );

        expect(await screen.findByTestId("mock-excalidraw-editor")).toBeInTheDocument();
        expect(receivedSnapshots[receivedSnapshots.length - 1]).toEqual(savedSnapshot);

        // 验证 cloneCanvasDrawing 独立隔离克隆
        const cloned = await cloneCanvasDrawing("proj-1", "draw-1", "draw-2");
        expect(cloned?.drawingId).toBe("draw-2");
        expect(cloned?.shapeCount).toBe(1);
        const loadedClone = await loadCanvasDrawing("proj-1", "draw-2");
        expect(loadedClone?.snapshot).toEqual(savedSnapshot);

        // 验证跨设备/清缓存后本地 IDB 缺失时，经 drawingStorageKey 自动从云端恢复并回填本地 IDB
        await removeCanvasDrawing("proj-1", "draw-remote");
        const fetchRemote = vi.fn().mockResolvedValue(serializeCanvasDrawingSnapshot(savedSnapshot));
        const hydrated = await loadOrHydrateCanvasDrawing("proj-1", "draw-remote", "resource:scene-001", fetchRemote, 3);
        expect(fetchRemote).toHaveBeenCalledWith("resource:scene-001");
        expect(hydrated?.snapshot).toEqual(savedSnapshot);
        expect(hydrated?.revision).toBe(3);

        // 再次读取同版本应直接命中已回填的本地 IDB，不再重复拉取云端
        fetchRemote.mockClear();
        const cachedAgain = await loadOrHydrateCanvasDrawing("proj-1", "draw-remote", "resource:scene-001", fetchRemote, 3);
        expect(fetchRemote).not.toHaveBeenCalled();
        expect(cachedAgain?.snapshot).toEqual(savedSnapshot);

        // 验证多设备协同：云端版本（revision=5）高于本地缓存（revision=3）时，自动拉取云端新版覆盖本地旧缓存
        const newerSnapshot = {
            elements: [
                { id: "stroke-1", type: "freedraw", isDeleted: false },
                { id: "stroke-2", type: "rectangle", isDeleted: false },
            ],
            appState: {},
            files: {},
        };
        const fetchNewer = vi.fn().mockResolvedValue(serializeCanvasDrawingSnapshot(newerSnapshot));
        const refreshed = await loadOrHydrateCanvasDrawing("proj-1", "draw-remote", "resource:scene-002", fetchNewer, 5);
        expect(fetchNewer).toHaveBeenCalledWith("resource:scene-002");
        expect(refreshed?.snapshot).toEqual(newerSnapshot);
        expect(refreshed?.revision).toBe(5);
        const persistedNewer = await loadCanvasDrawing("proj-1", "draw-remote");
        expect(persistedNewer?.snapshot).toEqual(newerSnapshot);

        // 验证离线/拉取异常时，即使云端键已变化也安全回退本地已有缓存，绝不丢草图
        const fetchFailed = vi.fn().mockRejectedValue(new Error("offline"));
        const fallbackLocal = await loadOrHydrateCanvasDrawing("proj-1", "draw-remote", "resource:scene-003", fetchFailed, 6);
        expect(fallbackLocal?.snapshot).toEqual(newerSnapshot);
        expect(fallbackLocal?.revision).toBe(5);

        // 验证撤销 / 历史回滚（v5 resource:scene-002 -> v1 resource:scene-001）：
        // 即使版本号更低，只要云端内容键不同也精准拉取对应旧版本，绝不串出被撤销的新图
        const fetchRollback = vi.fn().mockResolvedValue(serializeCanvasDrawingSnapshot(savedSnapshot));
        const rolledBack = await loadOrHydrateCanvasDrawing("proj-1", "draw-remote", "resource:scene-001", fetchRollback, 1);
        expect(fetchRollback).toHaveBeenCalledWith("resource:scene-001");
        expect(rolledBack?.snapshot).toEqual(savedSnapshot);
        expect(rolledBack?.revision).toBe(1);

        // 验证离线编辑保护：本地保存未上传的新稿（无 storageKey，revision=2），
        // 即使节点仍指旧云端键（revision=1），也优先保留本地离线新稿不被云端旧版覆盖
        const offlineDraft = {
            elements: [{ id: "offline-stroke", type: "freedraw", isDeleted: false }],
            appState: {},
            files: {},
        };
        await saveCanvasDrawing("proj-1", "draw-remote", offlineDraft, 1);
        const fetchShouldSkip = vi.fn().mockResolvedValue(serializeCanvasDrawingSnapshot(savedSnapshot));
        const keptOffline = await loadOrHydrateCanvasDrawing("proj-1", "draw-remote", "resource:scene-001", fetchShouldSkip, 1);
        expect(fetchShouldSkip).not.toHaveBeenCalled();
        expect(keptOffline?.snapshot).toEqual(offlineDraft);
        expect(keptOffline?.revision).toBe(2);
    });
});
