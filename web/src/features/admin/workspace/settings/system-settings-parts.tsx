"use client";

import { AlertTriangle, FileText, RefreshCw, ShieldCheck, UserPlus, UsersRound } from "lucide-react";
import { Button, Input, Switch } from "antd";
import type { AdminSettings } from "@/features/admin";

/** 系统设置展示子块：状态徽标、命令栏、注册开关与协议链接，状态与保存回调均由页面注入。 */
export function StatusBadge({ label, tone = "neutral" }: { label: string; tone?: "neutral" | "success" | "info" }) {
    return <span className={`aas-badge${tone === "neutral" ? "" : ` is-${tone}`}`}>{label}</span>;
}

export function SystemSettingsCommandBar({
    anyBusy,
    refreshing,
    allowRegister,
    smsEnabled,
    cleanupEnabled,
    loadError,
    saveError,
    onRefresh,
}: {
    anyBusy: boolean;
    refreshing: boolean;
    allowRegister: boolean;
    smsEnabled: boolean;
    cleanupEnabled: boolean;
    loadError: string;
    saveError: string;
    onRefresh: () => void;
}) {
    return (
        <>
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
                                : `新用户注册${allowRegister ? "已开放" : "已关闭"} · 短信登录${smsEnabled ? "已开启" : "已关闭"} · 请求日志清理${cleanupEnabled ? "已开启" : "已关闭"}`}
                        </p>
                    </div>
                </div>
                <Button icon={<RefreshCw className="size-4" />} loading={refreshing} disabled={anyBusy} onClick={onRefresh}>
                    刷新状态
                </Button>
            </div>
            <SettingsErrorAlert loadError={loadError} saveError={saveError} />
        </>
    );
}

function SettingsErrorAlert({ loadError, saveError }: { loadError: string; saveError: string }) {
    if (!loadError && !saveError) return null;
    return (
        <div className="aas-inline-alert" role="alert">
            <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
            <span>{saveError || `${loadError}。页面仍显示上一次成功读取的配置。`}</span>
        </div>
    );
}

export function AllowRegisterSection({
    allowRegister,
    saving,
    disabled,
    onToggle,
}: {
    allowRegister: boolean;
    saving: boolean;
    disabled: boolean;
    onToggle: (checked: boolean) => void;
}) {
    return (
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
                    <Switch checked={allowRegister} loading={saving} disabled={disabled} onChange={onToggle} aria-label="允许创建新账号，切换后立即生效" />
                </div>
            </div>
        </section>
    );
}

export function LegalLinksSection({
    settings,
    termsUrl,
    privacyUrl,
    disabled,
    onTermsChange,
    onPrivacyChange,
    onTermsBlur,
    onPrivacyBlur,
}: {
    settings: AdminSettings;
    termsUrl: string;
    privacyUrl: string;
    disabled: boolean;
    onTermsChange: (value: string) => void;
    onPrivacyChange: (value: string) => void;
    onTermsBlur: () => void;
    onPrivacyBlur: () => void;
}) {
    return (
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
                        <Input id="aas-terms-url" value={termsUrl} placeholder="https://..." disabled={disabled} onChange={(event) => onTermsChange(event.target.value)} onBlur={onTermsBlur} />
                    </div>
                    <div className="aas-field">
                        <label htmlFor="aas-privacy-url">隐私政策</label>
                        <Input id="aas-privacy-url" value={privacyUrl} placeholder="https://..." disabled={disabled} onChange={(event) => onPrivacyChange(event.target.value)} onBlur={onPrivacyBlur} />
                    </div>
                </div>
            </div>
        </section>
    );
}
