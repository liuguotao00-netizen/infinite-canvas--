"use client";

import { App, Button, Form, Input, InputNumber, Skeleton, Switch } from "antd";
import { AlertTriangle, FileText, MessageSquare, RefreshCw, ScrollText, ShieldCheck, UserPlus, UsersRound } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";

import { emptySmsAuth } from "@/components/admin-settings/sms-auth-defaults";
import { mergeChannelApiKeys, normalizeSettings } from "@/components/admin-settings/settings-normalize";
import { fetchAdminSettings, saveAdminBasicSettings, type AdminSettings } from "@/services/api/admin";
import { clearStorageConfigCache as clearMediaStorageConfigCache } from "@/services/file-storage";
import { clearStorageConfigCache as clearImageStorageConfigCache } from "@/services/image-storage";
import { useConfigStore } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

import { SmsSettingsSection } from "./sms/sms-settings-section";
import { useSmsSettings } from "./sms/use-sms-settings";
import "./access-settings.css";

type SavingKey =
    | "allowRegister"
    | "termsUrl"
    | "privacyUrl"
    | "localDirectReportEnabled"
    | "cleanupEnabled"
    | "retentionDays"
    | "cron"
    | null;

function StatusBadge({ label, tone = "neutral" }: { label: string; tone?: "neutral" | "success" | "info" }) {
    return <span className={`aas-badge${tone === "neutral" ? "" : ` is-${tone}`}`}>{label}</span>;
}

