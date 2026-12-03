import type { AdminSmsVendorSetting } from "@/services/api/admin";

export type SmsVendorKey = "aliyun" | "tencent";

export const SMS_VENDOR_LABELS: Record<SmsVendorKey, string> = {
    aliyun: "阿里云",
    tencent: "腾讯云",
};

export const SMS_VENDOR_HINTS: Record<SmsVendorKey, string> = {
    aliyun: "国内短信 · dysmsapi",
    tencent: "国内短信 · 需 SDK AppId",
};

export function isSmsVendorConfigured(vendor: AdminSmsVendorSetting | undefined, key: SmsVendorKey) {
    if (!vendor) return false;
    const hasSecret = Boolean(vendor.accessKeyId?.trim()) && Boolean(vendor.signName?.trim());
    if (key === "tencent") {
        return hasSecret && Boolean(vendor.sdkAppId?.trim());
    }
    return hasSecret;
}