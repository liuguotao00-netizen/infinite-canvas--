import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App as AntdApp } from "antd";
import { describe, expect, it, vi } from "vitest";

import type { AgentCanvasMemorySettings } from "@/shared/api/agent-memory";

const fetchMock = vi.fn();
const updateMock = vi.fn();

vi.mock("@/shared/api/agent-memory", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/agent-memory")>("@/shared/api/agent-memory");
    return {
        ...actual,
        fetchCanvasMemorySettings: (...args: unknown[]) => fetchMock(...args),
        updateCanvasMemorySettings: (...args: unknown[]) => updateMock(...args),
    };
});

import { AgentCanvasMemoryGovernance } from "./agent-canvas-memory-governance";

function renderGovernance() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <AntdApp>
                <AgentCanvasMemoryGovernance userId="u1" canvasId="p1" active />
            </AntdApp>
        </QueryClientProvider>,
    );
}

describe("AgentCanvasMemoryGovernance", () => {
    it("加载并切换画布记忆治理开关", async () => {
        const initial: AgentCanvasMemorySettings = {
            canvasId: "p1",
            candidateCardsEnabled: true,
            canvasProfileEnabled: true,
            crossCanvasRecallEnabled: true,
            revision: 1,
        };
        fetchMock.mockResolvedValueOnce(initial);
        updateMock.mockResolvedValueOnce({ ...initial, crossCanvasRecallEnabled: false, revision: 2 });

        renderGovernance();
        const toggle = await screen.findByRole("switch", { name: "跨画布历史工作回忆" });
        await waitFor(() => expect(toggle).toHaveAttribute("aria-checked", "true"));

        fireEvent.click(toggle);
        await waitFor(() => {
            expect(updateMock).toHaveBeenCalledWith({
                canvasId: "p1",
                crossCanvasRecallEnabled: false,
            });
        });
        await waitFor(() => expect(toggle).toHaveAttribute("aria-checked", "false"));
    });
});
