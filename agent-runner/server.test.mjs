import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdir, mkdtemp, readdir, rm, symlink, writeFile } from "node:fs/promises";
import net from "node:net";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { RunDirectories } from "./run-directories.mjs";
import { createAgentServer, isMainEntry } from "./server.mjs";

const TEST_TOKEN = "0123456789abcdef0123456789abcdef";
const HERE = dirname(fileURLToPath(import.meta.url));

async function startTestRunner(t, stubCode, opts = {}) {
  const dir = await mkdtemp(join(tmpdir(), "agent-runner-test-"));
  const runtimePath = join(dir, "stub-runtime.mjs");
  const tempRoot = join(dir, "runs");
  await writeFile(runtimePath, stubCode, "utf8");
  const service = await createAgentServer({
    token: TEST_TOKEN,
    nodeBinary: opts.nodeBinary,
    runtimePath: opts.runtimePath ?? runtimePath,
    tempRoot,
    maxSessions: opts.maxSessions ?? 2,
    sessionCap: opts.sessionCap ?? 4,
    maxQueue: opts.maxQueue ?? 2,
    waitTimeout: opts.waitTimeout ?? 5000,
    killGrace: opts.killGrace ?? 200,
    stderrWriter: opts.stderrWriter,
  });
  await new Promise(resolve => service.server.listen(0, "127.0.0.1", resolve));
  const { port } = service.server.address();
  const baseURL = `http://127.0.0.1:${port}`;
  t.after(async () => {
    await service.close();
    await rm(dir, { recursive: true, force: true });
  });
  return { baseURL, service, tempRoot };
}

test("鉴权、健康检查、已删除 PUT /v1/limit 返回 404 与流式 NDJSON 执行", async t => {
  const stub = `
    let raw = "";
    for await (const chunk of process.stdin) raw += chunk;
    const req = JSON.parse(raw);
    process.stdout.write(JSON.stringify({ type: "ready", runId: req.runId }) + "\\n");
    process.stdout.write(JSON.stringify({ type: "settled" }) + "\\n");
  `;
  const { baseURL } = await startTestRunner(t, stub);

  const healthRes = await fetch(`${baseURL}/healthz`);
  assert.equal(healthRes.status, 200);
  const health = await healthRes.json();
  assert.equal(health.ok, true);
  assert.equal(health.limit, 2);
  assert.equal(health.sessionCap, 4);

  const unauthRes = await fetch(`${baseURL}/v1/runs`, { method: "POST", body: "{}" });
  assert.equal(unauthRes.status, 401);

  // 零调用死接口 PUT /v1/limit 已移除，必须返回 404。
  const limitRes = await fetch(`${baseURL}/v1/limit`, {
    method: "PUT",
    headers: { authorization: `Bearer ${TEST_TOKEN}`, "content-type": "application/json" },
    body: JSON.stringify({ maxSessions: 4 }),
  });
  assert.equal(limitRes.status, 404);

  const runRes = await fetch(`${baseURL}/v1/runs`, {
    method: "POST",
    headers: { authorization: `Bearer ${TEST_TOKEN}`, "content-type": "application/json" },
    body: JSON.stringify({ runId: "run-1" }),
  });
  assert.equal(runRes.status, 200);
  const lines = (await runRes.text()).trim().split("\n").map(line => JSON.parse(line));
  assert.equal(lines.length, 2);
  assert.equal(lines[0].type, "ready");
  assert.equal(lines[0].runId, "run-1");
  assert.equal(lines[1].type, "settled");
});

