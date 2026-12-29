import { apiDelete, apiGet, apiPatch, apiPost, compactApiParams, uploadFormData } from "@/shared/api/client";
import type {
    AdminPoseLibraryBulkResponse,
    AdminPoseLibraryImportPreview,
    AdminPoseLibraryImportResponse,
    AdminPoseLibraryItem,
    AdminPoseLibraryPageResponse,
    AdminPoseLibrarySyncResponse,
    PoseLibraryBulkAction,
    PoseLibraryItemStatus,
} from "@/shared/types/pose-library";

/** 姿势参考库支持的标准视角选项。 */
export const POSE_LIBRARY_ANGLES = ["正面", "斜侧", "侧面", "背面", "俯视", "仰视"] as const;

/** 管理端姿势参考库分页查询参数（对齐 GET /api/admin/pose-library）。 */
export type AdminPoseLibraryQuery = {
    keyword?: string;
    source?: string;
    system?: string;
    status?: PoseLibraryItemStatus;
    page?: number;
    pageSize?: number;
};

/** 管理端单张上传姿势图入参（对齐 POST /api/admin/pose-library/items multipart 表单）。 */
export type AdminPoseLibraryCreateInput = {
    file: File;
    name: string;
    system: string;
    category: string;
    angle?: string;
    code?: string;
    keywords?: string;
    groupKey?: string;
};

/** 管理端更新姿势条目请求体（对齐 PATCH /api/admin/pose-library/items/:id）。 */
export type AdminPoseLibraryUpdatePayload = Partial<
    Pick<AdminPoseLibraryItem, "name" | "system" | "category" | "angle" | "code" | "keywords" | "groupKey" | "enabled">
>;

/** 管理端按体系批量治理请求体（对齐 POST /api/admin/pose-library/bulk）。 */
export type AdminPoseLibraryBulkPayload = {
    action: PoseLibraryBulkAction;
    sourceKey: string;
    system: string;
};

/** 管理端姿势包预览请求体（对齐 POST /api/admin/pose-library/import/preview，data 为原始 JSON 字符串）。 */
export type AdminPoseLibraryImportPreviewPayload = {
    data: string;
    baseUrl?: string;
};

/** 管理端姿势包导入请求体（对齐 POST /api/admin/pose-library/import，data 为原始 JSON 字符串）。 */
export type AdminPoseLibraryImportPayload = {
    data: string;
    baseUrl?: string;
    systems: string[];
};

/** 管理端姿势图片同步请求体（对齐 POST /api/admin/pose-library/sync）。 */
type AdminPoseLibrarySyncPayload = {
    limit?: number;
    retryFailed?: boolean;
};

/** 判断姿势体系是否属于成人向敏感类别（导入时默认不勾选并给出合规提醒）。 */
export function isAdultPoseSystem(system: string): boolean {
    return /性感|缠绵|成人|18\+|NSFW/i.test(system);
}

/** 分页查询管理端姿势参考库明细、全局统计、来源列表与按体系聚合指标。 */
export function fetchAdminPoseLibrary(query: AdminPoseLibraryQuery = {}, signal?: AbortSignal) {
    return apiGet<AdminPoseLibraryPageResponse>(
        "/api/admin/pose-library",
        compactApiParams({
            keyword: query.keyword?.trim() || undefined,
            source: query.source || undefined,
            system: query.system || undefined,
            status: query.status || undefined,
            page: query.page ?? 1,
            pageSize: query.pageSize ?? 50,
        }),
        signal,
    );
}

/** 手动上传单张姿势图并写入姿势库（multipart 上传直入存储并立即就绪）。 */
export function createAdminPoseLibraryItem(input: AdminPoseLibraryCreateInput) {
    const formData = new FormData();
    formData.append("file", input.file, input.file.name);
    formData.append("name", input.name.trim());
    formData.append("system", input.system.trim());
    formData.append("category", input.category.trim());
    if (input.angle?.trim()) formData.append("angle", input.angle.trim());
    if (input.code?.trim()) formData.append("code", input.code.trim());
    if (input.keywords?.trim()) formData.append("keywords", input.keywords.trim());
    if (input.groupKey?.trim()) formData.append("groupKey", input.groupKey.trim());
    return uploadFormData<AdminPoseLibraryItem>("/api/admin/pose-library/items", formData);
}

/** 更新单条姿势元信息或启用状态。 */
export function updateAdminPoseLibraryItem(id: string, payload: AdminPoseLibraryUpdatePayload) {
    return apiPatch<AdminPoseLibraryItem>(`/api/admin/pose-library/items/${encodeURIComponent(id)}`, payload);
}

/** 删除单条姿势及其本站托管的图片对象。 */
export function deleteAdminPoseLibraryItem(id: string) {
    return apiDelete<boolean>(`/api/admin/pose-library/items/${encodeURIComponent(id)}`);
}

/** 按来源与体系批量执行启停、重新同步或删除。 */
export function bulkAdminPoseLibraryItems(payload: AdminPoseLibraryBulkPayload) {
    return apiPost<AdminPoseLibraryBulkResponse>("/api/admin/pose-library/bulk", payload);
}

/** 预览待导入 JSON 姿势包的格式、来源与各体系条数。 */
export function previewAdminPoseLibraryImport(payload: AdminPoseLibraryImportPreviewPayload, signal?: AbortSignal) {
    return apiPost<AdminPoseLibraryImportPreview>("/api/admin/pose-library/import/preview", payload, signal);
}

/** 按勾选体系导入 JSON 姿势包元数据。 */
export function importAdminPoseLibrary(payload: AdminPoseLibraryImportPayload, signal?: AbortSignal) {
    return apiPost<AdminPoseLibraryImportResponse>("/api/admin/pose-library/import", payload, signal);
}

/** 分批拉取并同步待同步或失败的姿势原图与缩略图至本站存储。 */
export function syncPoseLibraryImages(payload: AdminPoseLibrarySyncPayload = {}, signal?: AbortSignal) {
    return apiPost<AdminPoseLibrarySyncResponse>("/api/admin/pose-library/sync", payload, signal);
}
