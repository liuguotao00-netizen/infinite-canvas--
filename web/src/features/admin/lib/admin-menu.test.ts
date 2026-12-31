import { Library, PersonStanding } from "lucide-react";
import { describe, expect, test } from "vitest";

import { ADMIN_MENU_GROUPS, filterAdminMenuGroups, isAdminLogicalModelsPath } from "./admin-menu";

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

    test("默认管理菜单包含知识库管理入口并使用 BookOpen 图标", () => {
        const agentGroup = ADMIN_MENU_GROUPS.find((group) => group.key === "agent-config");
        const knowledgeItem = agentGroup?.children.find((item) => item.key === "/admin/agent/knowledge");
        expect(knowledgeItem).toBeDefined();
        expect(knowledgeItem?.label).toBe("知识库管理");
        expect(knowledgeItem?.icon).toBe(Library);
        const visibleWithoutLogicalModels = filterAdminMenuGroups(ADMIN_MENU_GROUPS, false);
        expect(visibleWithoutLogicalModels.flatMap((group) => group.children.map((item) => item.key))).toContain("/admin/agent/knowledge");
    });

    test("默认管理菜单在创作与扩展下包含姿势参考库入口", () => {
        const creativeGroup = ADMIN_MENU_GROUPS.find((group) => group.key === "creative");
        const poseItem = creativeGroup?.children.find((item) => item.key === "/admin/pose-library");
        expect(poseItem).toBeDefined();
        expect(poseItem?.label).toBe("姿势参考库");
        expect(poseItem?.icon).toBe(PersonStanding);
        const visibleWithoutLogicalModels = filterAdminMenuGroups(ADMIN_MENU_GROUPS, false);
        expect(visibleWithoutLogicalModels.flatMap((group) => group.children.map((item) => item.key))).toContain("/admin/pose-library");
    });

    test("识别前台模型路由及子路径", () => {
        expect(isAdminLogicalModelsPath("/admin/logical-models")).toBe(true);
        expect(isAdminLogicalModelsPath("/admin/logical-models/new")).toBe(true);
        expect(isAdminLogicalModelsPath("/admin/models")).toBe(false);
        expect(isAdminLogicalModelsPath("/admin")).toBe(false);
    });

    test("运营监控包含模型性能入口，模型与渠道包含调度与安全策略入口", () => {
        const opsGroup = ADMIN_MENU_GROUPS.find((group) => group.key === "ops-monitor");
        expect(opsGroup?.children.some((item) => item.key === "/admin/model-performance")).toBe(true);
        const modelGroup = ADMIN_MENU_GROUPS.find((group) => group.key === "model-channel");
        expect(modelGroup?.children.some((item) => item.key === "/admin/gateway-policy")).toBe(true);
    });
});