export function SystemSettingsView() {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.token);
    const [settings, setSettings] = useState<AdminSettings | null>(null);
    const [loading, setLoading] = useState(true);
    const [refreshing, setRefreshing] = useState(false);
    const [savingKey, setSavingKey] = useState<SavingKey>(null);
    const [loadError, setLoadError] = useState("");
    const [saveError, setSaveError] = useState("");
    const [termsUrl, setTermsUrl] = useState("");
    const [privacyUrl, setPrivacyUrl] = useState("");
    const [retentionDays, setRetentionDays] = useState(14);
    const [cron, setCron] = useState("0 3 * * *");
    const requestVersionRef = useRef(0);
    const busy = savingKey !== null;

    const applyLoaded = useCallback((next: AdminSettings) => {
        setSettings(next);
        setTermsUrl(next.public.auth.legal.termsUrl || "");
        setPrivacyUrl(next.public.auth.legal.privacyUrl || "");
        setRetentionDays(Number(next.private.aiLog.cleanup.retentionDays) || 14);
        setCron(next.private.aiLog.cleanup.cron || "0 3 * * *");
    }, []);

    const load = useCallback(
        async (initial = false, announce = false) => {
            if (!token) return;
            const requestVersion = ++requestVersionRef.current;
            if (initial) setLoading(true);
            else setRefreshing(true);
            setLoadError("");
            try {
                const next = normalizeSettings(await fetchAdminSettings(token));
                if (requestVersion !== requestVersionRef.current) return;
                applyLoaded(next);
                setSaveError("");
                if (announce) message.success("已重新读取当前登录与注册配置");
            } catch (error) {
                if (requestVersion !== requestVersionRef.current) return;
                const errorMessage = error instanceof Error ? error.message : "读取登录与注册配置失败";
                setLoadError(errorMessage);
                if (!initial) message.error(errorMessage);
            } finally {
                if (requestVersion === requestVersionRef.current) {
                    setLoading(false);
                    setRefreshing(false);
                }
            }
        },
        [applyLoaded, message, token],
    );

    useEffect(() => {
        void load(true);
        return () => {
            requestVersionRef.current += 1;
        };
    }, [load]);

    const persist = async (key: Exclude<SavingKey, null>, next: AdminSettings, successMessage: string) => {
        if (!token || !settings || busy) return;
        setSavingKey(key);
        setSaveError("");
        try {
            const saved = normalizeSettings(await saveAdminBasicSettings(token, next));
            clearImageStorageConfigCache();
            clearMediaStorageConfigCache();
            applyLoaded(mergeChannelApiKeys(next.private.channels, saved));
            await useConfigStore
                .getState()
                .loadPublicSettings()
                .catch(() => undefined);
            message.success(successMessage);
        } catch (error) {
            const errorMessage = error instanceof Error ? error.message : "保存失败";
            setSaveError(`${errorMessage}。已恢复修改前状态。`);
            message.error(errorMessage);
            applyLoaded(settings);
        } finally {
            setSavingKey(null);
        }
    };

    const patchPublicAuth = (patch: Partial<AdminSettings["public"]["auth"]>) => {
        if (!settings) return settings;
        return {
            ...settings,
            public: {
                ...settings.public,
                auth: {
                    ...settings.public.auth,
                    ...patch,
                    legal: {
                        ...settings.public.auth.legal,
                        ...(patch.legal || {}),
                    },
                },
            },
        };
    };

    const patchAiLog = (patch: {
        localDirectReportEnabled?: boolean;
        cleanup?: Partial<AdminSettings["private"]["aiLog"]["cleanup"]>;
    }) => {
        if (!settings) return settings;
        return {
            ...settings,
            private: {
                ...settings.private,
                aiLog: {
                    ...settings.private.aiLog,
                    ...patch,
                    cleanup: {
                        ...settings.private.aiLog.cleanup,
                        ...(patch.cleanup || {}),
                    },
                },
            },
        };
    };

    if (loading && !settings) {
        return (
            <div className="aas" aria-label="正在读取登录与注册配置" role="status">
                <Skeleton active paragraph={{ rows: 6 }} />
            </div>
        );
    }

    if (!settings) {
        return (
            <div className="aas">
                <div className="aas-inline-alert" role="alert">
                    <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
                    <div style={{ flex: 1 }}>
                        <strong>无法读取登录与注册配置</strong>
                        <div>{loadError || "当前没有可显示的配置，请稍后重试。"}</div>
                    </div>
                    <Button icon={<RefreshCw className="size-4" />} loading={refreshing} onClick={() => void load(false, true)}>
                        重新读取
                    </Button>
                </div>
            </div>
        );
    }

    return (
        <SystemSettingsLoaded
            settings={settings}
            token={token}
            loadError={loadError}
            saveError={saveError}
            refreshing={refreshing}
            busy={busy}
            savingKey={savingKey}
            termsUrl={termsUrl}
            privacyUrl={privacyUrl}
            retentionDays={retentionDays}
            cron={cron}
            setTermsUrl={setTermsUrl}
            setPrivacyUrl={setPrivacyUrl}
            setRetentionDays={setRetentionDays}
            setCron={setCron}
            setSettings={setSettings}
            applyLoaded={applyLoaded}
            persist={persist}
            patchPublicAuth={patchPublicAuth}
            patchAiLog={patchAiLog}
            onRefresh={() => void load(false, true)}
        />
    );
}

type LoadedProps = {
    settings: AdminSettings;
    token: string | null;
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
    setSettings: (next: AdminSettings) => void;
    applyLoaded: (next: AdminSettings) => void;
    persist: (key: Exclude<SavingKey, null>, next: AdminSettings, successMessage: string) => Promise<void>;
    patchPublicAuth: (patch: Partial<AdminSettings["public"]["auth"]>) => AdminSettings | null;
    patchAiLog: (patch: {
        localDirectReportEnabled?: boolean;
        cleanup?: Partial<AdminSettings["private"]["aiLog"]["cleanup"]>;
    }) => AdminSettings | null;
    onRefresh: () => void;
};

