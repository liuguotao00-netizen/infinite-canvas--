import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "antd";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useCanvasStore } from "@/features/canvas";
import {
    clearAllCanvasTransientState,
    setCanvasNodeUploadProgress,
} from "@/features/canvas/workspace/[id]/hooks/use-canvas-generation-store";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import type { CanvasSyncOutboxSnapshot } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";

const runtimeMocks = vi.hoisted(() => ({
    outboxListeners: new Set<() => void>(),
    outboxSnapshot: {
        phase: "ready",
        syncing: false,
        syncQueued: false,
        retryAttempt: 0,
        pendingMutations: [],
        pendingDeletes: [],
    } as CanvasSyncOutboxSnapshot,
    subscribeCanvasSyncOutbox: vi.fn(),
    getCanvasSyncOutboxSnapshot: vi.fn(),
    saveRemoteUserDataNow: vi.fn(),
    retryPendingCanvasDeletes: vi.fn(),
    resolveCanvasConflictWithRemote: vi.fn(),
    retryCanvasStorePersistence: vi.fn(),
    exportCanvasProjects: vi.fn(),
    submitClientDiagnosticsReport: vi.fn(),
    downloadClientDiagnosticsReport: vi.fn(),
}));

vi.mock("@/shared/runtime-bridge", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/shared/runtime-bridge")>();
    return {
        ...actual,
        getCanvasSyncOutboxSnapshot: () => runtimeMocks.getCanvasSyncOutboxSnapshot(),
        subscribeCanvasSyncOutbox: (listener: () => void) => runtimeMocks.subscribeCanvasSyncOutbox(listener),
        saveRemoteUserDataNow: (...args: unknown[]) => runtimeMocks.saveRemoteUserDataNow(...args),
        retryPendingCanvasDeletes: (...args: unknown[]) => runtimeMocks.retryPendingCanvasDeletes(...args),
        resolveCanvasConflictWithRemote: (...args: unknown[]) => runtimeMocks.resolveCanvasConflictWithRemote(...args),
    };
});

vi.mock("@/features/canvas", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/features/canvas")>();
    return {
        ...actual,
        retryCanvasStorePersistence: (...args: unknown[]) => runtimeMocks.retryCanvasStorePersistence(...args),
    };
});

vi.mock("@/features/canvas/workspace/utils/canvas-export", () => ({
    exportCanvasProjects: (...args: unknown[]) => runtimeMocks.exportCanvasProjects(...args),
}));

vi.mock("@/shared/lib/client-diagnostics", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/shared/lib/client-diagnostics")>();
    return {
        ...actual,
        submitClientDiagnosticsReport: (...args: unknown[]) => runtimeMocks.submitClientDiagnosticsReport(...args),
        downloadClientDiagnosticsReport: (...args: unknown[]) => runtimeMocks.downloadClientDiagnosticsReport(...args),
    };
});

import { CanvasSyncStatus } from "./canvas-sync-status";

function renderWithApp(ui: ReactNode) {
    return render(<App>{ui}</App>);
}

function seedProject(
    id: string,
    overrides?: {
        status?: "idle" | "pending" | "saving" | "saved" | "error" | "conflict";
        detail?: string;
        isDraft?: boolean;
        nodes?: Array<{ id: string; title: string; fileUpload?: "uploading" | "error" }>;
    },
) {
    const now = "2026-12-29T08:00:00.000Z";
    const project: CanvasProject = {
        id,
        title: "测试画布",
        revision: 3,
        createdAt: now,
        updatedAt: now,
        nodes: (overrides?.nodes ?? []).map((n) => ({
            id: n.id,
            type: CanvasNodeType.Image,
            title: n.title,
            position: { x: 0, y: 0 },
            width: 240,
            height: 240,
            metadata: n.fileUpload ? { fileUpload: n.fileUpload } : {},
        })),
        connections: [],
        chatSessions: [],
        activeChatId: null,
        agentConfig: null,
        autoTitlePending: false,
        backgroundMode: "dots" as const,
        showImageInfo: true,
        viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 320 },
        agentPanel: { open: false, width: 360 },
    };

    useCanvasStore.setState({
        projects: overrides?.isDraft ? [] : [project],
        draftProjects: overrides?.isDraft
            ? { [id]: { scope: getActiveUserScope(), order: 1, project } }
            : {},
        saveStatusById: { [id]: overrides?.status ?? "saved" },
        saveDetailById: overrides?.detail ? { [id]: overrides.detail } : {},
    });
}

