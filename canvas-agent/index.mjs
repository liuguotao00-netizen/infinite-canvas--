#!/usr/bin/env node
import http from "node:http";
import https from "node:https";
import { execFile, execFileSync } from "node:child_process";
import { createWriteStream, existsSync, readFileSync, realpathSync } from "node:fs";
import { chmod, lstat, mkdir, mkdtemp, readdir, readFile, rename, rm, stat, writeFile } from "node:fs/promises";
import { dirname, join, resolve } from "node:path";
import { homedir, tmpdir } from "node:os";
import { fileURLToPath } from "node:url";
import { createHash, randomBytes, randomUUID, timingSafeEqual } from "node:crypto";
import { pipeline } from "node:stream/promises";
import { Transform } from "node:stream";
import net from "node:net";
import { lookup } from "node:dns/promises";
import { promisify } from "node:util";
import { CodexClient } from "./codex.mjs";

const entry = fileURLToPath(import.meta.url);
const configPath = resolve(homedir(), ".mfncanvas", "codex-agent.json");
const MAX_ORIGINS = 32;
const CONFIG_SAVE_DEBOUNCE_MS = 100;
const MAX_SESSIONS = 32;
const SESSION_IDLE_TTL_MS = 30 * 60_000;
const MAX_VIDEO_ANALYSES_PER_SESSION = 32;
const SESSION_SWEEP_INTERVAL_MS = 60_000;
const BOOTSTRAP_TICKET_TTL_MS = 30_000;
const MAX_BOOTSTRAP_TICKETS = 16;
const FFMPEG_DOWNLOAD_TIMEOUT_MS = 60_000;
const ORPHAN_VIDEO_MIN_AGE_MS = 20 * 60_000;
const BOOTSTRAP_PATH_RE = /^\/bootstrap\/([a-f0-9]{64})$/;

/** 规范化并校验允许的 HTTP(S) Origin，拒绝 null、带路径/凭据或非 HTTP(S) 来源。 */
export function normalizeOrigin(raw) {
    if (typeof raw !== "string") return null;
    const trimmed = raw.trim();
    if (!trimmed || trimmed === "null") return null;
    if (!URL.canParse(trimmed)) return null;
    const parsed = new URL(trimmed);
    if (!["http:", "https:"].includes(parsed.protocol)) return null;
    if (parsed.username || parsed.password) return null;
    if (parsed.origin !== trimmed) return null;
    return parsed.origin;
}

/** 校验并提取 CLI 传入的全部 --origin 参数（支持 --origin <url> 与 --origin=<url>）。 */
export function parseCliOrigins(argv = process.argv.slice(2)) {
    const origins = [];
    if (!Array.isArray(argv)) return origins;
    for (let i = 0; i < argv.length; i += 1) {
        const arg = argv[i];
        let raw = null;
        if (arg === "--origin") {
            raw = argv[i + 1];
            i += 1;
        } else if (typeof arg === "string" && arg.startsWith("--origin=")) {
            raw = arg.slice("--origin=".length);
        } else {
            continue;
        }
        const normalized = normalizeOrigin(raw);
        if (!normalized) {
            throw new Error("无效的 --origin 参数：" + String(raw ?? ""));
        }
        origins.push(normalized);
    }
    return origins;
}

/** 维护有界允许 Origin 集合（上限默认 32），优先保留显式配置源并按 FIFO 淘汰动态源。 */
export function createOriginStore({ explicitOrigins = [], savedOrigins = [], maxOrigins = MAX_ORIGINS, onChange } = {}) {
    const explicit = new Set();
    const stored = new Set();
    const limit = Math.max(1, maxOrigins);

    for (const item of explicitOrigins) {
        const normalized = normalizeOrigin(item);
        if (normalized && explicit.size < limit) explicit.add(normalized);
    }
    for (const item of savedOrigins) {
        const normalized = normalizeOrigin(item);
        if (!normalized || explicit.has(normalized) || stored.has(normalized)) continue;
        if (explicit.size + stored.size >= limit) break;
        stored.add(normalized);
    }

    const isAllowed = (raw) => {
        const normalized = normalizeOrigin(raw);
        if (!normalized) return false;
        return explicit.has(normalized) || stored.has(normalized);
    };

    const add = (raw, { persist = true } = {}) => {
        const normalized = normalizeOrigin(raw);
        if (!normalized) return false;
        if (explicit.has(normalized) || stored.has(normalized)) return false;
        if (explicit.size >= limit) return false;
        while (explicit.size + stored.size >= limit) {
            const oldest = stored.values().next().value;
            if (!oldest) break;
            stored.delete(oldest);
        }
        stored.add(normalized);
        if (persist) onChange?.();
        return true;
    };

    const mergeExternal = (items) => {
        if (!Array.isArray(items)) return false;
        let changed = false;
        for (const item of items) {
            if (add(item, { persist: false })) changed = true;
        }
        return changed;
    };

    const list = () => [...explicit, ...stored];
    const size = () => explicit.size + stored.size;

    return { isAllowed, add, mergeExternal, list, size };
}

/** 创建异步防抖配置落盘器：绝不在请求热路径执行 writeFileSync，采用临时文件原子 rename。 */
export function createAsyncConfigPersister({ filePath, getSnapshot, debounceMs = CONFIG_SAVE_DEBOUNCE_MS }) {
    let timer = null;
    let writing = false;
    let dirty = false;
    let currentFlush = Promise.resolve();

    async function writeOnce() {
        const payload = JSON.stringify(getSnapshot(), null, 2) + "\n";
        await mkdir(dirname(filePath), { recursive: true });
        const temporary = `${filePath}.${process.pid}.${randomUUID()}.tmp`;
        try {
            await writeFile(temporary, payload, { mode: 0o600 });
            await rename(temporary, filePath);
        } catch (error) {
            await rm(temporary, { force: true }).catch(() => undefined);
            throw error;
        }
    }

    function flush() {
        if (timer) {
            clearTimeout(timer);
            timer = null;
        }
        dirty = true;
        if (writing) return currentFlush;
        writing = true;
        currentFlush = (async () => {
            try {
                while (dirty) {
                    dirty = false;
                    await writeOnce();
                }
            } finally {
                writing = false;
            }
        })();
        return currentFlush;
    }

    function schedule() {
        if (timer) clearTimeout(timer);
        timer = setTimeout(() => {
            timer = null;
            void flush().catch((error) => {
                console.error("Canvas Agent 异步保存配置失败：" + (error instanceof Error ? error.message : String(error)));
            });
        }, debounceMs);
        timer.unref?.();
    }

    function dispose() {
        if (timer) {
            clearTimeout(timer);
            timer = null;
        }
    }

    return { schedule, flush, dispose };
}

const readConfig = (file = configPath) => {
    try {
        return existsSync(file) ? JSON.parse(readFileSync(file, "utf8")) : null;
    } catch {
        return null;
    }
};
const methods = new Set(["model/list", "thread/start", "thread/resume", "thread/archive", "turn/start", "turn/interrupt", "bridge/stop"]);

// 本地连接 Token 使用常量时间比较，避免逐字符比较泄漏前缀信息。
export function tokenMatches(received, expected) {
    if (typeof received !== "string" || typeof expected !== "string" || expected.length === 0) return false;
    const left = Buffer.from(received, "utf8");
    const right = Buffer.from(expected, "utf8");
    if (left.length !== right.length) return false;
    return timingSafeEqual(left, right);
}

const videoTool = {
    name: "extract_video_frames",
    description: "读取当前画布视频节点的画面供你分析。首次调用必须传 newAnalysis: true 且不传 analysisId；后续续取和补查必须传回返回的 analysisId。同一任务总计最多 20 分钟。默认每 1 秒取一帧，需看表情、构图、字幕或短动作时传 detailed: true，每 0.5 秒取一帧。每次最多 90 张，nextStartMs 非空时从该位置继续。按帧的时间戳回答用户。",
    inputSchema: {
        type: "object",
        properties: {
            nodeId: { type: "string" }, analysisId: { type: "string" }, newAnalysis: { type: "boolean" }, detailed: { type: "boolean" }, startMs: { type: "number", minimum: 0 }, endMs: { type: "number", exclusiveMinimum: 0 },
        },
        required: ["nodeId"],
    },
};
const videoAnalysisTimeoutMs = 20 * 60_000;

