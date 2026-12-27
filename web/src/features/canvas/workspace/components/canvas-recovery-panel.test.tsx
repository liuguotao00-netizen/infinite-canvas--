import { render, screen } from "@testing-library/react";
import { App } from "antd";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, test, vi } from "vitest";

const memory = vi.hoisted(() => new Map<string, string>());

vi.mock("@/shared/lib/indexed-db-storage", () => ({
    scopedIndexedDbStorage: () => ({
        getItem: async (key: string) => memory.get(key) ?? null,
        setItem: async (key: string, value: string) => {
            memory.set(key, value);
            return value;
        },
        removeItem: async (key: string) => {
            memory.delete(key);
        },
    }),
}));

import { storeUnverifiedCanvasRecovery } from "@/features/canvas/services/sync/recovery";
import { CanvasRecoveryPanel } from "./canvas-recovery-panel";
import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";

function project(): CanvasProject {
    return {
        id: "deleted-canvas",
        title: "远删画布的最新本地副本",
        revision: 2,
        createdAt: "2026-12-20T00:00:00Z",
        updatedAt: "2026-12-20T00:00:00Z",
        nodes: [{ id: "n1", type: CanvasNodeType.Text, title: "节点", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "最新" } }],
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

beforeEach(() => {
    memory.clear();
});

test("画布恢复副本面板可见，提供导出与另存为新画布入口", async () => {
    await storeUnverifiedCanvasRecovery(
        {
            getItem: async (key: string) => memory.get(key) ?? null,
            setItem: async (key: string, value: string) => {
                memory.set(key, value);
            },
            removeItem: async (key: string) => {
                memory.delete(key);
            },
        },
        "deleted-canvas",
        project(),
        2,
        "remote_deleted",
    );
    render(
        <MemoryRouter>
            <App>
                <CanvasRecoveryPanel />
            </App>
        </MemoryRouter>,
    );
    expect(await screen.findByRole("region", { name: "画布恢复副本" })).toBeInTheDocument();
    expect(screen.getByText("远删画布的最新本地副本")).toBeInTheDocument();
    expect(screen.getByText(/云端已删除，已保留最新本地内容/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /导出/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /另存为画布/ })).toBeInTheDocument();
});
