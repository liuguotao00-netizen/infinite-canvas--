"use client";

import { App, type FormInstance } from "antd";
import { useCallback, useState } from "react";

import { formatStorageBytes, normalizeSettings, normalizeStorageProvider } from "@/components/admin-settings/settings-normalize";
import { storageConnectionFingerprint, type StorageConnectionTestState } from "@/lib/storage-connection";
import { fetchAdminSettings, measureAdminStorageProvider, testAdminStorageProvider, type AdminSettings } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

export function useStorageSettings({ form, onSettingsChange }: { form: FormInstance<AdminSettings>; onSettingsChange: (settings: AdminSettings) => void }) {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [measuringProviderIndex, setMeasuringProviderIndex] = useState<number | null>(null);
    const [testingProviderIndex, setTestingProviderIndex] = useState<number | null>(null);
    const [connectionTest, setConnectionTest] = useState<StorageConnectionTestState | null>(null);

    const measureProviderAt = async (index: number) => {
        if (!token) return;
        const provider = normalizeStorageProvider(form.getFieldValue(["private", "storage", "providers", index]));
        setMeasuringProviderIndex(index);
        try {
            const result = await measureAdminStorageProvider(token, { index, provider });
            onSettingsChange(normalizeSettings(await fetchAdminSettings(token)));
            message.success(`容量统计完成：${formatStorageBytes(result.bytes)}${result.overLimit ? "，已达到上限并禁用" : ""}`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "容量统计失败");
        } finally {
            setMeasuringProviderIndex(null);
        }
    };

    const testProviderAt = async (index: number) => {
        if (!token) return;
        const provider = normalizeStorageProvider(form.getFieldValue(["private", "storage", "providers", index]));
        setTestingProviderIndex(index);
        try {
            const result = await testAdminStorageProvider(token, { index, provider });
            const latest = normalizeStorageProvider(form.getFieldValue(["private", "storage", "providers", index]));
            form.setFieldValue(["private", "storage", "providers", index, "testedAt"], result.testedAt);
            form.setFieldValue(["private", "storage", "providers", index, "testedDigest"], result.testedDigest);
            setConnectionTest({
                ok: true,
                message: result.message || "连接测试通过",
                testedAt: result.testedAt,
                fingerprint: storageConnectionFingerprint(latest),
                saved: false,
                testedDigest: result.testedDigest,
            });
            message.success(result.message || "连接测试通过，保存后生效");
        } catch (error) {
            setConnectionTest(null);
            message.error(error instanceof Error ? error.message : "连接测试失败");
        } finally {
            setTestingProviderIndex(null);
        }
    };

    const invalidateConnectionTest = useCallback(() => setConnectionTest(null), []);

    return { measuringProviderIndex, measureProviderAt, testingProviderIndex, testProviderAt, connectionTest, invalidateConnectionTest };
}
