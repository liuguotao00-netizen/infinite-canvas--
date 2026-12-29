import assert from "node:assert/strict";
import { EventEmitter } from "node:events";
import { mkdir, mkdtemp, readdir, readFile, rm, utimes, writeFile } from "node:fs/promises";
import http from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { PassThrough } from "node:stream";
import test from "node:test";

import {
    cleanupOrphanVideoTempDirs,
    createAsyncConfigPersister,
    createCanvasAgentApp,
    createOriginStore,
    createPinnedPublicLookup,
    isPublicVideoAddress,
    openCanvas,
    openRemoteVideoStream,
    parseCliOrigins,
    parseRemoteVideoURL,
    prepareFFmpeg,
    readBoundedResponseBuffer,
    validateFFmpegAssetBaseUrl,
} from "../index.mjs";

const TEST_TOKEN = "a".repeat(64);
const ALLOWED_ORIGIN_A = "https://canvas.example.com";
const ALLOWED_ORIGIN_B = "https://studio.example.com";
const EVIL_ORIGIN = "https://evil.example.net";

// 轻量 Node 原生 Express 兼容层，确保在未安装外部 node_modules 环境下也能真实执行 index.mjs 全量 HTTP 路由与中间件。
function createNodeExpressShim() {
    const expressShim = () => {
        const stack = [];
        const app = (req, res) => {
            const parsedUrl = new URL(req.url || "/", "http://127.0.0.1");
            req.path = parsedUrl.pathname;
            req.query = Object.fromEntries(parsedUrl.searchParams.entries());
            req.is = (type) => String(req.headers["content-type"] || "").toLowerCase().includes(type.toLowerCase());
            res.status = (code) => {
                res.statusCode = code;
                return res;
            };
            res.type = (mime) => {
                res.setHeader("Content-Type", mime);
                return res;
            };
            res.json = (body) => {
                if (!res.getHeader("Content-Type")) res.setHeader("Content-Type", "application/json");
                res.end(JSON.stringify(body));
                return res;
            };
            res.sendStatus = (code) => {
                res.statusCode = code;
                res.end();
                return res;
            };
            let idx = 0;
            const next = (err) => {
                while (idx < stack.length) {
                    const layer = stack[idx++];
                    if (err) {
                        if (layer.kind === "error") {
                            try {
                                layer.fn(err, req, res, next);
                            } catch (nextErr) {
                                next(nextErr);
                            }
                            return;
                        }
                        continue;
                    }
                    if (layer.kind === "error") continue;
                    if (layer.kind === "route" && (layer.method !== req.method || layer.path !== req.path)) continue;
                    try {
                        const result = layer.fn(req, res, next);
                        if (result && typeof result.then === "function") result.catch(next);
                    } catch (thrown) {
                        next(thrown);
                    }
                    return;
                }
                if (!res.writableEnded) {
                    res.statusCode = err ? 500 : 404;
                    res.end(err ? JSON.stringify({ error: err.message }) : "");
                }
            };
            next();
        };
        app.use = (fn) => stack.push({ kind: fn.length === 4 ? "error" : "middleware", fn });
        app.get = (path, fn) => stack.push({ kind: "route", method: "GET", path, fn });
        app.post = (path, fn) => stack.push({ kind: "route", method: "POST", path, fn });
        return app;
    };
    expressShim.json = () => (req, _res, next) => {
        if (!req.is("application/json")) return next();
        const chunks = [];
        req.on("data", (chunk) => chunks.push(chunk));
        req.on("end", () => {
            try {
                const text = Buffer.concat(chunks).toString("utf8");
                req.body = text ? JSON.parse(text) : {};
                next();
            } catch (err) {
                next(err);
            }
        });
        req.on("error", next);
    };
    return expressShim;
}

async function startTestAgent({ explicitOrigins = [ALLOWED_ORIGIN_A], savedOrigins = [] } = {}) {
    const originStore = createOriginStore({ explicitOrigins, savedOrigins });
    const instance = createCanvasAgentApp({
        expressLib: createNodeExpressShim(),
        port: 0,
        token: TEST_TOKEN,
        serviceId: "svc-test-1",
        originStore,
    });
    const server = http.createServer(instance.app);
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    const address = server.address();
    instance.setPort(address.port);
    const baseUrl = `http://127.0.0.1:${address.port}`;
    return {
        baseUrl,
        instance,
        close: async () => {
            instance.closeAllSessions();
            await new Promise((resolve) => server.close(resolve));
        },
    };
}