function setNavigatorOnline(online: boolean) {
    Object.defineProperty(window.navigator, "onLine", {
        configurable: true,
        value: online,
    });
}

beforeEach(() => {
    clearAllCanvasTransientState();
    setNavigatorOnline(true);
    runtimeMocks.outboxListeners.clear();
    runtimeMocks.outboxSnapshot = {
        phase: "ready",
        syncing: false,
        syncQueued: false,
        retryAttempt: 0,
        pendingMutations: [],
        pendingDeletes: [],
    };
    runtimeMocks.getCanvasSyncOutboxSnapshot.mockImplementation(() => runtimeMocks.outboxSnapshot);
    runtimeMocks.subscribeCanvasSyncOutbox.mockImplementation((listener: () => void) => {
        runtimeMocks.outboxListeners.add(listener);
        return () => runtimeMocks.outboxListeners.delete(listener);
    });
    runtimeMocks.saveRemoteUserDataNow.mockReset().mockResolvedValue(undefined);
    runtimeMocks.retryPendingCanvasDeletes.mockReset().mockResolvedValue(undefined);
    runtimeMocks.resolveCanvasConflictWithRemote.mockReset().mockResolvedValue(undefined);
    runtimeMocks.retryCanvasStorePersistence.mockReset().mockResolvedValue(undefined);
    runtimeMocks.exportCanvasProjects.mockReset().mockResolvedValue(undefined);
    runtimeMocks.submitClientDiagnosticsReport.mockReset().mockResolvedValue({
        id: "diag-001",
        fingerprint: "fp-xyz",
        createdAt: "2026-12-29T08:00:00.000Z",
    });
    runtimeMocks.downloadClientDiagnosticsReport.mockReset();
});

afterEach(() => {
    clearAllCanvasTransientState();
    setNavigatorOnline(true);
    useCanvasStore.setState({
        projects: [],
        draftProjects: {},
        saveStatusById: {},
        saveDetailById: {},
    });
});

