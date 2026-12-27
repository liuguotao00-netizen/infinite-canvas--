import { App } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const fetchAdminRuntimePolicy = vi.fn();
const saveAdminRuntimePolicy = vi.fn();
const resetAdminRuntimePolicy = vi.fn();

vi.mock("@/features/admin", () => ({
    fetchAdminRuntimePolicy: (...args: unknown[]) => fetchAdminRuntimePolicy(...args),
    saveAdminRuntimePolicy: (...args: unknown[]) => saveAdminRuntimePolicy(...args),
    resetAdminRuntimePolicy: (...args: unknown[]) => resetAdminRuntimePolicy(...args),
}));
vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: { user: { id: string } }) => unknown) => selector({ user: { id: "admin-1" } }),
}));

import AdminRuntimePolicyPage from "./page";

const message = { success: vi.fn(), error: vi.fn(), warning: vi.fn() };

function renderPage() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <AdminRuntimePolicyPage />
        </QueryClientProvider>,
    );
}

describe("AdminRuntimePolicyPage 越界修正反馈", () => {
    beforeEach(() => {
        fetchAdminRuntimePolicy.mockReset();
        saveAdminRuntimePolicy.mockReset();
        resetAdminRuntimePolicy.mockReset();
        message.success.mockReset();
        message.error.mockReset();
        message.warning.mockReset();
        vi.spyOn(App, "useApp").mockReturnValue({ message, modal: {}, notification: {} } as never);
    });

    it("服务端按边界收敛保存值时展示越界修正提示并回填修正后值", async () => {
        fetchAdminRuntimePolicy.mockResolvedValue({
            resource: { resourceUploadMB: 50 },
            storage: { transferTimeoutSeconds: 120 },
        });
        saveAdminRuntimePolicy.mockImplementation(async (body: Record<string, unknown>) => ({
            ...body,
            resource: { ...(body.resource as Record<string, unknown>), resourceUploadMB: 999 },
        }));
        renderPage();
        await waitFor(() => expect(screen.getByRole("button", { name: /保存/ })).toBeTruthy());
        await act(async () => {
            fireEvent.click(screen.getByRole("button", { name: /保存/ }));
        });
        await waitFor(() => expect(saveAdminRuntimePolicy).toHaveBeenCalledTimes(1));
        await waitFor(() =>
            expect(message.warning).toHaveBeenCalledWith("部分参数超出允许范围或缺失，已按服务端边界自动修正并保存"),
        );
        expect(message.success).not.toHaveBeenCalled();
        await waitFor(() => {
            const input = screen.getByRole("spinbutton", { name: /普通资源单文件/ }) as HTMLInputElement;
            expect(input.value).toBe("999");
        });
    });

    it("读取失败展示明确错误提示", async () => {
        fetchAdminRuntimePolicy.mockRejectedValue(new Error("运行时策略读取失败"));
        renderPage();
        await waitFor(() => expect(message.error).toHaveBeenCalledWith("运行时策略读取失败"));
    });

    it("展示并支持保存全局 Agent 历史容量（agentHistoryGlobalMB）", async () => {
        fetchAdminRuntimePolicy.mockResolvedValue({
            resource: { resourceUploadMB: 50, agentHistoryMB: 256, agentHistoryGlobalMB: 4096 },
            storage: { transferTimeoutSeconds: 120 },
        });
        saveAdminRuntimePolicy.mockImplementation(async (body: Record<string, unknown>) => body);

        renderPage();
        const globalInput = (await screen.findByRole("spinbutton", { name: /全局 Agent 历史容量/ })) as HTMLInputElement;
        await waitFor(() => expect(globalInput.value).toBe("4096"));

        fireEvent.change(globalInput, { target: { value: "16384" } });
        await act(async () => {
            fireEvent.click(screen.getByRole("button", { name: /保存/ }));
        });

        await waitFor(() => expect(saveAdminRuntimePolicy).toHaveBeenCalledTimes(1));
        const submitted = saveAdminRuntimePolicy.mock.calls[0]?.[0] as { resource?: { agentHistoryGlobalMB?: number } };
        expect(submitted.resource?.agentHistoryGlobalMB).toBe(16384);
    });
});
