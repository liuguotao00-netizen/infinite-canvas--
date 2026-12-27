import { canonicalize } from "json-canonicalize";
import {
    CanvasNodeType,
    isCanvasNodeOfType,
    type CanvasAssistantSession,
    type CanvasConnection,
    type CanvasNodeData,
    type CanvasNodeOfType,
    type CanvasProject,
} from "@/shared/types/canvas";
import { sameCanvasContent } from "@/features/canvas/lib/canvas-content";
import { classifyMutationField, intentKindForField, resolveFieldConflictPolicy } from "@/features/canvas/lib/mutation-intent";
import {
    normalizeTombstones,
    type CanvasStorageConflict,
    type CanvasStorageDocument,
    type CanvasStorageTombstones,
} from "@/features/canvas/lib/canvas-storage-document";

export {
    parseCanvasStorageDocument,
    serializeCanvasStorageDocument,
} from "@/features/canvas/lib/canvas-storage-document";
export type { CanvasStorageConflict, CanvasStorageDocument, CanvasStorageTombstones } from "@/features/canvas/lib/canvas-storage-document";

/**
 * 画布唯一三方合并核心（实体/字段/墓碑/remoteContentHash）：
 * - 文档本地持久化（rebaseCanvasProjects）与服务端基线重放（rebaseCanvasLocalEdits）都只调用本文件的核心实现；
 * - 差异只通过合并策略参数表达：
 *   - document：字段冲突保留服务端（durable）并记录 conflict，实体删除/重建依赖墓碑版本；
 *   - local-edits：字段冲突保留本地编辑，实体以远程存在性为准（服务端删除不回生，本地删除不保留），可启用文本/富文本与任务关联合并；
 * - 所有对象/数组/标量递归都走同一个 mergeValue/mergeRecord/mergeEntityArray 递归核心，不再保留第二套合并算法。
 */

export type CanvasTextMerger = {
    mergeCanvasText: (before: string, remote: string, local: string) => string;
    mergeCanvasRichText: (
        before: Record<string, unknown>,
        remote: Record<string, unknown>,
        local: Record<string, unknown>,
    ) => { richText: Record<string, unknown>; content: string };
};

let canvasTextMergerPromise: Promise<CanvasTextMerger> | null = null;

/** 按需动态加载 Tiptap/ProseMirror 文本与富文本三方合并器，避免将 @tiptap/* 静态打入首屏主包。 */
export function loadCanvasTextMerger(): Promise<CanvasTextMerger> {
    canvasTextMergerPromise ??= import("@/features/canvas/lib/canvas-text-merge")
        .then(({ mergeCanvasText, mergeCanvasRichText }) => ({ mergeCanvasText, mergeCanvasRichText }))
        .catch((error) => {
            canvasTextMergerPromise = null;
            throw error;
        });
    return canvasTextMergerPromise;
}

type MergePolicy = "document" | "local-edits";

type MergeContext = {
    policy: MergePolicy;
    /** 基线是否可信（local-edits 下 false 表示未校验缓存，缺失字段不视为删除）。 */
    verified: boolean;
    /** 字段冲突时保留哪一侧：document 保留 durable，local-edits 保留 local。 */
    preference: "durable" | "local";
    /** 同一实体内多个字段冲突只记录一次（document 策略）。 */
    onFieldConflict?: (path?: string) => void;
    /** 当前合并节点的类型，用于区分文本正文与媒体内容等字段类别。 */
    nodeType?: string;
    /** 实体删除/重建冲突记录。 */
    recordConflict?: (conflict: CanvasStorageConflict) => void;
    /** 文本与富文本三方合并器（local-edits 策略必传）。 */
    textMerger?: CanvasTextMerger;
};

type TombstoneScope = {
    store: Record<string, number>;
    baseRevision: number;
    nextRevision: number;
};

const dangerousKeys = new Set(["__proto__", "constructor", "prototype"]);

function deepEqual(left: unknown, right: unknown) {
    if (Object.is(left, right)) return true;
    return JSON.stringify(left) === JSON.stringify(right);
}

function canonicalEqual(left: unknown, right: unknown) {
    return canonicalize(left) === canonicalize(right);
}

