import type { ApiCallLog } from "@/services/api/admin";

export type LogView = "troubleshoot" | "billing" | "all" | "sms";

export function normalizeLogView(value: string | null): LogView {
    return value === "billing" || value === "all" || value === "sms" ? value : "troubleshoot";
}

const capabilityLabels: Record<string, string> = { text: "文本", image: "图片", video: "视频", audio: "音频" };
const requestKindLabels: Record<string, string> = {
    create: "模型生成",
    poll: "状态查询",
    download: "结果下载",
    upload: "上传 OSS",
    local_save: "保存文件",
    local_fallback: "本地兜底保存",
    offload: "同步 OSS",
    register: "登记素材",
    repair: "结果修复",
    cancel: "取消",
    "": "上游请求",
};

export function capabilityText(value?: string) {
    return capabilityLabels[value || ""] || "未知";
}

export function requestKindText(value?: string) {
    return requestKindLabels[value || ""] || "上游请求";
}

export function logStatus(log: Pick<ApiCallLog, "status" | "providerStatus">) {
    const providerStatus = log.providerStatus?.toLowerCase();
    if (log.status === "failed" || ["failed", "cancelled", "canceled", "expired"].includes(providerStatus || "")) return { label: "失败", tone: "error" as const };
    if (["queued", "pending", "processing", "running", "in_progress"].includes(providerStatus || "")) return { label: "处理中", tone: "warning" as const };
    return { label: "成功", tone: "success" as const };
}

export function logBillingLabel(log: Pick<ApiCallLog, "billable" | "billingAvailable" | "billingStatus">) {
    if (!log.billable) return "不计费";
    if (!log.billingAvailable) return "未扣积分";
    const labels: Record<string, string> = { settled: "已结算", refunded: "已退回", uncertain: "待核对", running: "运行中", reserved: "已预授权" };
    return log.billingStatus ? labels[log.billingStatus] || log.billingStatus : "已预授权";
}

// 人工查询上游只针对失败或未完成的视频生成。
export function videoRecoveryAvailable(log: Pick<ApiCallLog, "capability" | "taskId" | "taskStatus" | "status">) {
    if (log.capability !== "video" || !log.taskId) return false;
    return log.taskStatus === "failed" || log.taskStatus === "cancelled" || !log.taskStatus;
}
