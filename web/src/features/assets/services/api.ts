import { apiGet, compactApiParams } from "@/shared/api/client";

export type AssetLibraryItem = {
    id: string;
    title: string;
    type: "text" | "image" | "video" | "audio";
    coverUrl: string;
    tags: string[];
    category: string;
    description: string;
    content: string;
    url: string;
    createdAt: string;
    updatedAt: string;
};

type AssetLibraryResponse = {
    items: AssetLibraryItem[];
    tags: string[];
    categories: string[];
    total: number;
};

type AssetLibraryQuery = {
    keyword?: string;
    type?: string;
    category?: string;
    tag?: string[];
    page?: number;
    pageSize?: number;
};

export async function fetchAssetLibrary(query: AssetLibraryQuery = {}) {
    return apiGet<AssetLibraryResponse>("/api/assets", compactApiParams(query));
}
