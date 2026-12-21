/**
 * 媒体存储键保护注册表（端口化，替代 services 动态 import 全局 store）。
 *
 * 素材被画布/素材库引用时对应本地 Blob 仍需保留；删除工具只清理未被引用的 key。
 * 素材 store 在初始化时注册只读查询端口，services 层无需反向依赖 stores。
 */
type ProtectedMediaKind = "media" | "image";

type ProtectedMediaKeyProvider = () => Iterable<string>;

const providers = new Map<ProtectedMediaKind, ProtectedMediaKeyProvider>();

/** 注册某类媒体的受保护 key 提供者；同一类型后注册者覆盖先注册者。 */
export function registerProtectedMediaKeyProvider(kind: ProtectedMediaKind, provider: ProtectedMediaKeyProvider) {
    providers.set(kind, provider);
}

/** 读取当前受保护 key 集合；provider 不存在时返回空集合。 */
export function getProtectedMediaKeys(kind: ProtectedMediaKind) {
    const keys = new Set<string>();
    const provider = providers.get(kind);
    if (!provider) return keys;
    for (const key of provider()) {
        if (key) keys.add(key);
    }
    return keys;
}
