import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "antd";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const runtimeMocks = vi.hoisted(() => ({
    outboxSnapshot: {
        phase: "ready" as "inactive" | "hydrating" | "ready" | "failed",
        syncing: false,
        syncQueued: false,
        retryAttempt: 0,
        pendingMutations: [] as Array<{
            projectId: string;
            projectTitle: string;
            mutationId: string;
            baseRevision?: number;
            operationCount: number;
            updatedAt: string;
            repairCount: number;
            reconcileCount: number;
        }>,
        pendingDeletes: [] as Array<{
            projectId: string;
            title?: string;
            requestedAt: string;
            error?: string;
        }>,
    },
    outboxListeners: new Set<() => void>(),
    outboxUnsubscribeCount: 0,
    subscribeCanvasSyncOutbox: vi.fn(),
    getCanvasSyncOutboxSnapshot: vi.fn(),
    saveRemoteUserDataNow: vi.fn(),
    retryPendingCanvasDeletes: vi.fn(),
    resolveCanvasConflictWithRemote: vi.fn(),
    exportCanvasProjects: vi.fn(),
    retryCanvasStorePersistence: vi.fn(),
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

vi.mock("@/features/canvas/workspace/utils/canvas-export", () => ({
    exportCanvasProjects: (...args: unknown[]) => runtimeMocks.exportCanvasProjects(...args),
}));

vi.mock("@/features/canvas", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/features/canvas")>();
    return {
        ...actual,
        retryCanvasStorePersistence: (...args: unknown[]) => runtimeMocks.retryCanvasStorePersistence(...args),
    };
});

vi.mock("@/shared/lib/client-diagnostics", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/shared/lib/client-diagnostics")>();
    return {
        ...actual,
        submitClientDiagnosticsReport: (...args: unknown[]) => runtimeMocks.submitClientDiagnosticsReport(...args),
        downloadClientDiagnosticsReport: (...args: unknown[]) => runtimeMocks.downloadClientDiagnosticsReport(...args),
    };
});

import * as transientProgressStore from "@/features/canvas/workspace/[id]/hooks/use-canvas-generation-store";
import * as diagnosticsModule from "@/shared/lib/client-diagnostics";
import { useCanvasStore } from "@/features/canvas";
import { setActiveUserScope } from "@/shared/lib/user-scope";
import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";
import { CanvasSyncOutboxDrawer } from "./canvas-sync-outbox-drawer";
import { CanvasSyncStatus } from "./canvas-sync-status";

function makeProject(overrides: Partial<CanvasProject> = {}): CanvasProject {
    return {
        id: "p1",
        title: "测试画布 A",
        revision: 5,
        createdAt: "2026-12-27T00:00:00Z",
        updatedAt: "2026-12-27T01:00:00Z",
        nodes: [],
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
        ...overrides,
    };
}

function renderWithApp(ui: React.ReactElement) {
    return render(<App>{ui}</App>);
}

beforeEach(() => {
    setActiveUserScope("user-test");
    runtimeMocks.outboxListeners.clear();
    runtimeMocks.outboxUnsubscribeCount = 0;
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
        return () => {
            runtimeMocks.outboxListeners.delete(listener);
            runtimeMocks.outboxUnsubscribeCount += 1;
        };
    });
    runtimeMocks.saveRemoteUserDataNow.mockReset().mockResolvedValue(undefined);
    runtimeMocks.retryPendingCanvasDeletes.mockReset().mockResolvedValue(undefined);
    runtimeMocks.resolveCanvasConflictWithRemote.mockReset().mockResolvedValue(undefined);
    runtimeMocks.exportCanvasProjects.mockReset().mockResolvedValue(undefined);
    runtimeMocks.retryCanvasStorePersistence.mockReset().mockResolvedValue(undefined);
    runtimeMocks.submitClientDiagnosticsReport.mockReset().mockResolvedValue({
        id: "diag_rpt_001",
        fingerprint: "fp_abc123def456",
        createdAt: "2026-12-27T12:00:00Z",
    });
    runtimeMocks.downloadClientDiagnosticsReport.mockReset();

    diagnosticsModule.clearClientDiagnostics();
    transientProgressStore.setCanvasNodeUploadProgress("p1", "node-up-1", null);
    useCanvasStore.setState({
        projects: [makeProject()],
        draftProjects: {},
        saveStatusById: { p1: "saved" },
        saveDetailById: {},
    });
});

afterEach(() => {
    vi.restoreAllMocks();
});

