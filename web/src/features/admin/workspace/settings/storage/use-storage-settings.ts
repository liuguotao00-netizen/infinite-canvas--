"use client";

import { App, type FormInstance } from "antd";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useCallback, useState } from "react";

import { formatStorageBytes } from "@/shared/lib/storage-format";
import { normalizeSettings, normalizeStorageProvider } from "@/features/admin/components/admin-settings/settings-normalize";
import { storageConnectionFingerprint, type StorageConnectionTestState } from "@/features/admin/lib/storage-connection";
import { fetchAdminSettings, measureAdminStorageProvider, testAdminStorageProvider, type AdminSettings, type AdminStorageProvider } from "@/features/admin";
import { useUserStore } from "@/shared/stores/use-user-store";

export function useStorageSettings({ form, onSettingsChange }: { form: FormInstance<AdminSettings>; onSettingsChange: (settings: AdminSettings) => void }) {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [measuringProviderIndex, setMeasuringProviderIndex] = useState<number | null>(null);
    const [testingProviderIndex, setTestingProviderIndex] = useState<number | null>(null);
    const [connectionTest, setConnectionTest] = useState<StorageConnectionTestState | null>(null);

    const measureMutation = useMutation({
        mutationFn: (payload: { index: number; provider: AdminStorageProvider }) => measureAdminStorageProvider(payload),
    });
    const testMutation = useMutation({
        mutationFn: (payload: { index: number; provider: AdminStorageProvider }) => testAdminStorageProvider(payload),
    });

    const measureProviderAt = async (index: number) => {
        if (!token) return;
        const provider = normalizeStorageProvider(form.getFieldValue(["private", "storage", "providers", index]));
        setMeasuringProviderIndex(index);
        try {
            const result = await measureMutation.mutateAsync({ index, provider });
            const latest = await queryClient.fetchQuery({
                queryKey: ["admin", "settings", token],
                queryFn: ({ signal }) => fetchAdminSettings(signal),
                staleTime: 0,
            });
            onSettingsChange(normalizeSettings(latest));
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
            const result = await testMutation.mutateAsync({ index, provider });
            const latest = normalizeStorageProvider(form.getFieldValue(["private", "storage", "providers", index]));
            form.setFieldValue(["private", "storage", "providers", index, "testTicket"], result.testTicket || "");
            setConnectionTest({
                ok: true,
                message: result.message || "连接测试通过",
                fingerprint: storageConnectionFingerprint(latest),
                saved: false,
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
