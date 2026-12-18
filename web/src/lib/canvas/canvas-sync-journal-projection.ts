import { rebaseCanvasLocalEdits } from "@/lib/canvas/canvas-sync-rebase";
import type { CanvasEditProof } from "@/services/api/user-data";
import type { CanvasProject } from "@/types/canvas";

export type CanvasJournalStagedEntry = {
    rebaseSource?: CanvasProject;
    localPrepared?: CanvasProject;
};

export function projectCanvasJournalStagedProjection(entry: CanvasJournalStagedEntry, current: CanvasProject): CanvasProject | null {
    if (
        entry.rebaseSource &&
        entry.localPrepared?.remoteContentHash &&
        current.remoteContentHash !== entry.localPrepared.remoteContentHash
    ) {
        return rebaseCanvasLocalEdits(entry.rebaseSource, entry.localPrepared, current);
    }
    return null;
}

export function canvasEditLeaseConflictNodeIds(editProofs?: CanvasEditProof[]): Set<string> | undefined {
    const nodeIds = editProofs?.map((proof) => proof.nodeId).filter((id): id is string => Boolean(id));
    if (!nodeIds?.length) return undefined;
    return new Set(nodeIds);
}