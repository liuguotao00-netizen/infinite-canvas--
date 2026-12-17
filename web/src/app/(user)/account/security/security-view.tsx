"use client";

import { MobileOutlined } from "@ant-design/icons";
import { App, Button, Flex, Form, Input, Modal, Spin, Typography } from "antd";
import dayjs from "dayjs";
import { useNavigate } from "react-router";
import { useCallback, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { getDeviceId } from "@/app/(user)/login/device-id";
import { SmsCaptchaModal } from "@/components/auth/sms-captcha-modal";
import { useSmsCooldown } from "@/hooks/use-sms-cooldown";
import { formatPhoneInput, normalizePhoneDigits } from "@/lib/phone-format";
import {
    bindPhone,
    deleteAccount,
    fetchAuthSessions,
    fetchCaptcha,
    fetchCurrentUser,
    revokeAuthSession,
    sendBoundSmsCode,
    sendSmsCode,
    setupPassword,
    type AuthSessionDevice,
    type SmsScene,
} from "@/services/api/auth";
import { useUserStore } from "@/stores/use-user-store";

import { SecurityRow } from "./security-row";

type CaptchaTarget = "bound-reset" | "bind-new";
type SecurityModal = "password" | "phone" | "delete" | null;

export function SecurityView({
    hideTitle = false,
    showAccount = true,
    showSessions = true,
}: {
    hideTitle?: boolean;
    showAccount?: boolean;
    showSessions?: boolean;
} = {}) {
    const { message, modal } = App.useApp();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const token = useUserStore((state) => state.token);
    const user = useUserStore((state) => state.user);
    const setSession = useUserStore((state) => state.setSession);
    const refreshToken = useUserStore((state) => state.refreshToken);
    const clearSession = useUserStore((state) => state.clearSession);

    const [passwordForm] = Form.useForm();
    const [bindForm] = Form.useForm();
    const [deleteForm] = Form.useForm();

    const [activeModal, setActiveModal] = useState<SecurityModal>(null);
    const [passwordSubmitting, setPasswordSubmitting] = useState(false);
    const [bindSubmitting, setBindSubmitting] = useState(false);
    const [deleteSubmitting, setDeleteSubmitting] = useState(false);

    const [captchaOpen, setCaptchaOpen] = useState(false);
    const [captchaTarget, setCaptchaTarget] = useState<CaptchaTarget>("bound-reset");
    const [captchaScene, setCaptchaScene] = useState<SmsScene>("reset");
    const [captchaId, setCaptchaId] = useState("");
    const [captchaImage, setCaptchaImage] = useState("");
    const [captchaCode, setCaptchaCode] = useState("");
    const [pendingPhone, setPendingPhone] = useState("");

    const bindPhoneWatch = Form.useWatch("newPhone", bindForm) || "";
    const boundCooldown = useSmsCooldown("reset", "__bound__");
    const bindCooldown = useSmsCooldown("bind", bindPhoneWatch);

    const sessionsQuery = useQuery({
        queryKey: ["auth", "sessions", token],
        queryFn: () => fetchAuthSessions(token),
        enabled: Boolean(token),
    });

    const reloadUser = useCallback(async () => {
        if (!token) return;
        const next = await fetchCurrentUser(token);
        setSession(token, refreshToken, next);
    }, [refreshToken, setSession, token]);

    const closeModal = () => setActiveModal(null);

    const openCaptcha = async (target: CaptchaTarget, scene: SmsScene, phone?: string) => {
        if (target === "bind-new") {
            const normalized = normalizePhoneDigits(phone || "");
            if (normalized.length !== 11) {
                message.error("请输入正确的新手机号");
                return;
            }
            setPendingPhone(normalized);
        } else {
            setPendingPhone("");
        }
        try {
            setCaptchaTarget(target);
            setCaptchaScene(scene);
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
            if (captchaTarget === "bind-new") {
                const result = await sendSmsCode({
                    phone: pendingPhone,
                    scene: "bind",
                    captchaId,
                    captchaCode,
                    deviceId: getDeviceId(),
                });
                bindCooldown.start(result.retryAfterSeconds);
            } else {
                const result = await sendBoundSmsCode(token, {
                    scene: "reset",
                    captchaId,
                    captchaCode,
                    deviceId: getDeviceId(),
                });
                boundCooldown.start(result.retryAfterSeconds);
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

    const submitPassword = async (values: { password: string; confirmPassword: string; currentPassword?: string }) => {
        if (values.password !== values.confirmPassword) {
            message.error("两次输入的密码不一致");
            return;
        }
        setPasswordSubmitting(true);
        try {
            await setupPassword(token, values);
            message.success(user?.hasPassword ? "密码已更新，其他设备已下线" : "密码已设置");
            passwordForm.resetFields();
            closeModal();
            await reloadUser();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setPasswordSubmitting(false);
        }
    };

    const submitBind = async (values: { newPhone: string; newCode: string; oldCode?: string }) => {
        setBindSubmitting(true);
        try {
            await bindPhone(token, {
                newPhone: normalizePhoneDigits(values.newPhone),
                newCode: values.newCode,
                oldCode: values.oldCode || undefined,
            });
            message.success("手机号已更新");
            bindForm.resetFields();
            closeModal();
            await reloadUser();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "换绑失败");
        } finally {
            setBindSubmitting(false);
        }
    };

    const submitDelete = async (values: { code: string }) => {
        modal.confirm({
            title: "确认注销账号？",
            content: "注销后将无法登录，手机号将被释放。此操作不可恢复。",
            okText: "确认注销",
            okButtonProps: { danger: true },
            onOk: async () => {
                setDeleteSubmitting(true);
                try {
                    await deleteAccount(token, values.code);
                    message.success("账号已注销");
                    await clearSession();
                    navigate("/login", { replace: true });
                } catch (error) {
                    message.error(error instanceof Error ? error.message : "注销失败");
                    throw error;
                } finally {
                    setDeleteSubmitting(false);
                }
            },
        });
    };

    const revokeSession = async (session: AuthSessionDevice) => {
        try {
            await revokeAuthSession(token, session.id);
            message.success(session.current ? "当前设备已下线，请重新登录" : "设备已下线");
            if (session.current) {
                await clearSession();
                navigate("/login", { replace: true });
                return;
            }
            await queryClient.invalidateQueries({ queryKey: ["auth", "sessions"] });
        } catch (error) {
            message.error(error instanceof Error ? error.message : "操作失败");
        }
    };

    const hasPhone = Boolean(user?.phoneMasked);
    const hasPassword = Boolean(user?.hasPassword);
    const sessions = sessionsQuery.data || [];
    return (
        <Flex vertical gap={20}>
            {!hideTitle ? (
                <div>
                    <Typography.Title level={3} style={{ marginBottom: 4 }}>
                        账号安全
                    </Typography.Title>
                    <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
                        管理密码、手机号、登录设备与账号注销
                    </Typography.Paragraph>
                </div>
            ) : null}

            {showAccount ? (
                <div className="rounded-xl border border-zinc-200 bg-white px-5 dark:border-zinc-800 dark:bg-zinc-950">
                    <SecurityRow label="昵称" value={user?.username || "-"} />
                    <SecurityRow
                        label="登录密码"
                        value={hasPassword ? "已设置" : "未设置"}
                        actionLabel={hasPassword ? "修改" : "设置"}
                        onAction={() => {
                            passwordForm.resetFields();
                            setActiveModal("password");
                        }}
                    />
                    <SecurityRow
                        label="手机号"
                        value={user?.phoneMasked || "未绑定"}
                        actionLabel={hasPhone ? "更换" : "绑定"}
                        onAction={() => {
                            bindForm.resetFields();
                            setActiveModal("phone");
                        }}
                    />
                    <SecurityRow
                        label="注销账号"
                        value={hasPhone ? "注销后不可恢复，请谨慎操作" : "请先绑定手机号后再申请注销"}
                        actionLabel="注销"
                        danger
                        disabled={!hasPhone}
                        onAction={() => {
                            deleteForm.resetFields();
                            setActiveModal("delete");
                        }}
                    />
                </div>
            ) : null}

            {showSessions ? (
                <div className="rounded-xl border border-zinc-200 bg-white px-5 dark:border-zinc-800 dark:bg-zinc-950">
                    {!hideTitle || showAccount ? (
                        <div className="border-b border-zinc-200 py-4 text-sm font-medium text-zinc-950 dark:border-zinc-800 dark:text-zinc-100">登录记录</div>
                    ) : (
                        <div className="mb-1 border-b border-zinc-200 py-4 dark:border-zinc-800">
                            <div className="text-base font-semibold text-zinc-950 dark:text-zinc-100">登录记录</div>
                            <div className="mt-1 text-xs text-zinc-500">当前登录设备，可手动下线</div>
                        </div>
                    )}
                    <Spin spinning={sessionsQuery.isLoading}>
                        {sessions.length === 0 && !sessionsQuery.isLoading ? (
                            <div className="py-4 text-sm text-zinc-500 dark:text-zinc-400">暂无登录记录</div>
                        ) : null}
                        {sessions.map((session) => {
                            const deviceLabel = session.deviceName || session.deviceId || "未知设备";
                            const meta = [session.ip || "", session.lastSeenAt ? dayjs(session.lastSeenAt).format("YYYY-MM-DD HH:mm") : ""].filter(Boolean).join(" · ");
                            return (
                                <SecurityRow
                                    key={session.id}
                                    label={session.current ? `${deviceLabel}（当前设备）` : deviceLabel}
                                    value={meta || "—"}
                                    actionLabel="下线"
                                    danger
                                    onAction={() => void revokeSession(session)}
                                />
                            );
                        })}
                    </Spin>
                </div>
            ) : null}

            <Modal
                title={hasPassword ? "修改密码" : "设置密码"}
                open={activeModal === "password"}
                onCancel={closeModal}
                footer={null}
                destroyOnHidden
            >
                <Form form={passwordForm} layout="vertical" onFinish={submitPassword} className="pt-2">
                    {hasPassword ? (
                        <Form.Item name="currentPassword" label="当前密码" rules={[{ required: true, message: "请输入当前密码" }]}>
                            <Input.Password autoComplete="current-password" />
                        </Form.Item>
                    ) : null}
                    <Form.Item name="password" label="新密码" rules={[{ required: true, message: "请输入新密码" }]}>
                        <Input.Password autoComplete="new-password" />
                    </Form.Item>
                    <Form.Item name="confirmPassword" label="确认新密码" rules={[{ required: true, message: "请再次输入新密码" }]}>
                        <Input.Password autoComplete="new-password" />
                    </Form.Item>
                    <div className="flex justify-end gap-2">
                        <Button onClick={closeModal}>取消</Button>
                        <Button type="primary" htmlType="submit" loading={passwordSubmitting}>
                            保存
                        </Button>
                    </div>
                </Form>
            </Modal>

            <Modal
                title={hasPhone ? "更换手机号" : "绑定手机号"}
                open={activeModal === "phone"}
                onCancel={closeModal}
                footer={null}
                destroyOnHidden
            >
                <Form form={bindForm} layout="vertical" onFinish={submitBind} className="pt-2">
                    {hasPhone ? (
                        <Form.Item name="oldCode" label={`原手机验证码（${user?.phoneMasked}）`} rules={[{ required: true, len: 6, message: "请输入 6 位验证码" }]}>
                            <Input
                                maxLength={6}
                                inputMode="numeric"
                                suffix={
                                    <Button type="link" className="!px-0" disabled={boundCooldown.disabled} onClick={() => void openCaptcha("bound-reset", "reset")}>
                                        {boundCooldown.disabled ? `重新发送 (${boundCooldown.seconds}s)` : "发送验证码"}
                                    </Button>
                                }
                            />
                        </Form.Item>
                    ) : null}
                    <Form.Item name="newPhone" label="新手机号" rules={[{ required: true, message: "请输入新手机号" }]}>
                        <Input prefix={<MobileOutlined />} inputMode="numeric" onChange={(event) => (event.target.value = formatPhoneInput(event.target.value))} />
                    </Form.Item>
                    <Form.Item name="newCode" label="新手机验证码" rules={[{ required: true, len: 6, message: "请输入 6 位验证码" }]}>
                        <Input
                            maxLength={6}
                            inputMode="numeric"
                            suffix={
                                <Button type="link" className="!px-0" disabled={bindCooldown.disabled} onClick={() => void openCaptcha("bind-new", "bind", bindForm.getFieldValue("newPhone"))}>
                                    {bindCooldown.disabled ? `重新发送 (${bindCooldown.seconds}s)` : "发送验证码"}
                                </Button>
                            }
                        />
                    </Form.Item>
                    <div className="flex justify-end gap-2">
                        <Button onClick={closeModal}>取消</Button>
                        <Button type="primary" htmlType="submit" loading={bindSubmitting}>
                            {hasPhone ? "确认更换" : "确认绑定"}
                        </Button>
                    </div>
                </Form>
            </Modal>

            <Modal title="注销账号" open={activeModal === "delete"} onCancel={closeModal} footer={null} destroyOnHidden>
                <Form form={deleteForm} layout="vertical" onFinish={submitDelete} className="pt-2">
                    <Typography.Paragraph type="secondary">将向 {user?.phoneMasked} 发送验证码以确认注销。此操作不可恢复。</Typography.Paragraph>
                    <Form.Item name="code" label="短信验证码" rules={[{ required: true, len: 6, message: "请输入验证码" }]}>
                        <Input
                            maxLength={6}
                            inputMode="numeric"
                            suffix={
                                <Button type="link" className="!px-0" disabled={boundCooldown.disabled} onClick={() => void openCaptcha("bound-reset", "reset")}>
                                    {boundCooldown.disabled ? `重新发送 (${boundCooldown.seconds}s)` : "发送验证码"}
                                </Button>
                            }
                        />
                    </Form.Item>
                    <div className="flex justify-end gap-2">
                        <Button onClick={closeModal}>取消</Button>
                        <Button danger htmlType="submit" loading={deleteSubmitting}>
                            注销账号
                        </Button>
                    </div>
                </Form>
            </Modal>

            <SmsCaptchaModal
                open={captchaOpen}
                captchaImage={captchaImage}
                captchaCode={captchaCode}
                onCaptchaCodeChange={setCaptchaCode}
                onCancel={() => setCaptchaOpen(false)}
                onConfirm={() => void confirmSendSms()}
            />
        </Flex>
    );
}
