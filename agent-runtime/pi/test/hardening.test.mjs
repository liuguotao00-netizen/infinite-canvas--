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
import { createBridgeClient } from "../lib/bridge-client.mjs";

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
