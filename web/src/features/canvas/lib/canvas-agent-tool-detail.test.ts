import { expect, test } from "vitest";
import {
    canvasAgentToolResultLines,
    projectCanvasAgentToolReceipt,
    projectCanvasAgentToolRequest,
    safeCanvasAgentText,
} from "./canvas-agent-tool-detail";
import type { CanvasAgentToolEvent } from "@/shared/types/canvas";

const event = (overrides: Partial<CanvasAgentToolEvent>): CanvasAgentToolEvent => ({
    id: "call-secret", name: "get_node", status: "completed", ...overrides,
});

test("安全文本隐藏凭据、Base64、链接账号与长密钥并按字符截断", () => {
    const cleaned = safeCanvasAgentText("海边 token=secret-token Bearer abc.def data:image/png;base64,QUJDREVGR0g= https://user:pass@example.com/a sk-1234567890abcdefghij", 100);
    expect(cleaned).toContain("海边");
    expect(cleaned).not.toMatch(/secret-token|abc\.def|QUJDREVGR0g|user:pass|sk-1234567890|token=/);
    expect(cleaned).toContain("https://[已隐藏]@example.com/a");
    expect(safeCanvasAgentText({ raw: "secret" })).toBe("");
    expect(safeCanvasAgentText('{"secret":"abc123456","note":"ok"}')).not.toContain("abc123456");
    expect(safeCanvasAgentText("https://example.com/a?token=abc123456&x=1")).not.toContain("abc123456");
    expect(Array.from(safeCanvasAgentText("很长的描述".repeat(20), 12))).toHaveLength(12);
    expect(safeCanvasAgentText("很长的描述".repeat(20), 12).endsWith("…")).toBe(true);
});

test("画布摘要回执只投影节点数量、类型和标题，不保存内部 ID 与上游原文", () => {
    const receipt = projectCanvasAgentToolReceipt("get_canvas_summary", {
        ok: true,
        message: "读取完成 token=secret-token",
        project: { id: "proj-secret", title: "夏日短片" },
        nodes: [
            { id: "node-secret-1", type: "image", title: "不应展示的原始节点标题" },
            { id: "node-secret-2", type: "text", title: "第一幕" },
        ],
        connections: [{ id: "conn-secret" }],
        selectedNodeIds: ["node-secret-1"],
    });
    const text = receipt?.facts.join("\n") || "";
    expect(text).toContain("画布「夏日短片」：2 个节点、1 条连线、选中 1 个节点");
    expect(text).toContain("节点类型：图片 1、文本 1");
    expect(text).not.toMatch(/proj-secret|node-secret|conn-secret|secret-token|原始节点标题/);
});