test("CORS 与 PNA：未授权 Origin 拒绝且绝不反射 ACAO / ACAPN，白名单 Origin 精确放行", async () => {
    const agent = await startTestAgent({ explicitOrigins: [ALLOWED_ORIGIN_A] });
    try {
        // 1) 未授权 Origin 发 OPTIONS 预检
        const evilPreflight = await fetch(`${agent.baseUrl}/connect`, {
            method: "OPTIONS",
            headers: { Origin: EVIL_ORIGIN },
        });
        assert.equal(evilPreflight.status, 403);
        assert.equal(evilPreflight.headers.get("access-control-allow-origin"), null);
        assert.equal(evilPreflight.headers.get("access-control-allow-private-network"), null);
        assert.equal(evilPreflight.headers.get("vary"), "Origin");

        // 2) Origin: null 必须拒绝且不反射
        const nullPreflight = await fetch(`${agent.baseUrl}/connect`, {
            method: "OPTIONS",
            headers: { Origin: "null" },
        });
        assert.equal(nullPreflight.status, 403);
        assert.equal(nullPreflight.headers.get("access-control-allow-origin"), null);
        assert.equal(nullPreflight.headers.get("access-control-allow-private-network"), null);

        // 3) 已授权 Origin 发 OPTIONS 预检放行并精确返回该 Origin
        const okPreflight = await fetch(`${agent.baseUrl}/connect`, {
            method: "OPTIONS",
            headers: { Origin: ALLOWED_ORIGIN_A },
        });
        assert.equal(okPreflight.status, 204);
        assert.equal(okPreflight.headers.get("access-control-allow-origin"), ALLOWED_ORIGIN_A);
        assert.equal(okPreflight.headers.get("access-control-allow-private-network"), "true");
        assert.equal(okPreflight.headers.get("vary"), "Origin");
    } finally {
        await agent.close();
    }
});

test("GET /config 收紧：拒绝未授权跨站探测与无凭据探测，仅放行已授权 Origin 或持 Token 本地请求", async () => {
    const agent = await startTestAgent({ explicitOrigins: [ALLOWED_ORIGIN_A] });
    try {
        // 1) 未授权 Origin 无 Token
        const evilNoToken = await fetch(`${agent.baseUrl}/config`, {
            headers: { Origin: EVIL_ORIGIN },
        });
        assert.equal(evilNoToken.status, 403);
        assert.equal(evilNoToken.headers.get("access-control-allow-origin"), null);
        assert.equal(evilNoToken.headers.get("access-control-allow-private-network"), null);

        // 2) 未授权 Origin 即使带合法 Token 也不得反射非法 Origin 且拒绝访问
        const evilWithToken = await fetch(`${agent.baseUrl}/config`, {
            headers: { Origin: EVIL_ORIGIN, "x-canvas-agent-token": TEST_TOKEN },
        });
        assert.equal(evilWithToken.status, 403);
        assert.equal(evilWithToken.headers.get("access-control-allow-origin"), null);

        // 3) 无 Origin 且无 Token：本机健康探测仅返回最小非敏感存活状态（绝不泄露 token/origins/url）
        const noOriginNoToken = await fetch(`${agent.baseUrl}/config`);
        assert.equal(noOriginNoToken.status, 200);
        const healthBody = await noOriginNoToken.json();
        assert.deepEqual(healthBody, { running: true, hasToken: true });
        assert.equal("token" in healthBody, false);
        assert.equal("origins" in healthBody, false);
        assert.equal("url" in healthBody, false);

        // 4) 无 Origin + 合法 Token：本机 CLI/MCP 放行
        const cliRes = await fetch(`${agent.baseUrl}/config`, {
            headers: { "x-canvas-agent-token": TEST_TOKEN },
        });
        assert.equal(cliRes.status, 200);
        assert.deepEqual(await cliRes.json(), { url: agent.baseUrl, hasToken: true });

        // 5) 已授权 Origin：允许前端连接前状态探测并返回对应 ACAO
        const allowedRes = await fetch(`${agent.baseUrl}/config`, {
            headers: { Origin: ALLOWED_ORIGIN_A },
        });
        assert.equal(allowedRes.status, 200);
        assert.equal(allowedRes.headers.get("access-control-allow-origin"), ALLOWED_ORIGIN_A);
        assert.deepEqual(await allowedRes.json(), { url: agent.baseUrl, hasToken: true });
    } finally {
        await agent.close();
    }
});