/** 校验目标画布 URL（仅允许无凭据的 HTTP(S) /canvas/<id> 地址）。 */
export function parseCanvasTargetUrl(raw) {
    const target = URL.canParse(raw || "") ? new URL(raw) : null;
    if (!target || !["http:", "https:"].includes(target.protocol) || target.username || target.password || !/^\/canvas\/[^/]+\/?$/.test(target.pathname)) {
        throw new Error("请提供实际画布的 HTTP(S) 地址");
    }
    return target;
}

/**
 * 通过本机常驻 HTTP 服务签发一次性短命跳转链接打开原画布，
 * 避免将明文持久化 agentToken 拼入浏览器 CLI 命令行参数导致 ps aux 泄漏。
 */
export async function openCanvas(runtime, options = {}) {
    const argv = options.argv ?? process.argv;
    const fetchImpl = options.fetchImpl ?? fetch;
    const target = parseCanvasTargetUrl(argv[3]);
    const browser = argv[4];
    if (!["chrome", "edge", "firefox", "brave", "default"].includes(browser)) throw new Error("请指定原画布浏览器：chrome、edge、firefox、brave 或 default");
    // 通过本机 CLI 显式打开目标画布时，将其 Origin 写入持久化白名单供本地 HTTP 服务识别。
    if (runtime.originStore.add(target.origin, { persist: false })) {
        await runtime.persister.flush();
    }
    const response = await fetchImpl(runtime.endpoint + "/bootstrap", {
        method: "POST",
        headers: {
            "Content-Type": "application/json",
            "x-canvas-agent-token": runtime.token,
        },
        body: JSON.stringify({ targetUrl: target.href }),
        signal: AbortSignal.timeout(5_000),
    }).catch(() => {
        throw new Error("无法连接本地 Canvas Agent 服务，请先启动本地服务后再打开画布");
    });
    const payload = await response.json().catch(() => null);
    if (!response.ok || typeof payload?.bootstrapUrl !== "string" || !payload.bootstrapUrl) {
        throw new Error(payload?.error || "签发本地画布一次性连接链接失败");
    }
    let openImpl = options.openImpl;
    let apps = options.apps;
    if (!openImpl) {
        const openModule = await import("open");
        openImpl = openModule.default;
        apps = openModule.apps;
    }
    try {
        const appName = browser === "default" ? apps?.browser : apps?.[browser];
        await openImpl(payload.bootstrapUrl, { app: { name: appName, arguments: argv.slice(5) } });
    } catch (error) {
        throw new Error("打开浏览器失败，请检查原浏览器、配置和启动权限" + (error.code ? "：" + error.code : ""));
    }
    if (!options.silent) console.log("已请求浏览器打开原画布，等待 MCP 确认连接");
    return payload.bootstrapUrl;
}

function touchSession(session, now = Date.now()) {
    if (session) session.lastActivityAt = now;
}

function pruneVideoAnalyses(session, now = Date.now(), maxEntries = MAX_VIDEO_ANALYSES_PER_SESSION) {
    if (!session?.videoAnalyses) return;
    for (const [id, entry] of session.videoAnalyses.entries()) {
        if (!entry || typeof entry.deadline !== "number" || entry.deadline <= now) {
            session.videoAnalyses.delete(id);
        }
    }
    const limit = Math.max(0, maxEntries);
    while (session.videoAnalyses.size > limit) {
        const oldestKey = session.videoAnalyses.keys().next().value;
        if (oldestKey === undefined) break;
        session.videoAnalyses.delete(oldestKey);
    }
}

function pruneExpiredSessions(sessions, now = Date.now(), idleTtlMs = SESSION_IDLE_TTL_MS, maxVideoAnalyses = MAX_VIDEO_ANALYSES_PER_SESSION) {
    for (const session of [...sessions.values()]) {
        pruneVideoAnalyses(session, now, maxVideoAnalyses);
        if (session.toolsPending.size > 0) continue;
        const lastActivity = typeof session.lastActivityAt === "number" ? session.lastActivityAt : now;
        const expired = now - lastActivity >= idleTtlMs;
        if (expired || (!session.events && now - lastActivity >= Math.min(idleTtlMs, 60_000))) {
            closeSession(sessions, session);
        }
    }
}

function evictIdleSessionIfFull(sessions, maxSessions) {
    if (sessions.size < maxSessions) return true;
    let victim = null;
    for (const session of sessions.values()) {
        if (!session.events && session.toolsPending.size === 0) {
            if (!victim || (session.lastActivityAt ?? 0) < (victim.lastActivityAt ?? 0)) {
                victim = session;
            }
        }
    }
    if (!victim) return false;
    closeSession(sessions, victim);
    return sessions.size < maxSessions;
}

function pruneBootstrapTickets(tickets, now = Date.now(), maxTickets = MAX_BOOTSTRAP_TICKETS) {
    for (const [code, item] of tickets.entries()) {
        if (!item || item.expiresAt <= now) tickets.delete(code);
    }
    while (tickets.size > maxTickets) {
        const oldest = tickets.keys().next().value;
        if (oldest === undefined) break;
        tickets.delete(oldest);
    }
}

function findSession(sessions, clientId) {
    if (!clientId) {
        const connected = [...sessions.values()].filter((session) => session.events && session.canvasId);
        if (connected.length !== 1) throw new Error("请只连接一个画布，或为 MCP 设置 CANVAS_AGENT_CLIENT_ID");
        return connected[0];
    }
    const session = sessions.get(clientId);
    if (!session) throw new Error("画布尚未连接");
    return session;
}

function emit(session, event, data) {
    session.events?.write("event: " + event + "\ndata: " + JSON.stringify(data) + "\n\n");
}

function closeSession(sessions, session) {
    if (sessions.get(session.clientId) === session) sessions.delete(session.clientId);
    for (const pending of session.toolsPending.values()) {
        clearTimeout(pending.timer);
        pending.videoController?.abort();
        pending.reject(new Error("画布已断开，工具未完成"));
    }
    session.toolsPending.clear();
    session.videoAnalyses.clear();
    const events = session.events;
    session.events = undefined;
    session.codex?.close();
    events?.end();
}

function callTool(session, name, args, source, generation, res) {
    if (!session.events || !session.tools.some((tool) => tool.name === name)) throw new Error("画布未连接或工具不存在");
    if (source === "codex" && (generation !== session.codexGeneration || !session.codex || session.codex.stopped)) throw new Error("Codex 请求已停止");
    if (res.destroyed) throw new Error("画布工具请求已取消");
    let video;
    let timeout = 90_000;
    if (name === videoTool.name) {
        const input = args ?? {};
        const analysisId = typeof input.analysisId === "string" ? input.analysisId : "";
        if (typeof input.nodeId !== "string" || !input.nodeId) throw new Error("缺少视频节点标识");
        if (input.newAnalysis === true && analysisId) throw new Error("新的视频分析任务不能传 analysisId");
        if (input.newAnalysis !== true && !analysisId) throw new Error("首次调用请传 newAnalysis: true，后续调用请传 analysisId");
        video = { ...input };
        const now = Date.now();
        pruneVideoAnalyses(session, now, MAX_VIDEO_ANALYSES_PER_SESSION);
        if (input.newAnalysis === true) {
            pruneVideoAnalyses(session, now, MAX_VIDEO_ANALYSES_PER_SESSION - 1);
            video.analysisId = randomUUID();
            session.videoAnalyses.set(video.analysisId, { nodeId: input.nodeId, deadline: now + videoAnalysisTimeoutMs });
            timeout = videoAnalysisTimeoutMs;
        } else {
            const analysis = session.videoAnalyses.get(analysisId);
            if (!analysis || analysis.nodeId !== input.nodeId) throw new Error("视频分析任务不存在");
            timeout = analysis.deadline - now;
            if (timeout <= 0) {
                session.videoAnalyses.delete(analysisId);
                throw new Error("视频分析总计已超过 20 分钟");
            }
        }
    }
    const requestId = randomUUID();
    const cancel = (message) => {
        const pending = session.toolsPending.get(requestId);
        if (!pending) return;
        clearTimeout(pending.timer);
        session.toolsPending.delete(requestId);
        emit(session, "tool-cancel", { requestId });
        pending.videoController?.abort();
        pending.reject(new Error(message));
    };
    const onClose = () => { if (!res.writableEnded) cancel("画布工具请求已取消"); };
    res.once("close", onClose);
    return new Promise((resolve, reject) => {
        const timer = setTimeout(() => cancel(video ? "视频分析总计已超过 20 分钟" : "画布工具执行超时"), timeout);
        const videoController = video ? new AbortController() : undefined;
        session.toolsPending.set(requestId, { resolve, reject, timer, source, cancel, video, videoController });
        emit(session, "tool", { requestId, name, arguments: video ?? args, source, generation });
    }).finally(() => res.off("close", onClose));
}

