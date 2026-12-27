import { App } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { ApiError } from "@/shared/api/client";
import type { AdminModelChannel } from "@/features/admin";

const mocks = vi.hoisted(() => ({
    listAdminChannels: vi.fn(),
    createAdminChannel: vi.fn(),
    updateAdminChannel: vi.fn(),
    deleteAdminChannel: vi.fn(),
    duplicateAdminChannel: vi.fn(),
    exportAdminChannels: vi.fn(),
    importAdminChannels: vi.fn(),
    listAdminComfyBridges: vi.fn(),
    registerAdminComfyBridge: vi.fn(),
    deleteAdminComfyBridge: vi.fn(),
    listAdminAllChannelModels: vi.fn(),
    messageSuccess: vi.fn(),
    messageWarning: vi.fn(),
    messageError: vi.fn(),
    messageInfo: vi.fn(),
    modalWarning: vi.fn(),
}));

vi.mock("@/features/admin", async () => {
    const actual = await vi.importActual<typeof import("@/features/admin")>("@/features/admin");
    return {
        ...actual,
        listAdminChannels: (...args: unknown[]) => mocks.listAdminChannels(...args),
        createAdminChannel: (...args: unknown[]) => mocks.createAdminChannel(...args),
        updateAdminChannel: (...args: unknown[]) => mocks.updateAdminChannel(...args),
        deleteAdminChannel: (...args: unknown[]) => mocks.deleteAdminChannel(...args),
        duplicateAdminChannel: (...args: unknown[]) => mocks.duplicateAdminChannel(...args),
        exportAdminChannels: (...args: unknown[]) => mocks.exportAdminChannels(...args),
        importAdminChannels: (...args: unknown[]) => mocks.importAdminChannels(...args),
        listAdminComfyBridges: (...args: unknown[]) => mocks.listAdminComfyBridges(...args),
        registerAdminComfyBridge: (...args: unknown[]) => mocks.registerAdminComfyBridge(...args),
        deleteAdminComfyBridge: (...args: unknown[]) => mocks.deleteAdminComfyBridge(...args),
    };
});

vi.mock("@/features/admin/services/channel-models", async () => {
    const actual = await vi.importActual<typeof import("@/features/admin/services/channel-models")>(
        "@/features/admin/services/channel-models",
    );
    return {
        ...actual,
        listAdminAllChannelModels: (...args: unknown[]) => mocks.listAdminAllChannelModels(...args),
    };
});

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: { user: { id: string } }) => unknown) => selector({ user: { id: "admin-1" } }),
}));

vi.mock("@/shared/stores/use-config-store", () => ({
    useConfigStore: {
        getState: () => ({ loadPublicSettings: vi.fn().mockResolvedValue(undefined) }),
    },
}));

import { extractChannelDeleteConflict, useChannelSettings } from "./use-channel-settings";

const sampleChannel: AdminModelChannel = {
    id: "ch-1",
    name: "主渠道",
    apiFormat: "openai",
    baseUrl: "https://api.example.com",
    apiKey: "",
    hasApiKey: true,
    hasUploadApiKey: true,
    models: [],
    timeout: 600,
    enabled: true,
    remark: "",
    updatedAt: "2026-12-25T00:00:00Z",
};

function renderHookHarness() {
    let current!: ReturnType<typeof useChannelSettings>;
    function Probe() {
        current = useChannelSettings();
        return null;
    }
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
        <QueryClientProvider client={client}>
            <App>
                <Probe />
            </App>
        </QueryClientProvider>,
    );
    return () => current;
}