test("POST /result 非流式 JSON 分支强制校验 session.origin === req.headers.origin", async () => {
    const agent = await startTestAgent({ explicitOrigins: [ALLOWED_ORIGIN_A, ALLOWED_ORIGIN_B] });
    try {
        // 构造绑定在 ALLOWED_ORIGIN_A 上的会话与一条挂起的普通工具请求
        let resolvedValue;
        let settled = false;
        const pendingPromise = new Promise((resolve, reject) => {
            const timer = setTimeout(() => reject(new Error("timeout")), 10_000);
            agent.instance.sessions.set("client-a", {
                clientId: "client-a",
                origin: ALLOWED_ORIGIN_A,
                canvasId: "canvas-1",
                events: { write: () => true, end: () => undefined },
                tools: [],
                toolsPending: new Map([
                    [
                        "req-1",
                        {
                            resolve: (val) => {
                                settled = true;
                                resolvedValue = val;
                                resolve(val);
                            },
                            reject,
                            timer,
                            source: "external",
                        },
                    ],
                ]),
                videoAnalyses: new Map(),
                codexGeneration: 0,
            });
        });

        // 另一个白名单源 ALLOWED_ORIGIN_B 伪造提交 client-a 的工具结果：必须 403 且不得影响 pending
        const crossOriginRes = await fetch(`${agent.baseUrl}/result`, {
            method: "POST",
            headers: {
                "content-type": "application/json",
                "x-canvas-agent-token": TEST_TOKEN,
                Origin: ALLOWED_ORIGIN_B,
            },
            body: JSON.stringify({ clientId: "client-a", requestId: "req-1", result: { hijacked: true } }),
        });
        assert.equal(crossOriginRes.status, 403);
        assert.equal(settled, false);
        assert.equal(agent.instance.sessions.get("client-a").toolsPending.has("req-1"), true);

        // 原始会话来源 ALLOWED_ORIGIN_A 提交正常放行并完成 pending
        const sameOriginRes = await fetch(`${agent.baseUrl}/result`, {
            method: "POST",
            headers: {
                "content-type": "application/json",
                "x-canvas-agent-token": TEST_TOKEN,
                Origin: ALLOWED_ORIGIN_A,
            },
            body: JSON.stringify({ clientId: "client-a", requestId: "req-1", result: { ok: true, value: 42 } }),
        });
        assert.equal(sameOriginRes.status, 200);
        await pendingPromise;
        assert.deepEqual(resolvedValue, { ok: true, value: 42 });
    } finally {
        await agent.close();
    }
});

test("DNS Rebinding SSRF 防护：单次 lookup 校验并钉住公网 IP，拒绝私网/回环/混合记录与重定向", async () => {
    // 1) 模拟 DNS Rebinding：第 1 次返回公网 IP，第 2 次返回 127.0.0.1；
    //    验证 openRemoteVideoStream 只做 1 次 DNS 解析并把已验公网 IP 直接交给 socket 建连。
    let dnsCalls = 0;
    const rebindingDns = async () => {
        dnsCalls += 1;
        if (dnsCalls === 1) return [{ address: "93.184.216.34", family: 4 }];
        return [{ address: "127.0.0.1", family: 4 }];
    };
    let connectedAddress = "";
    const fakeRequest = (url, options, onResponse) => {
        const req = new EventEmitter();
        req.destroy = () => undefined;
        req.end = () => {
            options.lookup(url.hostname, { all: false }, (err, address) => {
                if (err) {
                    req.emit("error", err);
                    return;
                }
                connectedAddress = address;
                const res = new PassThrough();
                res.statusCode = 200;
                res.headers = { "content-length": "4" };
                onResponse(res);
                res.end("mp4!");
            });
        };
        return req;
    };

    const stream = await openRemoteVideoStream("https://video.example.com/clip.mp4", new AbortController().signal, {
        resolveDns: rebindingDns,
        requestImpl: fakeRequest,
    });
    const chunks = [];
    for await (const chunk of stream) chunks.push(chunk);
    assert.equal(Buffer.concat(chunks).toString("utf8"), "mp4!");
    assert.equal(dnsCalls, 1);
    assert.equal(connectedAddress, "93.184.216.34");

    // 2) 私网、回环、链路本地、IPv4-mapped IPv6 与混合记录全部被 lookup 拒绝
    const forbiddenCases = [
        [{ address: "127.0.0.1", family: 4 }],
        [{ address: "10.0.0.8", family: 4 }],
        [{ address: "169.254.169.254", family: 4 }],
        [{ address: "::1", family: 6 }],
        [{ address: "::ffff:127.0.0.1", family: 6 }],
        [{ address: "93.184.216.34", family: 4 }, { address: "192.168.1.1", family: 4 }],
    ];
    for (const records of forbiddenCases) {
        const pinned = createPinnedPublicLookup(async () => records);
        await assert.rejects(
            () =>
                new Promise((resolve, reject) => {
                    pinned("rebind.example.com", {}, (err, addr) => (err ? reject(err) : resolve(addr)));
                }),
            /不允许访问本机或内网地址/,
        );
    }

    // 3) 禁止跟随 3xx 重定向
    const redirectRequest = (url, options, onResponse) => {
        const req = new EventEmitter();
        req.destroy = () => undefined;
        req.end = () => {
            options.lookup(url.hostname, {}, (err) => {
                if (err) return req.emit("error", err);
                const res = new PassThrough();
                res.statusCode = 302;
                res.headers = { location: "http://127.0.0.1:8080/secret" };
                onResponse(res);
                res.end();
            });
        };
        return req;
    };
    await assert.rejects(
        () =>
            openRemoteVideoStream("https://video.example.com/redirect.mp4", new AbortController().signal, {
                resolveDns: async () => [{ address: "93.184.216.34", family: 4 }],
                requestImpl: redirectRequest,
            }),
        /HTTP 302/,
    );
});

