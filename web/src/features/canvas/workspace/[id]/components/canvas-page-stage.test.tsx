// @vitest-environment jsdom
import type { MouseEvent as ReactMouseEvent, PointerEvent as ReactPointerEvent, ReactNode } from "react";
import { cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import type { CanvasPageModel } from "../canvas-page-model";
import { CanvasPageStage } from "./canvas-page-stage";

const captured = {
    canvasProps: null as null | {
        hitTestConnection?: unknown;
        onConnectionSelect?: unknown;
        onCanvasMouseDown?: (event: ReactPointerEvent<HTMLDivElement>) => void;
        onCanvasDeselect?: () => void;
        onCanvasDoubleClick?: (event: ReactMouseEvent<HTMLDivElement>) => void;
        onContextMenu?: (event: ReactMouseEvent) => void;
    },
    worldProps: null as null | {
        fullscreenPreviewOpen?: boolean;
        onNodeContextMenu?: (event: ReactMouseEvent, id: string) => void;
        onNodeMouseDown?: (event: ReactPointerEvent, id: string) => void;
        onConnectionContextMenu?: (event: ReactMouseEvent<SVGPathElement>, conn: { id: string; fromNodeId: string; toNodeId: string }) => void;
    },
};

vi.mock("../../components/canvas-top-bar", () => ({ CanvasTopBar: () => null }));
vi.mock("../../components/canvas-share-modal", () => ({ CanvasShareModal: () => null }));
vi.mock("../../components/canvas-floating-nav", () => ({ CanvasFloatingNav: () => null }));
vi.mock("../../components/canvas-side-panel", () => ({ CanvasSidePanel: () => null }));
vi.mock("../../components/canvas-leafer-graphics-layer", () => ({ CanvasLeaferGraphicsLayer: () => null }));
vi.mock("../../components/canvas-connection-drafts", () => ({ CanvasConnectionDrafts: () => null }));
vi.mock("../../components/canvas-node-create-menus", () => ({ ConnectionCreateMenu: () => null, NodeCreateMenu: () => null }));
vi.mock("../../components/canvas-gesture-render-window", () => ({
    CanvasGestureRenderWindow: ({ children }: { children: (nodes: unknown[], conns: unknown[]) => ReactNode }) => <>{children([], [])}</>,
}));
vi.mock("../../components/mfncanvas", () => ({
    InfiniteCanvas: (props: Record<string, unknown> & { children?: ReactNode }) => {
        captured.canvasProps = props as typeof captured.canvasProps;
        return <div data-testid="mock-infinite-canvas">{props.children}</div>;
    },
}));
vi.mock("../../components/canvas-world-layers", () => ({
    CanvasWorldLayers: (props: Record<string, unknown>) => {
        captured.worldProps = props as typeof captured.worldProps;
        return <div data-testid="mock-world-layers" />;
    },
}));

function makeStageView(batchConnectActive: boolean) {
    const noop = vi.fn();
    const setContextMenu = vi.fn();
    const cancelBatchConnect = vi.fn();
    const completeBatchConnect = vi.fn();
    const handleCanvasMouseDown = vi.fn();
    const handleCanvasContextMenu = vi.fn();
    const handleCanvasDoubleClick = vi.fn();
    const deselectCanvas = vi.fn();
    const handleNodeMouseDown = vi.fn();

    const view = {
        editor: {
            viewport: {},
            interaction: { current: null, cancel: noop },
            connection: { close: noop },
        },
        state: {
            navigate: noop,
            message: { info: noop, warning: noop, error: noop, success: noop },
            containerRef: { current: null },
            assetInsertPositionRef: { current: null },
            draggedAssetPayloadRef: { current: null },
            effectiveConfig: {},
            currentProject: { title: "测试画布" },
            isDraftProject: false,
            theme: canvasThemes.dark,
            nodesRef: { current: [] },
            shareOpen: false,
            setShareOpen: noop,
            nodes: [],
            viewport: { x: 0, y: 0, k: 1 },
            canvasTool: "select",
            size: { width: 1200, height: 800 },
            selectedNodeIds: new Set(["n1", "n2"]),
            setSelectedNodeIds: noop,
            selectedConnectionId: null,
            setSelectedConnectionId: noop,
            reconnectingConnectionId: null,
            hoveredNodeId: null,
            setHoveredNodeId: noop,
            connectingParams: null,
            connectionTargetNodeId: null,
            connectionApproach: null,
            pendingConnectionCreate: null,
            selectionBox: null,
            setContextMenu,
            nodeCreatePosition: null,
            setNodeCreatePosition: noop,
            backgroundMode: "lines",
            connectionStyle: "bezier",
            showImageInfo: false,
            hideNodeConnections: false,
            sidePanel: { open: false, width: 280 },
            setSidePanel: noop,
            sidePanelTab: "canvas",
            shortcutsOpen: false,
            setShortcutsOpen: noop,
            setAssetPickerOpen: noop,
            setAssetPickerTab: noop,
            setToolbarNodeId: noop,
            setNodeImageSettingsOpen: noop,
            dialogNodeId: null,
            setDialogNodeId: noop,
            setOpenDirectorNodeId: noop,
            previewNodeId: null as string | null,
            setPreviewNodeId: noop,
            setMediaVersionNodeId: noop,
            agentPanel: { open: false, width: 390 },
            setAgentPanel: noop,
            setAssistantMounted: noop,
            titleEditing: false,
            setTitleEditing: noop,
            titleDraft: "",
            setTitleDraft: noop,
            historyState: { canUndo: false, canRedo: false },
            collapsingBatchIds: new Set(),
            openingBatchIds: new Set(),
            dropTargetGroupId: null,
            nodeStackOrder: [],
            referencePickerNodeId: null,
            isNodeDragging: false,
            projectId: "p1",
            registerPendingConnectionMenuLeaveHandler: () => noop,
        },
        tasks: { handleStopNode: noop, executeGeneration: noop, upgradeVideoDraftInPlace: noop, executeRetry: noop },
        history: { undoCanvas: noop, redoCanvas: noop },
        renderData: {
            hiddenGroupChildIds: new Set(),
            hiddenRenderNodeIds: new Set(),
            visibleNodes: [],
            visibleNodeIds: new Set(),
            nodeRenderLODById: new Map(),
            queryGesturePreview: () => [],
            spatialIndex: undefined,
            nodeById: new Map(),
            activeNodeId: null,
            batchChildCountById: new Map(),
            groupChildCountById: new Map(),
            stackMembersById: new Map(),
            batchMotionById: new Map(),
            relatedHighlight: { nodeIds: new Set(), connectionIds: new Set() },
            visibleConnections: [],
            configInputsById: new Map(),
            mentionReferencesByNodeId: new Map(),
            mediaReferencePanel: null,
            connectedNodesByNodeId: new Map(),
            referenceConnectedNodeIds: new Set(),
            videoFrameOptionsByNodeId: new Map(),
            videoResourceOptionsByNodeId: new Map(),
        },
        viewport: { toggleSidePanelTab: noop },
        nodeActions: {
            createNode: noop,
            deleteNodes: noop,
            deselectCanvas,
            toggleGroupCollapsed: noop,
            changeGroupAccentColor: noop,
            changeGroupFolderStyle: noop,
            toggleBatchExpanded: noop,
            setBatchPrimary: noop,
            handleNodeContentChange: noop,
            handleNodeTitleChange: noop,
            handleNodePromptChange: noop,
            handleConfigNodeChange: noop,
            openTextEditor: noop,
            convertNoteToText: noop,
        },
        stackActions: {
            focusedStackId: null,
            openStackFocus: noop,
            closeStackFocus: noop,
            createStackFromSelection: noop,
            addNodesToStack: noop,
            ungroupStack: noop,
            setStackCover: noop,
            removeMemberFromStack: noop,
        },
        nodeLayout: { handleNodeResize: noop, focusNode: noop },
        directorReference: {
            disconnectNodeReference: noop,
            moveNodeReference: noop,
            replaceNodeReferenceWithNode: noop,
            replaceNodeReferenceWithFile: noop,
            addNodeReferenceWithFiles: noop,
            openReferenceAssetPicker: noop,
            startNodeReferenceSelection: noop,
            selectNodeReference: noop,
        },
        imports: { handleUploadRequest: noop, handleDrop: noop, handleAssetInsert: noop },
        interactions: {
            createConnectedNode: noop,
            createAndOpenProject: noop,
            deleteCurrentProject: noop,
            handleCanvasMouseDown,
            handleNodeMouseDown,
            handleSelectConnection: noop,
            hitTestConnection: noop,
            handleConnectStart: noop,
            handleReconnectStart: noop,
            startTitleEditing: noop,
            finishTitleEditing: noop,
            handleCanvasContextMenu,
            handleCanvasDoubleClick,
            connectionDisabledReason: () => null,
        },
        extraTools: {
            focusMode: false,
            batchConnectActive,
            cancelBatchConnect,
            completeBatchConnect,
            setHistoryOpen: noop,
            handlePanoramaCaptureCurrentView: noop,
            handlePanoramaExportFourViews: noop,
        },
        anchorCards: {
            openAnchorCardEditor: noop,
            openAnchorCardLibrary: noop,
            remoteRevisionById: {},
        },
    } as unknown as CanvasPageModel;

    return {
        view,
        setContextMenu,
        cancelBatchConnect,
        completeBatchConnect,
        handleCanvasMouseDown,
        handleCanvasContextMenu,
        handleCanvasDoubleClick,
        deselectCanvas,
        handleNodeMouseDown,
    };
}

describe("CanvasPageStage batchConnecting 交互收口", () => {
    afterEach(() => {
        captured.canvasProps = null;
        captured.worldProps = null;
        cleanup();
    });

    test("batchConnectActive 时右键节点拦截且不弹菜单，各类点击空白均退出批量连线回到 idle", () => {
        const ctx = makeStageView(true);
        render(<CanvasPageStage view={ctx.view} />);

        // 1. 屏蔽连线命中，避免点空白误选连线
        expect(captured.canvasProps?.hitTestConnection).toBeUndefined();
        expect(captured.canvasProps?.onConnectionSelect).toBeUndefined();

        // 2. 右键节点拦截并 preventDefault，绝不弹出右键菜单
        const nodeMenuEvent = {
            preventDefault: vi.fn(),
            stopPropagation: vi.fn(),
            clientX: 100,
            clientY: 200,
        } as unknown as ReactMouseEvent;
        captured.worldProps?.onNodeContextMenu?.(nodeMenuEvent, "n3");
        expect(nodeMenuEvent.preventDefault).toHaveBeenCalledTimes(1);
        expect(nodeMenuEvent.stopPropagation).toHaveBeenCalledTimes(1);
        expect(ctx.setContextMenu).not.toHaveBeenCalled();

        // 3. 普通/修饰键左键点空白 -> 退出 batchConnecting，不误启动框选
        captured.canvasProps?.onCanvasMouseDown?.({ button: 0, shiftKey: true } as unknown as ReactPointerEvent<HTMLDivElement>);
        expect(ctx.cancelBatchConnect).toHaveBeenCalledTimes(1);
        expect(ctx.handleCanvasMouseDown).not.toHaveBeenCalled();

        // 4. 抓手/Space 单击空白 -> 退出 batchConnecting，不误清原选区
        captured.canvasProps?.onCanvasDeselect?.();
        expect(ctx.cancelBatchConnect).toHaveBeenCalledTimes(2);
        expect(ctx.deselectCanvas).not.toHaveBeenCalled();

        // 5. 右键单击空白 -> 阻止默认菜单并退出 batchConnecting
        const blankContextEvent = { preventDefault: vi.fn(), clientX: 50, clientY: 60 } as unknown as ReactMouseEvent;
        captured.canvasProps?.onContextMenu?.(blankContextEvent);
        expect(blankContextEvent.preventDefault).toHaveBeenCalledTimes(1);
        expect(ctx.cancelBatchConnect).toHaveBeenCalledTimes(3);
        expect(ctx.handleCanvasContextMenu).not.toHaveBeenCalled();

        // 6. 双击空白 -> 退出 batchConnecting，不弹新建节点菜单
        captured.canvasProps?.onCanvasDoubleClick?.({ clientX: 50, clientY: 60 } as unknown as ReactMouseEvent<HTMLDivElement>);
        expect(ctx.cancelBatchConnect).toHaveBeenCalledTimes(4);
        expect(ctx.handleCanvasDoubleClick).not.toHaveBeenCalled();
    });

    test("非批量连线态下右键节点与点击空白均恢复常规交互", () => {
        const ctx = makeStageView(false);
        render(<CanvasPageStage view={ctx.view} />);

        expect(captured.canvasProps?.hitTestConnection).toBeDefined();
        expect(captured.canvasProps?.onConnectionSelect).toBeDefined();

        const nodeMenuEvent = {
            preventDefault: vi.fn(),
            stopPropagation: vi.fn(),
            clientX: 120,
            clientY: 240,
        } as unknown as ReactMouseEvent;
        captured.worldProps?.onNodeContextMenu?.(nodeMenuEvent, "n3");
        expect(ctx.setContextMenu).toHaveBeenCalledWith({ type: "node", x: 120, y: 240, nodeId: "n3" });

        const pointerEvent = { button: 0 } as unknown as ReactPointerEvent<HTMLDivElement>;
        captured.canvasProps?.onCanvasMouseDown?.(pointerEvent);
        expect(ctx.handleCanvasMouseDown).toHaveBeenCalledWith(pointerEvent);
        expect(ctx.cancelBatchConnect).not.toHaveBeenCalled();
        expect(captured.worldProps?.fullscreenPreviewOpen).toBe(false);
    });

    test("previewNodeId 非空时透传 fullscreenPreviewOpen=true 给 CanvasWorldLayers 以卸载主画布视频槽位", () => {
        const ctx = makeStageView(false);
        (ctx.view.state as { previewNodeId: string | null }).previewNodeId = "video-node-1";
        render(<CanvasPageStage view={ctx.view} />);
        expect(captured.worldProps?.fullscreenPreviewOpen).toBe(true);
    });
});
