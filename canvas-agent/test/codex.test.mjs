import assert from "node:assert/strict";
import { EventEmitter } from "node:events";
import { PassThrough } from "node:stream";
import test from "node:test";
import { buildCodexEnv, CodexClient } from "../codex.mjs";
import { suggestionPrompt } from "../suggestions.mjs";

// 构造可控的伪 Codex 子进程，用于验证 JSON-RPC 边界防护与关闭清理逻辑。
function createFakeChild() {
    const child = new EventEmitter();
    child.stdout = new PassThrough();
    child.stderr = new PassThrough();
    child.stdin = new PassThrough();
    child.pid = 424242;
    child.exitCode = null;
    child.signalCode = null;
    child.killed = false;
    child.written = [];
    child.stdin.on("data", (chunk) => {
        for (const line of chunk.toString("utf8").split("\n").filter(Boolean)) {
            child.written.push(JSON.parse(line));
        }
    });
    child.kill = () => {
        child.killed = true;
        return true;
    };
    child.sendLine = (payload) => {
        child.stdout.write(JSON.stringify(payload) + "\n");
    };
    return child;
}

async function createReadyClient() {
    const child = createFakeChild();
    const emitted = [];
    const client = new CodexClient((event, data) => emitted.push({ event, data }), {
        spawnProcess: () => child,
        binaryPath: "mock-codex.js",
    });
    // 回应初始化握手请求（id=1）
    child.sendLine({ id: 1, result: { ok: true } });
    await client.ready;
    return { client, child, emitted };
}

test("serverRequest/resolved 缺 params 或 requestId 时不杀进程，合法 requestId 正常清理审批", async () => {
    const { client, child, emitted } = await createReadyClient();
    child.sendLine({ id: "req-1", method: "approval/request", params: { action: "write" } });
    await new Promise((resolve) => setImmediate(resolve));
    assert.equal(client.approvals.has("req-1"), true);

    // 缺失 params、params 为 null、以及 params 缺 requestId 均不得触发 close() 杀进程。
    child.sendLine({ method: "serverRequest/resolved" });
    child.sendLine({ method: "serverRequest/resolved", params: null });
    child.sendLine({ method: "serverRequest/resolved", params: {} });
    await new Promise((resolve) => setImmediate(resolve));
    assert.equal(client.stopped, false);
    assert.equal(child.killed, false);
    assert.equal(client.approvals.has("req-1"), true);
    assert.equal(emitted.some((entry) => entry.data.method === "bridge/disconnected"), false);

    // 传入合法 requestId 后正常清理审批。
    child.sendLine({ method: "serverRequest/resolved", params: { requestId: "req-1" } });
    await new Promise((resolve) => setImmediate(resolve));
    assert.equal(client.approvals.has("req-1"), false);

    client.close();
});

test("request 调用 thread/start 与 thread/resume 允许空 params 且正确追加 suggestionPrompt", async () => {
    const { client, child } = await createReadyClient();

    const startPromise = client.request("thread/start");
    const resumeNullPromise = client.request("thread/resume", null);
    const resumeWithTextPromise = client.request("thread/resume", { threadId: "t-1", developerInstructions: "既有指令" });

    const sentStart = child.written.find((item) => item.method === "thread/start");
    const sentResumes = child.written.filter((item) => item.method === "thread/resume");

    assert.equal(sentStart.params.developerInstructions, suggestionPrompt);
    assert.equal(sentResumes[0].params.developerInstructions, suggestionPrompt);
    assert.equal(sentResumes[1].params.threadId, "t-1");
    assert.equal(sentResumes[1].params.developerInstructions, "既有指令" + suggestionPrompt);

    child.sendLine({ id: sentStart.id, result: { ok: true } });
    child.sendLine({ id: sentResumes[0].id, result: { ok: true } });
    child.sendLine({ id: sentResumes[1].id, result: { ok: true } });
    await Promise.all([startPromise, resumeNullPromise, resumeWithTextPromise]);

    client.close();
});

