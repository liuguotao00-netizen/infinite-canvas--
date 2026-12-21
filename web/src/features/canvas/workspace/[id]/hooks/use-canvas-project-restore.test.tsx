import { act, renderHook, waitFor } from "@testing-library/react";
import { expect, test, vi } from "vitest";

import type { AuthUser } from "@/shared/api/auth";
import { useCanvasProjectRestore } from "./use-canvas-project-restore";

vi.mock("../use-canvas-sync-polling", () => ({
    useCanvasSyncPolling: vi.fn(),
}));

vi.mock("../canvas-page-shared", async (importOriginal) => ({
    ...(await importOriginal<typeof import("../canvas-page-shared")>()),
    hydrateCanvasImages: async (nodes: unknown[]) => nodes,
}));

vi.mock("@/shared/runtime-bridge", async (importOriginal) => ({
    ...(await importOriginal<typeof import("@/shared/runtime-bridge")>()),
    hasRemoteUserDataSyncSession: () => false,
    subscribeRemoteUserDataReady: () => () => undefined,
    registerCanvasGenerationLiveProject: () => () => undefined,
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
