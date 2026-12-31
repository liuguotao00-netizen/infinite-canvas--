import type { AssetCategory } from "@/shared/types/asset";

export type { AssetCategory };

const ASSET_CATEGORIES: readonly AssetCategory[] = ["character", "product", "environment", "prop", "material", "other"] as const;

const LABELS: Record<AssetCategory, string> = {
    character: "角色",
    product: "商品",
    environment: "场景",
    prop: "道具",
    material: "素材",
    other: "其他",
};

export function assetCategoryLabel(category?: string) {
    const key = String(category || "").trim() as AssetCategory;
    return LABELS[key] || (category?.trim() ? category : "未分类");
}

export function defaultAssetCategoryForKind(kind?: string): AssetCategory {
    switch (kind) {
        case "image":
        case "video":
        case "audio":
            return "material";
        default:
            return "other";
    }
}

export function assignableAssetCategories(): AssetCategory[] {
    return [...ASSET_CATEGORIES];
}
