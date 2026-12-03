"use client";

import { App, type FormInstance } from "antd";
import { useState } from "react";

import { formatStorageBytes, normalizeSettings, normalizeStorageProvider } from "@/components/admin-settings/settings-normalize";
import { fetchAdminSettings, measureAdminStorageProvider, type AdminSettings } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

export function useStorageSettings({ form, onSettingsChange }: { form: FormInstance<AdminSettings>; onSettingsChange: (settings: AdminSettings) => void }) {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [measuringProviderIndex, setMeasuringProviderIndex] = useState<number | null>(null);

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

    return { measuringProviderIndex, measureProviderAt };
}
