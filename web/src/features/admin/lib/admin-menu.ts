const ADMIN_LOGICAL_MODELS_PATH = "/admin/logical-models";

/** 是否为前台模型管理路由（含子路径）。 */
export function isAdminLogicalModelsPath(pathname: string) {
    return pathname === ADMIN_LOGICAL_MODELS_PATH || pathname.startsWith(`${ADMIN_LOGICAL_MODELS_PATH}/`);
}

/** 按前台模型开关过滤侧栏菜单：关闭时隐藏前台模型入口。 */
export function filterAdminMenuGroups<T extends { key: string; children: Array<{ key: string }> }>(groups: T[], frontendModelsEnabled: boolean): T[] {
    if (frontendModelsEnabled) return groups;
    return groups
        .map((group) => ({ ...group, children: group.children.filter((item) => item.key !== ADMIN_LOGICAL_MODELS_PATH) }))
        .filter((group) => group.children.length > 0) as T[];
}
