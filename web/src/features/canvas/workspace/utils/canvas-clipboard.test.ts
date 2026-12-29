import { expect, test } from "vitest";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import {
    buildCanvasClipboard,
    buildPastedCanvasNodes,
    CANVAS_CLIPBOARD_MAX_ITEMS,
    CANVAS_CLIPBOARD_TYPE,
    canvasClipboardSelectionSize,
    classifyClipboardUrl,
    formatCanvasClipboardMarker,
    parseCanvasClipboardToken,
} from "./canvas-clipboard";
import { isCanvasClipboardRecordExpired } from "../../services/canvas-clipboard-store";

function image(id: string, metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return { id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content: `https://cdn.example/${id}.png`, storageKey: `resource:${id}`, status: "success", taskId: "task-old", ...metadata } };
}

test("复制保留持久化媒体并剥离任务/版本/分组闭包外节点；超500条提前拒绝", () => {
    const group: CanvasNodeData = { id: "g", type: CanvasNodeType.Group, title: "组", position: { x: 0, y: 0 }, width: 200, height: 200, metadata: {} };
    const child = image("c1", { groupId: "g", mediaVersions: [{ id: "v1", number: 1, createdAt: "2026-01-01T00:00:00Z", source: "upload", media: {} }] });
    const outside = image("o1");
    const connections: CanvasConnection[] = [{ id: "e1", fromNodeId: "g", toNodeId: "c1" }, { id: "e2", fromNodeId: "g", toNodeId: "o1" }];
    expect(canvasClipboardSelectionSize([group, child, outside], connections, new Set(["g"]))).toBe(3);
    const clipboard = buildCanvasClipboard([group, child, outside], connections, new Set(["g"]), "token-1");
    expect(clipboard?.nodes.map((node) => node.id)).toEqual(["g", "c1"]);
    expect(clipboard?.nodes[1].metadata?.taskId).toBeUndefined();
    expect(clipboard?.nodes[1].metadata?.mediaVersions).toBeUndefined();
    expect(clipboard?.nodes[1].metadata?.content).toBe("https://cdn.example/c1.png");
    expect(clipboard?.nodes[1].metadata?.storageKey).toBe("resource:c1");
    expect(clipboard?.nodes[1].metadata?.status).toBe("success");
    expect(clipboard?.connections).toHaveLength(1);

    const many = Array.from({ length: CANVAS_CLIPBOARD_MAX_ITEMS + 1 }, (_, index) => image(`n${index}`));
    expect(canvasClipboardSelectionSize(many, [], new Set(many.map((node) => node.id)))).toBe(CANVAS_CLIPBOARD_MAX_ITEMS + 1);
    expect(buildCanvasClipboard(many, [], new Set(many.map((node) => node.id)), "token-2")).toBeNull();
});

