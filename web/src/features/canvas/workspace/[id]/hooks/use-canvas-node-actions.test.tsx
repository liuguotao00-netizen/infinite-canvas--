import { act, renderHook } from "@testing-library/react";
import { expect, test, vi } from "vitest";

import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";
import { CanvasEditor } from "@/features/canvas/editor/canvas-editor";
import { createCanvasDocumentCommands, subscribeCanvasDocumentChanges } from "@/features/canvas/services/canvas-document-commands";
import { useCanvasNodeActions } from "./use-canvas-node-actions";
import type { CanvasPageState } from "./use-canvas-page-state";

vi.mock("@/features/canvas/services/canvas-edit-leases", () => ({
    canvasEditLeases: { input: vi.fn() },
}));

function configProject(): CanvasProject {
    return {
        id: "project",
        title: "画布",
        createdAt: "",
        updatedAt: "",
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
        nodes: [{
            id: "config-1",
            type: CanvasNodeType.Config,
            title: "配置",
            position: { x: 0, y: 0 },
            width: 320,
            height: 240,
            metadata: { generationMode: "image", composerContent: "", model: "m", size: "1:1", count: 1 },
        }],
    };
}

test("配置节点组装提示词连续输入按作者节点/字段合并为一组历史，撤销一次回到输入前", () => {
    let project = configProject();
    const selection = new Set<string>();
    const commands = createCanvasDocumentCommands({
        readProject: () => project,
        writeProject: (_, patch) => { project = { ...project, ...patch }; },
        sessionId: () => "test",
        newActionId: () => "a",
    });
    const changed = vi.fn();
    const conflict = vi.fn();
    const editor = new CanvasEditor("project", {
        document: { read: () => project, commit: (patch, options) => commands.commit("project", patch, options) },
        selection: { read: () => selection, write: (ids) => { selection.clear(); ids.forEach((id) => selection.add(id)); } },
        history: { activeTasks: () => new Set(), input: vi.fn(), conflict, paused: () => false, changed },
    });
    const unsubscribe = subscribeCanvasDocumentChanges("project", editor.history.record);
    const nodesRef = { current: project.nodes };
    const noop = vi.fn();
    const page = {
        message: { info: noop, warning: noop, error: noop },
        readCurrentProject: () => project,
        effectiveConfig: { imageModel: "m", model: "m", size: "1:1", count: "1", canvasImageCount: "1" },
        nodesRef,
        setNodes: noop,
        setConnections: noop,
        commitProjectPatch: (patch: Parameters<typeof commands.commit>[1], options: Parameters<typeof commands.commit>[2]) => {
            const result = commands.commit("project", patch, options);
            if (result) nodesRef.current = result.change.after.nodes;
            return result;
        },
        setSelectedNodeIds: noop,
        setSelectedConnectionId: noop,
        setHoveredNodeId: noop,
        setSelectionBox: noop,
        setContextMenu: noop,
        setRunningNodeId: noop,
        setClearConfirmOpen: noop,
        setToolbarNodeId: noop,
        setDialogNodeId: noop,
        setTextEditorNodeId: noop,
        setInfoNodeId: noop,
        setCropNodeId: noop,
        setAudioTrimNodeId: noop,
        setAudioStemNodeId: noop,
        setAngleNodeId: noop,
        setLightingNodeId: noop,
        setLayerDecomposeNodeId: noop,
        setTextEditNodeId: noop,
        setPreviewNodeId: noop,
        setOpenDirectorNodeId: noop,
        setSplitNodeId: noop,
        setUpscaleNodeId: noop,
        setRegionEditNodeId: noop,
        setMediaVersionNodeId: noop,
        setVideoFrameNodeId: noop,
        setVideoSegmentNodeId: noop,
        setVideoEnhanceNodeId: noop,
        setVideoDepthNodeId: noop,
        setCollapsingBatchIds: noop,
        setOpeningBatchIds: noop,
        setReferencePickerNodeId: noop,
        connectionsRef: { current: project.connections },
        selectedNodeIdsRef: { current: selection },
        projectId: "project",
    } as unknown as CanvasPageState;
    const { result } = renderHook(() => useCanvasNodeActions(page, { editor, cleanupCanvasFiles: noop, getCanvasCenter: () => ({ x: 0, y: 0 }) }));
    act(() => {
        result.current.handleConfigNodeChange("config-1", { composerContent: "一" });
        result.current.handleConfigNodeChange("config-1", { composerContent: "一二" });
        result.current.handleConfigNodeChange("config-1", { composerContent: "一二三" });
    });
    expect(project.nodes[0]?.metadata?.composerContent).toBe("一二三");
    expect(editor.history.canUndo()).toBe(true);
    expect(editor.tools.run("undo")).toBe(true);
    expect(conflict).not.toHaveBeenCalled();
    expect(project.nodes[0]?.metadata?.composerContent).toBe("");
    expect(editor.history.canUndo()).toBe(false);
    expect(editor.history.canRedo()).toBe(true);
    expect(editor.tools.run("undo")).toBe(false);
    unsubscribe();
    editor.dispose();
});

