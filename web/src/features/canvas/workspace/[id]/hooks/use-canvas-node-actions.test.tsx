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
        setMaskEditNodeId: noop,
        setAngleNodeId: noop,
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
