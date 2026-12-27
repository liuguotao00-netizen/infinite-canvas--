import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import { stampNodeInputSnapshot } from "../../../generation/domain/node-dependencies";
import { CanvasDependencyImpact } from "./canvas-dependency-impact";
import type { CanvasPageModel } from "../canvas-page-model";

function imageNode(id: string, metadata: CanvasNodeMetadata): CanvasNodeData {
    return { id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width: 400, height: 300, metadata };
}

function messageSpies() {
    return { success: vi.fn(), error: vi.fn(), warning: vi.fn() };
}

test("输入影响弹窗打开不建单；提交回执未产生新可用结果时不推进下游也不虚报提交", async () => {
    const a = imageNode("a", { content: "resource:a1", storageKey: "resource:a1", status: "success" });
    const b = imageNode("b", { content: "resource:b1", storageKey: "resource:b1", status: "success", composerContent: "把 A 改为夜景", model: "m", channelId: "ch" });
    const c = imageNode("c", { content: "resource:c1", storageKey: "resource:c1", status: "success", composerContent: "在 B 上添加文字", model: "m", channelId: "ch" });
    const d = imageNode("d", { content: "resource:d1", storageKey: "resource:d1", status: "success", composerContent: "合成 B 与 C", model: "m", channelId: "ch" });
    const connections: CanvasConnection[] = [
        { id: "ab", fromNodeId: "a", toNodeId: "b" },
        { id: "bc", fromNodeId: "b", toNodeId: "c" },
        { id: "bd", fromNodeId: "b", toNodeId: "d" },
        { id: "cd", fromNodeId: "c", toNodeId: "d" },
    ];
    let nodes = [a, b, c, d];
    for (const node of nodes) nodes = stampNodeInputSnapshot(nodes, [a, b, c, d], connections, node.id);
    const changedA = imageNode("a", { content: "resource:a2", storageKey: "resource:a2", status: "success" });
    const currentNodes = [changedA, ...nodes.slice(1)];
    const recomputeNode = vi.fn(async (node: CanvasNodeData) => [{ nodeId: node.id, intent: "recompute" as const, status: "submitted" as const, taskId: `task-${node.id}` }]);
    const message = messageSpies();
    const view = { state: { nodes: currentNodes, connections, message }, tasks: { recomputeNode } } as unknown as CanvasPageModel;
    render(<CanvasDependencyImpact view={view} />);
    const trigger = screen.getByRole("button", { name: /输入影响 3/ });
    fireEvent.click(trigger);
    await waitFor(() => expect(screen.getByText("输入影响与受控重算")).toBeInTheDocument());
    expect(recomputeNode).not.toHaveBeenCalled();
    const checkboxes = screen.getAllByRole("checkbox");
    expect(checkboxes).toHaveLength(3);
    // 默认勾选直接失效的 B；补选潜在受影响的 C、D 后提交 B，但 B 未产生新可用结果，C/D 不提交。
    fireEvent.click(checkboxes[1]);
    fireEvent.click(checkboxes[2]);
    fireEvent.click(screen.getByRole("button", { name: /重算所选/ }));
    await waitFor(() => expect(recomputeNode).toHaveBeenCalledTimes(1));
    expect(recomputeNode.mock.calls.map((call) => call[0].id)).toEqual(["b"]);
    expect(message.warning).toHaveBeenCalledWith("b：重算任务已提交，新结果尚未就绪，下游节点暂不推进");
    expect(message.warning).toHaveBeenCalledWith("c：上游「b」新结果尚未就绪");
    expect(message.warning).toHaveBeenCalledWith("d：上游「b」新结果尚未就绪");
    expect(message.warning).toHaveBeenCalledWith("依赖重算结果：提交 1，跳过 2");
    expect(message.success).not.toHaveBeenCalled();
});