test("CodexClient.close 关闭流时清空 replies.turns、pending 与 approvals", async () => {
    const { client, child } = await createReadyClient();
    child.sendLine({
        method: "item/agentMessage/delta",
        params: { threadId: "th-1", turnId: "tu-1", itemId: "m-1", delta: "正文" },
    });
    child.sendLine({ id: "ap-1", method: "approval/request", params: {} });
    await new Promise((resolve) => setImmediate(resolve));

    assert.equal(client.replies.turns.size, 1);
    assert.equal(client.approvals.size, 1);

    const pendingReq = client.request("model/list", {});
    assert.equal(client.pending.size, 1);

    client.close(new Error("主动关闭"));
    await assert.rejects(pendingReq, /主动关闭/);
    assert.equal(client.replies.turns.size, 0);
    assert.equal(client.pending.size, 0);
    assert.equal(client.approvals.size, 0);
    assert.equal(child.killed, true);
});

test("CodexClient 仅透传最小 env 白名单，绝不继承宿主机敏感环境变量", async () => {
    const child = createFakeChild();
    let capturedOptions;
    const client = new CodexClient(() => undefined, {
        spawnProcess: (_cmd, _args, opts) => {
            capturedOptions = opts;
            return child;
        },
        binaryPath: "mock-codex.js",
        env: {
            PATH: "/usr/bin:/bin",
            HOME: "/Users/demo",
            LANG: "zh_CN.UTF-8",
            TMPDIR: "/tmp",
            USER: "demo",
            CODEX_HOME: "/Users/demo/.codex",
            OPENAI_API_KEY: "sk-test-allowed",
            DATABASE_DSN: "postgres://secret:pass@db:5432/app",
            AWS_SECRET_ACCESS_KEY: "aws-super-secret",
            JWT_SECRET: "jwt-super-secret",
            CANVAS_AGENT_TOKEN: "agent-secret-token",
        },
    });
    child.sendLine({ id: 1, result: { ok: true } });
    await client.ready;

    assert.equal(capturedOptions.env.PATH, "/usr/bin:/bin");
    assert.equal(capturedOptions.env.HOME, "/Users/demo");
    assert.equal(capturedOptions.env.LANG, "zh_CN.UTF-8");
    assert.equal(capturedOptions.env.TMPDIR, "/tmp");
    assert.equal(capturedOptions.env.USER, "demo");
    assert.equal(capturedOptions.env.CODEX_HOME, "/Users/demo/.codex");
    assert.equal(capturedOptions.env.OPENAI_API_KEY, "sk-test-allowed");
    assert.equal("DATABASE_DSN" in capturedOptions.env, false);
    assert.equal("AWS_SECRET_ACCESS_KEY" in capturedOptions.env, false);
    assert.equal("JWT_SECRET" in capturedOptions.env, false);
    assert.equal("CANVAS_AGENT_TOKEN" in capturedOptions.env, false);

    // 缺少 PATH 时在非 Windows 补默认 PATH。
    const fallbackEnv = buildCodexEnv({ HOME: "/Users/demo" }, "linux");
    assert.equal(fallbackEnv.PATH, "/usr/local/bin:/usr/bin:/bin");

    client.close();
});

test("CodexClient 非 Windows 设 detached: true，close 对 -pid 发 SIGTERM 并升级 SIGKILL 且关闭 readline 与 stdio", async () => {
    const child = createFakeChild();
    let capturedOptions;
    const signals = [];
    const client = new CodexClient(() => undefined, {
        spawnProcess: (_cmd, _args, opts) => {
            capturedOptions = opts;
            return child;
        },
        binaryPath: "mock-codex.js",
        platform: "linux",
        killGraceMs: 40,
        killProcess: (pid, sig) => {
            signals.push({ pid, sig });
        },
    });
    child.sendLine({ id: 1, result: { ok: true } });
    await client.ready;

    assert.equal(capturedOptions.detached, true);

    client.close(new Error("test close"));
    assert.deepEqual(signals, [{ pid: -424242, sig: "SIGTERM" }]);
    assert.equal(child.stdin.destroyed, true);
    assert.equal(child.stdout.destroyed, true);
    assert.equal(child.stderr.destroyed, true);

    await new Promise((resolve) => setTimeout(resolve, 70));
    assert.deepEqual(signals, [
        { pid: -424242, sig: "SIGTERM" },
        { pid: -424242, sig: "SIGKILL" },
    ]);
});
