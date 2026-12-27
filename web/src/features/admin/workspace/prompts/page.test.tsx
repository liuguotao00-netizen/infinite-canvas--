import type { ReactNode } from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "antd";
import { beforeEach, describe, expect, test, vi } from "vitest";
import type { Prompt } from "@/shared/api/prompts";

const mocks = vi.hoisted(() => ({
    deletePrompt: vi.fn(),
    savePrompt: vi.fn(),
    createCategory: vi.fn(),
    deleteCategory: vi.fn(),
    deletePrompts: vi.fn(),
}));

vi.mock("@ant-design/pro-components", () => ({
    ProTable: ({
        columns,
        dataSource,
    }: {
        columns?: Array<{ key?: string; dataIndex?: string; render?: (dom: ReactNode, record: Prompt) => ReactNode }>;
        dataSource?: Prompt[];
    }) => {
        const titleCol = columns?.find((col) => col.dataIndex === "title");
        const actionsCol = columns?.find((col) => col.key === "actions");
        return (
            <div data-testid="pro-table">
                {(dataSource || []).map((row) => (
                    <div key={row.id} data-testid={`prompt-row-${row.id}`}>
                        {titleCol?.render?.(null, row)}
                        {actionsCol?.render?.(null, row)}
                    </div>
                ))}
            </div>
        );
    },
}));

vi.mock("./use-admin-prompts", () => ({
    useAdminPrompts: () => ({
        categories: [{ id: "c1", category: "portrait", name: "人像", sortOrder: 0 }],
        prompts: [
            {
                id: "p-safe",
                title: "安全外链提示词",
                category: "portrait",
                prompt: "studio portrait",
                tags: ["portrait"],
                githubUrl: "https://github.com/example/prompts",
            },
            {
                id: "p-xss",
                title: "恶意协议提示词",
                category: "portrait",
                prompt: "xss test",
                tags: [],
                githubUrl: "javascript:alert(1)",
            },
        ],
        tags: ["portrait"],
        keyword: "",
        category: "",
        tag: [],
        page: 1,
        pageSize: 10,
        total: 2,
        isLoading: false,
        searchPrompts: vi.fn(),
        changeCategory: vi.fn(),
        changeTag: vi.fn(),
        changePage: vi.fn(),
        changePageSize: vi.fn(),
        resetFilters: vi.fn(),
        refreshPrompts: vi.fn(),
        createCategory: mocks.createCategory,
        deleteCategory: mocks.deleteCategory,
        savePrompt: mocks.savePrompt,
        deletePrompt: mocks.deletePrompt,
        deletePrompts: mocks.deletePrompts,
    }),
}));

vi.mock("@/shared/hooks/use-copy-text", () => ({
    useCopyText: () => vi.fn(),
}));

vi.mock("./prompt-category-panel", () => ({
    PromptCategoryPanel: () => <div data-testid="category-panel" />,
}));

import AdminPromptsPage from "./page";

describe("AdminPromptsPage 弹窗防双击与外链安全", () => {
    beforeEach(() => {
        Object.defineProperty(window, "matchMedia", {
            writable: true,
            value: (query: string) => ({
                matches: false,
                media: query,
                onchange: null,
                addListener: () => undefined,
                removeListener: () => undefined,
                addEventListener: () => undefined,
                removeEventListener: () => undefined,
                dispatchEvent: () => false,
            }),
        });
        Object.values(mocks).forEach((fn) => fn.mockReset());
    });

    test("详情弹窗仅放行 http/https 外链并携带 rel=noopener noreferrer，拦截 javascript: 协议", async () => {
        render(
            <App>
                <AdminPromptsPage />
            </App>,
        );

        // 安全 https 链接应渲染并带 rel="noopener noreferrer"
        fireEvent.click(screen.getByText("安全外链提示词"));
        const safeLink = await screen.findByRole("link", { name: /远程源/ });
        expect(safeLink).toHaveAttribute("href", "https://github.com/example/prompts");
        expect(safeLink).toHaveAttribute("rel", "noopener noreferrer");

        fireEvent.click(screen.getByRole("button", { name: "关 闭" }));

        // 恶意 javascript: 协议不得渲染链接按钮
        fireEvent.click(screen.getByText("恶意协议提示词"));
        await screen.findByDisplayValue("xss test");
        expect(screen.queryByRole("link", { name: /远程源/ })).toBeNull();
    });

    test("删除提示词弹窗连点确认时同步锁拦截重入，仅发一次 deletePrompt", async () => {
        let resolveDelete!: () => void;
        mocks.deletePrompt.mockImplementation(
            () =>
                new Promise<void>((resolve) => {
                    resolveDelete = resolve;
                }),
        );

        render(
            <App>
                <AdminPromptsPage />
            </App>,
        );

        const deleteButtons = screen.getAllByRole("button", { name: "删除提示词" });
        fireEvent.click(deleteButtons[0]!);

        const confirmBtn = await screen.findByRole("button", { name: "删 除" });
        fireEvent.click(confirmBtn);
        fireEvent.click(confirmBtn);

        expect(mocks.deletePrompt).toHaveBeenCalledTimes(1);
        await waitFor(() => expect(confirmBtn.className).toContain("ant-btn-loading"));

        await act(async () => {
            resolveDelete();
        });
        await waitFor(() => {
            const dialog = screen.queryByRole("dialog");
            expect(dialog === null || dialog.className.includes("ant-zoom-leave")).toBe(true);
        });
    });
});
