// 独立无状态 Agent Node 运行时服务
// 不连接数据库，不执行计费、审批或画布写入；仅托管单次 Run 的 Pi 子进程与流式 NDJSON 输出。

import { spawn } from "node:child_process";
import { timingSafeEqual } from "node:crypto";
import { existsSync, realpathSync } from "node:fs";
import { createServer } from "node:http";
import { dirname, resolve } from "node:path";
import { StringDecoder } from "node:string_decoder";
import { fileURLToPath } from "node:url";
import { RunDirectories } from "./run-directories.mjs";
import { AdmissionError, SessionAdmission } from "./session-admission.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const entryFile = fileURLToPath(import.meta.url);

const MAX_INSPECT_LINE_BYTES = 256 * 1024;
const MAX_STDERR_LINE_BYTES = 16 * 1024;
const CANCEL_PATH_RE = /^\/v1\/runs\/([^/]+)\/cancel$/;

function positiveInt(raw, fallback, max) {
  const parsed = Number(raw);
  if (!Number.isInteger(parsed) || parsed < 1) return fallback;
  return Math.min(parsed, max);
}

function isPlainObject(value) {
  return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

function isRuntimeErrorLine(rawLine) {
  const trimmed = rawLine.trim();
  if (!trimmed) return false;
  try {
    const parsed = JSON.parse(trimmed);
    return isPlainObject(parsed) && (parsed.type === "runtime_error" || parsed.type === "bridge_error");
  } catch {
    return false;
  }
}

function killChild(child, sig) {
  if (!child || !child.pid) return;
  if (process.platform !== "win32") {
    try {
      process.kill(-child.pid, sig);
      return;
    } catch (error) {
      if (error.code === "ESRCH") return;
    }
  }
  try {
    child.kill(sig);
  } catch (error) {
    if (error.code !== "ESRCH") throw error;
  }
}

function defaultRuntimePath() {
  const containerPath = "/app/agent-runtime/pi/agent-runtime.mjs";
  if (existsSync(containerPath)) return containerPath;
  return resolve(here, "../agent-runtime/pi/agent-runtime.mjs");
}

function readBody(request, limit, timeout, signal) {
  return new Promise((resolveBody, reject) => {
    const chunks = [];
    let size = 0;
    const finish = (error, body) => {
      clearTimeout(timer);
      request.off("data", data);
      request.off("end", end);
      request.off("error", failed);
      signal.removeEventListener("abort", abort);
      request.pause();
      if (error) reject(error);
      else resolveBody(body);
    };
    const data = chunk => {
      size += chunk.length;
      if (size > limit) finish(new AdmissionError(413, "Agent request body too large"));
      else chunks.push(chunk);
    };
    const end = () => finish(null, Buffer.concat(chunks));
    const failed = error => finish(error);
    const abort = () => finish(new AdmissionError(499, "Agent request cancelled"));
    const timer = setTimeout(() => finish(new AdmissionError(408, "Agent request body timed out")), timeout);
    if (signal.aborted) return abort();
    signal.addEventListener("abort", abort, { once: true });
    request.on("data", data);
    request.once("end", end);
    request.once("error", failed);
    request.resume();
  });
}

function sendError(response, error, needsNewline = false) {
  if (response.destroyed || response.writableEnded) return;
  if (response.headersSent) {
    const prefix = needsNewline ? "\n" : "";
    response.end(`${prefix}${JSON.stringify({ type: "runtime_error", code: "runner_error", message: error.message })}\n`);
    return;
  }
  response.writeHead(error.status || 500, {
    "content-type": "application/json",
    connection: "close",
    ...(error.status === 429 || error.status === 503 ? { "retry-after": "5" } : {}),
  });
  response.end(JSON.stringify({ error: error.message }));
}

// 将子进程 stderr 按行封装为带 runId 的结构化 JSON 日志，单行硬上限 16KB 防止大日志撑爆或跨 Run 串行。
function pipeStructuredStderr(stderrStream, runId, pid, writeLine = line => process.stderr.write(`${line}\n`)) {
  const decoder = new StringDecoder("utf8");
  let lineBuffer = "";
  let lineBytes = 0;
  let truncated = false;
  const emit = () => {
    if (!lineBuffer && !truncated) return;
    writeLine(JSON.stringify({
      level: "warn",
      source: "agent_runtime_stderr",
      runId: runId || "",
      pid: pid || 0,
      line: truncated ? `${lineBuffer}…` : lineBuffer,
      ...(truncated ? { truncated: true } : {}),
    }));
    lineBuffer = "";
    lineBytes = 0;
    truncated = false;
  };
  const appendSegment = segment => {
    if (!segment || truncated) return;
    const segBytes = Buffer.byteLength(segment, "utf8");
    if (lineBytes + segBytes <= MAX_STDERR_LINE_BYTES) {
      lineBuffer += segment;
      lineBytes += segBytes;
      return;
    }
    const remaining = MAX_STDERR_LINE_BYTES - lineBytes;
    if (remaining > 0) {
      // 按字节边界截断，避免切坏多字节 UTF-8 字符。
      const sliceBuf = Buffer.from(segment, "utf8").subarray(0, remaining);
      lineBuffer += new StringDecoder("utf8").write(sliceBuf);
      lineBytes = MAX_STDERR_LINE_BYTES;
    }
    truncated = true;
  };
  const consumeText = text => {
    let start = 0;
    while (start < text.length) {
      const idx = text.indexOf("\n", start);
      if (idx === -1) {
        appendSegment(text.slice(start));
        break;
      }
      const segment = text.slice(start, idx).replace(/\r$/, "");
      appendSegment(segment);
      emit();
      start = idx + 1;
    }
  };
  stderrStream.on("data", chunk => consumeText(decoder.write(chunk)));
  stderrStream.on("end", () => {
    consumeText(decoder.end());
    emit();
  });
}

export async function createAgentServer(options = {}) {
  const serviceToken = options.token ?? process.env.AGENT_RUNNER_TOKEN ?? "";
  if (serviceToken.length < 32) {
    throw new Error("AGENT_RUNNER_TOKEN must contain at least 32 characters");
  }
  const nodeBinary = options.nodeBinary ?? process.execPath;
  const runtimePath = options.runtimePath ?? process.env.AGENT_RUNNER_RUNTIME ?? defaultRuntimePath();
  const memoryMB = positiveInt(options.memoryMB ?? process.env.AGENT_RUNNER_NODE_MEMORY_MB ?? process.env.NODE_MAX_OLD_SPACE_SIZE, 512, 8192);
  const sessionCap = Number(options.sessionCap ?? process.env.AGENT_RUNNER_SESSION_CAP ?? 64);
  if (!Number.isInteger(sessionCap) || sessionCap < 1 || sessionCap > 64) {
    throw new Error("AGENT_RUNNER_SESSION_CAP must be an integer from 1 to 64");
  }
  const bodyTimeout = options.bodyTimeout ?? positiveInt(process.env.AGENT_RUNNER_BODY_TIMEOUT_SECONDS, 30, 300) * 1000;
  const killGrace = options.killGrace ?? positiveInt(process.env.AGENT_RUNNER_KILL_GRACE_SECONDS, 5, 60) * 1000;
  const directories = await new RunDirectories({
    root: options.tempRoot,
    orphanTTL: options.orphanTTL ?? positiveInt(process.env.AGENT_RUNNER_ORPHAN_TTL_SECONDS, 86400, 604800) * 1000,
  }).initialize();
  const gate = new SessionAdmission({
    limit: Math.min(positiveInt(options.maxSessions ?? process.env.AGENT_RUNNER_MAX_SESSIONS ?? process.env.MAX_CONCURRENT_SESSIONS, 8, 64), sessionCap),
    maxQueue: positiveInt(options.maxQueue ?? process.env.AGENT_RUNNER_MAX_QUEUE, 64, 1024),
    waitTimeout: options.waitTimeout ?? positiveInt(process.env.AGENT_RUNNER_QUEUE_TIMEOUT_SECONDS, 60, 600) * 1000,
  });
  const requests = new Set();
  const cleanups = new Set();
  // 记录按 runId 索引的活跃子进程句柄，供 POST /v1/runs/:id/cancel 触发优雅 SIGTERM 保末行快照。
  const activeRuns = new Map();
  // 关停标志：收到 SIGTERM/SIGINT 或调用 close() 后立即置 true，使 /healthz 立刻返回 503 便于 LB 摘流。
  let shuttingDown = false;
  const markShuttingDown = () => {
    if (shuttingDown) return;
    shuttingDown = true;
    gate.close();
  };
  const authorized = request => {
    const actual = Buffer.from(request.headers.authorization || "");
    const expected = Buffer.from(`Bearer ${serviceToken}`);
    return actual.length === expected.length && timingSafeEqual(actual, expected);
  };

  async function execute(body, runId, response, signal, streamState) {
    if (runId && activeRuns.has(runId)) {
      throw new AdmissionError(409, "Agent run is already active");
    }
    const directory = await directories.create();
    let child;
    let killTimer;
    let exited;
    let gracefulCancelled = false;
    const signalChildGracefully = () => {
      if (!child || !child.pid || child.exitCode !== null || child.signalCode !== null) return;
      killChild(child, "SIGTERM");
      killTimer ||= setTimeout(() => killChild(child, "SIGKILL"), killGrace);
      killTimer.unref();
    };
    const activeEntry = {
      // 显式取消只对子进程组发 SIGTERM 并启动 SIGKILL 宽限期，不掐断 response 流，确保末行快照/错误完整刷出至 stdout EOF。
      cancelGraceful: () => {
        if (gracefulCancelled) return;
        gracefulCancelled = true;
        signalChildGracefully();
      },
    };
    if (runId) activeRuns.set(runId, activeEntry);
    try {
      if (signal.aborted) throw new AdmissionError(499, "Agent request cancelled");
      if (gracefulCancelled) throw new AdmissionError(499, "Agent request cancelled");
      child = spawn(nodeBinary, [`--max-old-space-size=${memoryMB}`, runtimePath], {
        cwd: directory.work,
        detached: process.platform !== "win32",
        env: {
          PATH: process.env.PATH || "/usr/local/bin:/usr/bin:/bin",
          NODE_ENV: "production",
          PI_OFFLINE: "1",
          PI_AGENT_DIR: directory.agent,
          AGENT_RUN_DIR: directory.path,
          HOME: directory.home,
          TMPDIR: directory.tmp,
          TEMP: directory.tmp,
          TMP: directory.tmp,
        },
        stdio: ["pipe", "pipe", "pipe"],
      });
      let childError;
      child.on("error", error => { childError ||= error; });
      // 同时监听 close 与 error，避免 spawn ENOENT（child.pid 为空）时 Promise 永不 settle。
      exited = new Promise(resolveExit => {
        let settled = false;
        const done = result => {
          if (settled) return;
          settled = true;
          resolveExit(result);
        };
        child.once("close", (code, exitSignal) => done({ code, exitSignal }));
        child.once("error", error => done({ code: null, exitSignal: null, error }));
      });
      // 先等待 spawn 成功或失败，再发 200 头与进入流式管道，避免 ENOENT 发出虚假 200 或挂起。
      await new Promise((resolveSpawn, rejectSpawn) => {
        child.once("spawn", () => resolveSpawn());
        child.once("error", error => rejectSpawn(error));
      });

      const stop = () => {
        // 慢客户端断连时解除 stdout 管道并排空，避免子进程阻塞在写管道无法退出。
        child.stdout.unpipe(response);
        child.stdout.resume();
        signalChildGracefully();
      };
      signal.addEventListener("abort", stop, { once: true });
      let sawRuntimeError = false;
      let lineBuffer = "";
      let lineOversized = false;
      const stdoutDecoder = new StringDecoder("utf8");
      const consumeStdoutText = text => {
        let start = 0;
        while (start < text.length) {
          const newlineIdx = text.indexOf("\n", start);
          if (newlineIdx === -1) {
            if (!lineOversized) {
              const rest = text.slice(start);
              if (lineBuffer.length + rest.length > MAX_INSPECT_LINE_BYTES) {
                lineBuffer = "";
                lineOversized = true;
              } else {
                lineBuffer += rest;
              }
            }
            break;
          }
          if (!lineOversized) {
            const segment = text.slice(start, newlineIdx);
            if (lineBuffer.length + segment.length <= MAX_INSPECT_LINE_BYTES) {
              sawRuntimeError ||= isRuntimeErrorLine(lineBuffer + segment);
            }
          }
          lineBuffer = "";
          lineOversized = false;
          start = newlineIdx + 1;
        }
      };
      // 子进程提前退出或取消时 stdin 可能产生 EPIPE / ERR_STREAM_DESTROYED；
      // 此时不得调用 stop() / unpipe(response)，以保证 stdout 吐完末行快照或真实错误。
      child.stdin.on("error", error => {
        if (gracefulCancelled || signal.aborted || error?.code === "EPIPE" || error?.code === "ERR_STREAM_DESTROYED") {
          return;
        }
        childError ||= error;
        stop();
      });
      try {
        if (child.pid) await directory.childStarted(child.pid);
        if (signal.aborted) stop();
        if (!response.destroyed) {
          response.writeHead(200, { "content-type": "application/x-ndjson" });
          response.flushHeaders();
        }
        // 逐行精确解析 NDJSON 顶层 type，并使用 StringDecoder("utf8") 维护尾随换行状态防止后续错误 JSON 粘行。
        child.stdout.on("data", chunk => {
          const text = stdoutDecoder.write(chunk);
          if (text.length > 0) {
            streamState.needsNewline = !text.endsWith("\n");
          }
          consumeStdoutText(text);
        });
        child.stdout.on("end", () => {
          const tail = stdoutDecoder.end();
          if (tail.length > 0) {
            streamState.needsNewline = !tail.endsWith("\n");
            consumeStdoutText(tail);
          }
          if (!lineOversized && lineBuffer) {
            sawRuntimeError ||= isRuntimeErrorLine(lineBuffer);
          }
          lineBuffer = "";
          lineOversized = false;
        });
        child.stdout.pipe(response, { end: false });
        pipeStructuredStderr(child.stderr, runId, child.pid, options.stderrWriter);
        child.stdin.end(body);
        if (gracefulCancelled) signalChildGracefully();
        const result = await exited;
        if (childError || result.error) throw (childError || result.error);
        if (result.code !== 0 && !signal.aborted && !gracefulCancelled && !sawRuntimeError) {
          throw new Error(`Agent runtime exited ${result.exitSignal || `with code ${result.code}`}`);
        }
        // 在结束 HTTP 响应流之前先回收临时目录与活跃登记，确保客户端读到 EOF 时服务端清理已完成。
        if (runId && activeRuns.get(runId) === activeEntry) {
          activeRuns.delete(runId);
        }
        await directory.cleanup();
        if (!response.destroyed) response.end();
      } finally {
        signal.removeEventListener("abort", stop);
      }
    } finally {
      if (runId && activeRuns.get(runId) === activeEntry) {
        activeRuns.delete(runId);
      }
      // 仅对实际派生出 pid 的存活子进程执行强杀与等待，避免 ENOENT（child.pid 为空）永久挂起。
      if (child && child.pid && child.exitCode === null && child.signalCode === null) {
        child.stdout?.unpipe(response);
        child.stdout?.resume();
        child.stderr?.resume();
        killChild(child, "SIGKILL");
        if (exited) await exited;
      }
      clearTimeout(killTimer);
      child?.stdin?.destroy();
      child?.stdout?.destroy();
      child?.stderr?.destroy();
      await directory.cleanup();
    }
  }

  const server = createServer(async (request, response) => {
    try {
      request.pause();
      let pathname;
      try {
        pathname = new URL(request.url || "/", "http://127.0.0.1").pathname;
      } catch {
        sendError(response, new AdmissionError(400, "invalid request url"));
        return;
      }
      if (request.method === "GET" && pathname === "/healthz") {
        if (shuttingDown || gate.closed) {
          response.writeHead(503, {
            "content-type": "application/json",
            connection: "close",
          });
          response.end(JSON.stringify({ ok: false, shuttingDown: true }));
          return;
        }
        response.writeHead(200, { "content-type": "application/json" });
        response.end(JSON.stringify({
          ok: true,
          active: gate.active,
          limit: gate.limit,
          sessionCap,
          queued: gate.waiters.length,
          queueLimit: gate.maxQueue,
        }));
        return;
      }
      if (!authorized(request)) {
        sendError(response, new AdmissionError(401, "unauthorized"));
        return;
      }
      const cancelMatch = request.method === "POST" ? CANCEL_PATH_RE.exec(pathname) : null;
      if (cancelMatch) {
        let targetRunId = "";
        try {
          targetRunId = decodeURIComponent(cancelMatch[1]).trim();
        } catch {
          sendError(response, new AdmissionError(400, "invalid runId"));
          return;
        }
        if (!targetRunId) {
          sendError(response, new AdmissionError(400, "invalid runId"));
          return;
        }
        const active = activeRuns.get(targetRunId);
        if (active) {
          active.cancelGraceful();
        }
        response.writeHead(200, { "content-type": "application/json" });
        response.end(JSON.stringify({ ok: true, cancelled: Boolean(active), runId: targetRunId }));
        return;
      }

      const controller = new AbortController();
      requests.add(controller);
      const abort = () => controller.abort();
      response.once("close", abort);
      const streamState = { needsNewline: false };
      let release;
      try {
        if (request.method !== "POST" || pathname !== "/v1/runs") {
          throw new AdmissionError(404, "not found");
        }
        // 排队阶段不读取 32 MiB 请求体，仅保持有界 HTTP 流暂停。
        release = await gate.acquire(controller.signal);
        const body = await readBody(request, 32 * 1024 * 1024, bodyTimeout, controller.signal);
        const parsedRunRequest = JSON.parse(body.toString("utf8"));
        if (!isPlainObject(parsedRunRequest)) {
          throw new AdmissionError(400, "invalid JSON request");
        }
        const runId = typeof parsedRunRequest.runId === "string" ? parsedRunRequest.runId.trim() : "";
        const execution = execute(body, runId, response, controller.signal, streamState);
        cleanups.add(execution);
        try {
          await execution;
        } finally {
          cleanups.delete(execution);
        }
      } catch (error) {
        sendError(response, error instanceof SyntaxError ? new AdmissionError(400, "invalid JSON request") : error, streamState.needsNewline);
        if (!(error instanceof AdmissionError) && !(error instanceof SyntaxError) && !controller.signal.aborted) {
          console.error("Agent request failed", error);
        }
      } finally {
        release?.();
        response.off("close", abort);
        requests.delete(controller);
      }
    } catch (error) {
      // 最外层兜底，防止任意未捕获异常转化为 unhandledRejection 打崩整个 runner 进程。
      sendError(response, error instanceof Error ? error : new Error(String(error)));
      console.error("Agent runner unhandled request error", error);
    }
  });
  server.requestTimeout = 0;
  server.headersTimeout = 10000;
  server.keepAliveTimeout = 5000;
  server.maxConnections = 1200;
  server.timeout = 0;

  let closing;
  const close = () => closing ||= (async () => {
    markShuttingDown();
    directories.close();
    for (const controller of requests) controller.abort();
    // 先释放空闲连接并等待活跃 Run 回收；期间 /healthz 持续返回 503 供 LB 摘流，避免立刻 reset 正在探活的连接。
    server.closeIdleConnections?.();
    await Promise.allSettled([...cleanups]);
    server.closeAllConnections();
    await new Promise(resolveClose => server.close(resolveClose));
  })();
  return { server, close, markShuttingDown, isShuttingDown: () => shuttingDown, gate, directories, killGrace };
}

/** 通过 realpathSync 解析软链接判断当前脚本是否作为主入口执行，避免软链接发布时静默退出 0。 */
export function isMainEntry(argv1 = process.argv[1], currentFile = entryFile) {
  if (!argv1) return false;
  try {
    return realpathSync(argv1) === realpathSync(currentFile);
  } catch {
    return resolve(argv1) === currentFile;
  }
}

if (isMainEntry()) {
  try {
    const service = await createAgentServer();
    service.server.listen(Number(process.env.PORT || 8081), "0.0.0.0", () => {
      console.log(`AGENT_RUNNER_READY ${service.server.address().port}`);
    });
    const shutdown = (exitCode, reason, err) => {
      if (err !== undefined) {
        console.error(`Agent runner fatal ${reason}`, err);
      }
      if (service.isShuttingDown()) return;
      // 收到 SIGTERM/SIGINT 立即置 shuttingDown=true 并关闭准入，使 /healthz 立刻返回 503 便于 LB 摘流。
      service.markShuttingDown();
      process.exitCode = exitCode;
      const forceTimer = setTimeout(() => {
        process.exit(exitCode);
      }, Math.max(15_000, service.killGrace + 5_000));
      forceTimer.unref();
      service.close().then(
        () => {
          clearTimeout(forceTimer);
          process.exit(exitCode);
        },
        error => {
          clearTimeout(forceTimer);
          console.error("Agent runner shutdown failed", error);
          process.exit(1);
        },
      );
    };
    for (const signal of ["SIGTERM", "SIGINT"]) {
      process.once(signal, () => shutdown(0, signal));
    }
    process.on("uncaughtException", error => shutdown(1, "uncaughtException", error));
    process.on("unhandledRejection", reason => shutdown(1, "unhandledRejection", reason));
  } catch (error) {
    console.error(error.message);
    process.exitCode = 1;
  }
}
