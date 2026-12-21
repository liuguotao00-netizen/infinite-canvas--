"use client";

import { QuestionCircleOutlined, SaveOutlined, UndoOutlined } from "@ant-design/icons";
import { Alert, App, Button, Flex, Form, Tag, Tooltip, Typography } from "antd";
import { useEffect, useMemo } from "react";
import { useBlocker } from "react-router";

import { emptySettings } from "@/features/admin/components/admin-settings/settings-constants";
import { normalizePrivateSetting, normalizeStorageProvider } from "@/features/admin/components/admin-settings/settings-normalize";
import { validateStorageDraft } from "@/features/admin/lib/storage-vendor-fields";
import type { AdminSettings } from "@/features/admin";

import { StorageSettingsSection } from "../settings/storage/storage-settings-section";
import { StorageVendorPicker } from "../settings/storage/storage-vendor-picker";
import { useStorageSettings } from "../settings/storage/use-storage-settings";
import { useStorageVendorSelection } from "../settings/storage/use-storage-vendor-selection";
import { useSystemSettings } from "../settings/use-system-settings";

function comparableStorage(storage: AdminSettings["private"]["storage"]) {
    return {
        mode: storage.mode || "server_local",
        serverPublicBaseUrl: (storage.serverPublicBaseUrl || "").trim().replace(/\/+$/, ""),
        allowPrivateProxy: storage.allowPrivateProxy === true,
        localOffloadBudgetBytes: Number(storage.localOffloadBudgetBytes) || 0,
        offloadEnabled: storage.offloadEnabled !== false,
        capacityCheck: {
            enabled: storage.capacityCheck?.enabled === true,
            cron: storage.capacityCheck?.cron || "0 */6 * * *",
        },
        capacityLimitBytes: Number(storage.capacityLimitBytes) || 0,
        providers: (storage.providers || []).map((item) => {
            const provider = normalizeStorageProvider(item);
            return {
                name: (provider.name || "").trim(),
                vendor: (provider.vendor || "").trim().toLowerCase(),
                type: provider.type,
                endpoint: (provider.endpoint || "").trim().replace(/\/+$/, ""),
                region: (provider.region || "").trim(),
                bucket: (provider.bucket || "").trim(),
                bucketInHost: provider.bucketInHost === true,
                accessKeyId: (provider.accessKeyId || "").trim(),
                s3Preset: (provider.s3Preset || "custom").trim().toLowerCase(),
                pathStyle: provider.pathStyle === true,
                pathPrefix: (provider.pathPrefix || "").trim().replace(/^\/+|\/+$/g, "") || "mfncanvas",
                enabled: provider.enabled,
            };
        }),
    };
}

function hasStorageChanges(draft: AdminSettings["private"]["storage"], saved: AdminSettings["private"]["storage"]) {
    const hasNewSecret = (draft.providers || []).some((provider) => provider.secretAccessKey?.trim() || provider.sessionToken?.trim());
    if (hasNewSecret) return true;
    return JSON.stringify(comparableStorage(draft)) !== JSON.stringify(comparableStorage(saved));
}

function storageResponseMatches(expected: AdminSettings["private"]["storage"], actual: AdminSettings["private"]["storage"]) {
    if (JSON.stringify(comparableStorage(expected)) !== JSON.stringify(comparableStorage(actual))) return false;
    const expectedProvider = expected.providers?.[0];
    const actualProvider = actual.providers?.[0];
    if (!expectedProvider) return true;
    const enteredSecret = Boolean(expectedProvider.secretAccessKey?.trim() || expectedProvider.sessionToken?.trim());
    if (!enteredSecret) return true;
    return Boolean(actualProvider?.hasSecretAccessKey);
}

