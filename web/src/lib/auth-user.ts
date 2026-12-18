/** 当前登录用户的内存快照；由 user store 在设置/清理会话时写入，供纯工具与 service 层读取。 */
export type AuthUserSnapshot = {
    id: string;
    role: string;
    allowCustomChannel?: boolean;
};

let snapshot: AuthUserSnapshot | null = null;

export function setAuthUserSnapshot(user: AuthUserSnapshot | null) {
    snapshot = user ? { id: user.id, role: user.role, allowCustomChannel: user.allowCustomChannel } : null;
}

export function getAuthUserSnapshot() {
    return snapshot;
}