describe("useChannelSettings 渠道抽屉与 409/warnings/ComfyBridge 契约", () => {
    beforeEach(() => {
        mocks.listAdminChannels.mockReset().mockResolvedValue({ channels: [sampleChannel] });
        mocks.createAdminChannel.mockReset();
        mocks.updateAdminChannel.mockReset();
        mocks.deleteAdminChannel.mockReset();
        mocks.importAdminChannels.mockReset();
        mocks.listAdminComfyBridges.mockReset().mockResolvedValue([]);
        mocks.registerAdminComfyBridge.mockReset();
        mocks.deleteAdminComfyBridge.mockReset();
        mocks.listAdminAllChannelModels.mockReset().mockResolvedValue({ models: [] });
        mocks.messageSuccess.mockReset();
        mocks.messageWarning.mockReset();
        mocks.messageError.mockReset();
        mocks.messageInfo.mockReset();
        mocks.modalWarning.mockReset();
        vi.spyOn(App, "useApp").mockReturnValue({
            message: {
                success: mocks.messageSuccess,
                warning: mocks.messageWarning,
                error: mocks.messageError,
                info: mocks.messageInfo,
            },
            modal: { warning: mocks.modalWarning },
            notification: {},
        } as never);
    });

    test("支持免密钥新建渠道并透传 uploadApiKey；编辑时支持 clearUploadApiKey", async () => {
        mocks.createAdminChannel.mockResolvedValue({ ...sampleChannel, id: "ch-new", name: "免密钥渠道", hasApiKey: false });
        mocks.updateAdminChannel.mockResolvedValue({ ...sampleChannel, hasUploadApiKey: false });
        const state = renderHookHarness();
        await waitFor(() => expect(state().channels).toHaveLength(1));

        act(() => {
            state().openChannelDrawer(null);
            state().channelForm.setFieldsValue({
                name: "免密钥渠道",
                apiFormat: "openai",
                baseUrl: "http://127.0.0.1:8188",
                apiKey: "",
                uploadApiKey: "upload-secret-1",
                timeout: 600,
                enabled: true,
            });
        });

        await act(async () => {
            await state().saveChannel();
        });

        expect(mocks.createAdminChannel).toHaveBeenCalledWith(
            expect.objectContaining({
                name: "免密钥渠道",
                baseUrl: "http://127.0.0.1:8188",
                uploadApiKey: "upload-secret-1",
            }),
        );
        expect(mocks.createAdminChannel.mock.calls[0]?.[0]).not.toHaveProperty("apiKey");

        // 编辑时勾选 clearUploadApiKey
        act(() => {
            state().openChannelDrawer(0);
            state().channelForm.setFieldsValue({ clearUploadApiKey: true });
        });
        await act(async () => {
            await state().saveChannel();
        });
        expect(mocks.updateAdminChannel).toHaveBeenCalledWith(
            "ch-1",
            expect.objectContaining({
                expectedUpdatedAt: "2026-12-25T00:00:00Z",
                clearUploadApiKey: true,
            }),
        );
    });

    test("删除渠道遇 409 Conflict 时友好弹窗展示阻塞逻辑模型清单", async () => {
        const conflictErr = new ApiError(
            "该渠道下存在被活跃前台逻辑模型引用的模型，无法删除：文生图旗舰 (img-pro)",
            409,
            "conflict",
            { blockingLogicalModels: [{ id: "lm-1", code: "img-pro", name: "文生图旗舰" }] },
        );
        mocks.deleteAdminChannel.mockRejectedValue(conflictErr);

        const parsed = extractChannelDeleteConflict(conflictErr);
        expect(parsed.isConflict).toBe(true);
        expect(parsed.blockingLogicalModels).toEqual([{ id: "lm-1", code: "img-pro", name: "文生图旗舰" }]);

        const state = renderHookHarness();
        await waitFor(() => expect(state().channels).toHaveLength(1));

        await act(async () => {
            await state()
                .deleteChannel("ch-1")
                .catch(() => undefined);
        });

        expect(mocks.modalWarning).toHaveBeenCalledWith(
            expect.objectContaining({
                title: "无法删除该渠道（存在引用中的前台模型）",
            }),
        );
    });

    test("导入结果包含 warnings 时展示警告汇总并写入 lastImportResult", async () => {
        mocks.importAdminChannels.mockResolvedValue({
            createdChannels: ["新渠道"],
            updatedChannels: [],
            savedModels: 2,
            warnings: ["渠道「新渠道」不含密钥，已默认停用"],
            errors: [],
        });

        const state = renderHookHarness();
        await waitFor(() => expect(state().channels).toHaveLength(1));

        await act(async () => {
            await state().importChannels(JSON.stringify({ format: "mfncanvas.system-channels", version: 1, channels: [] }));
        });

        expect(state().lastImportResult?.warnings).toEqual(["渠道「新渠道」不含密钥，已默认停用"]);
        expect(mocks.messageWarning).toHaveBeenCalledWith(expect.stringContaining("1 条警告"));
    });

    test("注册 Comfy Bridge 后自动绑定 bridgeId 并保存一次性 Token", async () => {
        mocks.registerAdminComfyBridge.mockResolvedValue({
            bridge: { id: "bridge-99", name: "GPU-01", online: false, enabled: true },
            token: "one-time-bridge-token",
        });

        const state = renderHookHarness();
        await waitFor(() => expect(state().channels).toHaveLength(1));

        act(() => {
            state().openChannelDrawer(null);
        });

        await act(async () => {
            await state().registerComfyBridge("GPU-01");
        });

        expect(state().channelForm.getFieldValue("bridgeId")).toBe("bridge-99");
        expect(state().lastRegisteredBridge?.token).toBe("one-time-bridge-token");
    });

    test("[H-D3] 乐观锁读取抽屉打开时的表单快照，不被后台列表刷新击穿", async () => {
        const refreshedChannel: AdminModelChannel = {
            ...sampleChannel,
            updatedAt: "2026-12-26T09:00:00Z",
        };
        mocks.listAdminChannels
            .mockResolvedValueOnce({ channels: [sampleChannel] })
            .mockResolvedValue({ channels: [refreshedChannel] });
        mocks.updateAdminChannel.mockResolvedValue(refreshedChannel);

        const state = renderHookHarness();
        await waitFor(() => expect(state().channels).toHaveLength(1));

        // 1) 打开编辑抽屉，此时表单快照记录旧 updatedAt = 2026-12-25T00:00:00Z
        act(() => {
            state().openChannelDrawer(0);
            state().channelForm.setFieldsValue({ name: "本地修改" });
        });

        // 2) 模拟抽屉打开期间后台列表刷新拿到新版本 2026-12-26T09:00:00Z
        await act(async () => {
            await state().loadSettings();
        });
        await waitFor(() => expect(state().channels[0]?.updatedAt).toBe("2026-12-26T09:00:00Z"));

        // 3) 保存时必须仍发送打开抽屉时的旧快照 expectedUpdatedAt，绝不能使用被刷新后的列表项
        await act(async () => {
            await state().saveChannel();
        });
        expect(mocks.updateAdminChannel).toHaveBeenCalledWith(
            "ch-1",
            expect.objectContaining({
                expectedUpdatedAt: "2026-12-25T00:00:00Z",
                name: "本地修改",
            }),
        );
    });

    test("[H-D6] 删除渠道遇 409 activeTaskCount 弹窗提示在途任务，且支持删除 Comfy Bridge 并清空绑定", async () => {
        const activeTaskConflict = new ApiError("该渠道存在在途任务", 409, "conflict", {
            activeTaskCount: 3,
            blockingLogicalModels: [],
        });
        mocks.deleteAdminChannel.mockRejectedValue(activeTaskConflict);
        mocks.deleteAdminComfyBridge.mockResolvedValue({ deleted: true });

        const state = renderHookHarness();
        await waitFor(() => expect(state().channels).toHaveLength(1));

        await act(async () => {
            await state()
                .deleteChannel("ch-1")
                .catch(() => undefined);
        });
        expect(mocks.modalWarning).toHaveBeenCalledWith(
            expect.objectContaining({
                title: "无法删除该渠道（存在在途任务）",
            }),
        );

        // 删除当前已选中的 Comfy Bridge 时应自动清空表单 bridgeId
        act(() => {
            state().openChannelDrawer(null);
            state().channelForm.setFieldValue("bridgeId", "bridge-del-1");
        });
        await act(async () => {
            await state().deleteComfyBridge("bridge-del-1");
        });
        expect(mocks.deleteAdminComfyBridge).toHaveBeenCalledWith("bridge-del-1");
        expect(state().channelForm.getFieldValue("bridgeId")).toBe("");
        expect(mocks.messageSuccess).toHaveBeenCalledWith("已删除 Comfy Bridge");
    });
});
