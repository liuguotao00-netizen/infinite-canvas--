import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, test } from "vitest";

import { useCanvasStore } from "@/features/canvas";
import type { CanvasNodeData, CanvasProject } from "@/shared/types/canvas";
import { useCanvasDocumentStore } from "./use-canvas-document-store";

function project(id: string): CanvasProject {
    return {
        id,
        title: `画布 ${id}`,
        revision: 2,
        createdAt: "2026-12-20T00:00:00Z",
        updatedAt: "2026-12-20T00:00:00Z",
        nodes: [],
        connections: [],
        chatSessions: [],
        activeChatId: null,
        agentConfig: null,
        autoTitlePending: false,
        backgroundMode: "lines",
        showImageInfo: false,
        viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 280 },
        agentPanel: { open: false, width: 390 },
    };
}

function node(id: string, title: string): CanvasNodeData {
    return {
        id,
        type: "image" as CanvasNodeData["type"],
        title,
        position: { x: 0, y: 0 },
        width: 420,
        height: 236,
        metadata: { status: "loading", prompt: title },
    };
}

describe("useCanvasDocumentStore", () => {
    beforeEach(() => {
        useCanvasStore.setState({
            projects: [project("p1")],
            hydrated: true,
            saveStatusById: {},
            saveDetailById: {},
        });
    });

    test("以 Store 为唯一事实来源：本地写入立即落 Store，外部更新直接驱动页面状态", () => {
        const { result, rerender } = renderHook(() => useCanvasDocumentStore("p1"));
        const first = node("n1", "本地节点");
        act(() => {
            result.current.setNodes([first]);
        });
        expect(useCanvasStore.getState().projects[0]?.nodes).toEqual([first]);
        expect(result.current.nodes).toEqual([first]);

        const remoteNode = node("remote-1", "远端 Agent 节点");
        act(() => {
            useCanvasStore.getState().updateProject("p1", { nodes: [remoteNode] });
        });
        rerender();
        expect(result.current.nodes).toEqual([remoteNode]);
        expect(result.current.nodesRef.current).toEqual([remoteNode]);
    });
});
