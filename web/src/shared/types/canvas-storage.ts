/** 画布本地持久化与三方合并共享类型（供存储端口与画布合并算法复用）。 */
import type { CanvasProject } from "@/shared/types/canvas";

export type CanvasStorageTombstones = {
    projects: Record<string, number>;
    nodes: Record<string, Record<string, number>>;
    connections: Record<string, Record<string, number>>;
    sessions: Record<string, Record<string, number>>;
    messages: Record<string, Record<string, Record<string, number>>>;
};

export type CanvasStorageDocument = {
    state: { projects: CanvasProject[] };
    version: number;
    storageRevision: number;
    savedAt?: string;
    journalTokens?: Record<string, number>;
    tombstones: CanvasStorageTombstones;
};

export type CanvasStorageConflict = {
    kind: "project" | "node" | "connection" | "session" | "message";
    id: string;
    projectId?: string;
    sessionId?: string;
    reason?: "concurrent-update";
};

