import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App, Form } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, test, vi } from "vitest";

import {
    emptyBasicSettings,
    emptyPublicSettings,
    emptyStorageSettings,
} from "@/features/admin/components/admin-settings/settings-constants";
import { emptySmsAuth } from "@/features/admin/components/admin-settings/sms-auth-defaults";
import type {
    AdminBasicSettingsPayload,
    AdminChannelsListPayload,
    AdminModelChannel,
    AdminPrivateStorageSettings,
    AdminPublicSettings,
    AdminSmsSettingsSavePayload,
} from "@/features/admin";
import { ApiError } from "@/shared/api/client";

const mocks = vi.hoisted(() => ({
    fetchAdminBasicSettings: vi.fn(),
    saveAdminBasicSettings: vi.fn(),
    fetchAdminStorageSettings: vi.fn(),
    saveAdminStorageSettings: vi.fn(),
    listAdminChannels: vi.fn(),
    createAdminChannel: vi.fn(),
    updateAdminChannel: vi.fn(),
    deleteAdminChannel: vi.fn(),
    fetchAdminSmsSettings: vi.fn(),
    saveAdminSmsSettings: vi.fn(),
    fetchAdminPublicSettings: vi.fn(),
    saveAdminPublicSettings: vi.fn(),
    listAdminAllChannelModels: vi.fn(),
    clearStorageConfigCache: vi.fn(),
}));

vi.mock("@/features/admin", async () => {
    const actual = await vi.importActual<typeof import("@/features/admin")>("@/features/admin");
    return {
        ...actual,
        fetchAdminBasicSettings: (...args: unknown[]) => mocks.fetchAdminBasicSettings(...args),
        saveAdminBasicSettings: (...args: unknown[]) => mocks.saveAdminBasicSettings(...args),
        fetchAdminStorageSettings: (...args: unknown[]) => mocks.fetchAdminStorageSettings(...args),
        saveAdminStorageSettings: (...args: unknown[]) => mocks.saveAdminStorageSettings(...args),
        listAdminChannels: (...args: unknown[]) => mocks.listAdminChannels(...args),
        createAdminChannel: (...args: unknown[]) => mocks.createAdminChannel(...args),
        updateAdminChannel: (...args: unknown[]) => mocks.updateAdminChannel(...args),
        deleteAdminChannel: (...args: unknown[]) => mocks.deleteAdminChannel(...args),
        fetchAdminSmsSettings: (...args: unknown[]) => mocks.fetchAdminSmsSettings(...args),
        saveAdminSmsSettings: (...args: unknown[]) => mocks.saveAdminSmsSettings(...args),
        fetchAdminPublicSettings: (...args: unknown[]) => mocks.fetchAdminPublicSettings(...args),
        saveAdminPublicSettings: (...args: unknown[]) => mocks.saveAdminPublicSettings(...args),
    };
});

vi.mock("@/features/admin/services/channel-models", async () => {
    const actual = await vi.importActual<typeof import("@/features/admin/services/channel-models")>("@/features/admin/services/channel-models");
    return {
        ...actual,
        listAdminAllChannelModels: (...args: unknown[]) => mocks.listAdminAllChannelModels(...args),
    };
});

