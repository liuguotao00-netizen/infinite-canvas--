"use client";

import { queryErrorMessage } from "@/shared/api/client";

import { App, type FormInstance } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { emptySettings, type EditorMode } from "@/features/admin/components/admin-settings/settings-constants";
import { collectSettings, getJsonError, mergeChannelApiKeys, normalizePrivateSetting, normalizeSettings, parseTabJson } from "@/features/admin/components/admin-settings/settings-normalize";
import { fetchAdminSettings, saveAdminBasicSettings, saveAdminStorageSettings, type AdminSettings } from "@/features/admin";
import { clearStorageConfigCache } from "@/shared/media/image-storage";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

type PrivateSaveSection = "basic" | "storage";

export function useSystemSettings(form: FormInstance<AdminSettings>) {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [editorMode, setEditorMode] = useState<EditorMode>("visual");
    const [jsonText, setJsonText] = useState("");
    const [settings, setSettings] = useState<AdminSettings>(emptySettings);

    const query = useQuery({
        queryKey: ["admin", "settings", token],
        queryFn: ({ signal }) => fetchAdminSettings(signal),
        enabled: Boolean(token),
        retry: false,
    });

    const applySettings = (next: AdminSettings) => {
        form.setFieldsValue(next);
        setSettings(next);
        setJsonText(JSON.stringify(next.private, null, 2));
    };

    useEffect(() => {
        if (query.data) applySettings(normalizeSettings(query.data));
        // 只在服务端设置变化时同步表单。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [query.data]);

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取设置失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    const saveMutation = useMutation({
        mutationFn: async ({ section, values }: { section: PrivateSaveSection; values: AdminSettings }) => {
            const saved = normalizeSettings(section === "basic" ? await saveAdminBasicSettings(values) : await saveAdminStorageSettings(values));
            clearStorageConfigCache();
            const merged = mergeChannelApiKeys(values.private.channels, saved);
            applySettings(merged);
            await useConfigStore
                .getState()
                .loadPublicSettings()
                .catch(() => undefined);
            return { section, merged };
        },
        onSuccess: ({ section, merged }) => {
            queryClient.setQueryData(["admin", "settings", token], merged);
            message.success(section === "storage" ? "存储设置已保存" : "登录设置已保存");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存失败"),
    });

    const loadSettings = async () => {
        if (!token) return;
        await query.refetch();
    };

    const saveSettings = async (overrideSection: PrivateSaveSection = "basic") => {
        if (!token) return null;
        const values = collectSettings(form, "private", editorMode, jsonText, message);
        if (!values) return null;
        try {
            const result = await saveMutation.mutateAsync({ section: overrideSection, values });
            return result.merged;
        } catch {
            return null;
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
        editorMode,
        jsonText,
        setJsonText,
        settings,
        loadError: query.isError ? queryErrorMessage(query.error, "读取设置失败") : "",
        isLoading: query.isFetching,
        isSaving: saveMutation.isPending,
        jsonError: editorMode === "json" ? getJsonError(jsonText) : "",
        applySettings,
        loadSettings,
        saveSettings,
        toggleMode,
        formatJson,
    };
}
