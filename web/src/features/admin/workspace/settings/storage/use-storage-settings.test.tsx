import { App, Form } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";

const testAdminStorageProvider = vi.fn();

vi.mock("@/features/admin", () => ({
    fetchAdminSettings: vi.fn(),
    measureAdminStorageProvider: vi.fn(),
    testAdminStorageProvider: (...args: unknown[]) => testAdminStorageProvider(...args),
}));
vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: { user: { id: string } }) => unknown) => selector({ user: { id: "user-1" } }),
}));

import { useStorageSettings } from "./use-storage-settings";
import type { AdminStorageProvider } from "@/features/admin";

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

type HarnessContext = ReturnType<typeof useStorageSettings> & { form: ReturnType<typeof Form.useForm>[0] };

function renderHarness() {
    let current: HarnessContext | undefined;
    function Probe() {
        const [form] = Form.useForm();
        const storage = useStorageSettings({ form, onSettingsChange: () => undefined });
        current = { ...storage, form };
        return (
            <Form form={form} initialValues={{ private: { storage: { providers: [provider] } } }}>
                <Form.Item name={["private", "storage", "providers", 0, "testTicket"]} noStyle>
                    <input />
                </Form.Item>
            </Form>
        );
    }
    render(
        <QueryClientProvider client={new QueryClient()}>
            <App>
                <Probe />
            </App>
        </QueryClientProvider>,
    );
    return () => current!;
}

beforeEach(() => {
    testAdminStorageProvider.mockReset();
    vi.spyOn(App, "useApp").mockReturnValue({
        message: { success: vi.fn(), error: vi.fn() },
        modal: {},
        notification: {},
    } as never);
});

test("连接测试成功后写入 testTicket 并记录通过状态", async () => {
    testAdminStorageProvider.mockImplementation(async () => ({ ok: true, message: "连接成功", testTicket: "ticket-123" }));
    const current = renderHarness();

    await act(async () => {
        await current().testProviderAt(0);
    });

    expect(current().form.getFieldValue(["private", "storage", "providers", 0, "testTicket"])).toBe("ticket-123");
    expect(current().connectionTest?.ok).toBe(true);
    expect(current().connectionTest?.message).toBe("连接成功");
});

test("连接测试失败不写入假成功状态并保留空票据", async () => {
    testAdminStorageProvider.mockImplementation(async () => {
        throw new Error("AccessDenied：写入探针失败");
    });
    const current = renderHarness();

    await act(async () => {
        await current().testProviderAt(0);
    });

    expect(current().connectionTest).toBeNull();
    expect(current().form.getFieldValue(["private", "storage", "providers", 0, "testTicket"]) ?? "").toBe("");
});