test("粘贴重映射闭包内引用（含后向引用），剥离选区外绑定与旧画布节点 ID 并给出原因", () => {
    const source = image("source", { composerContent: "用 @[node:source] 和 @[node:external] 生成", generationSpec: { version: 1, prompt: "x", referenceBindings: [{ id: "b1", nodeId: "source", mediaType: "image", role: "reference", order: 0, resolution: "latest" }, { id: "b2", nodeId: "external", mediaType: "image", role: "first-frame", order: 1, resolution: "latest" }] } });
    const consumer = image("consumer", { firstFrameNodeId: "source", lastFrameNodeId: "external", groupId: "absent-group" });
    // 顺序故意让 consumer 引用后出现的 source，验证先统一分配身份再重写。
    const clipboard = { token: "t", nodes: [consumer, source], connections: [{ id: "e", fromNodeId: "source", toNodeId: "consumer" }] as CanvasConnection[] };
    const result = buildPastedCanvasNodes(clipboard, { x: 500, y: 500 });
    expect(result.pastedNodes).toHaveLength(2);
    const pastedConsumer = result.pastedNodes[0];
    const pastedSource = result.pastedNodes[1];
    expect(pastedConsumer.metadata?.firstFrameNodeId).toBe(pastedSource.id);
    expect(pastedConsumer.metadata?.firstFrameNodeId).not.toBe("source");
    expect(pastedConsumer.metadata?.lastFrameNodeId).toBeUndefined();
    expect(pastedConsumer.metadata?.groupId).toBeUndefined();
    expect(pastedSource.metadata?.composerContent).toContain(`@[node:${pastedSource.id}]`);
    expect(pastedSource.metadata?.composerContent).not.toContain("external");
    const bindings = (pastedSource.metadata?.generationSpec as { referenceBindings?: Array<{ nodeId?: string; order: number }> } | undefined)?.referenceBindings;
    expect(bindings).toHaveLength(1);
    expect(bindings?.[0]).toMatchObject({ nodeId: pastedSource.id, order: 0 });
    expect(result.nextConnections[0]).toMatchObject({ fromNodeId: pastedSource.id, toNodeId: pastedConsumer.id });
    expect(result.pastedNodes.some((node) => node.id === "source" || node.id === "consumer")).toBe(false);
    expect(result.unresolvedReferences.some((item) => item.includes("尾帧引用"))).toBe(true);
    expect(result.unresolvedReferences.some((item) => item.includes("@[node:external]"))).toBe(true);
    expect(result.unresolvedReferences.some((item) => item.includes("生成引用绑定"))).toBe(true);
    // 连续粘贴两次生成两组互不串联的新对象，且保留媒体结果与正确的 copiedFromNodeId。
    expect(pastedSource.metadata?.content).toBe("https://cdn.example/source.png");
    expect(pastedSource.metadata?.storageKey).toBe("resource:source");
    expect(pastedSource.metadata?.copiedFromNodeId).toBe("source");
    const second = buildPastedCanvasNodes(clipboard, { x: 500, y: 500 }, { nodes: [source, consumer, ...result.pastedNodes] });
    expect(second.pastedNodes[0].id).not.toBe(pastedConsumer.id);
    expect(result.pastedNodes[1].title).toBe("source_copy1");
    expect(second.pastedNodes[1].title).toBe("source_copy2");
});

test("同画布粘贴保留未复制上游参考节点的引用与入边，跨画布仍剥离悬空绑定", () => {
    const upstream = image("ref-1");
    const target = image("gen-1", {
        firstFrameNodeId: "ref-1",
        composerContent: "参考 @[node:ref-1] 生成海报",
        generationSpec: {
            version: 1,
            prompt: "参考 @[node:ref-1] 生成海报",
            referenceBindings: [{ id: "b1", nodeId: "ref-1", mediaType: "image", role: "reference", order: 0, resolution: "latest" }],
        },
    });
    const connections: CanvasConnection[] = [{ id: "edge-1", fromNodeId: "ref-1", toNodeId: "gen-1" }];
    const clipboard = buildCanvasClipboard([upstream, target], connections, new Set(["gen-1"]), "tok-same")!;

    // 同画布粘贴：ref-1 仍在目标画布上，应保留引用并补挂入边
    const sameCanvas = buildPastedCanvasNodes(clipboard, { x: 400, y: 400 }, { nodes: [upstream, target], connections });
    expect(sameCanvas.unresolvedReferences).toEqual([]);
    const pasted = sameCanvas.pastedNodes[0]!;
    expect(pasted.metadata?.content).toBe("https://cdn.example/gen-1.png");
    expect(pasted.metadata?.firstFrameNodeId).toBe("ref-1");
    expect(pasted.metadata?.composerContent).toBe("参考 @[node:ref-1] 生成海报");
    expect(sameCanvas.nextConnections).toHaveLength(1);
    expect(sameCanvas.nextConnections[0]).toMatchObject({ fromNodeId: "ref-1", toNodeId: pasted.id });

    // 跨画布粘贴：目标画布不含 ref-1，悬空引用必须剥离
    const otherCanvas = buildPastedCanvasNodes(clipboard, { x: 400, y: 400 }, { nodes: [], connections: [] });
    expect(otherCanvas.pastedNodes[0]?.metadata?.firstFrameNodeId).toBeUndefined();
    expect(otherCanvas.nextConnections).toHaveLength(0);
    expect(otherCanvas.unresolvedReferences.length).toBeGreaterThan(0);
});

