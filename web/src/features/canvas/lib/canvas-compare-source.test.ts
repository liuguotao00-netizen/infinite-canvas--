import { describe, expect, test } from "vitest";

import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { buildCompareImageItem, resolveUpstreamCompareNode } from "./canvas-compare-source";

function makeImageNode(id: string, overrides?: Partial<CanvasNodeData>): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: `图片-${id}`,
        position: { x: 0, y: 0 },
        width: 320,
        height: 240,
        metadata: {
            content: `https://cdn.example/${id}.png`,
            storageKey: `resource:${id}`,
            naturalWidth: 1024,
            naturalHeight: 768,
            model: "flux-pro",
        },
        ...overrides,
    };
}

function makeConfigNode(id: string): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Config,
        title: `配置-${id}`,
        position: { x: 0, y: 0 },
        width: 240,
        height: 160,
        metadata: {},
    };
}

describe("canvas-compare-source（上游原图解析与对比条目构造）", () => {
    test("优先按 metadata.videoFrameSourceNodeId 查找可用上游图片节点，并排除自身与无图节点", () => {
        const source = makeImageNode("src-frame");
        const emptySource = makeImageNode("empty", { metadata: {} });
        const target = makeImageNode("target", {
            metadata: {
                content: "https://cdn.example/target.png",
                videoFrameSourceNodeId: "src-frame",
            },
        });
        expect(resolveUpstreamCompareNode(target, [source, emptySource, target], [])?.id).toBe("src-frame");

        // 指向自身或无图节点时不误命中
        const selfRef = makeImageNode("self", {
            metadata: { content: "https://cdn.example/self.png", videoFrameSourceNodeId: "self" },
        });
        expect(resolveUpstreamCompareNode(selfRef, [selfRef], [])).toBeNull();

        const emptyRef = makeImageNode("empty-ref", {
            metadata: { content: "https://cdn.example/empty-ref.png", videoFrameSourceNodeId: "empty" },
        });
        expect(resolveUpstreamCompareNode(emptyRef, [emptySource, emptyRef], [])).toBeNull();
    });

    test("其次按 metadata.mediaRecipe 原件 resourceId / localKey 匹配上游原图节点", () => {
        const original = makeImageNode("orig-1", {
            metadata: {
                content: "https://cdn.example/orig-1.png",
                storageKey: "resource:res-orig-1",
            },
        });
        const edited = makeImageNode("edited-1", {
            metadata: {
                content: "https://cdn.example/edited-1.png",
                mediaRecipe: {
                    id: "recipe-1",
                    source: { kind: "image", resourceId: "res-orig-1" },
                    steps: [],
                },
            },
        });

        expect(resolveUpstreamCompareNode(edited, [original, edited], [])?.id).toBe("orig-1");
    });

    test("沿入边 connections 按 referenceOrder 升序查找，并支持穿透 Config 节点与防环", () => {
        const imgLate = makeImageNode("img-late");
        const imgEarly = makeImageNode("img-early");
        const cfgA = makeConfigNode("cfg-a");
        const cfgB = makeConfigNode("cfg-b");
        const target = makeImageNode("target");

        const connections: CanvasConnection[] = [
            { id: "e1", fromNodeId: "img-late", toNodeId: "target", referenceOrder: 2 },
            { id: "e2", fromNodeId: "cfg-a", toNodeId: "target", referenceOrder: 0 },
            { id: "e3", fromNodeId: "cfg-b", toNodeId: "cfg-a", referenceOrder: 0 },
            { id: "e4", fromNodeId: "cfg-a", toNodeId: "cfg-b", referenceOrder: 1 }, // 故意成环
            { id: "e5", fromNodeId: "img-early", toNodeId: "cfg-b", referenceOrder: 0 },
        ];

        // cfg-a 的 referenceOrder 最小，先顺着 cfg-a -> cfg-b -> img-early，遇环不死循环
        const hit = resolveUpstreamCompareNode(target, [imgLate, imgEarly, cfgA, cfgB, target], connections);
        expect(hit?.id).toBe("img-late"); // 同层优先直接命中的上游图片（BFS：先扫 target 的直接入边再穿透 Config）

        // 当只有穿透 Config 的上游图片时，能正确穿透 Config 找到 img-early
        const onlyViaConfig = connections.filter((edge) => edge.id !== "e1");
        const hitViaConfig = resolveUpstreamCompareNode(target, [imgLate, imgEarly, cfgA, cfgB, target], onlyViaConfig);
        expect(hitViaConfig?.id).toBe("img-early");
    });

    test("无入边时按 metadata.references 顺序兜底匹配节点 ID 或资源键", () => {
        const refImg = makeImageNode("ref-img", {
            metadata: { content: "https://cdn.example/ref-img.png", storageKey: "resource:r-99" },
        });
        const targetById = makeImageNode("t-id", {
            metadata: { content: "https://cdn.example/t.png", references: ["missing-node", "ref-img"] },
        });
        const targetByKey = makeImageNode("t-key", {
            metadata: { content: "https://cdn.example/t2.png", references: ["resource:r-99"] },
        });

        expect(resolveUpstreamCompareNode(targetById, [refImg, targetById], [])?.id).toBe("ref-img");
        expect(resolveUpstreamCompareNode(targetByKey, [refImg, targetByKey], [])?.id).toBe("ref-img");
    });

    test("buildCompareImageItem 正确提取标题、地址、存储键、自然尺寸与模型信息", () => {
        const node = makeImageNode("n1", { title: "" });
        expect(buildCompareImageItem(node)).toEqual({
            id: "n1",
            title: "图片节点",
            src: "https://cdn.example/n1.png",
            storageKey: "resource:n1",
            width: 1024,
            height: 768,
            model: "flux-pro",
        });
    });
});
