import { describe, expect, it } from "vitest";

import { adminPoolAvailableCredits, toAdminUserUpdateInput } from "./users";

describe("toAdminUserUpdateInput 白名单映射", () => {
    it("只保留 strict DTO 可写字段，丢弃 credits/allowCustomChannel/时间戳等", () => {
        const payload = toAdminUserUpdateInput({
            id: "user-1",
            username: "  tester  ",
            phone: "13800138000",
            role: "admin",
            status: "ban",
            userGroup: "vip",
            password: "new-pass",
            credits: 99,
            allowCustomChannel: true,
            createdAt: "2026-12-20T00:00:00Z",
            avatarUrl: "https://example.com/a.png",
            creditAccount: { availableMicrocredits: 1 },
        });
        expect(payload).toEqual({
            id: "user-1",
            username: "tester",
            phone: "13800138000",
            role: "admin",
            status: "ban",
            userGroup: "vip",
            password: "new-pass",
        });
        expect(Object.keys(payload)).not.toContain("credits");
        expect(Object.keys(payload)).not.toContain("allowCustomChannel");
        expect(Object.keys(payload)).not.toContain("createdAt");
    });

    it("新增用户不携带空 id/空密码，缺省分组为 default", () => {
        const payload = toAdminUserUpdateInput({ id: "", username: "new-user", role: "user", status: "active", userGroup: "", password: "" });
        expect(payload).toEqual({ username: "new-user", role: "user", status: "active", userGroup: "default" });
    });

    it("adminPoolAvailableCredits 仅读取算力账户投影，不回退旧 user.credits", () => {
        const legacyOnly = { credits: 88 } as unknown as Parameters<typeof adminPoolAvailableCredits>[0];
        expect(adminPoolAvailableCredits(legacyOnly, "general")).toBeUndefined();
        expect(
            adminPoolAvailableCredits(
                { creditAccount: { availableMicrocredits: 2_500_000, imageAvailableMicrocredits: 1_000_000 } },
                "general",
            ),
        ).toBe(2.5);
        expect(
            adminPoolAvailableCredits(
                { creditAccount: { availableMicrocredits: 2_500_000, imageAvailableMicrocredits: 1_000_000 } },
                "image",
            ),
        ).toBe(1);
    });
});
