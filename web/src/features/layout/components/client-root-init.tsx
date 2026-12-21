"use client";

import type { ReactNode } from "react";
import { useEffect } from "react";
import { App } from "antd";

import { bootstrapAuthSession, retryBootstrapAuthSession } from "@/shared/auth/auth-session";
import { STORAGE_SYNC_FAILED_EVENT } from "@/shared/media/image-storage";
import { ACCOUNT_LOCAL_EXPORT_EVENT, ASSET_DOCUMENT_RECOVERY_EVENT, CANVAS_DOCUMENT_RECOVERY_EVENT, STORAGE_PERSISTENCE_FAILED_EVENT } from "@/shared/lib/storage-events";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { usePluginStore } from "@/shared/stores/use-plugin-store";
import { fetchPluginRuntimeState } from "@/shared/api/plugins";
import { listRegisteredPlugins } from "@/features/plugins";
import { useClientRuntime } from "@/shared/runtime-bridge";

export function ClientRootInit({ children }: { children: ReactNode }) {
    const { message, modal } = App.useApp();
    const token = useUserStore((state) => state.user?.id ?? "");
    useClientRuntime();

    useEffect(() => {
        const onSyncFailed = (event: Event) => {
            const detail = (event as CustomEvent<string>).detail;
            message.warning({ key: STORAGE_SYNC_FAILED_EVENT, content: `云端同步失败，已保留原始素材${detail ? `：${detail}` : ""}` });
        };
        const onCanvasRecovery = () => {
            message.warning({ key: CANVAS_DOCUMENT_RECOVERY_EVENT, content: "检测到本地画布数据异常，已保留恢复备份；当前展示可恢复内容" });
        };
        const onAssetRecovery = () => {
            message.warning({ key: ASSET_DOCUMENT_RECOVERY_EVENT, content: "检测到本地素材数据异常，已保留恢复备份" });
        };
        const onPersistenceFailed = (event: Event) => {
            const detail = (event as CustomEvent<string>).detail || "";
            if (detail.includes("切换账号前本地保存失败")) {
                modal.confirm({
                    title: "切换账号前本地保存失败",
                    content: `${detail} 当前仍停留在原账号，本地数据可恢复。`,
                    okText: "导出本地数据",
                    cancelText: "稍后重试",
                    onOk: () => {
                        window.dispatchEvent(new Event(ACCOUNT_LOCAL_EXPORT_EVENT));
                    },
                });
                return;
            }
            message.warning({ key: STORAGE_PERSISTENCE_FAILED_EVENT, content: `本地设置保存失败，请检查浏览器存储空间${detail ? `：${detail}` : ""}` });
        };
        window.addEventListener(STORAGE_SYNC_FAILED_EVENT, onSyncFailed);
        window.addEventListener(CANVAS_DOCUMENT_RECOVERY_EVENT, onCanvasRecovery);
        window.addEventListener(ASSET_DOCUMENT_RECOVERY_EVENT, onAssetRecovery);
        window.addEventListener(STORAGE_PERSISTENCE_FAILED_EVENT, onPersistenceFailed);
        return () => {
            window.removeEventListener(STORAGE_SYNC_FAILED_EVENT, onSyncFailed);
            window.removeEventListener(CANVAS_DOCUMENT_RECOVERY_EVENT, onCanvasRecovery);
            window.removeEventListener(ASSET_DOCUMENT_RECOVERY_EVENT, onAssetRecovery);
            window.removeEventListener(STORAGE_PERSISTENCE_FAILED_EVENT, onPersistenceFailed);
        };
    }, [message, modal]);

    useEffect(() => {
        // 初始化顺序：先确定会话（含 refresh 结果），再加载公开设置与模型目录；
        // 旧请求/失败不会覆盖新配置（store 内部按请求序号守卫）。
        let canceled = false;
        void (async () => {
            await bootstrapAuthSession();
            if (canceled) return;
            await useConfigStore.getState().loadPublicSettings();
        })();
        const onOnline = () => {
            if (useUserStore.getState().status !== "offlineError") return;
            void retryBootstrapAuthSession().then(() => {
                if (!canceled) return useConfigStore.getState().loadPublicSettings();
            });
        };
        window.addEventListener("online", onOnline);
        return () => {
            canceled = true;
            window.removeEventListener("online", onOnline);
        };
    }, []);

    useEffect(() => {
        if (!token) {
            usePluginStore.getState().setRuntimeStatuses({});
            usePluginStore.getState().setPluginStates({});
            return;
        }
        let canceled = false;
        void fetchPluginRuntimeState()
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

    return <>{children}</>;
}