test("origins Set 严格限制容量上限为 32 且异步防抖落盘正常持久化", async () => {
    const dir = await mkdtemp(join(tmpdir(), "canvas-agent-config-"));
    try {
        const filePath = join(dir, "codex-agent.json");
        let snapshotWrites = 0;
        const store = createOriginStore({
            explicitOrigins: ["https://pinned.example.com"],
            maxOrigins: 32,
        });
        const persister = createAsyncConfigPersister({
            filePath,
            debounceMs: 20,
            getSnapshot: () => {
                snapshotWrites += 1;
                return { origins: store.list() };
            },
        });

        for (let i = 0; i < 40; i += 1) {
            store.add(`https://app-${i}.example.com`);
            persister.schedule();
        }

        assert.equal(store.size(), 32);
        assert.equal(store.isAllowed("https://pinned.example.com"), true);
        // 早期动态源已被 FIFO 淘汰，最新源保留
        assert.equal(store.isAllowed("https://app-0.example.com"), false);
        assert.equal(store.isAllowed("https://app-39.example.com"), true);

        // 等待防抖落盘完成，验证合并写盘而不是 40 次同步写盘
        await new Promise((resolve) => setTimeout(resolve, 80));
        assert.equal(snapshotWrites, 1);
        const written = JSON.parse(await readFile(filePath, "utf8"));
        assert.equal(written.origins.length, 32);
        assert.equal(written.origins[0], "https://pinned.example.com");
    } finally {
        await rm(dir, { recursive: true, force: true });
    }
});

test("sessions 上限与 TTL 过期清理、videoAnalyses 上限与过期清理生效", async () => {
    const originStore = createOriginStore({ explicitOrigins: [ALLOWED_ORIGIN_A] });
    const instance = createCanvasAgentApp({
        expressLib: createNodeExpressShim(),
        port: 0,
        token: TEST_TOKEN,
        serviceId: "svc-limit-1",
        originStore,
        maxSessions: 2,
        sessionIdleTtlMs: 1_000,
        maxVideoAnalyses: 2,
        sweepIntervalMs: 0,
    });
    const server = http.createServer(instance.app);
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    const address = server.address();
    instance.setPort(address.port);
    const baseUrl = `http://127.0.0.1:${address.port}`;
    try {
        const now = Date.now();
        // 填满 2 个活跃 session（带模拟 events，活跃且未过期）。
        const mkSession = (clientId, lastActivityAt) => ({
            clientId,
            origin: ALLOWED_ORIGIN_A,
            canvasId: "c-" + clientId,
            events: { write: () => true, end: () => undefined },
            tools: [],
            toolsPending: new Map(),
            videoAnalyses: new Map([
                ["expired", { nodeId: "n1", deadline: now - 10 }],
                ["v1", { nodeId: "n1", deadline: now + 60_000 }],
                ["v2", { nodeId: "n1", deadline: now + 60_000 }],
                ["v3", { nodeId: "n1", deadline: now + 60_000 }],
            ]),
            codexGeneration: 0,
            lastActivityAt,
        });
        instance.sessions.set("s1", mkSession("s1", now));
        instance.sessions.set("s2", mkSession("s2", now));

        // 仅在 URL query 传 token 连接 /events 必须被 401 拒绝，强制使用 x-canvas-agent-token 请求头。
        const queryTokenRejected = await fetch(`${baseUrl}/events?clientId=s3&token=${TEST_TOKEN}`, {
            headers: { Origin: ALLOWED_ORIGIN_A },
        });
        assert.equal(queryTokenRejected.status, 401);

        // 活跃会话已满上限 2，携带合法请求头新连 /events 应拒绝返回 429。
        const rejected = await fetch(`${baseUrl}/events?clientId=s3`, {
            headers: { Origin: ALLOWED_ORIGIN_A, "x-canvas-agent-token": TEST_TOKEN },
        });
        assert.equal(rejected.status, 429);

        // 触发清理：清理过期 videoAnalyses 并截断至上限 2；未过期会话保留。
        instance.sweepSessions(now);
        assert.equal(instance.sessions.size, 2);
        assert.equal(instance.sessions.get("s1").videoAnalyses.has("expired"), false);
        assert.equal(instance.sessions.get("s1").videoAnalyses.size, 2);

        // 超过 idle TTL 后再次清理，空闲会话全部回收。
        instance.sweepSessions(now + 2_000);
        assert.equal(instance.sessions.size, 0);
    } finally {
        instance.closeAllSessions();
        await new Promise((resolve) => server.close(resolve));
    }
});

