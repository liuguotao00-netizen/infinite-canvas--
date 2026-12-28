import { currentAccountId } from "@/shared/auth/session-snapshot";
import { canvasContentHash, sameCanvasContent } from "@/features/canvas/lib/canvas-content";
import { loadCanvasTextMerger, rebaseCanvasLocalEdits } from "@/features/canvas/lib/merge";
import { waitForCanvasSync } from "@/features/canvas/lib/sync-recovery";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { appQueryClient } from "@/shared/lib/query-client";
import { remoteErrorInfo, type CanvasRemoteAssetPageOptions, type CanvasRemotePort } from "@/features/canvas/services/ports/canvas-remote";
import { parseAssetRecord } from "@/shared/lib/asset-record";
import { canvasEditLeases } from "@/features/canvas/services/canvas-edit-leases";
import { applyCanvasOperationsToProject } from "@/features/canvas/lib/canvas-operations";
import { normalizeCanvasProject } from "@/features/canvas/lib/canvas-metadata";
import { decideAgentCanvasPatch } from "@/features/canvas/lib/canvas-agent-patch";
import type { CanvasAgentChangeEvent } from "@/shared/types/state-ports";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import type { CanvasNodeData, CanvasProject } from "@/shared/types/canvas";
import type { Asset } from "@/shared/types/asset";
import type { AssetStatePort, CanvasStatePort } from "@/shared/types/state-ports";
import { canvasAssetPrimaryResourceKey, collectCanvasMediaReferenceSets } from "@/features/canvas/lib/canvas-node-asset";
import type { CanvasMediaAssetService } from "@/features/canvas/services/canvas-media-assets";
import { preserveDeletedDraftRecovery, storeUnverifiedCanvasRecovery } from "@/features/canvas/services/sync/recovery";
import { verifyRemoteCanvasExistence, type ConfirmedRemoteCanvasDeletion } from "@/features/canvas/services/sync/remote-delete";
import { applyConfirmedRemoteCanvasDeletion } from "@/features/canvas/services/sync/remote-delete-apply";
import type { PendingCanvasMutation } from "@/features/canvas/services/sync/mutations";

/** 画布与素材远端同步操作的依赖集合，由 `createUserDataSync` 注入共享状态与辅助函数。 */
type UserDataSyncCanvasDeps = {
    ports: { canvas: CanvasStatePort; asset: AssetStatePort };
    remote: CanvasRemotePort;
    mediaAssets: CanvasMediaAssetService;
    getActiveRemoteUserId: () => string;
    getSessionEpoch: () => number;
    isIncrementalSession: () => boolean;
    pendingCanvasMutations: Map<string, PendingCanvasMutation>;
    acknowledgedProjects: Map<string, CanvasProject>;
    acknowledgedAssets: Map<string, Asset>;
    confirmedRemoteDeletions: Map<string, ConfirmedRemoteCanvasDeletion>;
    verifiedProjects: Set<string>;
    remoteProjectLoadPromises: Map<string, { request: Promise<CanvasProject | undefined> }>;
    deferredCanvasRefreshes: Map<string, number>;
    setSaveStatus: (id: string, status: "idle" | "pending" | "saving" | "saved" | "error" | "conflict", detail?: string) => void;
    hasRemoteUserDataSyncSession: () => boolean;
    withRemoteUserDataSyncExclusive: <T>(operation: () => Promise<T>) => Promise<T>;
    scheduleRemoteUserDataSync: () => void;
    persistPendingCanvasMutationJournal: (scope?: string, assertSession?: () => void) => Promise<void>;
    persistConfirmedCanvasBaselines: (scope?: string, assertSession?: () => void) => Promise<void>;
    markBaselineDirty?: (projectId: string) => void;
    markJournalDirty?: (projectId: string) => void;
    invalidateProjectCleanMarker?: (projectId: string) => void;
    notifyOutboxListeners?: () => void;
};

const CANVAS_DELETE_OUTBOX_KEY = "mfncanvas:canvas-delete-outbox";
const RESOURCE_KEY_BATCH_SIZE = 200;
const MAX_RESOURCE_KEY_LOOKUP_PAGES = 10;

type PendingCanvasDelete = {
    projectId: string;
    title?: string;
    requestedAt: string;
    error?: string;
};

function parseDeleteOutbox(raw: string | null): PendingCanvasDelete[] {
    if (!raw) return [];
    try {
        const parsed: unknown = JSON.parse(raw);
        if (!Array.isArray(parsed)) return [];
        return parsed.filter((item): item is PendingCanvasDelete =>
            Boolean(item && typeof item === "object" && typeof (item as { projectId?: unknown }).projectId === "string"),
        );
    } catch {
        return [];
    }
}

/**
 * 画布/素材远端同步操作集合：删除、按需加载素材、画布编辑态恢复与缓存、Agent 增量入口。
 * 通过依赖对象访问运行时状态；队列内复用不入队的批量加载与刷新步骤，避免重入同步队列。
 */
