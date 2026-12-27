import { inferProviderVendor, type StorageVendor } from "./storage-vendor";
import type { AdminPrivateStorageSettings, AdminStorageProvider } from "@/features/admin/services";

export type S3Preset = "aws" | "r2" | "b2" | "rustfs" | "custom";

export const S3_PRESET_OPTIONS: Array<{ label: string; value: S3Preset }> = [
    { label: "AWS S3", value: "aws" },
    { label: "Cloudflare R2", value: "r2" },
    { label: "Backblaze B2", value: "b2" },
    { label: "RustFS", value: "rustfs" },
    { label: "自定义", value: "custom" },
];

export const S3_PRESET_HINTS: Record<S3Preset, { region: string; endpoint: string; help: string }> = {
    aws: { region: "us-east-1", endpoint: "https://s3.us-east-1.amazonaws.com", help: "填写 AWS 区域对应的 S3 服务根 URL。" },
    r2: { region: "auto", endpoint: "https://<account-id>.r2.cloudflarestorage.com", help: "Endpoint 使用 R2 控制台提供的账户级 S3 API 根 URL。" },
    b2: { region: "us-west-004", endpoint: "https://s3.us-west-004.backblazeb2.com", help: "Region 和 Endpoint 应与 Backblaze B2 Bucket 所在区域一致。" },
    rustfs: { region: "us-east-1", endpoint: "http://127.0.0.1:9000", help: "填写后端可访问的 RustFS S3 服务根 URL。" },
    custom: { region: "us-east-1", endpoint: "https://s3.example.com", help: "填写兼容 S3 API 的服务根 URL，不要包含 Bucket 或对象路径。" },
};

export const VOLCENGINE_TOS_REGION_HINT = "cn-beijing、cn-shanghai、cn-guangzhou、cn-hongkong、ap-southeast-1、ap-southeast-3";

const VOLCENGINE_TOS_HOST_PATTERN = /^(?:([a-z0-9][a-z0-9-]*)\.)?tos-(?!s3-)([a-z0-9-]+)\.(volces\.com|ivolces\.com)$/;
const VOLCENGINE_TOS_REGION_PATTERN = /^[a-z0-9]+(?:-[a-z0-9]+)+$/;

export function accessKeyIdLabel(vendor: StorageVendor) {
    if (vendor === "aliyun") return "AccessKey ID";
    if (vendor === "tencent") return "SecretId";
    if (vendor === "qiniu") return "AccessKey";
    return "Access Key ID";
}

export function accessKeySecretLabel(vendor: StorageVendor) {
    if (vendor === "aliyun") return "AccessKey Secret";
    if (vendor === "tencent") return "SecretKey";
    if (vendor === "qiniu") return "SecretKey";
    return "Secret Access Key";
}

function volcengineTOSLocationError(region: string, endpoint: string) {
    if (region && !VOLCENGINE_TOS_REGION_PATTERN.test(region)) return "火山引擎 TOS Region 格式不正确，例如 cn-beijing";
    let hostname = "";
    try {
        hostname = new URL(endpoint).hostname;
    } catch {
        return endpoint ? "火山引擎 TOS Endpoint 格式不正确" : "";
    }
    if (!VOLCENGINE_TOS_HOST_PATTERN.test(hostname)) return "火山引擎 TOS 仅支持官方 Endpoint（tos-<地域>.volces.com），其他服务请选择 S3 兼容存储";
    return "";
}

export function normalizeVolcengineTOSLocation(input: { region: string; endpoint: string; bucket: string }) {
    let region = (input.region || "").trim().toLowerCase();
    let endpoint = (input.endpoint || "").trim().replace(/\/+$/, "");
    if (!endpoint) return { region, endpoint: VOLCENGINE_TOS_REGION_PATTERN.test(region) ? `https://tos-${region}.volces.com` : "" };
    if (!endpoint.includes("://")) endpoint = `https://${endpoint}`;
    let parsed: URL;
    try {
        parsed = new URL(endpoint);
    } catch {
        return { region, endpoint };
    }
    const match = VOLCENGINE_TOS_HOST_PATTERN.exec(parsed.hostname.replace(/\.$/, ""));
    if (!match || (match[1] && match[1] !== (input.bucket || "").trim().toLowerCase())) return { region, endpoint };
    if (!region) region = match[2];
    const host = `tos-${match[2]}.${match[3]}${parsed.port ? `:${parsed.port}` : ""}`;
    const path = parsed.pathname === "/" ? "" : parsed.pathname;
    return { region, endpoint: `${parsed.protocol}//${host}${path}${parsed.search}${parsed.hash}`.replace(/\/+$/, "") };
}

const QINIU_REGION_ALIAS: Record<string, string> = {
    z0: "cn-east-1",
    "cn-east-1": "cn-east-1",
    z1: "cn-north-1",
    "cn-north-1": "cn-north-1",
    z2: "cn-south-1",
    "cn-south-1": "cn-south-1",
    na0: "us-north-1",
    "us-north-1": "us-north-1",
    as0: "ap-southeast-1",
    "ap-southeast-1": "ap-southeast-1",
    "cn-east-2": "cn-east-2",
    zhejiang2: "cn-east-2",
};

const QINIU_REGION_CANDIDATES = [
    "cn-east-2",
    "cn-east-1",
    "cn-north-1",
    "cn-south-1",
    "us-north-1",
    "ap-southeast-1",
    "z0",
    "z1",
    "z2",
    "na0",
    "as0",
    "zhejiang2",
];

