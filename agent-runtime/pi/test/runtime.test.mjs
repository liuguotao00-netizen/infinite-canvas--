import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import fs from "node:fs";
import http from "node:http";
import { createHash } from "node:crypto";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const runtimeScript = path.resolve(scriptDir, "..", "agent-runtime.mjs");

function runRuntime(request) {
    const cwd = fs.mkdtempSync(path.join(os.tmpdir(), "pi-runtime-test-"));
    const home = path.join(cwd, "home");
    fs.mkdirSync(home, { recursive: true });
    return new Promise((resolve, reject) => {
        const child = spawn(process.execPath, ["--max-old-space-size=128", runtimeScript], {
            cwd,
            env: { PATH: process.env.PATH || "/usr/local/bin:/usr/bin:/bin", HOME: home, TMPDIR: cwd, PI_OFFLINE: "1", PI_AGENT_DIR: path.join(cwd, ".pi-agent") },
            stdio: ["pipe", "pipe", "pipe"],
        });
        let stdout = "";
        let stderr = "";
        child.stdout.on("data", (chunk) => { stdout += chunk.toString("utf8"); });
        child.stderr.on("data", (chunk) => { stderr += chunk.toString("utf8"); });
        child.on("error", reject);
        child.on("close", (code) => {
            const lines = stdout.split("\n").map((line) => line.trim()).filter(Boolean).map((line) => JSON.parse(line));
            resolve({ code, lines, stderr });
        });
        child.stdin.write(JSON.stringify(request) + "\n");
        child.stdin.end();
    });
}

test("候选尾部不进入 Pi 事件和会话快照，也不增加模型步", async () => {
    const events = [];
    let count = 0;
    const server = http.createServer(async (req, res) => {
        const chunks = [];
        for await (const chunk of req) chunks.push(chunk);
        events.push(Buffer.concat(chunks).toString());
        res.setHeader("Content-Type", "application/json");
        if (req.url === "/model") {
            count++;
            res.end(JSON.stringify({ text: '只留正文␞[{"text":"请比较两组镜头"}]', reasoning: "思考␞残片", toolCalls: [] }));
        } else res.end(JSON.stringify({ ok: true }));
    });
    await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
    try {
        const result = await runRuntime({ protocolVersion: 1, runId: "clean", bridgeUrl: `http://127.0.0.1:${server.address().port}`, bearerToken: "t",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false }, thinkingLevel: "off", systemPrompt: "test", prompt: "hello", tools: [] });
        assert.equal(result.code, 0, JSON.stringify(result.lines));
        const wire = JSON.stringify([events, result.lines]);
        assert.match(wire, /只留正文/);
        assert.doesNotMatch(wire, /␞|请比较两组镜头|残片/);
        assert.equal(count, 1);
    } finally { await new Promise(resolve => server.close(resolve)); }
});

test("protocol version mismatch reports runtime_error", async () => {
    const result = await runRuntime({ protocolVersion: 99, runId: "r1", bridgeUrl: "http://127.0.0.1:1", bearerToken: "t" });
    const errorLine = result.lines.find((line) => line.type === "runtime_error");
    assert.ok(errorLine);
    assert.equal(errorLine.code, "protocol_version_mismatch");
});