async function runRpc(runtime, session, method, params = {}, generation) {
    if (!methods.has(method)) throw new Error("不支持的 Codex 方法");
    if (!session.events || !session.canvasId) throw new Error("请先连接画布并注册工具");
    if (!Number.isSafeInteger(generation) || generation < session.codexGeneration) throw new Error("Codex 请求已停止");
    if (generation > session.codexGeneration) {
        session.codexGeneration = generation;
        session.codex?.close();
    }
    if (method === "bridge/stop") return { ok: true };
    if (!session.codex || session.codex.stopped) session.codex = new CodexClient((event, data) => {
        if (data.method === "bridge/disconnected") {
            if (generation === session.codexGeneration) session.codexGeneration += 1;
            for (const pending of session.toolsPending.values()) if (pending.source === "codex") pending.cancel("Codex 请求已停止");
        }
        emit(session, event, { ...data, generation });
    });
    const codex = session.codex;
    await codex.ready;
    if (method === "thread/start" || method === "thread/resume") {
        params = {
            ...params,
            cwd: runtime.workspace,
            approvalPolicy: "on-request",
            sandbox: "workspace-write",
            config: { mcp_servers: { "mfncanvas": {
                command: process.execPath,
                args: [entry, "mcp"],
                default_tools_approval_mode: "approve",
                env: { CANVAS_AGENT_TOKEN: runtime.token, CANVAS_AGENT_PORT: String(runtime.port), CANVAS_AGENT_CLIENT_ID: session.clientId, CANVAS_AGENT_SOURCE: "codex", CANVAS_AGENT_CODEX_GENERATION: String(generation) },
                startup_timeout_sec: 20,
                tool_timeout_sec: 300,
            } } },
        };
    }
    if (method === "turn/start") {
        params = { ...params, approvalPolicy: "on-request", sandboxPolicy: { type: "workspaceWrite", networkAccess: false } };
    }
    return codex.request(method, params);
}

const assets = {
    "linux/x64": ["linux-x64", 3241368, "833f720dc27bd992edea8a377b4c8ceeff8f3fe966953a53c433b4e072454685"],
    "linux/arm64": ["linux-arm64", 2636688, "c7c73a0def478aafe37b120b2a091539a29f538c8539fadd484a5bf59d2b485c"],
    "win32/x64": ["windows-x64.exe", 2641920, "e9e5b6e2afd96b11b291139d0b60d077bdddcb64f218610a6ffeeb82c6ed0203"],
};
const sha256 = (data) => createHash("sha256").update(data).digest("hex");
const run = promisify(execFile);
const maxFrames = 90;
const maxFrameBytes = 512 * 1024;
const maxRemoteVideoBytes = 256 * 1024 * 1024;

function isPublicIPv4Bytes(a, b, c, _d) {
    if (a === 0 || a === 10 || a === 127) return false;
    if (a === 169 && b === 254) return false;
    if (a === 172 && b >= 16 && b <= 31) return false;
    if (a === 192 && b === 168) return false;
    if (a === 100 && b >= 64 && b <= 127) return false;
    if (a === 192 && b === 0 && (c === 0 || c === 2)) return false;
    if (a === 198 && (b === 18 || b === 19)) return false;
    if (a === 198 && b === 51 && c === 100) return false;
    if (a === 203 && b === 0 && c === 113) return false;
    if (a >= 224) return false;
    return true;
}

// 将合法 IPv6 文本（支持 :: 压缩、前导零、十六进制 IPv4-mapped 与混合点分 IPv4 尾段）精确解析为 16 字节数组。
function parseIPv6Bytes(raw) {
    if (!raw || raw.includes("%") || !net.isIPv6(raw)) return null;
    const halves = raw.split("::");
    if (halves.length > 2) return null;

    const parseSection = (section, allowTrailingIPv4) => {
        if (!section) return [];
        const parts = section.split(":");
        const groups = [];
        for (let i = 0; i < parts.length; i += 1) {
            const part = parts[i];
            if (part.includes(".")) {
                if (!allowTrailingIPv4 || i !== parts.length - 1 || !net.isIPv4(part)) return null;
                const octets = part.split(".").map(Number);
                groups.push((octets[0] << 8) | octets[1], (octets[2] << 8) | octets[3]);
            } else {
                if (!/^[0-9a-f]{1,4}$/.test(part)) return null;
                groups.push(parseInt(part, 16));
            }
        }
        return groups;
    };

    const left = parseSection(halves[0], halves.length === 1);
    const right = halves.length === 2 ? parseSection(halves[1], true) : [];
    if (left === null || right === null) return null;

    let groups;
    if (halves.length === 1) {
        if (left.length !== 8) return null;
        groups = left;
    } else {
        const missing = 8 - (left.length + right.length);
        if (missing < 1) return null;
        groups = [...left, ...new Array(missing).fill(0), ...right];
    }

    const bytes = new Uint8Array(16);
    for (let i = 0; i < 8; i += 1) {
        bytes[i * 2] = (groups[i] >> 8) & 0xff;
        bytes[i * 2 + 1] = groups[i] & 0xff;
    }
    return bytes;
}

function prefixEquals(bytes, expected) {
    for (let i = 0; i < expected.length; i += 1) {
        if (bytes[i] !== expected[i]) return false;
    }
    return true;
}

// 判断 IP 是否为公网可路由地址：拒绝回环、私网、链路本地、CGNAT、IPv4-mapped/compatible/translated、NAT64、6to4、Teredo、ULA、组播与保留段，降低本地 Agent 被网页诱导 SSRF 的风险。
export function isPublicVideoAddress(address) {
    const value = String(address || "").trim().toLowerCase().replace(/^\[|\]$/g, "");
    if (!value) return false;
    if (net.isIPv4(value)) {
        const [a, b, c, d] = value.split(".").map(Number);
        return isPublicIPv4Bytes(a, b, c, d);
    }
    const bytes = parseIPv6Bytes(value);
    if (!bytes) return false;

    // IPv4-mapped IPv6 ::ffff:0:0/96（含 ::ffff:7f00:1 与 ::ffff:127.0.0.1 等所有等价形式）按内嵌 IPv4 校验。
    if (prefixEquals(bytes, [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff])) {
        return isPublicIPv4Bytes(bytes[12], bytes[13], bytes[14], bytes[15]);
    }
    // ::/96（未指定 ::、回环 ::1 及已废弃 IPv4-compatible IPv6 如 ::7f00:1）一律拦截。
    if (prefixEquals(bytes, [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0])) return false;
    // IPv4-translated ::ffff:0:0:0/96。
    if (prefixEquals(bytes, [0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 0, 0])) return false;
    // NAT64 Well-Known 64:ff9b::/96 与 Local-Use 64:ff9b:1::/48。
    if (prefixEquals(bytes, [0, 0x64, 0xff, 0x9b, 0, 0, 0, 0, 0, 0, 0, 0])) return false;
    if (prefixEquals(bytes, [0, 0x64, 0xff, 0x9b, 0, 1])) return false;
    // Discard 100::/64。
    if (prefixEquals(bytes, [1, 0, 0, 0, 0, 0, 0, 0])) return false;
    // Teredo 2001::/32、Benchmarking 2001:2::/48、Documentation 2001:db8::/32。
    if (prefixEquals(bytes, [0x20, 0x01, 0x00, 0x00])) return false;
    if (prefixEquals(bytes, [0x20, 0x01, 0x00, 0x02, 0x00, 0x00])) return false;
    if (prefixEquals(bytes, [0x20, 0x01, 0x0d, 0xb8])) return false;
    // 6to4 2002::/16。
    if (bytes[0] === 0x20 && bytes[1] === 0x02) return false;
    // ULA fc00::/7。
    if ((bytes[0] & 0xfe) === 0xfc) return false;
    // Link-Local fe80::/10 与已废弃 Site-Local fec0::/10。
    if (bytes[0] === 0xfe && ((bytes[1] & 0xc0) === 0x80 || (bytes[1] & 0xc0) === 0xc0)) return false;
    // Multicast ff00::/8。
    if (bytes[0] === 0xff) return false;
    return true;
}

