"use client";

import { LockOutlined, MobileOutlined, UserOutlined } from "@ant-design/icons";
import { App, Button, Checkbox, Flex, Form, Input, Typography } from "antd";
import { useNavigate } from "react-router";
import { useMemo, useRef, useState } from "react";

import { LegalAgreementCheckbox, LegalAgreementLabel } from "@/components/auth/legal-agreement";
import { SmsCaptchaModal } from "@/components/auth/sms-captcha-modal";
import { BRAND_LOGO_URL, BRAND_NAME } from "@/constant/brand";
import { cn } from "@/lib/utils";
import { formatPhoneInput, normalizePhoneDigits } from "@/lib/phone-format";
import { fetchCaptcha, resetPassword, sendSmsCode, verifySmsTicket, type SmsScene } from "@/services/api/auth";
import { useConfigStore } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

import { useSmsCooldown } from "@/hooks/use-sms-cooldown";

import { getDeviceId } from "@/lib/device-id";

type Mode = "password" | "sms" | "register" | "reset";
type PasswordValues = { username: string; password: string };
type SmsValues = { phone: string; code: string };
type RegisterValues = SmsValues & { accountName: string; password: string; confirmPassword: string; agreed: boolean };
type ResetValues = SmsValues & { newPassword: string; confirmPassword: string };

