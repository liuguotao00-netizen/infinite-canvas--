"use client";

import { App, type FormInstance } from "antd";
import { useEffect, useState } from "react";

import { emptySettings, type EditorMode } from "@/components/admin-settings/settings-constants";
import { collectSettings, getJsonError, mergeChannelApiKeys, mergePaymentSecrets, normalizePrivateSetting, normalizeSettings, parseTabJson } from "@/components/admin-settings/settings-normalize";
import { fetchAdminSettings, saveAdminBasicSettings, saveAdminPaymentSettings, saveAdminStorageSettings, type AdminSettings } from "@/services/api/admin";
import { clearStorageConfigCache as clearMediaStorageConfigCache } from "@/services/file-storage";
import { clearStorageConfigCache as clearImageStorageConfigCache } from "@/services/image-storage";
import { useConfigStore } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

export type PrivateSection = "basic" | "sms" | "payment";
export type PrivateSaveSection = PrivateSection | "storage";

export function useSystemSettings(form: FormInstance<AdminSettings>) {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [section, setSection] = useState<PrivateSection>("basic");
    const [editorMode, setEditorMode] = useState<EditorMode>("visual");
    const [jsonText, setJsonText] = useState("");
    const [settings, setSettings] = useState<AdminSettings>(emptySettings);
    const [isLoading, setIsLoading] = useState(false);
    const [isSaving, setIsSaving] = useState(false);
    const jsonError = editorMode === "json" ? getJsonError(jsonText) : "";

    const applySettings = (next: AdminSettings) => {
        form.setFieldsValue(next);
        setSettings(next);
        setJsonText(JSON.stringify(next.private, null, 2));
    };

    const loadSettings = async () => {
        if (!token) return;
        setIsLoading(true);
        try {
            applySettings(normalizeSettings(await fetchAdminSettings(token)));
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取设置失败");
        } finally {
            setIsLoading(false);
        }
    };

    useEffect(() => {
        void loadSettings();
        // 只在登录态变化时重新加载。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [token]);

    const saveSettings = async (overrideSection?: PrivateSaveSection) => {
        if (!token) return;
        const activeSection = overrideSection ?? section;
        const values = collectSettings(form, "private", editorMode, jsonText, message);
        if (!values) return;
        setIsSaving(true);
        try {
            const saved = normalizeSettings(
                activeSection === "basic"
                    ? await saveAdminBasicSettings(token, values)
                    : activeSection === "payment"
                      ? await saveAdminPaymentSettings(token, values)
                      : await saveAdminStorageSettings(token, values),
            );
            clearImageStorageConfigCache();
            clearMediaStorageConfigCache();
            let merged = mergeChannelApiKeys(values.private.channels, saved);
            if (activeSection === "payment") {
                merged = mergePaymentSecrets(values, merged);
            }
            applySettings(merged);
            await useConfigStore
                .getState()
                .loadPublicSettings()
                .catch(() => undefined);
            message.success(
                activeSection === "basic"
                    ? "基础设置已保存"
                    : activeSection === "payment"
                      ? "支付设置已保存"
                      : activeSection === "storage"
                        ? "存储设置已保存"
                        : "设置已保存",
            );
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setIsSaving(false);
        }
    };

    const toggleMode = (nextMode: EditorMode) => {
        if (nextMode === "json") {
            setJsonText(JSON.stringify(normalizePrivateSetting(form.getFieldValue(["private"]) as Partial<AdminSettings["private"]>), null, 2));
            setEditorMode(nextMode);
            return;
        }
        const parsed = parseTabJson("private", jsonText);
        if (!parsed) {
            message.error("JSON 格式不正确");
            return;
        }
        form.setFieldsValue({ private: parsed } as Partial<AdminSettings>);
        setSettings((current) => ({ ...current, private: parsed }));
        setEditorMode(nextMode);
    };

    const formatJson = () => {
        const parsed = parseTabJson("private", jsonText);
        if (!parsed) {
            message.error("JSON 格式不正确");
            return;
        }
        setJsonText(JSON.stringify(parsed, null, 2));
    };

    return {
        token,
        form,
        section,
        setSection,
        editorMode,
        jsonText,
        setJsonText,
        settings,
        isLoading,
        isSaving,
        jsonError,
        applySettings,
        loadSettings,
        saveSettings,
        toggleMode,
        formatJson,
    };
}