function SystemSettingsLoaded({
    settings,
    token,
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
    setSettings,
    applyLoaded,
    persist,
    patchPublicAuth,
    patchAiLog,
    onRefresh,
}: LoadedProps) {
    const sms = useSmsSettings({
        token,
        settings,
        applySettings: applyLoaded,
    });
    const smsSaveTimerRef = useRef<number | null>(null);
    const smsSaveRef = useRef(sms.save);
    smsSaveRef.current = sms.save;
    const allowRegister = settings.public.auth.allowRegister !== false;
    const smsEnabled = settings.public.auth.sms.enabled === true;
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
            <div className="aas-command-bar">
                <div className="aas-command-copy" aria-live="polite">
                    <span className="aas-command-icon">
                        <ShieldCheck className="size-4" aria-hidden="true" />
                    </span>
                    <div>
                        <strong>{anyBusy ? "正在保存…" : "登录与注册设置"}</strong>
                        <p>
                            {anyBusy
                                ? "切换或失焦后立即写入。"
                                : `新用户注册${allowRegister ? "已开放" : "已关闭"} · 短信登录${smsEnabled ? "已开启" : "已关闭"} · AI 日志清理${settings.private.aiLog.cleanup.enabled ? "已开启" : "已关闭"}`}
                        </p>
                    </div>
                </div>
                <Button icon={<RefreshCw className="size-4" />} loading={refreshing} disabled={anyBusy} onClick={onRefresh}>
                    刷新状态
                </Button>
            </div>

            {loadError || saveError ? (
                <div className="aas-inline-alert" role="alert">
                    <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
                    <span>{saveError || `${loadError}。页面仍显示上一次成功读取的配置。`}</span>
                </div>
            ) : null}

            <section className="aas-section" aria-labelledby="aas-registration">
                <header className="aas-section-header">
                    <span className="aas-section-icon">
                        <UserPlus className="size-4" aria-hidden="true" />
                    </span>
                    <div className="aas-section-copy">
                        <h2 id="aas-registration">1. 是否允许创建新账号</h2>
                        <p>先决定是否开放注册。关闭后已有账号仍可登录，已有数据不会删除。</p>
                    </div>
                    <StatusBadge label={allowRegister ? "已开放" : "已关闭"} tone={allowRegister ? "success" : "neutral"} />
                </header>
                <div className="aas-policy">
                    <div className="aas-policy-main">
                        <span className="aas-policy-icon">
                            <UsersRound className="size-5" aria-hidden="true" />
                        </span>
                        <div className="aas-policy-copy">
                            <div className="aas-policy-title">
                                <strong>允许创建新账号</strong>
                                <StatusBadge label="切换即保存" tone="info" />
                            </div>
                            <p>关闭后隐藏注册入口，注册接口也会拒绝新用户创建；已有账号仍可继续登录。</p>
                        </div>
                    </div>
                    <div className="aas-policy-control">
                        <Switch
                            checked={allowRegister}
                            loading={savingKey === "allowRegister"}
                            disabled={anyBusy || refreshing}
                            onChange={(checked) => {
                                const next = patchPublicAuth({ allowRegister: checked });
                                if (!next) return;
                                setSettings(next);
                                void persist("allowRegister", next, checked ? "已开放新用户注册" : "已关闭新用户注册");
                            }}
                            aria-label="允许创建新账号，切换后立即生效"
                        />
                    </div>
                </div>
            </section>

            <section className="aas-section" aria-labelledby="aas-legal">
                <header className="aas-section-header">
                    <span className="aas-section-icon">
                        <FileText className="size-4" aria-hidden="true" />
                    </span>
                    <div className="aas-section-copy">
                        <h2 id="aas-legal">2. 登录页协议链接</h2>
                        <p>用于登录 / 注册页的「用户协议」「隐私政策」跳转；可为空则仅展示文案。失焦后立即保存。</p>
                    </div>
                    <StatusBadge label="失焦即保存" tone="info" />
                </header>
                <div className="aas-fields">
                    <div className="aas-field-grid">
                        <div className="aas-field">
                            <label htmlFor="aas-terms-url">用户协议</label>
                            <Input
                                id="aas-terms-url"
                                value={termsUrl}
                                placeholder="https://..."
                                disabled={anyBusy || refreshing}
                                onChange={(event) => setTermsUrl(event.target.value)}
                                onBlur={() => {
                                    const value = termsUrl.trim();
                                    if (!settings || value === (settings.public.auth.legal.termsUrl || "")) return;
                                    const next = patchPublicAuth({ legal: { ...settings.public.auth.legal, termsUrl: value } });
                                    if (!next) return;
                                    setSettings(next);
                                    void persist("termsUrl", next, "用户协议链接已保存");
                                }}
                            />
                        </div>
                        <div className="aas-field">
                            <label htmlFor="aas-privacy-url">隐私政策</label>
                            <Input
                                id="aas-privacy-url"
                                value={privacyUrl}
                                placeholder="https://..."
                                disabled={anyBusy || refreshing}
                                onChange={(event) => setPrivacyUrl(event.target.value)}
                                onBlur={() => {
                                    const value = privacyUrl.trim();
                                    if (!settings || value === (settings.public.auth.legal.privacyUrl || "")) return;
                                    const next = patchPublicAuth({ legal: { ...settings.public.auth.legal, privacyUrl: value } });
                                    if (!next) return;
                                    setSettings(next);
                                    void persist("privacyUrl", next, "隐私政策链接已保存");
                                }}
                            />
                        </div>
                    </div>
                </div>
            </section>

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
                        <h2 id="aas-ailog">4. AI 调用日志</h2>
                        <p>控制本地直连日志上报与按天清理策略。开关立即生效，保留天数与 Cron 失焦后保存。</p>
                    </div>
                    <StatusBadge label={settings.private.aiLog.cleanup.enabled ? "清理已开启" : "清理已关闭"} tone={settings.private.aiLog.cleanup.enabled ? "success" : "neutral"} />
                </header>
                <div className="aas-policy">
                    <div className="aas-policy-main">
                        <div className="aas-policy-copy">
                            <div className="aas-policy-title">
                                <strong>本地直连日志上报</strong>
                                <StatusBadge label="切换即保存" tone="info" />
                            </div>
                            <p>关闭后本地直连不上报；云端渠道仍默认记录。</p>
                        </div>
                    </div>
                    <div className="aas-policy-control">
                        <Switch
                            checked={settings.private.aiLog.localDirectReportEnabled === true}
                            loading={savingKey === "localDirectReportEnabled"}
                            disabled={anyBusy || refreshing}
                            onChange={(checked) => {
                                const next = patchAiLog({ localDirectReportEnabled: checked });
                                if (!next) return;
                                setSettings(next);
                                void persist("localDirectReportEnabled", next, checked ? "已开启本地直连日志上报" : "已关闭本地直连日志上报");
                            }}
                        />
                    </div>
                </div>
                <div className="aas-policy">
                    <div className="aas-policy-main">
                        <div className="aas-policy-copy">
                            <div className="aas-policy-title">
                                <strong>开启自动清理</strong>
                                <StatusBadge label="切换即保存" tone="info" />
                            </div>
                            <p>日志按天写入本地文件，不保存到 SQLite。</p>
                        </div>
                    </div>
                    <div className="aas-policy-control">
                        <Switch
                            checked={settings.private.aiLog.cleanup.enabled === true}
                            loading={savingKey === "cleanupEnabled"}
                            disabled={anyBusy || refreshing}
                            onChange={(checked) => {
                                const next = patchAiLog({ cleanup: { enabled: checked } });
                                if (!next) return;
                                setSettings(next);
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
                                    if (!settings || value === Number(settings.private.aiLog.cleanup.retentionDays)) return;
                                    const next = patchAiLog({ cleanup: { retentionDays: value } });
                                    if (!next) return;
                                    setRetentionDays(value);
                                    setSettings(next);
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
                                    if (!settings || value === (settings.private.aiLog.cleanup.cron || "")) return;
                                    const next = patchAiLog({ cleanup: { cron: value } });
                                    if (!next) return;
                                    setCron(value);
                                    setSettings(next);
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
