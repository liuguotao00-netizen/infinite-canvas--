import { describe, expect, it } from "vitest";

import { browserTimeZone, formatDateTime, localDefaultRange, localRangePreset, normalizeDateQueryParam } from "@/features/admin/lib/query-params";
import { patchLogSearchParams, readLogSearchFilters, toApiLogQuery } from "./log-params";

describe("admin logs query params", () => {
    it("默认分页/筛选值写回 URL 时会被清理，非默认值写入", () => {
        const current = new URLSearchParams("view=troubleshoot&page=2&filter=abc");
        const next = patchLogSearchParams(current, { filter: "", page: 1, status: "failed", pageSize: 50 });
        expect(next.has("filter")).toBe(false);
        expect(next.has("page")).toBe(false);
        expect(next.get("status")).toBe("failed");
        expect(next.get("pageSize")).toBe("50");
    });

    it("读取日志筛选参数并转为 API 查询（带浏览器时区与日期校验）", () => {
        const filters = readLogSearchFilters(new URLSearchParams("view=billing&filter=abc&status=failed&from=2026-01-02&to=bad&date=2026-02-03&page=2&pageSize=50"));
        expect(filters.view).toBe("billing");
        expect(filters.keyword).toBe("abc");
        expect(filters.from).toBe("2026-01-02");
        expect(filters.to).toBe("");
        expect(filters.smsDate).toBe("2026-02-03");
        expect(filters.page).toBe(2);
        expect(filters.pageSize).toBe(50);

        const query = toApiLogQuery(filters);
        expect(query.tz).toBe(browserTimeZone());
        expect(query.from).toBe("2026-01-02");
        expect(query.to).toBeUndefined();
        expect(query.status).toBe("failed");
    });

    it("日期查询工具归属 features/admin/lib/query-params 且保持本地自然日范围", () => {
        const preset = localRangePreset(7);
        expect(preset.from).toMatch(/^\d{4}-\d{2}-\d{2}$/);
        expect(preset.to).toMatch(/^\d{4}-\d{2}-\d{2}$/);
        expect(localDefaultRange().from).toMatch(/^\d{4}-\d{2}-\d{2}$/);
        expect(normalizeDateQueryParam("2026-12-01")).toBe("2026-12-01");
        expect(normalizeDateQueryParam("2026-13-40")).toBe("");
        expect(formatDateTime("2026-12-01T00:00:00Z", "YYYY-MM-DD")).toBe("2026-12-01");
    });
});
