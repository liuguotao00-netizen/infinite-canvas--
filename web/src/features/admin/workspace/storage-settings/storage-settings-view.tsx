import { CircleHelp, Save, Undo2 } from "lucide-react";
import { Alert, App, Button, Flex, Form, Tag, Tooltip, Typography } from "antd";
import { useEffect, useMemo } from "react";
import { useBlocker } from "react-router";

import { emptyStorageSettings } from "@/features/admin/components/admin-settings/settings-constants";
import { normalizeStorageProvider, normalizeStorageSettings } from "@/features/admin/components/admin-settings/settings-normalize";
import { storageConnectionFieldsDirty } from "@/features/admin/lib/storage-connection";
import { normalizeQiniuS3Location, normalizeVolcengineTOSLocation, validateStorageDraft } from "@/features/admin/lib/storage-vendor-fields";
import type { AdminPrivateStorageSettings } from "@/features/admin";

import { StorageSettingsSection } from "../settings/storage/storage-settings-section";
import { StorageVendorPicker } from "../settings/storage/storage-vendor-picker";
import { useStorageSettings } from "../settings/storage/use-storage-settings";
import { useStorageVendorSelection } from "../settings/storage/use-storage-vendor-selection";

const DEFAULT_LOCAL_OFFLOAD_BUDGET_BYTES = 10 * 1024 * 1024 * 1024;

/** 与后端 NormalizePrivateStorageSetting / ApplyVendorLocation 保持完全一致的可比快照，避免后端自动补全字段导致误判不一致。 */
function comparableStorage(storage: AdminPrivateStorageSettings) {
    const providers = (storage.providers || []).map((item) => {
        const provider = normalizeStorageProvider(item);
        const vendor = (provider.vendor || "").trim().toLowerCase() || "s3";
        const bucket = (provider.bucket || "").trim();
        let region = (provider.region || "").trim();
        let endpoint = (provider.endpoint || "").trim().replace(/\/+$/, "");
        let bucketInHost = provider.bucketInHost === true;
        let pathStyle = provider.pathStyle === true;

        if (!region && vendor !== "volcengine" && vendor !== "tencent" && vendor !== "qiniu") {
            region = "auto";
        }
        if (vendor === "tencent") {
            if (!endpoint && region) endpoint = `https://cos.${region}.myqcloud.com`;
        } else if (vendor === "volcengine") {
            const location = normalizeVolcengineTOSLocation({ region, endpoint, bucket });
            region = location.region;
            endpoint = location.endpoint;
            pathStyle = false;
            bucketInHost = false;
        } else if (vendor === "qiniu") {
            const location = normalizeQiniuS3Location({ region, endpoint });
            region = location.region;
            endpoint = location.endpoint;
        } else if (vendor === "aliyun") {
            if (!endpoint && region.startsWith("oss-")) endpoint = `https://${region}.aliyuncs.com`;
            bucketInHost = true;
        } else if (vendor === "s3" && pathStyle) {
            bucketInHost = false;
        }

        return {
            name: (provider.name || "").trim(),
            vendor,
            type: provider.type,
            endpoint,
            region,
            bucket,
            bucketInHost,
            accessKeyId: (provider.accessKeyId || "").trim(),
            s3Preset: (provider.s3Preset || "custom").trim().toLowerCase(),
            pathStyle,
            pathPrefix: (provider.pathPrefix || "").trim().replace(/^\/+|\/+$/g, "") || "mfncanvas",
            hasSessionToken: provider.clearSessionToken === true ? false : Boolean(provider.hasSessionToken || provider.sessionToken?.trim()),
            enabled: provider.enabled,
        };
    });
    const effectiveMode = providers.some((provider) => provider.enabled && provider.type === "s3") ? "server_s3" : "server_local";
    const localOffloadBudgetBytes = Number(storage.localOffloadBudgetBytes) || 0;
    const capacityLimitBytes = Number(storage.capacityLimitBytes) || 0;
    return {
        mode: effectiveMode,
        serverPublicBaseUrl: (storage.serverPublicBaseUrl || "").trim().replace(/\/+$/, ""),
        allowPrivateProxy: storage.allowPrivateProxy === true,
        localOffloadBudgetBytes: localOffloadBudgetBytes > 0 ? localOffloadBudgetBytes : DEFAULT_LOCAL_OFFLOAD_BUDGET_BYTES,
        offloadEnabled: storage.offloadEnabled !== false,
        capacityCheck: {
            enabled: storage.capacityCheck?.enabled === true,
            cron: storage.capacityCheck?.cron || "0 */6 * * *",
        },
        capacityLimitBytes: capacityLimitBytes > 0 ? capacityLimitBytes : 0,
        providers,
    };
}

