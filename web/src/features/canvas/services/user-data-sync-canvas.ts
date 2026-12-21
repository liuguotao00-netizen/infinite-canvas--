"use client";

import { currentAccountId } from "@/shared/auth/session-snapshot";
import { canvasContentHash, sameCanvasContent } from "@/features/canvas/lib/canvas-content";
import { rebaseCanvasLocalEdits } from "@/features/canvas/lib/merge";
import { waitForCanvasSync } from "@/features/canvas/lib/sync-recovery";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { appQueryClient } from "@/shared/lib/query-client";
import { ApiError } from "@/shared/api/client";
import { deleteRemoteAssets, getRemoteAssetsByIds, getRemoteCanvasProject, listRemoteAssetsPage } from "@/shared/api/user-data";
import { deleteCanvasProjects } from "@/shared/api/canvas-tasks";
import { parseAssetRecord } from "@/shared/lib/asset-record";
import { canvasEditLeases } from "@/features/canvas/services/canvas-edit-leases";
import { restoreRemoteTextNodeContents } from "@/shared/media/pending-media-sync";
import type { CanvasProject } from "@/shared/types/canvas";
import type { Asset } from "@/shared/types/asset";
import type { AssetStatePort, CanvasStatePort } from "@/shared/types/state-ports";
import { storeUnverifiedCanvasRecovery } from "@/features/canvas/services/sync/hydrate";
import type { PendingCanvasMutation } from "@/features/canvas/services/sync/mutations";

/** 画布与素材远端同步操作的依赖集合，由 `createUserDataSync` 注入共享状态与辅助函数。 */
type UserDataSyncCanvasDeps = {
    ports: { canvas: CanvasStatePort; asset: AssetStatePort };
    getActiveRemoteUserId: () => string;
    getSessionEpoch: () => number;
    isIncrementalSession: () => boolean;
    pendingCanvasMutations: Map<string, PendingCanvasMutation>;
    acknowledgedProjects: Map<string, CanvasProject>;
    acknowledgedAssets: Map<string, Asset>;
    verifiedProjects: Set<string>;
    remoteProjectLoadPromises: Map<string, { request: Promise<CanvasProject | undefined> }>;
    setSaveStatus: (id: string, status: "idle" | "pending" | "saving" | "saved" | "error", detail?: string) => void;
    hasRemoteUserDataSyncSession: () => boolean;
    withRemoteUserDataSyncExclusive: <T>(operation: () => Promise<T>) => Promise<T>;
    scheduleRemoteUserDataSync: () => void;
    persistPendingCanvasMutationJournal: () => Promise<void>;
    persistConfirmedCanvasBaselines: () => Promise<void>;
};

const CANVAS_DELETE_OUTBOX_KEY = "mfncanvas:canvas-delete-outbox";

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
 * 画布/素材远端同步操作集合：删除、按需加载素材、画布编辑态恢复与缓存。
 * 通过依赖对象访问运行时状态，避免把闭包逻辑继续堆在同步工厂主文件中。
 */
