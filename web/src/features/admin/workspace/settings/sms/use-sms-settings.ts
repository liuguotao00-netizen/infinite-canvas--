import { App, Form } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useState } from "react";

import { emptySmsAuth } from "@/features/admin/components/admin-settings/sms-auth-defaults";
import type { EditorMode } from "@/features/admin/components/admin-settings/settings-constants";
import { mergeSmsAuthAfterSave, normalizeAdminSmsAuth } from "@/features/admin/components/admin-settings/settings-normalize";
import type { AdminSmsAuthSetting, AdminSmsSettingsSavePayload, AdminSmsVendorSetting } from "@/features/admin";
import {
    adminSettingsQueryKeys,
    fetchAdminSmsSettings,
    saveAdminSmsSettings,
} from "@/features/admin";
import { queryErrorMessage } from "@/shared/api/client";
import { useConfigStore } from "@/shared/stores/use-config-store";

import type { AdminSmsSettingsFormValues } from "./sms-settings-types";

function stripVendorSecretFlags(sms: AdminSmsAuthSetting): AdminSmsAuthSetting {
    const strip = (vendor: AdminSmsVendorSetting): AdminSmsVendorSetting => {
        const next = { ...vendor };
        delete next.hasAccessKeySecret;
        return next;
    };
    return {
        ...sms,
        aliyun: strip(sms.aliyun),
        tencent: strip(sms.tencent),
    };
}

function toFormValues(payload: Partial<AdminSmsSettingsSavePayload> | undefined): AdminSmsSettingsFormValues {
    return {
        enabled: payload?.enabled === true,
        sms: normalizeAdminSmsAuth(payload?.sms),
    };
}

function toSavePayload(values: AdminSmsSettingsFormValues): AdminSmsSettingsSavePayload {
    return {
        enabled: values.enabled === true,
        sms: stripVendorSecretFlags(normalizeAdminSmsAuth(values.sms)),
    };
}

type UseSmsSettingsOptions = {
    token: string;
};