test("启动期清理残留孤儿 canvas-video-* 临时目录，保留存活进程目录", async () => {
    const baseDir = await mkdtemp(join(tmpdir(), "canvas-video-sweep-test-"));
    try {
        const deadDir = join(baseDir, "canvas-video-dead");
        const liveDir = join(baseDir, "canvas-video-live");
        const legacyStaleDir = join(baseDir, "canvas-video-legacy-stale");
        const legacyFreshDir = join(baseDir, "canvas-video-legacy-fresh");
        const unrelatedDir = join(baseDir, "other-dir");
        await Promise.all([
            mkdir(deadDir, { mode: 0o700 }),
            mkdir(liveDir, { mode: 0o700 }),
            mkdir(legacyStaleDir, { mode: 0o700 }),
            mkdir(legacyFreshDir, { mode: 0o700 }),
            mkdir(unrelatedDir, { mode: 0o700 }),
        ]);
        await writeFile(join(deadDir, ".owner.pid"), "99999999", { mode: 0o600 });
        await writeFile(join(liveDir, ".owner.pid"), String(process.pid), { mode: 0o600 });
        const staleTime = new Date(Date.now() - 30 * 60_000);
        await utimes(legacyStaleDir, staleTime, staleTime);

        const removed = await cleanupOrphanVideoTempDirs({ baseDir, minAgeMs: 20 * 60_000 });
        assert.deepEqual(removed.sort(), ["canvas-video-dead", "canvas-video-legacy-stale"]);
        const remaining = (await readdir(baseDir)).sort();
        assert.deepEqual(remaining, ["canvas-video-legacy-fresh", "canvas-video-live", "other-dir"]);
    } finally {
        await rm(baseDir, { recursive: true, force: true });
    }
});

test("prepareFFmpeg 强制 https: 协议白名单并拒绝明文 http、localhost 与内网 IP", () => {
    assert.equal(validateFFmpegAssetBaseUrl("https://cdn.example.com/ffmpeg/"), "https://cdn.example.com/ffmpeg");
    for (const bad of [
        "",
        "http://cdn.example.com/ffmpeg",
        "file:///tmp/ffmpeg",
        "https://user:pass@cdn.example.com/ffmpeg",
        "https://localhost/ffmpeg",
        "https://127.0.0.1/ffmpeg",
        "https://192.168.1.10/ffmpeg",
        "https://10.0.0.1/ffmpeg",
    ]) {
        assert.throws(() => validateFFmpegAssetBaseUrl(bad), /FFmpeg/);
    }
});

