import { App, type FormInstance } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useMemo, useState } from "react";

import { emptyStorageSettings } from "@/features/admin/components/admin-settings/settings-constants";
import { normalizeStorageProvider, normalizeStorageSettings } from "@/features/admin/components/admin-settings/settings-normalize";
import { storageConnectionFingerprint, type StorageConnectionTestState } from "@/features/admin/lib/storage-connection";
import {
    adminSettingsQueryKeys,
    fetchAdminStorageSettings,
    measureAdminStorageProvider,
    saveAdminStorageSettings,
    testAdminStorageProvider,
    type AdminPrivateStorageSettings,
    type AdminStorageProvider,
} from "@/features/admin";
import { queryErrorMessage } from "@/shared/api/client";
import { formatStorageBytes } from "@/shared/lib/storage-format";
import { clearStorageConfigCache } from "@/shared/media/image-storage";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

/** 存储设置子域独立 Hook：GET/POST /api/admin/settings/storage + 测速/容量探测。 */
export function useStorageSettings({ form }: { form: FormInstance<AdminPrivateStorageSettings> }) {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [measuringProviderIndex, setMeasuringProviderIndex] = useState<number | null>(null);
    const [testingProviderIndex, setTestingProviderIndex] = useState<number | null>(null);
    const [connectionTest, setConnectionTest] = useState<StorageConnectionTestState | null>(null);

    const query = useQuery({
        queryKey: adminSettingsQueryKeys.storage(token),
        queryFn: ({ signal }) => fetchAdminStorageSettings(signal),
        enabled: Boolean(token),
    });

    const settings = useMemo(
        () => (query.data ? normalizeStorageSettings(query.data) : emptyStorageSettings),
        [query.data],
    );

    useEffect(() => {
        if (!query.data) return;
        form.setFieldsValue(settings);
    }, [form, query.data, settings]);

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取存储设置失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    const saveMutation = useMutation({
        mutationFn: async (draft: AdminPrivateStorageSettings) => {
            const saved = normalizeStorageSettings(await saveAdminStorageSettings(draft));
            clearStorageConfigCache();
            form.setFieldsValue(saved);
            await useConfigStore
                .getState()
                .loadPublicSettings()
                .catch(() => undefined);
            return saved;
        },
        onSuccess: (saved) => {
            queryClient.setQueryData(adminSettingsQueryKeys.storage(token), saved);
            void queryClient.invalidateQueries({ queryKey: adminSettingsQueryKeys.storage(token) });
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存失败"),
    });

    const measureMutation = useMutation({
        mutationFn: (payload: { index: number; provider: AdminStorageProvider }) => measureAdminStorageProvider(payload),
    });
    const testMutation = useMutation({
        mutationFn: (payload: { index: number; provider: AdminStorageProvider }) => testAdminStorageProvider(payload),
    });

    const loadSettings = async () => {
        if (!token) return;
        await query.refetch();
    };

    const saveSettings = async (draft: AdminPrivateStorageSettings): Promise<AdminPrivateStorageSettings | null> => {
        if (!token) return null;
        try {
            return await saveMutation.mutateAsync(normalizeStorageSettings(draft));
        } catch {
            return null;
        }
    };

    const measureProviderAt = async (index: number) => {
        if (!token) return;
        const provider = normalizeStorageProvider(form.getFieldValue(["providers", index]));
        const savedProvider = settings.providers[index];
        const matchesSavedProvider =
            Boolean(savedProvider && provider.id && savedProvider.id === provider.id) &&
            storageConnectionFingerprint(provider) === storageConnectionFingerprint(savedProvider);
        setMeasuringProviderIndex(index);
        try {
            const result = await measureMutation.mutateAsync({ index, provider });
            // 无论是否已保存，先将本次统计的观测字段回填展示，绝不冲掉用户未保存的表单草稿。
            form.setFieldValue(["providers", index, "capacityBytes"], result.bytes);
            form.setFieldValue(["providers", index, "capacityCheckedAt"], result.checkedAt);
            form.setFieldValue(["providers", index, "capacityExceeded"], result.overLimit);
            if (matchesSavedProvider) {
                const latest = normalizeStorageSettings(
                    await queryClient.fetchQuery({
                        queryKey: adminSettingsQueryKeys.storage(token),
                        queryFn: ({ signal }) => fetchAdminStorageSettings(signal),
                        staleTime: 0,
                    }),
                );
                queryClient.setQueryData(adminSettingsQueryKeys.storage(token), latest);
            }
            if (result.overLimit) {
                message.warning(`容量统计完成：${formatStorageBytes(result.bytes)}，已超出告警阈值（仅告警，不会自动禁用）`);
            } else {
                message.success(`容量统计完成：${formatStorageBytes(result.bytes)}`);
            }
        } catch (error) {
            message.error(error instanceof Error ? error.message : "容量统计失败");
        } finally {
            setMeasuringProviderIndex(null);
        }
    };

    const testProviderAt = async (index: number) => {
        if (!token) return;
        const provider = normalizeStorageProvider(form.getFieldValue(["providers", index]));
        setTestingProviderIndex(index);
        try {
            const result = await testMutation.mutateAsync({ index, provider });
            const latest = normalizeStorageProvider(form.getFieldValue(["providers", index]));
            form.setFieldValue(["providers", index, "testTicket"], result.testTicket || "");
            setConnectionTest({
                ok: true,
                message: result.message || "连接测试通过",
                fingerprint: storageConnectionFingerprint(latest),
                saved: false,
            });
            message.success(result.message || "连接测试通过，保存后生效");
        } catch (error) {
            setConnectionTest(null);
            message.error(error instanceof Error ? error.message : "连接测试失败");
        } finally {
            setTestingProviderIndex(null);
        }
    };

    const invalidateConnectionTest = useCallback(() => setConnectionTest(null), []);

    return {
        settings,
        loadError: query.isError ? queryErrorMessage(query.error, "读取存储设置失败") : "",
        isLoading: query.isFetching,
        isSaving: saveMutation.isPending,
        loadSettings,
        saveSettings,
        measuringProviderIndex,
        measureProviderAt,
        testingProviderIndex,
        testProviderAt,
        connectionTest,
        invalidateConnectionTest,
    };
}
