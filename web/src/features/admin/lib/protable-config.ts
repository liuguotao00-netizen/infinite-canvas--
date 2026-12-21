/**
 * 管理端 ProTable 统一表格配置：
 * - 显式开启 density（密度）与 setting（列设置），避免页面仅传 reload 时丢失默认工具栏能力；
 * - 所有管理端列表统一通过 adminProTableOptions 生成 options。
 */
export function adminProTableOptions(reload?: () => void) {
    return {
        density: true,
        setting: true,
        ...(reload ? { reload } : {}),
    };
}