test("上游真实产生新可用结果后可继续推进下游，按回执统计提交/恢复/跳过", async () => {
    const a = imageNode("a", { content: "resource:a1", storageKey: "resource:a1", status: "success" });
    const b = imageNode("b", { content: "resource:b1", storageKey: "resource:b1", status: "success", composerContent: "改 A", model: "m", channelId: "ch" });
    const c = imageNode("c", { content: "resource:c1", storageKey: "resource:c1", status: "success", composerContent: "改 B", model: "m", channelId: "ch" });
    const connections: CanvasConnection[] = [{ id: "ab", fromNodeId: "a", toNodeId: "b" }, { id: "bc", fromNodeId: "b", toNodeId: "c" }];
    let stamped = [a, b, c];
    for (const node of stamped) stamped = stampNodeInputSnapshot(stamped, stamped, connections, node.id);
    const changedA = imageNode("a", { content: "resource:a2", storageKey: "resource:a2", status: "success" });
    const state: { nodes: CanvasNodeData[]; connections: CanvasConnection[]; message: ReturnType<typeof messageSpies> } = {
        nodes: [changedA, ...stamped.slice(1)],
        connections,
        message: messageSpies(),
    };
    const recomputeNode = vi.fn(async (node: CanvasNodeData) => {
        if (node.id === "b") {
            // 同步产生新可用结果的执行器：下游 C 可继续提交，回执为恢复。
            state.nodes = state.nodes.map((item) => item.id === "b" ? { ...item, metadata: { ...item.metadata, content: "resource:b2", storageKey: "resource:b2", taskId: "task-b", status: "success" } } : item);
            return [{ nodeId: "b", intent: "recompute" as const, status: "submitted" as const, taskId: "task-b" }];
        }
        return [{ nodeId: node.id, intent: "recompute" as const, status: "recovered" as const, taskId: `task-${node.id}` }];
    });
    const view = { state, tasks: { recomputeNode } } as unknown as CanvasPageModel;
    render(<CanvasDependencyImpact view={view} />);
    fireEvent.click(screen.getByRole("button", { name: /输入影响 2/ }));
    await waitFor(() => expect(screen.getByText("输入影响与受控重算")).toBeInTheDocument());
    const checkboxes = screen.getAllByRole("checkbox");
    fireEvent.click(checkboxes[1]);
    fireEvent.click(screen.getByRole("button", { name: /重算所选/ }));
    await waitFor(() => expect(recomputeNode).toHaveBeenCalledTimes(2));
    expect(recomputeNode.mock.calls.map((call) => call[0].id)).toEqual(["b", "c"]);
    expect(state.message.success).toHaveBeenCalledWith("依赖重算结果：提交 1，恢复 1");
});

test("失败上游阻断下游推进并按真实回执统计跳过与失败", async () => {
    const a = imageNode("a", { content: "resource:a1", storageKey: "resource:a1", status: "success" });
    const b = imageNode("b", { content: "resource:b1", storageKey: "resource:b1", status: "success", composerContent: "改 A", model: "m", channelId: "ch" });
    const c = imageNode("c", { content: "resource:c1", storageKey: "resource:c1", status: "success", composerContent: "改 B", model: "m", channelId: "ch" });
    const connections: CanvasConnection[] = [{ id: "ab", fromNodeId: "a", toNodeId: "b" }, { id: "bc", fromNodeId: "b", toNodeId: "c" }];
    let stamped = [a, b, c];
    for (const node of stamped) stamped = stampNodeInputSnapshot(stamped, stamped, connections, node.id);
    const changedA = imageNode("a", { content: "resource:a2", storageKey: "resource:a2", status: "success" });
    const message = messageSpies();
    const failedRecompute = vi.fn(async (node: CanvasNodeData) => [{ nodeId: node.id, intent: "recompute" as const, status: "failed" as const, reason: "模型额度不足" }]);
    const view = { state: { nodes: [changedA, ...stamped.slice(1)], connections, message }, tasks: { recomputeNode: failedRecompute } } as unknown as CanvasPageModel;
    render(<CanvasDependencyImpact view={view} />);
    fireEvent.click(screen.getByRole("button", { name: /输入影响 2/ }));
    await waitFor(() => expect(screen.getByText("输入影响与受控重算")).toBeInTheDocument());
    const checkboxes = screen.getAllByRole("checkbox");
    fireEvent.click(checkboxes[1]);
    fireEvent.click(screen.getByRole("button", { name: /重算所选/ }));
    await waitFor(() => expect(failedRecompute).toHaveBeenCalledTimes(1));
    expect(failedRecompute.mock.calls[0]?.[0]).toMatchObject({ id: "b" });
    expect(message.warning).toHaveBeenCalledWith(expect.stringContaining("上游「b」重算未产生可用结果"));
    expect(message.warning).toHaveBeenCalledWith("依赖重算结果：跳过 1，失败 1");
    expect(message.error).toHaveBeenCalledWith("b：模型额度不足");
});