test("openCanvas 通过一次性 /bootstrap 链接打开浏览器，CLI 参数绝不暴露明文 agentToken", async () => {
    const agent = await startTestAgent({ explicitOrigins: [] });
    try {
        const openedArgs = [];
        const runtime = {
            endpoint: agent.baseUrl,
            token: TEST_TOKEN,
            originStore: createOriginStore({ explicitOrigins: [] }),
            persister: { flush: async () => undefined },
        };
        const bootstrapUrl = await openCanvas(runtime, {
            argv: ["node", "index.mjs", "open", "https://canvas.example.com/canvas/proj-1", "default"],
            openImpl: async (url, opts) => {
                openedArgs.push({ url, opts });
            },
            apps: { browser: "default-browser" },
            silent: true,
        });

        // 1) 传给浏览器 CLI 的地址中绝对不含明文持久化 Token。
        assert.equal(openedArgs.length, 1);
        assert.equal(openedArgs[0].url, bootstrapUrl);
        assert.equal(bootstrapUrl.includes(TEST_TOKEN), false);
        assert.match(bootstrapUrl, /^http:\/\/127\.0\.0\.1:\d+\/bootstrap\/[a-f0-9]{64}$/);

        // 2) 带 Origin 跨站脚本试图偷读一次性跳转链接必须 403 且不得消费票据。
        const crossOriginTry = await fetch(bootstrapUrl, {
            redirect: "manual",
            headers: { Origin: EVIL_ORIGIN },
        });
        assert.equal(crossOriginTry.status, 403);

        // 3) 浏览器/undici fetch 默认发送 Sec-Fetch-Mode: cors，非 navigate 请求同样必须 403。
        const fetchModeTry = await fetch(bootstrapUrl, {
            redirect: "manual",
        });
        assert.equal(fetchModeTry.status, 403);

        const rawGet = (url, headers = {}) => new Promise((resolve, reject) => {
            const req = http.request(url, { method: "GET", headers }, (res) => {
                res.resume();
                res.on("end", () => resolve({ status: res.statusCode, headers: res.headers }));
            });
            req.on("error", reject);
            req.end();
        });

        // 4) 浏览器顶层导航首次访问返回 302 跳转至目标画布并携带 hash，响应禁缓存。
        const navRes = await rawGet(bootstrapUrl, { "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Site": "none" });
        assert.equal(navRes.status, 302);
        assert.equal(navRes.headers["cache-control"], "no-store, max-age=0");
        const location = new URL(navRes.headers.location);
        assert.equal(location.origin, "https://canvas.example.com");
        assert.equal(location.pathname, "/canvas/proj-1");
        const hashParams = new URLSearchParams(location.hash.slice(1));
        assert.equal(hashParams.get("agentUrl"), agent.baseUrl);
        assert.equal(hashParams.get("agentToken"), TEST_TOKEN);

        // 5) 一次性票据消费即焚，二次访问返回 410。
        const replayRes = await rawGet(bootstrapUrl, { "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Site": "none" });
        assert.equal(replayRes.status, 410);
    } finally {
        await agent.close();
    }
});

test("IPv6 映射/隧道/私网 SSRF 拦截：彻底阻断 [::ffff:7f00:1]、[::ffff:127.0.0.1]、NAT64、ULA、Link-Local 等变体", async () => {
    const blockedUrls = [
        "http://[::ffff:7f00:1]/video.mp4",
        "http://[::ffff:127.0.0.1]/video.mp4",
        "http://[0:0:0:0:0:ffff:7f00:1]/video.mp4",
        "http://[0000:0000:0000:0000:0000:ffff:7f00:0001]/video.mp4",
        "http://[::ffff:a00:1]/video.mp4",
        "http://[::ffff:10.0.0.1]/video.mp4",
        "http://[::ffff:a9fe:a9fe]/video.mp4",
        "http://[::ffff:c0a8:101]/video.mp4",
        "http://[::ffff:ac10:1]/video.mp4",
        "http://[::ffff:6440:1]/video.mp4",
        "http://[::7f00:1]/video.mp4",
        "http://[::127.0.0.1]/video.mp4",
        "http://[::ffff:0:7f00:1]/video.mp4",
        "http://[64:ff9b::7f00:1]/video.mp4",
        "http://[64:ff9b::127.0.0.1]/video.mp4",
        "http://[64:ff9b:1::10.0.0.1]/video.mp4",
        "http://[2002:7f00:1::1]/video.mp4",
        "http://[2001:0:4136:e378::1]/video.mp4",
        "http://[fc00::1]/video.mp4",
        "http://[fd12:3456:789a::1]/video.mp4",
        "http://[fe80::1]/video.mp4",
        "http://[fec0::1]/video.mp4",
        "http://[::1]/video.mp4",
        "http://[::]/video.mp4",
        "http://[ff02::1]/video.mp4",
    ];
    for (const raw of blockedUrls) {
        assert.throws(() => parseRemoteVideoURL(raw), /不允许访问本机或内网地址/, `must block ${raw}`);
    }
    for (const addr of [
        "::ffff:7f00:1",
        "::ffff:127.0.0.1",
        "0:0:0:0:0:ffff:7f00:1",
        "64:ff9b::7f00:1",
        "64:ff9b:1::1",
        "::7f00:1",
        "2002:7f00:1::1",
        "2001:0:4136:e378::1",
        "fc00::1",
        "fd00::1",
        "fe80::1",
        "fe80::1%en0",
        "::1",
        "::",
    ]) {
        assert.equal(isPublicVideoAddress(addr), false, `isPublicVideoAddress must reject ${addr}`);
        const pinned = createPinnedPublicLookup(async () => [{ address: addr, family: 6 }]);
        await assert.rejects(
            () => new Promise((resolve, reject) => pinned("v6.example.com", {}, (err, ip) => (err ? reject(err) : resolve(ip)))),
            /不允许访问本机或内网地址/,
        );
    }

    // 合法公网 IPv6 与公网 IPv4-mapped IPv6 应放行。
    assert.equal(isPublicVideoAddress("2606:2800:220:1:248:1893:25c8:1946"), true);
    assert.equal(isPublicVideoAddress("2001:4860:4860::8888"), true);
    assert.equal(isPublicVideoAddress("93.184.216.34"), true);
    assert.equal(parseRemoteVideoURL("https://[2606:2800:220:1:248:1893:25c8:1946]/clip.mp4").hostname, "[2606:2800:220:1:248:1893:25c8:1946]");
});