export function createUserDataSyncCanvasOps(deps: UserDataSyncCanvasDeps) {
    const { ports, pendingCanvasMutations, acknowledgedProjects, acknowledgedAssets, verifiedProjects, remoteProjectLoadPromises } = deps;
    let deleteOutbox: PendingCanvasDelete[] = [];
    let deleteOutboxLoadedScope = "";

    const outboxStorageKey = () => CANVAS_DELETE_OUTBOX_KEY;

    async function persistDeleteOutbox() {
        await scopedIndexedDbStorage(getActiveUserScope()).setItem(outboxStorageKey(), JSON.stringify(deleteOutbox));
    }

    async function loadDeleteOutbox() {
        const scope = getActiveUserScope();
        if (deleteOutboxLoadedScope === scope) return;
        deleteOutboxLoadedScope = scope;
        deleteOutbox = parseDeleteOutbox(await scopedIndexedDbStorage(scope).getItem(outboxStorageKey()));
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
            // 未登录只有本地画布：直接清理本地 durable 文档。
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
            await deleteCanvasProjects(remoteTargets);
        } catch (error) {
            const message = error instanceof Error ? error.message : "云端删除失败";
            deleteOutbox = deleteOutbox.map((entry) => (remoteTargets.includes(entry.projectId) ? { ...entry, error: message } : entry));
            await persistDeleteOutbox().catch(() => undefined);
            throw error;
        }
        for (const id of remoteTargets) {
            pendingCanvasMutations.delete(id);
            acknowledgedProjects.delete(id);
            void canvasEditLeases.yield(id);
        }
        await deps.persistPendingCanvasMutationJournal();
        await deps.persistConfirmedCanvasBaselines();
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
            if (pendingCanvasMutations.has(project.id)) return true;
            const baseline = acknowledgedProjects.get(project.id);
            if (!baseline) return true;
            return !sameCanvasContent(baseline, project);
        });
    }

    async function deleteAssetsWithRemoteSync(ids: string[]) {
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
            await deleteRemoteAssets(assetIds);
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
            throw error;
        }
        for (const id of assetIds) acknowledgedAssets.delete(id);
    }

    async function deleteAssetWithRemoteSync(id: string) {
        return deleteAssetsWithRemoteSync([id]);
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

    async function loadAssetsForUse(ids: Iterable<string>) {
        const requestedIds = [...new Set([...ids].map((id) => id.trim()).filter(Boolean))];
        if (!requestedIds.length) return;
        const loaded = new Set(ports.asset.getAssets().map((asset) => asset.id));
        const missing = requestedIds.filter((id) => !loaded.has(id));
        if (!missing.length) return;
        const epoch = deps.getSessionEpoch();
        if (!deps.getActiveRemoteUserId()) throw new Error("部分素材不存在或无权访问，请重新选择素材");
        await deps.withRemoteUserDataSyncExclusive(async () => {
            if (epoch !== deps.getSessionEpoch()) throw new Error("账号已切换，请重新读取素材");
            const { assets } = await getRemoteAssetsByIds(missing);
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
                        if (!current.has(asset.id)) current.set(asset.id, asset);
                        acknowledgedAssets.set(asset.id, asset);
                    }
                    return [...current.values()];
                });
            }
            const available = new Set(ports.asset.getAssets().map((asset) => asset.id));
            if (requestedIds.some((id) => !available.has(id))) throw new Error("部分素材不存在或无权访问，请重新选择素材");
        });
    }

    async function loadAssetLibraryPage(options: Parameters<typeof listRemoteAssetsPage>[0]) {
        const result = await listRemoteAssetsPage(options);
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

    async function loadCanvasProjectForEditing(id: string, options: { onLoad?: (project: CanvasProject) => void } = {}) {
        const existing = remoteProjectLoadPromises.get(id);
        if (existing) {
            return existing.request.then((loaded) => {
                if (loaded) options.onLoad?.(loaded);
                return loaded;
            });
        }
        const request = deps.withRemoteUserDataSyncExclusive(async () => {
            const local = ports.canvas.getProjects().find((project) => project.id === id) || null;
            if (!deps.hasRemoteUserDataSyncSession()) {
                if (local) options.onLoad?.(local);
                return local || undefined;
            }
            const journal = pendingCanvasMutations.get(id);
            if (journal && local) {
                options.onLoad?.(local);
                deps.scheduleRemoteUserDataSync();
                return local;
            }
            let remote: CanvasProject;
            try {
                const knownRemote = verifiedProjects.has(id) ? acknowledgedProjects.get(id) : undefined;
                remote = await restoreRemoteTextNodeContents((await getRemoteCanvasProject(id, knownRemote)).project);
            } catch (error) {
                if (error instanceof ApiError && error.status === 404 && local && (local.revision ?? 0) === 0) {
                    options.onLoad?.(local);
                    deps.scheduleRemoteUserDataSync();
                    return local;
                }
                throw error;
            }
            const hash = await canvasContentHash(remote);
            const cachedClean = Boolean(local?.remoteContentHash && local.remoteContentHash === (await canvasContentHash(local)));
            const dirty = Boolean(local && (!verifiedProjects.has(id) && deps.isIncrementalSession() ? !cachedClean : !sameCanvasContent(acknowledgedProjects.get(id), local)));
            let projected = remote;
            if (dirty && local && !sameCanvasContent(local, remote)) {
                const baseline = acknowledgedProjects.get(id) ?? pendingCanvasMutations.get(id)?.baseline;
                try {
                    if (!baseline && deps.isIncrementalSession() && !verifiedProjects.has(id)) {
                        await storeUnverifiedCanvasRecovery(scopedIndexedDbStorage(getActiveUserScope()), id, local, remote.revision);
                    }
                    projected = { ...rebaseCanvasLocalEdits(baseline, remote, local), remoteContentHash: hash, viewport: local.viewport || remote.viewport };
                } catch (error) {
                    throw error instanceof Error ? error : new Error("本地编辑与云端画布存在不可自动合并的冲突");
                }
                options.onLoad?.(projected);
                ports.canvas.updateProjects((projects) => (projects.some((item) => item.id === id) ? projects.map((item) => (item.id === id ? projected : item)) : [...projects, projected]));
                acknowledgedProjects.set(id, { ...remote, remoteContentHash: hash });
                verifiedProjects.add(id);
                await ports.canvas.flushPersistence();
                await deps.persistConfirmedCanvasBaselines();
                deps.scheduleRemoteUserDataSync();
                return projected;
            }
            const project = { ...remote, viewport: local?.viewport || remote.viewport || { x: 0, y: 0, k: 1 }, remoteContentHash: hash };
            options.onLoad?.(project);
            acknowledgedProjects.set(id, { ...remote, viewport: project.viewport, remoteContentHash: hash });
            verifiedProjects.add(id);
            ports.canvas.updateProjects((projects) => (projects.some((item) => item.id === id) ? projects.map((item) => (item.id === id ? project : item)) : [...projects, project]));
            deps.setSaveStatus(id, "saved");
            await ports.canvas.flushPersistence();
            await deps.persistConfirmedCanvasBaselines();
            return project;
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

    async function refreshRemoteCanvasProject(id: string) {
        return waitForCanvasSync(loadCanvasProjectForEditing(id));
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
        loadAssetLibraryPage,
        peekCanvasBaselineHash,
        loadCanvasProjectForEditing,
        refreshRemoteCanvasProject,
    };
}
