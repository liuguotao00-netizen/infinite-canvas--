import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App as AntdApp, ConfigProvider } from "antd";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    fetchCaptcha: vi.fn(),
    sendBoundSmsCode: vi.fn(),
    sendSmsCode: vi.fn(),
    fetchAuthSessions: vi.fn(),
    bindPhone: vi.fn(),
    deleteAccount: vi.fn(),
    updateProfile: vi.fn(),
    fetchCurrentUser: vi.fn(),
    revokeAuthSession: vi.fn(),
    setupPassword: vi.fn(),
    setSession: vi.fn(),
    refreshUserSession: vi.fn(),
    clearSession: vi.fn(),
    messageSuccess: vi.fn(),
    messageError: vi.fn(),
    modalConfirm: vi.fn(),
}));

const configState = vi.hoisted(() => ({
    smsEnabled: true,
}));

const userState = vi.hoisted(() => ({
    user: {
        id: "u-1",
        username: "alice",
        displayName: "",
        phoneMasked: "138****8000",
        hasPassword: true,
        role: "user",
        credits: 0,
    },
}));

vi.mock("@/shared/api/auth", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/auth")>("@/shared/api/auth");
    return {
        ...actual,
        fetchCaptcha: (...args: unknown[]) => mocks.fetchCaptcha(...args),
        sendBoundSmsCode: (...args: unknown[]) => mocks.sendBoundSmsCode(...args),
        sendSmsCode: (...args: unknown[]) => mocks.sendSmsCode(...args),
        fetchAuthSessions: (...args: unknown[]) => mocks.fetchAuthSessions(...args),
        bindPhone: (...args: unknown[]) => mocks.bindPhone(...args),
        deleteAccount: (...args: unknown[]) => mocks.deleteAccount(...args),
        updateProfile: (...args: unknown[]) => mocks.updateProfile(...args),
        fetchCurrentUser: (...args: unknown[]) => mocks.fetchCurrentUser(...args),
        revokeAuthSession: (...args: unknown[]) => mocks.revokeAuthSession(...args),
        setupPassword: (...args: unknown[]) => mocks.setupPassword(...args),
    };
});

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: Record<string, unknown>) => unknown) =>
        selector({
            user: userState.user,
            setSession: mocks.setSession,
            refreshUserSession: mocks.refreshUserSession,
            clearSession: mocks.clearSession,
        }),
}));

vi.mock("@/shared/stores/use-config-store", () => ({
    useConfigStore: (selector: (state: Record<string, unknown>) => unknown) =>
        selector({
            publicSettings: {
                auth: {
                    sms: { enabled: configState.smsEnabled },
                },
            },
        }),
}));

import { SecurityView } from "./security-view";