test("toggleGroupCollapsed 折叠分组时同步清理被隐藏子节点选区与任一端点落入组内的选中连线", () => {
    const groupNode = {
        id: "group-1",
        type: CanvasNodeType.Group,
        title: "分组 1",
        position: { x: 0, y: 0 },
        width: 500,
        height: 400,
        metadata: { collapsed: false },
    };
    const childNode = {
        id: "child-1",
        type: CanvasNodeType.Image,
        title: "组内图",
        position: { x: 20, y: 40 },
        width: 200,
        height: 200,
        metadata: { groupId: "group-1" },
    };
    const outsideNodeA = {
        id: "out-a",
        type: CanvasNodeType.Text,
        title: "组外 A",
        position: { x: 600, y: 40 },
        width: 200,
        height: 120,
        metadata: {},
    };
    const outsideNodeB = {
        id: "out-b",
        type: CanvasNodeType.Text,
        title: "组外 B",
        position: { x: 900, y: 40 },
        width: 200,
        height: 120,
        metadata: {},
    };
    const nodesRef = { current: [groupNode, childNode, outsideNodeA, outsideNodeB] };
    const connectionsRef = {
        current: [
            { id: "conn-into-group", fromNodeId: "out-a", toNodeId: "child-1" },
            { id: "conn-outside", fromNodeId: "out-a", toNodeId: "out-b" },
        ],
    };
    let selectedConnectionId: string | null = "conn-into-group";
    const selectedNodeIdsRef = { current: new Set(["child-1", "out-a"]) };
    const setSelectedNodeIds = vi.fn((next: Set<string> | ((prev: Set<string>) => Set<string>)) => {
        selectedNodeIdsRef.current = typeof next === "function" ? next(selectedNodeIdsRef.current) : next;
    });
    const setSelectedConnectionId = vi.fn((update: string | null | ((prev: string | null) => string | null)) => {
        selectedConnectionId = typeof update === "function" ? update(selectedConnectionId) : update;
    });
    const setNodes = vi.fn((update: typeof nodesRef.current | ((prev: typeof nodesRef.current) => typeof nodesRef.current)) => {
        nodesRef.current = typeof update === "function" ? update(nodesRef.current) : update;
    });
    const noop = vi.fn();
    const page = {
        message: { info: noop, warning: noop, error: noop },
        readCurrentProject: () => undefined,
        effectiveConfig: { imageModel: "m", model: "m", size: "1:1", count: "1", canvasImageCount: "1" },
        nodesRef,
        setNodes,
        setConnections: noop,
        commitProjectPatch: noop,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setHoveredNodeId: noop,
        setSelectionBox: noop,
        setContextMenu: noop,
        setRunningNodeId: noop,
        setClearConfirmOpen: noop,
        setToolbarNodeId: noop,
        setDialogNodeId: noop,
        setTextEditorNodeId: noop,
        setInfoNodeId: noop,
        setCropNodeId: noop,
        setAudioTrimNodeId: noop,
        setAudioStemNodeId: noop,
        setAngleNodeId: noop,
        setLightingNodeId: noop,
        setLayerDecomposeNodeId: noop,
        setTextEditNodeId: noop,
        setPreviewNodeId: noop,
        setOpenDirectorNodeId: noop,
        setSplitNodeId: noop,
        setUpscaleNodeId: noop,
        setRegionEditNodeId: noop,
        setMediaVersionNodeId: noop,
        setVideoFrameNodeId: noop,
        setVideoSegmentNodeId: noop,
        setVideoEnhanceNodeId: noop,
        setVideoDepthNodeId: noop,
        setCollapsingBatchIds: noop,
        setOpeningBatchIds: noop,
        setReferencePickerNodeId: noop,
        connectionsRef,
        selectedNodeIdsRef,
        projectId: "project",
    } as unknown as CanvasPageState;

    const { result } = renderHook(() =>
        useCanvasNodeActions(page, { editor: {} as CanvasEditor, cleanupCanvasFiles: noop, getCanvasCenter: () => ({ x: 0, y: 0 }) }),
    );

    // 折叠分组：隐藏组内子节点，同时清掉 child-1 选区和端点落入组内的选中连线 conn-into-group
    act(() => {
        result.current.toggleGroupCollapsed("group-1");
    });
    expect(selectedNodeIdsRef.current).toEqual(new Set(["out-a"]));
    expect(selectedConnectionId).toBeNull();

    // 展开后再重新选中两端都在组外的连线，再次折叠时不应误清组外连线
    act(() => {
        result.current.toggleGroupCollapsed("group-1");
    });
    selectedConnectionId = "conn-outside";
    act(() => {
        result.current.toggleGroupCollapsed("group-1");
    });
    expect(selectedConnectionId).toBe("conn-outside");
});