test("不同查询与写入工具都能得到可读真实回执，同时过滤 ID 和自由内容", () => {
    const node = projectCanvasAgentToolReceipt("get_node", { ok: true, node: { id: "node-secret", type: "video", title: "开场镜头", status: "success" } });
    expect(node?.facts.join("\n")).toContain("节点：视频「开场镜头」 · 状态：已完成");
    expect(node?.facts.join("\n")).not.toContain("node-secret");

    const query = projectCanvasAgentToolReceipt("query_canvas_nodes", {
        ok: true, total: 12, page: 2, pageSize: 20,
        items: [{ id: "node-secret", type: "image", title: "海报", groupId: "group-secret" }, { id: "node-2", type: "text", title: "文案" }],
    });
    expect(query?.facts.join("\n")).toContain("匹配 12 个节点，本页 2 个（第 2 页，每页 20 个）");
    expect(query?.facts.join("\n")).not.toMatch(/node-secret|group-secret/);

    const models = projectCanvasAgentToolReceipt("list_models", {
        ok: true, mode: "video", models: [{ label: "快映 1.0", channelId: "ch-secret", model: "internal-model-key" }, { label: "电影镜头", channelId: "ch-2" }],
    });
    expect(models?.facts.join("\n")).toBe("返回 2 个视频模型：快映 1.0、电影镜头");
    expect(models?.facts.join("\n")).not.toMatch(/ch-secret|internal-model-key/);

    const preflight = projectCanvasAgentToolReceipt("preflight_media", {
        ok: true, mode: "image", model: "image-model", channelId: "ch-secret", selection: { logicalModelId: "logical-secret" },
        normalized: { size: "16:9", count: 2, quality: "high" }, candidates: [{ selection: { channelId: "ch-secret" } }, { selection: { channelId: "ch-2" } }],
    });
    expect(preflight?.facts.join("\n")).toContain("预检通过 · 图片 · 模型 image-model · 16:9 · 2 个 · high");
    expect(preflight?.facts.join("\n")).not.toMatch(/ch-secret|logical-secret/);

    const config = projectCanvasAgentToolReceipt("get_generation_config", {
        ok: true, models: { text: "text-model", image: "image-model", video: "video-model", audio: "" },
        imageSize: "1024:1024", videoSize: "16:9", videoSeconds: 10, audioVoice: "清朗", audioFormat: "mp3",
        budgets: { maxCredits: 100, maxSteps: 6, maxGenerationTasks: 2, maxVideoSeconds: 20 }, issues: { audio: "未配置" },
    });
    expect(config?.facts.join("\n")).toContain("当前模型：文本 text-model、图片 image-model、视频 video-model");
    expect(config?.facts.join("\n")).toContain("默认规格：图片 1024:1024、视频 16:9、视频 10 秒、音色 清朗、音频格式 mp3");
    expect(config?.facts.join("\n")).toContain("本轮预算：积分 100、最多步数 6、最多任务 2、视频最多秒数 20");
    expect(config?.facts.join("\n")).toContain("待配置模型：音频");

    const memory = projectCanvasAgentToolReceipt("memory_search", { ok: true, memories: [{ content: "secret-memory" }], work: [{ summary: "secret-work", runId: "run-secret" }] });
    expect(memory?.facts.join("\n")).toBe("命中 2 条相关记忆或历史摘要");
    expect(memory?.facts.join("\n")).not.toMatch(/secret-memory|secret-work|run-secret/);

    const profile = projectCanvasAgentToolReceipt("agent_profile_read", { ok: true, layers: { user: "secret-profile" }, text: "secret-profile-text" });
    expect(profile?.facts.join("\n")).toContain("已读取长期偏好（1 项）");
    expect(profile?.facts.join("\n")).not.toMatch(/secret-profile/);

    const skillSearch = projectCanvasAgentToolReceipt("skill_search", {
        ok: true,
        total: 2,
        skills: [
            { skillId: "skill-1", name: "电影分镜", recommendedPath: "SKILL.md" },
            { skillId: "skill-2", name: "电商主图", recommendedPath: "cards/hero.md" },
        ],
    });
    expect(skillSearch?.facts.join("\n")).toBe("命中 2 项技能：电影分镜、电商主图");
    expect(skillSearch?.facts.join("\n")).not.toContain("skill-1");

    const skill = projectCanvasAgentToolReceipt("read_skill_file", { ok: true, path: "secret-dir/references/guide.md", content: "secret-instruction-content" });
    expect(skill?.facts.join("\n")).toBe("已读取文件：guide.md");
    expect(skill?.facts.join("\n")).not.toMatch(/secret-dir|secret-instruction/);

    const state = projectCanvasAgentToolReceipt("set_agent_state", { ok: true, state: { phase: "storyboard", brief: "secret-brief" } });
    expect(state?.facts.join("\n")).toBe("创作阶段已保存：分镜");

    const written = projectCanvasAgentToolReceipt("create_text_node", { ok: true, nodeId: "node-secret", node: { type: "text", title: "新标题", status: "idle" }, mutationId: "mutation-secret" });
    expect(written?.facts.join("\n")).toContain("节点：文本「新标题」 · 状态：空闲");
    expect(written?.facts.join("\n")).not.toMatch(/node-secret|mutation-secret/);
    const removed = projectCanvasAgentToolReceipt("delete_node", { ok: true, deletedNodeIds: ["node-secret"] });
    expect(removed?.facts.join("\n")).toBe("已删除 1 个节点");
    expect(removed?.facts.join("\n")).not.toContain("node-secret");
    const batch = projectCanvasAgentToolReceipt("apply_canvas_batch", { ok: true, results: [{ nodeId: "node-a" }, { nodeId: "node-b" }] });
    expect(batch?.facts.join("\n")).toBe("已执行 2 项画布修改");
    expect(batch?.facts.join("\n")).not.toMatch(/node-a|node-b/);
    expect(projectCanvasAgentToolReceipt("create_connection", { ok: true, connectionId: "conn-secret" })?.facts.join("\n")).toBe("已创建 1 条连线");
    expect(projectCanvasAgentToolReceipt("create_connection", { ok: true, connectionId: "conn-secret", alreadyExists: true })?.facts.join("\n")).toBe("连线已存在，未重复创建");
    expect(projectCanvasAgentToolReceipt("delete_connection", { ok: true, deletedConnectionId: "conn-secret" })?.facts.join("\n")).toBe("已删除 1 条连线");
    expect(projectCanvasAgentToolReceipt("arrange_nodes", { ok: true, arrangedNodeIds: ["node-secret", "node-2"] })?.facts.join("\n")).toBe("已整理 2 个节点");
    expect(projectCanvasAgentToolReceipt("arrange_nodes", { ok: true, arrangedNodeIds: [] })?.facts.join("\n")).toBe("节点布局无需调整");
});

