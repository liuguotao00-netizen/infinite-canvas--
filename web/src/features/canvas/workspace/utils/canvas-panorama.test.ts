import { describe, expect, test } from "vitest";

import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { resolvePanoramaSourceNode } from "./canvas-panorama";

const makeNode = (id: string, type: CanvasNodeType, metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData => ({
    id,
    type,
    title: id,
    position: { x: 0, y: 0 },
    width: 300,
    height: 200,
    metadata,
});

describe("resolvePanoramaSourceNode", () => {
    test("空全景节点自动读取连入的首个有效上游图片节点", () => {
        const upstreamImg = makeNode("img-up", CanvasNodeType.Image, { storageKey: "resource:pano-src" });
        const upstreamText = makeNode("txt-up", CanvasNodeType.Text, { content: "描述词" });
        const emptyPano = makeNode("pano-1", CanvasNodeType.Panorama, {});
        const connections: CanvasConnection[] = [
            { id: "c1", fromNodeId: "txt-up", toNodeId: "pano-1" },
            { id: "c2", fromNodeId: "img-up", toNodeId: "pano-1" },
        ];

        const resolved = resolvePanoramaSourceNode(emptyPano, [upstreamText, upstreamImg, emptyPano], connections);
        expect(resolved).toEqual({ sourceNode: upstreamImg, fromUpstream: true });
    });

    test("全景节点自身已有图片时优先自身而非上游", () => {
        const upstreamImg = makeNode("img-up", CanvasNodeType.Image, { storageKey: "resource:up" });
        const ownPano = makeNode("pano-1", CanvasNodeType.Panorama, { storageKey: "resource:own" });
        const resolved = resolvePanoramaSourceNode(ownPano, [upstreamImg, ownPano], [{ id: "c1", fromNodeId: "img-up", toNodeId: "pano-1" }]);
        expect(resolved).toEqual({ sourceNode: ownPano, fromUpstream: false });
    });
});