test("GET /tools 与 POST /tools/call 严格拦截携带 Origin 的浏览器请求返回 403", async () => {
    const agent = await startTestAgent({ explicitOrigins: [ALLOWED_ORIGIN_A] });
    try {
        agent.instance.sessions.set("client-tools", {
            clientId: "client-tools",
            origin: ALLOWED_ORIGIN_A,
            canvasId: "canvas-1",
            events: { write: () => true, end: () => undefined },
            tools: [{ name: "ping", description: "ping", inputSchema: { type: "object" } }],
            toolsPending: new Map(),
            videoAnalyses: new Map(),
            codexGeneration: 0,
            lastActivityAt: Date.now(),
        });

        // 即使携带白名单 Origin + 合法 Token，也必须 403 拒绝。
        const toolsBrowser = await fetch(`${agent.baseUrl}/tools?clientId=client-tools`, {
            headers: { Origin: ALLOWED_ORIGIN_A, "x-canvas-agent-token": TEST_TOKEN },
        });
        assert.equal(toolsBrowser.status, 403);

        const callBrowser = await fetch(`${agent.baseUrl}/tools/call`, {
            method: "POST",
            headers: { Origin: ALLOWED_ORIGIN_A, "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({ clientId: "client-tools", name: "ping", arguments: {} }),
        });
        assert.equal(callBrowser.status, 403);

        // 无 Origin 的本机 MCP 客户端正常放行。
        const toolsMcp = await fetch(`${agent.baseUrl}/tools?clientId=client-tools`, {
            headers: { "x-canvas-agent-token": TEST_TOKEN },
        });
        assert.equal(toolsMcp.status, 200);
        assert.deepEqual((await toolsMcp.json()).map((t) => t.name), ["ping"]);
    } finally {
        await agent.close();
    }
});

test("parseCliOrigins 解析多个 --origin 并校验合法 HTTP(S) Origin", () => {
    assert.deepEqual(
        parseCliOrigins(["--origin", "https://a.example.com", "--other", "x", "--origin=http://127.0.0.1:5173"]),
        ["https://a.example.com", "http://127.0.0.1:5173"],
    );
    assert.throws(() => parseCliOrigins(["--origin"]), /无效的 --origin/);
    assert.throws(() => parseCliOrigins(["--origin", "ftp://a.example.com"]), /无效的 --origin/);
    assert.throws(() => parseCliOrigins(["--origin=https://a.example.com/path"]), /无效的 --origin/);
    assert.throws(() => parseCliOrigins(["--origin=null"]), /无效的 --origin/);
});

test("readBoundedResponseBuffer 按字节上限流式读取并在超限时立即取消底层流", async () => {
    // 1. 正常范围内流式拼接返回完整 Buffer。
    const okStream = new ReadableStream({
        start(controller) {
            controller.enqueue(new Uint8Array([1, 2, 3]));
            controller.enqueue(new Uint8Array([4, 5]));
            controller.close();
        },
    });
    const okBuf = await readBoundedResponseBuffer(new Response(okStream), 5);
    assert.deepEqual([...okBuf], [1, 2, 3, 4, 5]);

    // 2. 实际流字节数超限时立即取消 reader 并抛错。
    let cancelled = false;
    let pulled = 0;
    const bigStream = new ReadableStream({
        pull(controller) {
            pulled += 1;
            controller.enqueue(new Uint8Array(6));
        },
        cancel() {
            cancelled = true;
        },
    });
    await assert.rejects(
        () => readBoundedResponseBuffer(new Response(bigStream), 8),
        /超过限制/,
    );
    assert.equal(cancelled, true);
    assert.equal(pulled, 2);
});

test("POST /result 视频读取失败在未发响应头时返回 400 JSON，且缺 body 时各路由返回 400 不崩溃", async () => {
    const originStore = createOriginStore({ explicitOrigins: [ALLOWED_ORIGIN_A] });
    const instance = createCanvasAgentApp({
        expressLib: createNodeExpressShim(),
        port: 0,
        token: TEST_TOKEN,
        serviceId: "svc-err-test",
        originStore,
        sweepIntervalMs: 0,
        videoFrameReader: async () => {
            throw new Error("模拟视频解码失败");
        },
    });
    const server = http.createServer(instance.app);
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    const port = server.address().port;
    instance.setPort(port);
    const baseUrl = `http://127.0.0.1:${port}`;
    try {
        let rejectedError;
        const timer = setTimeout(() => undefined, 10_000);
        instance.sessions.set("client-v", {
            clientId: "client-v",
            origin: ALLOWED_ORIGIN_A,
            canvasId: "canvas-v",
            events: { write: () => true, end: () => undefined },
            tools: [],
            toolsPending: new Map([
                [
                    "req-v",
                    {
                        resolve: () => undefined,
                        reject: (err) => { rejectedError = err; },
                        timer,
                        source: "external",
                        video: { nodeId: "n1", analysisId: "an1" },
                        videoController: new AbortController(),
                    },
                ],
            ]),
            videoAnalyses: new Map(),
            codexGeneration: 0,
            lastActivityAt: Date.now(),
        });

        // 视频读取失败且尚未调用 acknowledge()，/result 必须返回 400 JSON 而非 200 { ok: true }。
        const res = await fetch(`${baseUrl}/result`, {
            method: "POST",
            headers: { Origin: ALLOWED_ORIGIN_A, "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({ clientId: "client-v", requestId: "req-v", videoUrl: "https://cdn.example.com/v.mp4" }),
        });
        assert.equal(res.status, 400);
        assert.match((await res.json()).error, /模拟视频解码失败/);
        assert.match(String(rejectedError?.message), /模拟视频解码失败/);

        // 无 Content-Type（req.body === undefined）访问 POST /connect 不应抛 TypeError，安全返回 400。
        const noBodyRes = await fetch(`${baseUrl}/connect`, {
            method: "POST",
            headers: { Origin: ALLOWED_ORIGIN_A, "x-canvas-agent-token": TEST_TOKEN },
        });
        assert.equal(noBodyRes.status, 400);
    } finally {
        instance.closeAllSessions();
        await new Promise((resolve) => server.close(resolve));
    }
});

test("prepareFFmpeg 在 macOS 等无预编译包平台或未配下载源时回退系统 PATH ffmpeg，未安装时给出清晰引导", async () => {
    // 1. macOS（darwin/arm64）探测到系统 ffmpeg 时直接返回 "ffmpeg"。
    let probed = 0;
    const darwinOk = await prepareFFmpeg(undefined, {
        platform: "darwin",
        arch: "arm64",
        env: {},
        probeSystem: () => {
            probed += 1;
            return true;
        },
    });
    assert.equal(darwinOk, "ffmpeg");
    assert.equal(probed, 1);

    // 2. macOS（darwin/x64）系统未安装 ffmpeg 时给出包含平台与安装指引的清晰报错。
    await assert.rejects(
        () => prepareFFmpeg(undefined, {
            platform: "darwin",
            arch: "x64",
            env: {},
            probeSystem: () => false,
        }),
        /darwin\/x64.*ffmpeg/i,
    );

    // 3. Linux/x64 本地缓存未命中且未配置 MFNCANVAS_ASSET_BASE_URL 时，若系统已装 ffmpeg 同样回退返回 "ffmpeg"。
    const emptyCache = await mkdtemp(join(tmpdir(), "canvas-ffmpeg-empty-cache-"));
    try {
        const linuxFallback = await prepareFFmpeg(undefined, {
            platform: "linux",
            arch: "x64",
            env: { XDG_CACHE_HOME: emptyCache },
            probeSystem: () => true,
        });
        assert.equal(linuxFallback, "ffmpeg");

        // 系统未装 ffmpeg 且未配下载源时，依然走清晰报错。
        await assert.rejects(
            () => prepareFFmpeg(undefined, {
                platform: "linux",
                arch: "x64",
                env: { XDG_CACHE_HOME: emptyCache },
                probeSystem: () => false,
            }),
            /MFNCANVAS_ASSET_BASE_URL/,
        );
    } finally {
        await rm(emptyCache, { recursive: true, force: true });
    }
});