/** 语法与字面 IP 预检：禁止非 HTTP(S)、嵌入凭据、localhost 及私网字面 IP。 */
export function parseRemoteVideoURL(raw) {
    const url = new URL(raw);
    if (!["http:", "https:"].includes(url.protocol) || url.username || url.password) throw new Error("视频地址无效");
    const host = url.hostname.replace(/^\[|\]$/g, "").toLowerCase();
    if (!host || host === "localhost" || host.endsWith(".localhost")) throw new Error("视频地址无效");
    if (net.isIP(host) && !isPublicVideoAddress(host)) {
        throw new Error("视频地址不允许访问本机或内网地址");
    }
    return url;
}

/**
 * 构建绑定公网校验的自定义 DNS lookup 回调：
 * 在底层 TCP socket 建连瞬间执行唯一一次 DNS 解析，校验全部解析结果均为公网 IP 后直接将已验 IP 交给 socket，
 * 彻底根除先 lookup 再 fetch 的 TOCTOU DNS Rebinding SSRF 绕过。
 */
export function createPinnedPublicLookup(resolveDns = lookup) {
    return function pinnedPublicLookup(hostname, options, callback) {
        if (typeof options === "function") {
            callback = options;
            options = {};
        }
        const wantAll = Boolean(options && typeof options === "object" && options.all);
        const host = String(hostname || "").replace(/^\[|\]$/g, "").toLowerCase();
        if (!host || host === "localhost" || host.endsWith(".localhost")) {
            callback(new Error("视频地址无效"));
            return;
        }
        const literalFamily = net.isIP(host);
        if (literalFamily) {
            if (!isPublicVideoAddress(host)) {
                callback(new Error("视频地址不允许访问本机或内网地址"));
                return;
            }
            if (wantAll) callback(null, [{ address: host, family: literalFamily }]);
            else callback(null, host, literalFamily);
            return;
        }
        Promise.resolve(resolveDns(host, { all: true, verbatim: true }))
            .then((records) => {
                if (!Array.isArray(records) || records.length === 0) {
                    throw new Error("视频地址无法解析");
                }
                if (records.some((item) => !isPublicVideoAddress(item?.address))) {
                    throw new Error("视频地址不允许访问本机或内网地址");
                }
                const normalized = records.map((item) => ({
                    address: item.address,
                    family: item.family || net.isIP(item.address) || 4,
                }));
                if (wantAll) callback(null, normalized);
                else callback(null, normalized[0].address, normalized[0].family);
            })
            .catch((error) => callback(error));
    };
}

/**
 * 通过原生 http/https + 自定义 pinned lookup 发起远端视频下载请求：
 * - 不跟随 3xx 重定向；
 * - 建连前唯一一次 DNS 解析并钉住公网 IP，杜绝 DNS Rebinding；
 * - 校验 HTTP 200 与 Content-Length <= 256MB。
 */
export function openRemoteVideoStream(rawUrl, signal, { resolveDns = lookup, requestImpl } = {}) {
    const url = parseRemoteVideoURL(rawUrl);
    if (signal?.aborted) {
        return Promise.reject(signal.reason instanceof Error ? signal.reason : new DOMException("The operation was aborted", "AbortError"));
    }
    const pinnedLookup = createPinnedPublicLookup(resolveDns);
    const transport = requestImpl || (url.protocol === "https:" ? https.request : http.request);
    return new Promise((resolveStream, rejectStream) => {
        let settled = false;
        const finishError = (error) => {
            if (settled) return;
            settled = true;
            rejectStream(error);
        };
        const req = transport(url, {
            method: "GET",
            lookup: pinnedLookup,
            signal,
            headers: { "accept-encoding": "identity" },
        }, (response) => {
            const status = response.statusCode ?? 0;
            if (status !== 200) {
                response.resume();
                finishError(new Error("本机下载视频失败，HTTP " + status));
                return;
            }
            const declaredSize = Number(response.headers["content-length"]);
            if (Number.isFinite(declaredSize) && declaredSize > maxRemoteVideoBytes) {
                response.resume();
                req.destroy();
                finishError(new Error("视频文件超过 256MB 大小限制"));
                return;
            }
            if (!settled) {
                settled = true;
                resolveStream(response);
            }
        });
        req.on("error", (error) => finishError(error));
        req.end();
    });
}

function videoSizeLimiter() {
    let received = 0;
    return new Transform({
        transform(chunk, _encoding, callback) {
            received += chunk.length;
            if (received > maxRemoteVideoBytes) callback(new Error("视频文件超过 256MB 大小限制"));
            else callback(null, chunk);
        },
    });
}

function isProcessAlive(pid) {
    if (!Number.isSafeInteger(pid) || pid <= 0) return false;
    try {
        process.kill(pid, 0);
        return true;
    } catch (error) {
        return error?.code !== "ESRCH";
    }
}

/**
 * 启动期清扫残留孤儿 canvas-video-* 临时目录：
 * - 带 .owner.pid 且属主进程已退出时立即回收；
 * - 无 .owner.pid 的旧残留目录在超过 minAgeMs 后回收，避免误删并发处理中的目录。
 */
export async function cleanupOrphanVideoTempDirs({
    baseDir = tmpdir(),
    now = Date.now(),
    minAgeMs = ORPHAN_VIDEO_MIN_AGE_MS,
} = {}) {
    const entries = await readdir(baseDir, { withFileTypes: true }).catch(() => []);
    const removed = [];
    for (const entry of entries) {
        if (!entry.name.startsWith("canvas-video-") || !entry.isDirectory() || entry.isSymbolicLink()) continue;
        const dirPath = join(baseDir, entry.name);
        let dirInfo;
        try {
            dirInfo = await lstat(dirPath);
        } catch {
            continue;
        }
        if (!dirInfo.isDirectory() || dirInfo.isSymbolicLink()) continue;
        if (typeof process.getuid === "function" && dirInfo.uid !== process.getuid()) continue;
        let shouldRemove = false;
        const ownerFile = join(dirPath, ".owner.pid");
        try {
            const ownerInfo = await lstat(ownerFile);
            if (ownerInfo.isFile() && !ownerInfo.isSymbolicLink() && ownerInfo.size <= 32) {
                const ownerPid = Number((await readFile(ownerFile, "utf8")).trim());
                if (Number.isSafeInteger(ownerPid) && ownerPid > 0) {
                    shouldRemove = !isProcessAlive(ownerPid);
                } else {
                    shouldRemove = now - dirInfo.mtimeMs >= minAgeMs;
                }
            } else {
                shouldRemove = now - dirInfo.mtimeMs >= minAgeMs;
            }
        } catch {
            shouldRemove = now - dirInfo.mtimeMs >= minAgeMs;
        }
        if (!shouldRemove) continue;
        await rm(dirPath, { recursive: true, force: true }).catch(() => undefined);
        removed.push(entry.name);
    }
    return removed;
}

/** 校验精简 FFmpeg 下载基础地址：强制 https: 协议白名单，禁止凭据与本机/内网字面 IP。 */
export function validateFFmpegAssetBaseUrl(raw) {
    const trimmed = String(raw || "").trim().replace(/\/+$/, "");
    if (!trimmed) {
        throw new Error("未配置精简 FFmpeg 下载地址，请设置 MFNCANVAS_ASSET_BASE_URL 或安装系统 ffmpeg");
    }
    if (!URL.canParse(trimmed)) {
        throw new Error("精简 FFmpeg 下载地址无效");
    }
    const parsed = new URL(trimmed);
    if (parsed.protocol !== "https:" || parsed.username || parsed.password) {
        throw new Error("精简 FFmpeg 下载地址只允许无凭据的 HTTPS 地址");
    }
    const host = parsed.hostname.replace(/^\[|\]$/g, "").toLowerCase();
    if (!host || host === "localhost" || host.endsWith(".localhost")) {
        throw new Error("精简 FFmpeg 下载地址不允许指向本机地址");
    }
    if (net.isIP(host) && !isPublicVideoAddress(host)) {
        throw new Error("精简 FFmpeg 下载地址不允许指向内网地址");
    }
    return parsed.origin + parsed.pathname.replace(/\/+$/, "");
}

