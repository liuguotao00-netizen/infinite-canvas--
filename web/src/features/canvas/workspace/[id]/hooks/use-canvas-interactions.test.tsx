// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const bridgeMocks = vi.hoisted(() => ({
    deleteCanvasProjectsWithRemoteSync: vi.fn(async () => undefined),
}));

const selectionControllerSpy = vi.hoisted(() => ({
    lastOptions: null as { projectId: string; isDraftProject?: boolean } | null,
}));

vi.mock("@/shared/runtime-bridge", () => ({
    deleteCanvasProjectsWithRemoteSync: bridgeMocks.deleteCanvasProjectsWithRemoteSync,
    hasRemoteUserDataSyncSession: vi.fn(() => false),
    saveRemoteCanvasIfDirty: vi.fn(async () => false),
}));

vi.mock("./use-canvas-selection-controller", () => ({
    useCanvasSelectionController: (options: { projectId: string; isDraftProject?: boolean }) => {
        selectionControllerSpy.lastOptions = options;
        return { startCanvasSelection: vi.fn(), handleNodeMouseDown: vi.fn() };
    },
}));

vi.mock("./use-canvas-connection", () => ({
    useCanvasConnection: () => ({}),
}));

vi.mock("../use-canvas-clipboard", () => ({
    useCanvasClipboard: () => ({ clipboardRef: { current: null }, copySelectedNodes: vi.fn(), pasteCopiedNodes: vi.fn() }),
}));

vi.mock("../canvas-shortcut-commands", () => ({
    registerCanvasShortcutCommands: () => () => undefined,
}));

vi.mock("../use-canvas-shortcuts", () => ({
    useCanvasShortcuts: vi.fn(),
}));

import { canvasDraftNavigationState, useCanvasStore } from "@/features/canvas";
import { setActiveUserScope } from "@/shared/lib/user-scope";
import { useUserStore } from "@/shared/stores/use-user-store";
import { CanvasNodeType } from "@/shared/types/canvas";
import { useCanvasInteractions } from "./use-canvas-interactions";

function renderInteractions(projectId: string, isDraftProject: boolean) {
    const navigate = vi.fn();
    const cleanupAssetImages = vi.fn();
    const message = {
        success: vi.fn(),
        warning: vi.fn(),
        error: vi.fn(),
        info: vi.fn(),
    };
    const page = {
        message,
        navigate,
        historyPausedRef: { current: false },
        containerRef: { current: null },
        rafRef: { current: null },
        nodeDraggingRef: { current: false },
        alignmentContextRef: { current: null },
        dragRef: { current: { isDraggingNode: false, hasMoved: false, startX: 0, startY: 0, initialSelectedNodes: [], clickedGroupId: null } },
        effectiveConfig: {},
        cleanupAssetImages,
        createProject: useCanvasStore.getState().createProject,
        renameProject: useCanvasStore.getState().renameProject,
        deleteProjects: useCanvasStore.getState().deleteProjects,
        currentProject: undefined,
        isDraftProject,
        nodesRef: { current: [] },
        setNodes: vi.fn(),
        setConnections: vi.fn(),
        setConnectingParams: vi.fn(),
        setChatSessions: vi.fn(),
        setActiveChatId: vi.fn(),
        setAgentConfig: vi.fn(),
        size: { width: 1200, height: 800 },
        setSelectedNodeIds: vi.fn(),
        setAgentReferenceNodeClick: vi.fn(),
        selectedConnectionId: null,
        setSelectedConnectionId: vi.fn(),
        connectionStyle: "bezier" as const,
        setHoveredNodeId: vi.fn(),
        setConnectionTargetNodeId: vi.fn(),
        setConnectionApproach: vi.fn(),
        setNodeStackOrder: vi.fn(),
        setPendingConnectionCreate: vi.fn(),
        setSelectionBox: vi.fn(),
        setContextMenu: vi.fn(),
        setNodeCreatePosition: vi.fn(),
        setToolbarNodeId: vi.fn(),
        nodeImageSettingsOpen: false,
        setDialogNodeId: vi.fn(),
        setInfoNodeId: vi.fn(),
        setCropNodeId: vi.fn(),
        setTitleEditing: vi.fn(),
        titleDraft: "",
        setTitleDraft: vi.fn(),
        setIsNodeDragging: vi.fn(),
        setDropTargetGroupId: vi.fn(),
        cancelInteractionMode: vi.fn(),
        referencePickerNodeId: null,
        resolvedAgentConfig: {
            imageQuality: "1K",
            imageSize: "1:1",
            vquality: "720p",
            videoSize: "16:9",
            maxCredits: 200,
            maxSteps: 0,
            maxGenerationTasks: 0,
            maxVideoSeconds: 0,
        },
        connectionsRef: { current: [] },
        selectedNodeIdsRef: { current: new Set<string>() },
        viewportRef: { current: { x: 0, y: 0, k: 1 } },
        selectionBoxRef: { current: null },
        projectId,
        commitProjectPatch: vi.fn(),
    };
    const extras = {
        viewport: {
            screenToCanvas: (x: number, y: number) => ({ x, y }),
            getCanvasCenter: () => ({ x: 0, y: 0 }),
            zoomCanvasIn: vi.fn(),
            zoomCanvasOut: vi.fn(),
            zoomToActualSize: vi.fn(),
            fitCanvasContent: vi.fn(),
            fitCanvasSelection: vi.fn(),
        },
        nodeActions: {
            deleteNodes: vi.fn(),
            deleteConnection: vi.fn(),
            createGroupFromSelection: vi.fn(),
            deselectCanvas: vi.fn(),
        },
        editor: { interaction: {}, tools: {} },
        imports: {
            createImageFileNode: vi.fn(),
            createVideoFileNode: vi.fn(),
        },
    };
    const hook = renderHook(() => useCanvasInteractions(page as never, extras as never));
    return { ...hook, navigate, cleanupAssetImages };
}

