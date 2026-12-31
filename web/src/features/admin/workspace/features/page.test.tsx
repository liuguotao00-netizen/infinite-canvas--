import { App } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

const fetchAdminFeatureAvailability = vi.fn();
const saveAdminFeatureAvailability = vi.fn();
const loadPublicSettings = vi.fn(async () => undefined);

vi.mock("@/features/admin", () => ({
    fetchAdminFeatureAvailability: (...args: unknown[]) => fetchAdminFeatureAvailability(...args),
    saveAdminFeatureAvailability: (...args: unknown[]) => saveAdminFeatureAvailability(...args),
}));
vi.mock("@/shared/stores/use-config-store", () => ({
    useConfigStore: {
        getState: () => ({ loadPublicSettings }),
    },
}));
vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: { user: { id: string } }) => unknown) => selector({ user: { id: "admin-1" } }),
}));

import AdminFeaturesPage from "./page";

const openFeatures = {
    creditsEnabled: true,
    frontendModelsEnabled: true,
    pluginCenterEnabled: true,
    systemPluginsVisibleToUsers: true,
    localBridgeEnabled: false,
};

const message = { success: vi.fn(), error: vi.fn(), warning: vi.fn() };
const modal = { confirm: vi.fn() };

function renderPage() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <MemoryRouter>
                <AdminFeaturesPage />
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

describe("AdminFeaturesPage 关闭确认、保存回滚与查询失败提示", () => {
    beforeEach(() => {
        fetchAdminFeatureAvailability.mockReset();
        saveAdminFeatureAvailability.mockReset();
        loadPublicSettings.mockClear();
        message.success.mockReset();
        message.error.mockReset();
        modal.confirm.mockReset().mockImplementation((config: { onOk?: () => void }) => {
            config.onOk?.();
        });
        vi.spyOn(App, "useApp").mockReturnValue({ message, modal, notification: {} } as never);
    });

    it("关闭算力计费需要确认，确认后保存并在失败时恢复修改前状态", async () => {
        fetchAdminFeatureAvailability.mockResolvedValue({ features: openFeatures });
        saveAdminFeatureAvailability.mockRejectedValueOnce(new Error("保存冲突，请刷新"));
        renderPage();
        await waitFor(() => expect(screen.getByRole("switch", { name: /算力计费/ })).toBeTruthy());

        const creditsSwitch = screen.getByRole("switch", { name: /算力计费/ });
        await act(async () => {
            fireEvent.click(creditsSwitch);
        });
        expect(modal.confirm).toHaveBeenCalledTimes(1);
        await waitFor(() => expect(saveAdminFeatureAvailability).toHaveBeenCalledTimes(1));
        expect(saveAdminFeatureAvailability.mock.calls[0][0]).toMatchObject({ creditsEnabled: false });
        await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("保存冲突，请刷新"));
        expect(screen.getByRole("alert").textContent).toContain("已恢复修改前状态");
        expect(message.error).toHaveBeenCalledWith("保存冲突，请刷新");
    });

    it("查询失败展示错误提示与重试入口，重试成功后恢复控制台", async () => {
        fetchAdminFeatureAvailability
            .mockRejectedValueOnce(new Error("数据库不可用"))
            .mockResolvedValueOnce({ features: openFeatures });
        renderPage();
        await waitFor(() => expect(screen.getByText("无法读取功能开放配置")).toBeTruthy());
        expect(screen.getByText("数据库不可用")).toBeTruthy();
        await act(async () => {
            fireEvent.click(screen.getByRole("button", { name: /重新读取/ }));
        });
        await waitFor(() => expect(screen.getByText("模型与计费")).toBeTruthy());
        expect(fetchAdminFeatureAvailability).toHaveBeenCalledTimes(2);
    });

    it("切换本地连接 (mfn-bridge) 立即保存并同步刷新前台公开配置", async () => {
        fetchAdminFeatureAvailability.mockResolvedValue({ features: openFeatures });
        saveAdminFeatureAvailability.mockResolvedValueOnce({
            features: { ...openFeatures, localBridgeEnabled: true },
        });
        renderPage();
        const bridgeSwitch = await screen.findByRole("switch", { name: /本地连接 \(mfn-bridge\)/ });
        expect(bridgeSwitch.getAttribute("aria-checked")).toBe("false");

        await act(async () => {
            fireEvent.click(bridgeSwitch);
        });

        await waitFor(() => expect(saveAdminFeatureAvailability).toHaveBeenCalledTimes(1));
        expect(saveAdminFeatureAvailability.mock.calls[0][0]).toMatchObject({ localBridgeEnabled: true });
        expect(loadPublicSettings).toHaveBeenCalledTimes(1);
        expect(message.success).toHaveBeenCalledWith("本地连接 (mfn-bridge)已开启，前台立即生效");
    });
});