/** 按字节上限流式读取 fetch Response 体，超过 maxBytes 立即取消底层流，防止大响应 OOM。 */
export async function readBoundedResponseBuffer(response, maxBytes) {
    const declaredSize = Number(response.headers?.get?.("content-length"));
    if (Number.isFinite(declaredSize) && declaredSize > maxBytes) {
        await response.body?.cancel?.().catch(() => undefined);
        throw new Error("精简 FFmpeg 下载大小超过限制");
    }
    const reader = response.body?.getReader?.();
    if (!reader) {
        const binary = Buffer.from(await response.arrayBuffer());
        if (binary.length > maxBytes) throw new Error("精简 FFmpeg 下载大小超过限制");
        return binary;
    }
    const chunks = [];
    let total = 0;
    try {
        while (true) {
            const { done, value } = await reader.read();
            if (done) break;
            const buf = Buffer.isBuffer(value) ? value : Buffer.from(value.buffer, value.byteOffset, value.byteLength);
            total += buf.length;
            if (total > maxBytes) {
                await reader.cancel().catch(() => undefined);
                throw new Error("精简 FFmpeg 下载大小超过限制");
            }
            chunks.push(buf);
        }
    } finally {
        reader.releaseLock?.();
    }
    return Buffer.concat(chunks, total);
}

function probeSystemFFmpeg() {
    try {
        execFileSync("ffmpeg", ["-version"], { stdio: "ignore", timeout: 3000, windowsHide: true });
        return true;
    } catch {
        return false;
    }
}

/** 准备可用的 FFmpeg 可执行路径：不支持精简预编译包（如 macOS）或未配置下载源时自动回退探测系统 PATH 中的 ffmpeg。 */
export async function prepareFFmpeg(signal, {
    platform = process.platform,
    arch = process.arch,
    env = process.env,
    probeSystem = probeSystemFFmpeg,
} = {}) {
    const platformKey = platform + "/" + arch;
    const asset = assets[platformKey];
    if (!asset) {
        if (probeSystem()) return "ffmpeg";
        throw new Error("精简 FFmpeg 暂不支持当前系统和架构（" + platformKey + "），请先安装系统 ffmpeg（例如 macOS 可执行 brew install ffmpeg）并确保其在 PATH 中可用");
    }
    const [suffix, size, digest] = asset;
    const name = "ffmpeg-6.1.4-" + suffix;
    const cache = platform === "win32"
        ? env.LOCALAPPDATA || join(homedir(), "AppData", "Local")
        : env.XDG_CACHE_HOME || join(homedir(), ".cache");
    const directory = join(cache, "mfncanvas", "ffmpeg");
    const target = join(directory, name);
    const info = await stat(target).catch(() => null);
    if (!(info?.isFile() && info.size === size && sha256(await readFile(target)) === digest)) {
        const rawAssetBaseUrl = String(env.MFNCANVAS_ASSET_BASE_URL || "").trim();
        if (!rawAssetBaseUrl && probeSystem()) return "ffmpeg";
        const assetBaseUrl = validateFFmpegAssetBaseUrl(rawAssetBaseUrl);
        const downloadSignal = signal
            ? AbortSignal.any([signal, AbortSignal.timeout(FFMPEG_DOWNLOAD_TIMEOUT_MS)])
            : AbortSignal.timeout(FFMPEG_DOWNLOAD_TIMEOUT_MS);
        const response = await fetch(assetBaseUrl + "/" + name, { signal: downloadSignal, redirect: "error" });
        if (!response.ok) throw new Error("下载精简 FFmpeg 失败，HTTP " + response.status);
        const binary = await readBoundedResponseBuffer(response, size);
        if (binary.length !== size || sha256(binary) !== digest) throw new Error("精简 FFmpeg 校验失败");
        await mkdir(directory, { recursive: true });
        const temporary = target + "." + randomUUID();
        try {
            await writeFile(temporary, binary, { flag: "wx", mode: 0o700, signal });
            await rename(temporary, target).catch(async (error) => {
                const installed = await readFile(target).catch(() => null);
                if (!installed || sha256(installed) !== digest) throw error;
            });
        } finally {
            await rm(temporary, { force: true });
        }
    }
    if (platform !== "win32") await chmod(target, 0o700);
    return target;
}

async function readVideoFrames(upload, { startMs = 0, endMs, detailed, analysisId }, signal, acknowledge) {
    const startUs = Math.round(startMs * 1000);
    const endUs = endMs === undefined ? null : Math.round(endMs * 1000);
    if (typeof startMs !== "number" || !Number.isSafeInteger(startUs) || startUs < 0 ||
        (endUs !== null && (typeof endMs !== "number" || !Number.isSafeInteger(endUs) || endUs <= startUs))) {
        throw new Error("视频取帧区间无效");
    }
    const fromUrl = typeof upload === "string";
    const directory = await mkdtemp(join(tmpdir(), "canvas-video-"));
    try {
        await writeFile(join(directory, ".owner.pid"), String(process.pid), { mode: 0o600 }).catch(() => undefined);
        if (fromUrl) {
            // 仅在底层 socket 建连 lookup 校验通过并拿到合法 200 响应流后再确认接收，杜绝 TOCTOU DNS Rebinding 与重定向绕过。
            const responseStream = await openRemoteVideoStream(upload, signal);
            signal.throwIfAborted();
            acknowledge();
            upload = responseStream;
        }
        const input = join(directory, "video");
        const writer = createWriteStream(input);
        await pipeline(upload, videoSizeLimiter(), writer, { signal });
        if (writer.bytesWritten === 0) {
            throw new Error("原视频为空");
        }
        signal.throwIfAborted();
        if (!fromUrl) acknowledge();
        const ffmpeg = await prepareFFmpeg(signal);
        const gap = detailed === true ? 500_000 : 1_000_000;
        const select = `if(isnan(prev_selected_pts),1,gt(floor((pts-${startUs})/${gap}),floor((prev_selected_pts-${startUs})/${gap})))`;
        const trim = "trim=start=" + startUs + "us" + (endUs === null ? "" : ":end=" + endUs + "us");
        const filter = "settb=AVTB," + trim + ",select='" + select + "',trim=end_frame=" + (maxFrames + 1)
            + ",scale=640:640:force_original_aspect_ratio=decrease:force_divisible_by=2,format=yuvj420p,showinfo=checksum=0";
        const extraction = run(ffmpeg, [
            "-hide_banner", "-nostdin", "-nostats", "-xerror", "-copyts", "-start_at_zero",
            "-protocol_whitelist", "file", "-format_whitelist", "mov", "-threads", "2",
            "-ss", startUs + "us", "-i", input, "-map", "0:V:0", "-an", "-sn", "-dn",
            "-filter_threads", "1", "-vf", filter, "-fps_mode", "passthrough",
            "-c:v", "mjpeg", "-threads", "2", "-q:v", "5", "-f", "mpjpeg", "-boundary_tag", "canvas_frame", "pipe:1",
        ], { encoding: "buffer", signal, windowsHide: true, maxBuffer: (maxFrames + 1) * (maxFrameBytes + 128) });
        const closed = new Promise((resolve) => extraction.child.once("close", resolve));
        const { stdout, stderr } = await extraction.catch(async (error) => {
            await closed;
            signal.throwIfAborted();
            throw new Error("精简 FFmpeg 无法抽取该视频的画面", { cause: error });
        });

        const times = [...stderr.toString().matchAll(/^\[Parsed_showinfo_\d+ @ [^\]]+\]\s+n:\s*\d+\s+pts:\s*(-?\d+)\s+pts_time:/gm)]
            .map((match) => Number(match[1]) / 1000);
        if (!times.length) throw new Error("所选区间没有可分析的视频帧");
        const nextFrameMs = times[maxFrames];
        const nextStartMs = nextFrameMs === undefined ? null
            : (startUs + Math.floor((Math.round(nextFrameMs * 1000) - startUs) / gap) * gap) / 1000;
        const content = [{ type: "text", text: JSON.stringify({ analysisId, nextStartMs }) }];
        const seen = new Map();
        const boundary = Buffer.from("--canvas_frame\r\n");
        let offset = 0;
        for (const [index, time] of times.entries()) {
            if (!stdout.subarray(offset, offset + boundary.length).equals(boundary)) throw new Error("FFmpeg 图片输出异常");
            const header = offset + boundary.length;
            const start = stdout.indexOf("\r\n\r\n", header) + 4;
            const bytes = Number(/^Content-type: image\/jpeg\r\nContent-length: (\d+)$/.exec(stdout.toString("ascii", header, start - 4))?.[1]);
            offset = start + bytes + 2;
            if (!Number.isSafeInteger(bytes) || bytes < 4 || bytes > maxFrameBytes ||
                stdout[offset - 2] !== 13 || stdout[offset - 1] !== 10) throw new Error("FFmpeg 图片输出异常");
            if (index === maxFrames) break;
            const image = stdout.subarray(start, start + bytes);
            const digest = sha256(image);
            const previous = seen.get(digest);
            content.push({ type: "text", text: previous === undefined ? "视频时间 " + time + " 毫秒" : time + " 毫秒与 " + previous + " 毫秒画面相同" });
            if (previous !== undefined) continue;
            seen.set(digest, time);
            content.push({ type: "image", mimeType: "image/jpeg", data: image.toString("base64") });
        }
        if (!stdout.subarray(offset).equals(boundary)) throw new Error("视频帧与时间戳不匹配");
        return content;
    } finally {
        await rm(directory, { recursive: true, force: true });
    }
}