vi.mock("@/shared/media/image-storage", async () => {
    const actual = await vi.importActual<typeof import("@/shared/media/image-storage")>("@/shared/media/image-storage");
    return {
        ...actual,
        clearStorageConfigCache: (...args: unknown[]) => mocks.clearStorageConfigCache(...args),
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

import { usePublicSettings } from "../public/use-public-settings";
import { useChannelSettings } from "../channels/use-channel-settings";
import { SmsVendorFieldRegistry } from "./sms/sms-vendor-field-registry";
import { useSmsSettings } from "./sms/use-sms-settings";
import { useStorageSettings } from "./storage/use-storage-settings";
import { SystemSettingsView } from "./system-settings-view";

function makeBasicSettings(): AdminBasicSettingsPayload {
    return {
        ...emptyBasicSettings,
        auth: {
            allowRegister: true,
            sms: { enabled: false },
            legal: { termsUrl: "https://example.com/terms", privacyUrl: "https://example.com/privacy" },
        },
        apiLog: {
            cleanup: { enabled: false, retentionDays: 14, cron: "0 3 * * *" },
        },
    };
}

function makeSmsSettings(): AdminSmsSettingsSavePayload {
    return {
        enabled: false,
        sms: emptySmsAuth(),
    };
}

function makeStorageSettings(): AdminPrivateStorageSettings {
    return {
        ...emptyStorageSettings,
        mode: "server_local",
        serverPublicBaseUrl: "https://cdn.example.com",
    };
}

function makeChannelSettings(): AdminChannelsListPayload {
    return {
        channels: [
            {
                id: "ch-1",
                apiFormat: "openai",
                name: "主线路",
                baseUrl: "https://api.example.com/v1",
                apiKey: "",
                hasApiKey: true,
                bridgeId: "bridge-1",
                models: ["gpt-4o"],
                timeout: 600,
                enabled: true,
                remark: "",
                updatedAt: "2026-12-25T00:00:00Z",
            },
        ],
    };
}

describe("管理端 6 域设置对称 GET/POST 接入与独立缓存", () => {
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
        mocks.fetchAdminBasicSettings.mockResolvedValue(makeBasicSettings());
        mocks.fetchAdminSmsSettings.mockResolvedValue(makeSmsSettings());
        mocks.fetchAdminStorageSettings.mockResolvedValue(makeStorageSettings());
        mocks.listAdminChannels.mockResolvedValue(makeChannelSettings());
        mocks.fetchAdminPublicSettings.mockResolvedValue(emptyPublicSettings);
        mocks.listAdminAllChannelModels.mockResolvedValue({ models: [] });
        vi.spyOn(App, "useApp").mockReturnValue({
            message: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() },
            modal: { confirm: vi.fn() },
            notification: {},
        } as never);
    });

    test("basic: SystemSettingsView 对称拉取 basic/sms 仅发送 { auth, apiLog } 并更新 basic 独立缓存", async () => {
        const basicResp: AdminBasicSettingsPayload = {
            auth: {
                allowRegister: false,
                sms: { enabled: false },
                legal: { termsUrl: "https://example.com/terms", privacyUrl: "https://example.com/privacy" },
            },
            apiLog: { cleanup: { enabled: false, retentionDays: 14, cron: "0 3 * * *" } },
        };
        mocks.saveAdminBasicSettings.mockResolvedValue(basicResp);
        mocks.fetchAdminBasicSettings.mockResolvedValueOnce(makeBasicSettings()).mockResolvedValue(basicResp);

        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        render(
            <QueryClientProvider client={client}>
                <App>
                    <SystemSettingsView />
                </App>
            </QueryClientProvider>,
        );

        const registerSwitch = await screen.findByRole("switch", { name: /允许创建新账号/ });
        await act(async () => {
            fireEvent.click(registerSwitch);
        });

        await waitFor(() => expect(mocks.saveAdminBasicSettings).toHaveBeenCalledTimes(1));
        const sent = mocks.saveAdminBasicSettings.mock.calls[0]?.[0] as Record<string, unknown>;
        expect(Object.keys(sent).sort()).toEqual(["apiLog", "auth"]);
        expect("public" in sent).toBe(false);
        expect("private" in sent).toBe(false);
        expect((sent.auth as AdminBasicSettingsPayload["auth"]).allowRegister).toBe(false);
        expect(mocks.clearStorageConfigCache).not.toHaveBeenCalled();

        const cached = client.getQueryData<AdminBasicSettingsPayload>(["admin", "settings", "basic", "admin-1"]);
        expect(cached?.auth.allowRegister).toBe(false);
    });

    test("storage: useStorageSettings 对称 GET/POST 存储子域并清存储配置缓存", async () => {
        const storageResp: AdminPrivateStorageSettings = {
            ...emptyStorageSettings,
            mode: "server_local",
            serverPublicBaseUrl: "https://files.example.com",
            allowPrivateProxy: true,
        };
        mocks.saveAdminStorageSettings.mockResolvedValue(storageResp);
        mocks.fetchAdminStorageSettings.mockResolvedValueOnce(makeStorageSettings()).mockResolvedValue(storageResp);

        let storageRef: ReturnType<typeof useStorageSettings> | undefined;
        let formRef: ReturnType<typeof Form.useForm<AdminPrivateStorageSettings>>[0] | undefined;
        function Harness() {
            const [form] = Form.useForm<AdminPrivateStorageSettings>();
            const storage = useStorageSettings({ form });
            storageRef = storage;
            formRef = form;
            return <Form form={form} initialValues={emptyStorageSettings} />;
        }

        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        render(
            <QueryClientProvider client={client}>
                <App>
                    <Harness />
                </App>
            </QueryClientProvider>,
        );

        await waitFor(() => expect(storageRef?.settings.serverPublicBaseUrl).toBe("https://cdn.example.com"));
        formRef!.setFieldValue("serverPublicBaseUrl", "https://files.example.com");
        formRef!.setFieldValue("allowPrivateProxy", true);

        await act(async () => {
            await storageRef!.saveSettings(formRef!.getFieldsValue(true));
        });

        expect(mocks.saveAdminStorageSettings).toHaveBeenCalledTimes(1);
        expect(mocks.clearStorageConfigCache).toHaveBeenCalledTimes(1);
        const sent = mocks.saveAdminStorageSettings.mock.calls[0]?.[0] as Record<string, unknown>;
        expect("public" in sent).toBe(false);
        expect("private" in sent).toBe(false);
        expect(sent.serverPublicBaseUrl).toBe("https://files.example.com");
        expect(sent.allowPrivateProxy).toBe(true);

        const cached = client.getQueryData<AdminPrivateStorageSettings>(["admin", "settings", "storage", "admin-1"]);
        expect(cached?.serverPublicBaseUrl).toBe("https://files.example.com");
        expect(cached?.allowPrivateProxy).toBe(true);
    });

    test("channels: useChannelSettings 走单条新建/更新 API、携带 expectedUpdatedAt 与 bridgeId 并正确处理 409 冲突", async () => {
        const createdChannel: AdminModelChannel = {
            id: "ch-created",
            apiFormat: "openai",
            name: "新渠道",
            baseUrl: "https://new.example.com/v1",
            apiKey: "",
            hasApiKey: true,
            models: [],
            timeout: 300,
            enabled: true,
            remark: "备注",
            updatedAt: "2026-12-25T01:00:00Z",
        };
        const updatedList: AdminChannelsListPayload = {
            channels: [...makeChannelSettings().channels, createdChannel],
        };
        mocks.createAdminChannel.mockResolvedValue(createdChannel);
        mocks.listAdminChannels.mockResolvedValueOnce(makeChannelSettings()).mockResolvedValue(updatedList);

        let channelHook: ReturnType<typeof useChannelSettings> | undefined;
        function Harness() {
            channelHook = useChannelSettings();
            return <Form form={channelHook.channelForm} />;
        }

        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        render(
            <QueryClientProvider client={client}>
                <App>
                    <Harness />
                </App>
            </QueryClientProvider>,
        );

        await waitFor(() => expect(channelHook?.channels.length).toBe(1));

        act(() => {
            channelHook!.openChannelDrawer(null);
            channelHook!.channelForm.setFieldsValue({
                name: "新渠道",
                apiFormat: "openai",
                baseUrl: "https://new.example.com/v1",
                apiKey: "sk-new-secret",
                timeout: 300,
                enabled: true,
                remark: "备注",
            });
        });

        await act(async () => {
            await channelHook!.saveChannel();
        });

        expect(mocks.createAdminChannel).toHaveBeenCalledTimes(1);
        expect(mocks.clearStorageConfigCache).not.toHaveBeenCalled();
        const cached = client.getQueryData<AdminChannelsListPayload>(["admin", "settings", "channels", "admin-1"]);
        expect(cached?.channels.some((item) => item.id === "ch-created" && item.apiKey === "" && item.hasApiKey === true)).toBe(true);

        // 编辑第一条渠道命中 409 乐观锁冲突时，应带 expectedUpdatedAt + bridgeId 并写入 conflictMessage。
        mocks.updateAdminChannel.mockRejectedValueOnce(new ApiError("该渠道已被其他管理员修改，请刷新后重试", 409, "conflict"));
        act(() => {
            channelHook!.openChannelDrawer(0);
            channelHook!.channelForm.setFieldsValue({ name: "并发改名" });
        });
        await act(async () => {
            await expect(channelHook!.saveChannel()).rejects.toThrow();
        });
        expect(mocks.updateAdminChannel).toHaveBeenCalledWith(
            "ch-1",
            expect.objectContaining({
                expectedUpdatedAt: "2026-12-25T00:00:00Z",
                bridgeId: "bridge-1",
                name: "并发改名",
            }),
        );
        await waitFor(() => expect(channelHook?.conflictMessage).toContain("刷新后重试"));
    });

    test("sms: useSmsSettings 独立拉取与保存 { enabled, sms } 并更新独立缓存", async () => {
        const smsResp: AdminSmsSettingsSavePayload = {
            enabled: true,
            sms: {
                ...emptySmsAuth(),
                provider: "aliyun",
                aliyun: {
                    ...emptySmsAuth().aliyun,
                    accessKeyId: "ak-1",
                    accessKeySecret: "",
                    signName: "测试签名",
                },
            },
        };
        mocks.saveAdminSmsSettings.mockResolvedValue(smsResp);
        mocks.fetchAdminSmsSettings.mockResolvedValueOnce(makeSmsSettings()).mockResolvedValue(smsResp);

        let smsHook: ReturnType<typeof useSmsSettings> | undefined;
        function Harness() {
            smsHook = useSmsSettings({ token: "admin-1" });
            return (
                <Form form={smsHook.smsForm}>
                    <Form.Item name="enabled" valuePropName="checked" hidden>
                        <input type="checkbox" />
                    </Form.Item>
                    <Form.Item name={["sms", "provider"]} hidden>
                        <input />
                    </Form.Item>
                    <SmsVendorFieldRegistry />
                </Form>
            );
        }

        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        render(
            <QueryClientProvider client={client}>
                <App>
                    <Harness />
                </App>
            </QueryClientProvider>,
        );

        await waitFor(() => expect(mocks.fetchAdminSmsSettings).toHaveBeenCalledTimes(1));

        smsHook!.smsForm.setFieldsValue({
            enabled: true,
            sms: {
                ...emptySmsAuth(),
                provider: "aliyun",
                aliyun: {
                    ...emptySmsAuth().aliyun,
                    accessKeyId: "ak-1",
                    accessKeySecret: "sk-sms-draft",
                    signName: "测试签名",
                },
            },
        });

        await act(async () => {
            await smsHook!.save("visual");
        });

        expect(mocks.saveAdminSmsSettings).toHaveBeenCalledTimes(1);
        const sent = mocks.saveAdminSmsSettings.mock.calls[0]?.[0] as Record<string, unknown>;
        expect(Object.keys(sent).sort()).toEqual(["enabled", "sms"]);
        expect(smsHook!.enabled).toBe(true);

        const cached = client.getQueryData<AdminSmsSettingsSavePayload>(["admin", "settings", "sms", "admin-1"]);
        expect(cached?.enabled).toBe(true);
    });

    test("public: usePublicSettings 保存后正确更新并失效 public 子域缓存", async () => {
        const updatedPublic: AdminPublicSettings = {
            ...emptyPublicSettings,
            modelChannel: {
                ...emptyPublicSettings.modelChannel,
                systemPrompts: {
                    ...emptyPublicSettings.modelChannel.systemPrompts,
                    image: "高质量写实摄影",
                },
            },
        };
        mocks.saveAdminPublicSettings.mockResolvedValue(updatedPublic);
        mocks.fetchAdminPublicSettings.mockResolvedValueOnce(emptyPublicSettings).mockResolvedValue(updatedPublic);

        let publicHook: ReturnType<typeof usePublicSettings> | undefined;
        let formRef: ReturnType<typeof Form.useForm<AdminPublicSettings>>[0] | undefined;
        function Harness() {
            const [form] = Form.useForm<AdminPublicSettings>();
            publicHook = usePublicSettings(form);
            formRef = form;
            return <Form form={form} initialValues={emptyPublicSettings} />;
        }

        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        const invalidateSpy = vi.spyOn(client, "invalidateQueries");
        render(
            <QueryClientProvider client={client}>
                <App>
                    <Harness />
                </App>
            </QueryClientProvider>,
        );

        await waitFor(() => expect(mocks.fetchAdminPublicSettings).toHaveBeenCalledTimes(1));
        formRef!.setFieldValue(["modelChannel", "systemPrompts", "image"], "高质量写实摄影");

        await act(async () => {
            await publicHook!.saveSettings();
        });

        await waitFor(() => expect(mocks.saveAdminPublicSettings).toHaveBeenCalledTimes(1));
        expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ["admin", "settings", "public", "admin-1"] });
        const cached = client.getQueryData<AdminPublicSettings>(["admin", "settings", "public", "admin-1"]);
        expect(cached?.modelChannel.systemPrompts.image).toBe("高质量写实摄影");
    });

    test("sms: 腾讯云表单保留 region（默认 ap-guangzhou）、hasAccessKeySecret=false 不误标已配置，且关闭短信后状态栏直接以 sms.enabled 为准", async () => {
        const basicWithStaleSmsOn: AdminBasicSettingsPayload = {
            ...makeBasicSettings(),
            auth: {
                ...makeBasicSettings().auth,
                sms: { enabled: true },
            },
        };
        const smsWithMissingSecret: AdminSmsSettingsSavePayload = {
            enabled: true,
            sms: {
                ...emptySmsAuth(),
                provider: "tencent",
                tencent: {
                    ...emptySmsAuth().tencent,
                    accessKeyId: "tc-ak-1",
                    accessKeySecret: "",
                    hasAccessKeySecret: false,
                    sdkAppId: "1400000001",
                    signName: "测试签名",
                    region: "",
                },
            },
        };
        let serverSms: AdminSmsSettingsSavePayload = smsWithMissingSecret;
        mocks.fetchAdminBasicSettings.mockResolvedValue(basicWithStaleSmsOn);
        mocks.fetchAdminSmsSettings.mockImplementation(async () => serverSms);
        mocks.saveAdminSmsSettings.mockImplementation(async (payload: AdminSmsSettingsSavePayload) => {
            serverSms = {
                enabled: payload.enabled,
                sms: {
                    ...payload.sms,
                    tencent: {
                        ...payload.sms.tencent,
                        accessKeySecret: "",
                        hasAccessKeySecret: Boolean(payload.sms.tencent.accessKeySecret || serverSms.sms.tencent.hasAccessKeySecret),
                    },
                },
            };
            return serverSms;
        });

        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        render(
            <QueryClientProvider client={client}>
                <App>
                    <SystemSettingsView />
                </App>
            </QueryClientProvider>,
        );

        // 1) hasAccessKeySecret=false 时腾讯云即使填了 accessKeyId/sdkAppId/signName 也不得误标绿“已配置”
        await waitFor(() => expect(screen.getByText("已填 ID（未配密钥）")).toBeTruthy());
        expect(screen.queryByText("已配置")).toBeNull();

        // 2) 编辑腾讯云凭据时地域默认填充 ap-guangzhou，填写密钥并修改地域后保存不清空 region
        const editButtons = screen.getAllByRole("button", { name: /编辑凭据/ });
        await act(async () => {
            fireEvent.click(editButtons[1]!);
        });
        const regionInput = (await screen.findByLabelText("地域（Region）")) as HTMLInputElement;
        expect(regionInput.value).toBe("ap-guangzhou");
        fireEvent.change(regionInput, { target: { value: "ap-beijing" } });
        fireEvent.change(screen.getByLabelText("AccessKey Secret"), { target: { value: "tc-secret-ok" } });
        await act(async () => {
            fireEvent.click(screen.getByRole("button", { name: /^确\s*定$/ }));
        });

        await waitFor(() => expect(mocks.saveAdminSmsSettings).toHaveBeenCalledTimes(1));
        const savedPayload = mocks.saveAdminSmsSettings.mock.calls[0]?.[0] as AdminSmsSettingsSavePayload;
        expect(savedPayload.sms.tencent.region).toBe("ap-beijing");
        await waitFor(() => expect(screen.getByText("ap-beijing")).toBeTruthy());
        await waitFor(() => expect(screen.getByText("已配置")).toBeTruthy());

        // 3) 关闭短信开关后，即使 basic.auth.sms.enabled 仍为旧值 true，状态栏也立即显示「短信登录已关闭」
        const smsSwitch = screen.getByRole("switch", { name: /短信登录，切换后立即生效/ });
        await act(async () => {
            fireEvent.click(smsSwitch);
        });
        await waitFor(() => expect(mocks.saveAdminSmsSettings).toHaveBeenCalledTimes(2));
        await waitFor(() => expect(screen.getByText(/短信登录已关闭/)).toBeTruthy());
    });
});
