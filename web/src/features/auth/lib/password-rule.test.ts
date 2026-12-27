import { describe, expect, it } from "vitest";
import { validatePasswordRule } from "./password-rule";

describe("validatePasswordRule", () => {
    it("matches backend rule: >=8 chars with letter and digit", () => {
        expect(validatePasswordRule("abc123")).toBe("密码至少 8 位");
        expect(validatePasswordRule("abcdefgh")).toBe("密码需同时包含字母和数字");
        expect(validatePasswordRule("12345678")).toBe("密码需同时包含字母和数字");
        expect(validatePasswordRule("abcd1234")).toBeNull();
    });
});
