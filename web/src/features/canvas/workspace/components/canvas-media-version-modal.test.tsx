import { useState } from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const apiMocks = vi.hoisted(() => ({
    list: vi.fn(),
    register: vi.fn(),
    remove: vi.fn(),
    hasRemoteSession: vi.fn(() => false),
    saveRemoteCanvasIfDirty: vi.fn(async () => true),
    flushCanvasStorePersistence: vi.fn(async () => undefined),
}));

vi.mock("@/shared/hooks/use-resource-access-url", () => ({ useResourceAccessUrl: () => "https://cdn.example/v.png" }));
vi.mock("./canvas-media-runtime", () => ({
    useCanvasMediaRuntime: () => ({ playback: { registerExternal: () => () => undefined, claimExternal: vi.fn() }, waveform: {}, persistNodeMetadata: () => false }),
}));
vi.mock("@/features/canvas/services/api/canvas-media-versions", () => ({
    listCanvasMediaVersions: apiMocks.list,
    registerCanvasMediaVersion: apiMocks.register,
    deleteCanvasMediaVersion: apiMocks.remove,
}));
vi.mock("@/shared/runtime-bridge", () => ({
    hasRemoteUserDataSyncSession: () => apiMocks.hasRemoteSession(),
    saveRemoteCanvasIfDirty: apiMocks.saveRemoteCanvasIfDirty,
}));
vi.mock("@/features/canvas", () => ({
    flushCanvasStorePersistence: apiMocks.flushCanvasStorePersistence,
}));

import { CanvasMediaVersionModal, applyRemovedMediaVersion, sortMediaVersionsTopologically } from "./canvas-media-version-modal";

const node: CanvasNodeData = {
    id: "img",
    type: CanvasNodeType.Image,
    title: "图",
    position: { x: 0, y: 0 },
    width: 400,
    height: 300,
    metadata: {
        content: "/v1",
        storageKey: "resource:v1",
        status: "success",
        currentMediaVersionId: "v1",
        mediaVersions: [
            {
                id: "v1",
                number: 1,
                createdAt: "2026-01-01T00:00:00Z",
                source: "generate",
                media: { content: "/v1", storageKey: "resource:v1" },
                candidates: [
                    { outputIndex: 0, label: "候选1", media: { content: "/v1", storageKey: "resource:v1" } },
                    { outputIndex: 1, label: "候选2", media: { content: "/v2", storageKey: "resource:v2" } },
                ],
            },
        ],
    },
};

function nodeWithSecondLocalVersion(): CanvasNodeData {
    const base = node.metadata!;
    return {
        ...node,
        metadata: {
            ...base,
            mediaVersions: [
                ...(base.mediaVersions || []),
                {
                    id: "v2",
                    number: 2,
                    createdAt: "2026-01-02T00:00:00Z",
                    source: "generate",
                    parentVersionId: "v1",
                    media: { content: "/v2", storageKey: "resource:v2" },
                },
            ],
        },
    };
}

function probeError(message: string, status: number, reason?: string): Error & { status: number; reason?: string } {
    return Object.assign(new Error(message), { status, ...(reason ? { reason } : {}) });
}

beforeEach(() => {
    Element.prototype.scrollIntoView = vi.fn();
    apiMocks.list.mockReset().mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 20, hasMore: false });
    apiMocks.register.mockReset().mockImplementation(async (_canvasId: string, input: { id?: string; nodeId: string; source: "generate" | "upload"; media: unknown; parentVersionId?: string }) => ({
        id: input.id || "server-v",
        nodeId: input.nodeId,
        number: 1,
        source: input.source,
        createdAt: "2026-01-01T00:00:00Z",
        media: input.media,
        ...(input.parentVersionId ? { parentVersionId: input.parentVersionId } : {}),
    }));
    apiMocks.remove.mockReset();
    apiMocks.hasRemoteSession.mockReset().mockReturnValue(false);
    apiMocks.saveRemoteCanvasIfDirty.mockReset().mockResolvedValue(true);
    apiMocks.flushCanvasStorePersistence.mockReset().mockResolvedValue(undefined);
});

