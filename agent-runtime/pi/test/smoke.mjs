import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import fs from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const runtimeScript = path.resolve(scriptDir, "..", "agent-runtime.mjs");

function readBody(req) {
    return new Promise((resolve) => {
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => resolve(Buffer.concat(chunks).toString("utf8")));
    });
}

function startMockBridge(state) {
    const server = http.createServer(async (req, res) => {
        const bodyText = await readBody(req);
        const payload = bodyText ? JSON.parse(bodyText) : {};
        state.requests.push({ path: req.url, auth: req.headers.authorization, body: payload });
        res.setHeader("Content-Type", "application/json");
        if (req.headers.authorization !== `Bearer ${state.token}`) {
            res.statusCode = 401;
            res.end(JSON.stringify({ code: "unauthorized", message: "bad token" }));
            return;
        }
        if (req.url === "/model") {
            state.modelCalls += 1;
            state.modelRequests.push(payload);
            const hasToolResult = (payload.messages || []).some((message) => message.role === "toolResult");
            if (!hasToolResult) {
                res.end(JSON.stringify({
                    text: "先读取画布",
                    reasoning: "需要先了解画布当前内容",
                    toolCalls: [{ id: "call-1", name: "get_canvas_summary", arguments: {} }],
                    usage: { input_tokens: 12, output_tokens: 8, total_tokens: 20 },
                    thinkingLevel: payload.thinkingLevel,
                }));
                return;
            }
            res.end(JSON.stringify({
                text: "画布摘要完成",
                reasoning: "已经拿到摘要",
                toolCalls: [],
                usage: { input_tokens: 20, output_tokens: 10, total_tokens: 30 },
                thinkingLevel: payload.thinkingLevel,
            }));
            return;
        }
        if (req.url === "/tool") {
            state.toolCalls.push(payload);
            const result = { ok: true, summary: "mock canvas summary" };
            res.end(JSON.stringify({
                content: [{ type: "text", text: JSON.stringify(result) }],
                details: result,
                isError: false,
                terminate: false,
            }));
            return;
        }
        if (req.url === "/event") {
            state.events.push(payload.event);
            res.end(JSON.stringify({ ok: true }));
            return;
        }
        res.statusCode = 404;
        res.end(JSON.stringify({ code: "not_found" }));
    });
    return new Promise((resolve) => {
        server.listen(0, "127.0.0.1", () => resolve(server));
    });
}

function runRuntime({ bridgeUrl, token, runId, prompt, sessionJsonl, modelId = "test-model" }) {
    const cwd = fs.mkdtempSync(path.join(os.tmpdir(), "pi-runtime-smoke-"));
    const home = path.join(cwd, "home");
    fs.mkdirSync(home, { recursive: true });
    const request = {
        protocolVersion: 1,
        runId,
        conversationId: "conv-smoke",
        projectId: "proj-smoke",
        bridgeUrl,
        bearerToken: token,
        model: {
            provider: "canvas-bridge",
            id: modelId,
            name: "Test Canvas Model",
            reasoning: true,
            contextWindow: 128000,
            maxTokens: 4096,
            thinkingLevels: ["off", "low", "medium", "high"],
        },
        thinkingLevel: "medium",
        systemPrompt: "你是测试画布 Agent。",
        prompt,
        sessionJsonl: sessionJsonl || "",
        tools: [
            {
                name: "get_canvas_summary",
                description: "读取画布摘要",
                parameters: { type: "object", properties: {}, additionalProperties: false },
            },
        ],
        maxSteps: 6,
    };
    return new Promise((resolve, reject) => {
        const child = spawn(process.execPath, ["--max-old-space-size=256", runtimeScript], {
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
            resolve({ code, lines, stderr, cwd });
        });
        child.stdin.write(JSON.stringify(request) + "\n");
        child.stdin.end();
    });
}

async function main() {
    const state = { token: "smoke-token", requests: [], modelRequests: [], events: [], toolCalls: [], modelCalls: 0 };
    const server = await startMockBridge(state);
    try {
        const address = server.address();
        const bridgeUrl = `http://127.0.0.1:${address.port}`;
        const first = await runRuntime({ bridgeUrl, token: state.token, runId: "run-smoke-1", prompt: "请读取画布摘要" });
        assert.equal(first.code, 0, first.stderr);
        assert.equal(state.modelCalls, 2, "应完成两步模型调用");
        assert.equal(state.toolCalls.length, 1, "应调用一次 get_canvas_summary");
        assert.equal(state.toolCalls[0].name, "get_canvas_summary");
        assert.equal(state.modelRequests[0].thinkingLevel, "medium", "thinkingLevel 应透传到 Bridge /model");
        const snapshotLine = first.lines.find((line) => line.type === "session_snapshot");
        assert.ok(snapshotLine && snapshotLine.sessionJsonl.includes('"type":"session"'), "应输出 Pi session JSONL 快照");
        const settledLine = first.lines.find((line) => line.type === "settled");
        assert.ok(settledLine && settledLine.aborted === false, "应输出 settled");
        const eventTypes = new Set(state.events.map((event) => event.type));
        for (const required of ["message_start", "message_end", "tool_execution_start", "tool_execution_end"]) {
            assert.ok(eventTypes.has(required), `事件回传缺少 ${required}`);
        }
        const fakeUpdates = state.events.filter((event) => event.type === "message_update");
        assert.equal(fakeUpdates.length, 0, "Pi 不得再发射假流式 message_update 拆片");
        const snapshotViaEvent = state.events.filter((event) => event.type === "session_snapshot");
        assert.equal(snapshotViaEvent.length, 0, "session_snapshot 必须仅走唯一权威 stdout 通道");
        const assistantEnds = state.events.filter((event) => event.type === "message_end" && event.message?.role === "assistant");
        assert.ok(assistantEnds.some((event) => JSON.stringify(event.message).includes("画布摘要完成") && JSON.stringify(event.message).includes("已经拿到摘要")), "权威 message_end 应包含完整正文与推理");

        // 二次运行：使用 session JSONL 恢复历史。
        const previousModelCount = state.modelRequests.length;
        const second = await runRuntime({
            bridgeUrl, token: state.token, runId: "run-smoke-2", prompt: "继续",
            sessionJsonl: snapshotLine.sessionJsonl,
        });
        assert.equal(second.code, 0, second.stderr);
        assert.ok(second.lines.some((line) => line.type === "settled"), "恢复后应正常 settled");
        const restoredRequest = state.modelRequests[previousModelCount];
        assert.ok(restoredRequest, "恢复后应再次调用 /model");
        assert.ok(restoredRequest.messages.some((message) => message.role === "user" && JSON.stringify(message).includes("请读取画布摘要")), "恢复的会话应包含上一轮用户消息");
        console.log("pi runtime smoke test passed", {
            modelCalls: state.modelCalls,
            toolCalls: state.toolCalls.length,
            events: state.events.length,
        });
    } finally {
        await new Promise((resolve) => server.close(resolve));
    }
}

main().catch((error) => {
    console.error(error);
    process.exit(1);
});
