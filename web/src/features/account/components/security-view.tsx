import { Monitor, RefreshCw, Smartphone } from "lucide-react";
import { App, Avatar, Button, Form, Input, Modal, Spin, Typography } from "antd";
import dayjs from "dayjs";
import { useNavigate } from "react-router";
import { useCallback, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { getDeviceId } from "@/shared/lib/device-id";
import { SmsCaptchaModal } from "@/features/auth";
import { useSmsCooldown } from "@/features/auth";
import { formatPhoneInput, normalizePhoneDigits } from "@/shared/lib/phone-format";
import { bindPhone, deleteAccount, fetchAuthSessions, fetchCaptcha, fetchCurrentUser, getAuthUserDisplayName, revokeAuthSession, sendBoundSmsCode, sendSmsCode, setupPassword, updateProfile, type AuthSessionDevice, type AuthUser, type SmsScene } from "@/shared/api/auth";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

import { SecurityRow } from "./security-row";

type CaptchaTarget = "bound" | "bind-new";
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
    const token = useUserStore((state) => state.user?.id ?? "");
    const user = useUserStore((state) => state.user);
    const smsEnabled = useConfigStore((state) => state.publicSettings?.auth?.sms?.enabled === true);
    const setSession = useUserStore((state) => state.setSession);
    const refreshUserSession = useUserStore((state) => state.refreshUserSession);
    const clearSession = useUserStore((state) => state.clearSession);

    const [passwordForm] = Form.useForm();
    const [bindForm] = Form.useForm();
    const [deleteForm] = Form.useForm();

    const [activeModal, setActiveModal] = useState<SecurityModal>(null);
    const [editingDisplayName, setEditingDisplayName] = useState(false);
    const [displayNameDraft, setDisplayNameDraft] = useState("");
    const [profileSubmitting, setProfileSubmitting] = useState(false);
    const [passwordSubmitting, setPasswordSubmitting] = useState(false);
    const [bindSubmitting, setBindSubmitting] = useState(false);
    const [deleteSubmitting, setDeleteSubmitting] = useState(false);

    const [captchaOpen, setCaptchaOpen] = useState(false);
    const [captchaTarget, setCaptchaTarget] = useState<CaptchaTarget>("bound");
    const [captchaScene, setCaptchaScene] = useState<SmsScene>("rebind_old");
    const [captchaId, setCaptchaId] = useState("");
    const [captchaImage, setCaptchaImage] = useState("");
    const [captchaCode, setCaptchaCode] = useState("");
    const [pendingPhone, setPendingPhone] = useState("");

    const bindPhoneWatch = Form.useWatch("newPhone", bindForm) || "";
    const boundCooldownKey = user?.phoneMasked || "__bound__";
    const rebindOldCooldown = useSmsCooldown("rebind_old", boundCooldownKey);
    const deleteAccountCooldown = useSmsCooldown("delete_account", boundCooldownKey);
    const bindCooldown = useSmsCooldown("bind", bindPhoneWatch);

    const sessionsQuery = useQuery({
        queryKey: ["auth", "sessions", token],
        queryFn: () => fetchAuthSessions(),
        enabled: Boolean(token),
    });

    const reloadUser = useCallback(async () => {
        if (!token) return;
        const next = await fetchCurrentUser();
        setSession(next);
    }, [setSession, token]);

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
                const result = await sendBoundSmsCode({
                    scene: captchaScene,
                    captchaId,
                    captchaCode,
                    deviceId: getDeviceId(),
                });
                if (captchaScene === "delete_account") {
                    deleteAccountCooldown.start(result.retryAfterSeconds);
                } else {
                    rebindOldCooldown.start(result.retryAfterSeconds);
                }
            }
            setCaptchaOpen(false);
            message.success("验证码已发送");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "发送失败");
            try {
                const result = await fetchCaptcha(captchaScene);
                setCaptchaId(result.id);
                setCaptchaImage(result.image);
                setCaptchaCode("");
            } catch {
                // 刷新图形验证码失败时吞掉二次异常，避免触发 unhandled rejection。
            }
        }
    };

    const submitPassword = async (values: { password: string; confirmPassword: string; currentPassword?: string }) => {
        if (values.password !== values.confirmPassword) {
            message.error("两次输入的密码不一致");
            return;
        }
        setPasswordSubmitting(true);
        try {
            await setupPassword(values);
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
            await bindPhone({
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

    const applyUpdatedProfile = useCallback(
        (next: AuthUser) => {
            if (typeof refreshUserSession === "function") {
                refreshUserSession(next);
                return;
            }
            setSession(next);
        },
        [refreshUserSession, setSession],
    );

    const startEditDisplayName = () => {
        setDisplayNameDraft(getAuthUserDisplayName(user));
        setEditingDisplayName(true);
    };

    const submitDisplayName = async () => {
        const trimmed = displayNameDraft.trim();
        const runeLength = Array.from(trimmed).length;
        if (runeLength < 1 || runeLength > 32) {
            message.error("昵称长度需为 1～32 个字符");
            return;
        }
        setProfileSubmitting(true);
        try {
            const updated = await updateProfile({ displayName: trimmed });
            applyUpdatedProfile(updated);
            setEditingDisplayName(false);
            message.success("昵称已更新");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setProfileSubmitting(false);
        }
    };

    const submitDelete = async (values: { code?: string; password?: string }) => {
        const currentHasPhone = Boolean(user?.phoneMasked);
        modal.confirm({
            title: "确认注销账号？",
            content: currentHasPhone ? "注销后将无法登录，手机号将被释放。此操作不可恢复。" : "注销后将无法登录。此操作不可恢复。",
            okText: "确认注销",
            okButtonProps: { danger: true },
            onOk: async () => {
                setDeleteSubmitting(true);
                try {
                    await deleteAccount(currentHasPhone ? { code: values.code } : { password: values.password });
                    message.success("账号已注销");
                    try {
                        await clearSession();
                    } catch {
                        // clearSession 已在 finally 中无条件清空本地会话。
                    } finally {
                        navigate("/login", { replace: true });
                    }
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
            await revokeAuthSession(session.id);
            message.success(session.current ? "当前设备已下线，请重新登录" : "设备已下线");
            if (session.current) {
                try {
                    await clearSession();
                } catch {
                    // clearSession 已在 finally 中无条件清空本地会话。
                } finally {
                    navigate("/login", { replace: true });
                }
                return;
            }
            await queryClient.invalidateQueries({ queryKey: ["auth", "sessions"] });
        } catch (error) {
            message.error(error instanceof Error ? error.message : "操作失败");
        }
    };

    const hasPhone = Boolean(user?.phoneMasked);
    const hasPassword = Boolean(user?.hasPassword);
    const canDeleteBySms = hasPhone && smsEnabled;
    const canDeleteByPassword = !hasPhone && hasPassword;
    const canDelete = canDeleteBySms || canDeleteByPassword;
    const displayNameValue = getAuthUserDisplayName(user);
    const avatarUrl = user?.avatarUrl?.trim();
    const avatarText = (displayNameValue.trim()[0] || "U").toUpperCase();
    const isAdmin = user?.role === "admin";
    const rawGroupLabel = user?.userGroup?.badgeLabel?.trim() || user?.userGroup?.name?.trim() || "";
    const showGroupBadge = Boolean(rawGroupLabel && user?.userGroup?.code !== "default" && rawGroupLabel !== "默认组");
    const joinedDate = user?.createdAt && !Number.isNaN(new Date(user.createdAt).getTime()) ? new Date(user.createdAt).toISOString().slice(0, 10) : "";
    const sessions = sessionsQuery.data || [];
    return (
        <div className="space-y-6">
            {showAccount ? (
                <section>
                    <div className="mb-2 px-1 text-xs font-medium text-zinc-500 dark:text-zinc-400">资料与凭据</div>
                    <div className="divide-y divide-zinc-200/60 overflow-hidden rounded-xl border border-zinc-200/75 bg-zinc-50/55 dark:divide-zinc-800/70 dark:border-zinc-800/80 dark:bg-zinc-900/45">
                        {editingDisplayName ? (
                            <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5">
                                <div className="flex min-w-0 flex-1 items-center gap-3.5">
                                    <Avatar
                                        size={42}
                                        src={avatarUrl ? <img src={avatarUrl} alt={displayNameValue} referrerPolicy="no-referrer" /> : undefined}
                                        className="!flex shrink-0 !items-center !justify-center border border-zinc-200 bg-white text-sm font-semibold text-zinc-900 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-100"
                                    >
                                        {avatarText}
                                    </Avatar>
                                    <div className="min-w-0 flex-1">
                                        <div className="text-xs font-medium text-zinc-500 dark:text-zinc-400">修改昵称</div>
                                        <div className="mt-1.5 max-w-xs">
                                            <Input
                                                aria-label="展示昵称"
                                                value={displayNameDraft}
                                                maxLength={32}
                                                placeholder="输入 1～32 个字符的展示昵称"
                                                onChange={(event) => setDisplayNameDraft(event.target.value)}
                                                onPressEnter={() => void submitDisplayName()}
                                                className="!h-8 !rounded-lg !bg-white dark:!bg-zinc-950"
                                            />
                                        </div>
                                    </div>
                                </div>
                                <div className="flex shrink-0 items-center gap-2">
                                    <Button size="small" onClick={() => setEditingDisplayName(false)} disabled={profileSubmitting}>
                                        取消
                                    </Button>
                                    <Button size="small" type="primary" loading={profileSubmitting} onClick={() => void submitDisplayName()}>
                                        保存
                                    </Button>
                                </div>
                            </div>
                        ) : (
                            <div className="flex items-center justify-between gap-4 px-4 py-3.5">
                                <div className="flex min-w-0 flex-1 items-center gap-3.5">
                                    <Avatar
                                        size={42}
                                        src={avatarUrl ? <img src={avatarUrl} alt={displayNameValue} referrerPolicy="no-referrer" /> : undefined}
                                        className="!flex shrink-0 !items-center !justify-center border border-zinc-200 bg-white text-sm font-semibold text-zinc-900 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-100"
                                    >
                                        {avatarText}
                                    </Avatar>
                                    <div className="min-w-0 flex-1">
                                        <div className="flex flex-wrap items-center gap-2">
                                            <span className="truncate text-sm font-semibold text-zinc-950 dark:text-zinc-50">
                                                {displayNameValue || "-"}
                                            </span>
                                            {isAdmin ? (
                                                <span className="rounded bg-zinc-900 px-1.5 py-0.5 text-[10px] font-medium leading-none text-white dark:bg-zinc-100 dark:text-zinc-900">
                                                    管理员
                                                </span>
                                            ) : null}
                                            {showGroupBadge ? (
                                                <span className="rounded border border-zinc-200 bg-white px-1.5 py-0.5 text-[10px] font-medium leading-none text-zinc-600 dark:border-zinc-700 dark:bg-zinc-800 dark:text-zinc-300">
                                                    {rawGroupLabel}
                                                </span>
                                            ) : null}
                                        </div>
                                        <div className="mt-0.5 truncate text-xs text-zinc-500 dark:text-zinc-400">展示昵称</div>
                                    </div>
                                </div>
                                <button
                                    type="button"
                                    onClick={startEditDisplayName}
                                    className="shrink-0 cursor-pointer !bg-transparent px-1 py-0.5 text-xs font-medium !text-zinc-600 transition-colors hover:!text-zinc-950 dark:!text-zinc-400 dark:hover:!text-zinc-100"
                                >
                                    修改
                                </button>
                            </div>
                        )}
                        <SecurityRow
                            label="登录账号"
                            value={user?.username || "-"}
                            monoValue
                            metaRight={<span className="text-xs text-zinc-400 dark:text-zinc-500">唯一标识</span>}
                        />
                        {joinedDate ? <SecurityRow label="注册时间" value={joinedDate} monoValue /> : null}
                        <SecurityRow
                            label="登录密码"
                            value={hasPassword ? "支持账号与密码登录" : "设置后可使用账号密码登录"}
                            badge={
                                <span
                                    className={
                                        hasPassword
                                            ? "inline-flex items-center gap-1 text-xs text-emerald-600 dark:text-emerald-400"
                                            : "text-xs text-zinc-400 dark:text-zinc-500"
                                    }
                                >
                                    {hasPassword ? <span className="size-1.5 rounded-full bg-emerald-500" /> : null}
                                    {hasPassword ? "已设置" : "未设置"}
                                </span>
                            }
                            actionLabel={hasPassword ? "修改" : "设置"}
                            onAction={() => {
                                passwordForm.resetFields();
                                setActiveModal("password");
                            }}
                        />
                        <SecurityRow
                            label="手机号"
                            value={
                                hasPhone
                                    ? smsEnabled
                                        ? user?.phoneMasked || ""
                                        : `${user?.phoneMasked || ""}（当前未启用短信服务）`
                                    : smsEnabled
                                      ? "未绑定"
                                      : "未绑定（当前未启用短信服务）"
                            }
                            monoValue={hasPhone && smsEnabled}
                            actionLabel={hasPhone ? "更换" : "绑定"}
                            disabled={!smsEnabled}
                            onAction={() => {
                                if (!smsEnabled) return;
                                bindForm.resetFields();
                                setActiveModal("phone");
                            }}
                        />
                    </div>
                </section>
            ) : null}

            {showSessions ? (
                <section>
                    <div className="mb-2 flex items-center justify-between px-1">
                        <span className="text-xs font-medium text-zinc-500 dark:text-zinc-400">登录记录</span>
                        <button
                            type="button"
                            onClick={() => void sessionsQuery.refetch()}
                            className="inline-flex items-center gap-1 text-xs !text-zinc-500 transition-colors hover:!text-zinc-950 dark:!text-zinc-400 dark:hover:!text-zinc-100"
                        >
                            <RefreshCw className={`size-3 ${sessionsQuery.isFetching ? "animate-spin" : ""}`} />
                            刷新
                        </button>
                    </div>
                    <div className="overflow-hidden rounded-xl border border-zinc-200/75 bg-zinc-50/55 dark:border-zinc-800/80 dark:bg-zinc-900/45">
                        <Spin spinning={sessionsQuery.isLoading}>
                            {sessionsQuery.isError ? (
                                <div className="flex items-center justify-between gap-3 px-4 py-4 text-sm text-red-500">
                                    <span>
                                        {sessionsQuery.error instanceof Error && sessionsQuery.error.message
                                            ? `登录记录加载失败：${sessionsQuery.error.message}`
                                            : "登录记录加载失败"}
                                    </span>
                                    <Button size="small" onClick={() => void sessionsQuery.refetch()}>
                                        重试
                                    </Button>
                                </div>
                            ) : sessions.length === 0 && !sessionsQuery.isLoading ? (
                                <div className="px-4 py-6 text-center text-xs text-zinc-400 dark:text-zinc-500">暂无登录记录</div>
                            ) : null}
                            {!sessionsQuery.isError && sessions.length > 0 ? (
                                <div className="divide-y divide-zinc-200/60 dark:divide-zinc-800/70">
                                    {sessions.map((session) => {
                                        const deviceLabel = session.deviceName || session.deviceId || "未知设备";
                                        const isMobile = /iphone|ipad|android|mobile/i.test(deviceLabel);
                                        const meta = [
                                            session.ip ? `IP ${session.ip}` : "",
                                            session.lastSeenAt ? `最近活跃 ${dayjs(session.lastSeenAt).format("YYYY-MM-DD HH:mm")}` : "",
                                        ]
                                            .filter(Boolean)
                                            .join(" · ");
                                        return (
                                            <SecurityRow
                                                key={session.id}
                                                icon={isMobile ? <Smartphone className="size-4" /> : <Monitor className="size-4" />}
                                                label={session.current ? `${deviceLabel}（当前设备）` : deviceLabel}
                                                badge={
                                                    session.current ? (
                                                        <span className="inline-flex items-center gap-1 text-xs text-emerald-600 dark:text-emerald-400">
                                                            <span className="size-1.5 rounded-full bg-emerald-500" />
                                                            在线
                                                        </span>
                                                    ) : null
                                                }
                                                value={meta || "—"}
                                                monoValue
                                                actionLabel="下线"
                                                danger
                                                onAction={() => void revokeSession(session)}
                                            />
                                        );
                                    })}
                                </div>
                            ) : null}
                        </Spin>
                    </div>
                </section>
            ) : null}

            {showAccount ? (
                <section>
                    <div className="mb-2 px-1 text-xs font-medium text-red-600/80 dark:text-red-400/80">危险操作</div>
                    <div className="overflow-hidden rounded-xl border border-red-200/70 bg-red-50/30 dark:border-red-900/50 dark:bg-red-950/15">
                        <SecurityRow
                            label="注销账号"
                            value={
                                canDeleteBySms
                                    ? "注销后将永久清空当前账号与关联数据，且不可恢复"
                                    : canDeleteByPassword
                                      ? "未绑定手机号，可使用当前密码验证注销，注销后不可恢复"
                                      : hasPhone && !smsEnabled
                                        ? "当前未启用短信服务，暂无法通过短信验证码注销，请联系管理员"
                                        : smsEnabled
                                          ? "请先设置登录密码或绑定手机号后再申请注销"
                                          : "请先设置登录密码后再申请注销"
                            }
                            actionLabel="注销"
                            danger
                            disabled={!canDelete}
                            onAction={() => {
                                if (!canDelete) return;
                                deleteForm.resetFields();
                                setActiveModal("delete");
                            }}
                        />
                    </div>
                </section>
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
                                    <Button type="link" className="!px-0" disabled={rebindOldCooldown.disabled} onClick={() => void openCaptcha("bound", "rebind_old")}>
                                        {rebindOldCooldown.disabled ? `重新发送 (${rebindOldCooldown.seconds}s)` : "发送验证码"}
                                    </Button>
                                }
                            />
                        </Form.Item>
                    ) : null}
                    <Form.Item name="newPhone" label="新手机号" rules={[{ required: true, message: "请输入新手机号" }]}>
                        <Input prefix={<Smartphone size={14} />} inputMode="numeric" onChange={(event) => (event.target.value = formatPhoneInput(event.target.value))} />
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
                    {hasPhone ? (
                        <>
                            <Typography.Paragraph type="secondary">将向 {user?.phoneMasked} 发送验证码以确认注销。此操作不可恢复。</Typography.Paragraph>
                            <Form.Item name="code" label="短信验证码" rules={[{ required: true, len: 6, message: "请输入验证码" }]}>
                                <Input
                                    maxLength={6}
                                    inputMode="numeric"
                                    suffix={
                                        <Button type="link" className="!px-0" disabled={deleteAccountCooldown.disabled} onClick={() => void openCaptcha("bound", "delete_account")}>
                                            {deleteAccountCooldown.disabled ? `重新发送 (${deleteAccountCooldown.seconds}s)` : "发送验证码"}
                                        </Button>
                                    }
                                />
                            </Form.Item>
                        </>
                    ) : (
                        <>
                            <Typography.Paragraph type="secondary">当前账号未绑定手机号，请输入当前登录密码以确认注销。此操作不可恢复。</Typography.Paragraph>
                            <Form.Item name="password" label="当前密码" rules={[{ required: true, message: "请输入当前密码" }]}>
                                <Input.Password autoComplete="current-password" placeholder="请输入当前密码" />
                            </Form.Item>
                        </>
                    )}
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
        </div>
    );
}