test("版本候选 UI 可切换候选并指定为当前或创建独立分支", async () => {
    const onAdoptCandidate = vi.fn(() => true);
    const onExtractCandidate = vi.fn();
    const onClose = vi.fn();
    render(
        <CanvasMediaVersionModal
            node={node}
            onClose={onClose}
            onAdopt={vi.fn(() => true)}
            onDelete={vi.fn(() => true)}
            onExtract={vi.fn()}
            onAdoptCandidate={onAdoptCandidate}
            onExtractCandidate={onExtractCandidate}
        />,
    );
    const candidate2 = await screen.findByRole("button", { name: /候选 2 · 候选2/ });
    fireEvent.click(candidate2);
    expect(candidate2).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(screen.getByRole("button", { name: "取出为节点" }));
    expect(onExtractCandidate).toHaveBeenCalledWith("img", "v1", 1, expect.arrayContaining([expect.objectContaining({ id: "v1" })]));
    fireEvent.click(screen.getByRole("button", { name: "设为当前候选" }));
    expect(onAdoptCandidate).toHaveBeenCalledWith("img", "v1", 1, expect.any(Array));
    expect(onClose).toHaveBeenCalled();
});

test("无远端同步会话（!hasRemoteUserDataSyncSession）时明确阻止向远端发 POST", async () => {
    apiMocks.hasRemoteSession.mockReturnValue(false);
    const onVersionsSynced = vi.fn();
    render(
        <CanvasMediaVersionModal
            node={nodeWithSecondLocalVersion()}
            projectId="proj-offline"
            onClose={vi.fn()}
            onAdopt={vi.fn(() => true)}
            onDelete={vi.fn(() => true)}
            onExtract={vi.fn()}
            onVersionsSynced={onVersionsSynced}
        />,
    );
    await waitFor(() => expect(apiMocks.list).toHaveBeenCalledTimes(1));
    expect(apiMocks.register).not.toHaveBeenCalled();
    expect(apiMocks.saveRemoteCanvasIfDirty).not.toHaveBeenCalled();
    expect(onVersionsSynced).not.toHaveBeenCalled();
});

test("本地版本登记失败可见并支持重试，成功后回写服务端记录", async () => {
    apiMocks.hasRemoteSession.mockReturnValue(true);
    const onVersionsSynced = vi.fn();
    apiMocks.register
        .mockRejectedValueOnce(probeError("父版本不存在，请先同步父版本", 409, "conflict"))
        .mockResolvedValueOnce({
            id: "v1",
            nodeId: "img",
            number: 7,
            source: "generate",
            createdAt: "2026-02-01T00:00:00Z",
            media: { content: "/v1", storageKey: "resource:v1" },
        });
    render(
        <CanvasMediaVersionModal
            node={node}
            projectId="proj-1"
            onClose={vi.fn()}
            onAdopt={vi.fn(() => true)}
            onDelete={vi.fn(() => true)}
            onExtract={vi.fn()}
            onVersionsSynced={onVersionsSynced}
        />,
    );
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toMatch(/尚未登记.*失败原因.*父版本不存在/);
    expect(alert.getAttribute("data-failed-count")).toBe("1");
    expect(screen.getByRole("button", { name: "重试登记" })).toBeTruthy();
    expect(onVersionsSynced).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "重试登记" }));
    await waitFor(() => expect(apiMocks.register).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(onVersionsSynced).toHaveBeenCalledWith("img", [expect.objectContaining({ id: "v1", number: 7 })]));
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
});

