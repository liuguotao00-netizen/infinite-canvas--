import { afterEach, expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";
import { createCanvasDocumentCommands, subscribeCanvasDocumentChanges } from "../services/canvas-document-commands";
import { buildImageLayerResultGroup } from "../media/domain/image-layer-result";
import { buildImageToolsConfig, LAYER_DEDICATED_MODEL } from "../media/domain/image-tools-test-fixture";
import { CanvasEditor } from "./canvas-editor";

function node(id: string, metadata: CanvasNodeData["metadata"] = {}, type = CanvasNodeType.Image): CanvasNodeData {
    return { id, metadata, type, title: id, position: { x: 0, y: 0 }, width: 80, height: 100 };
}

const disposers: Array<() => void> = [];
afterEach(() => { for (const dispose of disposers.splice(0)) dispose(); });

function setup(nodes: CanvasNodeData[], id = "project") {
    let project: CanvasProject = {
        id, nodes, title: id, createdAt: "", updatedAt: "", connections: [], chatSessions: [], activeChatId: null,
        agentConfig: null, autoTitlePending: false, backgroundMode: "lines", showImageInfo: true,
        viewport: { x: 0, y: 0, k: 1 }, sidePanel: { open: false, width: 280 }, agentPanel: { open: false, width: 390 },
    };
    let selection = new Set<string>();
    const commands = createCanvasDocumentCommands({
        readProject: () => project,
        writeProject: (_, patch) => { project = { ...project, ...patch }; },
        sessionId: () => "test", newActionId: () => "a",
    });
    const commit = vi.fn<import("./document").EditorDocument["commit"]>((patch, options) => commands.commit(id, patch, options));
    const preview = vi.fn();
    const settings = vi.fn();
    const input = vi.fn();
    const conflict = vi.fn();
    const active = new Set<string>();
    const editor = new CanvasEditor(id, {
        document: { read: () => project, commit },
        selection: { read: () => selection, write: (ids) => { selection = ids; } },
        history: { activeTasks: () => active, input, conflict, paused: () => false, changed: vi.fn() },
        preview, settings,
    });
    disposers.push(subscribeCanvasDocumentChanges(id, editor.history.record));
    return { editor, tools: editor.tools, commands, commit, active, preview, settings, input, conflict, read: () => project, selection: () => selection };
}

test("切图派生共用一次提交和一个撤销组，保留等待期间新连线，拒绝换源、锁定及销毁后回写", () => {
    const source = node("original", { storageKey: "resource:original" });
    const { editor, read, commit } = setup([source, node("a")]);
    const pieces = [node("one"), node("two")];
    read().connections.push({ id: "other", fromNodeId: "a", toNodeId: "original" });
    expect(editor.appendDerived(source, pieces)).toBe(true);
    expect(commit).toHaveBeenCalledOnce();
    expect(read().connections.map((e) => e.toNodeId)).toEqual(["original", "one", "two"]);
    expect(editor.tools.run("undo")).toBe(true);
    expect(read().connections.map((e) => e.id)).toEqual(["other"]);
    expect(read().nodes.map((n) => n.id)).toEqual(["original", "a"]);
    expect(editor.tools.canRun("undo")).toBe(false);
    read().nodes[0] = node("original", { storageKey: "resource:new" });
    expect(editor.appendDerived(source, pieces)).toBe(false);
    read().nodes[0] = node("original", { ...source.metadata, locked: true });
    expect(editor.appendDerived(source, pieces)).toBe(false);
    read().nodes[0] = source;
    editor.dispose();
    expect(editor.appendDerived(source, pieces)).toBe(false);
    expect(commit).toHaveBeenCalledTimes(2);
});

test("多选与全选忽略不存在、折叠批次和折叠分组子节点；批量锁定仅提交一次，重复操作不写文档", () => {
    const { editor, tools, read, selection, commit } = setup([
        node("a"),
        node("b"),
        node("c", { batchRootId: "a" }),
        node("g-collapsed", { collapsed: true }, CanvasNodeType.Group),
        node("gc-hidden", { groupId: "g-collapsed" }),
    ]);
    editor.select(["a", "missing", "gc-hidden"]);
    editor.select(["b", "b"], "add");
    editor.select(["a"], "toggle");
    expect([...selection()]).toEqual(["b"]);
    tools.run("selectAll");
    expect([...selection()].sort()).toEqual(["a", "b", "g-collapsed"]);
    expect(commit).not.toHaveBeenCalled();
    expect(tools.run("lock")).toBe(true);
    expect(tools.canRun("lock")).toBe(false);
    expect(tools.run("lock")).toBe(false);
    expect(tools.run("delete")).toBe(false);
    expect(commit).toHaveBeenCalledTimes(1);
    expect(read().nodes.map((n) => n.metadata?.locked)).toEqual([true, true, undefined, true, undefined]);
    expect(tools.run("unlock")).toBe(true);
    expect(tools.run("undo")).toBe(true);
    expect(read().nodes[0].metadata?.locked).toBe(true);
    expect(tools.run("redo")).toBe(true);
    expect(read().nodes[0].metadata?.locked).toBe(false);
});

test("删除同步修正云端批次主图、连线和聊天引用；整组撤销与重做识别同批移除的依赖", () => {
    const { editor, tools, read, commit } = setup([
        node("root", { isBatchRoot: true, batchChildIds: ["a", "b"], imageBatchExpanded: true, primaryImageId: "a", content: "old" }),
        node("a", { batchRootId: "root" }), node("b", { batchRootId: "root", storageKey: "resource:b" }), node("kept", { locked: true }),
    ]);
    read().connections.push({ id: "edge", fromNodeId: "a", toNodeId: "kept" });
    read().chatSessions.push({ provider: "api", uiSchema: 3, id: "s", title: "", createdAt: "", updatedAt: "", messages: [{ id: "m", role: "user", text: "", references: [{ id: "a", type: CanvasNodeType.Image, title: "a", storageKey: "resource:a" }] }] });
    editor.select(["a", "kept"]);
    expect(tools.run("delete")).toBe(true);
    expect(commit).toHaveBeenCalledTimes(1);
    expect(read().nodes[0].metadata).toMatchObject({ primaryImageId: "b", storageKey: "resource:b" });
    expect(read().connections).toHaveLength(0);
    expect(read().chatSessions[0].messages[0].references?.[0].storageKey).toBeUndefined();
    expect(read().nodes.some((n) => n.id === "kept")).toBe(true);
    expect(tools.run("undo")).toBe(true);
    expect(read().connections).toHaveLength(1);
    expect(tools.run("redo")).toBe(true);
    expect(read().nodes.map((n) => n.id)).toEqual(["root", "b", "kept"]);
    expect(tools.run("undo")).toBe(true);
    read().connections.push({ id: "remote", fromNodeId: "a", toNodeId: "b" });
    expect(tools.run("redo")).toBe(false);
    expect(read().connections).toHaveLength(2);
});

test("历史跨项目隔离，活动任务和提交失败不移动栈，作者文本回放申请租约", () => {
    const first = setup([node("t", { content: "before" }, CanvasNodeType.Text)]);
    const other = setup([node("t")], "other");
    first.commands.commitNodes("project", [node("t", { content: "after" }, CanvasNodeType.Text)], { origin: { kind: "author-input", nodeId: "t", field: "content" } });
    expect(other.tools.canRun("undo")).toBe(false);
    first.active.add("t");
    expect(first.tools.run("undo")).toBe(false);
    expect(first.conflict).toHaveBeenCalledOnce();
    expect(first.input).not.toHaveBeenCalled();
    first.active.clear();
    first.commit.mockReturnValueOnce(null);
    expect(first.tools.run("undo")).toBe(false);
    expect(first.tools.run("undo")).toBe(true);
    expect(first.input).toHaveBeenCalledWith("t");
    expect(first.read().nodes[0].metadata?.content).toBe("before");
});

test("任务与远端回写不进入作者历史或替换撤销栈", () => {
    const { editor, commands, read, tools } = setup([node("t", { content: "before" }, CanvasNodeType.Text)]);
    commands.commitNodes("project", [node("t", { content: "task result" }, CanvasNodeType.Text)], { origin: { kind: "task" } });
    commands.commitNodes("project", [node("t", { content: "remote" }, CanvasNodeType.Text)], { origin: { kind: "remote" } });
    commands.commitNodes("project", [node("t", { content: "agent" }, CanvasNodeType.Text)], { origin: { kind: "agent" } });
    expect(read().nodes[0].metadata?.content).toBe("agent");
    expect(tools.run("undo")).toBe(false);
    expect(editor.history.canUndo()).toBe(false);
});

test("工具可注销，执行重验最新文档，项目切换后拒绝操作", () => {
    const { tools, read } = setup([node("a")]);
    const run = vi.fn(() => ({ ok: true }));
    const dispose = tools.register("inspect", ({ project }) => project.nodes.length ? run : null);
    expect(() => tools.register("inspect", () => run)).toThrow();
    expect(tools.canRun("inspect")).toBe(true);
    read().nodes = [];
    expect(tools.run("inspect")).toBe(false);
    read().nodes = [node("b")];
    expect(tools.run("inspect")).toBe(true);
    dispose();
    expect(tools.run("inspect")).toBe(false);
    read().id = "other";
    expect(tools.run("lock", new Set(["b"]))).toBe(false);
    expect(run).toHaveBeenCalledOnce();
});

test("删除命令返回实际删除集合并清理选区；锁定失败不提前清理", () => {
    const { editor, tools, read, selection, commit } = setup([
        node("root", { isBatchRoot: true, batchChildIds: ["a", "b"], content: "old" }),
        node("a", { batchRootId: "root" }),
        node("b", { batchRootId: "root", storageKey: "resource:b" }),
        node("locked", { locked: true }),
    ]);
    editor.select(["root"]);
    const outcome = tools.runCommand("delete");
    expect(outcome.ok).toBe(true);
    expect([...(outcome.deletedNodeIds || [])].sort()).toEqual(["a", "b", "root"]);
    expect(read().nodes.map((item) => item.id)).toEqual(["locked"]);
    expect([...selection()]).toEqual([]);
    expect(commit).toHaveBeenCalledTimes(1);
    editor.select(["locked"]);
    const blocked = tools.runCommand("delete");
    expect(blocked.ok).toBe(false);
    expect(editor.deleteNodes(["locked"])).toBeNull();
    expect([...selection()]).toEqual(["locked"]);
    expect(commit).toHaveBeenCalledTimes(1);
});

test("文本节点可打开生成设置，previewContent 仅可用于预览", () => {
    const { tools, preview, settings } = setup([
        node("text", { content: "正文" }, CanvasNodeType.Text),
        node("locked-text", { content: "正文", locked: true }, CanvasNodeType.Text),
        node("preview-image", { previewContent: "https://cdn.example/p.jpg" }, CanvasNodeType.Image),
        node("preview-video", { previewContent: "https://cdn.example/p.jpg" }, CanvasNodeType.Video),
        node("audio-preview", { previewContent: "https://cdn.example/a.jpg" }, CanvasNodeType.Audio),
        node("empty-image", {}, CanvasNodeType.Image),
    ]);
    expect(tools.run("settings", new Set(["text"]))).toBe(true);
    expect(tools.run("settings", new Set(["locked-text"]))).toBe(false);
    expect(tools.run("preview", new Set(["preview-image"]))).toBe(true);
    expect(tools.run("preview", new Set(["preview-video"]))).toBe(true);
    expect(tools.run("preview", new Set(["audio-preview"]))).toBe(false);
    expect(tools.run("preview", new Set(["preview-image"]))).toBe(true);
    expect(preview).toHaveBeenCalledTimes(3);
    expect(settings).toHaveBeenCalledTimes(1);
    expect(tools.run("preview", new Set(["empty-image"]))).toBe(false);
    expect(tools.run("settings", new Set(["empty-image"]))).toBe(true);
});

test("无 content 的云端图像、全景和视频允许全屏预览；音频只可开启生成设置", () => {
    const { tools, preview, settings, read } = setup([CanvasNodeType.Image, CanvasNodeType.Panorama, CanvasNodeType.Video, CanvasNodeType.Audio].map((type) => node(type, { storageKey: `resource:${type}` }, type)));
    for (const item of read().nodes) {
        const ids = new Set([item.id]);
        expect(tools.run("settings", ids)).toBe(true);
        expect(tools.run("preview", ids)).toBe(item.type !== CanvasNodeType.Audio);
    }
    expect(preview).toHaveBeenCalledTimes(3);
    expect(settings).toHaveBeenCalledTimes(4);
    read().nodes = [node("image")];
    expect(tools.run("preview", new Set(["image"])) ).toBe(false);
});

test("非 UI 命令：节点和边一起提交、重复连接不写入、撤销后镜头仍可独立调整", () => {
    const { editor, tools, read, commit } = setup([node("a")]);
    const handle = { nodeId: "a", handleType: "source" } as const;
    expect(editor.connection.connect(handle, node("b"))).toBe("");
    expect(read().connections).toEqual([expect.objectContaining({ fromNodeId: "a", toNodeId: "b" })]);
    expect(editor.connection.connect(handle, "b")).toContain("已连接");
    expect(commit).toHaveBeenCalledTimes(1);
    expect(tools.run("undo")).toBe(true);
    expect(read().nodes.map((n) => n.id)).toEqual(["a"]);
    expect(read().connections).toEqual([]);
    editor.viewport.set({ x: 22, y: -15, k: 1.5 });
    expect(read().viewport).toEqual({ x: 22, y: -15, k: 1.5 });
});

test("派生媒体元数据缓存回写校验原件身份且不进入用户历史", () => {
    const source = node("audio", { storageKey: "resource:a", content: "blob:a" }, CanvasNodeType.Audio);
    const { editor, read, commit, tools } = setup([source]);
    expect(editor.patchNodeMetadata("audio", { waveformVersion: 2, durationMs: 1200 }, { requireSource: { storageKey: "resource:b", content: "blob:a" } })).toBe(false);
    expect(commit).not.toHaveBeenCalled();
    expect(editor.patchNodeMetadata("audio", { waveformVersion: 2, durationMs: 1200 }, { requireSource: { storageKey: "resource:a", content: "blob:a" } })).toBe(true);
    expect(read().nodes[0].metadata).toMatchObject({ storageKey: "resource:a", content: "blob:a", waveformVersion: 2, durationMs: 1200 });
    expect(editor.patchNodeMetadata("audio", { waveformVersion: 2, durationMs: 1200 }, { requireSource: { storageKey: "resource:a", content: "blob:a" } })).toBe(false);
    expect(commit).toHaveBeenCalledOnce();
    expect(tools.canRun("undo")).toBe(false);
});

test("参考片段派生支持显式链式连线一次提交与整组撤销，越界边被拒绝", () => {
    const source = node("video", { storageKey: "resource:v", content: "blob:v" }, CanvasNodeType.Video);
    const { editor, read, commit, tools } = setup([source]);
    const clip = node("clip", { storageKey: "resource:clip" }, CanvasNodeType.Video);
    const target = node("target", { storageKey: "resource:t" }, CanvasNodeType.Video);
    expect(editor.appendDerived(source, [clip, target], [{ fromId: "video", toId: "clip" }, { fromId: "clip", toId: "target" }])).toBe(true);
    expect(commit).toHaveBeenCalledOnce();
    expect(read().connections.map((edge) => [edge.fromNodeId, edge.toNodeId])).toEqual([["video", "clip"], ["clip", "target"]]);
    expect(tools.run("undo")).toBe(true);
    expect(read().nodes.map((item) => item.id)).toEqual(["video"]);
    expect(read().connections).toEqual([]);
    const calls = commit.mock.calls.length;
    expect(editor.appendDerived(source, [clip], [{ fromId: "video", toId: "missing" }])).toBe(false);
    expect(editor.appendDerived(source, [clip], [{ fromId: "clip", toId: "clip" }])).toBe(false);
    expect(commit).toHaveBeenCalledTimes(calls);
});

test("图层分解结果根节点、子层与连边一次写入并经一次撤销整组恢复，换源后拒绝旧回调", () => {
    const source = node("source", { storageKey: "resource:source", content: "https://cdn.example/source.png" });
    const { editor, read, commit, tools } = setup([source, node("other")]);
    read().connections.push({ id: "existing", fromNodeId: "other", toNodeId: "source" });
    const config = { ...buildImageToolsConfig(), model: LAYER_DEDICATED_MODEL, imageModel: LAYER_DEDICATED_MODEL, count: "1" };
    const generated = buildImageLayerResultGroup({
        source,
        rootId: "root",
        taskId: "task-1",
        prompt: "拆分图层",
        config,
        canvas: { width: 1024, height: 768 },
        plannerModel: "vision-text",
        startedAt: 1,
        entries: [
            { index: 0, status: "success", image: { url: "https://cdn.example/l0.png", storageKey: "resource:l0", width: 1024, height: 768, raster: { nonempty: true, transparent: false, width: 1024, height: 768 } } },
            { index: 1, status: "success", image: { url: "https://cdn.example/l1.png", storageKey: "resource:l1", width: 1024, height: 768, raster: { nonempty: true, transparent: true, width: 1024, height: 768 } } },
        ],
    });
    expect(editor.appendDerived(source, [generated.root, ...generated.children], generated.edges)).toBe(true);
    expect(commit).toHaveBeenCalledOnce();
    expect(read().nodes.map((item) => item.id)).toEqual(["source", "other", "root", "root:layer:0", "root:layer:1"]);
    expect(read().connections.map((edge) => [edge.fromNodeId, edge.toNodeId])).toEqual([
        ["other", "source"],
        ["source", "root"],
        ["root", "root:layer:0"],
        ["root", "root:layer:1"],
    ]);
    expect(read().nodes[2].metadata?.imageLayerGroup?.layers.map((layer) => layer.nodeId)).toEqual(["root:layer:0", "root:layer:1"]);
    expect(tools.run("undo")).toBe(true);
    expect(read().nodes.map((item) => item.id)).toEqual(["source", "other"]);
    expect(read().connections.map((edge) => [edge.fromNodeId, edge.toNodeId])).toEqual([["other", "source"]]);
    expect(commit).toHaveBeenCalledTimes(2);
    read().nodes[0] = node("source", { storageKey: "resource:changed", content: "https://cdn.example/other.png" });
    expect(editor.appendDerived(source, [generated.root, ...generated.children], generated.edges)).toBe(false);
    read().nodes[0] = node("source", { ...source.metadata, locked: true });
    expect(editor.appendDerived(source, [generated.root, ...generated.children], generated.edges)).toBe(false);
    expect(commit).toHaveBeenCalledTimes(2);
});

test("图层结果恢复按稳定根节点 upsert：失败层补写成功，保留位置/可见性且重放不重复节点与连线", () => {
    const source = node("source", { storageKey: "resource:source", content: "https://cdn.example/source.png" });
    const { editor, read, commit } = setup([source, node("other")]);
    const config = { ...buildImageToolsConfig(), model: LAYER_DEDICATED_MODEL, imageModel: LAYER_DEDICATED_MODEL, count: "1" };
    const layer0 = { url: "https://cdn.example/l0.png", storageKey: "resource:l0", width: 1024, height: 768, raster: { nonempty: true, transparent: false, width: 1024, height: 768 } };
    const layer1 = { url: "https://cdn.example/l1.png", storageKey: "resource:l1", width: 1024, height: 768, raster: { nonempty: true, transparent: true, width: 1024, height: 768 } };
    const partial = buildImageLayerResultGroup({
        source, rootId: "root", prompt: "拆分图层", config, canvas: { width: 1024, height: 768 },
        plannerModel: "vision-text", startedAt: 1,
        entries: [
            { index: 0, status: "success", image: layer0 },
            { index: 1, status: "error", error: "图层生成失败" },
        ],
    });
    expect(editor.upsertDerived(source, [partial.root, ...partial.children], partial.edges)).toBe(true);
    expect(commit).toHaveBeenCalledOnce();
    expect(read().nodes.map((item) => item.id)).toEqual(["source", "other", "root", "root:layer:0", "root:layer:1"]);
    expect(read().nodes[4].metadata).toMatchObject({ status: "error", errorDetails: "图层生成失败" });
    const rootNode = read().nodes.find((item) => item.id === "root")!;
    rootNode.position = { x: 260, y: 180 };
    const layerNode = read().nodes.find((item) => item.id === "root:layer:0")!;
    layerNode.position = { x: 620, y: 340 };
    rootNode.metadata!.imageLayerGroup!.layers[0] = { ...rootNode.metadata!.imageLayerGroup!.layers[0], x: 12, y: 34, visible: false };

    const full = buildImageLayerResultGroup({
        source, rootId: "root", prompt: "拆分图层", config, canvas: { width: 1024, height: 768 },
        plannerModel: "vision-text", startedAt: 1,
        entries: [
            { index: 0, status: "success", image: layer0 },
            { index: 1, status: "success", image: layer1 },
        ],
    });
    expect(editor.upsertDerived(source, [full.root, ...full.children], full.edges)).toBe(true);
    expect(commit).toHaveBeenCalledTimes(2);
    expect(read().nodes).toHaveLength(5);
    expect(read().connections).toHaveLength(3);
    const recovered = read().nodes.find((item) => item.id === "root:layer:1")!;
    expect(recovered.metadata).toMatchObject({ status: "success", content: "https://cdn.example/l1.png", storageKey: "resource:l1" });
    expect(recovered.metadata?.errorDetails).toBeUndefined();
    const recoveredRoot = read().nodes.find((item) => item.id === "root")!;
    expect(recoveredRoot.position).toEqual({ x: 260, y: 180 });
    expect(read().nodes.find((item) => item.id === "root:layer:0")!.position).toEqual({ x: 620, y: 340 });
    expect(recoveredRoot.metadata?.imageLayerGroup?.layers[0]).toMatchObject({ x: 12, y: 34, visible: false });
    expect(recoveredRoot.metadata?.errorDetails).toBeUndefined();

    expect(editor.upsertDerived(source, [full.root, ...full.children], full.edges)).toBe(true);
    expect(commit).toHaveBeenCalledTimes(2);
    read().nodes[0] = node("source", { ...source.metadata, locked: true });
    expect(editor.upsertDerived(source, [full.root, ...full.children], full.edges)).toBe(false);
});


test("派生媒体按交付回执幂等写回：同任务输出重放跳过追加并保留原节点回执", () => {
    const source = node("source", { storageKey: "resource:source", content: "https://cdn.example/source.png" });
    const { editor, read, commit } = setup([source]);
    const resultChild = node("result-1", { content: "https://cdn.example/out.png", storageKey: "resource:out", taskId: "task-9", status: "success" });
    expect(editor.appendDerived(source, [resultChild])).toBe(true);
    expect(commit).toHaveBeenCalledOnce();
    expect(read().nodes).toHaveLength(2);
    const receipt = read().nodes[1].metadata?.deliveryReceipt;
    expect(receipt).toMatchObject({ sourceKind: "task", taskId: "task-9", outputIndex: 0, intent: "append-node", resourceKey: "resource:out" });
    // 同一物化输出以新节点 ID 重放（响应丢失后恢复）：先核对目标，不重复追加节点与连线。
    const replay = node("result-2", { content: "https://cdn.example/out.png", storageKey: "resource:out", taskId: "task-9", status: "success" });
    expect(editor.appendDerived(source, [replay])).toBe(true);
    expect(commit).toHaveBeenCalledOnce();
    expect(read().nodes.map((item) => item.id)).toEqual(["source", "result-1"]);
    expect(read().connections).toHaveLength(1);
});
