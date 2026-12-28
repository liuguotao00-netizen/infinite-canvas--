import { render } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";

import * as connectionIndexModule from "@/features/canvas/lib/canvas-connection-index";
import * as spatialIndexModule from "@/features/canvas/lib/canvas-spatial-index";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { useCanvasRenderWindow } from "./use-canvas-render-window";

function makeNode(id: string, x: number, y: number, overrides: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: `节点 ${id}`,
        position: { x, y },
        width: 300,
        height: 200,
        metadata: { status: "idle", content: `https://cdn.example/${id}.png` },
        ...overrides,
    };
}

describe("useCanvasRenderWindow 几何守卫", () => {
    test("仅更新 progress/title/status 时空间索引与连线索引 0 重建，且 visibleNodes 始终输出最新节点对象", () => {
        const buildSpatialSpy = vi.spyOn(spatialIndexModule, "buildCanvasSpatialIndex");
        const buildConnectionSpy = vi.spyOn(connectionIndexModule, "buildCanvasConnectionIndex");

        const initialNodes = [makeNode("n1", 40, 40), makeNode("n2", 420, 40)];
        const connections: CanvasConnection[] = [{ id: "c1", fromNodeId: "n1", toNodeId: "n2" }];
        const viewport = { x: 0, y: 0, k: 1 };
        const size = { width: 1200, height: 800 };
        const hiddenIds = new Set<string>();
        const selectedNodeIds = new Set<string>();

        let latestVisible: CanvasNodeData[] = [];
        const latestWindowState: { current: ReturnType<typeof useCanvasRenderWindow> | null } = { current: null };
        function Harness({ nodes }: { nodes: CanvasNodeData[] }) {
            const windowState = useCanvasRenderWindow({
                nodes,
                connections,
                viewport,
                size,
                hiddenIds,
                selectedNodeIds,
                dialogNodeId: null,
            });
            latestVisible = windowState.visibleNodes;
            latestWindowState.current = windowState;
            return null;
        }

        const { rerender } = render(<Harness nodes={initialNodes} />);
        // 初始渲染：构建 1 次节点空间索引 + 1 次连线空间索引（连线索引内部也会调用 1 次 buildCanvasSpatialIndex）
        const spatialCallsAfterMount = buildSpatialSpy.mock.calls.length;
        const connectionCallsAfterMount = buildConnectionSpy.mock.calls.length;
        const initialSpatialIndex = latestWindowState.current?.spatialIndex;
        const initialConnectionSpatialIndex = latestWindowState.current?.connectionSpatialIndex;
        expect(connectionCallsAfterMount).toBe(1);
        expect(initialSpatialIndex).toBeDefined();
        expect(initialConnectionSpatialIndex).toBeDefined();
        expect(latestWindowState.current?.nodeById.get("n1")).toBe(initialNodes[0]);
        expect(latestVisible.find((item) => item.id === "n1")?.title).toBe("节点 n1");

        // 1. 仅更新非几何字段（title / status / progress / content）：空间索引与连线索引均 0 重建，但 visibleNodes 反映最新对象。
        const nonGeometryNodes: CanvasNodeData[] = [
            {
                ...initialNodes[0]!,
                title: "渲染中标题",
                metadata: {
                    ...initialNodes[0]!.metadata,
                    status: "loading",
                    ...({ progress: 55 } as Record<string, unknown>),
                },
            },
            initialNodes[1]!,
        ];
        rerender(<Harness nodes={nonGeometryNodes} />);
        expect(buildSpatialSpy.mock.calls.length).toBe(spatialCallsAfterMount);
        expect(buildConnectionSpy.mock.calls.length).toBe(connectionCallsAfterMount);
        expect(latestWindowState.current?.spatialIndex).toBe(initialSpatialIndex);
        expect(latestWindowState.current?.connectionSpatialIndex).toBe(initialConnectionSpatialIndex);
        expect(latestWindowState.current?.nodeById.get("n1")).toBe(nonGeometryNodes[0]);
        const updatedVisibleN1 = latestVisible.find((item) => item.id === "n1");
        expect(updatedVisibleN1).toBe(nonGeometryNodes[0]);
        expect(updatedVisibleN1?.title).toBe("渲染中标题");
        expect(updatedVisibleN1?.metadata?.status).toBe("loading");

        // 2. 拖动节点位置（几何变化）：空间索引与连线索引立即重建。
        const movedNodes: CanvasNodeData[] = [
            { ...nonGeometryNodes[0]!, position: { x: 180, y: 120 } },
            nonGeometryNodes[1]!,
        ];
        rerender(<Harness nodes={movedNodes} />);
        expect(buildSpatialSpy.mock.calls.length).toBeGreaterThan(spatialCallsAfterMount);
        expect(buildConnectionSpy.mock.calls.length).toBe(connectionCallsAfterMount + 1);
        expect(latestWindowState.current?.spatialIndex).not.toBe(initialSpatialIndex);
        expect(latestWindowState.current?.connectionSpatialIndex).not.toBe(initialConnectionSpatialIndex);
        expect(latestVisible.find((item) => item.id === "n1")).toBe(movedNodes[0]);

        buildSpatialSpy.mockRestore();
        buildConnectionSpy.mockRestore();
    });
});
