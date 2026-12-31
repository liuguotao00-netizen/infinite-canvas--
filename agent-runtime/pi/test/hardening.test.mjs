import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import fs from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { Readable } from "node:stream";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
    MAX_PENDING_EVENTS,
    MAX_TOOL_CALL_META,
    MAX_VALIDATION_REPORTS,
    isAbortError,
    readStdinJson,
    recordToolCallMeta,
} from "../lib/protocol.mjs";
import { validateToolArguments } from "../lib/schema-validator.mjs";
import { BridgeHttpError, createBridgeClient } from "../lib/bridge-client.mjs";
import { extractActivePendingToolCalls, openOrRestoreSession } from "../lib/session-restore.mjs";

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const runtimeScript = path.resolve(scriptDir, "..", "agent-runtime.mjs");

function runRuntime(request) {
    const cwd = fs.mkdtempSync(path.join(os.tmpdir(), "pi-hardening-test-"));
    const home = path.join(cwd, "home");
    fs.mkdirSync(home, { recursive: true });
    return new Promise((resolve, reject) => {
        const child = spawn(process.execPath, ["--max-old-space-size=128", runtimeScript], {
            cwd,
            env: {
                PATH: process.env.PATH || "/usr/local/bin:/usr/bin:/bin",
                HOME: home,
                TMPDIR: cwd,
                PI_OFFLINE: "1",
                PI_AGENT_DIR: path.join(cwd, ".pi-agent"),
            },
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

test("无 splitChunks 假流式、无 payload.taskId 透传、且 session_snapshot 仅走唯一 stdout 通道", async () => {
    const postedEvents = [];
    const server = http.createServer((req, res) => {
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => {
            const payload = chunks.length ? JSON.parse(Buffer.concat(chunks).toString("utf8")) : {};
            res.setHeader("Content-Type", "application/json");
            if (req.url === "/model") {
                res.end(JSON.stringify({
                    taskId: "legacy-task-should-not-leak",
                    reasoning: "思考".repeat(1500),
                    text: "正文".repeat(1500),
                    toolCalls: [],
                }));
                return;
            }
            if (req.url === "/event") {
                postedEvents.push(payload.event);
                res.end(JSON.stringify({ ok: true }));
                return;
            }
            res.end(JSON.stringify({ ok: true }));
        });
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const result = await runRuntime({
            protocolVersion: 1,
            runId: "run-no-fake-stream",
            bridgeUrl: `http://127.0.0.1:${server.address().port}`,
            bearerToken: "token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: true },
            thinkingLevel: "high",
            systemPrompt: "test",
            prompt: "生成长回答",
            tools: [],
        });
        assert.equal(result.code, 0, JSON.stringify(result.lines));
        assert.equal(result.lines.some((line) => line.type === "settled"), true);

        // 0 假流式分片、0 重复 /event session_snapshot
        assert.equal(postedEvents.filter((ev) => ev?.type === "message_update").length, 0, "不得产生假流式 message_update");
        assert.equal(postedEvents.filter((ev) => ev?.type === "session_snapshot").length, 0, "不得通过 /event 双发 session_snapshot");

        const snapshots = result.lines.filter((line) => line.type === "session_snapshot").map((line) => line.sessionJsonl);
        assert.ok(snapshots.length >= 1, "stdout 应输出唯一权威 session_snapshot");
        assert.equal(new Set(snapshots).size, snapshots.length, "stdout 不得重复输出相同快照");
        assert.equal(snapshots[snapshots.length - 1].includes("legacy-task-should-not-leak"), false, "不得透传 payload.taskId 到 responseId");
    } finally {
        server.closeAllConnections?.();
        await new Promise((resolve) => server.close(resolve));
    }
});

test("typebox/schema 校验器覆盖核心 JSON Schema 约束并移除硬编码 questions.id 特例", () => {
    const tool = {
        name: "present_choices",
        parameters: {
            type: "object",
            properties: {
                title: { type: "string", minLength: 2, maxLength: 10 },
                count: { type: "integer", minimum: 1, maximum: 5 },
                mode: { type: "string", enum: ["fast", "pro"] },
                questions: {
                    type: "array",
                    minItems: 1,
                    maxItems: 2,
                    items: {
                        type: "object",
                        properties: { question: { type: "string" } },
                        required: ["question"],
                        additionalProperties: false,
                    },
                },
            },
            required: ["title", "questions"],
            additionalProperties: false,
        },
    };

    assert.deepEqual(validateToolArguments(tool, {
        title: "选项",
        count: 3,
        mode: "pro",
        questions: [{ question: "风格？" }],
    }), []);

    const missing = validateToolArguments(tool, {});
    assert.ok(missing.some((item) => item.field === "title" && item.issue === "missing_required"));
    assert.ok(missing.some((item) => item.field === "questions" && item.issue === "missing_required"));

    const unknownQuestionId = validateToolArguments(tool, {
        title: "选项",
        questions: [{ question: "风格？", id: "q1" }],
    });
    const unknownIssue = unknownQuestionId.find((item) => item.issue === "unknown_property");
    assert.ok(unknownIssue, JSON.stringify(unknownQuestionId));
    assert.equal(unknownIssue.field, "questions[0].id");
    assert.equal(unknownIssue.guidance.includes("fields[]"), false, "不得残留硬编码 questions.id 特例提示");

    const invalidConstraints = validateToolArguments(tool, {
        title: "a",
        count: 99,
        mode: "invalid",
        questions: [{ question: "1" }, { question: "2" }, { question: "3" }],
    });
    assert.ok(invalidConstraints.some((item) => item.field === "title" && item.issue === "too_short"));
    assert.ok(invalidConstraints.some((item) => item.field === "count" && item.issue === "invalid_value"));
    assert.ok(invalidConstraints.some((item) => item.field === "mode" && item.issue === "invalid_enum"));
    assert.ok(invalidConstraints.some((item) => item.field === "questions" && item.issue === "too_many_items"));

    assert.equal(validateToolArguments(tool, null)[0]?.issue, "invalid_type");
    assert.equal(validateToolArguments(tool, [])[0]?.issue, "invalid_type");
});

test("readStdinJson 强制执行 32MiB 硬上限，超限立即拒绝", async () => {
    const stream = Readable.from([Buffer.alloc(600, "a"), Buffer.alloc(600, "b")]);
    await assert.rejects(
        () => readStdinJson(stream, 1024),
        /超过.*上限/,
    );
});

test("pendingEvents、validationReports 与 toolCallMeta 均严格遵守硬容量上限", async () => {
    // 1. toolCallMeta 严格不超 MAX_TOOL_CALL_META
    const metaMap = new Map();
    for (let i = 0; i < MAX_TOOL_CALL_META + 50; i++) {
        recordToolCallMeta(metaMap, `call-${i}`, "get_node", "invalid_json", `d-${i}`);
    }
    assert.equal(metaMap.size, MAX_TOOL_CALL_META);
    assert.equal(metaMap.has("call-0"), false);
    assert.equal(metaMap.has(`call-${MAX_TOOL_CALL_META + 49}`), true);

    // 2. pendingEvents 即使全为非 volatile 事件也绝不突破 MAX_PENDING_EVENTS；flushEvents 超时显式中止挂起的 /event 请求
    let eventAbortedResolve;
    const eventAborted = new Promise((resolve) => { eventAbortedResolve = resolve; });
    const held = [];
    const server = http.createServer((req, res) => {
        if (req.url === "/event") {
            req.on("close", () => {
                if (!res.writableEnded) eventAbortedResolve(true);
            });
            held.push(res);
            return;
        }
        res.setHeader("Content-Type", "application/json");
        res.end(JSON.stringify({ content: [{ type: "text", text: "{}" }], details: { ok: false }, isError: true }));
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const runAbortController = new AbortController();
        const client = createBridgeClient({
            bridgeUrl: `http://127.0.0.1:${server.address().port}`,
            bearer: "token",
            runId: "run-bounded",
            eventPostTimeoutMs: 10000,
            eventFlushTimeoutMs: 80,
            runAbortController,
        });

        for (let i = 0; i < MAX_PENDING_EVENTS + 80; i++) {
            client.sendEvent({ type: "tool_execution_end", idx: i });
        }
        assert.ok(client.pendingEventCount() <= MAX_PENDING_EVENTS, `pendingEvents=${client.pendingEventCount()} exceeded ${MAX_PENDING_EVENTS}`);

        await client.flushEvents();
        const aborted = await Promise.race([
            eventAborted,
            new Promise((resolve) => setTimeout(() => resolve(false), 1500)),
        ]);
        assert.equal(aborted, true, "flushEvents 超时必须显式 abort 正在挂起的 /event 请求");
        assert.equal(client.pendingEventCount(), 0);

        // 3. validationReports 严格不超 MAX_VALIDATION_REPORTS
        const tool = { name: "get_node", parameters: { type: "object", required: ["nodeId"] } };
        for (let i = 0; i < MAX_VALIDATION_REPORTS + 20; i++) {
            await client.reportValidationFailure(tool, `val-${i}`, {}, [{ field: "nodeId", issue: "missing_required" }], null, undefined);
        }
        assert.equal(client.validationReportCount(), MAX_VALIDATION_REPORTS);
    } finally {
        for (const res of held.splice(0)) res.destroy();
        server.closeAllConnections?.();
        await new Promise((resolve) => server.close(resolve));
    }
});

test("isAbortError 正确覆盖 runAbortController 组合信号中止", () => {
    const controller = new AbortController();
    assert.equal(isAbortError(new Error("network reset"), controller.signal), false);
    controller.abort();
    assert.equal(isAbortError(new Error("network reset"), controller.signal), true);
    assert.equal(isAbortError(new DOMException("aborted", "AbortError"), undefined), true);
});

test("BridgeHttpError 与 reportValidationFailure：401/403/409（stale_lease/run_closed）绝不伪造回执或写缓存", async () => {
    let statusToReturn = 409;
    let bodyToReturn = { code: "stale_lease", message: "lease expired" };
    const server = http.createServer((req, res) => {
        res.statusCode = statusToReturn;
        res.setHeader("Content-Type", "application/json");
        res.end(JSON.stringify(bodyToReturn));
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const client = createBridgeClient({
            bridgeUrl: `http://127.0.0.1:${server.address().port}`,
            bearer: "token",
            runId: "run-fatal-http",
            eventPostTimeoutMs: 5000,
            eventFlushTimeoutMs: 200,
            runAbortController: new AbortController(),
        });
        const tool = { name: "get_node", parameters: { type: "object", required: ["nodeId"] } };
        const issues = [{ field: "nodeId", issue: "missing_required" }];

        for (const [status, code] of [[401, "unauthorized"], [403, "forbidden"], [409, "stale_lease"], [409, "run_closed"]]) {
            statusToReturn = status;
            bodyToReturn = { code, message: `err-${code}` };
            await assert.rejects(
                () => client.reportValidationFailure(tool, `call-${status}-${code}`, {}, issues, null, undefined),
                (err) => err instanceof BridgeHttpError && err.status === status && err.code === code,
            );
            assert.equal(client.validationReportCount(), 0, "致命 Bridge HTTP 错误不得写入校验缓存");
        }
    } finally {
        server.closeAllConnections?.();
        await new Promise((resolve) => server.close(resolve));
    }
});

test("extractActivePendingToolCalls 仅沿活跃 parentId 链并跳过最新 compaction 之前节点", () => {
    const entries = [
        { type: "session", version: 3, id: "sess-1", timestamp: "2026-01-01T00:00:00.000Z" },
        // compaction 之前的未答工具调用，应被跳过。
        {
            type: "message", id: "m1", parentId: null, timestamp: "2026-01-01T00:00:01.000Z",
            message: { role: "assistant", content: [{ type: "toolCall", id: "old-before-compact", name: "get_node", arguments: {} }] },
        },
        { type: "compaction", id: "c1", parentId: "m1", timestamp: "2026-01-01T00:00:02.000Z", summary: "compacted" },
        // 非活跃旁枝上的未答工具调用，应被忽略。
        {
            type: "message", id: "branch-dead", parentId: "c1", timestamp: "2026-01-01T00:00:03.000Z",
            message: { role: "assistant", content: [{ type: "toolCall", id: "dead-branch-call", name: "get_node", arguments: {} }] },
        },
        // 活跃主干上的两条调用，其中 call-answered 已有 toolResult，仅 call-pending 待恢复。
        {
            type: "message", id: "m2", parentId: "c1", timestamp: "2026-01-01T00:00:04.000Z",
            message: {
                role: "assistant",
                content: [
                    { type: "toolCall", id: "call-answered", name: "get_node", arguments: {} },
                    { type: "toolCall", id: "call-pending", name: "get_node", arguments: {} },
                ],
            },
        },
        {
            type: "message", id: "m3", parentId: "m2", timestamp: "2026-01-01T00:00:05.000Z",
            message: { role: "toolResult", toolCallId: "call-answered", toolName: "get_node", content: [{ type: "text", text: "{}" }] },
        },
    ];
    const pending = extractActivePendingToolCalls(entries);
    assert.deepEqual(pending.map((item) => item.id), ["call-pending"]);
});

test("openOrRestoreSession 透传网络 AbortError/409 stale_lease 且首个 terminate 立即 break", async () => {
    const cwd = fs.mkdtempSync(path.join(os.tmpdir(), "pi-restore-test-"));
    const sessionDir = path.join(cwd, ".pi-sessions");
    fs.mkdirSync(sessionDir, { recursive: true });
    const sessionJsonl = [
        JSON.stringify({ type: "session", version: 3, id: "sess-restore-1", timestamp: "2026-01-01T00:00:00.000Z" }),
        JSON.stringify({
            type: "message", id: "m1", parentId: null, timestamp: "2026-01-01T00:00:01.000Z",
            message: {
                role: "assistant",
                content: [
                    { type: "toolCall", id: "call-1", name: "tool_a", arguments: {} },
                    { type: "toolCall", id: "call-2", name: "tool_b", arguments: {} },
                ],
            },
        }),
    ].join("\n");

    const baseArgs = {
        cwd,
        sessionDir,
        request: {
            sessionJsonl,
            tools: [
                { name: "tool_a", parameters: { type: "object", properties: {} } },
                { name: "tool_b", parameters: { type: "object", properties: {} } },
            ],
        },
        runId: "run-restore",
        toolCallMeta: new Map(),
        reportValidationFailure: async () => { throw new Error("unexpected validation failure"); },
    };

    // 1. 网络 AbortError 必须原样透传，不得包装成“Pi 会话快照损坏”。
    await assert.rejects(
        () => openOrRestoreSession({
            ...baseArgs,
            runAbortController: new AbortController(),
            forward: async () => { throw new DOMException("aborted", "AbortError"); },
        }),
        (err) => err?.name === "AbortError" && !String(err.message).includes("会话快照损坏"),
    );

    // 2. 409 stale_lease 必须原样透传 BridgeHttpError，不得伪造回执或包装成“会话快照损坏”。
    await assert.rejects(
        () => openOrRestoreSession({
            ...baseArgs,
            runAbortController: new AbortController(),
            forward: async () => { throw new BridgeHttpError(409, "stale_lease", "lease lost"); },
        }),
        (err) => err instanceof BridgeHttpError && err.status === 409 && err.code === "stale_lease",
    );

    // 3. 首个未答工具调用返回 terminate: true 后立即 break，不得继续执行 call-2。
    const calledIds = [];
    const restored = await openOrRestoreSession({
        ...baseArgs,
        runAbortController: new AbortController(),
        forward: async (_endpoint, body) => {
            calledIds.push(body.callId);
            return {
                terminate: true,
                content: [{ type: "text", text: JSON.stringify({ ok: false, code: "waiting_approval" }) }],
                details: { ok: false, code: "waiting_approval" },
                isError: false,
            };
        },
    });
    assert.deepEqual(calledIds, ["call-1"]);
    assert.equal(restored.recoveredPendingToolCalls, 1);
    assert.equal(restored.recoveredPendingTerminate, true);

    fs.rmSync(cwd, { recursive: true, force: true });
});

test("bridge-provider 发往 /model 的请求体不再携带死字段 step", async () => {
    let capturedModelBody = null;
    const server = http.createServer((req, res) => {
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => {
            const payload = chunks.length ? JSON.parse(Buffer.concat(chunks).toString("utf8")) : {};
            res.setHeader("Content-Type", "application/json");
            if (req.url === "/model") {
                capturedModelBody = payload;
                res.end(JSON.stringify({ text: "ok", toolCalls: [] }));
                return;
            }
            res.end(JSON.stringify({ ok: true }));
        });
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const result = await runRuntime({
            protocolVersion: 1,
            runId: "run-no-step",
            bridgeUrl: `http://127.0.0.1:${server.address().port}`,
            bearerToken: "token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off",
            systemPrompt: "test",
            prompt: "hi",
            step: 99,
            tools: [],
        });
        assert.equal(result.code, 0);
        assert.ok(capturedModelBody, "应调用 /model");
        assert.equal("step" in capturedModelBody, false, "发往 /model 的请求体不得包含死字段 step");
    } finally {
        server.closeAllConnections?.();
        await new Promise((resolve) => server.close(resolve));
    }
});

test("恢复期 openOrRestoreSession 收到 SIGTERM 中止返回 aborted（exit 0）而非 runtime_fatal", async () => {
    let toolStartedResolve;
    let toolAbortedResolve;
    const toolStarted = new Promise((resolve) => { toolStartedResolve = resolve; });
    const toolAborted = new Promise((resolve) => { toolAbortedResolve = resolve; });
    const heldResponses = [];

    const server = http.createServer((req, res) => {
        if (req.url === "/tool") {
            req.on("close", () => {
                if (!res.writableEnded) toolAbortedResolve(true);
            });
            heldResponses.push(res);
            toolStartedResolve(true);
            return;
        }
        res.setHeader("Content-Type", "application/json");
        res.end(JSON.stringify({ ok: true }));
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));

    const cwd = fs.mkdtempSync(path.join(os.tmpdir(), "pi-restore-abort-test-"));
    const home = path.join(cwd, "home");
    fs.mkdirSync(home, { recursive: true });

    const sessionJsonl = [
        JSON.stringify({ type: "session", version: 3, id: "sess-restore-abort", timestamp: "2026-01-01T00:00:00.000Z" }),
        JSON.stringify({
            type: "message",
            id: "m1",
            parentId: null,
            timestamp: "2026-01-01T00:00:01.000Z",
            message: {
                role: "assistant",
                content: [
                    { type: "toolCall", id: "call-restore-1", name: "tool_slow", arguments: {} },
                ],
            },
        }),
    ].join("\n");

    try {
        const child = spawn(process.execPath, ["--max-old-space-size=128", runtimeScript], {
            cwd,
            env: {
                PATH: process.env.PATH || "/usr/local/bin:/usr/bin:/bin",
                HOME: home,
                TMPDIR: cwd,
                PI_OFFLINE: "1",
                PI_AGENT_DIR: path.join(cwd, ".pi-agent"),
            },
            stdio: ["pipe", "pipe", "pipe"],
        });
        let stdout = "";
        let stderr = "";
        child.stdout.on("data", (chunk) => { stdout += chunk.toString("utf8"); });
        child.stderr.on("data", (chunk) => { stderr += chunk.toString("utf8"); });
        const closed = new Promise((resolve, reject) => {
            child.on("error", reject);
            child.on("close", (code, signal) => resolve({ code, signal }));
        });

        child.stdin.write(JSON.stringify({
            protocolVersion: 1,
            runId: "run-restore-sigterm",
            bridgeUrl: `http://127.0.0.1:${server.address().port}`,
            bearerToken: "token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off",
            systemPrompt: "test",
            prompt: "",
            sessionJsonl,
            tools: [{ name: "tool_slow", parameters: { type: "object", properties: {} } }],
        }) + "\n");
        child.stdin.end();

        await Promise.race([
            toolStarted,
            new Promise((_, reject) => setTimeout(() => reject(new Error("恢复期未触发 /tool 回放")), 5000)),
        ]);

        child.kill("SIGTERM");

        const aborted = await Promise.race([
            toolAborted,
            new Promise((resolve) => setTimeout(() => resolve(false), 3000)),
        ]);
        assert.equal(aborted, true, "恢复期 SIGTERM 应中止挂起中的 /tool 回放请求");

        const exitInfo = await Promise.race([
            closed,
            new Promise((_, reject) => setTimeout(() => reject(new Error("SIGTERM 后进程未及时退出")), 3000)),
        ]);
        const lines = stdout.split("\n").map((line) => line.trim()).filter(Boolean).map((line) => JSON.parse(line));
        assert.equal(exitInfo.code, 0, `期望正常退出 0，实际 code=${exitInfo.code} signal=${exitInfo.signal} lines=${JSON.stringify(lines)} stderr=${stderr}`);
        const errorLine = lines.find((line) => line.type === "runtime_error");
        assert.ok(errorLine, `缺少 runtime_error 输出: ${JSON.stringify(lines)}`);
        assert.equal(errorLine.code, "aborted", `恢复期中止应返回 aborted 而非 runtime_fatal: ${JSON.stringify(lines)}`);
        assert.equal(lines.some((line) => line.code === "runtime_fatal"), false, "不得输出 runtime_fatal");
    } finally {
        for (const res of heldResponses.splice(0)) res.destroy();
        server.closeAllConnections?.();
        await new Promise((resolve) => server.close(resolve));
        fs.rmSync(cwd, { recursive: true, force: true });
    }
});

test("同一 assistant turn 并列多工具混合 terminate: true 与同步失败（terminate: false）时本批结束立即 settled 停驻，不抢跑下一轮 /model", async () => {
    let modelCalls = 0;
    const executedToolIds = [];
    const server = http.createServer((req, res) => {
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => {
            const payload = chunks.length ? JSON.parse(Buffer.concat(chunks).toString("utf8")) : {};
            res.setHeader("Content-Type", "application/json");
            if (req.url === "/model") {
                modelCalls += 1;
                if (modelCalls === 1) {
                    res.end(JSON.stringify({
                        text: "并发提交 3 张图片",
                        toolCalls: [
                            { id: "c-fail-first", name: "generate_image", arguments: { prompt: "p1" } },
                            { id: "c-wait-mid", name: "generate_image", arguments: { prompt: "p2" } },
                            { id: "c-fail-last", name: "generate_image", arguments: { prompt: "p3" } },
                        ],
                    }));
                    return;
                }
                // 若抢跑了第 2 次 /model，返回标记以便测试立即捕获失败
                res.end(JSON.stringify({ text: "unexpected second model step", toolCalls: [] }));
                return;
            }
            if (req.url === "/tool") {
                executedToolIds.push(payload.callId);
                if (payload.callId === "c-wait-mid") {
                    res.end(JSON.stringify({
                        terminate: true,
                        isError: false,
                        details: { ok: false, pending: true, code: "waiting_media", taskId: "task-2" },
                        content: [{ type: "text", text: JSON.stringify({ ok: false, pending: true, code: "waiting_media" }) }],
                    }));
                    return;
                }
                res.end(JSON.stringify({
                    terminate: false,
                    isError: true,
                    details: { ok: false, code: "rate_limited", message: "429 Too Many Requests" },
                    content: [{ type: "text", text: JSON.stringify({ ok: false, code: "rate_limited" }) }],
                }));
                return;
            }
            res.end(JSON.stringify({ ok: true }));
        });
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    try {
        const result = await runRuntime({
            protocolVersion: 1,
            runId: "run-mixed-terminate-batch",
            bridgeUrl: `http://127.0.0.1:${server.address().port}`,
            bearerToken: "token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off",
            systemPrompt: "test",
            prompt: "画三张图",
            tools: [{ name: "generate_image", parameters: { type: "object", properties: { prompt: { type: "string" } } } }],
        });
        assert.equal(result.code, 0, JSON.stringify(result.lines));
        assert.deepEqual(executedToolIds, ["c-fail-first", "c-wait-mid", "c-fail-last"], "同批所有并列工具均应按序执行");
        assert.equal(modelCalls, 1, "同批存在 terminate: true 挂起等待时绝不得抢跑第 2 轮 /model");
        assert.equal(result.lines.some((line) => line.type === "settled"), true, "本批结束后应安全 settled 停驻退出");
    } finally {
        server.closeAllConnections?.();
        await new Promise((resolve) => server.close(resolve));
    }
});

test("resume 恢复期若回放未答工具触发新等待（recoveredPendingTerminate=true），仅落盘不抢跑 /model 并 settled 停驻", async () => {
    let modelCalls = 0;
    const replayedToolCalls = [];
    const server = http.createServer((req, res) => {
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => {
            const payload = chunks.length ? JSON.parse(Buffer.concat(chunks).toString("utf8")) : {};
            res.setHeader("Content-Type", "application/json");
            if (req.url === "/model") {
                modelCalls += 1;
                res.end(JSON.stringify({ text: "不应抢跑模型", toolCalls: [] }));
                return;
            }
            if (req.url === "/tool") {
                replayedToolCalls.push(payload.callId);
                res.end(JSON.stringify({
                    terminate: true,
                    isError: false,
                    details: { ok: false, pending: true, code: "waiting_approval", approvalId: "apv-new" },
                    content: [{ type: "text", text: JSON.stringify({ ok: false, pending: true, code: "waiting_approval" }) }],
                }));
                return;
            }
            res.end(JSON.stringify({ ok: true }));
        });
    });
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));

    const sessionJsonl = [
        JSON.stringify({ type: "session", version: 3, id: "sess-resume-term-guard", timestamp: "2026-01-01T00:00:00.000Z" }),
        JSON.stringify({
            type: "message",
            id: "m1",
            parentId: null,
            timestamp: "2026-01-01T00:00:01.000Z",
            message: {
                role: "assistant",
                content: [
                    { type: "toolCall", id: "call-pending-orphan", name: "generate_image", arguments: { prompt: "补画" } },
                ],
            },
        }),
    ].join("\n");

    try {
        const result = await runRuntime({
            protocolVersion: 1,
            runId: "run-resume-terminate-guard",
            bridgeUrl: `http://127.0.0.1:${server.address().port}`,
            bearerToken: "token",
            model: { provider: "canvas-bridge", id: "m1", name: "M1", reasoning: false },
            thinkingLevel: "off",
            systemPrompt: "test",
            sessionJsonl,
            resume: {
                customType: "waiting_call_result",
                content: "前置审批已完成",
                details: { stageKey: "wait-1:form-1:v1:epoch1" },
            },
            tools: [{ name: "generate_image", parameters: { type: "object", properties: { prompt: { type: "string" } } } }],
        });
        assert.equal(result.code, 0, JSON.stringify(result.lines));
        assert.deepEqual(replayedToolCalls, ["call-pending-orphan"], "恢复期应先回放未答工具调用");
        assert.equal(modelCalls, 0, "recoveredPendingTerminate=true 时绝不得抢跑 /model");
        assert.equal(result.lines.some((line) => line.type === "settled"), true, "应安全 settled 停驻");
        const snapshots = result.lines.filter((line) => line.type === "session_snapshot").map((line) => line.sessionJsonl);
        assert.ok(snapshots.length > 0, "应输出包含 resume 消息的 session_snapshot");
        assert.equal(snapshots[snapshots.length - 1].includes("wait-1:form-1:v1:epoch1"), true, "resume 消息应以 triggerTurn:false 落盘入会话快照");
    } finally {
        server.closeAllConnections?.();
        await new Promise((resolve) => server.close(resolve));
    }
});