test("配置等非结果节点作为上游不阻断重算；锁定节点展示阻断原因且不建单", async () => {
    const config: CanvasNodeData = {
        id: "config", type: CanvasNodeType.Config, title: "配置", position: { x: 0, y: 0 }, width: 320, height: 240,
        metadata: { generationMode: "image", composerContent: "配置提示词", model: "m", size: "1:1", count: 1, status: "success" },
    };
    const b = imageNode("b", { content: "resource:b1", storageKey: "resource:b1", status: "success", composerContent: "原提示词", model: "m", channelId: "ch" });
    const connections: CanvasConnection[] = [{ id: "config-b", fromNodeId: "config", toNodeId: "b" }];
    const stampedB = stampNodeInputSnapshot([config, b], [config, b], connections, "b")[1]!;
    const changedB: CanvasNodeData = { ...stampedB, metadata: { ...stampedB.metadata, composerContent: "新提示词" } };
    const state: { nodes: CanvasNodeData[]; connections: CanvasConnection[]; message: ReturnType<typeof messageSpies> } = {
        nodes: [config, changedB],
        connections,
        message: messageSpies(),
    };
    const recomputeNode = vi.fn(async (node: CanvasNodeData) => {
        state.nodes = state.nodes.map((item) => item.id === node.id ? { ...item, metadata: { ...item.metadata, content: "resource:b2", storageKey: "resource:b2", taskId: "task-b", status: "success" } } : item);
        return [{ nodeId: node.id, intent: "recompute" as const, status: "submitted" as const, taskId: "task-b" }];
    });
    const view = { state, tasks: { recomputeNode } } as unknown as CanvasPageModel;
    render(<CanvasDependencyImpact view={view} />);
    fireEvent.click(screen.getByRole("button", { name: /输入影响 1/ }));
    await waitFor(() => expect(screen.getByText("输入影响与受控重算")).toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: /重算所选/ }));
    await waitFor(() => expect(recomputeNode).toHaveBeenCalledTimes(1));
    expect(recomputeNode.mock.calls[0]?.[0]).toMatchObject({ id: "b" });
    expect(state.message.warning).not.toHaveBeenCalledWith(expect.stringContaining("上游「config」"));
    cleanup();

    const lockedNode = imageNode("locked", { content: "resource:l1", storageKey: "resource:l1", status: "success", composerContent: "新提示词", model: "m", channelId: "ch", locked: true });
    const lockedView = { state: { nodes: [config, { ...changedB, metadata: { ...changedB.metadata, locked: true } }], connections, message: messageSpies() }, tasks: { recomputeNode: vi.fn() } } as unknown as CanvasPageModel;
    render(<CanvasDependencyImpact view={lockedView} />);
    fireEvent.click(screen.getByRole("button", { name: /输入影响 1/ }));
    await waitFor(() => expect(screen.getByText("输入影响与受控重算")).toBeInTheDocument());
    expect(screen.getByText("节点已锁定，请先解锁")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /重算所选/ })).toBeDisabled();
    expect(lockedView.tasks.recomputeNode).not.toHaveBeenCalled();
    expect(lockedNode.id).toBe("locked");
});