test("parseCanvasClipboardToken 识别自定义 MIME 与纯文本标记，忽略普通外部文本", () => {
    const fakeData = (map: Record<string, string>) => ({ getData: (type: string) => map[type] || "" });
    expect(parseCanvasClipboardToken(fakeData({ [CANVAS_CLIPBOARD_TYPE]: "tok-a" }))).toBe("tok-a");
    expect(parseCanvasClipboardToken(fakeData({ "text/plain": formatCanvasClipboardMarker("tok-b") }))).toBe("tok-b");
    expect(parseCanvasClipboardToken(fakeData({ "text/plain": "普通文字" }))).toBeNull();
});

test("复制包版本/过期判定：旧版本、过期与缺失一律拒绝恢复", () => {
    const now = 10_000;
    expect(isCanvasClipboardRecordExpired({ version: 2, expiresAt: now + 1 }, now)).toBe(false);
    expect(isCanvasClipboardRecordExpired({ version: 2, expiresAt: now }, now)).toBe(true);
    expect(isCanvasClipboardRecordExpired({ version: 1, expiresAt: now + 1 }, now)).toBe(true);
    expect(isCanvasClipboardRecordExpired(null, now)).toBe(true);
});


test("可分享地址与媒体地址识别：仅单个 http(s)，普通文本保持文本节点", () => {
    expect(classifyClipboardUrl("https://canvas.example/share/canvas/token-123")).toEqual({ kind: "share", url: "https://canvas.example/share/canvas/token-123" });
    expect(classifyClipboardUrl("https://cdn.example/a.png?sig=1")).toEqual({ kind: "image", url: "https://cdn.example/a.png?sig=1" });
    expect(classifyClipboardUrl("https://cdn.example/clip.MP4")).toEqual({ kind: "video", url: "https://cdn.example/clip.MP4" });
    expect(classifyClipboardUrl("请看 https://cdn.example/a.png")).toBeNull();
    expect(classifyClipboardUrl("https://cdn.example/page")).toBeNull();
    expect(classifyClipboardUrl("ftp://cdn.example/a.png")).toBeNull();
});

test("区域标注节点经剪贴板复制与跨画布粘贴后彻底清除 mask、references 与悬空 generationType=edit", () => {
    const regionEditNode = image("region-1", {
        prompt: "修改背景天空",
        generationType: "edit",
        mask: "resource:mask-region-1",
        references: ["resource:ref-origin-1"],
    });
    const clipboard = buildCanvasClipboard([regionEditNode], [], new Set(["region-1"]), "token-mask");
    expect(clipboard).not.toBeNull();
    expect(clipboard!.nodes[0]?.metadata?.mask).toBeUndefined();
    expect(clipboard!.nodes[0]?.metadata?.references).toBeUndefined();
    expect(clipboard!.nodes[0]?.metadata?.generationType).toBeUndefined();

    // 即使直接构造未经 buildCanvasClipboard 清洗的旧剪贴板载荷，粘贴出口也必须兜底清除 mask/references/edit，但保留成品图
    const pasted = buildPastedCanvasNodes(
        { token: "legacy", nodes: [regionEditNode], connections: [] },
        { x: 300, y: 300 },
    );
    const meta = pasted.pastedNodes[0]?.metadata;
    expect(meta?.content).toBe("https://cdn.example/region-1.png");
    expect(meta?.storageKey).toBe("resource:region-1");
    expect(meta?.mask).toBeUndefined();
    expect(meta?.references).toBeUndefined();
    expect(meta?.generationType).toBeUndefined();
    expect(meta?.prompt).toBe("修改背景天空");
});