test("本地版本部分成功部分失败时保留成功回写并展示失败原因与重试", async () => {
    apiMocks.hasRemoteSession.mockReturnValue(true);
    const onVersionsSynced = vi.fn();
    apiMocks.register
        .mockResolvedValueOnce({
            id: "v1",
            nodeId: "img",
            number: 1,
            source: "generate",
            createdAt: "2026-02-01T00:00:00Z",
            media: { content: "/v1", storageKey: "resource:v1" },
        })
        .mockRejectedValueOnce(probeError("服务暂不可用", 503));
    render(
        <CanvasMediaVersionModal
            node={nodeWithSecondLocalVersion()}
            projectId="proj-partial"
            onClose={vi.fn()}
            onAdopt={vi.fn(() => true)}
            onDelete={vi.fn(() => true)}
            onExtract={vi.fn()}
            onVersionsSynced={onVersionsSynced}
        />,
    );
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toMatch(/尚未登记.*失败原因.*服务暂不可用/);
    expect(alert.getAttribute("data-failed-count")).toBe("1");
    await waitFor(() => expect(onVersionsSynced).toHaveBeenCalledWith("img", [expect.objectContaining({ id: "v1", number: 1 })]));
    apiMocks.register.mockImplementation(async (_canvasId: string, input: { id?: string; nodeId: string; source: "generate" | "upload"; media: unknown; parentVersionId?: string }) => ({
        id: input.id || "server-v",
        nodeId: input.nodeId,
        number: input.id === "v2" ? 2 : 1,
        source: input.source,
        createdAt: "2026-02-01T00:00:00Z",
        media: input.media,
        ...(input.parentVersionId ? { parentVersionId: input.parentVersionId } : {}),
    }));
    fireEvent.click(screen.getByRole("button", { name: "重试登记" }));
    await waitFor(() => expect(onVersionsSynced).toHaveBeenCalledWith("img", expect.arrayContaining([
        expect.objectContaining({ id: "v1" }),
        expect.objectContaining({ id: "v2", number: 2 }),
    ])));
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
});

test("删除透传 AbortSignal、失败保留版本并提示，成功后同时清理本地与远端列表避免残留", async () => {
    apiMocks.hasRemoteSession.mockReturnValue(true);
    const initialNode = nodeWithSecondLocalVersion();
    const onDeleteSpy = vi.fn();
    let deleted = false;
    const remoteV2 = { id: "v2", nodeId: "img", number: 2, source: "generate" as const, createdAt: "2026-01-02T00:00:00Z", parentVersionId: "v1", media: { content: "/v2", storageKey: "resource:v2" } };
    const remoteV3 = { id: "remote-v3", nodeId: "img", number: 3, source: "generate" as const, createdAt: "2026-01-03T00:00:00Z", parentVersionId: "v2", media: { content: "/v3", storageKey: "resource:v3" } };
    apiMocks.list.mockImplementation(async () => ({
        items: deleted ? [remoteV3] : [remoteV2, remoteV3],
        total: deleted ? 2 : 3,
        page: 1,
        pageSize: 20,
        hasMore: false,
    }));
    apiMocks.remove.mockRejectedValueOnce(probeError("删除版本失败", 500)).mockImplementationOnce(async () => {
        deleted = true;
        return { deleted: true };
    });
    function Harness() {
        const [currentNode, setCurrentNode] = useState(initialNode);
        return (
            <CanvasMediaVersionModal
                node={currentNode}
                projectId="proj-delete"
                onClose={vi.fn()}
                onAdopt={vi.fn(() => true)}
                onDelete={(nodeId, versionId, extraVersions) => {
                    onDeleteSpy(nodeId, versionId, extraVersions);
                    const next = applyRemovedMediaVersion([currentNode], nodeId, versionId)[0];
                    if (next === currentNode) return false;
                    setCurrentNode(next);
                    return true;
                }}
                onExtract={vi.fn()}
            />
        );
    }
    render(<Harness />);
    await waitFor(() => expect(document.querySelector('[data-version-id="remote-v3"]')).not.toBeNull());
    fireEvent.click(document.querySelector('[data-version-id="v2"]')!);
    fireEvent.click(screen.getByRole("button", { name: "删除此版本" }));
    fireEvent.click(await screen.findByRole("button", { name: /^删\s*除$/ }));
    await waitFor(() => expect(apiMocks.remove).toHaveBeenCalledTimes(1));
    expect(apiMocks.remove.mock.calls[0]?.[2]).toBeInstanceOf(AbortSignal);
    await waitFor(() => expect(screen.getAllByRole("alert").some((node) => node.textContent?.includes("删除版本失败"))).toBe(true));
    expect(onDeleteSpy).not.toHaveBeenCalled();
    expect(document.querySelector('[data-version-id="v2"]')).not.toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "删除此版本" }));
    fireEvent.click(await screen.findByRole("button", { name: /^删\s*除$/ }));
    await waitFor(() => expect(onDeleteSpy).toHaveBeenCalledWith("img", "v2", expect.any(Array)));
    await waitFor(() => expect(document.querySelector('[data-version-id="v2"]')).toBeNull());
    expect(document.querySelector('[data-version-id="remote-v3"]')).not.toBeNull();
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
    // 删除成功后节点版本列表已移除 v2，重新触发同步不会把已删版本重新登记/复活。
    const v2Registrations = apiMocks.register.mock.calls.filter(([, input]) => (input as { id?: string }).id === "v2").length;
    expect(v2Registrations).toBe(1);
});

