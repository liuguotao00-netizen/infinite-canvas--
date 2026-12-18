"use client";

import type { ReactNode } from "react";
import { useEffect, useLayoutEffect, useRef } from "react";
import { App } from "antd";

import { LOCAL_CHANNEL_DENIED_MESSAGE } from "@/lib/auth-gate";
import { bootstrapAuthSession } from "@/lib/auth-session";
import { fetchUserConfig } from "@/services/api/user-config";
import { STORAGE_SYNC_FAILED_EVENT } from "@/services/image-storage";
import { defaultConfig, useConfigStore, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import { usePluginStore } from "@/stores/use-plugin-store";
import "@/stores/use-asset-store";
import "@/stores/use-canvas-store";
import { fetchPluginRuntimeState } from "@/services/api/plugins";
import { listRegisteredPlugins } from "@/lib/plugins/plugin-registry";
import "@/lib/plugins/builtin";

export function ClientRootInit({ children }: { children: ReactNode }) {
    const { message } = App.useApp();
    const handledConfigParams = useRef(false);
    const token = useUserStore((state) => state.token);
    const user = useUserStore((state) => state.user);
    const loadPublicSettings = useConfigStore((state) => state.loadPublicSettings);
    const publicSettings = useConfigStore((state) => state.publicSettings);
    const updateConfig = useConfigStore((state) => state.updateConfig);
    const openConfigDialog = useConfigStore((state) => state.openConfigDialog);
    const accountSessionRef = useRef({ token, userId: user?.id || "" });

    useEffect(() => {
        const onSyncFailed = (event: Event) => {
            const detail = (event as CustomEvent<string>).detail;
            message.warning({ key: STORAGE_SYNC_FAILED_EVENT, content: `云端同步失败，已保留原始素材${detail ? `：${detail}` : ""}` });
        };
        window.addEventListener(STORAGE_SYNC_FAILED_EVENT, onSyncFailed);
        return () => window.removeEventListener(STORAGE_SYNC_FAILED_EVENT, onSyncFailed);
    }, [message]);

    useEffect(() => {
        void loadPublicSettings();
    }, [loadPublicSettings, token]);

    useEffect(() => {
        void bootstrapAuthSession();
    }, []);

    useEffect(() => {
        if (!token) {
            usePluginStore.getState().setRuntimeStatuses({});
            usePluginStore.getState().setPluginStates({});
            return;
        }
        let canceled = false;
        void fetchPluginRuntimeState(token)
            .then((payload) => {
                if (canceled) return;
                const store = usePluginStore.getState();
                store.setRuntimeStatuses(payload.statuses || {});
                store.setPluginStates(payload.states || {});
                for (const plugin of listRegisteredPlugins()) {
                    store.ensurePlugin(plugin.manifest);
                    const enabled = payload.states?.[plugin.manifest.id]?.effectiveEnabled;
                    if (typeof enabled === "boolean") store.setEnabled(plugin.manifest.id, enabled);
                }
            })
            .catch(() => {});
        return () => {
            canceled = true;
        };
    }, [token]);

    useLayoutEffect(() => {
        const previous = accountSessionRef.current;
        const userId = user?.id || "";
        if ((previous.token && !token) || (previous.userId && userId && previous.userId !== userId)) {
            useConfigStore.setState({ config: defaultConfig });
        }
        accountSessionRef.current = { token, userId };
    }, [token, user?.id]);

    useEffect(() => {
        if (!token || !user?.id) return;
        const accountToken = token;
        const accountId = user.id;
        let canceled = false;
        void fetchUserConfig(accountToken)
            .then(async (payload) => {
                if (canceled || useUserStore.getState().token !== accountToken || useUserStore.getState().user?.id !== accountId) return;
                if (payload.modelConfig) {
                    const modelConfig = { ...payload.modelConfig };
                    delete (modelConfig as { channelTranslations?: unknown }).channelTranslations;
                    delete (modelConfig as { workflowSyncTouched?: unknown }).workflowSyncTouched;
                    if (canceled || useUserStore.getState().token !== accountToken || useUserStore.getState().user?.id !== accountId) return;
                    Object.entries(modelConfig).forEach(([key, value]) => updateConfig(key as keyof AiConfig, value as never));
                }
            })
            .catch(() => {});
        return () => {
            canceled = true;
        };
    }, [token, updateConfig, user?.id]);

    useEffect(() => {
        if (handledConfigParams.current) return;
        const searchParams = new URLSearchParams(window.location.search);
        const baseUrl = searchParams.get("baseUrl") || searchParams.get("baseurl");
        const apiKey = searchParams.get("apiKey") || searchParams.get("apikey");
        if (!baseUrl && !apiKey) return;
        if (!publicSettings) return;
        handledConfigParams.current = true;
        searchParams.delete("baseUrl");
        searchParams.delete("baseurl");
        searchParams.delete("apiKey");
        searchParams.delete("apikey");
        window.history.replaceState(null, "", `${window.location.pathname}${searchParams.size ? `?${searchParams}` : ""}${window.location.hash}`);
        if (!user?.allowCustomChannel) {
            message.error(LOCAL_CHANNEL_DENIED_MESSAGE);
            return;
        }
        updateConfig("channelMode", "local");
        if (baseUrl) updateConfig("baseUrl", baseUrl);
        if (apiKey) updateConfig("apiKey", apiKey);
        openConfigDialog(false);
    }, [message, openConfigDialog, publicSettings, updateConfig, user?.allowCustomChannel]);

    return <>{children}</>;
}
