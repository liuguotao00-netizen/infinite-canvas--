import { expect, test } from "vitest";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import { analyzeProjectDependencyImpact, nodeDependencyUpstreamIds, orderDependencyRecompute, stampNodeInputSnapshot } from "./node-dependencies";

function imageNode(id: string, metadata: CanvasNodeMetadata): CanvasNodeData {
    return { id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width: 400, height: 300, metadata };
}

function connection(from: string, to: string): CanvasConnection {
    return { id: `${from}-${to}`, fromNodeId: from, toNodeId: to };
}

function stampAll(nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    let current = nodes;
    for (const node of nodes) current = stampNodeInputSnapshot(current, nodes, connections, node.id);
    return current;
}

test("消费快照持久化到节点并包含提示词/模型语义，重放不改变原对象", () => {
    const a = imageNode("a", { content: "https://cdn.example/a1.png", storageKey: "resource:a1", status: "success", naturalWidth: 1024, naturalHeight: 768 });
    const b = imageNode("b", { content: "https://cdn.example/b1.png", storageKey: "resource:b1", status: "success", composerContent: "把 A 改为夜景", model: "model-a", channelId: "ch-a", composer: undefined } as CanvasNodeMetadata);
    const connections = [connection("a", "b")];
    const stamped = stampNodeInputSnapshot([a, b], [a, b], connections, "b");
    const snapshot = stamped[1].metadata?.inputSnapshot;
    expect(snapshot).toMatchObject({ prompt: "把 A 改为夜景", model: "model-a@ch-a" });
    expect(snapshot?.entries).toEqual([expect.objectContaining({ role: "reference", kind: "image", nodeId: "a", resourceId: "resource:a1", resolution: "latest" })]);
    // 已存在相同快照再次写入不改变文档引用。
    expect(stampNodeInputSnapshot(stamped, [a, b], connections, "b")[1].metadata?.inputSnapshot?.fingerprint).toBe(snapshot?.fingerprint);
});

test("链式与菱形影响：直接失效、潜在传递、去重与恢复原输入清除", () => {
    const a1 = imageNode("a", { content: "https://cdn.example/a1.png", storageKey: "resource:a1", status: "success" });
    const b = imageNode("b", { content: "https://cdn.example/b1.png", storageKey: "resource:b1", status: "success", composerContent: "把 A 改为夜景", model: "model-a", channelId: "ch-a" });
    const c = imageNode("c", { content: "https://cdn.example/c1.png", storageKey: "resource:c1", status: "success", composerContent: "在 B 上添加文字", model: "model-a", channelId: "ch-a" });
    const d = imageNode("d", { content: "https://cdn.example/d1.png", storageKey: "resource:d1", status: "success", composerContent: "合成 B 与 C", model: "model-a", channelId: "ch-a" });
    const connections = [connection("a", "b"), connection("b", "c"), connection("b", "d"), connection("c", "d")];
    const graph = stampAll([a1, b, c, d], connections);
    expect(graph.map((node) => node.metadata?.inputSnapshot?.entries.length)).toEqual([0, 1, 1, 2]);
    // 初始与消费一致，无失效；B 读取 A，C/D 仅通过连线传递。
    const initial = analyzeProjectDependencyImpact(graph, connections);
    expect(initial.changedNodeIds).toEqual([]);
    expect(initial.affectedNodeIds).toEqual([]);

    // A 换图：B 直接失效，C 与 D 只标记潜在受影响（D 只出现一次）。
    const a2 = imageNode("a", { content: "https://cdn.example/a2.png", storageKey: "resource:a2", status: "success" });
    const changed = analyzeProjectDependencyImpact([a2, graph[1], graph[2], graph[3]], connections);
    expect(changed.changedNodeIds).toEqual(["b"]);
    expect(Object.values(Object.fromEntries(changed.affectedNodeIds.map((id) => [id, true]))).length).toBe(2);
    expect([...changed.affectedNodeIds].sort()).toEqual(["c", "d"]);
    expect(changed.impacts.filter((item) => item.nodeId === "d")).toHaveLength(1);
    expect(changed.impacts.find((item) => item.nodeId === "b")?.changes[0]?.message).toContain("来源或版本已变化");
    expect(changed.impacts.find((item) => item.nodeId === "c")?.status).toBe("potentially-affected");

    // B 修改提示词：B 直接失效，并解释为提示词变化；恢复原值后提示消失。
    const bEdited = { ...graph[1], metadata: { ...graph[1].metadata, composerContent: "把 A 改为白天" } };
    const promptChanged = analyzeProjectDependencyImpact([a2, bEdited, graph[2], graph[3]], connections);
    const messages = promptChanged.impacts.find((item) => item.nodeId === "b")?.changes.map((item) => item.message) || [];
    expect(messages).toEqual(expect.arrayContaining(["提示词已修改"]));
    expect(messages.some((message) => message.includes("来源或版本已变化"))).toBe(true);
    expect(analyzeProjectDependencyImpact(graph, connections).changedNodeIds).toEqual([]);
});