function renderSecurityView(props: { showSessions?: boolean } = {}) {
    const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    return render(
        <QueryClientProvider client={queryClient}>
            <MemoryRouter>
                <ConfigProvider>
                    <AntdApp>
                        <SecurityView showSessions={props.showSessions ?? false} />
                    </AntdApp>
                </ConfigProvider>
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

describe("SecurityView 换绑手机、注销账号与展示昵称编辑", () => {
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
        window.localStorage.clear();
        Object.values(mocks).forEach((fn) => fn.mockReset());
        configState.smsEnabled = true;
        userState.user = {
            id: "u-1",
            username: "alice",
            displayName: "",
            phoneMasked: "138****8000",
            hasPassword: true,
            role: "user",
            credits: 0,
        };
        mocks.fetchAuthSessions.mockResolvedValue([]);
        mocks.fetchCaptcha.mockResolvedValue({ id: "cap-1", image: "data:image/png;base64,AA==", expiresIn: 120 });
        mocks.sendBoundSmsCode.mockResolvedValue({ requestId: "req-1", retryAfterSeconds: 60 });
        mocks.sendSmsCode.mockResolvedValue({ requestId: "req-2", retryAfterSeconds: 60 });
        mocks.deleteAccount.mockResolvedValue(true);
        mocks.clearSession.mockResolvedValue(undefined);
        mocks.modalConfirm.mockImplementation((options: { onOk?: () => Promise<void> | void }) => options?.onOk?.());
        vi.spyOn(AntdApp, "useApp").mockReturnValue({
            message: {
                success: mocks.messageSuccess,
                error: mocks.messageError,
                warning: vi.fn(),
                info: vi.fn(),
            },
            modal: { confirm: mocks.modalConfirm },
            notification: {},
        } as never);
    });

    test("更换手机号时原手机验证码使用 rebind_old 场景调用 fetchCaptcha 与 sendBoundSmsCode", async () => {
        renderSecurityView();

        fireEvent.click(screen.getByRole("button", { name: "更换" }));
        await screen.findByText("更换手机号");

        const sendButtons = screen.getAllByRole("button", { name: "发送验证码" });
        fireEvent.click(sendButtons[0]!);

        await waitFor(() => expect(mocks.fetchCaptcha).toHaveBeenCalledWith("rebind_old"));
        const captchaInput = await screen.findByPlaceholderText("输入图形验证码");
        fireEvent.change(captchaInput, { target: { value: "ABCD" } });
        fireEvent.click(screen.getByRole("button", { name: "发送短信" }));

        await waitFor(() => expect(mocks.sendBoundSmsCode).toHaveBeenCalledTimes(1));
        expect(mocks.sendBoundSmsCode.mock.calls[0]?.[0]).toMatchObject({
            scene: "rebind_old",
            captchaId: "cap-1",
            captchaCode: "ABCD",
        });
    });

    test("已绑手机用户注销账号弹窗验证码使用 delete_account 场景调用 fetchCaptcha 与 sendBoundSmsCode", async () => {
        renderSecurityView();

        fireEvent.click(screen.getByRole("button", { name: "注销" }));
        await screen.findByText(/将向 138\*\*\*\*8000 发送验证码/);

        fireEvent.click(screen.getByRole("button", { name: "发送验证码" }));

        await waitFor(() => expect(mocks.fetchCaptcha).toHaveBeenCalledWith("delete_account"));
        const captchaInput = await screen.findByPlaceholderText("输入图形验证码");
        fireEvent.change(captchaInput, { target: { value: "9988" } });
        fireEvent.click(screen.getByRole("button", { name: "发送短信" }));

        await waitFor(() => expect(mocks.sendBoundSmsCode).toHaveBeenCalledTimes(1));
        expect(mocks.sendBoundSmsCode.mock.calls[0]?.[0]).toMatchObject({
            scene: "delete_account",
            captchaId: "cap-1",
            captchaCode: "9988",
        });
    });

    test("未绑定手机号但已设密码的用户可直接打开注销弹窗并使用当前密码注销", async () => {
        userState.user = {
            ...userState.user,
            phoneMasked: "",
            hasPassword: true,
        };
        renderSecurityView();

        const deleteTrigger = screen.getByRole("button", { name: "注销" });
        expect((deleteTrigger as HTMLButtonElement).disabled).toBe(false);
        fireEvent.click(deleteTrigger);

        await screen.findByText(/当前账号未绑定手机号，请输入当前登录密码以确认注销/);
        expect(screen.queryByRole("button", { name: "发送验证码" })).toBeNull();

        fireEvent.change(screen.getByPlaceholderText("请输入当前密码"), { target: { value: "Secret12345!" } });
        fireEvent.click(screen.getByRole("button", { name: "注销账号" }));

        await waitFor(() => expect(mocks.deleteAccount).toHaveBeenCalledWith({ password: "Secret12345!" }));
        expect(mocks.clearSession).toHaveBeenCalledTimes(1);
    });

    test("展示昵称行支持行内编辑保存并刷新当前用户态，且不修改登录账号", async () => {
        userState.user = {
            ...userState.user,
            displayName: "旧展示名",
        };
        mocks.updateProfile.mockResolvedValue({
            ...userState.user,
            displayName: "画布创作者",
        });

        renderSecurityView();

        expect(screen.getByText("旧展示名")).toBeTruthy();
        expect(screen.getByText("alice")).toBeTruthy();

        // 第一行的“修改”按钮属于昵称行（第二行是登录密码“修改”）。
        const editButtons = screen.getAllByRole("button", { name: "修改" });
        fireEvent.click(editButtons[0]!);

        const input = await screen.findByLabelText("展示昵称");
        fireEvent.change(input, { target: { value: "  画布创作者  " } });
        fireEvent.click(screen.getByRole("button", { name: /保\s*存/ }));

        await waitFor(() => expect(mocks.updateProfile).toHaveBeenCalledWith({ displayName: "画布创作者" }));
        expect(mocks.refreshUserSession).toHaveBeenCalledWith(expect.objectContaining({ displayName: "画布创作者", username: "alice" }));
        expect(mocks.messageSuccess).toHaveBeenCalledWith("昵称已更新");
    });

    test("smsEnabled=false 时禁用手机号绑定，无手机账号直接走当前密码注销", async () => {
        configState.smsEnabled = false;
        userState.user = {
            ...userState.user,
            phoneMasked: "",
            hasPassword: true,
        };
        renderSecurityView();

        expect(screen.getByText(/未绑定（当前未启用短信服务）/)).toBeTruthy();
        expect((screen.getByRole("button", { name: "绑定" }) as HTMLButtonElement).disabled).toBe(true);

        const deleteTrigger = screen.getByRole("button", { name: "注销" });
        expect((deleteTrigger as HTMLButtonElement).disabled).toBe(false);
        fireEvent.click(deleteTrigger);

        await screen.findByText(/当前账号未绑定手机号，请输入当前登录密码以确认注销/);
        expect(screen.queryByRole("button", { name: "发送验证码" })).toBeNull();

        fireEvent.change(screen.getByPlaceholderText("请输入当前密码"), { target: { value: "Pass123456!" } });
        fireEvent.click(screen.getByRole("button", { name: "注销账号" }));

        await waitFor(() => expect(mocks.deleteAccount).toHaveBeenCalledWith({ password: "Pass123456!" }));
    });

    test("[M-D3] 登录记录查询失败时展示失败提示与重试按钮，不误显「暂无登录记录」", async () => {
        mocks.fetchAuthSessions.mockRejectedValueOnce(new Error("会话服务不可用"));
        mocks.fetchAuthSessions.mockResolvedValueOnce([
            { id: "s-1", deviceId: "dev-1", deviceName: "Mac Chrome", ip: "127.0.0.1", current: true, lastSeenAt: "2026-12-26T08:00:00Z" },
        ]);

        renderSecurityView({ showSessions: true });

        expect(await screen.findByText(/登录记录加载失败：会话服务不可用/)).toBeInTheDocument();
        expect(screen.queryByText("暂无登录记录")).toBeNull();

        fireEvent.click(screen.getByRole("button", { name: /重\s*试/ }));
        expect(await screen.findByText("Mac Chrome（当前设备）")).toBeInTheDocument();
        expect(mocks.fetchAuthSessions).toHaveBeenCalledTimes(2);
    });

    test("[M-D3] 发送短信失败后刷新图形验证码再次失败时不触发 unhandled rejection", async () => {
        mocks.fetchCaptcha
            .mockResolvedValueOnce({ id: "cap-1", image: "data:image/png;base64,AA==", expiresIn: 120 })
            .mockRejectedValueOnce(new Error("验证码服务繁忙"));
        mocks.sendBoundSmsCode.mockRejectedValueOnce(new Error("短信发送过于频繁"));

        renderSecurityView();

        fireEvent.click(screen.getByRole("button", { name: "注销" }));
        await screen.findByText(/将向 138\*\*\*\*8000 发送验证码/);
        fireEvent.click(screen.getByRole("button", { name: "发送验证码" }));

        const captchaInput = await screen.findByPlaceholderText("输入图形验证码");
        fireEvent.change(captchaInput, { target: { value: "1234" } });
        fireEvent.click(screen.getByRole("button", { name: "发送短信" }));

        await waitFor(() => expect(mocks.messageError).toHaveBeenCalledWith("短信发送过于频繁"));
        await waitFor(() => expect(mocks.fetchCaptcha).toHaveBeenCalledTimes(2));
    });
});