test("duplicateNode('variant') 保留 videoDraft 与上游连线及有效引用，且 deleteNodes 清空对应 annotationDialog", () => {
    const videoNode = {
        id: "vid-draft-1",
        type: CanvasNodeType.Video,
        title: "样片配置",
        position: { x: 0, y: 0 },
        width: 320,
        height: 180,
        metadata: {
            model: "seedance-2.5",
            mode: "draft",
            videoDraft: true,
            composerContent: "参考 @[node:img-src-1] 镜头推近",
            status: "success" as const,
            content: "https://cdn.example/draft.mp4",
        },
    };
    const nodesRef = { current: [videoNode] };
    const connectionsRef = {
        current: [{ id: "conn-up-1", fromNodeId: "img-src-1", toNodeId: "vid-draft-1" }],
    };
    let annotationDialog: { nodeId: string; mode: "annotation" | "annotationEdit" } | null = {
        nodeId: "vid-draft-1",
        mode: "annotation",
    };
    const setAnnotationDialog = vi.fn(
        (
            update:
                | typeof annotationDialog
                | ((prev: typeof annotationDialog) => typeof annotationDialog),
        ) => {
            annotationDialog = typeof update === "function" ? update(annotationDialog) : update;
        },
    );
    const setNodes = vi.fn((update: typeof nodesRef.current | ((prev: typeof nodesRef.current) => typeof nodesRef.current)) => {
        nodesRef.current = typeof update === "function" ? update(nodesRef.current) : update;
    });
    const setConnections = vi.fn(
        (update: typeof connectionsRef.current | ((prev: typeof connectionsRef.current) => typeof connectionsRef.current)) => {
            connectionsRef.current = typeof update === "function" ? update(connectionsRef.current) : update;
        },
    );
    const noop = vi.fn();
    const editor = {
        tools: {
            runCommand: vi.fn(() => ({ ok: true, deletedNodeIds: new Set(["vid-draft-1"]) })),
        },
    } as unknown as CanvasEditor;
    const page = {
        message: { info: noop, warning: noop, error: noop },
        readCurrentProject: () => undefined,
        effectiveConfig: { imageModel: "m", model: "m", size: "1:1", count: "1", canvasImageCount: "1" },
        nodesRef,
        setNodes,
        setConnections,
        commitProjectPatch: noop,
        setSelectedNodeIds: noop,
        setSelectedConnectionId: noop,
        setHoveredNodeId: noop,
        setSelectionBox: noop,
        setContextMenu: noop,
        setRunningNodeId: noop,
        setClearConfirmOpen: noop,
        setToolbarNodeId: noop,
        setDialogNodeId: noop,
        setTextEditorNodeId: noop,
        setInfoNodeId: noop,
        setCropNodeId: noop,
        setAudioTrimNodeId: noop,
        setAudioStemNodeId: noop,
        setAngleNodeId: noop,
        setLightingNodeId: noop,
        setLayerDecomposeNodeId: noop,
        setTextEditNodeId: noop,
        setPreviewNodeId: noop,
        setOpenDirectorNodeId: noop,
        setSplitNodeId: noop,
        setUpscaleNodeId: noop,
        setRegionEditNodeId: noop,
        setAnnotationDialog,
        setMediaVersionNodeId: noop,
        setVideoFrameNodeId: noop,
        setVideoSegmentNodeId: noop,
        setVideoEnhanceNodeId: noop,
        setVideoDepthNodeId: noop,
        setCollapsingBatchIds: noop,
        setOpeningBatchIds: noop,
        setReferencePickerNodeId: noop,
        connectionsRef,
        selectedNodeIdsRef: { current: new Set<string>() },
        projectId: "project",
    } as unknown as CanvasPageState;

    const { result } = renderHook(() =>
        useCanvasNodeActions(page, { editor, cleanupCanvasFiles: noop, getCanvasCenter: () => ({ x: 0, y: 0 }) }),
    );

    act(() => {
        result.current.duplicateNode("vid-draft-1", "variant");
    });
    expect(nodesRef.current).toHaveLength(2);
    expect(nodesRef.current[1]?.metadata?.videoDraft).toBe(true);
    expect(nodesRef.current[1]?.metadata?.mode).toBe("draft");
    expect(nodesRef.current[1]?.metadata?.content).toBeUndefined();
    expect(nodesRef.current[1]?.metadata?.composerContent).toBe("参考 @[node:img-src-1] 镜头推近");
    expect(connectionsRef.current).toHaveLength(2);
    expect(connectionsRef.current[1]?.fromNodeId).toBe("img-src-1");
    expect(connectionsRef.current[1]?.toNodeId).toBe(nodesRef.current[1]?.id);

    act(() => {
        result.current.deleteNodes(new Set(["vid-draft-1"]));
    });
    expect(annotationDialog).toBeNull();
});