async function startMcp() {
    const [{ Server }, { StdioServerTransport }, { ListToolsRequestSchema, CallToolRequestSchema }] = await Promise.all([
        import("@modelcontextprotocol/sdk/server/index.js"),
        import("@modelcontextprotocol/sdk/server/stdio.js"),
        import("@modelcontextprotocol/sdk/types.js"),
    ]);
    const clientId = process.env.CANVAS_AGENT_CLIENT_ID || "";
    const source = process.env.CANVAS_AGENT_SOURCE === "codex" ? "codex" : "external";
    const generation = Number(process.env.CANVAS_AGENT_CODEX_GENERATION || 0);
    async function request(path, body, signal) {
        const config = readConfig();
        const requestToken = process.env.CANVAS_AGENT_TOKEN || config?.token;
        if (!requestToken) throw new Error("请先启动本地 Canvas Agent 服务");
        const url = "http://127.0.0.1:" + (process.env.CANVAS_AGENT_PORT || config?.port || 3210);
        const timeout = body?.name === videoTool.name ? videoAnalysisTimeoutMs + 5_000 : 95_000;
        const response = await fetch(url + path, {
            method: body ? "POST" : "GET",
            headers: { "Content-Type": "application/json", "x-canvas-agent-token": requestToken },
            body: body ? JSON.stringify({ ...body, clientId, source, generation }) : undefined,
            signal: signal ? AbortSignal.any([signal, AbortSignal.timeout(timeout)]) : AbortSignal.timeout(timeout),
        });
        const value = await response.json();
        if (!response.ok || (body?.name === videoTool.name && typeof value?.error === "string")) throw new Error(value.error || "画布连接失败");
        return value;
    }
    const server = new Server({ name: "mfncanvas", version: "0.1.6" }, { capabilities: { tools: { listChanged: true } } });
    const toolsPath = "/tools?clientId=" + encodeURIComponent(clientId);
    server.setRequestHandler(ListToolsRequestSchema, async () => {
        try {
            const tools = await request(toolsPath);
            return { tools: source === "codex" ? tools : tools.filter(({ name }) => name !== "set_agent_state" && name !== "read_skill_file" && name !== "present_choices") };
        } catch { return { tools: [] }; }
    });
    server.setRequestHandler(CallToolRequestSchema, async ({ params }, { signal }) => {
        try {
            const result = await request("/tools/call", { name: params.name, arguments: params.arguments || {} }, signal);
            if (params.name === videoTool.name) return result;
            return { isError: result?.ok === false, content: [{ type: "text", text: JSON.stringify(result) }] };
        } catch (error) {
            return { isError: true, content: [{ type: "text", text: error.message }] };
        }
    });
    let retry;
    let closed = false;
    async function announceTools() {
        try {
            const tools = await request(toolsPath);
            if (!tools.length) throw new Error("等待画布连接");
            if (!closed) await server.notification({ method: "notifications/tools/list_changed" });
        } catch {
            if (!closed) retry = setTimeout(announceTools, 2000);
        }
    }
    server.oninitialized = () => { void announceTools(); };
    server.onclose = () => { closed = true; clearTimeout(retry); };
    await server.connect(new StdioServerTransport());
}

