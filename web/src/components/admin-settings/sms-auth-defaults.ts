import type { AdminSmsAuthSetting, AdminSmsVendorSetting } from "@/services/api/admin";

const emptyVendor = (): AdminSmsVendorSetting => ({
    accessKeyId: "",
    accessKeySecret: "",
    region: "",
    sdkAppId: "",
    signName: "",
    templates: { login: "", register: "", resetPassword: "", bind: "" },
});

export const emptySmsAuth = (): AdminSmsAuthSetting => ({
    provider: "aliyun",
    codeTtlSeconds: 300,
    sendIntervalSeconds: 60,
    phoneHourlyLimit: 5,
    phoneDailyLimit: 10,
    ipHourlyLimit: 10,
    ipDailyLimit: 30,
    globalDailyLimit: 3000,
    phoneBlacklist: [],
    ipBlacklist: [],
    aliyun: emptyVendor(),
    tencent: { ...emptyVendor() },
});