import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";

import type { AuthUser } from "@/shared/api/auth";
import { appQueryClient } from "@/shared/lib/query-client";
import { isCanvasDraftProject, selectCanvasProject, useCanvasStore } from "@/features/canvas";
import { useCanvasProjectRestore } from "./use-canvas-project-restore";

const loadCanvasProjectForEditingMock = vi.hoisted(() => vi.fn());
const ensureCanvasNodeAssetMock = vi.hoisted(() => vi.fn());
const hasRemoteSessionMock = vi.hoisted(() => ({ value: false }));

vi.mock("../use-canvas-sync-polling", () => ({
    useCanvasSyncPolling: vi.fn(),
}));

vi.mock("../canvas-page-shared", async (importOriginal) => ({
    ...(await importOriginal<typeof import("../canvas-page-shared")>()),
    hydrateCanvasImages: async (nodes: unknown[]) => nodes,
}));

vi.mock("@/shared/runtime-bridge", async (importOriginal) => ({
    ...(await importOriginal<typeof import("@/shared/runtime-bridge")>()),
    hasRemoteUserDataSyncSession: () => hasRemoteSessionMock.value,
    ensureCanvasNodeAsset: (...args: unknown[]) => ensureCanvasNodeAssetMock(...args),
    loadAssetsForUse: vi.fn(async () => undefined),
    loadCanvasProjectForEditing: (...args: unknown[]) => loadCanvasProjectForEditingMock(...args),
    subscribeRemoteUserDataReady: () => () => undefined,
    registerCanvasGenerationLiveProject: () => () => undefined,
    createCanvasGenerationLiveProjectAdapter: () => ({}),
}));

vi.mock("@/shared/media/image-storage", async (importOriginal) => ({
    ...(await importOriginal<typeof import("@/shared/media/image-storage")>()),
    deleteImagePreviews: async () => undefined,
    deleteUnusedImagePreviews: async () => undefined,
    ensureImagePreview: async () => undefined,
}));

vi.mock("@/features/canvas/services/canvas-edit-leases", async (importOriginal) => ({
    ...(await importOriginal<typeof import("@/features/canvas/services/canvas-edit-leases")>()),
    canvasEditLeases: { input: vi.fn() },
}));

vi.mock("@/shared/lib/user-scope", async (importOriginal) => ({
    ...(await importOriginal<typeof import("@/shared/lib/user-scope")>()),
    getActiveUserScope: () => "user:u1",
}));

function user(id: string, credits = 0): AuthUser {
    return { id, username: id, role: "user", credits } as unknown as AuthUser;
}

type RestoreDeps = Parameters<typeof useCanvasProjectRestore>[0];

function createPage() {
    const project = {
        id: "project-1",
        title: "测试画布",
        nodes: [],
        connections: [],
        chatSessions: [],
        activeChatId: null,
        agentConfig: null,
        backgroundMode: "dots",
        showImageInfo: false,
        viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 280 },
        agentPanel: { open: true, width: 469 },
    };
    const setProjectLoaded = vi.fn();
    const openProject = vi.fn(() => project);
    const noop = vi.fn();
    const ref = <T,>(value: T) => ({ current: value });
    const page = {
        projectId: "project-1",
        message: { warning: vi.fn(), info: vi.fn() },
        authReady: true,
        authUser: user("u1"),
        navigate: vi.fn(),
        historyRef: ref({ past: [], future: [] }),
        lastHistoryRef: ref({ nodes: [], connections: [], backgroundMode: "dots", showImageInfo: false }),
        historyCommitTimerRef: ref<ReturnType<typeof setTimeout> | null>(null),
        viewportSaveTimerRef: ref<ReturnType<typeof setTimeout> | null>(null),
        sidePanelSaveTimerRef: ref<ReturnType<typeof setTimeout> | null>(null),
        historyPausedRef: ref(false),
        autoSavedTaskIdsRef: ref(new Set<string>()),
        hydrated: true,
        openProject,
        updateProject: noop,
        currentProject: project,
        nodesRef: ref([]),
        projectReloadToken: 0,
        nodes: [],
        setNodes: noop,
        connections: [],
        setConnections: noop,
        chatSessions: [],
        setChatSessions: noop,
        activeChatId: null,
        setActiveChatId: noop,
        agentConfig: null,
        setAgentConfig: noop,
        setInitialAgentRequest: noop,
        viewport: { x: 0, y: 0, k: 1 },
        setViewport: noop,
        selectedNodeIds: new Set<string>(),
        connectingParams: null,
        connectionTargetNodeId: null,
        pendingConnectionCreate: null,
        selectionBox: null,
        backgroundMode: "dots",
        setBackgroundMode: noop,
        showImageInfo: false,
        setShowImageInfo: noop,
        sidePanel: { open: false, width: 280 },
        setSidePanel: noop,
        projectLoaded: false,
        setProjectLoaded,
        agentPanel: { open: true, width: 469 },
        setAgentPanel: noop,
        assistantMounted: true,
        setAssistantMounted: noop,
        setHistoryState: noop,
        setReferencePickerNodeId: noop,
        previewSourcesRef: ref(new Map<string, string>()),
        consumedAgentRequestProjectRef: ref<string | null>(null),
        connectionsRef: ref([]),
        selectedNodeIdsRef: ref(new Set<string>()),
        viewportRef: ref({ x: 0, y: 0, k: 1 }),
        connectingParamsRef: ref(null),
        connectionTargetNodeIdRef: ref(null),
        selectionBoxRef: ref(null),
        pendingConnectionCreateRef: ref(null),
        nodeTaskRunsRef: ref(new Map()),
    };
    return { page: page as unknown as RestoreDeps, openProject, setProjectLoaded };
}

