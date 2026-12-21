import { bareIdbKey, getActiveUserScope, isScopedIdbKey, scopedIdbKey } from "@/shared/lib/user-scope";

type KeyValueStoreLike = {
    getItem<T>(key: string): Promise<T | null>;
    setItem<T>(key: string, value: T): Promise<T>;
    removeItem(key: string): Promise<void>;
    clear(): Promise<void>;
    keys(): Promise<string[]>;
    iterate<T, U>(iteratorCallback: (value: T, key: string, iterationNumber: number) => U): Promise<U>;
    tryGet<T>(key: string): Promise<T | null>;
    trySet<T>(key: string, value: T): Promise<boolean>;
};

type ScopedStore = KeyValueStoreLike;

/**
 * 次级 IDB：裸实例 + 业务键前缀 `<scope>:<bareKey>`（对齐影策 drawing/media）。
 * 对外仍用 bareKey；clear/iterate/keys 只触及当前账号。
 */
export function createScopedIdbStore(store: KeyValueStoreLike): ScopedStore {
    return {
        getItem: (key) => store.getItem(scopedIdbKey(key)),
        setItem: (key, value) => store.setItem(scopedIdbKey(key), value),
        removeItem: (key) => store.removeItem(scopedIdbKey(key)),
        clear: async () => {
            const scope = getActiveUserScope();
            const keys = await store.keys();
            await Promise.all(keys.filter((key) => isScopedIdbKey(key, scope)).map((key) => store.removeItem(key)));
        },
        keys: async () => {
            const scope = getActiveUserScope();
            return (await store.keys()).filter((key) => isScopedIdbKey(key, scope)).map((key) => bareIdbKey(key, scope));
        },
        iterate: <T, U>(iteratorCallback: (value: T, key: string, iterationNumber: number) => U) => {
            const scope = getActiveUserScope();
            return store.iterate<T, U>((value, key, iterationNumber) => {
                if (!isScopedIdbKey(key, scope)) return undefined as unknown as U;
                return iteratorCallback(value, bareIdbKey(key, scope), iterationNumber);
            });
        },
        tryGet: <T>(key: string) => store.tryGet<T>(scopedIdbKey(key)),
        trySet: <T>(key: string, value: T) => store.trySet(scopedIdbKey(key), value),
    };
}
