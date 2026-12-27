import { App, type FormInstance } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useState } from "react";

import type { EditorMode } from "@/features/admin/components/admin-settings/settings-constants";
import { getJsonError, normalizePublicSetting } from "@/features/admin/components/admin-settings/settings-normalize";
import {
    adminSettingsQueryKeys,
    fetchAdminPublicSettings,
    saveAdminPublicSettings,
    type AdminPublicSettings,
} from "@/features/admin";
import { queryErrorMessage } from "@/shared/api/client";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

function parsePublicJson(value: string): AdminPublicSettings | null {
    try {
        return normalizePublicSetting(JSON.parse(value) as Partial<AdminPublicSettings>);
    } catch {
        return null;
    }
}

/** 公开配置子域独立 Hook：GET/POST /api/admin/settings/public，保存后失效缓存并刷新前台公开配置。 */
export function usePublicSettings(form: FormInstance<AdminPublicSettings>) {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [editorMode, setEditorMode] = useState<EditorMode>("visual");
    const [jsonText, setJsonText] = useState("");
    const jsonError = editorMode === "json" ? getJsonError(jsonText) : "";

    const query = useQuery({
        queryKey: adminSettingsQueryKeys.public(token),
        queryFn: ({ signal }) => fetchAdminPublicSettings(signal),
        enabled: Boolean(token),
    });

    const applyPublicSettings = useCallback(
        (settings: AdminPublicSettings) => {
            const normalized = normalizePublicSetting(settings);
            form.setFieldsValue(normalized);
            setJsonText(JSON.stringify(normalized, null, 2));
        },
        [form],
    );

    useEffect(() => {
        if (!query.data) return;
        applyPublicSettings(query.data);
    }, [applyPublicSettings, query.data]);

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取设置失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    const saveMutation = useMutation({
        mutationFn: (settings: AdminPublicSettings) => saveAdminPublicSettings(settings),
        onSuccess: async (saved) => {
            const savedPublic = normalizePublicSetting(saved);
            applyPublicSettings(savedPublic);
            queryClient.setQueryData(adminSettingsQueryKeys.public(token), savedPublic);
            void queryClient.invalidateQueries({ queryKey: adminSettingsQueryKeys.public(token) });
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
        let payload: AdminPublicSettings | null;
        if (editorMode === "json") {
            payload = parsePublicJson(jsonText);
            if (!payload) {
                message.error("公开配置 JSON 格式不正确");
                return;
            }
        } else {
            payload = normalizePublicSetting(form.getFieldsValue(true) as Partial<AdminPublicSettings>);
        }
        saveMutation.mutate(payload);
    };

    const toggleMode = (nextMode: EditorMode) => {
        if (nextMode === "json") {
            setJsonText(JSON.stringify(normalizePublicSetting(form.getFieldsValue(true) as Partial<AdminPublicSettings>), null, 2));
            setEditorMode(nextMode);
            return;
        }
        const parsed = parsePublicJson(jsonText);
        if (!parsed) {
            message.error("JSON 格式不正确");
            return;
        }
        form.setFieldsValue(parsed);
        setEditorMode(nextMode);
    };

    const formatJson = () => {
        const parsed = parsePublicJson(jsonText);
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