describe("useCanvasInteractions 空白草稿删除防复活与状态透传 (P1-5)", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        selectionControllerSpy.lastOptions = null;
        setActiveUserScope("user:u1");
        useUserStore.setState({ user: { id: "u1", username: "u1", role: "user" } as never, isReady: true });
        useCanvasStore.setState({
            hydrated: true,
            projects: [],
            draftProjects: {},
            localVersionById: {},
            saveStatusById: {},
            saveDetailById: {},
        });
        window.history.replaceState(null, "");
    });

    afterEach(() => {
        window.history.replaceState(null, "");
    });

    test("删除未物化空白草稿同步清理 draftProjects 与 history.state.canvasDraft，零远端删草稿请求且 replace 跳 /canvas", () => {
        const draftId = useCanvasStore.getState().createProject("待删除空白草稿");
        window.history.replaceState({ usr: canvasDraftNavigationState(draftId) }, "");

        const { result, navigate, cleanupAssetImages } = renderInteractions(draftId, true);
        expect(selectionControllerSpy.lastOptions).toMatchObject({ projectId: draftId, isDraftProject: true });

        act(() => {
            result.current.deleteCurrentProject();
        });

        expect(bridgeMocks.deleteCanvasProjectsWithRemoteSync).not.toHaveBeenCalled();
        expect(useCanvasStore.getState().draftProjects[draftId]).toBeUndefined();
        const historyState = window.history.state as { usr?: { canvasDraft?: unknown }; canvasDraft?: unknown } | null;
        expect(historyState?.usr?.canvasDraft).toBeUndefined();
        expect(historyState?.canvasDraft).toBeUndefined();
        expect(cleanupAssetImages).toHaveBeenCalledTimes(1);
        expect(navigate).toHaveBeenCalledWith("/canvas", { replace: true });
    });

    test("删除已物化画布继续走 deleteCanvasProjectsWithRemoteSync 远端同步删除链路", async () => {
        const id = useCanvasStore.getState().createProject("正式画布");
        useCanvasStore.getState().updateProject(id, {
            nodes: [{ id: "n1", type: CanvasNodeType.Text, title: "t", position: { x: 0, y: 0 }, width: 200, height: 100 }],
        });

        const { result, navigate, cleanupAssetImages } = renderInteractions(id, false);
        await act(async () => {
            result.current.deleteCurrentProject();
            await Promise.resolve();
        });

        expect(bridgeMocks.deleteCanvasProjectsWithRemoteSync).toHaveBeenCalledWith([id]);
        expect(cleanupAssetImages).toHaveBeenCalledTimes(1);
        expect(navigate).toHaveBeenCalledWith("/canvas");
    });
});
