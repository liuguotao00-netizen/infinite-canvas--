import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App as AntdApp, ConfigProvider } from "antd";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { ApiError } from "@/shared/api/client";

const mocks = vi.hoisted(() => ({
    navigate: vi.fn(),
    login: vi.fn(),
    register: vi.fn(),
    smsLogin: vi.fn(),
    fetchCaptcha: vi.fn(),
    sendSmsCode: vi.fn(),
    verifySmsTicket: vi.fn(),
    resetPassword: vi.fn(),
    messageSuccess: vi.fn(),
    messageError: vi.fn(),
    messageInfo: vi.fn(),
}));

vi.mock("react-router", async () => {
    const actual = await vi.importActual<typeof import("react-router")>("react-router");
    return {
        ...actual,
        useNavigate: () => mocks.navigate,
    };
});

vi.mock("@/shared/api/auth", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/auth")>("@/shared/api/auth");
    return {
        ...actual,
        fetchCaptcha: (...args: unknown[]) => mocks.fetchCaptcha(...args),
        sendSmsCode: (...args: unknown[]) => mocks.sendSmsCode(...args),
        verifySmsTicket: (...args: unknown[]) => mocks.verifySmsTicket(...args),
        resetPassword: (...args: unknown[]) => mocks.resetPassword(...args),
    };
});

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: Record<string, unknown>) => unknown) =>
        selector({
            login: mocks.login,
            register: mocks.register,
            smsLogin: mocks.smsLogin,
            isLoading: false,
        }),
}));

const configState = vi.hoisted(() => ({
    smsEnabled: true,
    allowRegister: true,
}));

vi.mock("@/shared/stores/use-config-store", () => ({
    useConfigStore: (selector: (state: Record<string, unknown>) => unknown) =>
        selector({
            publicSettings: {
                auth: {
                    allowRegister: configState.allowRegister,
                    sms: { enabled: configState.smsEnabled },
                    legal: { termsUrl: "", privacyUrl: "" },
                },
            },
        }),
}));

import { LoginView } from "./login-view";

function renderLoginView() {
    return render(
        <MemoryRouter>
            <ConfigProvider>
                <AntdApp>
                    <LoginView redirect="/" />
                </AntdApp>
            </ConfigProvider>
        </MemoryRouter>,
    );
}

