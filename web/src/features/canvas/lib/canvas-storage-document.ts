import type { CanvasProject } from "@/shared/types/canvas";
import { z } from "zod";
import { normalizeCanvasProject } from "@/features/canvas/lib/canvas-metadata";

import type { CanvasStorageDocument, CanvasStorageTombstones } from "@/shared/types/canvas-storage";
export type { CanvasStorageConflict, CanvasStorageDocument, CanvasStorageTombstones } from "@/shared/types/canvas-storage";

const emptyTombstones = (): CanvasStorageTombstones => ({
    projects: {},
    nodes: {},
    connections: {},
    sessions: {},
    messages: {},
});

/** tombstone 数字映射 schema：丢弃非有限数字，保留合法记录。 */
const numberRecordSchema = z.record(z.string(), z.number().finite()).transform((value) => ({ ...value }));
const nestedRecordSchema = z.record(z.string(), z.unknown()).transform((value) => {
    const result: Record<string, Record<string, number>> = {};
    for (const [key, nested] of Object.entries(value)) {
        const parsed = numberRecordSchema.safeParse(nested);
        result[key] = parsed.success ? parsed.data : {};
    }
    return result;
});
const messageRecordSchema = z.record(z.string(), z.unknown()).transform((value) => {
    const result: Record<string, Record<string, Record<string, number>>> = {};
    for (const [projectId, sessions] of Object.entries(value)) {
        const parsed = nestedRecordSchema.safeParse(sessions);
        result[projectId] = parsed.success ? parsed.data : {};
    }
    return result;
});
const tombstonesSchema = z
    .object({
        projects: z.unknown().optional(),
        nodes: z.unknown().optional(),
        connections: z.unknown().optional(),
        sessions: z.unknown().optional(),
        messages: z.unknown().optional(),
    })
    .transform((source) => ({
        projects: numberRecordSchema.safeParse(source.projects).success ? numberRecordSchema.parse(source.projects) : {},
        nodes: nestedRecordSchema.safeParse(source.nodes).success ? nestedRecordSchema.parse(source.nodes) : {},
        connections: nestedRecordSchema.safeParse(source.connections).success ? nestedRecordSchema.parse(source.connections) : {},
        sessions: nestedRecordSchema.safeParse(source.sessions).success ? nestedRecordSchema.parse(source.sessions) : {},
        messages: messageRecordSchema.safeParse(source.messages).success ? messageRecordSchema.parse(source.messages) : {},
    }));

const canvasProjectSchema = z
    .object({
        id: z.string(),
        nodes: z.array(z.record(z.string(), z.unknown())),
        connections: z.array(z.record(z.string(), z.unknown())),
    })
    .catchall(z.unknown());

const canvasStorageDocumentSchema = z.object({
    state: z.object({ projects: z.array(canvasProjectSchema) }),
    version: z.number(),
    storageRevision: z.number().finite(),
    savedAt: z.string().optional(),
    journalTokens: z.record(z.string(), z.number().finite()).optional(),
    /** tombstones 必须显式存在，缺失视为旧/损坏文档直接拒绝。 */
    tombstones: z.unknown(),
});

export function normalizeTombstones(value: unknown): CanvasStorageTombstones {
    const parsed = tombstonesSchema.safeParse(value && typeof value === "object" && !Array.isArray(value) ? value : {});
    return parsed.success ? parsed.data : emptyTombstones();
}

/**
 * 解析当前版本画布本地文档（zod 硬切校验）：
 * - 显式要求 version / storageRevision / tombstones，旧版或缺失版本直接拒绝；
 * - schema 校验通过后归一化素材分类等派生字段；
 * - 不再保留任何旧数据兼容/回填分支。
 */
export function parseCanvasStorageDocument(value: string | null, fallback: CanvasProject[] = []): CanvasStorageDocument {
    if (!value) {
        return {
            state: { projects: fallback.map(normalizeCanvasProject) },
            version: 0,
            storageRevision: 0,
            tombstones: emptyTombstones(),
        };
    }
    let parsed: unknown;
    try {
        parsed = JSON.parse(value);
    } catch {
        throw new Error("画布持久状态无效");
    }
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
        throw new Error("画布持久状态无效");
    }
    const raw = parsed as { version?: unknown; storageRevision?: unknown; tombstones?: unknown; state?: unknown };
    if (typeof raw.version !== "number" || typeof raw.storageRevision !== "number" || !Number.isFinite(raw.storageRevision)) {
        throw new Error("画布持久状态缺少版本信息");
    }
    if (!raw.tombstones || typeof raw.tombstones !== "object" || Array.isArray(raw.tombstones)) {
        throw new Error("画布持久状态缺少 tombstone 信息");
    }
    const result = canvasStorageDocumentSchema.safeParse(parsed);
    if (!result.success) throw new Error("画布持久状态无效");
    const document = result.data;
    return {
        state: { projects: (document.state.projects as unknown as CanvasProject[]).map(normalizeCanvasProject) },
        version: document.version,
        storageRevision: document.storageRevision,
        savedAt: document.savedAt || undefined,
        journalTokens: document.journalTokens ? { ...document.journalTokens } : undefined,
        tombstones: normalizeTombstones(document.tombstones),
    };
}

export function serializeCanvasStorageDocument(document: CanvasStorageDocument) {
    return JSON.stringify(document);
}
