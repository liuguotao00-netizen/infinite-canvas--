import { beforeEach, describe, expect, it, vi } from "vitest";

const apiGet = vi.fn();
const fetchModelCatalog = vi.fn(async () => ({ channels: [] }));
const fetchPublicLogicalModels = vi.fn(async () => ({ models: [] }));
vi.mock("@/shared/api/client", () => ({ apiGet: (...args: unknown[]) => apiGet(...args) }));
vi.mock("@/shared/api/model-catalog", () => ({ fetchModelCatalog: () => fetchModelCatalog() }));
vi.mock("@/shared/api/logical-models", () => ({
    fetchPublicLogicalModels: () => fetchPublicLogicalModels(),
    stringDefaultOptions: () => ({}),
}));
vi.mock("@/shared/api/storage-config", () => ({ fetchPublicStorageConfig: vi.fn(async () => ({ mode: "server_local" })) }));

import { useConfigStore } from "./use-config-store";
import { useUserStore } from "./use-user-store";

function deferred<T>() {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>((res) => {
        resolve = res;
    });
    return { promise, resolve };
}

function settings(authEnabled: boolean) {
    return {
        modelChannel: {
            channels: [],
            systemPrompt: "",
            systemPrompts: { image: "", video: "", text: "", workflow: "", workflowAgent: "" },
        },
        auth: { allowRegister: authEnabled, sms: { enabled: false }, legal: { termsUrl: "", privacyUrl: "" } },
        site: { homeBanners: [] },
    };
}

describe("useConfigStore.loadPublicSettings 竞态", () => {
    beforeEach(() => {
        apiGet.mockReset();
        fetchModelCatalog.mockClear();
        fetchPublicLogicalModels.mockClear();
        useUserStore.setState({ user: null });
        useConfigStore.setState({ publicSettings: null, isPublicSettingsLoading: false });
    });

    it("未登录时跳过需鉴权的 /api/v1/model-catalog 与前台逻辑模型接口，杜绝首页 401", async () => {
        apiGet.mockResolvedValueOnce({
            ...settings(true),
            features: { frontendModelsEnabled: true },
            site: { homeBanners: [{ imageUrl: "/banners/88.webp", alt: "Banner 1", enabled: true }] },
        });
        await useConfigStore.getState().loadPublicSettings();
        expect(fetchModelCatalog).not.toHaveBeenCalled();
        expect(fetchPublicLogicalModels).not.toHaveBeenCalled();
        expect(useConfigStore.getState().publicSettings?.site.homeBanners).toHaveLength(1);
    });

    it("已登录且开启 frontendModelsEnabled 时正常拉取前台逻辑模型", async () => {
        useUserStore.setState({ user: { id: "u-1" } as never });
        apiGet.mockResolvedValueOnce({
            ...settings(true),
            features: { frontendModelsEnabled: true },
        });
        await useConfigStore.getState().loadPublicSettings();
        expect(fetchModelCatalog).toHaveBeenCalledTimes(1);
        expect(fetchPublicLogicalModels).toHaveBeenCalledTimes(1);
    });

    it("旧请求延迟返回不覆盖较新的公开配置，失败也不覆盖已成功配置", async () => {
        const first = deferred<unknown>();
        const second = deferred<unknown>();
        apiGet.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);

        const firstLoad = useConfigStore.getState().loadPublicSettings();
        const secondLoad = useConfigStore.getState().loadPublicSettings();

        second.resolve(settings(false));
        await secondLoad;
        expect(useConfigStore.getState().publicSettings?.auth.allowRegister).toBe(false);

        first.resolve(settings(true));
        await firstLoad;
        expect(useConfigStore.getState().publicSettings?.auth.allowRegister).toBe(false);

        apiGet.mockRejectedValueOnce(new Error("network down"));
        await useConfigStore.getState().loadPublicSettings();
        expect(useConfigStore.getState().publicSettings?.auth.allowRegister).toBe(false);
        expect(useConfigStore.getState().isPublicSettingsLoading).toBe(false);
    });
});