test("本地裁剪暂存区与乱序父子版本严格按父→子拓扑序登记，避免父版本缺失冲突", async () => {
    apiMocks.hasRemoteSession.mockReturnValue(true);
    const grandChild = {
        id: "v3",
        number: 3,
        createdAt: "2026-01-03T00:00:00Z",
        source: "generate" as const,
        parentVersionId: "v2",
        media: { content: "/v3", storageKey: "resource:v3" },
    };
    const archived = {
        id: "v1",
        number: 1,
        createdAt: "2026-01-01T00:00:00Z",
        source: "generate" as const,
        media: { content: "/v1", storageKey: "resource:v1" },
    };
    const localChild = {
        id: "v2",
        number: 2,
        createdAt: "2026-01-02T00:00:00Z",
        source: "generate" as const,
        parentVersionId: "v1",
        media: { content: "/v2", storageKey: "resource:v2" },
    };
    expect(sortMediaVersionsTopologically([grandChild, localChild, archived]).map((item) => item.id)).toEqual(["v1", "v2", "v3"]);
    const onVersionsSynced = vi.fn();
    render(
        <CanvasMediaVersionModal
            node={{ ...node, metadata: { ...node.metadata, mediaVersions: [grandChild, localChild], mediaVersionArchive: [archived], currentMediaVersionId: "v3", content: "/v3", storageKey: "resource:v3" } }}
            projectId="proj-archive"
            onClose={vi.fn()}
            onAdopt={vi.fn(() => true)}
            onDelete={vi.fn(() => true)}
            onExtract={vi.fn()}
            onVersionsSynced={onVersionsSynced}
        />,
    );
    await waitFor(() => expect(apiMocks.register).toHaveBeenCalledTimes(3));
    expect(apiMocks.register.mock.calls[0][1].id).toBe("v1");
    expect(apiMocks.register.mock.calls[1][1].id).toBe("v2");
    expect(apiMocks.register.mock.calls[1][1].parentVersionId).toBe("v1");
    expect(apiMocks.register.mock.calls[2][1].id).toBe("v3");
    expect(apiMocks.register.mock.calls[2][1].parentVersionId).toBe("v2");
    await waitFor(() => expect(onVersionsSynced).toHaveBeenCalledWith("img", [
        expect.objectContaining({ id: "v1" }),
        expect.objectContaining({ id: "v2" }),
        expect.objectContaining({ id: "v3" }),
    ]));
});

test("跨端版本可切换与恢复参数，远端旧版合并后不丢本地版本", async () => {
    const onAdopt = vi.fn(() => true);
    const onRestore = vi.fn(() => true);
    const onClose = vi.fn();
    apiMocks.list.mockResolvedValue({
        items: [
            {
                id: "remote-v9",
                nodeId: "img",
                number: 9,
                source: "generate",
                createdAt: "2026-01-09T00:00:00Z",
                parentVersionId: "v1",
                media: { content: "/old.png", storageKey: "resource:old" },
                generation: { prompt: "旧版提示词", model: "old-model" },
            },
        ],
        total: 2,
        page: 1,
        pageSize: 20,
        hasMore: false,
    });
    render(
        <CanvasMediaVersionModal
            node={node}
            projectId="proj-cross"
            onClose={onClose}
            onAdopt={onAdopt}
            onDelete={vi.fn(() => true)}
            onExtract={vi.fn()}
            onRestore={onRestore}
        />,
    );
    await waitFor(() => expect(document.querySelector('[data-version-id="remote-v9"]')).not.toBeNull());
    fireEvent.click(document.querySelector('[data-version-id="remote-v9"]')!);
    fireEvent.click(screen.getByRole("button", { name: "恢复此版参数" }));
    expect(onRestore).toHaveBeenCalledWith("img", "remote-v9", expect.arrayContaining([expect.objectContaining({ id: "remote-v9" })]));
    fireEvent.click(screen.getByRole("button", { name: "切换到 V9" }));
    expect(onAdopt).toHaveBeenCalledWith("img", "remote-v9", expect.arrayContaining([expect.objectContaining({ id: "remote-v9" })]));
    expect(onClose).toHaveBeenCalled();
});

