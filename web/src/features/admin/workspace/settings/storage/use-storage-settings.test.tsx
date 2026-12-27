import { App, Form } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, waitFor } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";

const fetchAdminStorageSettings = vi.fn();
const saveAdminStorageSettings = vi.fn();
const measureAdminStorageProvider = vi.fn();
const testAdminStorageProvider = vi.fn();
const messageSuccess = vi.fn();
const messageWarning = vi.fn();
const messageError = vi.fn();

vi.mock("@/features/admin", () => ({
    adminSettingsQueryKeys: {
        storage: (token: string) => ["admin", "settings", "storage", token] as const,
    },
    fetchAdminStorageSettings: (...args: unknown[]) => fetchAdminStorageSettings(...args),
    saveAdminStorageSettings: (...args: unknown[]) => saveAdminStorageSettings(...args),
    measureAdminStorageProvider: (...args: unknown[]) => measureAdminStorageProvider(...args),
    testAdminStorageProvider: (...args: unknown[]) => testAdminStorageProvider(...args),
}));
vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: { user: { id: string } }) => unknown) => selector({ user: { id: "user-1" } }),
}));
vi.mock("@/shared/stores/use-config-store", () => ({
    useConfigStore: {
        getState: () => ({ loadPublicSettings: vi.fn().mockResolvedValue(undefined) }),
    },
}));

import { useStorageSettings } from "./use-storage-settings";
import { storageConnectionFingerprint } from "@/features/admin/lib/storage-connection";
import type { AdminPrivateStorageSettings, AdminStorageProvider } from "@/features/admin";

const provider: AdminStorageProvider = {
    id: "provider-1",
    name: "云端",
    vendor: "s3",
    type: "s3",
    endpoint: "https://s3.example.com",
    region: "us-east-1",
    bucket: "canvas",
    bucketInHost: false,
    accessKeyId: "ak",
    secretAccessKey: "sk",
    pathPrefix: "mfncanvas",
    enabled: true,
    ownerUserId: "user-1",
    capacityBytes: 0,
    capacityCheckedAt: "",
    capacityExceeded: false,
};

const initialStorage: AdminPrivateStorageSettings = {
    mode: "oss",
    serverPublicBaseUrl: "",
    allowPrivateProxy: false,
    localOffloadBudgetBytes: 0,
    offloadEnabled: true,
    providers: [provider],
    capacityCheck: { enabled: false, cron: "0 */6 * * *" },
    capacityLimitBytes: 9 * 1024 * 1024 * 1024,
};

type HarnessContext = ReturnType<typeof useStorageSettings> & { form: ReturnType<typeof Form.useForm<AdminPrivateStorageSettings>>[0] };

function renderHarness() {
    let current: HarnessContext | undefined;
    function Probe() {
        const [form] = Form.useForm<AdminPrivateStorageSettings>();
        const storage = useStorageSettings({ form });
        current = { ...storage, form };
        return (
            <Form form={form} initialValues={initialStorage}>
                <Form.Item name={["providers", 0, "testTicket"]} noStyle>
                    <input />
                </Form.Item>
            </Form>
        );
    }
    render(
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <App>
                <Probe />
            </App>
        </QueryClientProvider>,
    );
    return () => current!;
}

beforeEach(() => {
    fetchAdminStorageSettings.mockReset().mockResolvedValue(initialStorage);
    saveAdminStorageSettings.mockReset();
    measureAdminStorageProvider.mockReset();
    testAdminStorageProvider.mockReset();
    messageSuccess.mockReset();
    messageWarning.mockReset();
    messageError.mockReset();
    vi.spyOn(App, "useApp").mockReturnValue({
        message: { success: messageSuccess, warning: messageWarning, error: messageError },
        modal: {},
        notification: {},
    } as never);
});

test("连接测试成功后写入 testTicket 并记录通过状态", async () => {
    testAdminStorageProvider.mockImplementation(async () => ({ ok: true, message: "连接成功", testTicket: "ticket-123" }));
    const current = renderHarness();
    await waitFor(() => expect(fetchAdminStorageSettings).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(current().settings.providers[0]?.id).toBe("provider-1"));

    await act(async () => {
        await current().testProviderAt(0);
    });

    expect(current().form.getFieldValue(["providers", 0, "testTicket"])).toBe("ticket-123");
    expect(current().connectionTest?.ok).toBe(true);
    expect(current().connectionTest?.message).toBe("连接成功");
});

test("连接测试失败不写入假成功状态并保留空票据", async () => {
    testAdminStorageProvider.mockImplementation(async () => {
        throw new Error("AccessDenied：写入探针失败");
    });
    const current = renderHarness();
    await waitFor(() => expect(fetchAdminStorageSettings).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(current().settings.providers[0]?.id).toBe("provider-1"));

    await act(async () => {
        await current().testProviderAt(0);
    });

    expect(current().connectionTest).toBeNull();
    expect(current().form.getFieldValue(["providers", 0, "testTicket"]) ?? "").toBe("");
});

test("容量统计超限提示只读告警且未保存草稿测算不冲掉表单草稿", async () => {
    measureAdminStorageProvider.mockResolvedValue({
        bytes: 2048,
        limitBytes: 1024,
        overLimit: true,
        checkedAt: "2026-12-25T07:00:00Z",
        providerName: "云端",
    });
    const current = renderHarness();
    await waitFor(() => expect(fetchAdminStorageSettings).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(current().settings.providers[0]?.id).toBe("provider-1"));

    // 修改草稿中的 bucket，使其与已保存配置不一致
    current().form.setFieldValue(["providers", 0, "bucket"], "unsaved-draft-bucket");

    await act(async () => {
        await current().measureProviderAt(0);
    });

    // 未保存草稿不应触发重新拉取覆写表单，草稿 bucket 保留完整
    expect(fetchAdminStorageSettings).toHaveBeenCalledTimes(1);
    expect(current().form.getFieldValue(["providers", 0, "bucket"])).toBe("unsaved-draft-bucket");
    expect(current().form.getFieldValue(["providers", 0, "capacityBytes"])).toBe(2048);
    expect(current().form.getFieldValue(["providers", 0, "capacityExceeded"])).toBe(true);
    expect(messageWarning).toHaveBeenCalledWith(expect.stringContaining("仅告警，不会自动禁用"));
    expect(messageSuccess).not.toHaveBeenCalled();
});

test("显式勾选清空 STS 令牌时提交 clearSessionToken=true 且触发连接指纹变更", async () => {
    saveAdminStorageSettings.mockResolvedValue({
        ...initialStorage,
        providers: [{ ...provider, hasSessionToken: false, sessionToken: "" }],
    });
    const current = renderHarness();
    await waitFor(() => expect(fetchAdminStorageSettings).toHaveBeenCalledTimes(1));

    const beforeFingerprint = storageConnectionFingerprint(provider);
    const clearedProvider: AdminStorageProvider = { ...provider, hasSessionToken: true, clearSessionToken: true };
    expect(storageConnectionFingerprint(clearedProvider)).not.toBe(beforeFingerprint);

    await act(async () => {
        await current().saveSettings({
            ...initialStorage,
            providers: [clearedProvider],
        });
    });

    expect(saveAdminStorageSettings).toHaveBeenCalledWith(
        expect.objectContaining({
            providers: [expect.objectContaining({ id: "provider-1", clearSessionToken: true })],
        }),
    );
});
