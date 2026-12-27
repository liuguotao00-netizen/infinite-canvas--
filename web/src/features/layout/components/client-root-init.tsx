import type { ReactNode } from "react";
import { useEffect } from "react";
import { App } from "antd";

import { bootstrapAuthSession, retryBootstrapAuthSession } from "@/shared/auth/auth-session";
import { STORAGE_SYNC_FAILED_EVENT } from "@/shared/media/image-storage";
import { ACCOUNT_LOCAL_EXPORT_EVENT, ASSET_DOCUMENT_RECOVERY_EVENT, CANVAS_DOCUMENT_RECOVERY_EVENT, CANVAS_RECOVERY_BACKUP_EVENT, STORAGE_PERSISTENCE_FAILED_EVENT } from "@/shared/lib/storage-events";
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
        const onCanvasRecoveryBackup = () => {
            message.warning({ key: CANVAS_RECOVERY_BACKUP_EVENT, content: "已保留画布恢复副本，可在画布列表导出或另存为新画布" });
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
        window.addEventListener(CANVAS_RECOVERY_BACKUP_EVENT, onCanvasRecoveryBackup);
        window.addEventListener(ASSET_DOCUMENT_RECOVERY_EVENT, onAssetRecovery);
        window.addEventListener(STORAGE_PERSISTENCE_FAILED_EVENT, onPersistenceFailed);
        return () => {
            window.removeEventListener(STORAGE_SYNC_FAILED_EVENT, onSyncFailed);
            window.removeEventListener(CANVAS_DOCUMENT_RECOVERY_EVENT, onCanvasRecovery);
            window.removeEventListener(CANVAS_RECOVERY_BACKUP_EVENT, onCanvasRecoveryBackup);
            window.removeEventListener(ASSET_DOCUMENT_RECOVERY_EVENT, onAssetRecovery);
            window.removeEventListener(STORAGE_PERSISTENCE_FAILED_EVENT, onPersistenceFailed);
        };
    }, [message, modal]);

    useEffect(() => {
        // 首屏并行优化：公开配置（首页 Banner、登录配置、存储配置）无需等待会话引导，立即拉取以消除首屏空白；
        // 会话引导确认已登录用户后，再补拉该用户组可见的模型目录（由 store 内请求序号防竞态覆盖）。
        let canceled = false;
        void useConfigStore.getState().loadPublicSettings();
        void (async () => {
            await bootstrapAuthSession();
            if (canceled) return;
            if (useUserStore.getState().user?.id) {
                await useConfigStore.getState().loadPublicSettings();
            }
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