/** 短信登录子域独立管理 Hook：GET/POST /api/admin/settings/sms，与基础设置子域解耦。 */
export function useSmsSettings({ token }: UseSmsSettingsOptions) {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [smsForm] = Form.useForm<AdminSmsSettingsFormValues>();
    const [jsonText, setJsonText] = useState("");
    const watchedEnabled = Form.useWatch("enabled", smsForm);

    const smsQuery = useQuery({
        queryKey: adminSettingsQueryKeys.sms(token),
        queryFn: ({ signal }) => fetchAdminSmsSettings(signal),
        enabled: Boolean(token),
    });

    const syncForm = useCallback(
        (next: AdminSmsSettingsSavePayload) => {
            const values = toFormValues(next);
            smsForm.setFieldsValue(values);
            setJsonText(JSON.stringify(toSavePayload(values), null, 2));
        },
        [smsForm],
    );

    useEffect(() => {
        if (!smsQuery.data) return;
        syncForm(smsQuery.data);
    }, [smsQuery.data, syncForm]);

    const saveMutation = useMutation({
        mutationFn: (payload: AdminSmsSettingsSavePayload) => saveAdminSmsSettings(payload),
    });
    const isSaving = saveMutation.isPending;

    const collectPayload = (): AdminSmsSettingsSavePayload | null => {
        const values = smsForm.getFieldsValue(true) as AdminSmsSettingsFormValues;
        if (!values?.sms) {
            message.error("短信配置不完整");
            return null;
        }
        return toSavePayload({
            enabled: values.enabled === true,
            sms: values.sms || emptySmsAuth(),
        });
    };

    const save = useCallback(
        async (editorMode: EditorMode) => {
            if (!token || isSaving) return;
            let payload: AdminSmsSettingsSavePayload | null = null;
            if (editorMode === "json") {
                try {
                    const parsed = JSON.parse(jsonText) as Partial<AdminSmsSettingsSavePayload>;
                    if (typeof parsed.enabled !== "boolean" || !parsed.sms) {
                        message.error("JSON 须包含 enabled（布尔）与 sms 对象");
                        return;
                    }
                    payload = {
                        enabled: parsed.enabled,
                        sms: stripVendorSecretFlags(normalizeAdminSmsAuth(parsed.sms)),
                    };
                } catch {
                    message.error("短信配置 JSON 格式不正确");
                    return;
                }
            } else {
                try {
                    const values = await smsForm.validateFields();
                    payload = toSavePayload(values);
                } catch {
                    message.error("请检查表单填写");
                    return;
                }
            }

            const draftSms = payload.sms;
            const formSmsBeforeSave = (smsForm.getFieldValue("sms") as Partial<AdminSmsAuthSetting> | undefined) || undefined;
            try {
                const saved = await saveMutation.mutateAsync(payload);
                const draftWithPrevFlags: AdminSmsAuthSetting = {
                    ...draftSms,
                    aliyun: {
                        ...draftSms.aliyun,
                        ...(typeof formSmsBeforeSave?.aliyun?.hasAccessKeySecret === "boolean"
                            ? { hasAccessKeySecret: formSmsBeforeSave.aliyun.hasAccessKeySecret }
                            : {}),
                    },
                    tencent: {
                        ...draftSms.tencent,
                        ...(typeof formSmsBeforeSave?.tencent?.hasAccessKeySecret === "boolean"
                            ? { hasAccessKeySecret: formSmsBeforeSave.tencent.hasAccessKeySecret }
                            : {}),
                    },
                };
                const nextPayload: AdminSmsSettingsSavePayload = {
                    enabled: saved.enabled === true,
                    sms: mergeSmsAuthAfterSave(draftWithPrevFlags, normalizeAdminSmsAuth(saved.sms)),
                };
                syncForm(nextPayload);
                queryClient.setQueryData(adminSettingsQueryKeys.sms(token), nextPayload);
                void queryClient.invalidateQueries({ queryKey: adminSettingsQueryKeys.sms(token) });
                void queryClient.invalidateQueries({ queryKey: adminSettingsQueryKeys.basic(token) });
                await useConfigStore
                    .getState()
                    .loadPublicSettings()
                    .catch(() => undefined);
                message.success("短信设置已保存");
            } catch (error) {
                message.error(error instanceof Error ? error.message : "保存失败");
            }
        },
        [isSaving, jsonText, message, queryClient, saveMutation, smsForm, syncForm, token],
    );

    const toggleMode = (nextMode: EditorMode, currentMode: EditorMode) => {
        if (nextMode === "json") {
            const payload = collectPayload();
            if (payload) {
                setJsonText(JSON.stringify(payload, null, 2));
            }
            return nextMode;
        }
        if (currentMode === "json") {
            try {
                const parsed = JSON.parse(jsonText) as Partial<AdminSmsSettingsSavePayload>;
                if (typeof parsed.enabled !== "boolean" || !parsed.sms) {
                    message.error("JSON 须包含 enabled 与 sms");
                    return currentMode;
                }
                smsForm.setFieldsValue({
                    enabled: parsed.enabled,
                    sms: normalizeAdminSmsAuth(parsed.sms),
                });
            } catch {
                message.error("JSON 格式不正确");
                return currentMode;
            }
        }
        return nextMode;
    };

    const formatJson = () => {
        try {
            const parsed = JSON.parse(jsonText) as AdminSmsSettingsSavePayload;
            setJsonText(
                JSON.stringify(
                    {
                        enabled: parsed.enabled === true,
                        sms: stripVendorSecretFlags(normalizeAdminSmsAuth(parsed.sms)),
                    },
                    null,
                    2,
                ),
            );
        } catch {
            message.error("JSON 格式不正确");
        }
    };

    const applyJsonFromVisual = () => {
        const payload = collectPayload();
        if (payload) {
            setJsonText(JSON.stringify(payload, null, 2));
        }
    };

    const refetch = useCallback(() => smsQuery.refetch(), [smsQuery]);
    const enabled = typeof watchedEnabled === "boolean" ? watchedEnabled : smsQuery.data?.enabled === true;

    return {
        smsForm,
        enabled,
        jsonText,
        setJsonText,
        isLoading: smsQuery.isFetching,
        loadError: smsQuery.isError ? queryErrorMessage(smsQuery.error, "读取短信配置失败") : "",
        isSaving,
        save,
        refetch,
        toggleMode,
        formatJson,
        applyJsonFromVisual,
    };
}
