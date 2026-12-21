import type { StateStorage } from "zustand/middleware";
import type { Asset } from "@/shared/types/asset";
import type { AssetStatePort } from "@/shared/types/state-ports";
import type { CanvasProject } from "@/shared/types/canvas";
import { sameCanvasContent } from "@/features/canvas/lib/canvas-content";

/**
 * 账号数据 hydrate 的纯归并步骤：
 * - 远端/本地画布按更新时间合并，产出需要写回的 dirty 列表；
 * - 素材只同步远端 revision 基线，不整包覆盖本地目录；
 * - 无基线恢复副本落独立 IndexedDB 键，限制占用空间。
 */
export function mergeRemoteCanvasSnapshot(localProjects: CanvasProject[], remoteProjects: CanvasProject[]) {
    const merged: CanvasProject[] = [];
    const acknowledgedRemote: CanvasProject[] = [];
    const dirtyProjects: CanvasProject[] = [];
    const seen = new Set<string>();

    for (const remote of remoteProjects) {
        seen.add(remote.id);
        const localProject = localProjects.find((project) => project.id === remote.id);
        if (localProject && !sameCanvasContent(localProject, remote) && Date.parse(localProject.updatedAt || "") > Date.parse(remote.updatedAt || "")) {
            const withRevision = { ...localProject, revision: remote.revision ?? localProject.revision };
            merged.push(withRevision);
            acknowledgedRemote.push(remote);
            dirtyProjects.push(withRevision);
        } else {
            merged.push(remote);
            acknowledgedRemote.push(remote);
        }
    }
    for (const localProject of localProjects) {
        if (seen.has(localProject.id)) continue;
        merged.push(localProject);
        dirtyProjects.push(localProject);
    }
    return { merged, acknowledgedRemote, dirtyProjects };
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

export async function storeUnverifiedCanvasRecovery(
    storage: StateStorage,
    id: string,
    project: CanvasProject,
    cloudRevision: number | undefined,
) {
    const key = `mfncanvas:canvas-unverified-recovery:${id}`;
    const raw = await storage.getItem(key);
    const previous: unknown = raw ? JSON.parse(raw) : [];
    const copies = Array.isArray(previous) ? previous : [];
    await storage.setItem(key, JSON.stringify([...copies.slice(-2), { project, savedAt: new Date().toISOString(), cloudRevision }]));
}
