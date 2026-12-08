"use client";

import { App, type FormInstance } from "antd";
import { useEffect, useState } from "react";

import { normalizePublicSetting, normalizeSettings } from "@/components/admin-settings/settings-normalize";
import { fetchAdminSettings, saveAdminPublicSettings, type AdminModelChannel, type AdminModelCost, type AdminSettings } from "@/services/api/admin";
import { useConfigStore } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

export function useModelCostSettings(form: FormInstance<AdminSettings>) {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [channels, setChannels] = useState<AdminModelChannel[]>([]);
    const [modelCosts, setModelCosts] = useState<AdminModelCost[]>([]);
    const [availableModels, setAvailableModels] = useState<string[]>([]);
    const [availableWorkflows, setAvailableWorkflows] = useState<string[]>([]);
    const [isLoading, setIsLoading] = useState(false);
    const [isSaving, setIsSaving] = useState(false);

    const loadSettings = async () => {
        if (!token) return;
        setIsLoading(true);
        try {
            const settings = normalizeSettings(await fetchAdminSettings(token));
            form.setFieldsValue(settings);
            setChannels(settings.private.channels);
            setModelCosts(settings.public.modelChannel.modelCosts);
            setAvailableModels(settings.public.modelChannel.availableModels || []);
            setAvailableWorkflows(settings.public.modelChannel.availableWorkflows || []);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取设置失败");
        } finally {
            setIsLoading(false);
        }
    };

    useEffect(() => {
        void loadSettings();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [token]);

    const saveSettings = async () => {
        if (!token) return;
        const currentPublic = form.getFieldValue("public");
        if (!currentPublic) {
            message.error("配置未加载完成");
            return;
        }
        setIsSaving(true);
        try {
            const savedPublic = normalizePublicSetting(await saveAdminPublicSettings(token, currentPublic));
            form.setFieldsValue({ public: savedPublic });
            setModelCosts(savedPublic.modelChannel.modelCosts);
            setAvailableModels(savedPublic.modelChannel.availableModels || []);
            setAvailableWorkflows(savedPublic.modelChannel.availableWorkflows || []);
            await useConfigStore
                .getState()
                .loadPublicSettings()
                .catch(() => undefined);
            message.success("算力点配置已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setIsSaving(false);
        }
    };

    return { form, channels, modelCosts, setModelCosts, availableModels, availableWorkflows, isLoading, isSaving, saveSettings };
}