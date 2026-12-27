import { App, Button, Form, Input, InputNumber, Skeleton, Switch } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, MessageSquare, RefreshCw, ScrollText } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { emptySmsAuth } from "@/features/admin/components/admin-settings/sms-auth-defaults";
import { normalizeBasicSettings } from "@/features/admin/components/admin-settings/settings-normalize";
import {
    adminSettingsQueryKeys,
    fetchAdminBasicSettings,
    saveAdminBasicSettings,
    type AdminBasicSettingsPayload,
} from "@/features/admin";
import { queryErrorMessage } from "@/shared/api/client";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { AllowRegisterSection, LegalLinksSection, StatusBadge, SystemSettingsCommandBar } from "./system-settings-parts";

import { SmsSettingsSection } from "./sms/sms-settings-section";
import { useSmsSettings } from "./sms/use-sms-settings";
import "./access-settings.css";

type SavingKey =
    | "allowRegister"
    | "termsUrl"
    | "privacyUrl"
    | "cleanupEnabled"
    | "retentionDays"
    | "cron"
    | null;

export function SystemSettingsView() {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.user?.id ?? "");
    const queryClient = useQueryClient();
    const [savingKey, setSavingKey] = useState<SavingKey>(null);
    const [saveError, setSaveError] = useState("");
    const [termsUrlDraft, setTermsUrlDraft] = useState<string | null>(null);
    const [privacyUrlDraft, setPrivacyUrlDraft] = useState<string | null>(null);
    const [retentionDaysDraft, setRetentionDaysDraft] = useState<number | null>(null);
    const [cronDraft, setCronDraft] = useState<string | null>(null);
    const busy = savingKey !== null;

    const basicQuery = useQuery({
        queryKey: adminSettingsQueryKeys.basic(token),
        queryFn: ({ signal }) => fetchAdminBasicSettings(signal),
        enabled: Boolean(token),
    });

    const sms = useSmsSettings({ token });

    const savedBasic = useMemo(
        () => (basicQuery.data ? normalizeBasicSettings(basicQuery.data) : null),
        [basicQuery.data],
    );

    const loadError = basicQuery.isError
        ? queryErrorMessage(basicQuery.error, "读取登录与注册配置失败")
        : sms.loadError;

    const loading = basicQuery.isPending;
    const refreshing = (basicQuery.isFetching && !basicQuery.isPending) || sms.isLoading;

    const load = useCallback(
        async (announce = false) => {
            if (!token) return;
            const [basicRes, smsRes] = await Promise.all([basicQuery.refetch(), sms.refetch()]);
            if (basicRes.isSuccess && smsRes.isSuccess) {
                setTermsUrlDraft(null);
                setPrivacyUrlDraft(null);
                setRetentionDaysDraft(null);
                setCronDraft(null);
                setSaveError("");
                if (announce) message.success("已重新读取当前登录与注册配置");
            } else {
                const err = basicRes.error || smsRes.error;
                message.error(err instanceof Error ? err.message : "读取登录与注册配置失败");
            }
        },
        [basicQuery, message, sms, token],
    );

    const saveMutation = useMutation({
        mutationFn: (next: AdminBasicSettingsPayload) =>
            saveAdminBasicSettings({
                auth: next.auth,
                apiLog: next.apiLog,
            }),
        onSuccess: async (saved) => {
            const normalized = normalizeBasicSettings(saved);
            queryClient.setQueryData(adminSettingsQueryKeys.basic(token), normalized);
            setTermsUrlDraft(null);
            setPrivacyUrlDraft(null);
            setRetentionDaysDraft(null);
            setCronDraft(null);
            void queryClient.invalidateQueries({ queryKey: adminSettingsQueryKeys.basic(token) });
            await useConfigStore
                .getState()
                .loadPublicSettings()
                .catch(() => undefined);
        },
        onError: (error) => {
            const errorMessage = error instanceof Error ? error.message : "保存失败";
            setSaveError(`${errorMessage}。已恢复修改前状态。`);
            setTermsUrlDraft(null);
            setPrivacyUrlDraft(null);
            setRetentionDaysDraft(null);
            setCronDraft(null);
            message.error(errorMessage);
        },
    });

    const basic = saveMutation.isPending && saveMutation.variables ? saveMutation.variables : savedBasic;
    const termsUrl = termsUrlDraft ?? basic?.auth.legal.termsUrl ?? "";
    const privacyUrl = privacyUrlDraft ?? basic?.auth.legal.privacyUrl ?? "";
    const retentionDays = retentionDaysDraft ?? (Number(basic?.apiLog.cleanup.retentionDays) || 14);
    const cron = cronDraft ?? (basic?.apiLog.cleanup.cron || "0 3 * * *");

    const persist = async (key: Exclude<SavingKey, null>, next: AdminBasicSettingsPayload, successMessage: string) => {
        if (!token || !basic || busy) return;
        setSavingKey(key);
        setSaveError("");
        try {
            await saveMutation.mutateAsync(next);
            message.success(successMessage);
        } catch {
            // onError 已回滚并展示错误。
        } finally {
            setSavingKey(null);
        }
    };

    const patchAuth = (patch: Partial<AdminBasicSettingsPayload["auth"]>) => {
        if (!basic) return null;
        return {
            ...basic,
            auth: {
                ...basic.auth,
                ...patch,
                legal: {
                    ...basic.auth.legal,
                    ...(patch.legal || {}),
                },
            },
        };
    };

    const patchApiLog = (patch: {
        cleanup?: Partial<AdminBasicSettingsPayload["apiLog"]["cleanup"]>;
    }) => {
        if (!basic) return null;
        return {
            ...basic,
            apiLog: {
                ...basic.apiLog,
                ...patch,
                cleanup: {
                    ...basic.apiLog.cleanup,
                    ...(patch.cleanup || {}),
                },
            },
        };
    };

    if (loading && !basic) {
        return (
            <div className="aas" aria-label="正在读取登录与注册配置" role="status">
                <Skeleton active paragraph={{ rows: 6 }} />
            </div>
        );
    }

    if (!basic) {
        return (
            <div className="aas">
                <div className="aas-inline-alert" role="alert">
                    <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
                    <div style={{ flex: 1 }}>
                        <strong>无法读取登录与注册配置</strong>
                        <div>{loadError || "当前没有可显示的配置，请稍后重试。"}</div>
                    </div>
                    <Button icon={<RefreshCw className="size-4" />} loading={refreshing} onClick={() => void load(true)}>
                        重新读取
                    </Button>
                </div>
            </div>
        );
    }

    return (
        <SystemSettingsLoaded
            basic={basic}
            sms={sms}
            loadError={loadError}
            saveError={saveError}
            refreshing={refreshing}
            busy={busy}
            savingKey={savingKey}
            termsUrl={termsUrl}
            privacyUrl={privacyUrl}
            retentionDays={retentionDays}
            cron={cron}
            setTermsUrl={setTermsUrlDraft}
            setPrivacyUrl={setPrivacyUrlDraft}
            setRetentionDays={setRetentionDaysDraft}
            setCron={setCronDraft}
            persist={persist}
            patchAuth={patchAuth}
            patchApiLog={patchApiLog}
            onRefresh={() => void load(true)}
        />
    );
}

