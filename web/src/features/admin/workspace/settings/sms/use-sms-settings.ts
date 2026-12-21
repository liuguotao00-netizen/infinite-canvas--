"use client";

import { App, Form } from "antd";
import { useMutation } from "@tanstack/react-query";
import { useCallback, useEffect, useState } from "react";

import { emptySmsAuth } from "@/features/admin/components/admin-settings/sms-auth-defaults";
import type { EditorMode } from "@/features/admin/components/admin-settings/settings-constants";
import { mergeSmsAuthAfterSave, normalizeAdminSmsAuth, normalizeSettings } from "@/features/admin/components/admin-settings/settings-normalize";
import { saveAdminSmsSettings, type AdminSettings } from "@/features/admin";
import { useConfigStore } from "@/shared/stores/use-config-store";

import type { AdminSmsSettingsFormValues, AdminSmsSettingsSavePayload } from "./sms-settings-types";

function toFormValues(settings: AdminSettings): AdminSmsSettingsFormValues {
    return {
        enabled: settings.public.auth.sms.enabled === true,
        sms: normalizeAdminSmsAuth(settings.private.auth.sms),
    };
}

function toSavePayload(values: AdminSmsSettingsFormValues): AdminSmsSettingsSavePayload {
    return {
        enabled: values.enabled === true,
        sms: normalizeAdminSmsAuth(values.sms),
    };
}

type UseSmsSettingsOptions = {
    token: string | null;
    settings: AdminSettings;
    applySettings: (next: AdminSettings) => void;
};

export function useSmsSettings({ token, settings, applySettings }: UseSmsSettingsOptions) {
    const { message } = App.useApp();
    const [smsForm] = Form.useForm<AdminSmsSettingsFormValues>();
    const [jsonText, setJsonText] = useState("");
    const saveMutation = useMutation({
        mutationFn: (payload: AdminSmsSettingsSavePayload) => saveAdminSmsSettings(payload),
    });
    const isSaving = saveMutation.isPending;

    const syncFromSettings = useCallback(
        (next: AdminSettings) => {
            const values = toFormValues(next);
            smsForm.setFieldsValue(values);
            setJsonText(JSON.stringify(toSavePayload(values), null, 2));
        },
        [smsForm],
    );

    useEffect(() => {
        syncFromSettings(settings);
    }, [settings, syncFromSettings]);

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
                        sms: normalizeAdminSmsAuth(parsed.sms),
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
            try {
                const rawSaved = await saveMutation.mutateAsync(payload);
                const saved = normalizeSettings(rawSaved);
                const mergedSms = mergeSmsAuthAfterSave(draftSms, saved.private.auth.sms);
                const nextValues: AdminSmsSettingsFormValues = {
                    enabled: saved.public.auth.sms.enabled === true,
                    sms: mergedSms,
                };
                smsForm.setFieldsValue(nextValues);
                setJsonText(JSON.stringify(toSavePayload(nextValues), null, 2));
                applySettings(
                    normalizeSettings({
                        ...saved,
                        private: {
                            ...saved.private,
                            auth: { sms: mergedSms },
                        },
                    }),
                );
                await useConfigStore
                    .getState()
                    .loadPublicSettings()
                    .catch(() => undefined);
                message.success("短信设置已保存");
            } catch (error) {
                message.error(error instanceof Error ? error.message : "保存失败");
            }
        },
        [applySettings, isSaving, jsonText, message, smsForm, token],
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
                        sms: normalizeAdminSmsAuth(parsed.sms),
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

    return {
        smsForm,
        jsonText,
        setJsonText,
        isSaving,
        save,
        toggleMode,
        formatJson,
        applyJsonFromVisual,
        syncFromSettings,
    };
}