test("同一用户刷新 /auth/me 返回新对象时不会重新恢复项目并卸载助手", async () => {
    const { page, openProject, setProjectLoaded } = createPage();
    const { rerender } = renderHook(({ authUser }: { authUser: AuthUser }) => useCanvasProjectRestore({ ...page, authUser }), { initialProps: { authUser: user("u1", 10) } });
    await waitFor(() => expect(setProjectLoaded).toHaveBeenCalledWith(true));
    expect(openProject).toHaveBeenCalledTimes(1);

    setProjectLoaded.mockClear();
    openProject.mockClear();

    await act(async () => {
        rerender({ authUser: user("u1", 25) });
    });

    expect(openProject).not.toHaveBeenCalled();
    expect(setProjectLoaded).not.toHaveBeenCalled();
});

test("切换到另一个账号时仍会重新恢复项目", async () => {
    const { page, openProject, setProjectLoaded } = createPage();
    const { rerender } = renderHook(({ authUser }: { authUser: AuthUser }) => useCanvasProjectRestore({ ...page, authUser }), { initialProps: { authUser: user("u1") } });
    await waitFor(() => expect(setProjectLoaded).toHaveBeenCalledWith(true));
    openProject.mockClear();
    setProjectLoaded.mockClear();

    await act(async () => {
        rerender({ authUser: user("u2") });
    });

    await waitFor(() => expect(setProjectLoaded).toHaveBeenCalledWith(true));
    expect(openProject).toHaveBeenCalledTimes(1);
});

afterEach(() => {
    hasRemoteSessionMock.value = false;
    loadCanvasProjectForEditingMock.mockReset();
    ensureCanvasNodeAssetMock.mockReset();
    window.history.replaceState(null, "");
    useCanvasStore.setState({ projects: [], draftProjects: {}, localVersionById: {}, saveStatusById: {}, saveDetailById: {} });
});

test("刷新未物化草稿页时按 history.state.usr.canvasDraft 无感恢复并跳过远端加载（零 404）", async () => {
    hasRemoteSessionMock.value = true;
    const { page, setProjectLoaded } = createPage();
    window.history.replaceState({ usr: { canvasDraft: { id: "draft-refresh-1", title: "刚建的草稿", scope: "user:u1" } } }, "");

    renderHook(() =>
        useCanvasProjectRestore({
            ...page,
            projectId: "draft-refresh-1",
            openProject: (id: string) => useCanvasStore.getState().openProject(id),
            authUser: user("u1"),
        }),
    );

    await waitFor(() => expect(setProjectLoaded).toHaveBeenCalledWith(true));
    expect(isCanvasDraftProject(useCanvasStore.getState(), "draft-refresh-1")).toBe(true);
    expect(selectCanvasProject(useCanvasStore.getState(), "draft-refresh-1")?.title).toBe("刚建的草稿");
    expect(loadCanvasProjectForEditingMock).not.toHaveBeenCalled();
    expect(page.navigate).not.toHaveBeenCalled();
});