test("bridge unauthorized is surfaced as model error", async () => {
    const server = http.createServer((_req, res) => {
        res.statusCode = 401;
        res.setHeader("Content-Type", "application/json");
        res.end(JSON.stringify({ code: "unauthorized", message: "bad token" }));
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const address = server.address();
        const result = await runRuntime({
            protocolVersion: 1,
            runId: "run-unauth",
            bridgeUrl: `http://127.0.0.1:${address.port}`,
            bearerToken: "wrong-token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off",
            systemPrompt: "test",
            prompt: "hello",
            tools: [],
        });
        const errorLine = result.lines.find((line) => line.type === "runtime_error");
        assert.ok(errorLine, `missing runtime_error in ${JSON.stringify(result.lines)} stderr=${result.stderr}`);
        assert.match(String(errorLine.code), /bridge_http_401|model_error|runtime_error/);
    } finally {
        await new Promise((resolve) => server.close(resolve));
    }
});

test("invalid sessionJsonl rejects restoration before model invocation", async () => {
    let calls = 0;
    const server = http.createServer((req, res) => {
        res.setHeader("Content-Type", "application/json");
        if (req.url === "/model") {
            calls++;
            res.end(JSON.stringify({ text: "ok", reasoning: "", toolCalls: [] }));
            return;
        }
        res.end(JSON.stringify({ ok: true }));
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const address = server.address();
        const result = await runRuntime({
            protocolVersion: 1,
            runId: "run-restore-fallback",
            bridgeUrl: `http://127.0.0.1:${address.port}`,
            bearerToken: "token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off",
            systemPrompt: "test",
            prompt: "hello",
            sessionJsonl: "{not-jsonl",
            tools: [],
        });
        assert.notEqual(result.code, 0);
        assert.equal(calls, 0);
        assert.ok(result.lines.some(line => line.type === "runtime_error" && JSON.stringify(line).includes("拒绝恢复")), JSON.stringify(result.lines));
        assert.equal(result.lines.some(line => line.type === "settled"), false);
    } finally {
        await new Promise((resolve) => server.close(resolve));
    }
});

test("resume delivers real waiting result without rerunning original prompt", async () => {
    let phase = "initial";
    let firstSnapshot = "";
    const modelRequests = [];
    const server = http.createServer((req, res) => {
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => {
            const payload = chunks.length ? JSON.parse(Buffer.concat(chunks).toString("utf8")) : {};
            res.setHeader("Content-Type", "application/json");
            if (req.url === "/model") {
                modelRequests.push(payload);
                if (phase === "initial") {
                    res.end(JSON.stringify({ text: "已收到原始提示", reasoning: "", toolCalls: [] }));
                } else {
                    res.end(JSON.stringify({ text: "已收到表单结果并继续", reasoning: "", toolCalls: [] }));
                }
                return;
            }
            res.end(JSON.stringify({ ok: true }));
        });
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const address = server.address();
        const base = {
            protocolVersion: 1,
            runId: "run-wait-resume",
            bridgeUrl: `http://127.0.0.1:${address.port}`,
            bearerToken: "token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off",
            systemPrompt: "测试",
            tools: [],
        };
        const first = await runRuntime({ ...base, prompt: "原始提示只应执行一次" });
        assert.equal(first.lines.some((line) => line.type === "settled"), true);
        firstSnapshot = first.lines.find((line) => line.type === "session_snapshot")?.sessionJsonl || "";
        assert.ok(firstSnapshot.includes("原始提示只应执行一次"));
        assert.equal(modelRequests.length, 1);

        phase = "resume";
        const stageKey = "wait-1:form-1:1";
        const second = await runRuntime({
            ...base,
            runId: "run-wait-resume-2",
            prompt: "",
            sessionJsonl: firstSnapshot,
            resume: {
                callId: "call-form",
                customType: "waiting_call_result",
                content: `【等待调用已恢复】用户表单选择：蓝色（阶段标识 ${stageKey}）`,
                details: { callId: "call-form", stageKey },
            },
        });
        assert.equal(second.lines.some((line) => line.type === "settled"), true, JSON.stringify(second.lines));
        assert.equal(modelRequests.length, 2, "恢复应只触发一次新的模型步");
        const resumed = modelRequests[1];
        const serialized = JSON.stringify(resumed.messages || []);
        assert.ok(serialized.includes("蓝色"), "恢复必须携带真实答案");
        assert.ok(serialized.includes(stageKey), "恢复消息必须携带稳定阶段标识");
        assert.equal((serialized.match(/原始提示只应执行一次/g) || []).length, 1, "不得重跑或复制原始用户提示");
        assert.equal(serialized.includes('"role":"user","content":"原始提示只应执行一次"'), false, "用户原始提示不应作为新消息再次注入");
        const snapshots = second.lines.filter((line) => line.type === "session_snapshot").map((line) => line.sessionJsonl || "");
        const secondSnapshot = snapshots[snapshots.length - 1] || "";
        assert.ok(secondSnapshot.includes(stageKey), "恢复后的会话快照必须包含阶段标识");

        // 缺少阶段标识的恢复请求必须显式拒绝，不注入且不调用模型。
        const before = modelRequests.length;
        const rejected = await runRuntime({
            ...base,
            runId: "run-wait-resume-missing-stage",
            prompt: "",
            sessionJsonl: secondSnapshot,
            resume: {
                callId: "call-form",
                customType: "waiting_call_result",
                content: "【等待调用已恢复】缺少阶段标识",
                details: { callId: "call-form" },
            },
        });
        const rejectedLine = rejected.lines.find((line) => line.type === "runtime_error");
        assert.ok(rejectedLine && rejectedLine.code === "resume_payload_invalid", JSON.stringify(rejected.lines));
        assert.equal(modelRequests.length, before, "拒绝恢复不应调用模型");
    } finally {
        await new Promise((resolve) => server.close(resolve));
    }
});

test("local schema validation failure reports tool_validation_failed and dedupes identical retry", async () => {
    let modelStep = 0;
    const validationRequests = [];
    const toolRequests = [];
    const server = http.createServer((req, res) => {
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => {
            const payload = chunks.length ? JSON.parse(Buffer.concat(chunks).toString("utf8")) : {};
            res.setHeader("Content-Type", "application/json");
            if (req.url === "/model") {
                modelStep++;
                if (modelStep <= 2) {
                    res.end(JSON.stringify({
                        text: "",
                        reasoning: "",
                        toolCalls: [{ id: "dup-call", name: "get_node", arguments: {} }],
                    }));
                    return;
                }
                res.end(JSON.stringify({ text: "已根据校验错误修正", reasoning: "", toolCalls: [] }));
                return;
            }
            if (req.url === "/tool-validation") {
                validationRequests.push(payload);
                const details = {
                    ok: false, code: "tool_validation_failed", errorClass: "invalid_arguments", errorClassLabel: "参数错误",
                    retryable: false, requiredAction: "fix_arguments", field: "nodeId", issue: "missing_required",
                    expected: "必填字段", guidance: "请补充 nodeId 后重试", message: "nodeId：缺少必填参数",
                };
                res.end(JSON.stringify({
                    content: [{ type: "text", text: JSON.stringify(details) }],
                    details,
                    isError: true,
                    terminate: false,
                }));
                return;
            }
            if (req.url === "/tool") {
                toolRequests.push(payload);
                res.end(JSON.stringify({ content: [{ type: "text", text: "{}" }], details: { ok: true }, isError: false }));
                return;
            }
            res.end(JSON.stringify({ ok: true }));
        });
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const address = server.address();
        const result = await runRuntime({
            protocolVersion: 1,
            runId: "run-validation-dedupe",
            bridgeUrl: `http://127.0.0.1:${address.port}`,
            bearerToken: "token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off",
            systemPrompt: "test",
            prompt: "读取节点",
            tools: [{
                name: "get_node",
                description: "读取节点",
                parameters: {
                    type: "object",
                    properties: { nodeId: { type: "string" } },
                    required: ["nodeId"],
                    additionalProperties: false,
                },
            }],
        });
        assert.equal(result.lines.some((line) => line.type === "settled"), true, JSON.stringify(result.lines));
        assert.equal(validationRequests.length, 1, "同一 callId 相同参数只应回报一次校验失败");
        assert.equal(toolRequests.length, 0, "校验失败不得进入 /tool 执行");
        const report = validationRequests[0];
        assert.equal(report.code, "tool_validation_failed");
        assert.equal(report.callId, "dup-call");
        assert.equal(report.name, "get_node");
        assert.equal(report.issues[0].field, "nodeId");
        assert.equal(report.issues[0].issue, "missing_required");
    } finally {
        await new Promise((resolve) => server.close(resolve));
    }
});

test("session context usage reports dual-scope schema and dedupes finish", async () => {
    const events = [];
    const server = http.createServer((req, res) => {
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => {
            const payload = chunks.length ? JSON.parse(Buffer.concat(chunks).toString("utf8")) : {};
            res.setHeader("Content-Type", "application/json");
            if (req.url === "/model") {
                res.end(JSON.stringify({
                    text: "用量测试完成",
                    reasoning: "",
                    toolCalls: [],
                    usage: { prompt_tokens: 120, completion_tokens: 30, total_tokens: 150 },
                }));
                return;
            }
            if (req.url === "/event") {
                events.push(payload.event);
                res.end(JSON.stringify({ ok: true }));
                return;
            }
            res.end(JSON.stringify({ ok: true }));
        });
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const address = server.address();
        const result = await runRuntime({
            protocolVersion: 1,
            runId: "run-context-usage",
            bridgeUrl: `http://127.0.0.1:${address.port}`,
            bearerToken: "token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false, contextWindow: 128000 },
            thinkingLevel: "off",
            systemPrompt: "test",
            prompt: "统计当前会话",
            tools: [],
        });
        assert.equal(result.lines.some((line) => line.type === "settled"), true, JSON.stringify(result.lines));
        const usageEvents = events.filter((event) => event && event.type === "context_usage");
        assert.ok(usageEvents.length >= 1, `missing context_usage event: ${JSON.stringify(events)}`);
        for (const event of usageEvents) {
            assert.equal(event.schemaVersion, 1);
            assert.equal(event.scope, "session");
            assert.equal(event.source, "pi_estimate");
            assert.ok(["available", "invalidated"].includes(event.state));
            assert.equal("step" in event, false);
            assert.equal("attempt" in event, false);
            assert.equal("breakdown" in event, false);
            assert.equal("inputBudget" in event, false);
            if (event.state === "available") {
                assert.ok(Number.isSafeInteger(event.tokens) && event.tokens >= 0);
                if ("contextWindow" in event) assert.ok(Number.isSafeInteger(event.contextWindow) && event.contextWindow > 0);
            }
        }
        const keys = usageEvents.filter((event) => event.state === "available").map((event) => JSON.stringify(event));
        assert.equal(new Set(keys).size, keys.length, "agent_settled 与 finish 不得重复上报相同会话估算");
    } finally {
        await new Promise((resolve) => server.close(resolve));
    }
});

test("missing model usage does not emit fabricated zero available session estimate", async () => {
    const events = [];
    const server = http.createServer((req, res) => {
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => {
            res.setHeader("Content-Type", "application/json");
            if (req.url === "/model") {
                res.end(JSON.stringify({ text: "无用量", reasoning: "", toolCalls: [] }));
                return;
            }
            if (req.url === "/event") {
                events.push(JSON.parse(Buffer.concat(chunks).toString("utf8")).event);
                res.end(JSON.stringify({ ok: true }));
                return;
            }
            res.end(JSON.stringify({ ok: true }));
        });
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const address = server.address();
        const result = await runRuntime({
            protocolVersion: 1,
            runId: "run-context-usage-missing",
            bridgeUrl: `http://127.0.0.1:${address.port}`,
            bearerToken: "token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false, contextWindow: 128000 },
            thinkingLevel: "off",
            systemPrompt: "test",
            prompt: "缺失用量",
            tools: [],
        });
        assert.equal(result.lines.some((line) => line.type === "settled"), true, JSON.stringify(result.lines));
        for (const event of events.filter((item) => item && item.type === "context_usage" && item.state === "available")) {
            assert.ok(Number.isSafeInteger(event.tokens) && event.tokens >= 0);
            assert.equal(event.source, "pi_estimate");
        }
    } finally {
        await new Promise((resolve) => server.close(resolve));
    }
});


test("非法 maxSteps 与 timeoutMs 明确拒绝而不是退化为无限制", async () => {
    const base = {
        protocolVersion: 1, runId: "invalid-limits", bridgeUrl: "http://127.0.0.1:1", bearerToken: "t",
        model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
        thinkingLevel: "off", systemPrompt: "test", prompt: "hello", tools: [],
    };
    for (const override of [{ maxSteps: -2 }, { maxSteps: 1.5 }, { timeoutMs: 0 }, { timeoutMs: -5 }]) {
        const result = await runRuntime({ ...base, ...override });
        const errorLine = result.lines.find((line) => line.type === "runtime_error");
        assert.ok(errorLine, JSON.stringify(result.lines));
        assert.equal(errorLine.code, "invalid_request");
    }
});

test("maxSteps=0 表示不限制步数（受 9999 步安全上限保护）而非 50 步截断或拒绝", async () => {
    let modelCalls = 0;
    const server = http.createServer(async (req, res) => {
        for await (const chunk of req) { /* drain */ }
        res.setHeader("Content-Type", "application/json");
        if (req.url === "/model") {
            modelCalls++;
            if (modelCalls <= 51) {
                res.end(JSON.stringify({
                    text: "", reasoning: "",
                    toolCalls: [{ id: `call-zero-${modelCalls}`, name: "get_canvas_summary", arguments: {} }],
                }));
                return;
            }
            res.end(JSON.stringify({ text: "完成", reasoning: "", toolCalls: [] }));
            return;
        }
        if (req.url === "/tool") {
            res.end(JSON.stringify({ content: [{ type: "text", text: "{\"ok\":true}" }], details: { ok: true }, isError: false, terminate: false }));
            return;
        }
        res.end(JSON.stringify({ ok: true }));
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const result = await runRuntime({
            protocolVersion: 1, runId: "run-zero-max-steps", bridgeUrl: `http://127.0.0.1:${server.address().port}`,
            bearerToken: "token", model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off", systemPrompt: "test", prompt: "hello", maxSteps: 0,
            tools: [{ name: "get_canvas_summary", description: "summary", parameters: { type: "object", properties: {}, additionalProperties: false } }],
        });
        const runtimeError = result.lines.find((line) => line.type === "runtime_error");
        assert.equal(runtimeError, undefined, JSON.stringify(result.lines));
        assert.equal(result.lines.some((line) => line.type === "settled"), true, JSON.stringify(result.lines));
        assert.equal(modelCalls, 52);
    } finally {
        server.closeAllConnections?.();
        await new Promise((resolve) => server.close(resolve));
    }
});

test("maxSteps 在 Pi 层阻止超出步数的模型调用且不请求 Bridge", async () => {
    let modelCalls = 0;
    const server = http.createServer(async (req, res) => {
        const chunks = [];
        for await (const chunk of req) chunks.push(chunk);
        res.setHeader("Content-Type", "application/json");
        if (req.url === "/model") {
            modelCalls++;
            res.end(JSON.stringify({
                text: "调用工具", reasoning: "",
                toolCalls: [{ id: "call-1", name: "get_canvas_summary", arguments: {} }],
            }));
            return;
        }
        if (req.url === "/tool") {
            res.end(JSON.stringify({ content: [{ type: "text", text: "{\"ok\":true}" }], details: { ok: true }, isError: false, terminate: false }));
            return;
        }
        res.end(JSON.stringify({ ok: true }));
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const result = await runRuntime({
            protocolVersion: 1, runId: "run-max-steps", bridgeUrl: `http://127.0.0.1:${server.address().port}`,
            bearerToken: "token", model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off", systemPrompt: "test", prompt: "hello", maxSteps: 1,
            tools: [{ name: "get_canvas_summary", description: "summary", parameters: { type: "object", properties: {}, additionalProperties: false } }],
        });
        const errorLine = result.lines.find((line) => line.type === "runtime_error");
        assert.ok(errorLine, JSON.stringify(result.lines));
        assert.equal(errorLine.code, "step_limit_exceeded");
        assert.equal(modelCalls, 1);
    } finally {
        server.closeAllConnections?.();
        await new Promise((resolve) => server.close(resolve));
    }
});

test("timeoutMs 超时上报 run_timeout 并中止会话", async () => {
    const server = http.createServer(async (req, res) => {
        for await (const chunk of req) { /* drain */ }
        res.setHeader("Content-Type", "application/json");
        if (req.url === "/model") {
            setTimeout(() => { try { res.end(JSON.stringify({ text: "迟到回答", reasoning: "", toolCalls: [] })); } catch { /* closed */ } }, 1500);
            return;
        }
        res.end(JSON.stringify({ ok: true }));
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const result = await runRuntime({
            protocolVersion: 1, runId: "run-timeout", bridgeUrl: `http://127.0.0.1:${server.address().port}`,
            bearerToken: "token", model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off", systemPrompt: "test", prompt: "hello", tools: [], timeoutMs: 120,
        });
        const errorLine = result.lines.find((line) => line.type === "runtime_error");
        assert.ok(errorLine, JSON.stringify(result.lines));
        assert.equal(errorLine.code, "run_timeout");
    } finally {
        server.closeAllConnections?.();
        await new Promise((resolve) => server.close(resolve));
    }
});


test("真实 Pi 进程重启：未答坏参数调用回放原回执，合法收费兄弟只执行一次且不重放", async () => {
    const state = {
        modelCalls: 0,
        modelRequests: [],
        validationRequests: [],
        toolRequests: [],
        chargeSideEffects: 0,
        prewrittenBad: {
            ok: false, code: "tool_validation_failed", reason: "invalid_tool_arguments", taskSubmitted: false,
            errorClass: "invalid_arguments", errorClassLabel: "参数错误", retryable: false, requiredAction: "fix_arguments",
            field: "arguments", issue: "invalid_json", callId: "bad-json", message: "arguments 不是合法的 JSON 对象",
        },
        toolResults: new Map(),
        toolRequestsById: new Map(),
        heldResponses: [],
        holdValidation: true,
    };
    const server = http.createServer((req, res) => {
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => {
            const payload = chunks.length ? JSON.parse(Buffer.concat(chunks).toString("utf8")) : {};
            res.setHeader("Content-Type", "application/json");
            if (req.url === "/model") {
                state.modelCalls += 1;
                state.modelRequests.push(payload);
                if (state.modelCalls === 1) {
                    res.end(JSON.stringify({
                        text: "", reasoning: "",
                        toolCalls: [
                            { id: "bad-json", name: "get_node", argumentsError: "invalid_json", argumentsDigest: "digest-from-model" },
                            { id: "charge-once", name: "generate_image", arguments: { nodeId: "n1", prompt: "生成一张图" } },
                        ],
                    }));
                    return;
                }
                res.end(JSON.stringify({ text: "已收到重启前真实回执", reasoning: "", toolCalls: [] }));
                return;
            }
            if (req.url === "/tool-validation") {
                state.validationRequests.push(payload);
                if (state.holdValidation && payload.callId === "bad-json") {
                    // 模拟进程在坏参数校验回执返回前崩溃：会话快照只有未答 toolCall，没有 toolResult。
                    state.heldResponses.push(res);
                    return;
                }
                const receipt = state.prewrittenBad;
                if (payload.callId !== receipt.callId || payload.name !== "get_node"
                    || payload.argumentsError !== "invalid_json" || payload.argumentsDigest !== "digest-from-model"
                    || Object.prototype.hasOwnProperty.call(payload, "arguments")) {
                    const conflict = { ok: false, code: "idempotency_key_conflict", reason: "invalid_tool_arguments", taskSubmitted: false, callId: payload.callId };
                    res.end(JSON.stringify({ content: [{ type: "text", text: JSON.stringify(conflict) }], details: conflict, isError: true }));
                    return;
                }
                res.end(JSON.stringify({ content: [{ type: "text", text: JSON.stringify(receipt) }], details: receipt, isError: true }));
                return;
            }
            if (req.url === "/tool") {
                state.toolRequests.push(payload);
                const existingPayload = state.toolRequestsById.get(payload.callId);
                if (existingPayload && (existingPayload.name !== payload.name || JSON.stringify(existingPayload.arguments) !== JSON.stringify(payload.arguments))) {
                    const conflict = { ok: false, code: "idempotency_key_conflict", taskSubmitted: false, callId: payload.callId };
                    res.end(JSON.stringify({ content: [{ type: "text", text: JSON.stringify(conflict) }], details: conflict, isError: true }));
                    return;
                }
                let stored = state.toolResults.get(payload.callId);
                if (!stored) {
                    state.chargeSideEffects += 1;
                    state.toolRequestsById.set(payload.callId, payload);
                    stored = {
                        ok: true, submitted: true, taskId: "task-charged-once", outcome: "submitted",
                        billing: { status: "reserved", amountMicrocredits: 1000000 },
                        message: "已提交唯一收费任务", callId: payload.callId,
                    };
                    state.toolResults.set(payload.callId, stored);
                }
                res.end(JSON.stringify({ content: [{ type: "text", text: JSON.stringify(stored) }], details: stored, isError: false }));
                return;
            }
            res.end(JSON.stringify({ ok: true }));
        });
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    const baseRequest = {
        protocolVersion: 1, runId: "run-pi-restart", bridgeUrl: `http://127.0.0.1:${server.address().port}`, bearerToken: "token",
        model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false }, thinkingLevel: "off",
        systemPrompt: "测试进程重启", prompt: "读取节点并生成一张图",
        tools: [
            { name: "get_node", description: "读取节点", parameters: { type: "object", properties: { nodeId: { type: "string" } }, required: ["nodeId"], additionalProperties: false } },
            { name: "generate_image", description: "生成图片", parameters: { type: "object", properties: { nodeId: { type: "string" }, prompt: { type: "string" } }, required: ["nodeId", "prompt"], additionalProperties: true } },
        ],
    };
    const children = [];
    try {
        // 进程 1：模型已返回混合批次，坏参数校验请求挂起，等待真实会话快照后强杀进程。
        const cwd1 = fs.mkdtempSync(path.join(os.tmpdir(), "pi-restart-1-"));
        fs.mkdirSync(path.join(cwd1, "home"), { recursive: true });
        const child1 = spawn(process.execPath, ["--max-old-space-size=128", runtimeScript], {
            cwd: cwd1,
            env: { PATH: process.env.PATH || "/usr/local/bin:/usr/bin:/bin", HOME: path.join(cwd1, "home"), TMPDIR: cwd1, PI_OFFLINE: "1", PI_AGENT_DIR: path.join(cwd1, ".pi-agent") },
            stdio: ["pipe", "pipe", "pipe"],
        });
        children.push(child1);
        let stdout1 = "";
        child1.stdout.on("data", (chunk) => { stdout1 += chunk.toString("utf8"); });
        child1.stdin.write(JSON.stringify(baseRequest) + "\n");
        child1.stdin.end();
        let snapshot1 = "";
        const deadline = Date.now() + 10000;
        while (Date.now() < deadline) {
            const lines = stdout1.split("\n").filter(Boolean);
            for (const line of lines) {
                try {
                    const parsed = JSON.parse(line);
                    if (parsed.type === "session_snapshot" && parsed.sessionJsonl?.includes("bad-json") && parsed.sessionJsonl?.includes("charge-once")) {
                        snapshot1 = parsed.sessionJsonl;
                        break;
                    }
                } catch { /* 等待完整行 */ }
            }
            if (snapshot1) break;
            await new Promise((resolve) => setTimeout(resolve, 30));
        }
        assert.ok(snapshot1, `未等到崩溃前会话快照: stdout=${stdout1}`);
        assert.equal(snapshot1.includes('"role":"toolResult"'), false, "崩溃前快照应保留未答工具调用且无结果");
        child1.kill("SIGKILL");
        await new Promise((resolve) => child1.on("close", resolve));
        state.holdValidation = false;
        for (const held of state.heldResponses.splice(0)) held.destroy();
        assert.equal(state.chargeSideEffects, 0);
        assert.equal(state.toolRequests.length, 0);

        // 进程 2：重启只恢复未答工具调用；坏参数回放同回执，合法收费兄弟只执行一次，不重跑原始提示。
        const second = await runRuntime({ ...baseRequest, prompt: "恢复时不得重复注入的原始提示", sessionJsonl: snapshot1 });
        assert.equal(second.lines.some((line) => line.type === "settled"), true, JSON.stringify(second.lines));
        assert.equal(state.validationRequests.length, 2, `两次进程各上报一次校验（服务端同一回执）: ${JSON.stringify(state.validationRequests)}`);
        for (const report of state.validationRequests) {
            assert.equal(report.callId, "bad-json");
            assert.equal(report.argumentsError, "invalid_json");
            assert.equal(report.argumentsDigest, "digest-from-model");
            assert.equal("arguments" in report, false);
        }
        assert.equal(state.toolRequests.length, 1, "合法收费兄弟调用只应进入 /tool 一次");
        assert.equal(state.toolRequests[0]?.callId, "charge-once");
        assert.equal(state.chargeSideEffects, 1, "收费副作用只发生一次");
        assert.equal(state.modelCalls, 2);
        const recoveryModelRequest = state.modelRequests[1];
        const recoverySerialized = JSON.stringify(recoveryModelRequest.messages || []);
        assert.ok(recoverySerialized.includes("invalid_tool_arguments"), "重启后的模型输入必须带原坏参数纠偏回执");
        assert.ok(recoverySerialized.includes("bad-json") && recoverySerialized.includes("charge-once"));
        assert.ok(recoverySerialized.includes("task-charged-once"));
        assert.equal(recoverySerialized.includes("恢复时不得重复注入的原始提示"), false, "恢复不得重新注入原始提示");
        assert.equal((recoverySerialized.match(/读取节点并生成一张图/g) || []).length, 1, "原用户提示只保留一次");
        const snapshot2 = [...second.lines].reverse().find((line) => line.type === "session_snapshot")?.sessionJsonl || "";
        assert.ok(snapshot2.includes("bad-json") && snapshot2.includes("invalid_tool_arguments"));
        assert.ok(snapshot2.includes("task-charged-once"));
        assert.equal((snapshot2.match(/"role":"toolResult"/g) || []).length, 2, "两项工具调用各自只有一条真实结果");

        // 进程 3：已答快照再次重启，工具调用不再重放也不产生第二笔收费副作用。
        const third = await runRuntime({ ...baseRequest, prompt: "继续下一步", sessionJsonl: snapshot2 });
        assert.equal(third.lines.some((line) => line.type === "settled"), true, JSON.stringify(third.lines));
        assert.equal(state.validationRequests.length, 2);
        assert.equal(state.toolRequests.length, 1);
        assert.equal(state.chargeSideEffects, 1);
        assert.equal(state.modelCalls, 3);
        const thirdMessages = state.modelRequests[2].messages || [];
        const thirdSerialized = JSON.stringify(thirdMessages);
        assert.equal((thirdSerialized.match(/invalid_tool_arguments/g) || []).length >= 1, true);
        assert.equal(thirdMessages.filter((message) => message.role === "toolResult" && message.toolCallId === "bad-json").length, 1);
        assert.equal(thirdMessages.filter((message) => message.role === "toolResult" && message.toolCallId === "charge-once").length, 1);
    } finally {
        for (const child of children) {
            if (!child.killed) child.kill("SIGKILL");
        }
        for (const held of state.heldResponses.splice(0)) held.destroy();
        server.closeAllConnections?.();
        await new Promise((resolve) => server.close(resolve));
    }
});

test("原生混合批次中坏参数回执走 /tool-validation 且合法兄弟调用只执行一次", async () => {
    let modelStep = 0;
    const validationRequests = [];
    const toolRequests = [];
    const server = http.createServer((req, res) => {
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => {
            const payload = chunks.length ? JSON.parse(Buffer.concat(chunks).toString("utf8")) : {};
            res.setHeader("Content-Type", "application/json");
            if (req.url === "/model") {
                modelStep++;
                if (modelStep === 1) {
                    res.end(JSON.stringify({
                        text: "", reasoning: "",
                        toolCalls: [
                            { id: "bad-from-model", name: "get_node", argumentsError: "invalid_json", argumentsDigest: "digest-from-model" },
                            { id: "bad-local-parse", name: "get_node", arguments: "{broken" },
                            { id: "valid-sibling", name: "get_canvas_summary", arguments: {} },
                        ],
                    }));
                    return;
                }
                res.end(JSON.stringify({ text: "已按回执修正", reasoning: "", toolCalls: [] }));
                return;
            }
            if (req.url === "/tool-validation") {
                validationRequests.push(payload);
                const details = {
                    ok: false, code: "tool_validation_failed", reason: "invalid_tool_arguments", taskSubmitted: false,
                    errorClass: "invalid_arguments", errorClassLabel: "参数错误", retryable: false,
                    requiredAction: "fix_arguments", field: "arguments", issue: payload.argumentsError,
                    callId: payload.callId, message: "arguments 不是合法的 JSON 对象",
                    parameters: { type: "object", properties: { nodeId: { type: "string" } }, required: ["nodeId"], additionalProperties: false },
                };
                res.end(JSON.stringify({ content: [{ type: "text", text: JSON.stringify(details) }], details, isError: true }));
                return;
            }
            if (req.url === "/tool") {
                toolRequests.push(payload);
                res.end(JSON.stringify({ content: [{ type: "text", text: "{\"ok\":true}" }], details: { ok: true }, isError: false }));
                return;
            }
            res.end(JSON.stringify({ ok: true }));
        });
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const result = await runRuntime({
            protocolVersion: 1,
            runId: "run-mixed-arguments",
            bridgeUrl: `http://127.0.0.1:${server.address().port}`,
            bearerToken: "token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off",
            systemPrompt: "test",
            prompt: "读取节点",
            tools: [
                { name: "get_node", description: "读取节点", parameters: { type: "object", properties: { nodeId: { type: "string" } }, required: ["nodeId"], additionalProperties: false } },
                { name: "get_canvas_summary", description: "摘要", parameters: { type: "object", properties: {}, additionalProperties: false } },
            ],
        });
        assert.equal(result.lines.some((line) => line.type === "settled"), true, JSON.stringify(result.lines));
        assert.equal(toolRequests.length, 1, "只有合法兄弟调用进入 /tool");
        assert.equal(toolRequests[0].callId, "valid-sibling");
        assert.equal(validationRequests.length, 2, `两个坏参数调用都先持久化/回报校验回执 validation=${JSON.stringify(validationRequests)} tools=${JSON.stringify(toolRequests)} lines=${JSON.stringify(result.lines)}`);
        const byCall = new Map(validationRequests.map((item) => [item.callId, item]));
        const modelBad = byCall.get("bad-from-model");
        assert.ok(modelBad);
        assert.equal(modelBad.argumentsError, "invalid_json");
        assert.equal(modelBad.argumentsDigest, "digest-from-model");
        assert.equal("arguments" in modelBad, false, "解析失败不得发送合法空对象参数");
        const localBad = byCall.get("bad-local-parse");
        assert.ok(localBad);
        assert.equal(localBad.argumentsError, "invalid_json");
        assert.equal(localBad.argumentsDigest, createHash("sha256").update("{broken", "utf8").digest("hex"));
        assert.equal("arguments" in localBad, false);
        assert.equal(modelStep, 2);
    } finally {
        await new Promise((resolve) => server.close(resolve));
    }
});

test("取消信号透传至 /tool：SIGTERM 与 timeoutMs 均立即中断挂起中的 /tool 请求", async () => {
    // 场景 A：发送 SIGTERM 立即中断进行中的 /tool fetch，服务端能观测到连接中止。
    {
        let toolEnteredResolve;
        const toolEntered = new Promise((resolve) => { toolEnteredResolve = resolve; });
        let toolAbortedResolve;
        const toolAborted = new Promise((resolve) => { toolAbortedResolve = resolve; });
        let toolFinishedNormally = false;
        const heldTimers = [];
        const server = http.createServer((req, res) => {
            const chunks = [];
            req.on("data", (chunk) => chunks.push(chunk));
            req.on("end", () => {
                res.setHeader("Content-Type", "application/json");
                if (req.url === "/model") {
                    res.end(JSON.stringify({
                        text: "",
                        reasoning: "",
                        toolCalls: [{ id: "slow-tool-sigterm", name: "slow_op", arguments: {} }],
                    }));
                    return;
                }
                if (req.url === "/tool") {
                    toolEnteredResolve();
                    req.on("close", () => {
                        if (!res.writableEnded) toolAbortedResolve(true);
                    });
                    const timer = setTimeout(() => {
                        if (!res.writableEnded && !res.destroyed) {
                            toolFinishedNormally = true;
                            res.end(JSON.stringify({ content: [{ type: "text", text: "{}" }], details: { ok: true }, isError: false }));
                        }
                    }, 10000);
                    heldTimers.push(timer);
                    return;
                }
                res.end(JSON.stringify({ ok: true }));
            });
        });
        await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
        const cwd = fs.mkdtempSync(path.join(os.tmpdir(), "pi-tool-cancel-sigterm-"));
        fs.mkdirSync(path.join(cwd, "home"), { recursive: true });
        try {
            const child = spawn(process.execPath, ["--max-old-space-size=128", runtimeScript], {
                cwd,
                env: { PATH: process.env.PATH || "/usr/local/bin:/usr/bin:/bin", HOME: path.join(cwd, "home"), TMPDIR: cwd, PI_OFFLINE: "1", PI_AGENT_DIR: path.join(cwd, ".pi-agent") },
                stdio: ["pipe", "pipe", "pipe"],
            });
            let stdout = "";
            child.stdout.on("data", (chunk) => { stdout += chunk.toString("utf8"); });
            const closed = new Promise((resolve) => child.on("close", (code) => resolve(code)));
            child.stdin.write(JSON.stringify({
                protocolVersion: 1,
                runId: "run-tool-sigterm",
                bridgeUrl: `http://127.0.0.1:${server.address().port}`,
                bearerToken: "token",
                model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
                thinkingLevel: "off",
                systemPrompt: "test",
                prompt: "执行耗时工具",
                tools: [{ name: "slow_op", description: "耗时操作", parameters: { type: "object", properties: {}, additionalProperties: false } }],
            }) + "\n");
            child.stdin.end();

            await Promise.race([
                toolEntered,
                new Promise((_, reject) => setTimeout(() => reject(new Error("未等到 /tool 请求")), 5000)),
            ]);
            const startedAt = Date.now();
            child.kill("SIGTERM");

            const aborted = await Promise.race([
                toolAborted,
                new Promise((resolve) => setTimeout(() => resolve(false), 3000)),
            ]);
            assert.equal(aborted, true, "SIGTERM 必须透传 AbortSignal 立即中断挂起中的 /tool 请求");
            await Promise.race([
                closed,
                new Promise((_, reject) => setTimeout(() => reject(new Error("SIGTERM 后进程未及时退出")), 3000)),
            ]);
            assert.ok(Date.now() - startedAt < 3000);
            assert.equal(toolFinishedNormally, false);
            const lines = stdout.split("\n").map((line) => line.trim()).filter(Boolean).map((line) => JSON.parse(line));
            const errorLine = lines.find((line) => line.type === "runtime_error");
            assert.ok(errorLine && errorLine.code === "aborted", `expected aborted runtime_error, got ${JSON.stringify(lines)}`);
        } finally {
            for (const t of heldTimers) clearTimeout(t);
            server.closeAllConnections?.();
            await new Promise((resolve) => server.close(resolve));
            fs.rmSync(cwd, { recursive: true, force: true });
        }
    }

    // 场景 B：timeoutMs 到期也必须中止挂起中的 /tool fetch 并上报 run_timeout。
    {
        let toolAbortedResolve;
        const toolAborted = new Promise((resolve) => { toolAbortedResolve = resolve; });
        const heldTimers = [];
        const server = http.createServer((req, res) => {
            const chunks = [];
            req.on("data", (chunk) => chunks.push(chunk));
            req.on("end", () => {
                res.setHeader("Content-Type", "application/json");
                if (req.url === "/model") {
                    res.end(JSON.stringify({
                        text: "",
                        reasoning: "",
                        toolCalls: [{ id: "slow-tool-timeout", name: "slow_op", arguments: {} }],
                    }));
                    return;
                }
                if (req.url === "/tool") {
                    req.on("close", () => {
                        if (!res.writableEnded) toolAbortedResolve(true);
                    });
                    const timer = setTimeout(() => {
                        if (!res.writableEnded && !res.destroyed) {
                            res.end(JSON.stringify({ content: [{ type: "text", text: "{}" }], details: { ok: true }, isError: false }));
                        }
                    }, 10000);
                    heldTimers.push(timer);
                    return;
                }
                res.end(JSON.stringify({ ok: true }));
            });
        });
        await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
        try {
            const startedAt = Date.now();
            const result = await runRuntime({
                protocolVersion: 1,
                runId: "run-tool-timeout",
                bridgeUrl: `http://127.0.0.1:${server.address().port}`,
                bearerToken: "token",
                model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
                thinkingLevel: "off",
                systemPrompt: "test",
                prompt: "执行耗时工具",
                timeoutMs: 200,
                tools: [{ name: "slow_op", description: "耗时操作", parameters: { type: "object", properties: {}, additionalProperties: false } }],
            });
            const aborted = await Promise.race([
                toolAborted,
                new Promise((resolve) => setTimeout(() => resolve(false), 1500)),
            ]);
            assert.equal(aborted, true, "timeoutMs 必须透传 AbortSignal 立即中断挂起中的 /tool 请求");
            assert.ok(Date.now() - startedAt < 3000, "timeoutMs 不应等待 10s 工具响应");
            const errorLine = result.lines.find((line) => line.type === "runtime_error");
            assert.ok(errorLine && errorLine.code === "run_timeout", JSON.stringify(result.lines));
        } finally {
            for (const t of heldTimers) clearTimeout(t);
            server.closeAllConnections?.();
            await new Promise((resolve) => server.close(resolve));
        }
    }
});

test("/event 挂起时按超时兜底不阻塞 finish，且相同快照显式去重", async () => {
    const heldResponses = [];
    const server = http.createServer((req, res) => {
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => {
            if (req.url === "/event") {
                // 故意不响应 /event，模拟 Bridge 事件端阻塞。
                heldResponses.push(res);
                return;
            }
            res.setHeader("Content-Type", "application/json");
            if (req.url === "/model") {
                res.end(JSON.stringify({ text: "事件超时测试完成", reasoning: "", toolCalls: [] }));
                return;
            }
            res.end(JSON.stringify({ ok: true }));
        });
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const startedAt = Date.now();
        const result = await runRuntime({
            protocolVersion: 1,
            runId: "run-event-timeout",
            bridgeUrl: `http://127.0.0.1:${server.address().port}`,
            bearerToken: "token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off",
            systemPrompt: "test",
            prompt: "hello",
            tools: [],
            eventTimeoutMs: 80,
            eventFlushTimeoutMs: 150,
        });
        assert.equal(result.code, 0, JSON.stringify(result.lines));
        assert.equal(result.lines.some((line) => line.type === "settled"), true, JSON.stringify(result.lines));
        assert.ok(Date.now() - startedAt < 3000, "/event 阻塞不应无限拖住 finish");
        const snapshots = result.lines.filter((line) => line.type === "session_snapshot").map((line) => line.sessionJsonl);
        assert.equal(new Set(snapshots).size, snapshots.length, "相同 session_snapshot 不得重复输出");
    } finally {
        for (const res of heldResponses.splice(0)) res.destroy();
        server.closeAllConnections?.();
        await new Promise((resolve) => server.close(resolve));
    }
});

test("恢复阶段去重依赖结构化 custom_message.details.stageKey，正文偶含 stageKey 不误跳过", async () => {
    const stageKey = "wait-99:form-99:1";
    const modelRequests = [];
    let phase = "initial";
    const server = http.createServer((req, res) => {
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => {
            const payload = chunks.length ? JSON.parse(Buffer.concat(chunks).toString("utf8")) : {};
            res.setHeader("Content-Type", "application/json");
            if (req.url === "/model") {
                modelRequests.push(payload);
                if (phase === "initial") {
                    res.end(JSON.stringify({ text: `正文恰好提及 ${stageKey}`, reasoning: "", toolCalls: [] }));
                } else {
                    res.end(JSON.stringify({ text: "恢复续跑完成", reasoning: "", toolCalls: [] }));
                }
                return;
            }
            res.end(JSON.stringify({ ok: true }));
        });
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const base = {
            protocolVersion: 1,
            runId: "run-stage-dedupe",
            bridgeUrl: `http://127.0.0.1:${server.address().port}`,
            bearerToken: "token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off",
            systemPrompt: "test",
            tools: [],
        };
        const first = await runRuntime({ ...base, prompt: `请记录日志 ${stageKey}` });
        const snap1 = [...first.lines].reverse().find((line) => line.type === "session_snapshot")?.sessionJsonl || "";
        assert.ok(snap1.includes(stageKey), "首轮普通消息正文已包含 stageKey 文本");

        // 发起首次恢复：正文偶含 stageKey 绝不得误跳过 custom_message 注入。
        phase = "resume";
        const second = await runRuntime({
            ...base,
            runId: "run-stage-dedupe-2",
            prompt: "",
            sessionJsonl: snap1,
            resume: {
                callId: "call-99",
                customType: "waiting_call_result",
                content: "【真实恢复答案】确认红色方案",
                details: { callId: "call-99", stageKey },
            },
        });
        assert.equal(second.lines.some((line) => line.type === "settled"), true, JSON.stringify(second.lines));
        assert.equal(modelRequests.length, 2, "必须注入恢复消息并触发新模型步");
        assert.ok(JSON.stringify(modelRequests[1].messages).includes("确认红色方案"), "模型输入必须收到注入的恢复答案");

        // 拿已含 custom_message.details.stageKey 的快照重放：不得重复注入第二条恢复消息。
        const snap2 = [...second.lines].reverse().find((line) => line.type === "session_snapshot")?.sessionJsonl || "";
        const third = await runRuntime({
            ...base,
            runId: "run-stage-dedupe-3",
            prompt: "",
            sessionJsonl: snap2,
            resume: {
                callId: "call-99",
                customType: "waiting_call_result",
                content: "【真实恢复答案】确认红色方案",
                details: { callId: "call-99", stageKey },
            },
        });
        assert.equal(third.lines.some((line) => line.type === "settled"), true, JSON.stringify(third.lines));
        const snap3 = [...third.lines].reverse().find((line) => line.type === "session_snapshot")?.sessionJsonl || snap2;
        assert.equal((snap3.match(/确认红色方案/g) || []).length, 1, "已注入的恢复消息重放时不得重复追加");
    } finally {
        server.closeAllConnections?.();
        await new Promise((resolve) => server.close(resolve));
    }
});
