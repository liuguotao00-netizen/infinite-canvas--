import { beforeEach, describe, expect, it, vi } from "vitest";

const apiGet = vi.fn();
vi.mock("@/shared/api/client", () => ({ apiGet: (...args: unknown[]) => apiGet(...args) }));
vi.mock("@/shared/api/model-catalog", () => ({ fetchModelCatalog: vi.fn(async () => ({ channels: [] })) }));
vi.mock("@/shared/api/logical-models", () => ({
    fetchPublicLogicalModels: vi.fn(async () => ({ models: [] })),
    stringDefaultOptions: () => ({}),
}));
vi.mock("@/shared/api/storage-config", () => ({ fetchPublicStorageConfig: vi.fn(async () => ({ mode: "server_local" })) }));

import { useConfigStore } from "./use-config-store";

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
        useConfigStore.setState({ publicSettings: null, isPublicSettingsLoading: false });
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
