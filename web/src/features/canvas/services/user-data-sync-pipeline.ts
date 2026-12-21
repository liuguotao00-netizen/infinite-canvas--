"use client";

import { currentAccountId } from "@/shared/auth/session-snapshot";
import { ApiError } from "@/shared/api/client";
import { getRemoteCanvasProject, upsertRemoteAsset } from "@/shared/api/user-data";
import { canvasEditLeases } from "@/features/canvas/services/canvas-edit-leases";
import { canvasContentHash, sameCanvasContent } from "@/features/canvas/lib/canvas-content";
import { buildCanvasOperations } from "@/features/canvas/lib/canvas-operations";
import { canvasEditLeaseConflictNodeIds, projectCanvasJournalStagedProjection, rebaseCanvasLocalEdits } from "@/features/canvas/lib/merge";
import { appQueryClient } from "@/shared/lib/query-client";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { ensureRemoteResourceReferences, restoreRemoteTextNodeContents } from "@/shared/media/pending-media-sync";
import { storeUnverifiedCanvasRecovery } from "@/features/canvas/services/sync/hydrate";
import { submitCanvasMutationBatches } from "@/features/canvas/services/canvas-mutation-batches";
import {
    applyCanvasOperationsReplayingConcurrentWrites,
    createCanvasMutationId,
    type PendingCanvasMutation,
} from "@/features/canvas/services/sync/mutations";
import { canReconcileCanvasRejection, formatCanvasSyncError, isRetryableRemoteSyncError } from "@/features/canvas/services/sync/retry";
import type { CanvasProject } from "@/shared/types/canvas";
import type { Asset } from "@/shared/types/asset";
import type { AssetStatePort, CanvasStatePort } from "@/shared/types/state-ports";

/** 画布同步保存流水线依赖：由同步工厂注入端口、共享状态与持久化回调。 */
type UserDataSyncPipelineDeps = {
    ports: { canvas: CanvasStatePort; asset: AssetStatePort };
    getSessionEpoch: () => number;
    setSaveStatus: (id: string, status: "idle" | "pending" | "saving" | "saved" | "error" | "conflict", detail?: string) => void;
    pendingCanvasMutations: Map<string, PendingCanvasMutation>;
    acknowledgedProjects: Map<string, CanvasProject>;
    acknowledgedAssets: Map<string, Asset>;
    verifiedProjects: Set<string>;
    persistPendingCanvasMutationJournal: () => Promise<void>;
    persistConfirmedCanvasBaselines: () => Promise<void>;
    enqueueDirtyProjects: (projects: CanvasProject[]) => void;
    markSyncQueued: () => void;
};

/**
 * 创建画布保存流水线：提交 journal 变更、按批提交与冲突回放、拉取远端对齐本地编辑。
 * 所有会话纪元与映射表都通过依赖对象读取，避免模块内持有可变全局状态。
 */
