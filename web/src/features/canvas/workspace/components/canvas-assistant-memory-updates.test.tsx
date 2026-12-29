import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App as AntdApp, ConfigProvider } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({ undo: vi.fn(), decide: vi.fn() }));

vi.mock("@/shared/api/agent-memory", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/agent-memory")>("@/shared/api/agent-memory");
    return {
        ...actual,
        undoAgentMemoryRevision: (...args: unknown[]) => mocks.undo(...args),
        decideAgentMemoryRevision: (...args: unknown[]) => mocks.decide(...args),
    };
});

import type { CanvasAgentMemoryUpdate } from "@/shared/types/canvas";
import { CanvasMemoryUpdatesPart } from "../agent/ui/assistant-ui-data-parts";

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
        mocks.decide.mockReset();
        mocks.decide.mockResolvedValue({ revision: 3 });
    });

    test("renders applied/pending cards, supports inline approve/reject and hides undo after undo", async () => {
        renderUpdates();
        expect(screen.getByText("长期记忆已更新")).toBeTruthy();
        expect(screen.getByText("等待你确认记忆修改")).toBeTruthy();
        expect(screen.getByText("生成旁白时使用沉稳男声")).toBeTruthy();
        const buttons = screen.getAllByRole("button", { name: /撤销/ });
        expect(buttons).toHaveLength(1);

        fireEvent.click(buttons[0]!);
        await waitFor(() => expect(mocks.undo).toHaveBeenCalledWith("rev-1"));
        await waitFor(() => expect(screen.queryByRole("button", { name: /撤销/ })).toBeNull());

        fireEvent.click(screen.getByRole("button", { name: /采纳/ }));
        await waitFor(() => expect(mocks.decide).toHaveBeenCalledWith("rev-2", "approve"));
        await waitFor(() => expect(screen.getByText("已采纳并同步长期记忆")).toBeTruthy());
        expect(screen.queryByRole("button", { name: /采纳/ })).toBeNull();
    });
});
