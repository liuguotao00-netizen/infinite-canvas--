import { describe, expect, it } from "vitest";

import { ApiError, createAbortError } from "@/shared/api/client";
import { shouldRetryQuery } from "./query-client";

describe("shared/lib/query-client 智能重试策略", () => {
    it("ApiError 4xx 与 AbortError 绝不重试", () => {
        expect(shouldRetryQuery(0, new ApiError("bad request", 400))).toBe(false);
        expect(shouldRetryQuery(0, new ApiError("unauthorized", 401))).toBe(false);
        expect(shouldRetryQuery(0, new ApiError("forbidden", 403))).toBe(false);
        expect(shouldRetryQuery(0, new ApiError("not found", 404))).toBe(false);
        expect(shouldRetryQuery(0, new ApiError("rate limit", 429))).toBe(false);
        expect(shouldRetryQuery(0, createAbortError())).toBe(false);
    });

    it("网络抖动与 5xx 最多重试 1 次", () => {
        expect(shouldRetryQuery(0, new ApiError("network error", 0))).toBe(true);
        expect(shouldRetryQuery(1, new ApiError("network error", 0))).toBe(false);
        expect(shouldRetryQuery(0, new ApiError("internal error", 500))).toBe(true);
        expect(shouldRetryQuery(1, new ApiError("internal error", 500))).toBe(false);
        expect(shouldRetryQuery(0, new Error("Failed to fetch"))).toBe(true);
        expect(shouldRetryQuery(1, new Error("Failed to fetch"))).toBe(false);
    });
});
