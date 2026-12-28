import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App as AntdApp, ConfigProvider } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, test, vi } from "vitest";

import type { AgentMemoryDocument, AgentMemoryRevision } from "@/shared/api/agent-memory";

const mocks = vi.hoisted(() => ({
    fetchDocument: vi.fn(),
    fetchRevisions: vi.fn(),
    save: vi.fn(),
    updateMode: vi.fn(),
    undo: vi.fn(),
    decide: vi.fn(),
}));

vi.mock("@/shared/api/agent-memory", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/agent-memory")>("@/shared/api/agent-memory");
    return {
        ...actual,
        fetchAgentMemory: (...args: unknown[]) => mocks.fetchDocument(...args),
        fetchAgentMemoryRevisions: (...args: unknown[]) => mocks.fetchRevisions(...args),
        saveAgentMemory: (...args: unknown[]) => mocks.save(...args),
        updateAgentMemoryMode: (...args: unknown[]) => mocks.updateMode(...args),
        undoAgentMemoryRevision: (...args: unknown[]) => mocks.undo(...args),
        decideAgentMemoryRevision: (...args: unknown[]) => mocks.decide(...args),
    };
});

import { AgentMemoryPane } from "./agent-memory-pane";

const documentFixture: AgentMemoryDocument = {
    entries: [
        { id: "u1", section: "user", text: "用户喜欢冷色调电影感" },
        { id: "n1", section: "notes", text: "默认使用 16:9" },
    ],
    revision: 2,
    charCount: 20,
    capacity: 5000,
    mode: "auto",
    pendingCount: 1,
};

const revisionFixture: AgentMemoryRevision = {
    id: "rev-pending", baseRevision: 2, revision: 3, actor: "agent", status: "pending",
    summary: "用户提出偏好", changes: [{ kind: "add", id: "n2", section: "notes", after: "生成旁白使用沉稳男声" }],
    createdAt: "2026-12-21T10:00:00Z", canUndo: false,
};

function renderPane() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const view = render(
        <QueryClientProvider client={client}>
            <ConfigProvider>
                <AntdApp>
                    <AgentMemoryPane userId="u1" />
                </AntdApp>
            </ConfigProvider>
        </QueryClientProvider>,
    );
    return { ...view, client };
}

describe("AgentMemoryPane", () => {
    beforeEach(() => {
        Object.defineProperty(window, "matchMedia", {
            writable: true,
            value: (query: string) => ({ matches: false, media: query, onchange: null, addListener: () => undefined, removeListener: () => undefined, addEventListener: () => undefined, removeEventListener: () => undefined, dispatchEvent: () => false }),
        });
        Object.values(mocks).forEach((fn) => fn.mockReset());
        mocks.fetchDocument.mockResolvedValue(documentFixture);
        mocks.fetchRevisions.mockResolvedValue({ revisions: [revisionFixture] });
        mocks.save.mockResolvedValue({ ...documentFixture, revision: 3 });
        mocks.updateMode.mockResolvedValue({ ...documentFixture, mode: "review" });
        mocks.decide.mockResolvedValue({ ...documentFixture, revision: 3, pendingCount: 0 });
        mocks.undo.mockResolvedValue({ ...documentFixture, revision: 4 });
    });

    test("renders memory entries/pending review and handles mode/edit/approve", async () => {
        renderPane();
        expect(await screen.findByText("用户喜欢冷色调电影感")).toBeTruthy();
        expect(screen.getByText("默认使用 16:9")).toBeTruthy();
        expect(screen.getByText("待确认记忆修改")).toBeTruthy();
        expect(screen.getByText("生成旁白使用沉稳男声")).toBeTruthy();

        fireEvent.mouseDown(screen.getByRole("combobox", { name: "长期记忆模式" }));
        fireEvent.click(await screen.findByText("写入前确认"));
        await waitFor(() => expect(mocks.updateMode).toHaveBeenCalledWith("review"));

        fireEvent.click(screen.getByRole("button", { name: /编辑记忆/ }));
        const textarea = await screen.findByLabelText("记忆内容 1");
        fireEvent.change(textarea, { target: { value: "用户喜欢暖色调电影感" } });
        fireEvent.click(screen.getByRole("button", { name: /保\s*存/ }));
        await waitFor(() => expect(mocks.save).toHaveBeenCalledWith({
            expectedRevision: 2,
            entries: [{ id: "u1", section: "user", text: "用户喜欢暖色调电影感" }, { id: "n1", section: "notes", text: "默认使用 16:9" }],
        }));

        fireEvent.click(screen.getByRole("button", { name: /采\s*纳/ }));
        await waitFor(() => expect(mocks.decide).toHaveBeenCalledWith("rev-pending", "approve"));
    });

    test("history modal can undo an applied revision", async () => {
        mocks.fetchRevisions.mockResolvedValue({
            revisions: [
                { ...revisionFixture, id: "rev-applied", status: "applied", canUndo: true, changes: [] },
                { ...revisionFixture, id: "rev-pending", status: "pending", canUndo: false },
            ],
        });
        mocks.decide.mockResolvedValue({ ...documentFixture, pendingCount: 0 });
        renderPane();
        await screen.findByText("用户喜欢冷色调电影感");
        fireEvent.click(screen.getByRole("button", { name: /修改历史/ }));
        await screen.findByText("记忆修改历史");
        fireEvent.click(screen.getByRole("button", { name: /撤\s*销/ }));
        await waitFor(() => expect(mocks.undo).toHaveBeenCalledWith("rev-applied"));
    });

    test("does not overwrite dirty draft in edit modal when background refetch updates document", async () => {
        const { client } = renderPane();
        await screen.findByText("用户喜欢冷色调电影感");

        fireEvent.click(screen.getByRole("button", { name: /编辑记忆/ }));
        const textarea = (await screen.findByLabelText("记忆内容 1")) as HTMLTextAreaElement;
        fireEvent.change(textarea, { target: { value: "用户正在编辑中的草稿" } });
        expect(textarea.value).toBe("用户正在编辑中的草稿");

        // 模拟后台 window focus refetch 返回新对象引用与服务端新内容
        mocks.fetchDocument.mockResolvedValue({
            ...documentFixture,
            revision: 3,
            entries: [
                { id: "u1", section: "user", text: "远端并发更新后的内容" },
                { id: "n1", section: "notes", text: "默认使用 16:9" },
            ],
        });
        await client.refetchQueries();
        await waitFor(() => expect(mocks.fetchDocument).toHaveBeenCalledTimes(2));

        expect((screen.getByLabelText("记忆内容 1") as HTMLTextAreaElement).value).toBe("用户正在编辑中的草稿");
    });
});
