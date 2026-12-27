import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App as AntdApp, ConfigProvider } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({ undo: vi.fn() }));

vi.mock("@/shared/api/agent-memory", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/agent-memory")>("@/shared/api/agent-memory");
    return {
        ...actual,
        undoAgentMemoryRevision: (...args: unknown[]) => mocks.undo(...args),
    };
});

import type { CanvasAgentMemoryUpdate } from "@/shared/types/canvas";
import { CanvasMemoryUpdatesPart } from "../agent/assistant-ui-data-parts";

const updates: CanvasAgentMemoryUpdate[] = [
    {
        revisionId: "rev-1", status: "applied", summary: "用户提出偏好",
        changes: [{ kind: "add", id: "n1", section: "notes", after: "生成旁白时使用沉稳男声" }],
    },
    { revisionId: "rev-2", status: "pending_review", summary: "等待确认" },
];

function renderUpdates() {
    const client = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <ConfigProvider>
                <AntdApp>
                    <CanvasMemoryUpdatesPart data={{ updates }} />
                </AntdApp>
            </ConfigProvider>
        </QueryClientProvider>,
    );
}

describe("AssistantMemoryUpdates", () => {
    beforeEach(() => {
        Object.defineProperty(window, "matchMedia", {
            writable: true,
            value: (query: string) => ({ matches: false, media: query, onchange: null, addListener: () => undefined, removeListener: () => undefined, addEventListener: () => undefined, removeEventListener: () => undefined, dispatchEvent: () => false }),
        });
        mocks.undo.mockReset();
        mocks.undo.mockResolvedValue({ revision: 2 });
    });

    test("renders applied/pending cards and hides undo after a successful undo", async () => {
        renderUpdates();
        expect(screen.getByText("长期记忆已更新")).toBeTruthy();
        expect(screen.getByText("等待你确认记忆修改")).toBeTruthy();
        expect(screen.getByText("生成旁白时使用沉稳男声")).toBeTruthy();
        expect(screen.getByText(/请到账户中心「Agent 记忆」采纳或拒绝/)).toBeTruthy();
        const buttons = screen.getAllByRole("button", { name: /撤销/ });
        expect(buttons).toHaveLength(1);

        fireEvent.click(buttons[0]!);
        await waitFor(() => expect(mocks.undo).toHaveBeenCalledWith("rev-1"));
        await waitFor(() => expect(screen.queryByRole("button", { name: /撤销/ })).toBeNull());
    });
});
