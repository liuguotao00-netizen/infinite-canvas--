import assert from "node:assert/strict";
import { test } from "vitest";

import type { AuthUser } from "@/shared/api/auth";
import { authUserProfileEqual, mergeAuthUser } from "./auth-user-merge";

function user(overrides: Partial<AuthUser> = {}): AuthUser {
    return {
        id: "u1",
        username: "tester",
        phoneMasked: "138****0000",
        avatarUrl: "",
        role: "user",
        credits: 10,
        hasPassword: true,
        createdAt: "2026-01-01T00:00:00.000Z",
        updatedAt: "2026-01-01T00:00:00.000Z",
        ...overrides,
    } as AuthUser;
}

test("mergeAuthUser 仅覆盖刷新字段", () => {
    const merged = mergeAuthUser(user({ credits: 10 }), user({ credits: 25, updatedAt: "2026-01-02T00:00:00.000Z" }));
    assert.equal(merged.credits, 25);
    assert.equal(merged.username, "tester");
});

test("authUserProfileEqual 在资料未变时返回 true", () => {
    const current = user({ credits: 10, displayName: "小画师" });
    const next = user({ credits: 10, displayName: "小画师", updatedAt: current.updatedAt });
    assert.equal(authUserProfileEqual(current, next), true);
    assert.equal(authUserProfileEqual(current, user({ credits: 10, displayName: "大画师", updatedAt: current.updatedAt })), false);
});
