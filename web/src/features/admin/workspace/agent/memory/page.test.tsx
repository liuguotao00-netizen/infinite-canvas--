import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App as AntdApp, ConfigProvider } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, test, vi } from "vitest";

import type { AdminAgentMemoryDocumentList } from "@/features/admin";

const mocks = vi.hoisted(() => ({ fetchDocuments: vi.fn() }));

vi.mock("@/features/admin", async () => {
    const actual = await vi.importActual<typeof import("@/features/admin")>("@/features/admin");
    return {
        ...actual,
        fetchAdminAgentMemoryDocuments: (...args: unknown[]) => mocks.fetchDocuments(...args),
    };
});

import { useUserStore } from "@/shared/stores/use-user-store";
import AdminAgentMemoryPage from "./page";

const payload: AdminAgentMemoryDocumentList = {
    documents: [
        {
            userId: "u-1", mode: "auto", revision: 3, charCount: 20, capacity: 5000,
            entries: [{ id: "e-1", section: "user", text: "用户喜欢冷色调电影感" }],
            profiles: [{ scope: "user", content: "回答先给结论", revision: 2 }],
            updatedAt: "2026-12-21T10:00:00Z", pendingCount: 0,
        },
    ],
    total: 45,
    page: 1,
    pageSize: 20,
};

function renderPage() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <ConfigProvider>
                <AntdApp>
                    <AdminAgentMemoryPage />
                </AntdApp>
            </ConfigProvider>
        </QueryClientProvider>,
    );
}

describe("AdminAgentMemoryPage", () => {
    beforeEach(() => {
        Object.defineProperty(window, "matchMedia", {
            writable: true,
            value: (query: string) => ({ matches: false, media: query, onchange: null, addListener: () => undefined, removeListener: () => undefined, addEventListener: () => undefined, removeEventListener: () => undefined, dispatchEvent: () => false }),
        });
        mocks.fetchDocuments.mockReset();
        mocks.fetchDocuments.mockResolvedValue(payload);
        useUserStore.setState({ user: { id: "admin-1" } as never, status: "authenticated", isReady: true });
    });

    test("renders read-only memory documents with server pagination params and total", async () => {
        renderPage();
        expect(await screen.findByText("u-1")).toBeTruthy();
        expect(screen.getAllByText("共 45 个用户").length).toBeGreaterThan(0);
        expect(screen.getByText("只读视图")).toBeTruthy();
        await waitFor(() => expect(mocks.fetchDocuments).toHaveBeenCalledWith(
            { userId: undefined, page: 1, pageSize: 20 },
            expect.any(AbortSignal),
        ));
        expect(screen.queryByRole("button", { name: /编辑|删除|审批|撤销/ })).toBeNull();
    });

    test("supports server pagination page switch and resets page on userId filter", async () => {
        mocks.fetchDocuments.mockImplementation(async (params: { userId?: string; page?: number; pageSize?: number }) => {
            if (params.userId === "u-target") {
                return {
                    documents: [{ ...payload.documents[0]!, userId: "u-target" }],
                    total: 1,
                    page: params.page ?? 1,
                    pageSize: params.pageSize ?? 20,
                };
            }
            if (params.page === 2) {
                return {
                    documents: [{ ...payload.documents[0]!, userId: "u-page-2" }],
                    total: 45,
                    page: 2,
                    pageSize: params.pageSize ?? 20,
                };
            }
            return payload;
        });

        renderPage();
        expect(await screen.findByText("u-1")).toBeTruthy();

        // 切换到第 2 页，发起真实服务端分页请求
        fireEvent.click(screen.getByTitle("2"));
        expect(await screen.findByText("u-page-2")).toBeTruthy();
        await waitFor(() => expect(mocks.fetchDocuments).toHaveBeenCalledWith(
            { userId: undefined, page: 2, pageSize: 20 },
            expect.any(AbortSignal),
        ));

        // 按用户 ID 筛选并回车，应重置页码回第 1 页
        const searchInput = screen.getByLabelText("按用户 ID 筛选记忆");
        fireEvent.change(searchInput, { target: { value: "u-target" } });
        fireEvent.keyDown(searchInput, { key: "Enter", code: "Enter", keyCode: 13 });

        expect(await screen.findByText("u-target")).toBeTruthy();
        await waitFor(() => expect(mocks.fetchDocuments).toHaveBeenCalledWith(
            { userId: "u-target", page: 1, pageSize: 20 },
            expect.any(AbortSignal),
        ));
    });
});