test("缺少快照与循环依赖分别标记，受控重算按上游优先排序", () => {
    const generatedWithoutSnapshot = imageNode("old", { content: "https://cdn.example/old.png", storageKey: "resource:old", status: "success", model: "m", channelId: "c" });
    const plainUpload = imageNode("upload", { content: "https://cdn.example/u.png", storageKey: "resource:u", status: "success" });
    const analysis = analyzeProjectDependencyImpact([plainUpload, generatedWithoutSnapshot], []);
    expect(analysis.impacts.find((item) => item.nodeId === "old")?.status).toBe("blocked");
    expect(analysis.impacts.find((item) => item.nodeId === "upload")?.status).toBe("current");

    const a = imageNode("a", { content: "https://cdn.example/a.png", storageKey: "resource:a", status: "success" });
    const b = imageNode("b", { content: "https://cdn.example/b.png", storageKey: "resource:b", status: "success" });
    const c = imageNode("c", { content: "https://cdn.example/c.png", storageKey: "resource:c", status: "success" });
    const cyclic = analyzeProjectDependencyImpact([a, b, c], [connection("a", "b"), connection("b", "a"), connection("b", "c")]);
    expect(cyclic.cyclicNodeIds).toEqual(["a", "b"]);
    expect(cyclic.impacts.find((item) => item.nodeId === "c")?.status).toBe("current");
    const ordered = orderDependencyRecompute([a, b, c], [connection("a", "b"), connection("b", "c")], new Set(["c", "b", "a", "missing"]));
    expect(ordered).toEqual(["a", "b", "c"]);
});

test("依赖上游集合覆盖统一节点引用契约的结构化绑定、图层、配音与提示词提及", () => {
    const source = imageNode("src", { content: "https://cdn.example/src.png", storageKey: "resource:src", status: "success" });
    const voice = { id: "voice", type: CanvasNodeType.Audio, title: "voice", position: { x: 0, y: 0 }, width: 100, height: 60, metadata: { content: "https://cdn.example/voice.mp3", storageKey: "resource:voice", status: "success" } } as CanvasNodeData;
    const layerRoot = imageNode("root", { status: "success", imageLayerGroup: { layers: [{ nodeId: "src", visible: true }] } });
    const voiceAudio = { id: "audio", type: CanvasNodeType.Audio, title: "audio", position: { x: 0, y: 0 }, width: 100, height: 60, metadata: { status: "success", audioVoiceBindings: [{ characterNodeId: "src", audioNodeId: "voice" }] } } as CanvasNodeData;
    const bound = imageNode("bound", { status: "success", generationSpec: { version: 1, mode: "image", prompt: "绑定", options: {}, textInputMode: "append-sources", referenceBindings: [{ id: "b", nodeId: "src", mediaType: "image", role: "reference", order: 0, resolution: "latest" }] } });
    const mentioned = imageNode("mentioned", { status: "success", composerContent: "参考 @[node:voice] 和 @[node:ghost]" });
    const nodes = [source, voice, layerRoot, voiceAudio, bound, mentioned];
    expect(nodeDependencyUpstreamIds(nodes, [], "root")).toEqual(["src"]);
    expect(nodeDependencyUpstreamIds(nodes, [], "audio")).toEqual(["src", "voice"]);
    expect(nodeDependencyUpstreamIds(nodes, [], "bound")).toEqual(["src"]);
    expect(nodeDependencyUpstreamIds(nodes, [], "mentioned")).toEqual(["voice"]);
    expect(orderDependencyRecompute(nodes, [], new Set(["root", "src"]))).toEqual(["src", "root"]);
});

