import { describe, expect, test } from "vitest";

import { filterAdminMenuGroups, isAdminLogicalModelsPath } from "./admin-menu";

const groups = [
    {
        key: "model-channel",
        children: [
            { key: "/admin/channels", title: "渠道管理" },
            { key: "/admin/logical-models", title: "前台模型" },
        ],
    },
    {
        key: "system",
        children: [{ key: "/admin/features", title: "功能开放" }],
    },
];

describe("admin-menu", () => {
    test("关闭前台模型开关时隐藏前台模型菜单项", () => {
        const visible = filterAdminMenuGroups(groups, false);
        expect(visible.flatMap((group) => group.children.map((item) => item.key))).toEqual(["/admin/channels", "/admin/features"]);
    });

    test("开启前台模型开关时保留完整菜单", () => {
        const visible = filterAdminMenuGroups(groups, true);
        expect(visible.flatMap((group) => group.children.map((item) => item.key))).toContain("/admin/logical-models");
    });

    test("识别前台模型路由及子路径", () => {
        expect(isAdminLogicalModelsPath("/admin/logical-models")).toBe(true);
        expect(isAdminLogicalModelsPath("/admin/logical-models/new")).toBe(true);
        expect(isAdminLogicalModelsPath("/admin/models")).toBe(false);
        expect(isAdminLogicalModelsPath("/admin")).toBe(false);
    });
});