export function hasStorageChanges(draft: AdminPrivateStorageSettings, saved: AdminPrivateStorageSettings) {
    const hasCredentialChange = (draft.providers || []).some(
        (provider) => Boolean(provider.secretAccessKey?.trim() || provider.sessionToken?.trim() || provider.clearSessionToken === true),
    );
    if (hasCredentialChange) return true;
    return JSON.stringify(comparableStorage(draft)) !== JSON.stringify(comparableStorage(saved));
}

export function storageResponseMatches(expected: AdminPrivateStorageSettings, actual: AdminPrivateStorageSettings) {
    if (JSON.stringify(comparableStorage(expected)) !== JSON.stringify(comparableStorage(actual))) return false;
    const expectedProvider = expected.providers?.[0];
    const actualProvider = actual.providers?.[0];
    if (!expectedProvider) return true;
    if (expectedProvider.clearSessionToken === true && actualProvider?.hasSessionToken !== false) {
        return false;
    }
    const enteredSecret = Boolean(expectedProvider.secretAccessKey?.trim());
    const enteredSessionToken = Boolean(expectedProvider.sessionToken?.trim());
    if (enteredSecret && !actualProvider?.hasSecretAccessKey) return false;
    if (enteredSessionToken && !actualProvider?.hasSessionToken) return false;
    return true;
}

export function StorageSettingsView() {
    const { message, modal } = App.useApp();
    const [form] = Form.useForm<AdminPrivateStorageSettings>();
    const storage = useStorageSettings({ form });
    const vendorSelection = useStorageVendorSelection(form, storage.settings);
    const savedStorage = useMemo(() => normalizeStorageSettings(storage.settings), [storage.settings]);
    // 用 useWatch 订阅表单草稿，程序化 setFieldValue 与用户输入都会触发重新计算脏状态。
    const watchedStorage = Form.useWatch([], form) as Partial<AdminPrivateStorageSettings> | undefined;
    const draftStorage = useMemo(
        () => normalizeStorageSettings(watchedStorage || (form.getFieldsValue(true) as Partial<AdminPrivateStorageSettings>)),
        [form, watchedStorage],
    );
    const dirty = hasStorageChanges(draftStorage, savedStorage);

    const blocker = useBlocker(({ currentLocation, nextLocation }) => dirty && !storage.isSaving && currentLocation.pathname !== nextLocation.pathname);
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
        form.setFieldsValue(savedStorage);
        storage.invalidateConnectionTest();
        message.info("已撤销存储服务的未保存调整");
    };

    const saveStorageSettings = async () => {
        const draft = normalizeStorageSettings(form.getFieldsValue(true) as Partial<AdminPrivateStorageSettings>);
        const error = validateStorageDraft(draft, vendorSelection.activeVendor);
        if (error) {
            message.error(error);
            return;
        }
        const saved = await storage.saveSettings(draft);
        if (!saved) return;
        storage.invalidateConnectionTest();
        if (!storageResponseMatches(draft, saved)) {
            message.error("服务端返回的存储配置与本次保存内容不一致，请重新读取后核对");
            return;
        }
        message.success("存储设置已保存");
    };

    return (
        <main className="grid h-full min-h-0 gap-6 overflow-auto p-3 md:p-6">
            {storage.loadError ? (
                <Alert
                    type="error"
                    showIcon
                    title="读取存储设置失败"
                    description={storage.loadError}
                    action={<Button size="small" onClick={() => void storage.loadSettings()}>重试</Button>}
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
                            <CircleHelp size={14} className="cursor-help text-zinc-400" aria-label="说明" />
                        </Tooltip>
                    </Flex>
                    <Flex gap={8} wrap>
                        <Button icon={<Undo2 size={14} />} disabled={!dirty || storage.isSaving} onClick={resetDraft}>
                            撤销调整
                        </Button>
                        <Button type="primary" icon={<Save size={14} />} loading={storage.isSaving} disabled={!dirty} onClick={() => void saveStorageSettings()}>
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
                    initialValues={emptyStorageSettings}
                    requiredMark={false}
                    component="div"
                    onValuesChange={(_changed, allValues) => {
                        const testState = storage.connectionTest;
                        if (!testState) return;
                        const provider = normalizeStorageProvider(allValues?.providers?.[0]);
                        if (storageConnectionFieldsDirty(testState.fingerprint, provider)) {
                            storage.invalidateConnectionTest();
                        }
                    }}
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