/** 构造 Canvas Agent Express 应用（支持单测独立实例化与依赖注入）。 */
export function createCanvasAgentApp({
    expressLib,
    port,
    token,
    serviceId = randomUUID(),
    endpoint = "http://127.0.0.1:" + port,
    workspace = dirname(entry),
    originStore,
    reloadSavedOrigins,
    sessions = new Map(),
    maxSessions = MAX_SESSIONS,
    sessionIdleTtlMs = SESSION_IDLE_TTL_MS,
    maxVideoAnalyses = MAX_VIDEO_ANALYSES_PER_SESSION,
    sweepIntervalMs = SESSION_SWEEP_INTERVAL_MS,
    bootstrapTicketTtlMs = BOOTSTRAP_TICKET_TTL_MS,
    rpcExecutor,
    videoFrameReader = readVideoFrames,
}) {
    if (typeof expressLib !== "function") throw new Error("缺少 HTTP 框架实现");
    const app = expressLib();
    const runtime = { port, token, serviceId, endpoint, workspace, originStore, sessions };
    const bootstrapTickets = new Map();
    const executeRpc = rpcExecutor || ((session, method, params, generation) => runRpc(runtime, session, method, params, generation));

    const sweep = (now = Date.now()) => {
        pruneExpiredSessions(sessions, now, sessionIdleTtlMs, maxVideoAnalyses);
        pruneBootstrapTickets(bootstrapTickets, now, MAX_BOOTSTRAP_TICKETS);
    };
    const sweepTimer = sweepIntervalMs > 0
        ? setInterval(() => sweep(), sweepIntervalMs)
        : null;
    sweepTimer?.unref?.();

    const checkOriginAllowed = (rawOrigin) => {
        if (!rawOrigin) return false;
        if (originStore.isAllowed(rawOrigin)) return true;
        // 兼容独立 CLI 进程（canvas-agent open）写入新白名单后的增量刷新。
        if (typeof reloadSavedOrigins === "function") {
            const latest = reloadSavedOrigins();
            if (Array.isArray(latest) && originStore.mergeExternal(latest)) {
                return originStore.isAllowed(rawOrigin);
            }
        }
        return false;
    };

    app.use((req, res, next) => {
        const host = req.headers.host || "";
        const allowedHosts = runtime.port > 0
            ? new Set(["127.0.0.1:" + runtime.port, "localhost:" + runtime.port])
            : null;
        if (allowedHosts ? !allowedHosts.has(host) : !/^(?:127\.0\.0\.1|localhost):\d+$/.test(host)) {
            return res.status(403).json({ error: "无效的本地地址" });
        }
        const origin = req.headers.origin;
        // 一次性本地跳转链接消费端点：仅限本机浏览器顶层导航，无 Origin 且单次即焚，避免明文 agentToken 进入 CLI 命令行。
        const bootstrapMatch = req.method === "GET" ? BOOTSTRAP_PATH_RE.exec(req.path || "") : null;
        if (bootstrapMatch) {
            const fetchSite = String(req.headers["sec-fetch-site"] || "").toLowerCase();
            const fetchMode = String(req.headers["sec-fetch-mode"] || "").toLowerCase();
            if (origin || fetchSite === "cross-site" || (fetchMode && fetchMode !== "navigate")) {
                return res.status(403).json({ error: "仅允许本机浏览器顶层打开一次性连接链接" });
            }
            const now = Date.now();
            pruneBootstrapTickets(bootstrapTickets, now, MAX_BOOTSTRAP_TICKETS);
            const code = bootstrapMatch[1];
            const ticket = bootstrapTickets.get(code);
            bootstrapTickets.delete(code);
            if (!ticket || ticket.expiresAt <= now) {
                return res.status(410).json({ error: "一次性连接链接已失效或已使用，请重新打开" });
            }
            const target = new URL(ticket.targetUrl);
            const params = new URLSearchParams(target.hash.slice(1));
            params.set("agentUrl", runtime.endpoint);
            params.set("agentToken", runtime.token);
            target.hash = params.toString();
            res.setHeader("Cache-Control", "no-store, max-age=0");
            res.setHeader("Referrer-Policy", "no-referrer");
            res.setHeader("Location", target.href);
            return res.sendStatus(302);
        }
        const originAllowed = checkOriginAllowed(origin);
        if (origin) {
            res.setHeader("Vary", "Origin");
            // 仅对显式/已授权白名单内的 Origin 返回 CORS 与 PNA 响应头，严禁任意 Origin 反射。
            if (originAllowed) {
                res.setHeader("Access-Control-Allow-Origin", origin);
                res.setHeader("Access-Control-Allow-Headers", "Content-Type, x-canvas-agent-token");
                res.setHeader("Access-Control-Expose-Headers", "x-canvas-agent-generation");
                res.setHeader("Access-Control-Allow-Methods", "GET, POST, OPTIONS");
                res.setHeader("Access-Control-Allow-Private-Network", "true");
            }
        }
        if (req.method === "OPTIONS") {
            if (origin && !originAllowed) return res.status(403).json({ error: "未授权的来源" });
            return res.sendStatus(204);
        }
        if (req.method === "GET" && req.path === "/config") {
            const hasValidToken = tokenMatches(req.headers["x-canvas-agent-token"], token);
            if (origin) {
                // 未授权跨站 Origin 禁止暴露服务探测信息，即使带 Token 也不反射 ACAO/ACAPN。
                if (!originAllowed) {
                    return res.status(403).json({ error: "未授权的来源" });
                }
                return res.json({ url: runtime.endpoint, hasToken: Boolean(token) });
            }
            if (!hasValidToken) {
                // 无 Origin 的本机健康探测（如 curl http://127.0.0.1:3210/config）仅返回最小非敏感存活状态，绝不泄露 token/origins/url。
                return res.json({ running: true, hasToken: Boolean(token) });
            }
            return res.json({ url: runtime.endpoint, hasToken: Boolean(token) });
        }
        if (origin && !originAllowed) {
            return res.status(403).json({ error: "未授权的来源" });
        }
        // 全部业务与事件端点统一仅从 x-canvas-agent-token 请求头鉴权，禁止通过 URL query 传递敏感 Token。
        const credential = req.headers["x-canvas-agent-token"];
        if (!tokenMatches(credential, token)) return res.status(401).json({ error: "Token 不正确" });
        next();
    });
    app.use(expressLib.json({ limit: "20mb" }));
    app.post("/bootstrap", (req, res) => {
        if (req.headers.origin) {
            return res.status(403).json({ error: "仅允许本机 CLI 签发一次性连接链接" });
        }
        const body = req.body ?? {};
        const target = parseCanvasTargetUrl(body.targetUrl);
        originStore.add(target.origin);
        const now = Date.now();
        pruneBootstrapTickets(bootstrapTickets, now, MAX_BOOTSTRAP_TICKETS - 1);
        const code = randomBytes(32).toString("hex");
        bootstrapTickets.set(code, { targetUrl: target.href, expiresAt: now + bootstrapTicketTtlMs });
        res.json({
            bootstrapUrl: runtime.endpoint + "/bootstrap/" + code,
            expiresInMs: bootstrapTicketTtlMs,
        });
    });
    app.post("/connect", (req, res) => {
        const body = req.body ?? {};
        const { clientId, canvasId, tools, videoMedia } = body;
        if (typeof clientId !== "string" || !clientId || typeof canvasId !== "string" || !canvasId || !Array.isArray(tools)) {
            return res.status(400).json({ error: "连接参数不完整" });
        }
        const session = findSession(sessions, clientId);
        if ((session.canvasId && session.canvasId !== canvasId) || session.origin !== req.headers.origin) {
            return res.status(409).json({ error: "连接标识已被其他画布使用" });
        }
        touchSession(session);
        session.canvasId = canvasId;
        session.tools = tools.map(({ name, description, inputSchema }) => ({ name, description, inputSchema }));
        if (videoMedia === true) session.tools.push(videoTool);
        res.json({ serviceId });
    });
    app.get("/events", (req, res) => {
        const clientId = req.query.clientId;
        if (typeof clientId !== "string" || !clientId) return res.status(400).json({ error: "缺少连接标识" });
        let session = sessions.get(clientId);
        if (!session) {
            const now = Date.now();
            pruneExpiredSessions(sessions, now, sessionIdleTtlMs, maxVideoAnalyses);
            if (!evictIdleSessionIfFull(sessions, maxSessions)) {
                return res.status(429).json({ error: "本地画布连接数已达上限" });
            }
            session = {
                clientId,
                origin: req.headers.origin,
                tools: [],
                toolsPending: new Map(),
                videoAnalyses: new Map(),
                codexGeneration: 0,
                lastActivityAt: now,
            };
            sessions.set(clientId, session);
        }
        if (session.origin !== req.headers.origin) return res.status(403).json({ error: "连接来源不匹配" });
        touchSession(session);
        const previous = session.events;
        session.events = res;
        previous?.end();
        res.setHeader("Content-Type", "text/event-stream");
        res.setHeader("Cache-Control", "no-cache");
        res.setHeader("Connection", "keep-alive");
        res.flushHeaders();
        res.write(": connected\n\n");
        const heartbeat = setInterval(() => {
            touchSession(session);
            res.write(": ping\n\n");
        }, 15000);
        res.on("close", () => {
            clearInterval(heartbeat);
            if (session.events === res) closeSession(sessions, session);
        });
    });
    app.post("/rpc", async (req, res) => {
        const body = req.body ?? {};
        const { clientId, method, params, generation } = body;
        const session = findSession(sessions, clientId);
        if (session.origin !== req.headers.origin) return res.status(403).json({ error: "连接来源不匹配" });
        touchSession(session);
        res.json(await executeRpc(session, method, params, generation).finally(() => res.setHeader("x-canvas-agent-generation", String(session.codexGeneration))));
    });
    app.post("/reply", (req, res) => {
        const body = req.body ?? {};
        const { clientId, id, result, error, generation } = body;
        const session = findSession(sessions, clientId);
        if (session.origin !== req.headers.origin) return res.status(403).json({ error: "连接来源不匹配" });
        touchSession(session);
        if (generation === session.codexGeneration) session.codex?.reply(id, result, error);
        res.json({ ok: true });
    });
    app.post("/result", async (req, res) => {
        const binary = req.is("application/octet-stream");
        const body = req.body ?? {};
        const videoUrl = body.videoUrl;
        if (binary || typeof videoUrl === "string") {
            const { clientId, requestId } = binary ? req.query : body;
            const session = sessions.get(clientId);
            const pending = session?.toolsPending.get(requestId);
            if (!pending?.video || pending.receivingVideo || session.origin !== req.headers.origin) {
                return res.status(409).json({ error: "视频请求已结束" });
            }
            touchSession(session);
            pending.receivingVideo = true;
            const controller = pending.videoController;
            const acknowledge = () => {
                if (!res.destroyed && !res.writableEnded) res.json({ ok: true });
            };
            res.once("close", () => {
                if (!res.writableEnded) controller.abort();
            });
            try {
                const content = await videoFrameReader(binary ? req : videoUrl, pending.video, controller.signal, acknowledge);
                pending.resolve({ content });
            } catch (error) {
                pending.reject(error);
                if (!res.destroyed && !res.writableEnded && !res.headersSent) {
                    res.status(400).json({ error: error instanceof Error ? error.message : String(error) });
                }
                return;
            } finally {
                clearTimeout(pending.timer);
                session.toolsPending.delete(requestId);
            }
            acknowledge();
            return;
        }
        const { clientId, requestId, result, error } = body;
        if (typeof clientId !== "string" || !clientId) {
            return res.status(400).json({ error: "缺少连接标识" });
        }
        const session = findSession(sessions, clientId);
        if (session.origin !== req.headers.origin) {
            return res.status(403).json({ error: "连接来源不匹配" });
        }
        touchSession(session);
        const pending = session.toolsPending.get(requestId);
        if (!pending || (pending.video && !error)) return res.status(409).json({ error: "工具请求已结束" });
        clearTimeout(pending.timer);
        session.toolsPending.delete(requestId);
        if (error) {
            pending.videoController?.abort();
            pending.reject(new Error(error));
        } else pending.resolve(result);
        res.json({ ok: true });
    });
    app.get("/tools", (req, res) => {
        // 严格拒绝任何携带 Origin 的浏览器跨站请求，/tools 仅限本机 MCP 进程访问。
        if (req.headers.origin) return res.status(403).json({ error: "仅允许本机 MCP 客户端访问工具列表" });
        const session = findSession(sessions, req.query.clientId);
        if (!session.canvasId) throw new Error("请先在网页连接画布");
        touchSession(session);
        res.json(session.tools);
    });
    app.post("/tools/call", async (req, res) => {
        // 严格拒绝任何携带 Origin 的浏览器跨站请求，/tools/call 仅限本机 MCP 进程调用。
        if (req.headers.origin) return res.status(403).json({ error: "仅允许本机 MCP 客户端调用工具" });
        const body = req.body ?? {};
        const { clientId, name, arguments: args, source, generation } = body;
        const session = findSession(sessions, clientId);
        touchSession(session);
        if (name !== videoTool.name) return res.json(await callTool(session, name, args, source === "codex" ? "codex" : "external", generation, res));
        res.type("application/json");
        res.write(" ");
        const heartbeat = setInterval(() => res.write(" "), 15000);
        try {
            res.end(JSON.stringify(await callTool(session, name, args, source === "codex" ? "codex" : "external", generation, res)));
        } catch (error) {
            if (!res.destroyed) res.end(JSON.stringify({ error: error.message }));
        } finally {
            clearInterval(heartbeat);
        }
    });
    app.use((error, req, res, next) => {
        if (res.destroyed) return;
        if (res.headersSent) return next(error);
        res.status(400).json({ error: error.message });
    });
    return {
        app,
        sessions,
        bootstrapTickets,
        setPort(actualPort) {
            runtime.port = actualPort;
            runtime.endpoint = "http://127.0.0.1:" + actualPort;
        },
        sweepSessions: sweep,
        closeAllSessions() {
            if (sweepTimer) clearInterval(sweepTimer);
            bootstrapTickets.clear();
            for (const session of [...sessions.values()]) closeSession(sessions, session);
        },
    };
}