describe("LoginView 顶层 reason 判定与 smsTicket 缓存边界", () => {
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
        configState.smsEnabled = true;
        configState.allowRegister = true;
        vi.spyOn(AntdApp, "useApp").mockReturnValue({
            message: {
                success: mocks.messageSuccess,
                error: mocks.messageError,
                info: mocks.messageInfo,
                warning: vi.fn(),
            },
            modal: {},
            notification: {},
        } as never);
    });

    test("找回密码失败时只依据顶层 error.reason 保留 smsTicket，不解析含“密码”的 error.msg", async () => {
        mocks.verifySmsTicket
            .mockResolvedValueOnce({ smsTicket: "ticket-1", expiresInSeconds: 300 })
            .mockResolvedValueOnce({ smsTicket: "ticket-2", expiresInSeconds: 300 })
            .mockResolvedValueOnce({ smsTicket: "ticket-3", expiresInSeconds: 300 });
        // 第一次：msg 虽含“密码”二字，但顶层 reason 是通用 invalid_argument，不能保留旧票据
        mocks.resetPassword
            .mockRejectedValueOnce(new ApiError("重置密码凭证已失效", 400, "invalid_argument"))
            // 第二次：顶层 reason 明确为 invalid_password，应保留新票据
            .mockRejectedValueOnce(new ApiError("强度不足", 400, "invalid_password"))
            // 第三次：复用 ticket-2；返回 password_mismatch 仍应保留 ticket-2
            .mockRejectedValueOnce(new ApiError("两次密码不一致", 400, "password_mismatch"))
            // 第四次：复用 ticket-2；返回 sms_code_invalid 必须清空票据
            .mockRejectedValueOnce(new ApiError("验证码已失效", 400, "sms_code_invalid"))
            // 第五次：因上次已清空，重新换票 ticket-3 并成功
            .mockResolvedValueOnce(true);

        renderLoginView();

        fireEvent.click(screen.getByRole("button", { name: /忘记密码/ }));
        await screen.findByRole("heading", { name: "找回密码" });

        fireEvent.change(screen.getByPlaceholderText("绑定的手机号"), { target: { value: "13800138000" } });
        fireEvent.change(screen.getByPlaceholderText("6 位短信验证码"), { target: { value: "123456" } });
        fireEvent.change(screen.getByPlaceholderText("新密码"), { target: { value: "Abcd1234" } });
        fireEvent.change(screen.getByPlaceholderText("再次输入新密码"), { target: { value: "Abcd1234" } });

        // 第一次提交：msg 含“密码”，但 reason 不是密码校验类，应清空票据且不弹保留提示
        fireEvent.click(screen.getByRole("button", { name: "重置密码" }));
        await waitFor(() => expect(mocks.resetPassword).toHaveBeenCalledTimes(1));
        expect(mocks.verifySmsTicket).toHaveBeenCalledTimes(1);
        expect(mocks.messageInfo).not.toHaveBeenCalled();

        // 第二次提交：因上次已清空缓存，必须重新换票 ticket-2；返回 reason="invalid_password" 时保留票据并提示
        fireEvent.click(screen.getByRole("button", { name: "重置密码" }));
        await waitFor(() => expect(mocks.resetPassword).toHaveBeenCalledTimes(2));
        expect(mocks.verifySmsTicket).toHaveBeenCalledTimes(2);
        expect(mocks.messageInfo).toHaveBeenCalledTimes(1);
        expect(mocks.messageInfo).toHaveBeenLastCalledWith("短信已验证通过，请修正密码后再次提交", 4);

        // 第三次提交：复用 ticket-2；返回 reason="password_mismatch" 时继续保留票据并提示
        fireEvent.click(screen.getByRole("button", { name: "重置密码" }));
        await waitFor(() => expect(mocks.resetPassword).toHaveBeenCalledTimes(3));
        expect(mocks.verifySmsTicket).toHaveBeenCalledTimes(2);
        expect(mocks.resetPassword.mock.calls[2]?.[0]).toMatchObject({ smsTicket: "ticket-2" });
        expect(mocks.messageInfo).toHaveBeenCalledTimes(2);

        // 第四次提交：复用 ticket-2；返回 reason="sms_code_invalid" 时清空票据且不再提示保留
        fireEvent.click(screen.getByRole("button", { name: "重置密码" }));
        await waitFor(() => expect(mocks.resetPassword).toHaveBeenCalledTimes(4));
        expect(mocks.verifySmsTicket).toHaveBeenCalledTimes(2);
        expect(mocks.resetPassword.mock.calls[3]?.[0]).toMatchObject({ smsTicket: "ticket-2" });
        expect(mocks.messageInfo).toHaveBeenCalledTimes(2);

        // 第五次提交：因 sms_code_invalid 已清空缓存，必须重新换票 ticket-3
        fireEvent.click(screen.getByRole("button", { name: "重置密码" }));
        await waitFor(() => expect(mocks.resetPassword).toHaveBeenCalledTimes(5));
        expect(mocks.verifySmsTicket).toHaveBeenCalledTimes(3);
        expect(mocks.resetPassword.mock.calls[4]?.[0]).toMatchObject({ smsTicket: "ticket-3" });
    });

    test("注册失败仅在 invalid_password / password_mismatch 时保留票据，sms_code_invalid 与未定义 reason 均清空票据", async () => {
        mocks.verifySmsTicket
            .mockResolvedValueOnce({ smsTicket: "reg-ticket-1", expiresInSeconds: 300 })
            .mockResolvedValueOnce({ smsTicket: "reg-ticket-2", expiresInSeconds: 300 })
            .mockResolvedValueOnce({ smsTicket: "reg-ticket-3", expiresInSeconds: 300 });
        mocks.register
            // 后端不存在 weak_password，不得保留旧票据
            .mockRejectedValueOnce(new ApiError("密码太弱", 400, "weak_password"))
            // password_mismatch 保留票据 reg-ticket-2
            .mockRejectedValueOnce(new ApiError("两次输入密码不一致", 400, "password_mismatch"))
            // 复用 reg-ticket-2 后遇到 sms_code_invalid 清空票据
            .mockRejectedValueOnce(new ApiError("验证码错误", 400, "sms_code_invalid"))
            // 重新换票 reg-ticket-3 成功
            .mockResolvedValueOnce({ id: "u1", role: "user" });

        renderLoginView();

        fireEvent.click(screen.getByRole("button", { name: "注册账号" }));
        await screen.findByRole("heading", { name: "注册账号" });

        fireEvent.change(screen.getByPlaceholderText("请输入昵称"), { target: { value: "tester" } });
        fireEvent.change(screen.getByPlaceholderText("11 位手机号"), { target: { value: "13900139000" } });
        fireEvent.change(screen.getByPlaceholderText("6 位短信验证码"), { target: { value: "654321" } });
        fireEvent.change(screen.getByPlaceholderText("设置登录密码"), { target: { value: "Pass1234" } });
        fireEvent.change(screen.getByPlaceholderText("再次输入密码"), { target: { value: "Pass1234" } });
        fireEvent.click(screen.getByRole("checkbox"));

        fireEvent.click(screen.getByRole("button", { name: /注\s*册/ }));
        await waitFor(() => expect(mocks.register).toHaveBeenCalledTimes(1));
        expect(mocks.messageInfo).not.toHaveBeenCalled();

        // 上次 reason="weak_password" 已清缓存，本次应重新换票 reg-ticket-2；返回 password_mismatch 保留票据
        fireEvent.click(screen.getByRole("button", { name: /注\s*册/ }));
        await waitFor(() => expect(mocks.register).toHaveBeenCalledTimes(2));
        expect(mocks.verifySmsTicket).toHaveBeenCalledTimes(2);
        expect(mocks.register.mock.calls[1]?.[0]).toMatchObject({ smsTicket: "reg-ticket-2" });
        expect(mocks.messageInfo).toHaveBeenCalledTimes(1);

        // 复用 reg-ticket-2，返回 sms_code_invalid 后应清空票据
        fireEvent.click(screen.getByRole("button", { name: /注\s*册/ }));
        await waitFor(() => expect(mocks.register).toHaveBeenCalledTimes(3));
        expect(mocks.verifySmsTicket).toHaveBeenCalledTimes(2);
        expect(mocks.register.mock.calls[2]?.[0]).toMatchObject({ smsTicket: "reg-ticket-2" });
        expect(mocks.messageInfo).toHaveBeenCalledTimes(1);

        // 重新换票 reg-ticket-3 成功
        fireEvent.click(screen.getByRole("button", { name: /注\s*册/ }));
        await waitFor(() => expect(mocks.register).toHaveBeenCalledTimes(4));
        expect(mocks.verifySmsTicket).toHaveBeenCalledTimes(3);
        expect(mocks.register.mock.calls[3]?.[0]).toMatchObject({ smsTicket: "reg-ticket-3" });
    });

    test("公开配置 sms.enabled=false 时隐藏短信登录、注册账号与忘记密码入口并展示简明提示", () => {
        configState.smsEnabled = false;
        configState.allowRegister = true;

        renderLoginView();

        expect(screen.queryByRole("button", { name: "短信验证" })).toBeNull();
        expect(screen.queryByRole("button", { name: "注册账号" })).toBeNull();
        expect(screen.queryByRole("button", { name: /忘记密码/ })).toBeNull();
        expect(screen.getByRole("note").textContent).toContain("未启用短信服务");
    });

    test("账号密码登录输入框标签与提示为「账号 / 手机号」，支持手机号+密码提交", async () => {
        mocks.login.mockResolvedValueOnce({ id: "u-phone", username: "alice", displayName: "展示名", role: "user" });
        renderLoginView();

        expect(screen.getByText("账号 / 手机号")).toBeTruthy();
        fireEvent.change(screen.getByPlaceholderText("请输入账号或手机号"), { target: { value: "13800138000" } });
        fireEvent.change(screen.getByPlaceholderText("请输入密码"), { target: { value: "Secret12345!" } });
        fireEvent.click(screen.getByRole("checkbox"));
        fireEvent.click(screen.getByRole("button", { name: /登\s*录/ }));

        await waitFor(() => expect(mocks.login).toHaveBeenCalledTimes(1));
        expect(mocks.login.mock.calls[0]?.[0]).toMatchObject({
            username: "13800138000",
            password: "Secret12345!",
        });
    });
});