describe("CanvasSyncStatus（常态隐形纯图标 + 异常按需 Popover）", () => {
    it("已保存/空白草稿/同步中常态下不可点击，且对 Outbox 保持 0 订阅开销", () => {
        seedProject("p1", { status: "saved" });
        const { rerender } = renderWithApp(<CanvasSyncStatus projectId="p1" />);
        expect(screen.queryByRole("button")).toBeNull();
        expect(screen.getByRole("status", { name: "已自动保存到云端" })).toBeInTheDocument();
        expect(runtimeMocks.subscribeCanvasSyncOutbox).not.toHaveBeenCalled();

        seedProject("draft-1", { status: "idle", isDraft: true });
        rerender(
            <App>
                <CanvasSyncStatus projectId="draft-1" />
            </App>,
        );
        expect(screen.queryByRole("button")).toBeNull();
        expect(screen.getByRole("status", { name: "空白草稿（编辑后自动保存）" })).toBeInTheDocument();

        seedProject("p1", { status: "saving" });
        rerender(
            <App>
                <CanvasSyncStatus projectId="p1" />
            </App>,
        );
        expect(screen.queryByRole("button")).toBeNull();
        expect(screen.getByRole("status", { name: "正在同步到云端..." })).toBeInTheDocument();
        expect(runtimeMocks.subscribeCanvasSyncOutbox).not.toHaveBeenCalled();
    });

    it("离线态允许点击弹出轻量说明 Popover，不展示工程化诊断入口", async () => {
        setNavigatorOnline(false);
        seedProject("p1", { status: "pending" });
        runtimeMocks.outboxSnapshot = {
            ...runtimeMocks.outboxSnapshot,
            pendingMutations: [
                {
                    projectId: "p1",
                    projectTitle: "测试画布",
                    mutationId: "m1",
                    operationCount: 1,
                    updatedAt: "2026-12-29T08:00:00.000Z",
                    repairCount: 0,
                    reconcileCount: 0,
                },
            ],
        };
        const { container } = renderWithApp(<CanvasSyncStatus projectId="p1" />);
        expect(container.querySelector('[data-sync-indicator-dot="pending"]')).not.toBeNull();

        fireEvent.click(screen.getByRole("button", { name: /当前处于离线模式/ }));
        expect(await screen.findByText("当前处于离线状态")).toBeInTheDocument();
        expect(screen.getByText("当前有 1 个画布等待联网后同步")).toBeInTheDocument();
        expect(screen.queryByText("上报诊断")).toBeNull();
        expect(runtimeMocks.subscribeCanvasSyncOutbox).toHaveBeenCalledTimes(1);
    });

    it("保存失败态弹出 Popover 支持重试本地/云端保存及低调上报诊断与导出日志", async () => {
        seedProject("p1", { status: "error", detail: "IndexedDB 写入配额不足" });
        const { container } = renderWithApp(<CanvasSyncStatus projectId="p1" />);
        expect(container.querySelector('[data-sync-indicator-dot="error"]')).not.toBeNull();

        fireEvent.click(screen.getByRole("button", { name: /IndexedDB 写入配额不足/ }));
        expect(await screen.findByText("画布保存失败")).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: /上报诊断/ }));
        await waitFor(() => expect(runtimeMocks.submitClientDiagnosticsReport).toHaveBeenCalledTimes(1));
        expect(await screen.findByText(/已上报：diag-001/)).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: /重试本地保存/ }));
        await waitFor(() => expect(runtimeMocks.retryCanvasStorePersistence).toHaveBeenCalledTimes(1));
    });

    it("媒体上传失败态展示失败节点与上传进度，并支持重试同步与导出日志", async () => {
        seedProject("p1", {
            status: "saved",
            nodes: [
                { id: "img-fail", title: "分镜1.png", fileUpload: "error" },
                { id: "img-up", title: "分镜2.png", fileUpload: "uploading" },
            ],
        });
        setCanvasNodeUploadProgress("p1", "img-up", 65);
        renderWithApp(<CanvasSyncStatus projectId="p1" />);

        fireEvent.click(screen.getByRole("button", { name: /存在媒体上传失败/ }));
        expect(await screen.findByText("有 1 个媒体上传失败")).toBeInTheDocument();
        expect(screen.getByText("分镜1.png")).toBeInTheDocument();
        expect(screen.getByText("上传失败")).toBeInTheDocument();
        expect(screen.getByText("分镜2.png")).toBeInTheDocument();
        expect(screen.getByText("65%")).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: /导出日志/ }));
        expect(runtimeMocks.downloadClientDiagnosticsReport).toHaveBeenCalledTimes(1);
    });

    it("云端冲突态弹出冲突处理 Popover，支持导出本地备份与备份并采用云端最新", async () => {
        seedProject("p1", { status: "conflict", detail: "云端版本已前进" });
        renderWithApp(<CanvasSyncStatus projectId="p1" />);

        fireEvent.click(screen.getByRole("button", { name: /云端版本已前进/ }));
        expect(await screen.findByText("画布版本冲突")).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: /导出本地备份/ }));
        await waitFor(() => expect(runtimeMocks.exportCanvasProjects).toHaveBeenCalledTimes(1));

        fireEvent.click(screen.getByRole("button", { name: /备份并采用云端最新/ }));
        const confirmBtn = await screen.findByRole("button", { name: "确认备份并采用云端最新" });
        fireEvent.click(confirmBtn);
        await waitFor(() => expect(runtimeMocks.resolveCanvasConflictWithRemote).toHaveBeenCalledWith("p1"));
    });

    it("异常恢复为已保存后自动收起 Popover 并回归不可点击纯图标", async () => {
        seedProject("p1", { status: "error", detail: "网络中断" });
        renderWithApp(<CanvasSyncStatus projectId="p1" />);

        fireEvent.click(screen.getByRole("button", { name: /网络中断/ }));
        expect(await screen.findByText("画布保存失败")).toBeInTheDocument();

        act(() => {
            useCanvasStore.setState({
                saveStatusById: { p1: "saved" },
                saveDetailById: {},
            });
        });

        await waitFor(() => expect(screen.queryByText("画布保存失败")).toBeNull());
        expect(screen.queryByRole("button")).toBeNull();
        expect(screen.getByRole("status", { name: "已自动保存到云端" })).toBeInTheDocument();
    });
});