function createRuntimeFromEnv(mode, argv = process.argv.slice(2)) {
    const savedConfig = readConfig();
    if (!savedConfig && ["config", "open"].includes(mode)) throw new Error("请先启动本地 Canvas Agent 服务");
    const serviceId = savedConfig?.serviceId || randomUUID();
    const token = process.env.CANVAS_AGENT_TOKEN || savedConfig?.token || (mode === "mcp" ? "" : randomBytes(32).toString("hex"));
    if (mode !== "mcp" && (typeof token !== "string" || token.length < 32)) throw new Error("本地连接 Token 至少需要 32 位字符");
    const port = Number(process.env.CANVAS_AGENT_PORT || savedConfig?.port || 3210);
    if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error("本地服务端口无效");
    const endpoint = "http://127.0.0.1:" + port;
    const workspace = dirname(entry);
    const envOrigins = process.env.CANVAS_AGENT_ORIGINS
        ? process.env.CANVAS_AGENT_ORIGINS.split(",").map((value) => value.trim()).filter(Boolean)
        : [];
    const cliOrigins = parseCliOrigins(argv);
    const explicitOrigins = [...envOrigins, ...cliOrigins];
    let persister;
    const originStore = createOriginStore({
        explicitOrigins,
        savedOrigins: savedConfig?.origins || [],
        maxOrigins: MAX_ORIGINS,
        onChange: () => persister?.schedule(),
    });
    persister = createAsyncConfigPersister({
        filePath: configPath,
        getSnapshot: () => ({ url: endpoint, port, token, serviceId, origins: originStore.list() }),
    });
    return { serviceId, token, port, endpoint, workspace, originStore, persister };
}

async function startHttp(runtime) {
    // 启动期清理上次异常退出残留的孤儿 canvas-video-* 临时目录。
    void cleanupOrphanVideoTempDirs().catch((error) => {
        console.error("Canvas Agent 清理残留视频临时目录失败：" + (error instanceof Error ? error.message : String(error)));
    });
    const { default: expressLib } = await import("express");
    const { app, closeAllSessions } = createCanvasAgentApp({
        expressLib,
        port: runtime.port,
        token: runtime.token,
        serviceId: runtime.serviceId,
        endpoint: runtime.endpoint,
        workspace: runtime.workspace,
        originStore: runtime.originStore,
        reloadSavedOrigins: () => readConfig()?.origins || [],
    });
    const server = app.listen(runtime.port, "127.0.0.1", () => {
        void runtime.persister.flush().catch((error) => {
            console.error("Canvas Agent 写入配置文件失败：" + (error instanceof Error ? error.message : String(error)));
        });
        console.log("Local URL: " + runtime.endpoint);
        console.log("Connect token: " + runtime.token);
    });
    // 显式配置 HTTP Server 超时与连接上限，防止慢速连接/连接泄漏耗尽本机服务资源。
    server.headersTimeout = 10_000;
    server.requestTimeout = 5 * 60_000;
    server.keepAliveTimeout = 5_000;
    server.maxConnections = 128;
    server.on("error", (error) => {
        console.error("Canvas Agent 启动失败：" + error.message);
        process.exitCode = 1;
    });
    let shuttingDown = false;
    function shutdown(exitCode = 0, reason, err) {
        if (err !== undefined) {
            console.error("Canvas Agent 致命异常(" + reason + ")：", err);
        }
        if (shuttingDown) return;
        shuttingDown = true;
        process.exitCode = exitCode;
        closeAllSessions();
        runtime.persister.dispose();
        const forceExit = setTimeout(() => process.exit(exitCode), 5_000);
        forceExit.unref?.();
        Promise.resolve(runtime.persister.flush())
            .catch(() => undefined)
            .finally(() => {
                server.close(() => {
                    clearTimeout(forceExit);
                    process.exit(exitCode);
                });
                server.closeAllConnections?.();
            });
    }
    process.once("SIGINT", () => shutdown(0, "SIGINT"));
    process.once("SIGTERM", () => shutdown(0, "SIGTERM"));
    process.on("uncaughtException", (error) => shutdown(1, "uncaughtException", error));
    process.on("unhandledRejection", (reason) => shutdown(1, "unhandledRejection", reason));
}

function isMainEntry() {
    if (!process.argv[1]) return false;
    try {
        return realpathSync(process.argv[1]) === realpathSync(entry);
    } catch {
        return resolve(process.argv[1]) === entry;
    }
}

if (isMainEntry()) {
    const mode = process.argv[2];
    if (mode === "mcp" || mode === "config" || mode === "open") {
        const exitFatal = (reason, err) => {
            console.error("Canvas Agent 致命异常(" + reason + ")：", err);
            process.exit(1);
        };
        process.on("uncaughtException", (error) => exitFatal("uncaughtException", error));
        process.on("unhandledRejection", (reason) => exitFatal("unhandledRejection", reason));
    }
    if (mode === "mcp") {
        await startMcp();
    } else {
        const runtime = createRuntimeFromEnv(mode);
        if (mode === "config") console.log(JSON.stringify({ url: runtime.endpoint, token: runtime.token, origins: runtime.originStore.list() }));
        else if (mode === "open") await openCanvas(runtime);
        else await startHttp(runtime);
    }
}