function isRecord(value: unknown): value is Record<string, unknown> {
    return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

function identified(items: unknown[]): items is Array<{ id: string }> {
    return items.every((item) => isRecord(item) && typeof item.id === "string");
}

function childContext(ctx: MergeContext, overrides: Partial<MergeContext>): MergeContext {
    return { ...ctx, ...overrides };
}

function mergeValue(base: unknown, local: unknown, durable: unknown, key: string | undefined, ctx: MergeContext, path = ""): unknown {
    if (deepEqual(local, base)) return durable;
    if (deepEqual(durable, base)) return local;
    if (deepEqual(local, durable)) return local;
    if (key === "updatedAt") return durable;
    if (key === "generationEffectKeys" && Array.isArray(local) && Array.isArray(durable)) {
        return [...new Set([...durable, ...local])];
    }
    const fieldPath = path || key || "";
    if (isRecord(base) && isRecord(local) && isRecord(durable)) return mergeRecord(base, local, durable, ctx, undefined, fieldPath);
    if (!isRecord(base) && isRecord(local) && isRecord(durable)) return mergeRecord({}, local, durable, ctx, undefined, fieldPath);
    if (
        Array.isArray(local) &&
        Array.isArray(durable) &&
        identified(local) &&
        identified(durable) &&
        (base === undefined || (Array.isArray(base) && identified(base)))
    ) {
        return mergeEntityArray({
            base: Array.isArray(base) ? (base as Array<{ id: string }>) : [],
            local,
            durable,
            ctx,
            merge: (entityBase, entityLocal, entityDurable) =>
                mergeEntity(entityBase, entityLocal, entityDurable, ctx, undefined, fieldPath),
            conflict: (id) => ({ kind: "node", id }),
        });
    }
    const policy = resolveFieldConflictPolicy(fieldPath, { policy: ctx.policy, preference: ctx.preference, nodeType: ctx.nodeType });
    if (policy.requiresConflict) ctx.onFieldConflict?.(fieldPath);
    return policy.winner === "local" ? local : durable;
}

function mergeRecord(
    base: object,
    local: object,
    durable: object,
    ctx: MergeContext,
    excluded = new Set<string>(),
    prefix = "",
): Record<string, unknown> {
    const merged: Record<string, unknown> = {};
    for (const key of new Set([...Object.keys(base), ...Object.keys(local), ...Object.keys(durable)])) {
        if (excluded.has(key) || dangerousKeys.has(key)) continue;
        const fieldPath = prefix ? `${prefix}.${key}` : key;
        // JSON 会省略 undefined 字段；内存快照必须按相同的字段存在语义合并。
        const baseVal = Reflect.get(base, key);
        const localVal = Reflect.get(local, key);
        const durableVal = Reflect.get(durable, key);
        const baseHas = Object.prototype.hasOwnProperty.call(base, key) && baseVal !== undefined;
        const localHas = Object.prototype.hasOwnProperty.call(local, key) && localVal !== undefined;
        const durableHas = Object.prototype.hasOwnProperty.call(durable, key) && durableVal !== undefined;
        if (!localHas && baseHas) {
            // 本地删除字段：远端有并发修改时按策略决定保留远端还是本地删除（锁定/来源删除冲突必须提示）。
            if (durableHas && !deepEqual(durableVal, baseVal)) {
                const policy = resolveFieldConflictPolicy(fieldPath, { policy: ctx.policy, preference: ctx.preference, nodeType: ctx.nodeType });
                if (policy.requiresConflict || classifyMutationField(fieldPath, ctx.nodeType) === "lock" || classifyMutationField(fieldPath, ctx.nodeType) === "selection") ctx.onFieldConflict?.(fieldPath);
                if (policy.winner === "durable") merged[key] = durableVal;
            }
            continue;
        }
        if (!localHas) {
            if (durableHas) merged[key] = durableVal;
            continue;
        }
        if (!baseHas) {
            if (!durableHas) {
                merged[key] = localVal;
                continue;
            }
            const value = mergeValue(undefined, localVal, durableVal, key, ctx, fieldPath);
            if (value !== undefined) merged[key] = value;
            continue;
        }
        if (!durableHas) {
            // 远端删除字段：本地有改动时保留本地改动并记录冲突，避免误删用户刚写的内容。
            if (!deepEqual(localVal, baseVal)) {
                ctx.onFieldConflict?.(fieldPath);
                merged[key] = localVal;
            }
            continue;
        }
        const value = mergeValue(baseVal, localVal, durableVal, key, ctx, fieldPath);
        if (value !== undefined) merged[key] = value;
    }
    return merged;
}

/** 结构化实体三方合并：复用 mergeRecord 递归核心并保持强类型返回，避免双重强转。 */
function mergeEntity<T extends object>(
    base: T | undefined,
    local: T,
    durable: T,
    ctx: MergeContext,
    excluded = new Set<string>(),
    prefix = "",
): T {
    const merged = mergeRecord(base ?? {}, local, durable, ctx, excluded, prefix);
    const result = Object.assign({}, durable);
    for (const key of Object.keys(result)) {
        if (!Object.prototype.hasOwnProperty.call(merged, key)) {
            Reflect.deleteProperty(result, key);
        }
    }
    for (const [key, value] of Object.entries(merged)) {
        Reflect.set(result, key, value);
    }
    return result;
}

function makeConflictRecorder(ctx: MergeContext, conflict: Omit<CanvasStorageConflict, "reason" | "fields" | "fieldClass" | "intent">): (path?: string) => void {
    let recorded = false;
    return (path?: string) => {
        if (recorded) return;
        recorded = true;
        ctx.recordConflict?.({
            ...conflict,
            reason: "concurrent-update",
            ...(path ? { fields: [path], fieldClass: classifyMutationField(path, ctx.nodeType), intent: intentKindForField(path, ctx.nodeType) } : {}),
        });
    };
}

/** 实体集合合并核心：同时服务本地 durable 文档（墓碑）与远端基线重放（本地编辑策略）。 */
function mergeEntityArray<T extends { id: string }>(input: {
    base: T[];
    local: T[];
    durable: T[];
    ctx: MergeContext;
    merge: (base: T | undefined, local: T, durable: T) => T;
    conflict: (id: string) => Omit<CanvasStorageConflict, "reason">;
    tombstones?: TombstoneScope;
}): T[] {
    const { base, local, durable, ctx, tombstones } = input;
    const baseById = new Map(base.map((item) => [item.id, item]));
    const localById = new Map(local.map((item) => [item.id, item]));
    const durableById = new Map(durable.map((item) => [item.id, item]));
    const conflictFor = (id: string) => input.conflict(id);

    if (ctx.policy === "local-edits") {
        // 本地编辑重放：保持远端顺序与本地重排；服务端删除不回生，本地删除不保留。
        const baseOrder = base.filter((item) => localById.has(item.id)).map((item) => item.id);
        const localOrder = local.filter((item) => baseById.has(item.id)).map((item) => item.id);
        const order = ctx.verified && !canonicalEqual(baseOrder, localOrder) ? [...localById.keys(), ...durableById.keys()] : [...durableById.keys(), ...localById.keys()];
        const result: T[] = [];
        const seen = new Set<string>();
        for (const id of order) {
            if (seen.has(id)) continue;
            seen.add(id);
            const entityBase = baseById.get(id);
            const entityLocal = localById.get(id);
            const entityDurable = durableById.get(id);
            // 已校验基线：远端或本地任一删除都直接删除（远端删除不回生，本地删除不保留）。
            if (ctx.verified && entityBase && (!entityDurable || !entityLocal)) continue;
            if (!entityLocal) {
                if (entityDurable) result.push(entityDurable);
                continue;
            }
            if (!entityDurable) {
                result.push(entityLocal);
                continue;
            }
            if (entityBase && deepEqual(entityBase, entityLocal)) {
                result.push(entityDurable);
                continue;
            }
            if (deepEqual(entityLocal, entityDurable)) {
                result.push(entityLocal);
                continue;
            }
            result.push(input.merge(entityBase, entityLocal, entityDurable));
        }
        return result;
    }

    const result = [...durable];
    const resultPositions = new Map(result.map((item, index) => [item.id, index]));
    const remove = (id: string) => {
        const index = resultPositions.get(id);
        if (index === undefined) return;
        result.splice(index, 1);
        resultPositions.clear();
        result.forEach((item, position) => resultPositions.set(item.id, position));
    };
    const set = (item: T) => {
        const index = resultPositions.get(item.id);
        if (index === undefined) {
            resultPositions.set(item.id, result.length);
            result.push(item);
        } else {
            result[index] = item;
        }
    };

    for (const id of new Set([...baseById.keys(), ...localById.keys()])) {
        const entityBase = baseById.get(id);
        const entityLocal = localById.get(id);
        const entityDurable = durableById.get(id);
        if (entityBase && !entityLocal) {
            // 本地删除：远端并发修改不能删除，保留 durable 并记录冲突；否则删除并写墓碑。
            if (entityDurable && !deepEqual(entityBase, entityDurable)) {
                ctx.recordConflict?.(conflictFor(id));
                continue;
            }
            remove(id);
            if (tombstones) tombstones.store[id] = tombstones.nextRevision;
            continue;
        }
        if (!entityLocal || (entityBase && deepEqual(entityBase, entityLocal))) continue;
        if (!entityDurable) {
            if (tombstones && (tombstones.store[id] ?? 0) > tombstones.baseRevision) {
                // 远端删除版本更新但本地重新创建仍是用户工作：记录并发删除冲突并保留本地新实体。
                ctx.recordConflict?.(conflictFor(id));
                delete tombstones.store[id];
                set(entityLocal);
                continue;
            }
            if (tombstones) delete tombstones.store[id];
            set(entityLocal);
            continue;
        }
        if (tombstones) delete tombstones.store[id];
        set(input.merge(entityBase, entityLocal, entityDurable));
    }
    return result;
}

function isTextLikeNode(node: CanvasNodeData): node is CanvasNodeOfType<CanvasNodeType.Text> {
    return isCanvasNodeOfType(node, CanvasNodeType.Text);
}

/** 节点本地编辑合并策略：执行通用字段三方合并后，再对文本字段、富文本与任务绑定做专用合并。 */
function mergeNodeLocal(base: CanvasNodeData | undefined, local: CanvasNodeData, durable: CanvasNodeData, ctx: MergeContext): CanvasNodeData {
    let node = mergeEntity(base, local, durable, childContext(ctx, { nodeType: local.type }));
    const oldNodes = base;
    const textMerger = ctx.textMerger;
    if (!textMerger) throw new Error("本地编辑合并缺少文本合并器");
    const text = (before: unknown, other: unknown, current: unknown) =>
        typeof other === "string" && typeof current === "string" && (before === undefined || typeof before === "string")
            ? textMerger.mergeCanvasText(before || "", other, current)
            : current;
    if (base && local) {
        const metadata = { ...node.metadata };
        const isTextNode = isTextLikeNode(node) || ["script", "markdown"].includes(node.type as string);
        for (const field of ["prompt", "composerContent", ...(isTextNode ? ["content"] : [])] as const) {
            const key = field as "prompt" | "composerContent" | "content";
            if (typeof durable.metadata?.[key] === "string" && typeof local.metadata?.[key] === "string") {
                metadata[key] = text(base.metadata?.[key], durable.metadata[key], local.metadata[key]) as string;
            }
        }
        if (metadata.generationSpec && durable.metadata?.generationSpec && local.metadata?.generationSpec) {
            metadata.generationSpec = {
                ...metadata.generationSpec,
                prompt: text(base.metadata?.generationSpec?.prompt, durable.metadata.generationSpec.prompt, local.metadata.generationSpec.prompt) as string,
            };
        }
        if (
            (isTextLikeNode(node) || (node.type as string) === "script") &&
            durable.metadata?.richText?.type === "doc" &&
            local.metadata?.richText?.type === "doc" &&
            !canonicalEqual(durable.metadata.richText, local.metadata.richText)
        ) {
            const richBase = base.metadata?.richText;
            const before =
                richBase?.type === "doc"
                    ? richBase
                    : {
                          type: "doc",
                          content: (base.metadata?.content || "").split("\n").map((line) => ({
                              type: "paragraph",
                              ...(line ? { content: [{ type: "text", text: line }] } : {}),
                          })),
                      };
            Object.assign(
                metadata,
                textMerger.mergeCanvasRichText(
                    before as Record<string, unknown>,
                    durable.metadata.richText as Record<string, unknown>,
                    local.metadata.richText as Record<string, unknown>,
                ),
            );
        }
        node = {
            ...node,
            title: text(base.title, durable.title, local.title) as string,
            metadata: node.metadata || Object.keys(metadata).length ? metadata : undefined,
        };
    }
    const oldTask = oldNodes?.metadata?.taskId;
    const durableTask = durable.metadata?.taskId;
    const durableTime = Date.parse(durable.metadata?.taskUpdatedAt || "");
    const localTime = Date.parse(node.metadata?.taskUpdatedAt || "");
    if (
        durableTask === oldTask &&
        !(durableTask && durableTask === node.metadata?.taskId && Number.isFinite(durableTime) && (!Number.isFinite(localTime) || durableTime > localTime))
    ) {
        return node;
    }
    // 任务绑定/结果跟随服务端终态；作者编辑的标题、提示词与几何位置仍保留。
    const metadata = { ...node.metadata };
    const keys = new Set([...Object.keys(metadata), ...Object.keys(durable.metadata || {})]);
    for (const key of keys) {
        if (!key.startsWith("task") && !["status", "content", "storageKey", "assetId", "richText", "generationFailure"].includes(key)) continue;
        const value = durable.metadata?.[key as keyof typeof durable.metadata];
        if (value === undefined) delete (metadata as Record<string, unknown>)[key];
        else (metadata as Record<string, unknown>)[key] = value;
    }
    return { ...node, metadata };
}

function mergeSessionFields(
    base: CanvasAssistantSession | undefined,
    local: CanvasAssistantSession,
    durable: CanvasAssistantSession,
    ctx: MergeContext,
    messagePolicy: (base: CanvasAssistantSession["messages"], local: CanvasAssistantSession["messages"], durable: CanvasAssistantSession["messages"], sessionId: string) => CanvasAssistantSession["messages"],
): CanvasAssistantSession {
    const merged = mergeEntity(base, local, durable, ctx, new Set(["messages"]));
    merged.messages = messagePolicy(base?.messages || [], local.messages || [], durable.messages || [], local.id);
    return merged;
}

type ProjectMergeExtras = {
    tombstones?: CanvasStorageTombstones;
    baseRevision: number;
    nextRevision: number;
    recordConflict?: (conflict: CanvasStorageConflict) => void;
};

/** 项目级唯一三方合并核心，供文档合并与本地编辑重放共用。 */
function mergeProjectCore(
    base: CanvasProject | undefined,
    local: CanvasProject,
    durable: CanvasProject,
    ctx: MergeContext,
    extras: ProjectMergeExtras,
): CanvasProject {
    if (ctx.policy === "document" && base && local.revision !== durable.revision && local.revision === base.revision && sameCanvasContent(base, local)) {
        return { ...durable, viewport: local.viewport };
    }
    const projectConflict = ctx.recordConflict
        ? ctx
        : childContext(ctx, {});
    const fieldConflict = projectConflict.onFieldConflict;
    const merged = mergeEntity(
        base,
        local,
        durable,
        childContext(projectConflict, { onFieldConflict: fieldConflict }),
        new Set(["nodes", "connections", "chatSessions", "revision", "remoteContentHash", "viewport"]),
    );

    const projectId = local.id;
    const nodeCtx = (() => {
        const conflict = makeConflictRecorder(childContext(ctx, { recordConflict: extras.recordConflict }), { kind: "node", id: local.id, projectId });
        return childContext(ctx, { onFieldConflict: conflict, recordConflict: extras.recordConflict });
    })();
    const connectionCtx = (() => {
        const conflict = makeConflictRecorder(childContext(ctx, { recordConflict: extras.recordConflict }), { kind: "connection", id: local.id, projectId });
        return childContext(ctx, { onFieldConflict: conflict, recordConflict: extras.recordConflict });
    })();

    const mergeNodeEntity = (nodeBase: CanvasNodeData | undefined, nodeLocal: CanvasNodeData, nodeDurable: CanvasNodeData) => {
        if (ctx.policy === "local-edits") return mergeNodeLocal(nodeBase, nodeLocal, nodeDurable, ctx);
        const conflict = makeConflictRecorder(nodeCtx, { kind: "node", id: nodeLocal.id, projectId });
        return mergeEntity(nodeBase, nodeLocal, nodeDurable, childContext(nodeCtx, { onFieldConflict: conflict, nodeType: nodeLocal.type }));
    };
    merged.nodes = mergeEntityArray<CanvasNodeData>({
        base: base?.nodes || [],
        local: local.nodes,
        durable: durable.nodes,
        ctx: nodeCtx,
        merge: mergeNodeEntity,
        conflict: (id) => ({ kind: "node", id, projectId }),
        tombstones: extras.tombstones
            ? {
                  store: (extras.tombstones.nodes[projectId] ||= {}),
                  baseRevision: extras.baseRevision,
                  nextRevision: extras.nextRevision,
              }
            : undefined,
    });

    const mergeConnectionEntity = (connectionBase: CanvasConnection | undefined, connectionLocal: CanvasConnection, connectionDurable: CanvasConnection) => {
        const conflict = makeConflictRecorder(connectionCtx, { kind: "connection", id: connectionLocal.id, projectId });
        return mergeEntity(connectionBase, connectionLocal, connectionDurable, childContext(connectionCtx, { onFieldConflict: conflict }));
    };
    merged.connections = mergeEntityArray<CanvasConnection>({
        base: base?.connections || [],
        local: local.connections,
        durable: durable.connections,
        ctx: connectionCtx,
        merge: mergeConnectionEntity,
        conflict: (id) => ({ kind: "connection", id, projectId }),
        tombstones: extras.tombstones
            ? {
                  store: (extras.tombstones.connections[projectId] ||= {}),
                  baseRevision: extras.baseRevision,
                  nextRevision: extras.nextRevision,
              }
            : undefined,
    });

    const mergeMessageEntity = (messageBase: CanvasAssistantSession["messages"][number] | undefined, messageLocal: CanvasAssistantSession["messages"][number], messageDurable: CanvasAssistantSession["messages"][number], sessionId: string) => {
        const conflict = ctx.policy === "local-edits"
            ? undefined
            : makeConflictRecorder(ctx, { kind: "message", id: messageLocal.id, projectId, sessionId });
        return mergeEntity(messageBase, messageLocal, messageDurable, childContext(ctx, { onFieldConflict: conflict, recordConflict: extras.recordConflict }));
    };
    const mergeMessages = (sessionId: string, messagesBase: CanvasAssistantSession["messages"], messagesLocal: CanvasAssistantSession["messages"], messagesDurable: CanvasAssistantSession["messages"]) =>
        mergeEntityArray({
            base: messagesBase,
            local: messagesLocal,
            durable: messagesDurable,
            ctx: childContext(ctx, { recordConflict: extras.recordConflict }),
            merge: (messageBase, messageLocal, messageDurable) => mergeMessageEntity(messageBase, messageLocal, messageDurable, sessionId),
            conflict: (id) => ({ kind: "message", id, projectId, sessionId }),
            tombstones:
                extras.tombstones && ctx.policy === "document"
                    ? {
                          store: (extras.tombstones.messages[projectId] ||= {})[sessionId] ||= {},
                          baseRevision: extras.baseRevision,
                          nextRevision: extras.nextRevision,
                      }
                    : undefined,
        });

    merged.chatSessions = mergeEntityArray<CanvasAssistantSession>({
        base: base?.chatSessions || [],
        local: local.chatSessions,
        durable: durable.chatSessions,
        ctx: childContext(ctx, { recordConflict: extras.recordConflict }),
        merge: (sessionBase, sessionLocal, sessionDurable) => {
            const conflict = ctx.policy === "local-edits"
                ? undefined
                : makeConflictRecorder(ctx, { kind: "session", id: sessionLocal.id, projectId });
            const sessionCtx = childContext(ctx, { onFieldConflict: conflict, recordConflict: extras.recordConflict });
            return mergeSessionFields(sessionBase, sessionLocal, sessionDurable, sessionCtx, (messagesBase, messagesLocal, messagesDurable, sessionId) =>
                mergeMessages(sessionId, messagesBase, messagesLocal, messagesDurable),
            );
        },
        conflict: (id) => ({ kind: "session", id, projectId }),
        tombstones:
            extras.tombstones && ctx.policy === "document"
                ? {
                      store: (extras.tombstones.sessions[projectId] ||= {}),
                      baseRevision: extras.baseRevision,
                      nextRevision: extras.nextRevision,
                  }
                : undefined,
    });

    if (ctx.policy === "document") {
        merged.revision = local.revision ?? durable.revision;
        merged.viewport = local.viewport;
        merged.remoteContentHash = undefined;
        return merged;
    }
    const nodeIds = new Set(merged.nodes.map((node) => node.id));
    return {
        ...merged,
        id: durable.id,
        revision: durable.revision,
        updatedAt: durable.updatedAt,
        remoteContentHash: durable.remoteContentHash,
        viewport: local.viewport,
        connections: merged.connections.filter((connection) => nodeIds.has(connection.fromNodeId) && nodeIds.has(connection.toNodeId)),
    };
}

export function rebaseCanvasProjects(input: { document: CanvasStorageDocument; baseProjects: CanvasProject[]; localProjects: CanvasProject[]; baseRevision: number }) {
    const document: CanvasStorageDocument = {
        ...input.document,
        state: { projects: input.document.state.projects },
        storageRevision: input.document.storageRevision,
        tombstones: normalizeTombstones(input.document.tombstones),
    };
    const nextRevision = document.storageRevision + 1;
    const conflicts: CanvasStorageConflict[] = [];
    const recordConflict = (conflict: CanvasStorageConflict) => conflicts.push(conflict);
    const ctx: MergeContext = { policy: "document", verified: true, preference: "durable", recordConflict };
    document.state.projects = mergeEntityArray<CanvasProject>({
        base: input.baseProjects,
        local: input.localProjects,
        durable: document.state.projects,
        ctx,
        merge: (baseProject, localProject, durableProject) => {
            const fieldConflict = makeConflictRecorder(ctx, { kind: "project", id: localProject.id });
            return mergeProjectCore(baseProject, localProject, durableProject, childContext(ctx, { onFieldConflict: fieldConflict }), {
                tombstones: document.tombstones,
                baseRevision: input.baseRevision,
                nextRevision,
                recordConflict,
            });
        },
        conflict: (id) => ({ kind: "project", id }),
        tombstones: {
            store: document.tombstones.projects,
            baseRevision: input.baseRevision,
            nextRevision,
        },
    });
    document.storageRevision = nextRevision;
    return { document, conflicts };
}

/** 唯一项目级三方合并入口（本地编辑 vs 新服务端基线）：内部复用 mergeProjectCore。 */
export function rebaseCanvasLocalEdits(
    baseline: CanvasProject | undefined,
    remote: CanvasProject,
    local: CanvasProject,
    textMerger: CanvasTextMerger,
): CanvasProject {
    const ctx: MergeContext = { policy: "local-edits", verified: Boolean(baseline), preference: "local", textMerger };
    return mergeProjectCore(baseline, local, remote, ctx, {
        baseRevision: 0,
        nextRevision: 0,
    });
}

// ---- 画布同步 journal 阶段投影与租约冲突辅助（已并入唯一 merge 核心） ----

export type CanvasJournalStagedEntry = {
    rebaseSource?: CanvasProject;
    localPrepared?: CanvasProject;
};

/**
 * 将待提交 journal 的本地准备结果投影到最新远端画布：
 * 远端 contentHash 已变化时用唯一三方合并（rebaseCanvasLocalEdits）重放本地准备结果。
 */
export function projectCanvasJournalStagedProjection(
    entry: CanvasJournalStagedEntry,
    current: CanvasProject,
    textMerger: CanvasTextMerger,
): CanvasProject | null {
    if (entry.rebaseSource && entry.localPrepared?.remoteContentHash && current.remoteContentHash !== entry.localPrepared.remoteContentHash) {
        return rebaseCanvasLocalEdits(entry.rebaseSource, entry.localPrepared, current, textMerger);
    }
    return null;
}

/** 从编辑租约证明中提取需要锁定的节点 ID 集合。 */
export function canvasEditLeaseConflictNodeIds(editProofs?: Array<{ nodeId: string; sessionId?: string; token?: string }>): Set<string> | undefined {
    const nodeIds = editProofs?.map((proof) => proof.nodeId).filter((id): id is string => Boolean(id));
    if (!nodeIds?.length) return undefined;
    return new Set(nodeIds);
}