test("媒体与提交回执严格区分草稿、待核对、生成中与失败", () => {
    const draft = projectCanvasAgentToolReceipt("generate_image", {
        ok: true, submitted: false, type: "image", status: "idle", message: "媒体节点已创建并完成参数配置，尚未提交生成",
    }, "draft_created", { draft: { submitted: false } });
    expect(draft?.facts.join("\n")).toContain("尚未提交生成");
    expect(draft?.facts.join("\n")).toContain("草稿尚未提交生成任务");
    expect(draft?.facts.join("\n")).not.toMatch(/生成完成|生成成功/);

    const uncertain = projectCanvasAgentToolReceipt("generate_video", { ok: true, type: "video", status: "unknown" }, "submitted", {
        submission: { submitted: false, known: false }, generation: { status: "unknown" }, billing: { state: "pending_review" },
    });
    expect(uncertain?.facts.join("\n")).toContain("任务提交结果待核对");
    expect(uncertain?.facts.join("\n")).toContain("生成状态：待核对");
    expect(uncertain?.facts.join("\n")).toContain("账单：结算待核对");
    expect(uncertain?.facts.join("\n")).not.toMatch(/生成完成|已结算/);

    const answered = projectCanvasAgentToolReceipt("present_choices", { ok: true, rejected: false, answers: { secret_field: "secret-answer" } }, "answered");
    expect(answered?.facts.join("\n")).toBe("已收到 1 项表单回答");
    expect(answered?.facts.join("\n")).not.toMatch(/secret_field|secret-answer/);
    const rejected = projectCanvasAgentToolReceipt("present_choices", { ok: true, rejected: true }, "answered");
    expect(rejected?.facts.join("\n")).toBe("已拒绝回答，未继续");
});

test("请求投影展示可读字段，隐藏凭据、Base64、未知字段和内部标识", () => {
    const projection = projectCanvasAgentToolRequest(event({
        name: "generate_image",
        status: "running",
        nodeId: "node-secret",
        arguments: {
            prompt: "海边日落 token=secret-token data:image/png;base64,QUJDREVGR0g=",
            title: "海报",
            size: "16:9",
            count: 2,
            sourceNodeIds: ["node-secret"],
            nodeId: "node-secret",
            channelId: "ch-secret",
            token: "secret-token",
            payload: { raw: "secret-body" },
        },
    }));
    const details = projection.details.map((item) => `${item.label}：${item.value}`).join("\n");
    expect(details).toContain("标题：海报");
    expect(details).toContain("提示词：海边日落");
    expect(details).toContain("尺寸：16:9");
    expect(details).toContain("数量：2 个");
    expect(details).toContain("来源节点：1 个");
    expect(details).toContain("目标：指定节点");
    expect(details).not.toMatch(/secret-token|QUJDREVGR0g|data:image|node-secret|ch-secret|secret-body|payload|token/);
    expect(projection.hidden).toBe(3);
    expect(projection.query).toContain("16:9");
    expect(projection.query).toContain("2 个");
    expect(projection.query).not.toMatch(/secret-token|node-secret/);

    const batch = projectCanvasAgentToolRequest(event({
        name: "apply_canvas_batch",
        arguments: {
            actions: [
                { tool: "create_text_node", arguments: { title: "secret-title", content: "secret-content" } },
                { tool: "update_node", arguments: { nodeId: "node-secret" } },
                { tool: "unknown_secret_tool", arguments: { prompt: "secret" } },
            ],
        },
    }));
    expect(batch.details.map((item) => item.value).join("\n")).toContain("3 项（文本节点 1、更新节点 1）");
    expect(batch.details.map((item) => item.value).join("\n")).not.toMatch(/secret/);

    const analyze = projectCanvasAgentToolRequest(event({ name: "analyze_video", arguments: { question: "画面讲了什么", detailed: true, startMs: 1000, endMs: 4000, filePath: "secret" } }));
    expect(analyze.details.map((item) => `${item.label}：${item.value}`).join("\n")).toContain("分析片段：1–4 秒");
    expect(analyze.details.map((item) => item.value).join("\n")).toContain("画面讲了什么");
    expect(analyze.hidden).toBe(1);
    expect(projectCanvasAgentToolRequest(event({ name: "get_canvas_summary", arguments: {} }))).toEqual({ details: [], query: "", hidden: 0 });
});

