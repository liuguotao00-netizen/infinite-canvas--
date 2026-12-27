export type ReferenceImage = {
    id: string;
    name: string;
    type: string;
    dataUrl: string;
    url?: string;
    storageKey?: string;
    role?: "reference" | "mask";
    source?: "upload" | "result" | "asset" | "library" | "clipboard";
    temporary?: boolean;
    assetId?: string;
    width?: number;
    height?: number;
    bytes?: number;
};
