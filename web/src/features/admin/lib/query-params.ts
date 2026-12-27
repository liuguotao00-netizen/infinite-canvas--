import dayjs from "dayjs";

/**
 * 管理端/前端公共日期、时区与查询参数辅助（无业务依赖，归属 shared/lib）：
 * - 统一本地时区名称与日期格式化，避免各页面重复实现；
 * - 提供 URLSearchParams 读写与日期范围预设，供日志/分析/列表筛选复用。
 */

/** 浏览器本地时区名称；无法获取时回退 UTC，与后端按 tz 分桶接口约定一致。 */
export function browserTimeZone() {
    try {
        return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
    } catch {
        return "UTC";
    }
}

/** 格式化接口时间戳为本地展示文本；空值或非法时间保留原值/占位。 */
export function formatDateTime(value?: string, pattern = "YYYY-MM-DD HH:mm:ss", fallback = "-") {
    if (!value) return fallback;
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.format(pattern) : value;
}

/** 本地自然日范围预设（含今天向前 days 天）。 */
export function localRangePreset(days: number) {
    const today = dayjs().startOf("day");
    return { from: today.subtract(days - 1, "day").format("YYYY-MM-DD"), to: today.format("YYYY-MM-DD") };
}

/** 默认查询范围：近 30 天本地自然日。 */
export function localDefaultRange() {
    return localRangePreset(30);
}

/** 规范化 YYYY-MM-DD 日期查询值；非法格式或不存在日期返回空串。 */
export function normalizeDateQueryParam(value: string | null | undefined) {
    if (!value || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return "";
    const parsed = dayjs(value);
    return parsed.isValid() && parsed.format("YYYY-MM-DD") === value ? value : "";
}

/** 读取正整数查询参数并回退默认值。 */
export function positiveIntQueryParam(value: string | null | undefined, fallback: number) {
    const parsed = Number(value);
    return Number.isInteger(parsed) && parsed > 0 ? parsed : fallback;
}
