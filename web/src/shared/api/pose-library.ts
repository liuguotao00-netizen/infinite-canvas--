import { apiGet, apiPost } from "@/shared/api/client";
import type {
    PoseLibraryCatalogPage,
    PoseLibraryCopyResponse,
} from "@/shared/types/pose-library";

/** 单次从姿势参考库插入画布的最大张数（与后端校验及影策对齐）。 */
export const POSE_LIBRARY_MAX_USE = 6;

type PoseLibraryCatalogQuery = {
    keyword?: string;
    system?: string;
    category?: string;
    angle?: string;
    page?: number;
    pageSize?: number;
};

/** 分页查询已启用且同步就绪的姿势参考目录与三层筛选计数。 */
export function fetchPoseLibraryCatalog(query: PoseLibraryCatalogQuery = {}, signal?: AbortSignal) {
    return apiGet<PoseLibraryCatalogPage>(
        "/api/v1/pose-library",
        {
            keyword: query.keyword || undefined,
            system: query.system || undefined,
            category: query.category || undefined,
            angle: query.angle || undefined,
            page: query.page && query.page > 0 ? query.page : undefined,
            pageSize: query.pageSize && query.pageSize > 0 ? query.pageSize : undefined,
        },
        signal,
    );
}

/** 构造姿势参考原图或缩略图的受控同源访问地址。 */
export function poseLibraryFileUrl(
    id: string,
    variant: "thumb" | "image" = "thumb",
    version?: number,
): string {
    const params = new URLSearchParams({ variant });
    if (version && version > 0) params.set("v", String(version));
    return `/api/v1/pose-library/items/${encodeURIComponent(id)}/file?${params.toString()}`;
}

/** 将选中的姿势参考条目复制为当前用户独立的个人资源（受账号配额保护）。 */
export function copyPoseLibraryItems(itemIds: string[]) {
    return apiPost<PoseLibraryCopyResponse>("/api/v1/pose-library/copy", { itemIds });
}