test("展开结果聚合真实回执、交付状态与失败说明，不洩漏内部标识", () => {
    const summaryEvent = event({
        name: "get_canvas_summary", nodeId: "node-secret",
        receipt: { facts: ["画布「测试画布」：2 个节点、1 条连线", "节点类型：文本 1、图片 1"] },
    });
    const summaryLines = canvasAgentToolResultLines(summaryEvent, { statusLabel: "已完成", summary: "" });
    expect(summaryLines).toEqual(["画布「测试画布」：2 个节点、1 条连线", "节点类型：文本 1、图片 1"]);

    const failed = canvasAgentToolResultLines(event({
        name: "get_node", status: "failed", nodeId: "node-secret", nodeIds: ["node-2"],
        summary: "找不到节点 node-secret token=secret-token", issue: "节点 node-secret 不存在", errorClass: "state_conflict", errorClassLabel: "状态冲突",
        requiredAction: "reread_canvas", guidance: "请重新读取画布", retryable: false,
    }), { statusLabel: "执行失败", summary: "找不到节点 node-secret token=secret-token", hint: "重新读取画布后再决定" });
    expect(failed.join("\n")).toContain("错误分类：状态冲突");
    expect(failed.join("\n")).toContain("建议：请重新读取画布");
    expect(failed.join("\n")).not.toMatch(/node-secret|secret-token/);

    const pending = canvasAgentToolResultLines(event({ name: "generate_image", status: "pending", pendingCode: "waiting_approval" }), {
        statusLabel: "等待审批", summary: "等待用户在画布中确认本次操作", hint: "审批等待不是失败；处理后由服务端携带真实回执继续，不会重复执行",
    });
    expect(pending.join("\n")).toContain("等待用户在画布中确认");
    expect(pending.join("\n")).not.toMatch(/已完成|执行失败|生成完成/);

    const rejected = canvasAgentToolResultLines(event({ name: "generate_image", status: "deferred", deferredCode: "approval_rejected" }), {
        statusLabel: "已拒绝，未执行", summary: "用户拒绝了本次操作，没有产生副作用",
    });
    expect(rejected.join("\n")).toContain("用户拒绝了本次操作");
    expect(rejected.join("\n")).not.toMatch(/执行失败|生成完成/);

    const submitted = canvasAgentToolResultLines(event({
        name: "generate_video", status: "completed", outcome: "submitted", nodeId: "node-secret", taskId: "task-secret",
        delivery: { submission: { submitted: true, taskId: "task-secret" }, generation: { status: "running", taskId: "task-secret" }, billing: { state: "reserved" } },
    }), { statusLabel: "已提交，生成中", summary: "真实生成任务已提交，进度以原任务状态为准", hint: "仅表示任务提交成功；生成、物化、回写与结算以各自真实状态为准" });
    expect(submitted.join("\n")).toContain("生成状态：生成中");
    expect(submitted.join("\n")).toContain("账单：已预占");
    expect(submitted.join("\n")).not.toMatch(/生成完成|已结算|task-secret|node-secret/);
});

test("视频分析回执展示部分结果、观察区间、未覆盖区间与停止原因", () => {
    const partial = projectCanvasAgentToolReceipt("analyze_video", {
        ok: true, partial: true, stoppedReason: "budget_exhausted", text: "前段观察",
        observedRanges: [{ startMs: 0, endMs: 4000 }],
        uncoveredRanges: [{ startMs: 4000, endMs: 12000 }],
        modelCalls: 1, analysisId: "video-session-secret", taskId: "task-secret",
        observations: [{ text: "前段观察", startMs: 0, endMs: 4000 }],
    });
    const text = partial?.facts.join("\n") || "";
    expect(text).toContain("分析结果：前段观察");
    expect(text).toContain("部分结果：积分预算已用尽");
    expect(text).toContain("实际观察区间：0–4 秒");
    expect(text).toContain("未覆盖区间：4–12 秒");
    expect(text).toContain("模型调用 1 批");
    expect(text).not.toMatch(/video-session-secret|task-secret|base64/);

    const unsupported = projectCanvasAgentToolReceipt("analyze_video", {
        ok: false, partial: false, stoppedReason: "vision_not_supported", message: "当前文本模型不支持图片输入",
    });
    expect(unsupported?.facts.join("\n")).toContain("停止原因：当前模型不支持图片输入");
});
