"use client";

import { queryErrorMessage } from "@/shared/api/client";

import { App, type FormInstance } from "antd";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { type EditorMode } from "@/features/admin/components/admin-settings/settings-constants";
import { collectSettings, getJsonError, normalizePublicSetting, normalizeSettings, parseTabJson } from "@/features/admin/components/admin-settings/settings-normalize";
import { fetchAdminSettings, saveAdminPublicSettings, type AdminSettings } from "@/features/admin";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

export function usePublicSettings(form: FormInstance<AdminSettings>) {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const [editorMode, setEditorMode] = useState<EditorMode>("visual");
    const [jsonText, setJsonText] = useState("");
    const jsonError = editorMode === "json" ? getJsonError(jsonText) : "";

    const query = useQuery({
        queryKey: ["admin", "settings", token],
        queryFn: ({ signal }) => fetchAdminSettings(signal),
        enabled: Boolean(token),
        retry: false,
    });

    const applyPublicSettings = (settings: AdminSettings) => {
        form.setFieldsValue(settings);
        setJsonText(JSON.stringify(settings.public, null, 2));
    };

    useEffect(() => {
        if (!query.data) return;
        applyPublicSettings(normalizeSettings(query.data));
        // 仅在服务端数据变化时同步表单。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [query.data]);

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取设置失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    const saveMutation = useMutation({
        mutationFn: (settings: AdminSettings) => saveAdminPublicSettings(settings.public),
        onSuccess: async (saved) => {
            const savedPublic = normalizePublicSetting(saved);
            form.setFieldsValue({ public: savedPublic });
            setJsonText(JSON.stringify(savedPublic, null, 2));
            await useConfigStore
                .getState()
                .loadPublicSettings()
                .catch(() => undefined);
            message.success("公开配置已保存");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存失败"),
    });

    const loadSettings = async () => {
        if (!token) return;
        await query.refetch();
    };

    const saveSettings = async () => {
        if (!token) return;
        const values = collectSettings(form, "public", editorMode, jsonText, message);
        if (!values) return;
        saveMutation.mutate(values);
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
        setEditorMode(nextMode);
    };

    const formatJson = () => {
        const parsed = parseTabJson("public", jsonText);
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
        isLoading: query.isFetching,
        isSaving: saveMutation.isPending,
        loadError: query.isError ? queryErrorMessage(query.error, "读取设置失败") : "",
        jsonError,
        loadSettings,
        saveSettings,
        toggleMode,
        formatJson,
    };
}
