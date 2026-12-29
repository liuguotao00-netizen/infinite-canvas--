import { describe, expect, it } from "vitest";

import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import {
    buildVisualQaPrompt,
    findUpstreamReferenceNodeIds,
    isInspectableImageNode,
} from "./canvas-visual-qa-prompt";

function makeNode(
    id: string,
    type: CanvasNodeType,
    overrides: Partial<CanvasNodeData> = {},
): CanvasNodeData {
    return {
        id,
        type,
        title: overrides.title ?? id,
        position: { x: 0, y: 0 },
        width: 300,
        height: 300,
        metadata: overrides.metadata,
    } as CanvasNodeData;
}

describe("canvas-visual-qa-prompt", () => {
    it("isInspectableImageNode 仅认可已完成且有媒体内容的图片与全景节点", () => {
        expect(isInspectableImageNode(makeNode("img-1", CanvasNodeType.Image, { metadata: { content: "https://a/1.png", status: "success" } }))).toBe(true);
        expect(isInspectableImageNode(makeNode("pano-1", CanvasNodeType.Panorama, { metadata: { storageKey: "k-1" } }))).toBe(true);
        expect(isInspectableImageNode(makeNode("img-loading", CanvasNodeType.Image, { metadata: { content: "https://a/1.png", status: "loading" } }))).toBe(false);
        expect(isInspectableImageNode(makeNode("img-empty", CanvasNodeType.Image, { metadata: {} }))).toBe(false);
        expect(isInspectableImageNode(makeNode("txt-1", CanvasNodeType.Text, { metadata: { content: "hello" } }))).toBe(false);
        expect(isInspectableImageNode(makeNode("vid-1", CanvasNodeType.Video, { metadata: { content: "https://a/v.mp4" } }))).toBe(false);
    });

    it("findUpstreamReferenceNodeIds 按 referenceOrder、Config 桥接与 inputSnapshot 追溯上游参考图并去重", () => {
        const nodes: CanvasNodeData[] = [
            makeNode("ref-b", CanvasNodeType.Image, { title: "侧面实拍图", metadata: { storageKey: "s-b" } }),
            makeNode("ref-a", CanvasNodeType.Image, { title: "正面实拍图", metadata: { storageKey: "s-a" } }),
            makeNode("ref-cfg", CanvasNodeType.Image, { title: "角色设定图", metadata: { storageKey: "s-c" } }),
            makeNode("ref-snap", CanvasNodeType.Image, { title: "细节特写", metadata: { storageKey: "s-d" } }),
            makeNode("cfg-1", CanvasNodeType.Config, { title: "配置节点" }),
            makeNode("out-1", CanvasNodeType.Image, {
                title: "主图1",
                metadata: {
                    storageKey: "s-out-1",
                    inputSnapshot: {
                        fingerprint: "fp-1",
                        prompt: "p",
                        entries: [{ role: "reference", order: 0, kind: "image", nodeId: "ref-snap", resolution: "snapshot" }],
                    },
                },
            }),
            makeNode("out-2", CanvasNodeType.Image, { title: "主图2", metadata: { storageKey: "s-out-2" } }),
        ];
        const connections: CanvasConnection[] = [
            { id: "e1", fromNodeId: "ref-b", toNodeId: "out-1", referenceOrder: 2 },
            { id: "e2", fromNodeId: "ref-a", toNodeId: "out-1", referenceOrder: 0 },
            { id: "e3", fromNodeId: "ref-cfg", toNodeId: "cfg-1", referenceOrder: 0 },
            { id: "e4", fromNodeId: "cfg-1", toNodeId: "out-2", referenceOrder: 0 },
            // 指向同批次其他目标节点不应被误当成上游原图重复计入
            { id: "e5", fromNodeId: "out-1", toNodeId: "out-2", referenceOrder: 1 },
        ];

        const upstream = findUpstreamReferenceNodeIds(["out-1", "out-2"], nodes, connections);
        expect(upstream).toEqual(["ref-a", "ref-b", "ref-snap", "ref-cfg"]);
    });

    it("buildVisualQaPrompt 输出含 canvas_inspect_image、5 项质检维度与禁自动扣费约束的完整指令", () => {
        const nodes: CanvasNodeData[] = [
            makeNode("ref-1", CanvasNodeType.Image, { title: "商品白底实拍", metadata: { storageKey: "s-ref" } }),
            makeNode("gen-1", CanvasNodeType.Image, { title: "淘宝首图", metadata: { storageKey: "s-gen-1" } }),
            makeNode("gen-2", CanvasNodeType.Image, { title: "卖点图2", metadata: { storageKey: "s-gen-2" } }),
        ];
        const connections: CanvasConnection[] = [
            { id: "c1", fromNodeId: "ref-1", toNodeId: "gen-1", referenceOrder: 0 },
            { id: "c2", fromNodeId: "ref-1", toNodeId: "gen-2", referenceOrder: 0 },
        ];

        const result = buildVisualQaPrompt({
            targetNodeIds: ["gen-1", "gen-2", "gen-1"],
            nodes,
            connections,
            modeHint: "ecommerce",
        });

        expect(result.targetNodeIds).toEqual(["gen-1", "gen-2"]);
        expect(result.upstreamReferenceNodeIds).toEqual(["ref-1"]);
        expect(result.referenceNodeIds).toEqual(["ref-1", "gen-1", "gen-2"]);

        expect(result.prompt).toContain("电商商品视觉保真质检");
        expect(result.prompt).toContain("canvas_inspect_image");
        expect(result.prompt).toContain("「淘宝首图」（节点 ID: gen-1）");
        expect(result.prompt).toContain("「商品白底实拍」（节点 ID: ref-1）");
        expect(result.prompt).toContain("商品轮廓 / 角色五官一致性");
        expect(result.prompt).toContain("材质与配色还原");
        expect(result.prompt).toContain("Logo / 印字无错字");
        expect(result.prompt).toContain("无多余穿帮配件");
        expect(result.prompt).toContain("画面文字可读性与安全区");
        expect(result.prompt).toContain("请勿自动发起重绘或扣费生成");
    });

    it("短剧模式下切换到短剧角色一致性提示且无上游连线时安全降级", () => {
        const nodes: CanvasNodeData[] = [
            makeNode("shot-1", CanvasNodeType.Image, { title: "第1镜特写", metadata: { storageKey: "s-1" } }),
        ];
        const result = buildVisualQaPrompt({
            targetNodeIds: ["shot-1"],
            nodes,
            connections: [],
            modeHint: "short_drama",
        });

        expect(result.upstreamReferenceNodeIds).toEqual([]);
        expect(result.referenceNodeIds).toEqual(["shot-1"]);
        expect(result.prompt).toContain("短剧分镜与角色一致性视觉质检");
        expect(result.prompt).toContain("未检测到连线关联的上游参考图");
    });
});
