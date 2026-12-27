import { render, screen, waitFor } from "@testing-library/react";
import { App as AntdApp, ConfigProvider } from "antd";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { usePluginStore } from "@/shared/stores/use-plugin-store";

const mocks = vi.hoisted(() => ({
    fetchUserPlugins: vi.fn(),
    setUserPluginEnabled: vi.fn(),
    getRegisteredPlugin: vi.fn(),
}));

vi.mock("@/shared/api/user-plugins", () => ({
    fetchUserPlugins: (...args: unknown[]) => mocks.fetchUserPlugins(...args),
    setUserPluginEnabled: (...args: unknown[]) => mocks.setUserPluginEnabled(...args),
}));

vi.mock("@/features/plugins", () => ({
    getRegisteredPlugin: (...args: unknown[]) => mocks.getRegisteredPlugin(...args),
}));

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: Record<string, unknown>) => unknown) => selector({ user: { id: "u-1" } }),
}));

import UserPluginsPage from "./page";

describe("UserPluginsPage Zustand v5 selector 稳定性", () => {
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
        usePluginStore.setState({
            hydrated: true,
            installations: [],
            runtimeStatuses: {},
            pluginStates: {},
        });
    });

    test("插件尚未安装记录时读取配置字段不会因返回新空对象触发无限重渲染", async () => {
        const pluginManifest = {
            id: "eagle-asset-connector",
            name: "Eagle 素材库",
            version: "0.4.0",
            apiVersion: "1",
            description: "测试插件",
            configuration: {
                fields: [
                    { name: "baseUrl", type: "url" as const, label: "Eagle Base URL", default: "http://127.0.0.1:41595" },
                    { name: "autoUploadGenerated", type: "boolean" as const, label: "自动上传", default: false },
                ],
            },
        };
        mocks.fetchUserPlugins.mockResolvedValue({
            plugins: [{ manifest: pluginManifest, status: "enabled", management: { kind: "application" } }],
            states: {
                "eagle-asset-connector": { effectiveEnabled: true, canToggle: true },
            },
        });
        // 首次同步时 getRegisteredPlugin 先返回 undefined，模拟 installations 中缺少该插件条目，
        // 随后卡片渲染时存在配置字段，从而命中 ?.config ?? EMPTY_PLUGIN_CONFIG 分支。
        mocks.getRegisteredPlugin
            .mockReturnValueOnce(undefined)
            .mockReturnValue({ manifest: pluginManifest });

        render(
            <ConfigProvider>
                <AntdApp>
                    <UserPluginsPage />
                </AntdApp>
            </ConfigProvider>,
        );

        await waitFor(() => expect(screen.getByText("Eagle Base URL")).toBeTruthy());
        expect((screen.getByDisplayValue("http://127.0.0.1:41595") as HTMLInputElement).value).toBe("http://127.0.0.1:41595");
    });
});
