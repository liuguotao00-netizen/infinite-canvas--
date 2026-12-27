import type { AdminSmsVendorSetting } from "@/features/admin";

export type SmsVendorKey = "aliyun" | "tencent";

export const DEFAULT_TENCENT_SMS_REGION = "ap-guangzhou";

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
    const secretReady = Boolean(vendor.accessKeySecret?.trim()) || Boolean(vendor.hasAccessKeySecret);
    const hasRequiredCredentials = Boolean(vendor.accessKeyId?.trim()) && Boolean(vendor.signName?.trim()) && secretReady;
    if (key === "tencent") {
        return hasRequiredCredentials && Boolean(vendor.sdkAppId?.trim());
    }
    return hasRequiredCredentials;
}