/**
 * 账号会话编排：
 * 先停消费 → 用旧 scope 排空并持久保存 → 失败可见可恢复 → 切 epoch/scope → 恢复本地队列。
 * 由 app 显式绑定到用户 store，不再使用模块加载时的隐式注册。
 */
import { appQueryClient } from "@/shared/lib/query-client";
import { clearClientDiagnostics } from "@/shared/lib/client-diagnostics";
import { indexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { captureUserSession, setAccountOperationsAccepted, setActiveUserScope, withUserScopedPersistenceSuppressed, type UserSessionSnapshot } from "@/shared/lib/user-scope";
import { clearResourceAccessCache } from "@/shared/api/resource-access";
import { fetchUserConfig } from "@/shared/api/user-config";
import { clearLocalImageObjectUrls, clearStorageConfigCache } from "@/shared/media/image-storage";
import { clearLocalMediaObjectUrls } from "@/shared/media/local-media-object-urls";
import { installPendingMediaSync, resetPendingMediaSync } from "@/shared/media/pending-media-sync";
import { clearResourceBlobCache } from "@/shared/media/resource-blob-cache";
import { invalidateAgentSkillCache, useAgentSkillStore } from "@/shared/stores/use-agent-skill-store";
import { resetKnowledgeStoreForAccountSwitch } from "@/shared/stores/use-knowledge-store";
import { useAssetStore, flushAssetStorePersistence } from "@/features/asset-state";
import { CANVAS_STORE_KEY, clearAllCanvasTransientState, clearAllUploadPreviews, clearCanvasVideoPreviewCache, flushCanvasStorePersistence, useCanvasStore } from "@/features/canvas";
import { CONFIG_STORE_KEY, defaultConfig } from "@/shared/lib/model-config-pure";
import { sanitizeModelConfigPatch } from "@/shared/lib/model-config-persist";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { PLUGIN_STORE_KEY, usePluginStore } from "@/shared/stores/use-plugin-store";
import { bindAccountSessionCoordinator, useUserStore } from "@/shared/stores/use-user-store";
import { resetGenerationOperationKeyMemory } from "@/shared/lib/generation-operation-keys";
import { STORAGE_PERSISTENCE_FAILED_EVENT } from "@/shared/lib/storage-events";
import { resetGenerationHistoryTombstoneMemory } from "@/shared/lib/generation-history-tombstones";
import { setAuthUserSnapshot } from "@/shared/auth/session-snapshot";
import type { ClientRuntimeHandle } from "./client-runtime";

type AccountSessionPayload = { userId: string } | null;
type AccountSessionSync = ClientRuntimeHandle["sync"];

let boundUserId = "";
let sessionGeneration = 0;
let accountSync: AccountSessionSync | null = null;

function isCurrentGeneration(generation: number) {
    return generation === sessionGeneration;
}

function reportPersistFailure(error: unknown) {
    if (typeof window === "undefined") return;
    window.dispatchEvent(
        new CustomEvent(STORAGE_PERSISTENCE_FAILED_EVENT, {
            detail: `切换账号前本地保存失败。当前账号数据仍保留在本机，可重试切换，或先导出本地画布和素材后再切换${error instanceof Error && error.message ? `：${error.message}` : ""}`,
        }),
    );
}

/** 清理账号级内存状态与对象 URL，避免切换账号串号。 */
function resetAccountScopedMemory() {
    withUserScopedPersistenceSuppressed(() => {
        clearResourceAccessCache();
        clearLocalImageObjectUrls();
        clearStorageConfigCache();
        clearLocalMediaObjectUrls();
        clearAllUploadPreviews();
        clearCanvasVideoPreviewCache();
        clearAllCanvasTransientState();
        clearClientDiagnostics();
        clearResourceBlobCache();
        useCanvasStore.setState({ projects: [], draftProjects: {}, localVersionById: {}, hydrated: false, saveStatusById: {}, saveDetailById: {} });
        useConfigStore.setState((state) => ({
            config: defaultConfig,
            // 保留全站公开配置（首页 Banner / 登录注册开关 / 站点功能开关），仅清理与登录账号/用户组绑定的渠道模型列表，避免未登录/登出时首页 Banner 消失。
            publicSettings: state.publicSettings
                ? {
                      ...state.publicSettings,
                      modelChannel: {
                          ...state.publicSettings.modelChannel,
                          channels: [],
                      },
                  }
                : null,
            storageConfig: null,
            isPublicSettingsLoading: false,
            shouldPromptContinue: false,
        }));
        usePluginStore.setState({ hydrated: false, installations: [], runtimeStatuses: {}, pluginStates: {} });
        invalidateAgentSkillCache();
        useAgentSkillStore.setState({ systemSkills: [], userSkills: [] });
        resetKnowledgeStoreForAccountSwitch();
        useAssetStore.setState({ assets: [], accountAssetsReady: false, persistenceStatus: "idle", persistenceError: "" });
        resetGenerationOperationKeyMemory();
        resetGenerationHistoryTombstoneMemory();
    });
}

async function persistCurrentScope() {
    await flushCanvasStorePersistence();
    await flushAssetStorePersistence();
}

async function switchUserStorageScope(userId: string | null, expectedSession: UserSessionSnapshot, isCurrent: () => boolean) {
    await persistCurrentScope();
    if (!isCurrent()) return false;
    clearLocalImageObjectUrls();
    clearStorageConfigCache();
    clearLocalMediaObjectUrls();
    clearAllUploadPreviews();
    clearCanvasVideoPreviewCache();
    clearAllCanvasTransientState();
    clearClientDiagnostics();
    clearResourceBlobCache();
    clearResourceAccessCache();
    if (!isCurrent()) return false;
    setActiveUserScope(userId, expectedSession);
    return true;
}

async function hydrateScopedStores(generation: number, userId: string) {
    if (!isCurrentGeneration(generation)) return;

    const [canvasSnap, pluginSnap, configSnap] = await Promise.all([
        indexedDbStorage.getItem(CANVAS_STORE_KEY),
        indexedDbStorage.getItem(PLUGIN_STORE_KEY),
        indexedDbStorage.getItem(CONFIG_STORE_KEY),
    ]);
    if (!isCurrentGeneration(generation)) return;

    await Promise.all([
        useCanvasStore.persist.rehydrate(),
        usePluginStore.persist.rehydrate(),
        useAssetStore.persist.rehydrate(),
        useConfigStore.persist.rehydrate(),
    ]);
    if (!isCurrentGeneration(generation)) return;

    if (configSnap == null) useConfigStore.setState({ config: defaultConfig });
    if (canvasSnap == null && !userId) useCanvasStore.setState({ projects: [] });
    if (pluginSnap == null) usePluginStore.setState({ installations: [], runtimeStatuses: {}, pluginStates: {} });
    if (!userId) useAssetStore.setState({ accountAssetsReady: true });
    resetKnowledgeStoreForAccountSwitch(userId || "guest");
}

function applyRemoteUserModelConfig(modelConfig?: unknown) {
    if (!modelConfig) return;
    const patch = sanitizeModelConfigPatch(modelConfig);
    if (!Object.keys(patch).length) return;
    useConfigStore.setState((state) => ({ config: { ...state.config, ...patch } }));
}

function resumeAccountSync(isCurrent: () => boolean, generation: number, userId: string, notifyReady: boolean) {
    if (!accountSync) throw new Error("账号同步运行时尚未绑定");
    installPendingMediaSync();
    accountSync.installRemoteUserDataAutoSync();
    if (notifyReady) {
        accountSync.scheduleRemoteUserDataSync();
        return;
    }
    void (async () => {
        try {
            const config = await fetchUserConfig();
            if (!isCurrent() || !isCurrentGeneration(generation)) return;
            applyRemoteUserModelConfig(config.modelConfig as unknown);
            const enabled = config.syncCapabilities?.userData === true;
            accountSync?.setRemoteUserDataSyncEnabled(enabled);
            useCanvasStore.getState().setSyncEnabled(enabled);
            if (!enabled) {
                useAssetStore.setState({ accountAssetsReady: true });
                return;
            }
            await accountSync?.initializeRemoteUserDataSession(userId);
            if (!isCurrent() || !isCurrentGeneration(generation)) return;
            await accountSync?.syncRemoteUserData(userId);
        } catch (error) {
            if (isCurrent() && isCurrentGeneration(generation)) {
                useAssetStore.setState({ accountAssetsReady: true });
                reportPersistFailure(error);
            }
        }
    })();
}

export type AccountSessionClearReason = "logout" | "expired" | "offline";

/** 登录 / 登出 / 本地失效统一入口。payload 为 null 表示回到 guest。 */
export async function applyAccountSession(
    payload: AccountSessionPayload,
    expectedSession = captureUserSession(true),
    reason: AccountSessionClearReason = payload ? "logout" : "logout",
) {
    if (!accountSync) throw new Error("账号同步运行时尚未绑定");
    const generation = ++sessionGeneration;
    const nextUserId = payload?.userId || "";
    const previousUserId = boundUserId;
    const isCurrent = () => isCurrentGeneration(generation);
    const forceIsolate = reason === "expired" || payload === null;

    if (payload && boundUserId === payload.userId) {
        setActiveUserScope(payload.userId, expectedSession);
        installPendingMediaSync();
        accountSync.installRemoteUserDataAutoSync();
        accountSync.scheduleRemoteUserDataSync();
        setAccountOperationsAccepted(true);
        return;
    }

    setAccountOperationsAccepted(false);
    if (boundUserId) {
        useAssetStore.getState().stopAccountAssetSync();
    }
    resetPendingMediaSync();
    accountSync.resetRemoteUserDataSync();

    // 切号/清会话第一步必须同步取消在途 Query、清空 Query 缓存并立刻清空账号级内存状态，
    // 绝不等待异步 switchUserStorageScope 完成才清内存，杜绝旧账号数据写入新账号作用域。
    void appQueryClient.cancelQueries();
    appQueryClient.clear();
    resetAccountScopedMemory();

    try {
        if (!(await switchUserStorageScope(payload?.userId || null, expectedSession, isCurrent))) return;
    } catch (error) {
        reportPersistFailure(error);
        if (!forceIsolate) {
            setAccountOperationsAccepted(true);
            throw error;
        }
        if (!isCurrent()) return;
        setActiveUserScope(payload?.userId || null, expectedSession);
    }
    if (!isCurrent()) return;

    boundUserId = nextUserId;
    await hydrateScopedStores(generation, nextUserId);
    if (!isCurrent()) return;

    setAccountOperationsAccepted(true);
    if (previousUserId !== nextUserId) {
        // 账号实际发生切换（登录/登出/切号）后静默刷新公开与当前用户组可见的模型目录，避免停留在旧账号渠道或空目录。
        const loadPublicSettings = useConfigStore.getState().loadPublicSettings;
        if (typeof loadPublicSettings === "function") void loadPublicSettings();
    }
    if (nextUserId && payload) resumeAccountSync(isCurrent, generation, nextUserId, false);
}

function reloadToAlignServerSession(reload?: () => void) {
    try {
        if (reload) {
            reload();
            return;
        }
        if (typeof window !== "undefined" && typeof window.location?.reload === "function") {
            window.location.reload();
        }
    } catch {
        // 测试或受限环境下忽略 reload 异常；上方已清空内存会话至安全态。
    }
}

/** 由 app 在构造运行时后绑定一次；测试可重复绑定。 */
export function bindAccountSession(sync: AccountSessionSync, options?: { reload?: () => void }) {
    accountSync = sync;
    bindAccountSessionCoordinator((action, userId, reason) => {
        if (action === "clear") {
            void applyAccountSession(null, captureUserSession(true), reason === "expired" ? "expired" : "logout").catch((error) => {
                reportPersistFailure(error);
            });
            return;
        }
        if (userId) {
            void applyAccountSession({ userId }).catch(() => {
                // 服务端 Cookie 已切换至新账号：严禁回滚 Zustand user 为旧账号造成前后端身份分裂，
                // 清空内存会话快照至安全态并整页重载，以重新对齐服务端真实 Cookie 会话。
                boundUserId = "";
                setAuthUserSnapshot(null);
                useUserStore.setState({ user: null, status: "guest", isReady: true, isLoading: false });
                resetAccountScopedMemory();
                reloadToAlignServerSession(options?.reload);
            });
        }
    });
}
