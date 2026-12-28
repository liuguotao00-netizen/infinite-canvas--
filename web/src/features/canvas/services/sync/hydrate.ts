import type { Asset } from "@/shared/types/asset";
import type { AssetStatePort } from "@/shared/types/state-ports";
import type { CanvasProject } from "@/shared/types/canvas";
import { sameCanvasContent } from "@/features/canvas/lib/canvas-content";
import { normalizeCanvasProject } from "@/features/canvas/lib/canvas-metadata";

/**
 * 账号数据 hydrate 的纯归并规则：
 * - 远端/本地画布按已确认基线与更新时间合并，产出需要写回的 dirty 列表；
 * - 列表缺项只返回待核实的已确认项目，不把缺项直接当作远端删除；
 * - 素材只同步远端 revision 基线，不整包覆盖本地目录；
 * - 恢复副本与远删清理的持久化位于 sync/recovery.ts 与 sync/remote-delete.ts。
 */
export type CanvasRecoveryReason = "conflict" | "conflict_reset" | "remote_deleted" | "deleted_node_draft" | "unverified_merge";

export type CanvasRecoveryRecord = {
    project: CanvasProject;
    savedAt: string;
    cloudRevision?: number;
    reason?: CanvasRecoveryReason;
};

export type CanvasRecoverySummary = {
    projectId: string;
    title: string;
    savedAt: string;
    cloudRevision?: number;
    reason?: CanvasRecoveryReason;
    nodeCount: number;
};

export type CanvasRecoveryBackup = CanvasRecoverySummary & { project: CanvasProject };

export function mergeRemoteCanvasSnapshot(
    inputLocalProjects: CanvasProject[],
    inputRemoteProjects: CanvasProject[],
    acknowledgedIds?: ReadonlySet<string>,
    options?: {
        acknowledgedBaselines?: ReadonlyMap<string, CanvasProject>;
        locallyDeletedIds?: ReadonlySet<string>;
    },
) {
    const localProjects = inputLocalProjects.map(normalizeCanvasProject);
    const remoteProjects = inputRemoteProjects.map(normalizeCanvasProject);
    const merged: CanvasProject[] = [];
    const acknowledgedRemote: CanvasProject[] = [];
    const dirtyProjects: CanvasProject[] = [];
    const missingAcknowledgedProjects: CanvasProject[] = [];
    const seen = new Set<string>();

    for (const remote of remoteProjects) {
        // 请求前本地存在、等待响应期间被本地删除的项目：不得被迟到的远端列表复活。
        if (options?.locallyDeletedIds?.has(remote.id)) continue;
        seen.add(remote.id);
        const localProject = localProjects.find((project) => project.id === remote.id);
        if (localProject && !sameCanvasContent(localProject, remote)) {
            const baseline = options?.acknowledgedBaselines?.get(remote.id);
            const remoteMatchesBaseline = Boolean(baseline && sameCanvasContent(baseline, remote));
            const localIsNewer = Date.parse(localProject.updatedAt || "") > Date.parse(remote.updatedAt || "");
            // 远端相对已确认基线未变化时，本地任何编辑都必须保留，不受时钟偏差影响。
            if (remoteMatchesBaseline || localIsNewer) {
                const withRevision = { ...localProject, revision: remote.revision ?? localProject.revision };
                merged.push(withRevision);
                acknowledgedRemote.push(remote);
                dirtyProjects.push(withRevision);
                continue;
            }
        }
        merged.push(remote);
        acknowledgedRemote.push(remote);
    }
    for (const localProject of localProjects) {
        if (seen.has(localProject.id)) continue;
        // 已确认基线的项目从快照列表中消失只作为删除候选保留在 merged 中等待核实，绝不在此处直接删除；
        // 未首次发布的本地草稿继续保留并同步。
        if (acknowledgedIds?.has(localProject.id)) {
            missingAcknowledgedProjects.push(localProject);
            merged.push(localProject);
            continue;
        }
        merged.push(localProject);
        dirtyProjects.push(localProject);
    }
    return { merged, acknowledgedRemote, dirtyProjects, missingAcknowledgedProjects };
}

/**
 * 异步核实或清理远删前，读取当前 store 项目与待同步编辑队列中的最新本地内容。
 * 本地项目已删除时不以旧 journal 复活；store 仍停留在 pending.baseline 时以 journal 的新编辑为准。
 */
export function selectLatestCanvasProject(
    storeProject: CanvasProject | undefined,
    pending?: { baseline?: CanvasProject; localPrepared?: CanvasProject; prepared?: CanvasProject },
): CanvasProject | undefined {
    if (!storeProject) return undefined;
    if (!pending) return storeProject;
    const pendingProject = pending.localPrepared ?? pending.prepared;
    if (!pendingProject) return storeProject;
    if (sameCanvasContent(storeProject, pendingProject)) return storeProject;
    if (pending.baseline && sameCanvasContent(storeProject, pending.baseline)) return pendingProject;
    const storeAt = Date.parse(storeProject.updatedAt || "");
    const pendingAt = Date.parse(pendingProject.updatedAt || "");
    if (Number.isFinite(pendingAt) && (!Number.isFinite(storeAt) || pendingAt > storeAt)) return pendingProject;
    return storeProject;
}

/** 恢复备份授权清理的内容一致性判定：文档内容与本地视口都未在备份后发生变化。 */
export function sameCanvasRecoveryContent(current: CanvasProject | undefined, backup: CanvasProject | undefined) {
    if (!current || !backup) return false;
    const left = current.viewport;
    const right = backup.viewport;
    const sameViewport = left === right || Boolean(left && right && left.x === right.x && left.y === right.y && left.k === right.k);
    return sameCanvasContent(current, backup) && sameViewport;
}

export async function applyRemoteAssetAcknowledgements(
    port: AssetStatePort,
    revisions: Array<{ id?: string; updatedAt?: string }> | undefined,
    acknowledgedAssets: Map<string, Asset>,
) {
    acknowledgedAssets.clear();
    await port.applyRemoteRevisions((revisions || []) as Array<{ id: string; updatedAt: string }>);
    const remoteAssetUpdatedAt = new Map((revisions || []).filter((item) => item?.id).map((item) => [item.id!, item.updatedAt || ""]));
    for (const asset of port.getAssets()) {
        const remoteAt = remoteAssetUpdatedAt.get(asset.id);
        if (remoteAt === undefined) continue;
        const localAt = Date.parse(asset.updatedAt || "");
        const remoteAtMs = Date.parse(remoteAt);
        if (!Number.isFinite(remoteAtMs) || (Number.isFinite(localAt) && localAt > remoteAtMs)) continue;
        acknowledgedAssets.set(asset.id, asset);
    }
}
