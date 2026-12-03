"use client";

import { App, type FormInstance } from "antd";
import { useEffect, useState } from "react";

import { type EditorMode } from "@/components/admin-settings/settings-constants";
import { collectSettings, getJsonError, normalizePublicSetting, normalizeSettings, parseTabJson } from "@/components/admin-settings/settings-normalize";
import { fetchAdminSettings, fetchAdminSiteSetting, saveAdminPublicSettings, type AdminModelChannel, type AdminModelCost, type AdminPublicSiteSettings, type AdminSettings } from "@/services/api/admin";
import { useConfigStore } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

import { normalizeSite } from "./site/site-normalize";

export function usePublicSettings(form: FormInstance<AdminSettings>) {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [editorMode, setEditorMode] = useState<EditorMode>("visual");
    const [jsonText, setJsonText] = useState("");
    const [channels, setChannels] = useState<AdminModelChannel[]>([]);
    const [modelCosts, setModelCosts] = useState<AdminModelCost[]>([]);
    const [site, setSite] = useState<AdminPublicSiteSettings>({ announcements: [], homeBanners: [] });
    const [isLoading, setIsLoading] = useState(false);
    const [isSaving, setIsSaving] = useState(false);
    const jsonError = editorMode === "json" ? getJsonError(jsonText) : "";

    const applyPublicSettings = (settings: AdminSettings) => {
        form.setFieldsValue(settings);
        setChannels(settings.private.channels);
        setModelCosts(settings.public.modelChannel.modelCosts);
        setJsonText(JSON.stringify(settings.public, null, 2));
    };

    const loadSettings = async () => {
        if (!token) return;
        setIsLoading(true);
        try {
            const [settings, siteSettings] = await Promise.allSettled([fetchAdminSettings(token), fetchAdminSiteSetting(token)]);
            if (settings.status === "rejected") throw settings.reason;
            applyPublicSettings(normalizeSettings(settings.value));
            if (siteSettings.status === "fulfilled") {
                setSite(normalizeSite(siteSettings.value));
            } else {
                message.error(siteSettings.reason instanceof Error ? siteSettings.reason.message : "读取站点配置失败");
            }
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

    const saveSettings = async () => {
        if (!token) return;
        const values = collectSettings(form, "public", editorMode, jsonText, message);
        if (!values) return;
        setIsSaving(true);
        try {
            const savedPublic = normalizePublicSetting(await saveAdminPublicSettings(token, values.public));
            form.setFieldsValue({ public: savedPublic });
            setModelCosts(savedPublic.modelChannel.modelCosts);
            setJsonText(JSON.stringify(savedPublic, null, 2));
            await useConfigStore
                .getState()
                .loadPublicSettings()
                .catch(() => undefined);
            message.success("公开配置已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setIsSaving(false);
        }
    };

    const toggleMode = (nextMode: EditorMode) => {
        if (nextMode === "json") {
            setJsonText(JSON.stringify(normalizePublicSetting(form.getFieldValue(["public"]) as Partial<AdminSettings["public"]>), null, 2));
            setEditorMode(nextMode);
            return;
        }
        const parsed = parseTabJson("public", jsonText);
        if (!parsed) {
            message.error("JSON 格式不正确");
            return;
        }
        form.setFieldsValue({ public: parsed } as Partial<AdminSettings>);
        setModelCosts(parsed.modelChannel.modelCosts);
        setEditorMode(nextMode);
    };

    const formatJson = () => {
        const parsed = parseTabJson("public", jsonText);
        if (!parsed) {
            message.error("JSON 格式不正确");
            return;
        }
        setModelCosts(parsed.modelChannel.modelCosts);
        setJsonText(JSON.stringify(parsed, null, 2));
    };

    return {
        token,
        form,
        editorMode,
        jsonText,
        setJsonText,
        channels,
        modelCosts,
        setModelCosts,
        site,
        setSite,
        isLoading,
        isSaving,
        jsonError,
        loadSettings,
        saveSettings,
        toggleMode,
        formatJson,
    };
}
