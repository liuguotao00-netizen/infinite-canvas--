import { App, Form } from "antd";
import { useNavigate } from "react-router";
import { useMemo, useRef, useState } from "react";

import { BRAND_LOGO_URL, BRAND_NAME } from "@/shared/constant/brand";
import { cn } from "@/shared/lib/utils";
import { normalizePhoneDigits } from "@/shared/lib/phone-format";
import { getDeviceId } from "@/shared/lib/device-id";
import { validatePasswordRule } from "@/features/auth/lib/password-rule";

import { useUserStore } from "@/shared/stores/use-user-store";
import { ApiError } from "@/shared/api/client";
import { fetchCaptcha, resetPassword, sendSmsCode, verifySmsTicket, type SmsScene } from "@/shared/api/auth";
import { LoginForm, type PasswordLoginFormValues } from "./LoginForm";
import { PasswordResetForm, type PasswordResetFormValues } from "./PasswordResetForm";
import { RegisterForm, type RegisterFormValues } from "./RegisterForm";
import { SmsCaptchaModal } from "./sms-captcha-modal";
import { SmsLoginForm, type SmsFormValues } from "./SmsLoginForm";
import { useSmsCooldown } from "../hooks/use-sms-cooldown";
import { useConfigStore } from "@/shared/stores/use-config-store";

type Mode = "password" | "sms" | "register" | "reset";

/** 登录/注册/短信/找回密码统一页面壳：仅负责状态、验证码弹窗与表单组件编排。 */
/** 缓存换票结果；code 用于识别用户是否输入了新的验证码（此时旧票据必须作废并重新换票）。 */
type SmsTicketCache = { phone: string; ticket: string; code: string };

/**
 * 仅当后端顶层 reason 明确标识密码校验失败时，才保留已验通过的 smsTicket 供用户修正密码后重提；
 * 禁止通过正则解析 error.msg 文案做分支判定（严格遵守统一 HTTP 响应契约）。
 */
const PRESERVE_SMS_TICKET_REASONS = new Set([
    "invalid_password",
    "password_mismatch",
]);

