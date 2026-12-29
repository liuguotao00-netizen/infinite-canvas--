import { act, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test } from "vitest";

import { useCanvasStore } from "@/features/canvas";
import { CanvasNodeType, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";
import { useStableCanvasSelectableNodes } from "./use-stable-canvas-selectable-nodes";

function makeNode(id: string, overrides: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: `图片 ${id}`,
        position: { x: 10, y: 20 },
        width: 420,
        height: 236,
        metadata: { status: "idle", content: `https://cdn.example/${id}.png` },
        ...overrides,
    };
}

function makeProject(id: string, nodes: CanvasNodeData[]): CanvasProject {
    return {
        id,
        title: "Agent 画布",
        createdAt: "2026-12-27T00:00:00Z",
        updatedAt: "2026-12-27T00:00:00Z",
        nodes,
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
    };
}

afterEach(() => {
    useCanvasStore.setState({ projects: [] });
});

describe("useStableCanvasSelectableNodes", () => {
    test("拖动坐标、缩放尺寸或更新生成进度时 0 次重渲染；标题/素材就绪态变动时精准刷新", () => {
        useCanvasStore.setState({
            projects: [makeProject("p1", [makeNode("n1"), makeNode("n2", { type: CanvasNodeType.Text, title: "脚本" })])],
        });

        let renderCount = 0;
        function Probe({ projectId }: { projectId: string }) {
            renderCount += 1;
            const nodes = useStableCanvasSelectableNodes(projectId);
            return (
                <div data-testid="probe">
                    {nodes.map((node) => `${node.id}:${node.type}:${node.title}:${node.assetSelectable}`).join("|")}
                </div>
            );
        }

        render(<Probe projectId="p1" />);
        expect(renderCount).toBe(1);
        expect(screen.getByTestId("probe").textContent).toBe("n1:image:图片 n1:false|n2:text:脚本:false");

        // 1. 拖动节点坐标 + 缩放尺寸 + 更新生成进度：0 次重渲染。
        act(() => {
            useCanvasStore.getState().updateProject("p1", {
                nodes: useCanvasStore.getState().projects[0]!.nodes.map((node) =>
                    node.id === "n1"
                        ? {
                            ...node,
                            position: { x: 520, y: 340 },
                            width: 640,
                            height: 360,
                            metadata: {
                                ...node.metadata,
                                status: "loading",
                                content: "https://cdn.example/n1-v2.png",
                                ...({ progress: 72 } as Record<string, unknown>),
                            },
                        }
                        : node,
                ),
            });
        });
        expect(renderCount).toBe(1);

        // 2. 节点标题变更：触发精准重渲染。
        act(() => {
            useCanvasStore.getState().updateProject("p1", {
                nodes: useCanvasStore.getState().projects[0]!.nodes.map((node) =>
                    node.id === "n1" ? { ...node, title: "主视觉封面" } : node,
                ),
            });
        });
        expect(renderCount).toBe(2);
        expect(screen.getByTestId("probe").textContent).toBe("n1:image:主视觉封面:false|n2:text:脚本:false");

        // 3. 节点完成并绑定素材 assetId + status=success：assetSelectable 变为 true 并刷新。
        act(() => {
            useCanvasStore.getState().updateProject("p1", {
                nodes: useCanvasStore.getState().projects[0]!.nodes.map((node) =>
                    node.id === "n1"
                        ? { ...node, metadata: { ...node.metadata, assetId: "asset-1", status: "success" } }
                        : node,
                ),
            });
        });
        expect(renderCount).toBe(3);
        expect(screen.getByTestId("probe").textContent).toBe("n1:image:主视觉封面:true|n2:text:脚本:false");
    });
});
