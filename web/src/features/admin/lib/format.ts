import dayjs from "dayjs";

/** 管理端统一时间格式化：固定格式 YYYY-MM-DD HH:mm:ss。 */
export function formatDateTime(value?: string, empty = "-") {
    if (!value) return empty;
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.format("YYYY-MM-DD HH:mm:ss") : value;
}

/** 管理端本地化时间展示（zh-CN，24 小时制）。 */
export function formatLocaleTime(value?: string, empty = "--") {
    if (!value) return empty;
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString("zh-CN", { hour12: false });
}

/** 管理端耗时格式化（ms / s / min）。 */
export function formatLatency(value: number, empty = "0 ms") {
    if (!Number.isFinite(value) || value <= 0) return empty;
    if (value >= 60_000) return `${(value / 60_000).toFixed(1)} min`;
    return value >= 1000 ? `${(value / 1000).toFixed(1)} s` : `${value} ms`;
}
