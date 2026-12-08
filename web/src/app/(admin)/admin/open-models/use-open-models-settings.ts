"use client";

import { App, type FormInstance } from "antd";
import { useCallback, useEffect, useState } from "react";

import { collectSettings, normalizePublicSetting, normalizeSettings, uniqueModels } from "@/components/admin-settings/settings-normalize";
import { fetchAdminSettings, saveAdminPublicSettings, type AdminModelChannel, type AdminSettings } from "@/services/api/admin";
import { useConfigStore } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

function readOpenLists(settings: AdminSettings) {
    return {
        availableModels: settings.public.modelChannel.availableModels || [],
        availableWorkflows: settings.public.modelChannel.availableWorkflows || [],
    };
}

function mergeOpenList(current: string[], keys: string[], enabled: boolean) {
    return enabled ? uniqueModels([...current, ...keys]) : current.filter((item) => !keys.includes(item));
}

export function useOpenModelsSettings(form: FormInstance<AdminSettings>) {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [channels, setChannels] = useState<AdminModelChannel[]>([]);
    const [availableModels, setAvailableModels] = useState<string[]>([]);
    const [availableWorkflows, setAvailableWorkflows] = useState<string[]>([]);

    const applyOpenLists = useCallback((settings: AdminSettings) => {
        const lists = readOpenLists(settings);
        setAvailableModels(lists.availableModels);
        setAvailableWorkflows(lists.availableWorkflows);
    }, []);

    const loadSettings = useCallback(async () => {
        if (!token) return;
        try {
            const settings = normalizeSettings(await fetchAdminSettings(token));
            form.setFieldsValue(settings);
            setChannels(settings.private.channels);
            applyOpenLists(settings);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取设置失败");
        }
    }, [applyOpenLists, form, message, token]);

    useEffect(() => {
        void loadSettings();
    }, [loadSettings]);

    const persistSettings = useCallback(async () => {
        if (!token) return false;
        const values = collectSettings(form, "public", "visual", "", message);
        if (!values) return false;
        try {
            const savedPublic = normalizePublicSetting(await saveAdminPublicSettings(token, values.public));
            const nextSettings = { ...values, public: savedPublic };
            form.setFieldsValue({ public: savedPublic });
            applyOpenLists(nextSettings);
            await useConfigStore
                .getState()
                .loadPublicSettings()
                .catch(() => undefined);
            return true;
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
            return false;
        }
    }, [applyOpenLists, form, message, token]);

    const patchOpenList = useCallback(
        (field: "availableModels" | "availableWorkflows", next: string[]) => {
            if (field === "availableModels") {
                setAvailableModels(next);
            } else {
                setAvailableWorkflows(next);
            }
            form.setFieldValue(["public", "modelChannel", field], next);
            void persistSettings();
        },
        [form, persistSettings],
    );

    const setModelsEnabled = useCallback(
        (models: string[], enabled: boolean) => {
            patchOpenList("availableModels", mergeOpenList(availableModels, models, enabled));
        },
        [availableModels, patchOpenList],
    );

    const setWorkflowsEnabled = useCallback(
        (values: string[], enabled: boolean) => {
            patchOpenList("availableWorkflows", mergeOpenList(availableWorkflows, values, enabled));
        },
        [availableWorkflows, patchOpenList],
    );

    return { channels, availableModels, availableWorkflows, setModelsEnabled, setWorkflowsEnabled };
}