function shouldPreserveSmsTicketOnError(error: unknown): boolean {
    return error instanceof ApiError && Boolean(error.reason && PRESERVE_SMS_TICKET_REASONS.has(error.reason));
}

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
    const [smsForm] = Form.useForm<SmsFormValues>();
    const [registerForm] = Form.useForm<RegisterFormValues>();
    const [resetForm] = Form.useForm<PasswordResetFormValues>();
    const smsPhone = Form.useWatch("phone", smsForm) ?? "";
    const registerPhone = Form.useWatch("phone", registerForm) ?? "";
    const resetPhone = Form.useWatch("phone", resetForm) ?? "";
    const registerSmsTicketRef = useRef<SmsTicketCache | null>(null);
    const resetSmsTicketRef = useRef<SmsTicketCache | null>(null);
    const loginCooldown = useSmsCooldown("login", smsPhone);
    const registerCooldown = useSmsCooldown("register", registerPhone);
    const resetCooldown = useSmsCooldown("reset", resetPhone);

    const cooldownForScene = (scene: SmsScene) => {
        if (scene === "login") return loginCooldown;
        if (scene === "register") return registerCooldown;
        return resetCooldown;
    };

    // 注册与找回密码依赖短信验证码：未启用短信服务时仅停留在账号密码登录，避免冷启动进入发码死胡同。
    const effectiveMode: Mode = smsEnabled ? mode : "password";
    const canRegister = allowRegister && smsEnabled;

    const title = useMemo(() => {
        if (effectiveMode === "register") return "注册账号";
        if (effectiveMode === "reset") return "找回密码";
        return "";
    }, [effectiveMode]);

    const isLoginFamily = effectiveMode === "password" || effectiveMode === "sms";

    const afterLogin = (role: string) => {
        message.success("登录成功");
        const isAdminTarget = redirect === "/admin" || redirect.startsWith("/admin/") || redirect.startsWith("/admin?") || redirect.startsWith("/admin#");
        navigate(role !== "admin" && isAdminTarget ? "/" : redirect, { replace: true });
    };

    const submitPassword = async (values: PasswordLoginFormValues) => {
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

    const submitSms = async (values: SmsFormValues) => {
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
        const trimmed = code.trim();
        // 仅当手机号一致且验证码非空且未改动时复用票据；清空或输入新验证码时清缓存重新换票。
        if (holder.current?.phone === normalized && holder.current.ticket && trimmed && trimmed === holder.current.code) {
            return holder.current.ticket;
        }
        holder.current = null;
        if (!trimmed) {
            throw new Error("请输入短信验证码");
        }
        const verified = await verifySmsTicket({ phone: normalized, scene, code: trimmed, deviceId: getDeviceId() });
        holder.current = { phone: normalized, ticket: verified.smsTicket, code: trimmed };
        return verified.smsTicket;
    };

    const submitRegister = async (values: RegisterFormValues) => {
        if (!smsEnabled) {
            message.error("当前未启用短信服务，暂不支持自助注册");
            return;
        }
        if (!allowRegister) {
            message.error("当前未开放注册");
            return;
        }
        if (values.password !== values.confirmPassword) {
            message.error("两次输入的密码不一致");
            return;
        }
        const passwordError = validatePasswordRule(values.password);
        if (passwordError) {
            message.error(passwordError);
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
            if (shouldPreserveSmsTicketOnError(error)) {
                message.info("短信已验证通过，请修正密码后再次点击注册", 4);
            } else {
                // 票据可能已失效/被消费：清缓存，下次提交重新换票。
                registerSmsTicketRef.current = null;
            }
        }
    };

    const submitReset = async (values: PasswordResetFormValues) => {
        if (!smsEnabled) {
            message.error("当前未启用短信服务，暂不支持短信找回密码");
            return;
        }
        if (values.newPassword !== values.confirmPassword) {
            message.error("两次输入的密码不一致");
            return;
        }
        const passwordError = validatePasswordRule(values.newPassword);
        if (passwordError) {
            message.error(passwordError);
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
            if (shouldPreserveSmsTicketOnError(error)) {
                message.info("短信已验证通过，请修正密码后再次提交", 4);
            } else {
                resetSmsTicketRef.current = null;
            }
        }
    };

    const openCaptcha = async (scene: SmsScene, phone: string) => {
        if (!smsEnabled) {
            message.error("当前未启用短信服务");
            return;
        }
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
            if (captchaScene === "register") registerSmsTicketRef.current = null;
            else if (captchaScene === "reset") resetSmsTicketRef.current = null;
            setCaptchaOpen(false);
            message.success("验证码已发送");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "发送失败");
            const result = await fetchCaptcha(captchaScene);
            setCaptchaId(result.id);
            setCaptchaImage(result.image);
        }
    };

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
                                        effectiveMode === item.key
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
                    {effectiveMode === "password" ? (
                        <LoginForm
                            isLoading={isLoading}
                            allowRegister={canRegister}
                            allowReset={smsEnabled}
                            smsDisabledHint={
                                !smsEnabled ? "当前未启用短信服务，仅支持账号密码登录；如需注册或重置密码，请联系管理员。" : undefined
                            }
                            legal={legal}
                            agreed={loginAgreed}
                            onAgreedChange={setLoginAgreed}
                            onFinish={submitPassword}
                            onGoReset={() => setMode("reset")}
                            onGoRegister={() => setMode("register")}
                        />
                    ) : null}
                    {effectiveMode === "sms" ? (
                        <SmsLoginForm
                            form={smsForm}
                            isLoading={isLoading}
                            cooldown={loginCooldown}
                            legal={legal}
                            agreed={loginAgreed}
                            onAgreedChange={setLoginAgreed}
                            onFinish={submitSms}
                            onRequestCode={() => void openCaptcha("login", smsPhone)}
                        />
                    ) : null}
                    {effectiveMode === "register" ? (
                        <RegisterForm
                            form={registerForm}
                            isLoading={isLoading}
                            cooldown={registerCooldown}
                            legal={legal}
                            onFinish={submitRegister}
                            onRequestCode={() => void openCaptcha("register", registerPhone)}
                            onBackToLogin={() => setMode("password")}
                        />
                    ) : null}
                    {effectiveMode === "reset" ? (
                        <PasswordResetForm
                            form={resetForm}
                            isLoading={isLoading}
                            cooldown={resetCooldown}
                            onFinish={submitReset}
                            onRequestCode={() => void openCaptcha("reset", resetPhone)}
                            onBackToLogin={() => setMode("password")}
                        />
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
