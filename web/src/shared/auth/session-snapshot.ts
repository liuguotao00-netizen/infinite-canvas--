/**
 * 登录用户的内存快照与变更订阅。
 *
 * 该模块位于 shared 层，只保存与路由无关的最小身份数据，供 shared API（资源直链解析等）
 * 以 `useSyncExternalStore` 或无依赖函数读取；真正的登录态编排仍由 features/auth 负责写入。
 */
type AuthUserSnapshot = {
    id: string;
    role: string;
};

let snapshot: AuthUserSnapshot | null = null;
const listeners = new Set<() => void>();

/** 由会话层在建立/清理会话时写入；内容未变化时不触发订阅者重渲染。 */
export function setAuthUserSnapshot(user: AuthUserSnapshot | null) {
    const next = user ? { id: user.id, role: user.role } : null;
    const unchanged =
        snapshot === next ||
        (snapshot !== null &&
            next !== null &&
            snapshot.id === next.id &&
            snapshot.role === next.role);
    snapshot = next;
    if (unchanged) return;
    listeners.forEach((listener) => listener());
}

export function getAuthUserSnapshot() {
    return snapshot;
}

/** 当前登录账号 ID；仅作本地缓存/请求竞态作用域标识，不参与任何认证头。 */
export function currentAccountId() {
    return snapshot?.id ?? "";
}

/** 供 React useSyncExternalStore 订阅账号切换；返回注销函数。 */
export function subscribeAuthUserSnapshot(listener: () => void) {
    listeners.add(listener);
    return () => {
        listeners.delete(listener);
    };
}