test("空白草稿态走默认本地 Agent 权限零 404 拉取，物化并落库拿到 revision 后恢复远端权限查询", async () => {
    const draftId = useCanvasStore.getState().createProject("草稿权限测试");
    const draftProject = selectCanvasProject(useCanvasStore.getState(), draftId)!;
    const { page, setProjectLoaded } = createPage();

    const { rerender, unmount } = renderHook(
        ({ currentProject }: { currentProject: typeof draftProject }) =>
            useCanvasProjectRestore({
                ...page,
                projectId: draftId,
                currentProject,
                openProject: (id: string) => useCanvasStore.getState().openProject(id),
                authUser: user("u1"),
            }),
        { initialProps: { currentProject: draftProject } },
    );

    await waitFor(() => expect(setProjectLoaded).toHaveBeenCalledWith(true));

    // 草稿态下：query defaults 返回本地默认权限且 staleTime=Infinity，不触发远端 404 请求
    const draftDefaults = appQueryClient.getQueryDefaults(["canvas-permission", "u1", draftId, "conv-1"]);
    expect(draftDefaults?.staleTime).toBe(Infinity);
    const initialData = typeof draftDefaults?.initialData === "function" ? draftDefaults.initialData() : draftDefaults?.initialData;
    expect(initialData).toMatchObject({ mode: "request_approval", version: 0 });

    // 物化后尚未落库拿到 revision（revision=undefined）：仍保持草稿默认权限避免 404
    act(() => {
        useCanvasStore.getState().renameProject(draftId, "刚物化待同步");
    });
    const materializedUnpersisted = selectCanvasProject(useCanvasStore.getState(), draftId)!;
    rerender({ currentProject: materializedUnpersisted });
    expect(appQueryClient.getQueryDefaults(["canvas-permission", "u1", draftId, "conv-1"])?.staleTime).toBe(Infinity);

    // 同步入云拿到 revision=1 后：清除草稿 defaults，恢复正常远端权限查询
    const persistedProject = { ...materializedUnpersisted, revision: 1 };
    rerender({ currentProject: persistedProject });
    expect(appQueryClient.getQueryDefaults(["canvas-permission", "u1", draftId, "conv-1"])?.staleTime).toBeUndefined();

    unmount();
});

test("画布恢复时已绑定权威 assetId 的生成成功节点不再重复补登记，未绑定节点仍正常补登记", async () => {
    hasRemoteSessionMock.value = true;
    ensureCanvasNodeAssetMock.mockResolvedValue({ assetId: "ua-new-1", created: true, syncPending: false });
    const { page } = createPage();
    const boundNode = {
        id: "node-bound",
        type: "image",
        title: "电音赛博01",
        position: { x: 0, y: 0 },
        width: 300,
        height: 300,
        metadata: {
            taskId: "task-1",
            assetId: "ua-already-saved",
            content: "/api/v1/resources/r1/file",
            storageKey: "resource:r1",
            status: "success",
        },
    };
    const unboundNode = {
        id: "node-unbound",
        type: "image",
        title: "待补登记节点",
        position: { x: 400, y: 0 },
        width: 300,
        height: 300,
        metadata: {
            taskId: "task-2",
            content: "/api/v1/resources/r2/file",
            storageKey: "resource:r2",
            status: "success",
        },
    };

    renderHook(() =>
        useCanvasProjectRestore({
            ...page,
            projectLoaded: true,
            nodes: [boundNode, unboundNode] as unknown as RestoreDeps["nodes"],
        }),
    );

    await waitFor(() => expect(ensureCanvasNodeAssetMock).toHaveBeenCalledTimes(1));
    expect(ensureCanvasNodeAssetMock).toHaveBeenCalledWith(
        expect.objectContaining({
            canvasId: "project-1",
            taskId: "task-2",
            node: expect.objectContaining({ id: "node-unbound" }),
        }),
    );
});
