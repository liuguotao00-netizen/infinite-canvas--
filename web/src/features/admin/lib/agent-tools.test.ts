import assert from "node:assert/strict";
import { describe, test } from "vitest";

import type { AdminAgentToolItem } from "../services/types/agent-tools";
import {
    agentToolEffectiveStatus,
    agentToolRiskLabel,
    agentToolStatusLabel,
    batchSetToolsDisabled,
    countAgentToolStates,
    filterAgentTools,
    groupAgentTools,
    normalizeDisabledTools,
    sameDisabledTools,
    savedPolicyMatches,
} from "./agent-tools";

const tools: AdminAgentToolItem[] = [
    { name: "get_node", description: "读取节点", domain: "read", risk: "read", conditions: [], enabled: true },
    { name: "generate_image", description: "生成图片", domain: "media", risk: "media", conditions: [], enabled: true },
    { name: "read_skill_file", description: "读取技能文件", domain: "read", risk: "read", conditions: [{ key: "system_skill_required", label: "需选中系统技能", description: "仅选中系统技能时可用", source: "run_context" }], enabled: true },
    { name: "analyze_video", description: "分析视频", domain: "vision", risk: "read", conditions: [{ key: "video_analysis_required", label: "需开启视频分析", description: "仅开启视频分析时可用", source: "run_context" }], enabled: true },
    { name: "memory_update", description: "更新长期记忆", domain: "read", risk: "read", conditions: [{ key: "memory_enabled", label: "需开启长期记忆", description: "长期记忆关闭时隐藏", source: "run_context" }], enabled: true },
    { name: "memory_search", description: "检索长期记忆", domain: "read", risk: "read", conditions: [{ key: "memory_enabled", label: "需开启长期记忆", description: "长期记忆关闭时隐藏", source: "run_context" }], enabled: true },
];

describe("agent-tools admin helpers", () => {
    test("distinguishes admin switch from conditional effective status", () => {
        const disabled = ["analyze_video"];
        assert.equal(agentToolEffectiveStatus(tools[0]!, disabled), "enabled");
        assert.equal(agentToolEffectiveStatus(tools[2]!, []), "conditional");
        assert.equal(agentToolEffectiveStatus(tools[3]!, disabled), "disabled");
        assert.equal(agentToolEffectiveStatus(tools[4]!, []), "conditional");
        assert.equal(agentToolStatusLabel(tools[2]!, []), "条件可用");
        assert.equal(agentToolStatusLabel(tools[3]!, disabled), "已禁用");
        assert.equal(agentToolRiskLabel("media"), "媒体生成");
        assert.deepEqual(countAgentToolStates(tools, disabled), { total: 6, enabled: 5, disabled: 1, conditional: 3 });
    });

    test("finite status and keyword filters plus grouped domains", () => {
        assert.deepEqual(filterAgentTools(tools, "", "conditional", []).map((item) => item.name), ["read_skill_file", "analyze_video", "memory_update", "memory_search"]);
        assert.deepEqual(filterAgentTools(tools, "图片", "all", []).map((item) => item.name), ["generate_image"]);
        assert.deepEqual(filterAgentTools(tools, "视频分析", "all", []).map((item) => item.name), ["analyze_video"]);
        assert.deepEqual(filterAgentTools(tools, "长期记忆", "all", []).map((item) => item.name), ["memory_update", "memory_search"]);
        const groups = groupAgentTools(tools);
        assert.deepEqual(groups.map((group) => group.meta.key), ["read", "vision", "media"]);
        assert.deepEqual(groups[0]!.tools.map((item) => item.name), ["get_node", "read_skill_file", "memory_update", "memory_search"]);
    });

    test("batch actions only mutate selected tool names and normalize lists", () => {
        const next = batchSetToolsDisabled(["get_node"], ["generate_image", "read_skill_file"], true);
        assert.deepEqual(next, ["generate_image", "get_node", "read_skill_file"]);
        assert.deepEqual(batchSetToolsDisabled(next, ["get_node"], false), ["generate_image", "read_skill_file"]);
        assert.deepEqual(normalizeDisabledTools([" b ", "a", "a"]), ["a", "b"]);
        assert.equal(sameDisabledTools(["b", "a"], ["a", "b"]), true);
    });

    test("save response must match expected revision and normalized disabled tools", () => {
        const base = { revision: 3, disabledTools: ["get_node", "generate_image"], tools };
        assert.equal(savedPolicyMatches(base, 2, ["generate_image", "get_node", "generate_image"]), true);
        assert.equal(savedPolicyMatches(base, 2, ["generate_image"]), false);
        assert.equal(savedPolicyMatches({ ...base, revision: 4 }, 2, base.disabledTools), false);
    });
});