/** 与后端 storage.NormalizeQiniuLocation 保持一致的七牛 S3 兼容 Region 与 Endpoint 归一化。 */
export function normalizeQiniuS3Location(input: { region: string; endpoint: string }) {
    const rawRegion = (input.region || "").trim();
    const rawEndpoint = (input.endpoint || "").trim().replace(/\/+$/, "");
    let candidate = rawRegion.toLowerCase();
    if (!candidate && rawEndpoint) {
        const lowerEndpoint = rawEndpoint.toLowerCase();
        candidate = QINIU_REGION_CANDIDATES.find((item) => lowerEndpoint.includes(item)) || "";
    }
    const mapped = QINIU_REGION_ALIAS[candidate] || "";
    if (!mapped) return { region: rawRegion, endpoint: rawEndpoint };
    return { region: mapped, endpoint: rawEndpoint || `https://s3.${mapped}.qiniucs.com` };
}

function applyVendorDraft(provider: AdminStorageProvider): AdminStorageProvider {
    const vendor = inferProviderVendor(provider) || "s3";
    const next = { ...provider, vendor, endpoint: (provider.endpoint || "").replace(/\/+$/, ""), region: (provider.region || "").trim(), bucket: (provider.bucket || "").trim() };
    if (vendor === "tencent" && !next.endpoint && next.region) next.endpoint = `https://cos.${next.region}.myqcloud.com`;
    if (vendor === "aliyun" && !next.endpoint && next.region.startsWith("oss-")) next.endpoint = `https://${next.region}.aliyuncs.com`;
    if (vendor === "qiniu") {
        const location = normalizeQiniuS3Location({ region: next.region, endpoint: next.endpoint });
        next.region = location.region;
        next.endpoint = location.endpoint;
    }
    if (vendor === "volcengine") {
        const location = normalizeVolcengineTOSLocation({ region: next.region, endpoint: next.endpoint, bucket: next.bucket });
        next.region = location.region;
        next.endpoint = location.endpoint;
        next.pathStyle = false;
        next.bucketInHost = false;
    }
    if (vendor === "s3" && next.pathStyle) next.bucketInHost = false;
    return next;
}

function validateServerPublicBaseURL(value: string) {
    const trimmed = value.trim();
    if (!trimmed) return "服务器本地存储需要填写服务器访问地址";
    try {
        const parsed = new URL(trimmed);
        if (!parsed.hostname || !["http:", "https:"].includes(parsed.protocol)) return "服务器访问地址必须是完整的 http/https 地址";
        if (parsed.username || parsed.password) return "服务器访问地址不能包含认证信息";
        if (parsed.search || parsed.hash) return "服务器访问地址不能包含查询参数或片段";
        if (parsed.pathname.replace(/\/+$/, "").endsWith("/api")) return "服务器访问地址请填写站点根地址，不要包含 /api";
        return "";
    } catch {
        return "服务器访问地址必须是完整的 http/https 地址";
    }
}

export function validateStorageDraft(settings: AdminPrivateStorageSettings, vendor: StorageVendor) {
    if (vendor === "local") return validateServerPublicBaseURL(settings.serverPublicBaseUrl || "");
    const provider = applyVendorDraft(settings.providers?.[0] || ({} as AdminStorageProvider));
    if (!provider.bucket?.trim()) return "请填写对象存储 Bucket";
    if (!provider.endpoint?.trim()) {
        if (vendor === "tencent") return "请填写腾讯云 COS Region 或 Endpoint";
        if (vendor === "qiniu") return "请填写七牛云 S3 兼容 Endpoint（如 https://s3.cn-east-1.qiniucs.com）";
        if (vendor === "volcengine") return "请填写火山引擎 TOS Region 或 Endpoint";
        if (vendor === "s3") return "请填写 S3 Endpoint 服务根 URL";
        return "请填写阿里云 OSS Endpoint";
    }
    if (vendor === "s3" && !provider.region?.trim()) return "请填写 S3 Region";
    if (vendor === "qiniu" && !provider.region?.trim()) return "请填写七牛云 Kodo Region（如 cn-east-1）";
    if (vendor === "s3" && !S3_PRESET_OPTIONS.some((item) => item.value === provider.s3Preset)) return "S3 预设无效";
    if (vendor === "volcengine") {
        if (!provider.region?.trim()) return "请填写火山引擎 TOS Region";
        const locationError = volcengineTOSLocationError(provider.region, provider.endpoint);
        if (locationError) return locationError;
    }
    const endpointError = validateStorageEndpoint(provider.endpoint);
    if (endpointError) return endpointError;
    if (!provider.accessKeyId?.trim()) return `请填写 ${accessKeyIdLabel(vendor)}`;
    if (!provider.secretAccessKey?.trim() && !provider.hasSecretAccessKey) return `请填写 ${accessKeySecretLabel(vendor)}`;
    return "";
}

function validateStorageEndpoint(value: string) {
    try {
        const parsed = new URL(value);
        if (!["http:", "https:"].includes(parsed.protocol)) return "Endpoint 必须是完整的 http/https 地址";
        if (parsed.username || parsed.password) return "Endpoint 不能包含认证信息";
        if (parsed.search || parsed.hash) return "Endpoint 不能包含查询参数或片段";
        if (parsed.pathname.replace(/\/+$/, "") !== "") return "Endpoint 必须是服务根 URL，不要包含路径";
        return "";
    } catch {
        return "Endpoint 必须是完整的 http/https 地址";
    }
}