import { BRAND_SLUG } from "@/constant/brand";
import type { AdminStorageProvider } from "@/services/api/admin";

/** 管理端选择的存储方式；local 表示不启用对象存储提供商。 */
export type StorageVendor = "local" | "volcengine" | "aliyun" | "tencent" | "qiniu" | "s3";

export type StorageVendorOption = {
    id: StorageVendor;
    label: string;
    short: string;
    description: string;
};

export const STORAGE_VENDOR_OPTIONS: StorageVendorOption[] = [
    { id: "local", label: "服务器本地", short: "本地磁盘", description: "新增资源写入当前部署的数据目录，通过站点根地址由后端代理读取。" },
    { id: "volcengine", label: "火山引擎 TOS", short: "对象存储", description: "S3 兼容 Endpoint，Region 如 cn-beijing。" },
    { id: "aliyun", label: "阿里云 OSS", short: "对象存储", description: "填写 Bucket 与 Endpoint（如 oss-cn-hangzhou.aliyuncs.com）。" },
    { id: "tencent", label: "腾讯云 COS", short: "对象存储", description: "可由 Region 生成 Endpoint（cos.<region>.myqcloud.com）。" },
    { id: "qiniu", label: "七牛云 Kodo", short: "对象存储", description: "使用 Kodo S3 兼容接入 Endpoint 与密钥。" },
    { id: "s3", label: "S3 兼容存储", short: "对象存储", description: "AWS S3、Cloudflare R2、MinIO 等自定义 S3 Endpoint。" },
];

export function storageVendorLabel(vendor: StorageVendor) {
    return STORAGE_VENDOR_OPTIONS.find((item) => item.id === vendor)?.label || vendor;
}

export function vendorPreset(vendor: Exclude<StorageVendor, "local">): Partial<AdminStorageProvider> {
    switch (vendor) {
        case "volcengine":
            return { type: "s3", vendor, name: "火山引擎 TOS", region: "cn-beijing", endpoint: "https://tos-s3-cn-beijing.volces.com", bucketInHost: false, pathPrefix: BRAND_SLUG };
        case "aliyun":
            return { type: "s3", vendor, name: "阿里云 OSS", region: "oss-cn-hangzhou", endpoint: "https://oss-cn-hangzhou.aliyuncs.com", bucketInHost: true, pathPrefix: BRAND_SLUG };
        case "tencent":
            return { type: "s3", vendor, name: "腾讯云 COS", region: "ap-guangzhou", endpoint: "https://cos.ap-guangzhou.myqcloud.com", bucketInHost: false, pathPrefix: BRAND_SLUG };
        case "qiniu":
            return { type: "s3", vendor, name: "七牛云 Kodo", region: "cn-east-1", endpoint: "https://s3.cn-east-1.qiniucs.com", bucketInHost: false, pathPrefix: BRAND_SLUG };
        case "s3":
            return { type: "s3", vendor, name: "S3 兼容存储", region: "auto", endpoint: "", bucketInHost: false, pathPrefix: BRAND_SLUG };
        default:
            return { type: "s3", vendor: "s3", name: "S3 兼容存储", pathPrefix: BRAND_SLUG };
    }
}

export function inferProviderVendor(provider: AdminStorageProvider): StorageVendor | "" {
    const vendor = (provider.vendor || "").trim().toLowerCase() as StorageVendor;
    if (STORAGE_VENDOR_OPTIONS.some((item) => item.id === vendor)) return vendor;
    return provider.type === "s3" && provider.enabled ? "s3" : "";
}

export function detectActiveStorageVendor(providers: AdminStorageProvider[]): StorageVendor {
    const enabled = providers.find((item) => item.enabled && item.type === "s3");
    if (!enabled) return "local";
    return inferProviderVendor(enabled) || "s3";
}

export function findProviderForVendor(providers: AdminStorageProvider[], vendor: StorageVendor): AdminStorageProvider | undefined {
    if (vendor === "local") return undefined;
    return providers.find((item) => inferProviderVendor(item) === vendor || (item.vendor || "").toLowerCase() === vendor);
}

export function applyStorageVendorSelection(
    providers: AdminStorageProvider[],
    vendor: StorageVendor,
    extras: { drafts?: Partial<Record<StorageVendor, AdminStorageProvider>> } = {},
): AdminStorageProvider[] {
    if (vendor === "local") {
        return [];
    }
    const existing = extras.drafts?.[vendor] || findProviderForVendor(providers, vendor);
    const preset = vendorPreset(vendor);
    if (existing) {
        return [
            {
                ...emptyS3StorageProvider,
                ...preset,
                ...existing,
                vendor,
                type: "s3",
                enabled: true,
            },
        ];
    }
    return [
        {
            ...emptyS3StorageProvider,
            ...preset,
            id: "",
            enabled: true,
        },
    ];
}

export function activeProviderIndex(providers: AdminStorageProvider[], vendor: StorageVendor): number {
    if (vendor === "local") return -1;
    return providers.findIndex((item) => item.enabled && ((item.vendor || "").toLowerCase() === vendor || inferProviderVendor(item) === vendor));
}

export const emptyS3StorageProvider: AdminStorageProvider = {
    id: "",
    name: "",
    type: "s3",
    endpoint: "",
    region: "auto",
    bucket: "",
    bucketInHost: false,
    accessKeyId: "",
    secretAccessKey: "",
    sessionToken: "",
    s3Preset: "custom",
    pathStyle: false,
    pathPrefix: BRAND_SLUG,
    enabled: true,
    ownerUserId: "",
    capacityBytes: 0,
    capacityCheckedAt: "",
    capacityExceeded: false,
    testedAt: "",
    testedDigest: "",
    hasSecretAccessKey: false,
    hasSessionToken: false,
};
