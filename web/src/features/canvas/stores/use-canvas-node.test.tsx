import { act, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test } from "vitest";

import { useCanvasNode, useCanvasStore } from "@/features/canvas";
import { CanvasNodeType, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";

function makeNode(id: string, title = `节点 ${id}`): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title,
        position: { x: 0, y: 0 },
        width: 420,
        height: 236,
        metadata: { status: "idle", content: `https://cdn.example/${id}.png` },
    };
}

function makeProject(id: string, nodes: CanvasNodeData[]): CanvasProject {
    return {
        id,
        title: "测试画布",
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

describe("useCanvasNode", () => {
    test("更新画布内其他节点时，精准单节点订阅者 0 次重渲染；目标节点变动或删除时精准刷新", () => {
        const nodes = Array.from({ length: 50 }, (_, index) => makeNode(`n-${index}`));
        useCanvasStore.setState({ projects: [makeProject("p1", nodes)] });

        let renderCount = 0;
        function NodeTitleProbe({ projectId, nodeId }: { projectId: string; nodeId: string | null }) {
            renderCount += 1;
            const node = useCanvasNode(projectId, nodeId);
            return <div data-testid="probe">{node ? node.title : "empty"}</div>;
        }

        const { rerender } = render(<NodeTitleProbe projectId="p1" nodeId="n-0" />);
        expect(screen.getByTestId("probe").textContent).toBe("节点 n-0");
        expect(renderCount).toBe(1);

        // 更新兄弟节点 n-1 的坐标、标题与生成状态：n-0 引用未变，订阅者 0 次重渲染。
        act(() => {
            useCanvasStore.getState().updateProject("p1", {
                nodes: useCanvasStore.getState().projects[0]!.nodes.map((item) =>
                    item.id === "n-1"
                        ? { ...item, title: "已改名", position: { x: 320, y: 180 }, metadata: { ...item.metadata, status: "loading" } }
                        : item,
                ),
            });
        });
        expect(renderCount).toBe(1);

        // 更新目标节点 n-0 本身：精准触发 1 次重渲染并呈现最新标题。
        act(() => {
            useCanvasStore.getState().updateProject("p1", {
                nodes: useCanvasStore.getState().projects[0]!.nodes.map((item) =>
                    item.id === "n-0" ? { ...item, title: "目标节点更新" } : item,
                ),
            });
        });
        expect(renderCount).toBe(2);
        expect(screen.getByTestId("probe").textContent).toBe("目标节点更新");

        // 删除目标节点：回到 undefined。
        act(() => {
            useCanvasStore.getState().updateProject("p1", {
                nodes: useCanvasStore.getState().projects[0]!.nodes.filter((item) => item.id !== "n-0"),
            });
        });
        expect(renderCount).toBe(3);
        expect(screen.getByTestId("probe").textContent).toBe("empty");

        // nodeId 为 null 时返回 undefined，且后续节点变动不触发重渲染。
        rerender(<NodeTitleProbe projectId="p1" nodeId={null} />);
        const countAfterNull = renderCount;
        act(() => {
            useCanvasStore.getState().updateProject("p1", {
                nodes: useCanvasStore.getState().projects[0]!.nodes.map((item) =>
                    item.id === "n-2" ? { ...item, title: "再次改动" } : item,
                ),
            });
        });
        expect(renderCount).toBe(countAfterNull);
    });
});