type LoadedProps = {
    basic: AdminBasicSettingsPayload;
    sms: ReturnType<typeof useSmsSettings>;
    loadError: string;
    saveError: string;
    refreshing: boolean;
    busy: boolean;
    savingKey: SavingKey;
    termsUrl: string;
    privacyUrl: string;
    retentionDays: number;
    cron: string;
    setTermsUrl: (value: string) => void;
    setPrivacyUrl: (value: string) => void;
    setRetentionDays: (value: number) => void;
    setCron: (value: string) => void;
    persist: (key: Exclude<SavingKey, null>, next: AdminBasicSettingsPayload, successMessage: string) => Promise<void>;
    patchAuth: (patch: Partial<AdminBasicSettingsPayload["auth"]>) => AdminBasicSettingsPayload | null;
    patchApiLog: (patch: {
        cleanup?: Partial<AdminBasicSettingsPayload["apiLog"]["cleanup"]>;
    }) => AdminBasicSettingsPayload | null;
    onRefresh: () => void;
};

function SystemSettingsLoaded({
    basic,
    sms,
    loadError,
    saveError,
    refreshing,
    busy,
    savingKey,
    termsUrl,
    privacyUrl,
    retentionDays,
    cron,
    setTermsUrl,
    setPrivacyUrl,
    setRetentionDays,
    setCron,
    persist,
    patchAuth,
    patchApiLog,
    onRefresh,
}: LoadedProps) {
    const smsSaveTimerRef = useRef<number | null>(null);
    const smsSaveRef = useRef(sms.save);
    smsSaveRef.current = sms.save;
    const allowRegister = basic.auth.allowRegister !== false;
    // 状态栏直接以独立 sms 子域状态为准，避免关闭短信后被旧 basic 缓存回退为已开启。
    const smsEnabled = sms.enabled;
    const anyBusy = busy || sms.isSaving;

    useEffect(() => {
        return () => {
            if (smsSaveTimerRef.current !== null) {
                window.clearTimeout(smsSaveTimerRef.current);
            }
        };
    }, []);

    useEffect(() => {
        if (typeof window === "undefined" || window.location.hash !== "#aas-sms") return;
        window.requestAnimationFrame(() => {
            document.getElementById("aas-sms")?.scrollIntoView({ behavior: "smooth", block: "start" });
        });
    }, []);

    const flushSmsSave = useCallback(() => {
        if (smsSaveTimerRef.current !== null) {
            window.clearTimeout(smsSaveTimerRef.current);
            smsSaveTimerRef.current = null;
        }
        void smsSaveRef.current("visual");
    }, []);

    const scheduleSmsSave = useCallback(() => {
        if (smsSaveTimerRef.current !== null) {
            window.clearTimeout(smsSaveTimerRef.current);
        }
        smsSaveTimerRef.current = window.setTimeout(() => {
            smsSaveTimerRef.current = null;
            void smsSaveRef.current("visual");
        }, 450);
    }, []);

    const handleSmsValuesChange = useCallback(
        (changed: Record<string, unknown>) => {
            if ("enabled" in changed) {
                flushSmsSave();
                return;
            }
            scheduleSmsSave();
        },
        [flushSmsSave, scheduleSmsSave],
    );

    return (
        <div className="aas" aria-label="登录与注册设置">
            <SystemSettingsCommandBar
                anyBusy={anyBusy}
                refreshing={refreshing}
                allowRegister={allowRegister}
                smsEnabled={smsEnabled}
                cleanupEnabled={Boolean(basic.apiLog.cleanup.enabled)}
                loadError={loadError}
                saveError={saveError}
                onRefresh={onRefresh}
            />

            <AllowRegisterSection
                allowRegister={allowRegister}
                saving={savingKey === "allowRegister"}
                disabled={anyBusy || refreshing}
                onToggle={(checked) => {
                    const next = patchAuth({ allowRegister: checked });
                    if (!next) return;
                    void persist("allowRegister", next, checked ? "已开放新用户注册" : "已关闭新用户注册");
                }}
            />

            <LegalLinksSection
                termsUrl={termsUrl}
                privacyUrl={privacyUrl}
                disabled={anyBusy || refreshing}
                onTermsChange={setTermsUrl}
                onPrivacyChange={setPrivacyUrl}
                onTermsBlur={() => {
                    const value = termsUrl.trim();
                    if (value === (basic.auth.legal.termsUrl || "")) return;
                    const next = patchAuth({ legal: { ...basic.auth.legal, termsUrl: value } });
                    if (!next) return;
                    void persist("termsUrl", next, "用户协议链接已保存");
                }}
                onPrivacyBlur={() => {
                    const value = privacyUrl.trim();
                    if (value === (basic.auth.legal.privacyUrl || "")) return;
                    const next = patchAuth({ legal: { ...basic.auth.legal, privacyUrl: value } });
                    if (!next) return;
                    void persist("privacyUrl", next, "隐私政策链接已保存");
                }}
            />

            <section className="aas-section" aria-labelledby="aas-sms" id="aas-sms">
                <Form
                    form={sms.smsForm}
                    layout="vertical"
                    requiredMark={false}
                    initialValues={{ enabled: false, sms: emptySmsAuth() }}
                    disabled={refreshing}
                    onValuesChange={handleSmsValuesChange}
                >
                    <header className="aas-section-header">
                        <span className="aas-section-icon">
                            <MessageSquare className="size-4" aria-hidden="true" />
                        </span>
                        <div className="aas-section-copy">
                            <h2 id="aas-sms-title">3. 短信登录</h2>
                            <p>发送策略、厂商凭据与限流黑名单；关闭后前端隐藏短信入口。右侧开关切换即保存，其余字段短时防抖写入。</p>
                        </div>
                        <div className="aas-section-control">
                            <Form.Item name="enabled" valuePropName="checked" className="!mb-0">
                                <Switch
                                    checkedChildren="已开启"
                                    unCheckedChildren="已关闭"
                                    disabled={anyBusy || refreshing}
                                    loading={sms.isSaving}
                                    aria-label="短信登录，切换后立即生效"
                                />
                            </Form.Item>
                        </div>
                    </header>
                    <div className="aas-fields">
                        <SmsSettingsSection embedded onRequestSave={flushSmsSave} />
                    </div>
                </Form>
            </section>

            <section className="aas-section" aria-labelledby="aas-ailog">
                <header className="aas-section-header">
                    <span className="aas-section-icon">
                        <ScrollText className="size-4" aria-hidden="true" />
                    </span>
                    <div className="aas-section-copy">
                        <h2 id="aas-ailog">4. 请求日志自动清理</h2>
                        <p>控制请求明细（api_call_logs）自动清理策略，保留天数与 Cron 失焦后保存。</p>
                    </div>
                    <StatusBadge label={basic.apiLog.cleanup.enabled ? "清理已开启" : "清理已关闭"} tone={basic.apiLog.cleanup.enabled ? "success" : "neutral"} />
                </header>
                <div className="aas-policy">
                    <div className="aas-policy-main">
                        <div className="aas-policy-copy">
                            <div className="aas-policy-title">
                                <strong>开启自动清理</strong>
                                <StatusBadge label="切换即保存" tone="info" />
                            </div>
                            <p>日志写入数据库 api_call_logs，按策略清理历史记录。</p>
                        </div>
                    </div>
                    <div className="aas-policy-control">
                        <Switch
                            checked={basic.apiLog.cleanup.enabled === true}
                            loading={savingKey === "cleanupEnabled"}
                            disabled={anyBusy || refreshing}
                            onChange={(checked) => {
                                const next = patchApiLog({ cleanup: { enabled: checked } });
                                if (!next) return;
                                void persist("cleanupEnabled", next, checked ? "已开启日志自动清理" : "已关闭日志自动清理");
                            }}
                        />
                    </div>
                </div>
                <div className="aas-fields">
                    <div className="aas-field-grid">
                        <div className="aas-field">
                            <label htmlFor="aas-retention-days">保留天数</label>
                            <InputNumber
                                id="aas-retention-days"
                                min={1}
                                precision={0}
                                value={retentionDays}
                                disabled={anyBusy || refreshing}
                                onChange={(value) => setRetentionDays(Number(value) || 14)}
                                onBlur={() => {
                                    const value = Math.max(1, Math.floor(retentionDays || 14));
                                    if (value === Number(basic.apiLog.cleanup.retentionDays)) return;
                                    const next = patchApiLog({ cleanup: { retentionDays: value } });
                                    if (!next) return;
                                    setRetentionDays(value);
                                    void persist("retentionDays", next, "日志保留天数已保存");
                                }}
                            />
                        </div>
                        <div className="aas-field">
                            <label htmlFor="aas-cleanup-cron">清理 Cron</label>
                            <Input
                                id="aas-cleanup-cron"
                                value={cron}
                                placeholder="0 3 * * *"
                                disabled={anyBusy || refreshing}
                                onChange={(event) => setCron(event.target.value)}
                                onBlur={() => {
                                    const value = cron.trim() || "0 3 * * *";
                                    if (value === (basic.apiLog.cleanup.cron || "")) return;
                                    const next = patchApiLog({ cleanup: { cron: value } });
                                    if (!next) return;
                                    setCron(value);
                                    void persist("cron", next, "日志清理 Cron 已保存");
                                }}
                            />
                        </div>
                    </div>
                </div>
            </section>
        </div>
    );
}