describe("CanvasSyncOutboxDrawer 与 CanvasSyncStatus", () => {
    it("关闭抽屉时严格 0 订阅（不订阅 Outbox、纯内存上传进度、诊断环缓与 online/offline）", () => {
        const subscribeTransientSpy = vi.spyOn(transientProgressStore, "subscribeCanvasTransientProgress");
        const subscribeDiagnosticsSpy = vi.spyOn(diagnosticsModule, "subscribeClientDiagnostics");
        const addEventSpy = vi.spyOn(window, "addEventListener");

        renderWithApp(<CanvasSyncOutboxDrawer projectId="p1" open={false} onClose={() => undefined} />);

        expect(runtimeMocks.subscribeCanvasSyncOutbox).not.toHaveBeenCalled();
        expect(subscribeTransientSpy).not.toHaveBeenCalled();
        expect(subscribeDiagnosticsSpy).not.toHaveBeenCalled();
        const networkListeners = addEventSpy.mock.calls.filter(
            ([eventName]) => eventName === "online" || eventName === "offline",
        );
        expect(networkListeners).toHaveLength(0);
    });

    it("打开抽屉渲染待同步队列、待确认删除、纯内存上传实时百分比，关闭后自动全部退订", async () => {
        useCanvasStore.setState({
            projects: [
                makeProject({
                    nodes: [
                        {
                            id: "node-up-1",
                            type: CanvasNodeType.Image,
                            title: "镜头原图",
                            position: { x: 0, y: 0 },
                            width: 300,
                            height: 200,
                            metadata: { fileUpload: "uploading", originalFileName: "shot-01.png" },
                        },
                        {
                            id: "node-err-1",
                            type: CanvasNodeType.Video,
                            title: "坏掉的视频",
                            position: { x: 400, y: 0 },
                            width: 300,
                            height: 200,
                            metadata: { fileUpload: "error", errorDetails: "上传超时，请重试" },
                        },
                    ],
                }),
            ],
            saveStatusById: { p1: "pending" },
        });
        transientProgressStore.setCanvasNodeUploadProgress("p1", "node-up-1", 62);

        runtimeMocks.outboxSnapshot = {
            phase: "ready",
            syncing: false,
            syncQueued: true,
            retryAttempt: 1,
            pendingMutations: [
                {
                    projectId: "p1",
                    projectTitle: "测试画布 A",
                    mutationId: "mut-1",
                    baseRevision: 5,
                    operationCount: 4,
                    updatedAt: "2026-12-27T01:02:03Z",
                    repairCount: 1,
                    reconcileCount: 2,
                },
                {
                    projectId: "p2",
                    projectTitle: "后台画布 B",
                    mutationId: "mut-2",
                    operationCount: 1,
                    updatedAt: "2026-12-27T01:00:00Z",
                    repairCount: 0,
                    reconcileCount: 0,
                },
            ],
            pendingDeletes: [
                {
                    projectId: "del-1",
                    title: "已删除旧画布",
                    requestedAt: "2026-12-27T00:58:00Z",
                    error: "网络超时",
                },
            ],
        };

        const { rerender } = renderWithApp(
            <CanvasSyncOutboxDrawer projectId="p1" open={true} onClose={() => undefined} />,
        );

        expect(runtimeMocks.subscribeCanvasSyncOutbox).toHaveBeenCalledTimes(1);
        expect(screen.getByText("shot-01.png")).toBeInTheDocument();
        expect(screen.getByText("62%")).toBeInTheDocument();
        expect(screen.getByText("坏掉的视频")).toBeInTheDocument();
        expect(screen.getByText("上传超时，请重试")).toBeInTheDocument();

        // 纯内存进度变更实时刷新，无需写入持久文档
        act(() => {
            transientProgressStore.setCanvasNodeUploadProgress("p1", "node-up-1", 88);
        });
        expect(screen.getByText("88%")).toBeInTheDocument();

        // 待同步编辑队列与待确认删除队列
        expect(screen.getByText("测试画布 A")).toBeInTheDocument();
        expect(screen.getByText("当前画布")).toBeInTheDocument();
        expect(screen.getByText("4 条操作")).toBeInTheDocument();
        expect(screen.getByText("基线 v5")).toBeInTheDocument();
        expect(screen.getByText("合并重试 2 次")).toBeInTheDocument();
        expect(screen.getByText("媒体修复 1 次")).toBeInTheDocument();
        expect(screen.getByText("后台画布 B")).toBeInTheDocument();
        expect(screen.getByText("新建发布")).toBeInTheDocument();
        expect(screen.getByText("已删除旧画布")).toBeInTheDocument();
        expect(screen.getByText("网络超时")).toBeInTheDocument();

        // 点击关闭后清理全部订阅
        rerender(
            <App>
                <CanvasSyncOutboxDrawer projectId="p1" open={false} onClose={() => undefined} />
            </App>,
        );
        expect(runtimeMocks.outboxUnsubscribeCount).toBe(1);
    });

    it("一键上报诊断展示返回报告编号与故障指纹，支持下载诊断 JSON", async () => {
        diagnosticsModule.recordClientDiagnostic({
            level: "error",
            category: "sync",
            code: "error",
            projectId: "p1",
            message: "云端同步超时",
        });

        renderWithApp(<CanvasSyncOutboxDrawer projectId="p1" open={true} onClose={() => undefined} />);

        expect(screen.getByText("事件 1")).toBeInTheDocument();
        expect(screen.getByText("错误 1")).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: /一键上报后台/ }));

        await waitFor(() => {
            expect(runtimeMocks.submitClientDiagnosticsReport).toHaveBeenCalledTimes(1);
        });
        expect(runtimeMocks.submitClientDiagnosticsReport).toHaveBeenCalledWith(
            expect.objectContaining({
                projectId: "p1",
            }),
        );
        expect(await screen.findByText("diag_rpt_001")).toBeInTheDocument();
        expect(screen.getByText("fp_abc123def456")).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: /下载诊断 JSON/ }));
        expect(runtimeMocks.downloadClientDiagnosticsReport).toHaveBeenCalledTimes(1);
    });

    it("冲突态展示安全逃生卡，支持导出 ZIP 与二次确认「备份并采用云端最新」", async () => {
        const onClose = vi.fn();
        useCanvasStore.setState({
            projects: [makeProject({ title: "冲突画布" })],
            saveStatusById: { p1: "conflict" },
            saveDetailById: { p1: "云端冲突，本地副本已保留：自动合并已重试 3 次" },
        });

        renderWithApp(<CanvasSyncOutboxDrawer projectId="p1" open={true} onClose={onClose} />);

        expect(screen.getByText(/云端版本冲突 · 安全逃生通道/)).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: /导出当前画布备份（ZIP）/ }));
        await waitFor(() => {
            expect(runtimeMocks.exportCanvasProjects).toHaveBeenCalledTimes(1);
        });

        fireEvent.click(screen.getByRole("button", { name: /备份并采用云端最新/ }));
        const confirmButton = await screen.findByRole("button", { name: /确认备份并采用云端最新/ });
        expect(runtimeMocks.resolveCanvasConflictWithRemote).not.toHaveBeenCalled();

        fireEvent.click(confirmButton);
        await waitFor(() => {
            expect(runtimeMocks.resolveCanvasConflictWithRemote).toHaveBeenCalledWith("p1");
        });
        await waitFor(() => {
            expect(onClose).toHaveBeenCalledTimes(1);
        });
    });

    it("空白草稿态展示草稿提示，error 态支持重试本地保存", async () => {
        useCanvasStore.setState({
            projects: [],
            draftProjects: {
                "draft-1": {
                    scope: "user-test",
                    order: 1,
                    project: makeProject({ id: "draft-1", title: "未命名画布", revision: undefined, autoTitlePending: true }),
                },
            },
            saveStatusById: { "draft-1": "idle" },
        });

        const { rerender } = renderWithApp(
            <CanvasSyncOutboxDrawer projectId="draft-1" open={true} onClose={() => undefined} />,
        );
        expect(screen.getByText("空白草稿（产生编辑后自动保存）")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: /立即同步/ })).toBeDisabled();

        useCanvasStore.setState({
            projects: [makeProject({ id: "p1" })],
            draftProjects: {},
            saveStatusById: { p1: "error" },
            saveDetailById: { p1: "本地保存失败：QuotaExceeded" },
        });
        rerender(
            <App>
                <CanvasSyncOutboxDrawer projectId="p1" open={true} onClose={() => undefined} />
            </App>,
        );
        fireEvent.click(screen.getByRole("button", { name: /重试本地保存/ }));
        await waitFor(() => {
            expect(runtimeMocks.retryCanvasStorePersistence).toHaveBeenCalledTimes(1);
        });
    });

    it("CanvasSyncStatus 硬切为按钮打开 Outbox 抽屉，按状态克制展示角标圆点", async () => {
        const { container } = renderWithApp(<CanvasSyncStatus projectId="p1" />);
        // 已保存且在线无上传时，无角标圆点
        expect(container.querySelector("[data-sync-indicator-dot]")).toBeNull();

        act(() => {
            useCanvasStore.setState({ saveStatusById: { p1: "conflict" } });
        });
        expect(container.querySelector('[data-sync-indicator-dot="error"]')).not.toBeNull();

        fireEvent.click(screen.getByRole("button"));
        expect(await screen.findByText("同步状态与离线队列")).toBeInTheDocument();
    });
});
