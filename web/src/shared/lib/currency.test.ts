import { describe, expect, it } from "vitest";
import { formatCurrencyFen } from "./currency";

describe("formatCurrencyFen", () => {
    it("formats CNY by default", () => {
        expect(formatCurrencyFen(1000)).toBe("¥10.00");
        expect(formatCurrencyFen(1234, "CNY")).toBe("¥12.34");
        expect(formatCurrencyFen(0, "")).toBe("¥0.00");
    });

    it("formats USD with dollar sign", () => {
        expect(formatCurrencyFen(1000, "USD")).toBe("$10.00");
        expect(formatCurrencyFen(99, "usd")).toBe("$0.99");
    });

    it("formats other currencies with ISO code suffix", () => {
        expect(formatCurrencyFen(2550, "EUR")).toBe("25.50 EUR");
    });
});