export function createUserDataSyncPipeline(deps: UserDataSyncPipelineDeps) {
    const {
        ports,
        setSaveStatus,
        pendingCanvasMutations,
        acknowledgedProjects,
        acknowledgedAssets,
        verifiedProjects,
        persistPendingCanvasMutationJournal,
        persistConfirmedCanvasBaselines,
        enqueueDirtyProjects,
    } = deps;

    async function submitCanvasMutation(entry: PendingCanvasMutation) {
        const epoch = deps.getSessionEpoch();
        const scope = getActiveUserScope();
        const assertSession = () => {
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) throw new Error("账号已切换，已停止旧会话保存");
        };
        const nodeIds = new Set(
            entry.request.operations.flatMap((operation) => {
                if (operation.type === "create_node") return [operation.node.id];
                if (operation.type === "patch_node" || operation.type === "remove_node") return [operation.id];
                return [];
            }),
        );
        const editProofs = nodeIds.size ? await canvasEditLeases.proofs(entry.projectId, nodeIds, entry.request.editProofs) : [];
        entry.request = { ...entry.request, ...(editProofs.length ? { editProofs } : {}) };
        entry.editVersions = canvasEditLeases.versions(entry.projectId);

        return submitCanvasMutationBatches(entry, {
            persist: persistPendingCanvasMutationJournal,
            assertSession,
            newId: createCanvasMutationId,
            send: async (request) => applyCanvasOperationsReplayingConcurrentWrites(entry.projectId, request, assertSession),
        });
    }

    async function reconcileCanvasLocalEdits(id: string, rejected?: PendingCanvasMutation) {
        const epoch = deps.getSessionEpoch();
        const scope = getActiveUserScope();
        const ensureSession = () => {
            if (epoch !== deps.getSessionEpoch() || scope !== getActiveUserScope()) throw new Error("账号已切换，已停止画布恢复");
        };
        setSaveStatus(id, "saving", "正在对齐云端画布");
        const remote = await restoreRemoteTextNodeContents((await getRemoteCanvasProject(id)).project);
        ensureSession();
        const hash = await canvasContentHash(remote);
        ensureSession();
        const local = ports.canvas.getProjects().find((project) => project.id === id);
        if (!local) throw new Error("画布已关闭");
        const baseline = rejected?.baseline ?? acknowledgedProjects.get(id);
        let project = { ...rebaseCanvasLocalEdits(baseline, remote, local), remoteContentHash: hash };
        const acknowledged = { ...remote, remoteContentHash: hash };
        if (rejected) {
            const prepared = await ensureRemoteResourceReferences(project);
            ensureSession();
            const operations = buildCanvasOperations(acknowledged, prepared as CanvasProject);
            const replacement: PendingCanvasMutation = {
                projectId: id,
                request: { mutationId: createCanvasMutationId(), operations },
                baseline: acknowledged,
                prepared: prepared as CanvasProject,
                localPrepared: project,
                rebaseSource: local,
                editVersions: canvasEditLeases.versions(id),
                editSession: canvasEditLeases.session(),
                createdAt: new Date().toISOString(),
            };
            if (!operations.length) {
                pendingCanvasMutations.delete(id);
            } else {
                pendingCanvasMutations.set(id, replacement);
                try {
                    await persistPendingCanvasMutationJournal();
                } catch (error) {
                    if (epoch === deps.getSessionEpoch() && rejected) pendingCanvasMutations.set(id, rejected);
                    throw error;
                }
            }
            ensureSession();
            const latest = ports.canvas.getProjects().find((item) => item.id === id);
            if (latest && latest !== local) {
                project = { ...rebaseCanvasLocalEdits(local, project, latest), remoteContentHash: hash };
            }
        }
        ports.canvas.updateProjects((projects) => projects.map((item) => (item.id === id ? { ...project, viewport: local.viewport || project.viewport } : item)));
        acknowledgedProjects.set(id, acknowledged);
        await persistConfirmedCanvasBaselines();
        verifiedProjects.add(id);
        await ports.canvas.flushPersistence();
        ensureSession();
        const latest = ports.canvas.getProjects().find((item) => item.id === id);
        if (latest && !sameCanvasContent(acknowledged, latest)) {
            enqueueDirtyProjects([latest]);
            await persistPendingCanvasMutationJournal();
            deps.markSyncQueued();
        }
        setSaveStatus(id, pendingCanvasMutations.has(id) || (latest && !sameCanvasContent(acknowledged, latest)) ? "pending" : "saved");
    }

    async function drainRemoteUserDataChanges(options: { projectId?: string | readonly string[] } = {}) {
        const filter =
            options.projectId === undefined
                ? undefined
                : new Set(typeof options.projectId === "string" ? [options.projectId] : [...options.projectId]);
        const epoch = deps.getSessionEpoch();
        const token = currentAccountId();
        if (!token) throw new Error("请先登录");

        // 1) 媒体先推
        const assetsBefore = ports.asset.getAssets();
        const projectsBefore = ports.canvas.getProjects().filter((project) => !filter || filter.has(project.id));
        const preparedBundle = await ensureRemoteResourceReferences({ assets: assetsBefore, projects: projectsBefore });
        if (epoch !== deps.getSessionEpoch()) throw new Error("账号已切换，已停止旧会话保存");
        if (preparedBundle.assets !== assetsBefore) ports.asset.setAssets(preparedBundle.assets as Asset[]);
        if (preparedBundle.projects !== projectsBefore) {
            const byId = new Map((preparedBundle.projects as CanvasProject[]).map((project) => [project.id, project]));
            ports.canvas.updateProjects((projects) => projects.map((project) => byId.get(project.id) || project));
        }

        // 2) 素材
        for (const asset of ports.asset.getAssets()) {
            if (epoch !== deps.getSessionEpoch()) throw new Error("账号已切换，已停止旧会话保存");
            const baseline = acknowledgedAssets.get(asset.id);
            if (baseline && JSON.stringify(baseline) === JSON.stringify(asset)) continue;
            const ensured = await ensureRemoteResourceReferences(asset);
            await upsertRemoteAsset(ensured);
            acknowledgedAssets.set(asset.id, ensured);
            if (ensured !== asset) {
                ports.asset.updateAssets((assets) => assets.map((item) => (item.id === asset.id ? ensured : item)));
            }
        }

        // 3) 画布 journal
        const live = ports.canvas.getProjects().filter((project) => !filter || filter.has(project.id));
        enqueueDirtyProjects(live);
        await persistPendingCanvasMutationJournal();

        for (const [projectId, entry] of [...pendingCanvasMutations.entries()]) {
            if (filter && !filter.has(projectId)) continue;
            if (epoch !== deps.getSessionEpoch()) throw new Error("账号已切换，已停止旧会话保存");
            setSaveStatus(projectId, "saving", "正在保存到云端");
            try {
                let current = ports.canvas.getProjects().find((project) => project.id === projectId);
                if (!current) throw new Error("画布已关闭，停止提交操作");
                const projected = projectCanvasJournalStagedProjection(entry, current);
                if (projected) {
                    ports.canvas.updateProjects((projects) =>
                        projects.map((item) => (item.id === projectId ? { ...projected, viewport: current!.viewport || projected.viewport } : item)),
                    );
                    await ports.canvas.flushPersistence();
                    if (epoch !== deps.getSessionEpoch()) throw new Error("账号已切换，已停止旧会话保存");
                    current = ports.canvas.getProjects().find((project) => project.id === projectId);
                    if (!current) throw new Error("画布已关闭，停止提交操作");
                }
                const preparedProject = await ensureRemoteResourceReferences(entry.localPrepared);
                entry.prepared = preparedProject;
                const baseline = entry.baseline || acknowledgedProjects.get(projectId);
                entry.editVersions = entry.editSession === canvasEditLeases.session() ? entry.editVersions : undefined;
                entry.request = {
                    mutationId: entry.request.mutationId,
                    operations: buildCanvasOperations(baseline, preparedProject),
                    editProofs: entry.request.editProofs,
                };
                if (!entry.request.operations.length) {
                    pendingCanvasMutations.delete(projectId);
                    acknowledgedProjects.set(projectId, preparedProject);
                    setSaveStatus(projectId, "saved");
                    continue;
                }
                const result = await submitCanvasMutation(entry);
                const revision = result.revision || result.project.revision;
                const next: CanvasProject = {
                    ...preparedProject,
                    ...(result.project || {}),
                    revision,
                };
                ports.canvas.updateProjects((projects) => projects.map((item) => (item.id === projectId ? { ...item, ...next, revision } : item)));
                acknowledgedProjects.set(projectId, next);
                pendingCanvasMutations.delete(projectId);
                if (entry.editVersions) canvasEditLeases.acknowledged(projectId, entry.editVersions);
                setSaveStatus(projectId, "saved");
                verifiedProjects.add(projectId);
                await persistPendingCanvasMutationJournal();
                await persistConfirmedCanvasBaselines();
                void canvasEditLeases.yield(projectId);
                void appQueryClient.invalidateQueries({ queryKey: ["canvas-library"] });
            } catch (error) {
                const detail = formatCanvasSyncError(error);
                const markConflict = async () => {
                    const local = ports.canvas.getProjects().find((project) => project.id === projectId);
                    if (local) {
                        await storeUnverifiedCanvasRecovery(scopedIndexedDbStorage(getActiveUserScope()), projectId, local, local.revision).catch(() => undefined);
                    }
                    setSaveStatus(projectId, "conflict", `云端冲突，本地副本已保留：${detail}`);
                };
                if (canReconcileCanvasRejection(error)) {
                    const rejected = pendingCanvasMutations.get(projectId);
                    pendingCanvasMutations.delete(projectId);
                    await persistPendingCanvasMutationJournal();
                    try {
                        const leaseConflictNodeIds = canvasEditLeaseConflictNodeIds(rejected?.request.editProofs);
                        if (error instanceof ApiError && error.reason === "canvas_edit_lease_conflict" && leaseConflictNodeIds) {
                            canvasEditLeases.invalidate(projectId, leaseConflictNodeIds);
                        }
                        await reconcileCanvasLocalEdits(projectId, rejected);
                        setSaveStatus(projectId, "pending", detail);
                        deps.markSyncQueued();
                    } catch (reconcileError) {
                        if (rejected) {
                            pendingCanvasMutations.set(projectId, rejected);
                            await persistPendingCanvasMutationJournal().catch(() => undefined);
                        }
                        if (reconcileError instanceof Error) await markConflict();
                        else setSaveStatus(projectId, "error", detail);
                    }
                } else if (isRetryableRemoteSyncError(error)) {
                    setSaveStatus(projectId, "pending", detail);
                } else if (error instanceof ApiError && error.status === 409) {
                    await markConflict();
                } else {
                    setSaveStatus(projectId, "error", detail);
                }
                throw error;
            }
        }

        for (const project of live) {
            if (pendingCanvasMutations.has(project.id)) continue;
            const baseline = acknowledgedProjects.get(project.id);
            if (baseline && sameCanvasContent(baseline, project)) setSaveStatus(project.id, "saved");
        }

        await ports.canvas.flushPersistence();
    }

    return { drainRemoteUserDataChanges };
}