export function StorageSettingsView() {
    const { message, modal } = App.useApp();
    const [form] = Form.useForm<AdminSettings>();
    const system = useSystemSettings(form);
    const storage = useStorageSettings({ form, onSettingsChange: system.applySettings });
    const vendorSelection = useStorageVendorSelection(form, system.settings);
    const savedStorage = useMemo(
        () => normalizePrivateSetting(system.settings.private).storage,
        [system.settings.private],
    );
    // 用 useWatch 订阅表单草稿，程序化 setFieldValue 与用户输入都会触发重新计算脏状态。
    const watchedPrivate = Form.useWatch("private", form) as AdminSettings["private"] | undefined;
    const draftStorage = useMemo(
        () => normalizePrivateSetting((watchedPrivate || form.getFieldValue("private") || {}) as AdminSettings["private"]).storage,
        [form, watchedPrivate],
    );
    const dirty = hasStorageChanges(draftStorage, savedStorage);

    const blocker = useBlocker(({ currentLocation, nextLocation }) => dirty && !system.isSaving && currentLocation.pathname !== nextLocation.pathname);
    useEffect(() => {
        if (blocker.state !== "blocked") return;
        modal.confirm({
            title: "放弃存储服务调整？",
            content: "当前有未保存的存储服务修改，离开后将丢失。",
            okText: "放弃调整",
            cancelText: "继续编辑",
            onOk: () => blocker.proceed(),
            onCancel: () => blocker.reset(),
        });
    }, [blocker, modal]);

    useEffect(() => {
        if (!dirty) return;
        const handler = (event: BeforeUnloadEvent) => {
            event.preventDefault();
            event.returnValue = "";
        };
        window.addEventListener("beforeunload", handler);
        return () => window.removeEventListener("beforeunload", handler);
    }, [dirty]);

    const resetDraft = () => {
        form.setFieldsValue({ private: { ...(form.getFieldValue("private") || {}), storage: system.settings.private.storage } });
        storage.invalidateConnectionTest();
        message.info("已撤销存储服务的未保存调整");
    };

    const saveStorageSettings = async () => {
        const draft = normalizePrivateSetting((form.getFieldValue("private") || {}) as AdminSettings["private"]).storage;
        const error = validateStorageDraft(draft, vendorSelection.activeVendor);
        if (error) {
            message.error(error);
            return;
        }
        const saved = await system.saveSettings("storage");
        if (!saved) return;
        if (!storageResponseMatches(draft, saved.private.storage)) {
            message.error("服务端返回的存储配置与本次保存内容不一致，请重新读取后核对");
            return;
        }
        storage.invalidateConnectionTest();
    };

    return (
        <main className="grid h-full min-h-0 gap-6 overflow-auto p-3 md:p-6">
            {system.loadError ? (
                <Alert
                    type="error"
                    showIcon
                    message="读取存储设置失败"
                    description={system.loadError}
                    action={<Button size="small" onClick={() => void system.loadSettings()}>重试</Button>}
                />
            ) : null}
            <Flex vertical gap={16}>
                <Flex justify="space-between" align="center" gap={16} wrap>
                    <Flex align="center" gap={8}>
                        <Typography.Title level={4} className="!mb-0">
                            存储设置
                        </Typography.Title>
                        <Tag color={dirty ? "gold" : "green"}>{dirty ? "有调整" : "已保存"}</Tag>
                        <Tooltip title="保存后影响后续写入。历史文件按写入时的存储位置快照读取，不跟随当前配置。账号配额在「运行时配额」页。">
                            <QuestionCircleOutlined className="cursor-help text-zinc-400" aria-label="说明" />
                        </Tooltip>
                    </Flex>
                    <Flex gap={8} wrap>
                        <Button icon={<UndoOutlined />} disabled={!dirty || system.isSaving} onClick={resetDraft}>
                            撤销调整
                        </Button>
                        <Button type="primary" icon={<SaveOutlined />} loading={system.isSaving} disabled={!dirty} onClick={() => void saveStorageSettings()}>
                            保存存储设置
                        </Button>
                    </Flex>
                </Flex>

                <StorageVendorPicker
                    activeVendor={vendorSelection.activeVendor}
                    configuredVendor={vendorSelection.configuredVendor}
                    onSelectVendor={(vendor) => {
                        vendorSelection.selectVendor(vendor);
                        storage.invalidateConnectionTest();
                    }}
                />
                <Form
                    form={form}
                    layout="vertical"
                    initialValues={emptySettings}
                    requiredMark={false}
                    component="div"
                    onValuesChange={() => storage.invalidateConnectionTest()}
                >
                    <StorageSettingsSection
                        form={form}
                        storage={storage}
                        activeVendor={vendorSelection.activeVendor}
                        storageProviders={vendorSelection.providers}
                        onFieldChange={() => undefined}
                    />
                </Form>
            </Flex>
        </main>
    );
}
