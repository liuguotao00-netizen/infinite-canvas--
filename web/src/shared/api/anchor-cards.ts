/**
 * 跨画布独立角色卡库 / 商品卡库 REST API 客户端（L0 共享层）：
 * - 唯一经 `@/shared/api/client` 发起同源 Cookie 鉴权请求，严禁裸 fetch；
 * - 100% 对齐后端 `internal/modules/users/dto/anchor_card.go` 与 `handler/anchor_cards.go` 的 11 条 REST 契约。
 */
import { apiDelete, apiGet, apiPatch, apiPost, compactApiParams } from "@/shared/api/client";
import type { CanvasCharacterCardData, CanvasProductCardData } from "@/shared/types/canvas-node";

export type CharacterCardRecord = {
    id: string;
    userId: string;
    name: string;
    role: string;
    coverResourceKey: string;
    selectedOutfitId: string;
    voiceId: string;
    definition: CanvasCharacterCardData;
    revision: number;
    createdAt: string;
    updatedAt: string;
};

type SaveCharacterCardPayload = {
    name: string;
    role?: string;
    definition: CanvasCharacterCardData;
    /** 更新时携带乐观锁版本，版本冲突由后端返回 409 conflict。 */
    expectedRevision?: number;
};

type CharacterCardListResponse = {
    items: CharacterCardRecord[];
    total: number;
};

export type ProductCardRecord = {
    id: string;
    userId: string;
    name: string;
    coverResourceKey: string;
    definition: CanvasProductCardData;
    revision: number;
    createdAt: string;
    updatedAt: string;
};

type SaveProductCardPayload = {
    name: string;
    definition: CanvasProductCardData;
    /** 更新时携带乐观锁版本，版本冲突由后端返回 409 conflict。 */
    expectedRevision?: number;
};

type ProductCardListResponse = {
    items: ProductCardRecord[];
    total: number;
};

type AnalyzeProductCardPayload = {
    /** 1–5 张已上传且属于当前用户的商品图片 storageKey（resource:<id>）。 */
    imageStorageKeys: string[];
    productHint?: string;
    model?: string;
};

export type AnalyzeProductCardResult = {
    name: string;
    visualAnchor: string;
    verifiedSpecs: string;
    sellingPoints: string[];
    avoidClaims: string;
    warnings: string[];
    model: string;
};

type CharacterCardListQuery = {
    q?: string;
    limit?: number;
    offset?: number;
};

type ProductCardListQuery = {
    q?: string;
    limit?: number;
    offset?: number;
};

type DeleteAnchorCardResponse = {
    deleted: boolean;
    id: string;
};

/** 分页查询当前用户的跨画布角色卡库列表（支持 q/limit/offset）。 */
export function listCharacterCards(
    query: CharacterCardListQuery = {},
    signal?: AbortSignal,
): Promise<CharacterCardListResponse> {
    return apiGet<CharacterCardListResponse>(
        "/api/v1/character-cards",
        compactApiParams({
            q: query.q?.trim() || undefined,
            limit: query.limit !== undefined && query.limit > 0 ? query.limit : undefined,
            offset: query.offset !== undefined && query.offset >= 0 ? query.offset : undefined,
        }),
        signal,
    );
}

/** 获取单条角色卡详情。 */
export function getCharacterCard(id: string, signal?: AbortSignal): Promise<CharacterCardRecord> {
    return apiGet<CharacterCardRecord>(`/api/v1/character-cards/${encodeURIComponent(id)}`, undefined, signal);
}

/** 新建一条角色卡并写入跨画布卡库（后端返回 HTTP 201）。 */
export function createCharacterCard(
    payload: SaveCharacterCardPayload,
    signal?: AbortSignal,
): Promise<CharacterCardRecord> {
    return apiPost<CharacterCardRecord>("/api/v1/character-cards", payload, signal);
}

/** 乐观锁更新指定角色卡（expectedRevision 冲突返回 409 conflict）。 */
export function updateCharacterCard(
    id: string,
    payload: SaveCharacterCardPayload,
    signal?: AbortSignal,
): Promise<CharacterCardRecord> {
    return apiPatch<CharacterCardRecord>(`/api/v1/character-cards/${encodeURIComponent(id)}`, payload, signal);
}

/** 删除指定角色卡并释放对应 resource_references 引用。 */
export function deleteCharacterCard(id: string, signal?: AbortSignal): Promise<DeleteAnchorCardResponse> {
    return apiDelete<DeleteAnchorCardResponse>(`/api/v1/character-cards/${encodeURIComponent(id)}`, signal);
}

/** 分页查询当前用户的跨画布商品卡库列表（支持 q/limit/offset）。 */
export function listProductCards(
    query: ProductCardListQuery = {},
    signal?: AbortSignal,
): Promise<ProductCardListResponse> {
    return apiGet<ProductCardListResponse>(
        "/api/v1/product-cards",
        compactApiParams({
            q: query.q?.trim() || undefined,
            limit: query.limit !== undefined && query.limit > 0 ? query.limit : undefined,
            offset: query.offset !== undefined && query.offset >= 0 ? query.offset : undefined,
        }),
        signal,
    );
}

/** 获取单条商品卡详情。 */
export function getProductCard(id: string, signal?: AbortSignal): Promise<ProductCardRecord> {
    return apiGet<ProductCardRecord>(`/api/v1/product-cards/${encodeURIComponent(id)}`, undefined, signal);
}

/** 新建一条商品卡并写入跨画布卡库（后端返回 HTTP 201）。 */
export function createProductCard(
    payload: SaveProductCardPayload,
    signal?: AbortSignal,
): Promise<ProductCardRecord> {
    return apiPost<ProductCardRecord>("/api/v1/product-cards", payload, signal);
}

/** 乐观锁更新指定商品卡（expectedRevision 冲突返回 409 conflict）。 */
export function updateProductCard(
    id: string,
    payload: SaveProductCardPayload,
    signal?: AbortSignal,
): Promise<ProductCardRecord> {
    return apiPatch<ProductCardRecord>(`/api/v1/product-cards/${encodeURIComponent(id)}`, payload, signal);
}

/** 删除指定商品卡并释放对应 resource_references 引用。 */
export function deleteProductCard(id: string, signal?: AbortSignal): Promise<DeleteAnchorCardResponse> {
    return apiDelete<DeleteAnchorCardResponse>(`/api/v1/product-cards/${encodeURIComponent(id)}`, signal);
}

/** 调用后端 VLM 识图填卡网关（支持 AbortSignal 取消），返回待核对的商品事实卡草稿。 */
export function analyzeProductCardImages(
    payload: AnalyzeProductCardPayload,
    signal?: AbortSignal,
): Promise<AnalyzeProductCardResult> {
    return apiPost<AnalyzeProductCardResult>("/api/v1/product-cards/analyze", payload, signal);
}
