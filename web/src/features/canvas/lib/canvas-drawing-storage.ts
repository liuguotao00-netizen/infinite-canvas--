import { createIdbStore } from "@/shared/lib/idb-store";
import { createScopedIdbStore } from "@/shared/lib/scoped-idb-store";
import { summarizeExcalidrawSnapshot } from "./canvas-drawing-excalidraw-document";

/** 账号隔离的本地涂鸦草图持久记录。 */
type CanvasDrawingRecord = {
    version: 1;
    projectId: string;
    drawingId: string;
    /** 当前本地快照已同步对应的云端 resource:<id>；离线未上传成功时为空，防止被云端旧版覆盖。 */
    storageKey?: string;
    revision: number;
    shapeCount: number;
    updatedAt: string;
    snapshot: unknown;
};

const drawingStore = createScopedIdbStore(createIdbStore("mfncanvas", "drawing_documents"));

function buildDrawingKey(projectId: string, drawingId: string): string {
    return `${projectId}::${drawingId}`;
}

function deepCloneSnapshot<T>(snapshot: T): T {
    if (snapshot === null || snapshot === undefined || typeof snapshot !== "object") return snapshot;
    return JSON.parse(JSON.stringify(snapshot)) as T;
}

/** 从当前账号 scope 读取指定画布涂鸦草图快照。 */
export async function loadCanvasDrawing(projectId: string, drawingId: string): Promise<CanvasDrawingRecord | null> {
    if (!projectId || !drawingId) return null;
    const record = await drawingStore.getItem<CanvasDrawingRecord>(buildDrawingKey(projectId, drawingId));
    if (!record || typeof record !== "object" || record.drawingId !== drawingId) return null;
    return record;
}

/** 保存画布涂鸦草图快照到当前账号 scope，并递增修订号与有效图元计数。 */
export async function saveCanvasDrawing(
    projectId: string,
    drawingId: string,
    snapshot: unknown,
    previous?: Pick<CanvasDrawingRecord, "revision"> | number | null,
    storageKey?: string,
): Promise<CanvasDrawingRecord> {
    const prevRevision =
        typeof previous === "number"
            ? previous
            : previous && typeof previous.revision === "number"
              ? previous.revision
              : 0;
    const summary = summarizeExcalidrawSnapshot(snapshot);
    const normalizedStorageKey = storageKey?.trim();
    const record: CanvasDrawingRecord = {
        version: 1,
        projectId,
        drawingId,
        ...(normalizedStorageKey ? { storageKey: normalizedStorageKey } : {}),
        revision: Math.max(0, Math.floor(prevRevision)) + 1,
        shapeCount: summary.shapeCount,
        updatedAt: new Date().toISOString(),
        snapshot: deepCloneSnapshot(snapshot),
    };
    await drawingStore.setItem(buildDrawingKey(projectId, drawingId), record);
    return record;
}

/** 在云端矢量快照上传成功后，将真实 resource:<id> 绑定到本地涂鸦缓存记录。 */
export async function bindCanvasDrawingStorageKey(
    projectId: string,
    drawingId: string,
    storageKey: string,
): Promise<void> {
    const normalized = storageKey.trim();
    if (!projectId || !drawingId || !normalized) return;
    const existing = await loadCanvasDrawing(projectId, drawingId);
    if (!existing) return;
    await drawingStore.setItem(buildDrawingKey(projectId, drawingId), {
        ...existing,
        storageKey: normalized,
    });
}

/** 删除当前账号 scope 下指定的涂鸦草图记录。 */
export async function removeCanvasDrawing(projectId: string, drawingId: string): Promise<void> {
    if (!projectId || !drawingId) return;
    await drawingStore.removeItem(buildDrawingKey(projectId, drawingId));
}

/** 批量回收指定画布下多个孤儿涂鸦草图记录（节点删除或画布删除时调用）。 */
export async function removeCanvasDrawings(projectId: string, drawingIds: Iterable<string>): Promise<void> {
    if (!projectId) return;
    const unique = Array.from(new Set(Array.from(drawingIds).map((id) => id.trim()).filter(Boolean)));
    if (!unique.length) return;
    await Promise.all(unique.map((drawingId) => drawingStore.removeItem(buildDrawingKey(projectId, drawingId)).catch(() => undefined)));
}

/** 序列化涂鸦矢量场景快照为可持久化到 server_s3 的 JSON 字符串。 */
export function serializeCanvasDrawingSnapshot(snapshot: unknown): string {
    return JSON.stringify({
        version: 1,
        snapshot: deepCloneSnapshot(snapshot),
    });
}

/** 解析从云端拉取的涂鸦矢量场景 JSON；兼容裸 snapshot 与带 version 包装格式。 */
function parseCanvasDrawingSnapshot(rawText: string): unknown | null {
    if (!rawText || !rawText.trim()) return null;
    try {
        const parsed = JSON.parse(rawText) as Record<string, unknown> | null;
        if (!parsed || typeof parsed !== "object") return null;
        if ("snapshot" in parsed && parsed.snapshot && typeof parsed.snapshot === "object") {
            return parsed.snapshot;
        }
        return parsed;
    } catch {
        return null;
    }
}

/**
 * 读取指定涂鸦草图记录（基于云端内容键 `storageKey` 精确对账）：
 * 1. 无云端键时直接返回本地缓存；
 * 2. 本地已绑定且 `local.storageKey === remoteKey` 时零请求直接命中；
 * 3. 本地存在离线未上传改稿（`!local.storageKey && local.revision >= fallbackRevision`）时，
 *    保护本地新稿不被云端旧版反向覆盖；
 * 4. 其余情况（本地缺失、他端升级 v1→v2、或本机撤销/历史回滚 v2→v1 导致内容键变化），
 *    一律从云端精确拉取 `remoteKey` 对应快照并回填本地 IDB；拉取失败安全回退本地缓存。
 */
export async function loadOrHydrateCanvasDrawing(
    projectId: string,
    drawingId: string,
    drawingStorageKey: string | undefined,
    fetchRemoteText: (storageKey: string) => Promise<string | null>,
    fallbackRevision = 0,
): Promise<CanvasDrawingRecord | null> {
    const local = await loadCanvasDrawing(projectId, drawingId);
    const remoteKey = drawingStorageKey?.trim();
    if (!projectId || !drawingId || !remoteKey) return local;
    if (local) {
        if (local.storageKey === remoteKey) return local;
        if (!local.storageKey && local.revision >= fallbackRevision) return local;
    }
    try {
        const rawText = await fetchRemoteText(remoteKey);
        if (!rawText) return local;
        const snapshot = parseCanvasDrawingSnapshot(rawText);
        if (!snapshot) return local;
        const baseRevision = Math.max(0, Math.floor(fallbackRevision) - 1);
        return await saveCanvasDrawing(projectId, drawingId, snapshot, baseRevision, remoteKey);
    } catch {
        return local;
    }
}

/** 克隆源涂鸦草图记录到新的 `targetDrawingId`（用于节点复制/粘贴隔离，避免两节点共享同一矢量键）。 */
export async function cloneCanvasDrawing(
    projectId: string,
    sourceDrawingId: string,
    targetDrawingId: string,
): Promise<CanvasDrawingRecord | null> {
    if (!projectId || !sourceDrawingId || !targetDrawingId || sourceDrawingId === targetDrawingId) return null;
    const existing = await loadCanvasDrawing(projectId, sourceDrawingId);
    if (!existing) return null;
    return saveCanvasDrawing(projectId, targetDrawingId, existing.snapshot, 0);
}