export function createUserDataSyncCanvasOps(deps: UserDataSyncCanvasDeps) {
    const { ports, remote, mediaAssets, pendingCanvasMutations, acknowledgedProjects, acknowledgedAssets, confirmedRemoteDeletions, verifiedProjects, remoteProjectLoadPromises, deferredCanvasRefreshes } = deps;
    let deleteOutbox: PendingCanvasDelete[] = [];
    let deleteOutboxLoadedScope = "";

    const outboxStorageKey = () => CANVAS_DELETE_OUTBOX_KEY;

    async function persistDeleteOutbox() {
        await scopedIndexedDbStorage(getActiveUserScope()).setItem(outboxStorageKey(), JSON.stringify(deleteOutbox));
        deps.notifyOutboxListeners?.();
    }

    async function loadDeleteOutbox() {
        const scope = getActiveUserScope();
        if (deleteOutboxLoadedScope === scope) return;
        deleteOutboxLoadedScope = scope;
        deleteOutbox = parseDeleteOutbox(await scopedIndexedDbStorage(scope).getItem(outboxStorageKey()));
        deps.notifyOutboxListeners?.();
    }

    /**
     * 本地优先删除：
     * 1. 先把 tombstone/outbox durable 写入当前账号 scope，不立即删除本地画布；
     * 2. 远端删除成功后清理本地文档与 pending journal/baseline，再移除 outbox；
     * 3. 远端失败保留 outbox 与错误信息并向上抛出（可重试/撤销），不吞错。
     */
    async function deleteCanvasProjectsWithRemoteSync(ids: string[]) {
        const projectIds = [...new Set(ids.map((id) => id.trim()).filter(Boolean))];
        if (!projectIds.length) return;
        const remoteUserId = deps.getActiveRemoteUserId();
        if (!remoteUserId || !currentAccountId()) {
            // 未登录只有本地画布：直接清理本地 durable 文档与内存空白草稿。
            ports.canvas.discardDraftProjects?.(projectIds);
            ports.canvas.updateProjects((projects) => projects.filter((project) => !projectIds.includes(project.id)));
            await ports.canvas.flushPersistence();
            void appQueryClient.invalidateQueries({ queryKey: ["canvas-library"] });
            return;
        }
        await loadDeleteOutbox();
        const projects = ports.canvas.getProjects();
        // 从未同步过云端的本地画布只需清理本地；已同步/有 baseline 的走 outbox + 远端确认。
        const remoteTargets = projectIds.filter((id) => {
            if (acknowledgedProjects.has(id) || pendingCanvasMutations.has(id)) return true;
            return (projects.find((item) => item.id === id)?.revision ?? 0) > 0;
        });
        const localOnly = projectIds.filter((id) => !remoteTargets.includes(id));
        if (localOnly.length) {
            ports.canvas.discardDraftProjects?.(localOnly);
            ports.canvas.updateProjects((list) => list.filter((project) => !localOnly.includes(project.id)));
            await ports.canvas.flushPersistence();
        }
        if (!remoteTargets.length) {
            void appQueryClient.invalidateQueries({ queryKey: ["canvas-library"] });
            return;
        }
        const existing = new Map(deleteOutbox.map((entry) => [entry.projectId, entry]));
        const now = new Date().toISOString();
        for (const projectId of remoteTargets) {
            const project = projects.find((item) => item.id === projectId);
            existing.set(projectId, { projectId, title: project?.title, requestedAt: existing.get(projectId)?.requestedAt || now, error: undefined });
        }
        deleteOutbox = [...existing.values()];
        await persistDeleteOutbox();
        try {
            await remote.deleteCanvasProjects(remoteTargets);
        } catch (error) {
            const message = error instanceof Error ? error.message : "云端删除失败";
            deleteOutbox = deleteOutbox.map((entry) => (remoteTargets.includes(entry.projectId) ? { ...entry, error: message } : entry));
            await persistDeleteOutbox().catch(() => undefined);
            throw error;
        }
        for (const id of remoteTargets) {
            pendingCanvasMutations.delete(id);
            acknowledgedProjects.delete(id);
            deferredCanvasRefreshes.delete(id);
            deps.invalidateProjectCleanMarker?.(id);
            void canvasEditLeases.releaseAll(id);
        }
        await deps.persistPendingCanvasMutationJournal();
        await deps.persistConfirmedCanvasBaselines();
        ports.canvas.discardDraftProjects?.(remoteTargets);
        ports.canvas.updateProjects((list) => list.filter((project) => !remoteTargets.includes(project.id)));
        await ports.canvas.flushPersistence();
        deleteOutbox = deleteOutbox.filter((entry) => !remoteTargets.includes(entry.projectId));
        await persistDeleteOutbox();
        void appQueryClient.invalidateQueries({ queryKey: ["canvas-library"] });
    }

    async function retryPendingCanvasDeletes() {
        if (!deps.getActiveRemoteUserId() || !currentAccountId()) return;
        await loadDeleteOutbox();
        const ids = deleteOutbox.map((entry) => entry.projectId);
        if (!ids.length) return;
        try {
            await deleteCanvasProjectsWithRemoteSync(ids);
        } catch {
            // 保留 outbox 与错误，等待下一次 online/手动重试。
        }
    }

    async function cancelPendingCanvasDeletes(ids: string[]) {
        await loadDeleteOutbox();
        const removeIds = new Set(ids);
        const next = deleteOutbox.filter((entry) => !removeIds.has(entry.projectId));
        if (next.length === deleteOutbox.length) return;
        deleteOutbox = next;
        await persistDeleteOutbox();
    }

    function listPendingCanvasDeletes() {
        return deleteOutbox.map((entry) => ({ ...entry }));
    }

    /** 本地未同步（pending）画布：用于画布列表只合并待同步项，不无条件追加全部本地缓存。 */
    function localPendingCanvasProjects() {
        const projects = ports.canvas.getProjects();
        const outboxIds = new Set(deleteOutbox.map((entry) => entry.projectId));
        return projects.filter((project) => {
            if (outboxIds.has(project.id)) return false;
            if (confirmedRemoteDeletions.has(project.id)) return false;
            if (pendingCanvasMutations.has(project.id)) return true;
            const baseline = acknowledgedProjects.get(project.id);
            if (!baseline) return true;
            return !sameCanvasContent(baseline, project);
        });
    }

    async function deleteAssetsWithRemoteSync(ids: string[], options?: { purge?: boolean }) {
        const assetIds = [...new Set(ids.map((id) => id.trim()).filter(Boolean))];
        if (!assetIds.length) return;
        const token = currentAccountId();
        if (!token) {
            await ports.asset.removeAssets(assetIds);
            return;
        }
        const previous = new Map(ports.asset.getAssets().map((asset) => [asset.id, asset]));
        // 本地先持久化移除（写 tombstone），远端失败则回滚内存并保留可重试错误。
        await ports.asset.removeAssets(assetIds);
        try {
            await remote.deleteAssets(assetIds, options);
        } catch (error) {
            for (const id of assetIds) acknowledgedAssets.delete(id);
            ports.asset.updateAssets((assets) => {
                const current = new Map(assets.map((asset) => [asset.id, asset]));
                for (const id of assetIds) {
                    const asset = previous.get(id);
                    if (asset && !current.has(id)) current.set(id, asset);
                }
                return [...current.values()];
            });
            // 远端拒绝（如 asset_in_use）时恢复本地持久化记录，避免内存恢复但刷新后丢失。
            await ports.asset.flushPersistence().catch(() => undefined);
            throw error;
        }
        for (const id of assetIds) acknowledgedAssets.delete(id);
        await mediaAssets.refreshTombstones().catch(() => undefined);
    }

    async function deleteAssetWithRemoteSync(id: string, options?: { purge?: boolean }) {
        return deleteAssetsWithRemoteSync([id], options);
    }

    function rememberAssetsForUse(items: Asset[]) {
        if (!items.length) return;
        ports.asset.updateAssets((assets) => {
            const current = new Map(assets.map((asset) => [asset.id, asset]));
            let changed = false;
            for (const asset of items) {
                if (!asset?.id || current.has(asset.id)) continue;
                current.set(asset.id, asset);
                if (!acknowledgedAssets.has(asset.id)) acknowledgedAssets.set(asset.id, asset);
                changed = true;
            }
            return changed ? [...current.values()] : assets;
        });
    }

    function localUnsyncedAssets(assets: Asset[]) {
        return assets.filter((asset) => {
            const baseline = acknowledgedAssets.get(asset.id);
            return !baseline || JSON.stringify(baseline) !== JSON.stringify(asset);
        });
    }

    /** 队列内复用：加载/刷新指定素材引用记录（不入同步队列）。 */
    async function loadAssetsForUseUnlocked(ids: Iterable<string>, options: { refresh?: boolean } = {}) {
        const requestedIds = [...new Set([...ids].map((id) => id.trim()).filter(Boolean))];
        if (!requestedIds.length) return;
        const loaded = new Set(ports.asset.getAssets().map((asset) => asset.id));
        const missing = options.refresh ? requestedIds : requestedIds.filter((id) => !loaded.has(id));
        if (!missing.length) return;
        const epoch = deps.getSessionEpoch();
        if (!deps.getActiveRemoteUserId()) throw new Error("部分素材不存在或无权访问，请重新选择素材");
        if (epoch !== deps.getSessionEpoch()) throw new Error("账号已切换，请重新读取素材");
        const { assets } = await remote.getAssetsByIds(missing);
        if (epoch !== deps.getSessionEpoch()) throw new Error("账号已切换，请重新读取素材");
        const parsed: Asset[] = [];
        for (const item of assets || []) {
            try {
                parsed.push(parseAssetRecord(item));
            } catch {
                /* skip invalid remote rows */
            }
        }
        if (parsed.length) {
            ports.asset.updateAssets((assets) => {
                const current = new Map(assets.map((asset) => [asset.id, asset]));
                for (const asset of parsed) {
                    if (options.refresh || !current.has(asset.id)) current.set(asset.id, asset);
                    acknowledgedAssets.set(asset.id, asset);
                }
                return [...current.values()];
            });
        }
        const available = new Set(ports.asset.getAssets().map((asset) => asset.id));
        if (requestedIds.some((id) => !available.has(id))) throw new Error("部分素材不存在或无权访问，请重新选择素材");
        await ports.asset.flushPersistence();
    }

    async function loadAssetsForUse(ids: Iterable<string>) {
        const epoch = deps.getSessionEpoch();
        await deps.withRemoteUserDataSyncExclusive(async () => {
            if (epoch !== deps.getSessionEpoch()) throw new Error("账号已切换，请重新读取素材");
            await loadAssetsForUseUnlocked(ids);
        });
    }

    /**
     * 队列内复用：按稳定资源键从远端匹配并加载既有素材。
     * - 优先调用 `POST /api/v1/assets/by-resource-keys`（单次按上限 200 分片查询，消灭串行分页风暴）；
     * - 若调用方仅提供旧分页能力则回退受 `MAX_RESOURCE_KEY_LOOKUP_PAGES` 最大页护栏保护的分页查找；
     * - 返回加载失败的资源键集合；调用方据此禁止自动补建，避免重复登记同一资源的素材。
     */
    async function loadAssetsByResourceKeysUnlocked(keys: Iterable<string>): Promise<Set<string>> {
        const epoch = deps.getSessionEpoch();
        const scope = getActiveUserScope();
        const assertSession = () => {
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) throw new Error("账号已切换，请重新读取素材");
        };
        const requested = [
            ...new Set(
                [...keys]
                    .map((key) => key.trim())
                    .filter((key) => key.startsWith("resource:") || /^https?:\/\//i.test(key)),
            ),
        ];
        const failed = new Set<string>();
        if (!requested.length) return failed;
        const loadedKeys = () =>
            new Set(
                ports.asset
                    .getAssets()
                    .map((asset) => canvasAssetPrimaryResourceKey(asset))
                    .filter((key): key is string => Boolean(key)),
            );
        const known = loadedKeys();
        const pending = requested.filter((key) => !known.has(key));
        if (!pending.length) return failed;
        if (!deps.getActiveRemoteUserId()) throw new Error("部分素材不存在或无权访问，请重新选择素材");

        let loadedAny = false;
        const mergeMatchedAssets = (matched: Asset[]) => {
            if (!matched.length) return;
            loadedAny = true;
            ports.asset.updateAssets((assets) => {
                const current = new Map(assets.map((asset) => [asset.id, asset]));
                let changed = false;
                for (const asset of matched) {
                    if (!current.has(asset.id)) {
                        current.set(asset.id, asset);
                        changed = true;
                    }
                    if (!acknowledgedAssets.has(asset.id)) acknowledgedAssets.set(asset.id, asset);
                }
                return changed ? [...current.values()] : assets;
            });
            for (const asset of matched) {
                const matchedKey = canvasAssetPrimaryResourceKey(asset);
                if (matchedKey) known.add(matchedKey);
            }
        };

        if (typeof remote.getAssetsByResourceKeys === "function") {
            const pendingSet = new Set(pending);
            for (let start = 0; start < pending.length; start += RESOURCE_KEY_BATCH_SIZE) {
                assertSession();
                const chunk = pending.slice(start, start + RESOURCE_KEY_BATCH_SIZE).filter((key) => !known.has(key));
                if (!chunk.length) continue;
                try {
                    const response = await remote.getAssetsByResourceKeys(chunk);
                    assertSession();
                    const matched: Asset[] = [];
                    for (const item of response?.assets || []) {
                        try {
                            const asset = parseAssetRecord(item);
                            const matchedKey = canvasAssetPrimaryResourceKey(asset);
                            if (matchedKey && pendingSet.has(matchedKey)) matched.push(asset);
                        } catch {
                            /* skip invalid remote rows */
                        }
                    }
                    mergeMatchedAssets(matched);
                } catch (error) {
                    if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) throw error;
                    if (remoteErrorInfo(error) && [401, 403].includes(remoteErrorInfo(error)?.status || 0)) throw error;
                    for (const key of chunk) {
                        if (!known.has(key)) failed.add(key);
                    }
                }
            }
            if (loadedAny) await ports.asset.flushPersistence();
            assertSession();
            return failed;
        }

        // 无批量接口（旧测试桩）时回退受最大页护栏保护的分页查找，禁止无上限串行翻页。
        const exactPageSize = 20;
        const fallbackQueries = (key: string) => {
            if (key.startsWith("resource:")) {
                const resourceId = key.slice("resource:".length);
                return resourceId ? [key, resourceId] : [key];
            }
            if (/^https?:\/\//i.test(key)) {
                try {
                    const pathname = new URL(key).pathname;
                    if (pathname && pathname !== "/") return [key, pathname];
                } catch {
                    /* ignore malformed url */
                }
            }
            return [key];
        };
        for (const key of pending) {
            assertSession();
            if (known.has(key)) continue;
            try {
                let keyMatched = false;
                let truncatedByPageGuard = false;
                for (const query of fallbackQueries(key)) {
                    if (keyMatched) break;
                    let pageNumber = 1;
                    while (!keyMatched) {
                        assertSession();
                        const page = await remote.listAssetsPage({ page: pageNumber, pageSize: exactPageSize, query });
                        assertSession();
                        const matched: Asset[] = [];
                        for (const item of page?.assets || []) {
                            try {
                                const asset = parseAssetRecord(item);
                                if (canvasAssetPrimaryResourceKey(asset) === key) matched.push(asset);
                            } catch {
                                /* skip invalid remote rows */
                            }
                        }
                        if (matched.length) {
                            keyMatched = true;
                            mergeMatchedAssets(matched);
                            break;
                        }
                        const remoteAssets = page?.assets || [];
                        const hasMore = typeof page?.hasMore === "boolean" ? page.hasMore : remoteAssets.length >= exactPageSize;
                        if (!hasMore || remoteAssets.length === 0) break;
                        if (pageNumber >= MAX_RESOURCE_KEY_LOOKUP_PAGES) {
                            truncatedByPageGuard = true;
                            break;
                        }
                        pageNumber += 1;
                    }
                }
                if (!keyMatched && truncatedByPageGuard) failed.add(key);
            } catch (error) {
                if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) throw error;
                if (remoteErrorInfo(error) && [401, 403].includes(remoteErrorInfo(error)?.status || 0)) throw error;
                failed.add(key);
            }
        }
        if (loadedAny) await ports.asset.flushPersistence();
        assertSession();
        return failed;
    }

    /** 同步/恢复预检：先核实显式 assetId，再按资源键匹配远端既有素材；返回未核实集合供绑定阶段决定是否允许补建。 */
    async function preloadCanvasMediaReferencesUnlocked(nodes: readonly CanvasNodeData[], options: { refreshAssetIds?: boolean } = {}) {
        const epoch = deps.getSessionEpoch();
        const scope = getActiveUserScope();
        const refs = collectCanvasMediaReferenceSets(nodes);
        const failedAssetIds = new Set<string>();
        const failedResourceKeys = new Set<string>();
        if (!refs.assetIds.size && !refs.resourceKeys.size) return { failedAssetIds, failedResourceKeys };
        const loadedIds = new Set(ports.asset.getAssets().map((asset) => asset.id));
        const missingIds = [...refs.assetIds].filter((id) => options.refreshAssetIds || !loadedIds.has(id));
        if (missingIds.length) {
            try {
                await loadAssetsForUseUnlocked(missingIds, options.refreshAssetIds ? { refresh: true } : undefined);
            } catch (error) {
                if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) throw error;
                if (remoteErrorInfo(error) && [401, 403].includes(remoteErrorInfo(error)?.status || 0)) throw error;
                const nowLoaded = new Set(ports.asset.getAssets().map((asset) => asset.id));
                for (const id of missingIds) if (!nowLoaded.has(id)) failedAssetIds.add(id);
            }
        }
        for (const key of await loadAssetsByResourceKeysUnlocked(refs.resourceKeys)) failedResourceKeys.add(key);
        return { failedAssetIds, failedResourceKeys };
    }

    async function loadAssetLibraryPage(options: CanvasRemoteAssetPageOptions) {
        const result = await remote.listAssetsPage(options);
        const assets: Asset[] = [];
        for (const item of result.assets || []) {
            try {
                assets.push(parseAssetRecord(item));
            } catch {
                /* skip invalid list rows */
            }
        }
        return { ...result, assets };
    }

    /** 供调试/测试：当前确认基线是否覆盖某画布。 */
    async function peekCanvasBaselineHash(id: string) {
        const baseline = acknowledgedProjects.get(id);
        return baseline ? canvasContentHash(baseline) : null;
    }

    /** 确认远端删除后按顺序清理：协调层基于最新本地内容写恢复副本与清理意图，成功后才清理本地状态。 */
    async function cleanupConfirmedRemoteDeletedProjectUnlocked(id: string, cloudRevision?: number) {
        const epoch = deps.getSessionEpoch();
        const scope = getActiveUserScope();
        const token = currentAccountId();
        const assertSession = () => {
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope() || (token && token !== currentAccountId())) {
                throw new Error("账号已切换，已停止旧会话保存");
            }
        };
        const latest = ports.canvas.getProjects().find((project) => project.id === id);
        if (!latest) return "already_absent" as const;
        const result = await applyConfirmedRemoteCanvasDeletion(
            {
                ports,
                pendingCanvasMutations,
                acknowledgedProjects,
                confirmedRemoteDeletions,
                verifiedProjects,
                deferredCanvasRefreshes,
                persistPendingCanvasMutationJournal: deps.persistPendingCanvasMutationJournal,
                persistConfirmedCanvasBaselines: deps.persistConfirmedCanvasBaselines,
                setSaveStatus: deps.setSaveStatus,
                releaseCanvasLeases: (projectId) => {
                    void canvasEditLeases.releaseAll(projectId);
                },
            },
            { projectId: id, cloudRevision, scope, assertSession, storage: scopedIndexedDbStorage(scope) },
        );
        assertSession();
        return result.status;
    }

    /** 队列内复用的画布远端刷新（不入同步队列）；存在未确认提交时只合并刷新意图并等待回执核对。 */
    async function loadCanvasProjectForEditingUnlocked(
        id: string,
        options: { onLoad?: (project: CanvasProject) => void; targetRevision?: number; originKind?: "remote" | "agent" } = {},
    ) {
        const epoch = deps.getSessionEpoch();
        const scope = getActiveUserScope();
        const changeOrigin = options.originKind === "agent" ? ({ kind: "agent" } as const) : ({ kind: "remote" } as const);
        const localAtStart = ports.canvas.getProjects().find((project) => project.id === id) || null;
        if (!deps.hasRemoteUserDataSyncSession()) {
            if (localAtStart) options.onLoad?.(localAtStart);
            return localAtStart || undefined;
        }
        if (pendingCanvasMutations.has(id)) {
            // 未确认写入优先核对原 journal 回执：合并延迟刷新意图与最高目标 revision，不提前叠加远端快照。
            const target = Math.max(deferredCanvasRefreshes.get(id) ?? 0, options.targetRevision ?? 0, (localAtStart?.revision ?? 0) + 1);
            deferredCanvasRefreshes.set(id, target);
            deps.scheduleRemoteUserDataSync();
            return localAtStart || undefined;
        }
        let remoteProject: CanvasProject;
        try {
            const             knownRemote = verifiedProjects.has(id) ? acknowledgedProjects.get(id) : undefined;
            remoteProject = normalizeCanvasProject(
                await remote.restoreRemoteTextNodeContents((await remote.getCanvasProject(id, knownRemote)).project),
            );
        } catch (error) {            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return;
            if (remoteErrorInfo(error)?.status === 404 && localAtStart) {
                const latestAt404 = ports.canvas.getProjects().find((project) => project.id === id) || localAtStart;
                const pendingBaseline = pendingCanvasMutations.get(id)?.baseline;
                const acknowledgedBaseline = acknowledgedProjects.get(id) ?? pendingBaseline;
                if (!acknowledgedBaseline) {
                    if ((latestAt404.revision ?? 0) <= 0) {
                        // 从未发布的本地草稿：404 不代表远端删除，保留本地并排队创建。
                        options.onLoad?.(latestAt404);
                        deps.scheduleRemoteUserDataSync();
                        return latestAt404;
                    }
                    // 只有数字 revision 不足以确认云端基线或删除事实。
                    deps.setSaveStatus(id, "conflict", "未确认云端基线，单次 404 不清理本地草稿，已保留待核对");
                    options.onLoad?.(latestAt404);
                    return latestAt404;
                }
                // 单次 404/权限错误都不足为证：必须再向权威状态核实删除事实。
                const existence = await verifyRemoteCanvasExistence(remote, id);
                if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return;
                const latest = ports.canvas.getProjects().find((project) => project.id === id);
                if (!latest) return undefined;
                if (existence === "deleted") {
                    try {
                        const cleanupResult = await cleanupConfirmedRemoteDeletedProjectUnlocked(id, acknowledgedBaseline.revision);
                        if (cleanupResult === "confirmed_deleted" || cleanupResult === "already_absent") return undefined;
                        const latestAfterCleanup = ports.canvas.getProjects().find((project) => project.id === id);
                        if (latestAfterCleanup) {
                            options.onLoad?.(latestAfterCleanup);
                            return latestAfterCleanup;
                        }
                        return undefined;
                    } catch (cleanupError) {
                        if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return;
                        const message = cleanupError instanceof Error ? cleanupError.message : "未知错误";
                        deps.setSaveStatus(id, "error", `本地恢复副本或清理记录写入失败，已保留画布与待同步日志：${message}`);
                        throw cleanupError;
                    }
                }
                deps.setSaveStatus(
                    id,
                    "conflict",
                    existence === "exists"
                        ? "云端画布暂时无法读取，已保留本地草稿与待同步日志待核对"
                        : "无法确认云端画布删除状态，已保留本地草稿与待同步日志待核对",
                );
                options.onLoad?.(latest);
                return latest;
            }
            throw error;
        }
        try {
            await preloadCanvasMediaReferencesUnlocked([...remoteProject.nodes, ...(localAtStart?.nodes || [])]);
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return;
        } catch (error) {
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return;
            // 素材预检失败不阻断画布读取；未核实节点保持原绑定，后续同步/恢复继续核实，禁止重复登记。
        }
        // 拉取远端期间本地仍可能继续编辑，合并时必须以最新本地状态为准，避免覆盖请求期间的新编辑。
        const hash = await canvasContentHash(remoteProject);
        const probe = structuredClone(ports.canvas.getProjects().find((project) => project.id === id));
        const cachedHash = probe?.remoteContentHash && (await canvasContentHash(probe));
        if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return;
        const local = ports.canvas.getProjects().find((project) => project.id === id);
        if (localAtStart && !local) return;
        const cachedClean = Boolean(cachedHash && cachedHash === local?.remoteContentHash && sameCanvasContent(probe, local!));
        const dirty = Boolean(local && (!verifiedProjects.has(id) && deps.isIncrementalSession() ? !cachedClean : !sameCanvasContent(acknowledgedProjects.get(id), local)));
        let project: CanvasProject;
        if (dirty && local && !sameCanvasContent(local, remoteProject)) {
            const baseline = acknowledgedProjects.get(id) ?? pendingCanvasMutations.get(id)?.baseline;
            try {
                const textMerger = await loadCanvasTextMerger();
                if (!baseline && deps.isIncrementalSession() && !verifiedProjects.has(id)) {
                    await storeUnverifiedCanvasRecovery(scopedIndexedDbStorage(getActiveUserScope()), id, local, remoteProject.revision, "unverified_merge");
                }
                if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return;
                const latest = ports.canvas.getProjects().find((item) => item.id === id);
                if (!latest) return;
                await preserveDeletedDraftRecovery(id, baseline, remoteProject, latest, remoteProject.revision);
                project = { ...rebaseCanvasLocalEdits(baseline, remoteProject, latest, textMerger), remoteContentHash: hash, viewport: latest.viewport || remoteProject.viewport };
            } catch (error) {
                throw error instanceof Error ? error : new Error("本地编辑与云端画布存在不可自动合并的冲突");
            }
            const bound = mediaAssets.bindNodes({ canvasId: id, previousNodes: local.nodes, nodes: project.nodes, source: "remote", allowRegister: false });
            if (bound.changedNodeIds.length) project = { ...project, nodes: bound.nodes };
            runWithCanvasChangeOrigin(changeOrigin, () => {
                ports.canvas.updateProjects((projects) => (projects.some((item) => item.id === id) ? projects.map((item) => (item.id === id ? project : item)) : [...projects, project]));
            });
            acknowledgedProjects.set(id, { ...remoteProject, remoteContentHash: hash });
            deps.markBaselineDirty?.(id);
            deps.invalidateProjectCleanMarker?.(id);
            verifiedProjects.add(id);
            options.onLoad?.(project);
            await ports.canvas.flushPersistence();
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return;
            await deps.persistConfirmedCanvasBaselines();
            deps.scheduleRemoteUserDataSync();
            return project;
        }
        let cleanProject: CanvasProject = { ...remoteProject, viewport: local?.viewport || remoteProject.viewport || { x: 0, y: 0, k: 1 }, remoteContentHash: hash };
        const boundClean = mediaAssets.bindNodes({ canvasId: id, previousNodes: local?.nodes, nodes: cleanProject.nodes, source: "remote", allowRegister: false });
        if (boundClean.changedNodeIds.length) cleanProject = { ...cleanProject, nodes: boundClean.nodes };
        acknowledgedProjects.set(id, { ...remoteProject, viewport: cleanProject.viewport, remoteContentHash: hash });
        deps.markBaselineDirty?.(id);
        deps.invalidateProjectCleanMarker?.(id);
        verifiedProjects.add(id);
        runWithCanvasChangeOrigin(changeOrigin, () => {
            ports.canvas.updateProjects((projects) => (projects.some((item) => item.id === id) ? projects.map((item) => (item.id === id ? cleanProject : item)) : [...projects, cleanProject]));
        });
        options.onLoad?.(cleanProject);
        deps.setSaveStatus(id, "saved");
        await ports.canvas.flushPersistence();
        if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return;
        await deps.persistConfirmedCanvasBaselines();
        return cleanProject;
    }

    /** 收据确认/拒绝处理后，按最新基线最多补一次所需刷新；期间有新变更则保留下一轮。 */
    async function flushDeferredCanvasRefreshUnlocked(id: string) {
        const target = deferredCanvasRefreshes.get(id);
        if (target === undefined) return;
        if (!deps.hasRemoteUserDataSyncSession()) return;
        if (pendingCanvasMutations.has(id)) return;
        deferredCanvasRefreshes.delete(id);
        const local = ports.canvas.getProjects().find((project) => project.id === id);
        if (local && verifiedProjects.has(id) && (local.revision ?? 0) >= target) return;
        await loadCanvasProjectForEditingUnlocked(id, { targetRevision: target });
        if (pendingCanvasMutations.has(id)) return;
        deferredCanvasRefreshes.delete(id);
    }

    async function loadCanvasProjectForEditing(id: string, options: { onLoad?: (project: CanvasProject) => void; targetRevision?: number; originKind?: "remote" | "agent" } = {}) {
        const existing = remoteProjectLoadPromises.get(id);
        if (existing) {
            return existing.request.then((loaded) => {
                if (loaded) options.onLoad?.(loaded);
                return loaded;
            });
        }
        const epoch = deps.getSessionEpoch();
        const scope = getActiveUserScope();
        const request = deps.withRemoteUserDataSyncExclusive(async () => {
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return;
            return loadCanvasProjectForEditingUnlocked(id, options);
        });
        const entry = { request };
        remoteProjectLoadPromises.set(id, entry);
        void request.then(
            () => {
                if (remoteProjectLoadPromises.get(id) === entry) remoteProjectLoadPromises.delete(id);
            },
            () => {
                if (remoteProjectLoadPromises.get(id) === entry) remoteProjectLoadPromises.delete(id);
            },
        );
        return request;
    }

    async function refreshRemoteCanvasProject(id: string, targetRevision?: number) {
        return waitForCanvasSync(loadCanvasProjectForEditing(id, { targetRevision }));
    }

    /** Agent 已提交画布增量：版本连续则应用到远端基线并经 merge.ts 重放本地编辑；缺口/冲突/未确认写入则回读或延迟核对。 */
    async function applyRemoteAgentCanvasChangeUnlocked(canvasId: string, event: CanvasAgentChangeEvent) {
        const epoch = deps.getSessionEpoch();
        const scope = getActiveUserScope();
        if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return "stale" as const;
        if (pendingCanvasMutations.has(canvasId)) {
            const target = Math.max(deferredCanvasRefreshes.get(canvasId) ?? 0, event.revision ?? 0, (ports.canvas.getProjects().find((project) => project.id === canvasId)?.revision ?? 0) + 1);
            deferredCanvasRefreshes.set(canvasId, target);
            deps.scheduleRemoteUserDataSync();
            return "deferred" as const;
        }
        const acknowledged = acknowledgedProjects.get(canvasId);
        if (!deps.hasRemoteUserDataSyncSession() || !acknowledged || !verifiedProjects.has(canvasId)) {
            await loadCanvasProjectForEditingUnlocked(canvasId, { targetRevision: event.revision, originKind: "agent" });
            return "reloaded" as const;
        }
        const decision = decideAgentCanvasPatch({ canvasId, acknowledgedRevision: acknowledged.revision ?? 0, event });
        if (decision.kind === "skip") return "skipped" as const;
        if (decision.kind === "reload") {
            await loadCanvasProjectForEditingUnlocked(canvasId, { targetRevision: event.revision, originKind: "agent" });
            return "reloaded" as const;
        }
        try {
            const base = structuredClone(acknowledged);
            const next = applyCanvasOperationsToProject(base, decision.operations, decision.revision);
            const hash = await canvasContentHash(next);
            const remoteNext: CanvasProject = { ...next, remoteContentHash: hash };
            const textMerger = await loadCanvasTextMerger();
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return "stale" as const;
            const latest = ports.canvas.getProjects().find((project) => project.id === canvasId);
            if (!latest) return "missing" as const;
            await preserveDeletedDraftRecovery(canvasId, base, remoteNext, latest, remoteNext.revision);
            let merged = rebaseCanvasLocalEdits(base, remoteNext, latest, textMerger);
            const bound = mediaAssets.bindNodes({ canvasId, previousNodes: latest.nodes, nodes: merged.nodes, source: "remote", allowRegister: false });
            merged = normalizeCanvasProject({ ...merged, nodes: bound.nodes, viewport: latest.viewport || merged.viewport });
            runWithCanvasChangeOrigin({ kind: "agent" }, () => {
                ports.canvas.updateProjects((projects) => projects.map((item) => (item.id === canvasId ? merged : item)));
            });
            acknowledgedProjects.set(canvasId, structuredClone(remoteNext));
            deps.markBaselineDirty?.(canvasId);
            deps.invalidateProjectCleanMarker?.(canvasId);
            verifiedProjects.add(canvasId);
            await ports.canvas.flushPersistence();
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return "stale" as const;
            await deps.persistConfirmedCanvasBaselines();
            if (!sameCanvasContent(remoteNext, merged)) {
                deps.setSaveStatus(canvasId, "pending");
                deps.scheduleRemoteUserDataSync();
            } else {
                deps.setSaveStatus(canvasId, "saved");
            }
            return "applied" as const;
        } catch {
            await loadCanvasProjectForEditingUnlocked(canvasId, { targetRevision: decision.revision, originKind: "agent" });
            return "reloaded" as const;
        }
    }

    async function applyRemoteAgentCanvasChange(canvasId: string, event: CanvasAgentChangeEvent) {
        const epoch = deps.getSessionEpoch();
        const scope = getActiveUserScope();
        return deps.withRemoteUserDataSyncExclusive(async () => {
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) return "stale" as const;
            return applyRemoteAgentCanvasChangeUnlocked(canvasId, event);
        });
    }

    return {
        deleteCanvasProjectsWithRemoteSync,
        deleteAssetsWithRemoteSync,
        deleteAssetWithRemoteSync,
        rememberAssetsForUse,
        localUnsyncedAssets,
        localPendingCanvasProjects,
        listPendingCanvasDeletes,
        cancelPendingCanvasDeletes,
        retryPendingCanvasDeletes,
        loadPendingCanvasDeletes: loadDeleteOutbox,
        loadAssetsForUse,
        loadAssetsForUseUnlocked,
        loadAssetsByResourceKeysUnlocked,
        preloadCanvasMediaReferencesUnlocked,
        loadAssetLibraryPage,
        peekCanvasBaselineHash,
        loadCanvasProjectForEditing,
        loadCanvasProjectForEditingUnlocked,
        flushDeferredCanvasRefreshUnlocked,
        refreshRemoteCanvasProject,
        applyRemoteAgentCanvasChange,
    };
}
