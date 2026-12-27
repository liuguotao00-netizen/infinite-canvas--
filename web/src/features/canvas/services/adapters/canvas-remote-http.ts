import { deleteCanvasProjects } from "@/shared/api/canvas-tasks";
import {
    applyRemoteCanvasOperations,
    changeCanvasEditLease,
    deleteRemoteAssets,
    getRemoteAssetsByIds,
    getRemoteAssetsByResourceKeys,
    getCanvasSyncStatus,
    getRemoteCanvasProject,
    getRemoteUserDataSnapshot,
    listRemoteAssetsPage,
    upsertRemoteAsset,
} from "@/shared/api/user-data";
import { CanvasMediaReferencePendingError, ensureRemoteResourceReferences, restoreRemoteTextNodeContents } from "@/shared/media/pending-media-sync";
import type { CanvasRemotePort } from "../ports/canvas-remote";

/** 画布同步 HTTP/媒体基础设施适配器；应用层只通过 CanvasRemotePort 使用。 */
export function createCanvasRemoteHttpAdapter(): CanvasRemotePort {
    return {
        getUserDataSnapshot: getRemoteUserDataSnapshot,
        getCanvasProject: getRemoteCanvasProject,
        getCanvasSyncStatus,
        applyCanvasOperations: applyRemoteCanvasOperations,
        listAssetsPage: listRemoteAssetsPage,
        upsertAsset: upsertRemoteAsset,
        getAssetsByIds: getRemoteAssetsByIds,
        getAssetsByResourceKeys: getRemoteAssetsByResourceKeys,
        deleteAssets: deleteRemoteAssets,
        deleteCanvasProjects,
        changeCanvasEditLease,
        ensureRemoteResourceReferences,
        restoreRemoteTextNodeContents,
        createMediaReferencePendingError: (keys) => new CanvasMediaReferencePendingError(keys),
    };
}
