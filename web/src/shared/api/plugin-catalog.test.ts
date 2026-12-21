import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("./client", async () => {
    const actual = await vi.importActual<typeof import("./client")>("./client");
    return {
        ...actual,
        apiGet: vi.fn(),
    };
});

import { apiGet } from "./client";
import {
    clearPluginProviderCatalogCache,
    enabledPluginCatalogProviders,
    fetchPluginProviderCatalog,
    pluginCatalogUnavailableReason,
    type PluginProviderCatalogItem,
} from "./plugin-catalog";

const mockedApiGet = vi.mocked(apiGet);

const enabledItem: PluginProviderCatalogItem = {
    id: "demo-chat",
    name: "Demo Chat",
    categories: ["text"],
    enabled: true,
};

const disabledItem: PluginProviderCatalogItem = {
    id: "demo-image",
    name: "Demo Image",
    categories: ["image"],
    enabled: false,
    unavailableReason: "插件未启用",
};

describe("通用插件协议目录", () => {
    beforeEach(() => {
        mockedApiGet.mockReset();
        clearPluginProviderCatalogCache();
    });

    it("按 scope/capability 请求 /api/plugins/catalog 并透传 AbortSignal", async () => {
        mockedApiGet.mockResolvedValue({ providers: [enabledItem] });
        const signal = new AbortController().signal;
        await expect(fetchPluginProviderCatalog("admin.system-channel", "image", signal)).resolves.toEqual([enabledItem]);
        expect(mockedApiGet).toHaveBeenCalledWith(
            "/api/plugins/catalog",
            { scope: "admin.system-channel", capability: "image" },
            signal,
        );
    });

    it("成功结果按 scope+capability 缓存，失败不缓存", async () => {
        mockedApiGet.mockResolvedValueOnce({ providers: [enabledItem] });
        await fetchPluginProviderCatalog("user.custom-channel");
        await fetchPluginProviderCatalog("user.custom-channel");
        expect(mockedApiGet).toHaveBeenCalledTimes(1);

        clearPluginProviderCatalogCache();
        mockedApiGet.mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce({ providers: [enabledItem] });
        await expect(fetchPluginProviderCatalog("user.custom-channel")).rejects.toThrow("offline");
        await expect(fetchPluginProviderCatalog("user.custom-channel")).resolves.toEqual([enabledItem]);
        expect(mockedApiGet).toHaveBeenCalledTimes(3);
    });

    it("已取消的请求不写入缓存，后续查询可重新拉取", async () => {
        mockedApiGet.mockImplementation((_path: string, _params?: unknown, signal?: AbortSignal) => {
            if (signal?.aborted) return Promise.reject(new DOMException("aborted", "AbortError"));
            return Promise.resolve({ providers: [enabledItem] });
        });

        const aborted = new AbortController();
        aborted.abort();
        await expect(fetchPluginProviderCatalog("admin.system-channel", undefined, aborted.signal)).rejects.toMatchObject({
            name: "AbortError",
        });
        expect(mockedApiGet).not.toHaveBeenCalled();

        await expect(fetchPluginProviderCatalog("admin.system-channel")).resolves.toEqual([enabledItem]);
        expect(mockedApiGet).toHaveBeenCalledTimes(1);
    });

    it("启用过滤保留可用项，不可用项给出显示原因", () => {
        const items = [enabledItem, disabledItem, { ...enabledItem, id: "broken", unavailableReason: "清单无效" }];
        expect(enabledPluginCatalogProviders(items).map((item) => item.id)).toEqual(["demo-chat"]);
        expect(pluginCatalogUnavailableReason(enabledItem)).toBeUndefined();
        expect(pluginCatalogUnavailableReason(disabledItem)).toBe("插件未启用");
        expect(pluginCatalogUnavailableReason({ ...enabledItem, enabled: false })).toBe("插件未启用");
        expect(pluginCatalogUnavailableReason({ ...enabledItem, unavailableReason: "清单无效" })).toBe("清单无效");
    });
});