test("POST /v1/runs/:id/cancel 触发优雅 SIGTERM 并完整保留末行快照至 stdout EOF", async t => {
  const gracefulStub = `
    import fs from "node:fs";
    let raw = "";
    for await (const chunk of process.stdin) raw += chunk;
    const req = JSON.parse(raw);
    process.on("SIGTERM", () => {
      fs.writeSync(1, JSON.stringify({ type: "session_snapshot", sessionJsonl: "final-snapshot-" + req.runId }) + "\\n");
      fs.writeSync(1, JSON.stringify({ type: "runtime_error", code: "cancelled", message: "graceful cancel" }) + "\\n");
      process.exit(0);
    });
    fs.writeSync(1, JSON.stringify({ type: "ready", runId: req.runId }) + "\\n");
    setInterval(() => {}, 1000);
  `;
  const { baseURL, tempRoot } = await startTestRunner(t, gracefulStub, { killGrace: 2000 });
  const headers = { authorization: `Bearer ${TEST_TOKEN}`, "content-type": "application/json" };

  // 未鉴权调用取消接口必须返回 401。
  const unauthCancel = await fetch(`${baseURL}/v1/runs/run-graceful/cancel`, { method: "POST" });
  assert.equal(unauthCancel.status, 401);

  const runRes = await fetch(`${baseURL}/v1/runs`, {
    method: "POST",
    headers,
    body: JSON.stringify({ runId: "run-graceful" }),
  });
  assert.equal(runRes.status, 200);

  const reader = runRes.body.getReader();
  const decoder = new TextDecoder();
  let buffered = "";
  const lines = [];
  const readUntil = async predicate => {
    while (!predicate()) {
      const { value, done } = await reader.read();
      if (done) break;
      buffered += decoder.decode(value, { stream: true });
      while (buffered.includes("\n")) {
        const idx = buffered.indexOf("\n");
        const line = buffered.slice(0, idx).trim();
        buffered = buffered.slice(idx + 1);
        if (line) lines.push(JSON.parse(line));
      }
    }
  };

  await readUntil(() => lines.some(l => l.type === "ready"));

  const cancelRes = await fetch(`${baseURL}/v1/runs/run-graceful/cancel`, {
    method: "POST",
    headers: { authorization: `Bearer ${TEST_TOKEN}` },
  });
  assert.equal(cancelRes.status, 200);
  const cancelBody = await cancelRes.json();
  assert.deepEqual(cancelBody, { ok: true, cancelled: true, runId: "run-graceful" });

  await readUntil(() => false);
  assert.equal(lines.length, 3);
  assert.equal(lines[0].type, "ready");
  assert.equal(lines[1].type, "session_snapshot");
  assert.equal(lines[1].sessionJsonl, "final-snapshot-run-graceful");
  assert.equal(lines[2].type, "runtime_error");
  assert.equal(lines[2].code, "cancelled");
  assert.deepEqual(await readdir(tempRoot), []);

  // 已结束 Run 再次取消返回 cancelled: false（幂等）。
  const secondCancel = await fetch(`${baseURL}/v1/runs/run-graceful/cancel`, {
    method: "POST",
    headers: { authorization: `Bearer ${TEST_TOKEN}` },
  });
  assert.equal(secondCancel.status, 200);
  assert.deepEqual(await secondCancel.json(), { ok: true, cancelled: false, runId: "run-graceful" });
});