export function LoginView({ redirect }: { redirect: string }) {
    const { message } = App.useApp();
    const navigate = useNavigate();
    const login = useUserStore((state) => state.login);
    const register = useUserStore((state) => state.register);
    const smsLoginAction = useUserStore((state) => state.smsLogin);
    const isLoading = useUserStore((state) => state.isLoading);
    const smsEnabled = useConfigStore((state) => state.publicSettings?.auth?.sms?.enabled === true);
    const allowRegister = useConfigStore((state) => state.publicSettings?.auth?.allowRegister !== false);
    const legal = useConfigStore((state) => state.publicSettings?.auth?.legal);
    const [mode, setMode] = useState<Mode>("password");
    const [captchaOpen, setCaptchaOpen] = useState(false);
    const [captchaScene, setCaptchaScene] = useState<SmsScene>("login");
    const [captchaId, setCaptchaId] = useState("");
    const [captchaImage, setCaptchaImage] = useState("");
    const [captchaCode, setCaptchaCode] = useState("");
    const [pendingPhone, setPendingPhone] = useState("");
    const [loginAgreed, setLoginAgreed] = useState(false);
    const [smsForm] = Form.useForm<SmsValues>();
    const [registerForm] = Form.useForm<RegisterValues>();
    const [resetForm] = Form.useForm<ResetValues>();
    const smsPhone = Form.useWatch("phone", smsForm) ?? "";
    const registerPhone = Form.useWatch("phone", registerForm) ?? "";
    const resetPhone = Form.useWatch("phone", resetForm) ?? "";
    const registerSmsTicketRef = useRef<{ phone: string; ticket: string } | null>(null);
    const resetSmsTicketRef = useRef<{ phone: string; ticket: string } | null>(null);
    const loginCooldown = useSmsCooldown("login", smsPhone);
    const registerCooldown = useSmsCooldown("register", registerPhone);
    const resetCooldown = useSmsCooldown("reset", resetPhone);

    const cooldownForScene = (scene: SmsScene) => {
        if (scene === "login") return loginCooldown;
        if (scene === "register") return registerCooldown;
        return resetCooldown;
    };

    const title = useMemo(() => {
        if (mode === "register") return "注册账号";
        if (mode === "reset") return "找回密码";
        return "";
    }, [mode]);

    const isLoginFamily = mode === "password" || mode === "sms";

    const afterLogin = (role: string) => {
        message.success("登录成功");
        const isAdminTarget = redirect === "/admin" || redirect.startsWith("/admin/") || redirect.startsWith("/admin?") || redirect.startsWith("/admin#");
        navigate(role !== "admin" && isAdminTarget ? "/" : redirect, { replace: true });
    };

    const submitPassword = async (values: PasswordValues) => {
        if (!loginAgreed) {
            message.error("请先阅读并同意用户协议与隐私政策");
            return;
        }
        try {
            const user = await login({ ...values, deviceId: getDeviceId() });
            afterLogin(user.role);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "登录失败");
        }
    };

    const submitSms = async (values: SmsValues) => {
        if (!loginAgreed) {
            message.error("请先阅读并同意用户协议与隐私政策");
            return;
        }
        try {
            const phone = normalizePhoneDigits(values.phone);
            const user = await smsLoginAction({ phone, code: values.code, deviceId: getDeviceId() });
            afterLogin(user.role);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "登录失败");
        }
    };

    const resolveSmsTicket = async (
        scene: Exclude<SmsScene, "login">,
        phone: string,
        code: string,
        holder: typeof registerSmsTicketRef,
    ) => {
        const normalized = normalizePhoneDigits(phone);
        if (holder.current?.phone === normalized && holder.current.ticket) {
            return holder.current.ticket;
        }
        const trimmed = code.trim();
        if (!trimmed) {
            throw new Error("请输入短信验证码");
        }
        const verified = await verifySmsTicket({ phone: normalized, scene, code: trimmed, deviceId: getDeviceId() });
        holder.current = { phone: normalized, ticket: verified.smsTicket };
        return verified.smsTicket;
    };

    const submitRegister = async (values: RegisterValues) => {
        if (!allowRegister) {
            message.error("当前未开放注册");
            return;
        }
        if (values.password !== values.confirmPassword) {
            message.error("两次输入的密码不一致");
            return;
        }
        try {
            const accountName = values.accountName.trim();
            const phone = normalizePhoneDigits(values.phone);
            let smsTicket = "";
            try {
                smsTicket = await resolveSmsTicket("register", phone, values.code, registerSmsTicketRef);
            } catch (error) {
                message.error(error instanceof Error ? error.message : "短信验证失败");
                return;
            }
            const user = await register({
                username: accountName,
                password: values.password,
                phone,
                code: "",
                smsTicket: smsTicket || undefined,
                agreed: values.agreed,
                confirmPassword: values.confirmPassword,
                deviceId: getDeviceId(),
            });
            registerSmsTicketRef.current = null;
            afterLogin(user.role);
        } catch (error) {
            const msg = error instanceof Error ? error.message : "注册失败";
            message.error(msg);
            if (/密码/.test(msg)) {
                message.info("短信已验证通过，请修正密码后再次点击注册", 4);
            }
        }
    };

    const submitReset = async (values: ResetValues) => {
        if (values.newPassword !== values.confirmPassword) {
            message.error("两次输入的密码不一致");
            return;
        }
        try {
            const phone = normalizePhoneDigits(values.phone);
            let smsTicket = "";
            try {
                smsTicket = await resolveSmsTicket("reset", phone, values.code, resetSmsTicketRef);
            } catch (error) {
                message.error(error instanceof Error ? error.message : "短信验证失败");
                return;
            }
            await resetPassword({
                phone,
                code: "",
                smsTicket: smsTicket || undefined,
                newPassword: values.newPassword,
                confirmPassword: values.confirmPassword,
                deviceId: getDeviceId(),
            });
            resetSmsTicketRef.current = null;
            message.success("密码已重置，请使用新密码登录");
            setMode("password");
        } catch (error) {
            const msg = error instanceof Error ? error.message : "重置失败";
            message.error(msg);
            if (/密码/.test(msg)) {
                message.info("短信已验证通过，请修正密码后再次提交", 4);
            }
        }
    };

    const openCaptcha = async (scene: SmsScene, phone: string) => {
        try {
            const normalized = normalizePhoneDigits(phone);
            if (normalized.length !== 11) {
                message.error("请输入正确的手机号");
                return;
            }
            setCaptchaScene(scene);
            setPendingPhone(normalized);
            const result = await fetchCaptcha(scene);
            setCaptchaId(result.id);
            setCaptchaImage(result.image);
            setCaptchaCode("");
            setCaptchaOpen(true);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "图形验证码加载失败");
        }
    };

    const confirmSendSms = async () => {
        try {
            const result = await sendSmsCode({
                phone: pendingPhone,
                scene: captchaScene,
                captchaId,
                captchaCode,
                deviceId: getDeviceId(),
            });
            cooldownForScene(captchaScene).start(result.retryAfterSeconds);
            if (captchaScene === "register") {
                registerSmsTicketRef.current = null;
            } else if (captchaScene === "reset") {
                resetSmsTicketRef.current = null;
            }
            setCaptchaOpen(false);
            message.success("验证码已发送");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "发送失败");
            const result = await fetchCaptcha(captchaScene);
            setCaptchaId(result.id);
            setCaptchaImage(result.image);
        }
    };

    const submitButtonClass = "!h-11 !rounded-xl !font-medium !shadow-sm";

    return (
        <section className="auth-panel relative z-10 w-full max-w-[520px]">
            <div className="overflow-hidden rounded-3xl border border-zinc-200/80 bg-white/90 px-8 py-8 shadow-[0_24px_80px_-12px_rgba(24,24,27,0.18)] backdrop-blur-md dark:border-white/10 dark:bg-zinc-900/85 dark:shadow-[0_24px_80px_-12px_rgba(0,0,0,0.55)]">
                <div className="mb-6 text-center">
                    <img src={BRAND_LOGO_URL} alt={BRAND_NAME} className="mx-auto mb-5 size-12 object-contain" width={48} height={48} />
                    {title ? <h1 className="text-2xl font-semibold tracking-tight text-zinc-900 dark:text-zinc-50">{title}</h1> : null}
                    {smsEnabled && isLoginFamily ? (
                        <div className={cn("flex rounded-xl bg-zinc-100 p-1 dark:bg-white/8", title ? "mt-6" : "mt-2")}>
                            {(
                                [
                                    { key: "password" as const, label: "账号密码" },
                                    { key: "sms" as const, label: "短信验证" },
                                ] as const
                            ).map((item) => (
                                <button
                                    key={item.key}
                                    type="button"
                                    className={cn(
                                        "flex-1 rounded-lg py-2 text-sm font-medium transition",
                                        mode === item.key
                                            ? "bg-white text-zinc-900 shadow-sm dark:bg-zinc-800 dark:text-zinc-50"
                                            : "text-zinc-500 hover:text-zinc-800 dark:text-zinc-400 dark:hover:text-zinc-200",
                                    )}
                                    onClick={() => setMode(item.key)}
                                >
                                    {item.label}
                                </button>
                            ))}
                        </div>
                    ) : null}
                </div>

                <div>
            {mode === "password" ? (
                <Form<PasswordValues> layout="vertical" size="large" requiredMark={false} onFinish={submitPassword}>
                    <Form.Item name="username" label="昵称" rules={[{ required: true, message: "请输入昵称" }]}>
                        <Input prefix={<UserOutlined className="text-zinc-400" />} autoComplete="username" placeholder="注册时填写的昵称" />
                    </Form.Item>
                    <Form.Item name="password" label="密码" rules={[{ required: true, message: "请输入密码" }]}>
                        <Input.Password prefix={<LockOutlined className="text-zinc-400" />} autoComplete="current-password" placeholder="请输入密码" />
                    </Form.Item>
                    <Flex justify="space-between" align="center" className="mb-1">
                        <button type="button" className="text-sm text-zinc-500 transition hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100" onClick={() => setMode("reset")}>
                            忘记密码
                        </button>
                        {allowRegister ? (
                            <button type="button" className="text-sm font-medium text-zinc-700 transition hover:text-zinc-950 dark:text-zinc-300 dark:hover:text-white" onClick={() => setMode("register")}>
                                注册账号
                            </button>
                        ) : null}
                    </Flex>
                    <LegalAgreementCheckbox legal={legal} checked={loginAgreed} onChange={setLoginAgreed} className="mt-8 mb-6" />
                    <Button block type="primary" htmlType="submit" loading={isLoading} className={submitButtonClass}>
                        登录
                    </Button>
                </Form>
            ) : null}

            {mode === "sms" ? (
                <Form<SmsValues> form={smsForm} layout="vertical" size="large" requiredMark={false} onFinish={submitSms}>
                    <Form.Item name="phone" label="手机号" rules={[{ required: true, message: "请输入手机号" }]}>
                        <Input prefix={<MobileOutlined className="text-zinc-400" />} inputMode="numeric" placeholder="11 位手机号" onChange={(event) => (event.target.value = formatPhoneInput(event.target.value))} />
                    </Form.Item>
                    <Form.Item name="code" label="验证码" rules={[{ required: true, len: 6, message: "请输入 6 位验证码" }]}>
                        <Input
                            inputMode="numeric"
                            autoComplete="one-time-code"
                            maxLength={6}
                            placeholder="6 位短信验证码"
                            suffix={
                                <button
                                    type="button"
                                    disabled={loginCooldown.disabled}
                                    className={cn(
                                        "text-sm font-medium transition",
                                        loginCooldown.disabled ? "cursor-not-allowed text-zinc-400" : "text-zinc-700 hover:text-zinc-950 dark:text-zinc-300",
                                    )}
                                    onClick={() => void openCaptcha("login", smsPhone)}
                                >
                                    {loginCooldown.disabled ? `${loginCooldown.seconds}s` : "获取验证码"}
                                </button>
                            }
                        />
                    </Form.Item>
                    <LegalAgreementCheckbox legal={legal} checked={loginAgreed} onChange={setLoginAgreed} className="mt-8 mb-6" />
                    <Button block type="primary" htmlType="submit" loading={isLoading} className={submitButtonClass}>
                        登录
                    </Button>
                </Form>
            ) : null}

            {mode === "register" ? (
                <Form<RegisterValues> form={registerForm} layout="vertical" size="large" requiredMark={false} onFinish={submitRegister}>
                    <Form.Item
                        name="accountName"
                        label="昵称"
                        extra="用于登录与展示，2～32 个字符，不能包含空格"
                        rules={[
                            { required: true, message: "请输入昵称" },
                            { min: 2, max: 32, message: "昵称长度为 2～32 个字符" },
                            { pattern: /^\S+$/, message: "昵称不能包含空格" },
                        ]}
                    >
                        <Input prefix={<UserOutlined className="text-zinc-400" />} placeholder="请输入昵称" maxLength={32} />
                    </Form.Item>
                    <Form.Item name="phone" label="手机号" rules={[{ required: true, message: "请输入手机号" }]}>
                        <Input prefix={<MobileOutlined className="text-zinc-400" />} inputMode="numeric" placeholder="11 位手机号" onChange={(event) => (event.target.value = formatPhoneInput(event.target.value))} />
                    </Form.Item>
                    <Form.Item name="code" label="验证码" rules={[{ required: true, len: 6, message: "请输入验证码" }]}>
                        <Input
                            inputMode="numeric"
                            autoComplete="one-time-code"
                            maxLength={6}
                            placeholder="6 位短信验证码"
                            suffix={
                                <button
                                    type="button"
                                    disabled={registerCooldown.disabled}
                                    className={cn(
                                        "text-sm font-medium transition",
                                        registerCooldown.disabled ? "cursor-not-allowed text-zinc-400" : "text-zinc-700 hover:text-zinc-950 dark:text-zinc-300",
                                    )}
                                    onClick={() => void openCaptcha("register", registerPhone)}
                                >
                                    {registerCooldown.disabled ? `${registerCooldown.seconds}s` : "获取验证码"}
                                </button>
                            }
                        />
                    </Form.Item>
                    <Form.Item name="password" label="密码" rules={[{ required: true, message: "请输入密码" }]}>
                        <Input.Password prefix={<LockOutlined className="text-zinc-400" />} placeholder="设置登录密码" />
                    </Form.Item>
                    <Form.Item name="confirmPassword" label="确认密码" rules={[{ required: true, message: "请再次输入密码" }]}>
                        <Input.Password prefix={<LockOutlined className="text-zinc-400" />} placeholder="再次输入密码" />
                    </Form.Item>
                    <Form.Item
                        name="agreed"
                        valuePropName="checked"
                        className="!mt-8 !mb-6"
                        rules={[{ validator: (_, value) => (value ? Promise.resolve() : Promise.reject(new Error("请先同意协议"))) }]}
                    >
                        <Checkbox>
                            <LegalAgreementLabel legal={legal} />
                        </Checkbox>
                    </Form.Item>
                    <Button block type="primary" htmlType="submit" loading={isLoading} className={submitButtonClass}>
                        注册
                    </Button>
                    <Button block className="!mt-3 !h-11 !rounded-xl" onClick={() => setMode("password")}>
                        返回登录
                    </Button>
                </Form>
            ) : null}

            {mode === "reset" ? (
                <Form<ResetValues> form={resetForm} layout="vertical" size="large" requiredMark={false} onFinish={submitReset}>
                    <Form.Item name="phone" label="手机号" rules={[{ required: true, message: "请输入手机号" }]}>
                        <Input prefix={<MobileOutlined className="text-zinc-400" />} inputMode="numeric" placeholder="绑定的手机号" onChange={(event) => (event.target.value = formatPhoneInput(event.target.value))} />
                    </Form.Item>
                    <Form.Item name="code" label="验证码" rules={[{ required: true, len: 6, message: "请输入验证码" }]}>
                        <Input
                            inputMode="numeric"
                            autoComplete="one-time-code"
                            maxLength={6}
                            placeholder="6 位短信验证码"
                            suffix={
                                <button
                                    type="button"
                                    disabled={resetCooldown.disabled}
                                    className={cn(
                                        "text-sm font-medium transition",
                                        resetCooldown.disabled ? "cursor-not-allowed text-zinc-400" : "text-zinc-700 hover:text-zinc-950 dark:text-zinc-300",
                                    )}
                                    onClick={() => void openCaptcha("reset", resetPhone)}
                                >
                                    {resetCooldown.disabled ? `${resetCooldown.seconds}s` : "获取验证码"}
                                </button>
                            }
                        />
                    </Form.Item>
                    <Form.Item name="newPassword" label="新密码" rules={[{ required: true, message: "请输入新密码" }]}>
                        <Input.Password prefix={<LockOutlined className="text-zinc-400" />} placeholder="新密码" />
                    </Form.Item>
                    <Form.Item name="confirmPassword" label="确认新密码" rules={[{ required: true, message: "请再次输入新密码" }]}>
                        <Input.Password prefix={<LockOutlined className="text-zinc-400" />} placeholder="再次输入新密码" />
                    </Form.Item>
                    <Button block type="primary" htmlType="submit" loading={isLoading} className={submitButtonClass}>
                        重置密码
                    </Button>
                    <Button block className="!mt-3 !h-11 !rounded-xl" onClick={() => setMode("password")}>
                        返回登录
                    </Button>
                </Form>
            ) : null}
                </div>
            </div>

            <SmsCaptchaModal
                open={captchaOpen}
                captchaImage={captchaImage}
                captchaCode={captchaCode}
                onCaptchaCodeChange={setCaptchaCode}
                onCancel={() => setCaptchaOpen(false)}
                onConfirm={() => void confirmSendSms()}
            />
        </section>
    );
}