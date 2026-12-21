import type { AdminCreditPool, AdminUserGroup } from "@/features/admin";

/** 管理端用户列表格式化辅助：用户组与算力池展示标签。 */
export const poolTitleLabels: Record<string, string> = {
    general: "通用可用算力",
    image: "仅限图片算力",
    video: "仅限视频算力",
};

export function groupLabel(code: string | undefined, groups: AdminUserGroup[]) {
    const value = (code || "").trim();
    if (!value) return "default";
    const match = groups.find((item) => item.code === value);
    return match ? `${match.name}` : value;
}

export function poolColor(pool: AdminCreditPool) {
    if (pool === "image") return "gold";
    if (pool === "video") return "blue";
    return "default";
}