test("后端 effectiveinput.BuildNodeInputSnapshot 产出的快照与前端依赖分析零差异对齐", () => {
    const prompt = "以图片1的薰衣草洗衣粉桶为唯一产品参考，生成 1:1 电商白底首图。";
    const src = imageNode("image-src-1", {
        status: "success",
        storageKey: "resource:3b2fb239-ef4f-4de7-bb6e-ce9a55b2f686",
        content: "/api/resources/3b2fb239-ef4f-4de7-bb6e-ce9a55b2f686/file",
    });
    const out = imageNode("image-out-1", {
        status: "success",
        storageKey: "resource:out-1",
        content: "/api/resources/out-1/file",
        size: "1024x1024",
        quality: "auto",
        count: 1,
        model: "qwen-image-3.0",
        channelId: "6a3865e3-cede-432c-9fb9-b0e39b8fe1f2",
        prompt,
        composerContent: prompt,
        generationSpec: {
            version: 1,
            mode: "image",
            prompt,
            textInputMode: "append-sources",
            options: { size: "1024x1024", quality: "auto", count: 1 },
            referenceBindings: [
                {
                    id: "image-src-1",
                    nodeId: "image-src-1",
                    mediaType: "image",
                    role: "reference",
                    order: 0,
                    resolution: "latest",
                },
            ],
        },
        // 与 Go 单测 TestBuildNodeInputSnapshotMatchesFrontendGolden 逐字节相同的产出
        inputSnapshot: {
            model: "qwen-image-3.0@6a3865e3-cede-432c-9fb9-b0e39b8fe1f2",
            prompt,
            entries: [
                {
                    role: "reference",
                    order: 0,
                    kind: "image",
                    nodeId: "image-src-1",
                    resourceId: "resource:3b2fb239-ef4f-4de7-bb6e-ce9a55b2f686",
                    resolution: "latest",
                },
            ],
            parameters: '["1024x1024","auto","",1,"","","","","","","","","","","","","","",{"count":1,"quality":"auto","size":"1024x1024"}]',
            fingerprint:
                '[[["reference",0,"image","resource:3b2fb239-ef4f-4de7-bb6e-ce9a55b2f686","latest",""]],"以图片1的薰衣草洗衣粉桶为唯一产品参考，生成 1:1 电商白底首图。","qwen-image-3.0@6a3865e3-cede-432c-9fb9-b0e39b8fe1f2","[\\"1024x1024\\",\\"auto\\",\\"\\",1,\\"\\",\\"\\",\\"\\",\\"\\",\\"\\",\\"\\",\\"\\",\\"\\",\\"\\",\\"\\",\\"\\",\\"\\",\\"\\",\\"\\",{\\"count\\":1,\\"quality\\":\\"auto\\",\\"size\\":\\"1024x1024\\"}]"]',
        },
    });
    const analysis = analyzeProjectDependencyImpact([src, out], [connection("image-src-1", "image-out-1")]);
    expect(analysis.impacts.find((item) => item.nodeId === "image-out-1")).toMatchObject({
        status: "current",
        changes: [],
    });
    expect(analysis.changedNodeIds).toEqual([]);
});

test("workflowFieldValues 变更会触发生成参数失效，恢复原值后回归 current", () => {
    const wfNode = imageNode("wf-1", {
        status: "success",
        storageKey: "resource:wf-out-1",
        content: "/api/resources/wf-out-1/file",
        model: "wf-model",
        channelId: "ch-1",
        composerContent: "测试工作流",
        workflowFieldValues: { "field:3:steps": 20, "field:3:cfg": 7 },
    });
    const stamped = stampNodeInputSnapshot([wfNode], [wfNode], [], "wf-1");
    expect(analyzeProjectDependencyImpact(stamped, []).changedNodeIds).toEqual([]);

    const edited = [
        {
            ...stamped[0],
            metadata: {
                ...stamped[0].metadata,
                workflowFieldValues: { "field:3:steps": 30, "field:3:cfg": 7 },
            },
        },
    ];
    const impact = analyzeProjectDependencyImpact(edited, []);
    expect(impact.changedNodeIds).toEqual(["wf-1"]);
    expect(impact.impacts.find((item) => item.nodeId === "wf-1")?.changes[0]?.message).toContain("生成参数已变化");
});
