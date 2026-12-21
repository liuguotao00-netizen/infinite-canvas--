import { nanoid } from "nanoid";

import { createIdbStore } from "@/shared/lib/idb-store";
import { createScopedIdbStore } from "@/shared/lib/scoped-idb-store";
import { getActiveUserScope } from "@/shared/lib/user-scope";

const operationKeyStore = createScopedIdbStore(createIdbStore("mfncanvas", "generation_operation_keys"));

type GenerationOperationKeys = {
    clientTaskId: string;
    idempotencyKey: string;
};

const memoryKeys = new Map<string, GenerationOperationKeys>();

function memoryId(scope: string, clientTaskId: string) {
    return `${scope}:${clientTaskId}`;
}

/**
 * 按账号持久化一次生成操作的 clientTaskId / idempotencyKey。
 * 网络重试、401 重放与刷新恢复复用同一对键；明确重新生成时由调用方传入新的 clientTaskId。
 */
export async function resolveGenerationOperationKeys(input: { clientTaskId?: string; idempotencyKey?: string } = {}): Promise<GenerationOperationKeys> {
    const scope = getActiveUserScope();
    const clientTaskId = (input.clientTaskId || "").trim() || `client_task_${nanoid()}`;
    const requestedKey = (input.idempotencyKey || "").trim();
    const cacheId = memoryId(scope, clientTaskId);
    const cached = memoryKeys.get(cacheId);
    if (cached && (!requestedKey || cached.idempotencyKey === requestedKey)) return cached;

    const stored = await operationKeyStore.getItem<GenerationOperationKeys>(clientTaskId);
    if (stored?.clientTaskId === clientTaskId && stored.idempotencyKey) {
        if (requestedKey && stored.idempotencyKey !== requestedKey) {
            throw new Error("同一生成操作的幂等键不一致");
        }
        memoryKeys.set(cacheId, stored);
        return stored;
    }

    const next: GenerationOperationKeys = {
        clientTaskId,
        idempotencyKey: requestedKey || `idem_${nanoid()}`,
    };
    await operationKeyStore.setItem(clientTaskId, next);
    memoryKeys.set(cacheId, next);
    return next;
}

/** 测试或切号后清理内存映射；持久化记录仍留在原账号 scope。 */
export function resetGenerationOperationKeyMemory() {
    memoryKeys.clear();
}
