import { bareIdbKey, getActiveUserScope, isScopedIdbKey, scopedIdbKey } from "@/lib/user-scope";

type LocalForageLike = {
    getItem<T>(key: string): Promise<T | null>;
    setItem<T>(key: string, value: T): Promise<T>;
    removeItem(key: string): Promise<void>;
    clear(): Promise<void>;
    keys(): Promise<string[]>;
    iterate<T, U>(iteratorCallback: (value: T, key: string, iterationNumber: number) => U): Promise<U>;
};

type ScopedStore = LocalForageLike;

/**
 * 次级 IDB：裸实例 + 业务键前缀 `<scope>:<bareKey>`（对齐影策 drawing/media）。
 * 对外仍用 bareKey；clear/iterate/keys 只触及当前账号。
 */
export function createScopedLocalforageStore(store: LocalForageLike): ScopedStore {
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
    };
}