test("登记媒体版本前先同步父画布，同步失败阻断孤儿版本 POST；清理暂存区不二次 POST/GET", async () => {
    apiMocks.hasRemoteSession.mockReturnValue(true);
    const callOrder: string[] = [];
    apiMocks.saveRemoteCanvasIfDirty.mockImplementationOnce(async () => {
        callOrder.push("sync-parent");
        return true;
    });
    apiMocks.register.mockImplementation(async (_canvasId: string, input: { id?: string; nodeId: string; source: "generate" | "upload"; media: unknown }) => {
        callOrder.push(`register:${input.id}`);
        return {
            id: input.id || "server-v",
            nodeId: input.nodeId,
            number: input.id === "v2" ? 2 : 1,
            source: input.source,
            createdAt: "2026-01-01T00:00:00Z",
            media: input.media,
        };
    });

    const archived = {
        id: "v1",
        number: 1,
        createdAt: "2026-01-01T00:00:00Z",
        source: "generate" as const,
        media: { content: "/v1", storageKey: "resource:v1" },
    };
    const localChild = {
        id: "v2",
        number: 2,
        createdAt: "2026-01-02T00:00:00Z",
        source: "generate" as const,
        parentVersionId: "v1",
        media: { content: "/v2", storageKey: "resource:v2" },
    };

    function Harness() {
        const [currentNode, setCurrentNode] = useState<CanvasNodeData>({
            ...node,
            metadata: { ...node.metadata, mediaVersions: [localChild], mediaVersionArchive: [archived], currentMediaVersionId: "v2", content: "/v2", storageKey: "resource:v2" },
        });
        return (
            <CanvasMediaVersionModal
                node={currentNode}
                projectId="proj-sync-first"
                onClose={vi.fn()}
                onAdopt={vi.fn(() => true)}
                onDelete={vi.fn(() => true)}
                onExtract={vi.fn()}
                onVersionsSynced={() => {
                    // 模拟同步成功后清空暂存区 mediaVersionArchive，触发父组件重渲染
                    setCurrentNode((prev) => ({ ...prev, metadata: { ...prev.metadata, mediaVersionArchive: undefined } }));
                }}
            />
        );
    }

    const { unmount } = render(<Harness />);
    await waitFor(() => expect(apiMocks.register).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(apiMocks.list).toHaveBeenCalledTimes(1));
    expect(callOrder).toEqual(["sync-parent", "register:v1", "register:v2"]);
    // 清理 mediaVersionArchive 后不得二次触发 POST 或 GET
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(apiMocks.register).toHaveBeenCalledTimes(2);
    expect(apiMocks.list).toHaveBeenCalledTimes(1);
    unmount();

    // 若父画布同步失败，绝不发起 registerCanvasMediaVersion POST
    apiMocks.register.mockClear();
    apiMocks.saveRemoteCanvasIfDirty.mockRejectedValueOnce(new Error("网络断开"));
    render(
        <CanvasMediaVersionModal
            node={node}
            projectId="proj-sync-fail"
            onClose={vi.fn()}
            onAdopt={vi.fn(() => true)}
            onDelete={vi.fn(() => true)}
            onExtract={vi.fn()}
        />,
    );
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("父画布尚未同步到云端");
    expect(apiMocks.register).not.toHaveBeenCalled();
});
