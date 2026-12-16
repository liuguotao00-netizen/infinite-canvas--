export const ASSET_CATEGORIES = ["character", "environment", "prop", "material", "other"] as const;

export type AssetCategory = (typeof ASSET_CATEGORIES)[number];

const LABELS: Record<AssetCategory, string> = {
    character: "角色",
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

const LEGACY_ASSET_CATEGORY_MAP: Record<string, AssetCategory> = {
    wardrobe: "prop",
    weapon: "prop",
    accessory: "prop",
    style: "material",
};

export function normalizeAssetCategory(value: unknown, fallback: AssetCategory = "other"): AssetCategory {
    if (typeof value !== "string") return fallback;
    const normalized = value.trim().toLowerCase();
    if ((ASSET_CATEGORIES as readonly string[]).includes(normalized)) return normalized as AssetCategory;
    return LEGACY_ASSET_CATEGORY_MAP[normalized] || fallback;
}