test("isMainEntry 通过 realpathSync 正确识别软链接启动入口", async t => {
  const dir = await mkdtemp(join(tmpdir(), "agent-runner-symlink-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const target = join(dir, "server.mjs");
  const link = join(dir, "server-link.mjs");
  await writeFile(target, "// stub\n", "utf8");
  await symlink(target, link);

  assert.equal(isMainEntry(link, target), true);
  assert.equal(isMainEntry(target, target), true);
  assert.equal(isMainEntry("", target), false);
});

test("并发槽位满载时排队，超过队列上限返回 429 与 Retry-After", async t => {
  const stub = `
    let raw = "";
    for await (const chunk of process.stdin) raw += chunk;
    await new Promise(resolve => setTimeout(resolve, 250));
    process.stdout.write(JSON.stringify({ type: "settled" }) + "\\n");
  `;
  const { baseURL } = await startTestRunner(t, stub, { maxSessions: 1, maxQueue: 1 });
  const headers = { authorization: `Bearer ${TEST_TOKEN}`, "content-type": "application/json" };

  const req1 = fetch(`${baseURL}/v1/runs`, { method: "POST", headers, body: JSON.stringify({ runId: "r1" }) });
  const req2 = fetch(`${baseURL}/v1/runs`, { method: "POST", headers, body: JSON.stringify({ runId: "r2" }) });
  await new Promise(resolve => setTimeout(resolve, 30));
  const req3 = await fetch(`${baseURL}/v1/runs`, { method: "POST", headers, body: JSON.stringify({ runId: "r3" }) });

  assert.equal(req3.status, 429);
  assert.equal(req3.headers.get("retry-after"), "5");

  const [res1, res2] = await Promise.all([req1, req2]);
  assert.equal(res1.status, 200);
  assert.equal(res2.status, 200);
});

test("spawn ENOENT 时 child.pid 为空不挂起、释放并发槽位并立即清理临时目录", async t => {
  const { baseURL, tempRoot } = await startTestRunner(t, "", {
    nodeBinary: "/nonexistent/agent-runner-node-binary",
    maxSessions: 1,
  });
  const headers = { authorization: `Bearer ${TEST_TOKEN}`, "content-type": "application/json" };

  const res = await fetch(`${baseURL}/v1/runs`, {
    method: "POST",
    headers,
    body: JSON.stringify({ runId: "run-enoent" }),
    signal: AbortSignal.timeout(3000),
  });
  assert.equal(res.status, 500);
  const payload = await res.json();
  assert.match(String(payload.error || ""), /ENOENT|spawn/i);

  const health = await (await fetch(`${baseURL}/healthz`)).json();
  assert.equal(health.active, 0, "spawn 失败后必须立即释放并发槽位");

  const leftovers = await readdir(tempRoot);
  assert.deepEqual(leftovers, [], "spawn 失败后必须立即清理临时目录");
});

test("普通输出正文包含 runtime_error 子串不得掩盖真实进程崩溃", async t => {
  const crashStub = `
    let raw = "";
    for await (const chunk of process.stdin) raw += chunk;
    process.stdout.write(JSON.stringify({ type: "pi_event", event: { text: '正文偶含 "runtime_error" 与 "bridge_error"' } }) + "\\n");
    process.exit(2);
  `;
  const { baseURL, tempRoot } = await startTestRunner(t, crashStub);
  const headers = { authorization: `Bearer ${TEST_TOKEN}`, "content-type": "application/json" };
  const res = await fetch(`${baseURL}/v1/runs`, {
    method: "POST",
    headers,
    body: JSON.stringify({ runId: "run-crash" }),
  });
  assert.equal(res.status, 200);
  const lines = (await res.text()).trim().split("\n").map(line => JSON.parse(line));
  assert.equal(lines.length, 2);
  assert.equal(lines[0].type, "pi_event");
  assert.equal(lines[1].type, "runtime_error");
  assert.equal(lines[1].code, "runner_error");
  assert.match(lines[1].message, /with code 2/);
  assert.deepEqual(await readdir(tempRoot), []);

  // 若子进程已输出真实顶层 runtime_error，退出码非零时不重复追加 runner_error。
  const explicitErrStub = `
    let raw = "";
    for await (const chunk of process.stdin) raw += chunk;
    process.stdout.write(JSON.stringify({ type: "runtime_error", code: "model_error", message: "boom" }) + "\\n");
    process.exit(1);
  `;
  const second = await startTestRunner(t, explicitErrStub);
  const res2 = await fetch(`${second.baseURL}/v1/runs`, {
    method: "POST",
    headers,
    body: JSON.stringify({ runId: "run-explicit-err" }),
  });
  const lines2 = (await res2.text()).trim().split("\n").map(line => JSON.parse(line));
  assert.equal(lines2.length, 1);
  assert.equal(lines2[0].type, "runtime_error");
  assert.equal(lines2[0].code, "model_error");
});

test("POST /v1/runs 拒绝非对象 JSON 返回 400", async t => {
  const { baseURL } = await startTestRunner(t, `process.exit(0);`);
  const headers = { authorization: `Bearer ${TEST_TOKEN}`, "content-type": "application/json" };
  for (const invalidBody of ["null", "[]", "123", '"str"']) {
    const runRes = await fetch(`${baseURL}/v1/runs`, { method: "POST", headers, body: invalidBody });
    assert.equal(runRes.status, 400, `POST /v1/runs body=${invalidBody} should return 400`);
  }
});

test("RunDirectories.sweep 立即回收已死进程的孤儿目录并保留存活进程目录", async t => {
  const root = await mkdtemp(join(tmpdir(), "agent-orphan-test-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const dirs = new RunDirectories({ root, orphanTTL: 24 * 60 * 60 * 1000 });
  const deadDir = join(root, "run-dead123");
  await mkdir(deadDir, { mode: 0o700 });
  // 创建时间仅 1 秒前，但父进程与子进程均已不存在，应立即清理而非滞留 24h。
  await writeFile(join(deadDir, ".agent-run.json"), JSON.stringify({
    version: 1,
    parentPID: 99999999,
    childPID: 99999998,
    createdAt: Date.now() - 1000,
  }), { mode: 0o600 });

  const liveDir = join(root, "run-live123");
  await mkdir(liveDir, { mode: 0o700 });
  await writeFile(join(liveDir, ".agent-run.json"), JSON.stringify({
    version: 1,
    parentPID: process.pid,
    childPID: process.pid,
    createdAt: Date.now() - 1000,
  }), { mode: 0o600 });

  await dirs.initialize();
  t.after(() => dirs.close());
  const remaining = await readdir(root);
  assert.deepEqual(remaining, ["run-live123"]);
});

test("关停进入 shuttingDown 后 /healthz 立刻返回 503 且拒绝新 Run", async t => {
  const { baseURL, service } = await startTestRunner(t, `process.exit(0);`);

  const okRes = await fetch(`${baseURL}/healthz`);
  assert.equal(okRes.status, 200);
  assert.equal((await okRes.json()).ok, true);

  service.markShuttingDown();
  assert.equal(service.isShuttingDown(), true);

  const shuttingRes = await fetch(`${baseURL}/healthz`);
  assert.equal(shuttingRes.status, 503);
  assert.deepEqual(await shuttingRes.json(), { ok: false, shuttingDown: true });

  const runRes = await fetch(`${baseURL}/v1/runs`, {
    method: "POST",
    headers: { authorization: `Bearer ${TEST_TOKEN}`, "content-type": "application/json" },
    body: JSON.stringify({ runId: "run-during-shutdown" }),
  });
  assert.equal(runRes.status, 503);
});

test("真实进程收到 SIGTERM 进入关停收尾期间 /healthz 立刻返回 503 并优雅退出", async t => {
  const dir = await mkdtemp(join(tmpdir(), "agent-runner-sigterm-"));
  const runtimePath = join(dir, "slow-stop-runtime.mjs");
  // 收到 SIGTERM 后延迟 400ms 退出，留出稳定窗口给测试探测 /healthz 返回 503。
  await writeFile(runtimePath, `
    import fs from "node:fs";
    let raw = "";
    for await (const chunk of process.stdin) raw += chunk;
    process.on("SIGTERM", () => {
      setTimeout(() => process.exit(0), 400);
    });
    fs.writeSync(1, JSON.stringify({ type: "ready" }) + "\\n");
    setInterval(() => {}, 1000);
  `, "utf8");

  const proc = spawn(process.execPath, [join(HERE, "server.mjs")], {
    env: {
      ...process.env,
      PORT: "0",
      AGENT_RUNNER_TOKEN: TEST_TOKEN,
      AGENT_RUNNER_RUNTIME: runtimePath,
      AGENT_RUNNER_KILL_GRACE_SECONDS: "5",
    },
    stdio: ["ignore", "pipe", "pipe"],
  });
  let stderr = "";
  proc.stderr.on("data", chunk => { stderr += chunk.toString("utf8"); });
  t.after(async () => {
    if (proc.exitCode === null && proc.signalCode === null) {
      proc.kill("SIGKILL");
      await new Promise(resolve => proc.once("exit", resolve));
    }
    await rm(dir, { recursive: true, force: true });
  });

  const port = await new Promise((resolvePort, rejectPort) => {
    let stdout = "";
    const timer = setTimeout(() => rejectPort(new Error(`agent-runner 启动超时: ${stderr}`)), 5000);
    proc.stdout.on("data", chunk => {
      stdout += chunk.toString("utf8");
      const match = /AGENT_RUNNER_READY (\d+)/.exec(stdout);
      if (match) {
        clearTimeout(timer);
        resolvePort(Number(match[1]));
      }
    });
    proc.once("exit", (code, sig) => {
      clearTimeout(timer);
      rejectPort(new Error(`agent-runner 提前退出 code=${code} sig=${sig}: ${stderr}`));
    });
  });

  const baseURL = `http://127.0.0.1:${port}`;
  const runPromise = fetch(`${baseURL}/v1/runs`, {
    method: "POST",
    headers: { authorization: `Bearer ${TEST_TOKEN}`, "content-type": "application/json" },
    body: JSON.stringify({ runId: "run-sigterm" }),
  });
  const runRes = await runPromise;
  assert.equal(runRes.status, 200);
  const reader = runRes.body.getReader();
  const firstChunk = await reader.read();
  assert.equal(firstChunk.done, false);

  const exited = new Promise(resolveExit => proc.once("exit", (code, sig) => resolveExit({ code, sig })));
  proc.kill("SIGTERM");

  // 轮询探测：收尾期间 /healthz 必须立即返回 HTTP 503 与 { ok: false, shuttingDown: true }。
  let health503;
  for (let attempt = 0; attempt < 20; attempt++) {
    const res = await fetch(`${baseURL}/healthz`);
    if (res.status === 503) {
      health503 = await res.json();
      break;
    }
    await new Promise(resolve => setTimeout(resolve, 20));
  }
  assert.deepEqual(health503, { ok: false, shuttingDown: true });

  await reader.cancel().catch(() => {});
  const exitResult = await exited;
  assert.equal(exitResult.code, 0, `SIGTERM 后应以 0 优雅退出，stderr=${stderr}`);
});

test("畸形请求 URL 返回 400 且不触发 unhandledRejection", async t => {
  const { service } = await startTestRunner(t, `process.exit(0);`);
  const { port } = service.server.address();
  // 通过原始 TCP 发送畸形 request-target（http://[::1 触发 new URL 抛出 TypeError），验证服务端返回 400 且继续可用。
  const rawResponse = await new Promise((resolveRaw, rejectRaw) => {
    const socket = net.connect(port, "127.0.0.1", () => {
      socket.write("GET http://[::1 HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\n\r\n");
    });
    let data = "";
    socket.on("data", chunk => { data += chunk.toString("utf8"); });
    socket.on("end", () => resolveRaw(data));
    socket.on("error", rejectRaw);
  });
  assert.match(rawResponse, /^HTTP\/1\.1 400 /);
  assert.match(rawResponse.toLowerCase(), /connection:\s*close/);

  const healthRes = await fetch(`http://127.0.0.1:${port}/healthz`);
  assert.equal(healthRes.status, 200);
});

test("child.stdin 遇到 EPIPE 时不掐断 stdout，完整保留末行错误输出", async t => {
  const epipeStub = `
    import fs from "node:fs";
    // 不消费 stdin 直接写 stdout 后退出，配合大请求体在父进程写入 stdin 时触发 EPIPE。
    fs.writeSync(1, JSON.stringify({ type: "runtime_error", code: "early_exit", message: "bye" }) + "\\n");
    process.exit(0);
  `;
  const { baseURL } = await startTestRunner(t, epipeStub);
  const res = await fetch(`${baseURL}/v1/runs`, {
    method: "POST",
    headers: { authorization: `Bearer ${TEST_TOKEN}`, "content-type": "application/json" },
    body: JSON.stringify({ runId: "run-epipe", padding: "x".repeat(512 * 1024) }),
  });
  assert.equal(res.status, 200);
  const lines = (await res.text()).trim().split("\n").map(line => JSON.parse(line));
  assert.equal(lines.length, 1);
  assert.equal(lines[0].type, "runtime_error");
  assert.equal(lines[0].code, "early_exit");
});

test("stdout 未以换行结尾时 sendError 先补换行防 JSON 粘行，且 stderr 输出带 runId 的结构化 16KB 截断日志", async t => {
  const stderrLogs = [];
  const stub = `
    import fs from "node:fs";
    let raw = "";
    for await (const chunk of process.stdin) raw += chunk;
    fs.writeSync(2, "short stderr line\\n" + "E".repeat(20 * 1024) + "\\n");
    // 故意输出不含尾随换行的半行数据后非零退出，触发 sendError headersSent 分支。
    fs.writeSync(1, '{"type":"partial_without_newline"}');
    process.exit(3);
  `;
  const { baseURL } = await startTestRunner(t, stub, {
    stderrWriter: line => stderrLogs.push(line),
  });
  const res = await fetch(`${baseURL}/v1/runs`, {
    method: "POST",
    headers: { authorization: `Bearer ${TEST_TOKEN}`, "content-type": "application/json" },
    body: JSON.stringify({ runId: "run-newline-stderr" }),
  });
  assert.equal(res.status, 200);
  const rawBody = await res.text();
  const lines = rawBody.trim().split("\n").map(line => JSON.parse(line));
  assert.equal(lines.length, 2, `期望两行独立 JSON，实际输出: ${rawBody}`);
  assert.equal(lines[0].type, "partial_without_newline");
  assert.equal(lines[1].type, "runtime_error");
  assert.equal(lines[1].code, "runner_error");

  // 校验结构化 stderr 日志含 runId 且超 16KB 行被截断。
  const parsedLogs = stderrLogs.map(entry => JSON.parse(entry));
  assert.equal(parsedLogs.length, 2);
  assert.equal(parsedLogs[0].runId, "run-newline-stderr");
  assert.equal(parsedLogs[0].line, "short stderr line");
  assert.equal(parsedLogs[1].runId, "run-newline-stderr");
  assert.equal(parsedLogs[1].truncated, true);
  assert.ok(Buffer.byteLength(parsedLogs[1].line, "utf8") <= 16 * 1024 + 8);
});
