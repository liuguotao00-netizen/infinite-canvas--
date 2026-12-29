import assert from "node:assert/strict";
import http from "node:http";
import test from "node:test";

import {
    createCanvasAgentApp,
    createOriginStore,
    normalizeOrigin,
    parseCanvasTargetUrl,
    tokenMatches,
} from "../index.mjs";

const TEST_TOKEN = "b".repeat(64);
const ORIGIN_A = "https://canvas.example.com";
const ORIGIN_B = "https://other.example.com";

// 轻量 Express 兼容层，独立驱动 index.mjs 路由与 SSE 推送逻辑，不依赖宿主机外部进程。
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

async function startAgentServer(options = {}) {
    const originStore = createOriginStore({ explicitOrigins: options.explicitOrigins ?? [ORIGIN_A] });
    const instance = createCanvasAgentApp({
        expressLib: createNodeExpressShim(),
        port: 0,
        token: TEST_TOKEN,
        serviceId: "svc-index-test",
        originStore,
        maxSessions: options.maxSessions ?? 32,
        sweepIntervalMs: 0,
        rpcExecutor: options.rpcExecutor,
        videoFrameReader: options.videoFrameReader,
    });
    const server = http.createServer(instance.app);
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
    const port = server.address().port;
    instance.setPort(port);
    return {
        port,
        baseUrl: `http://127.0.0.1:${port}`,
        instance,
        close: async () => {
            instance.closeAllSessions();
            server.closeAllConnections?.();
            await new Promise((resolve) => server.close(resolve));
        },
    };
}

/** 建立 SSE `/events` 连接并按事件块解析，返回可异步读取事件与手动断开的控制器。 */
function openSseClient({ port, clientId, origin = ORIGIN_A, token = TEST_TOKEN }) {
    return new Promise((resolve, reject) => {
        const events = [];
        const waiters = [];
        let buffer = "";
        const req = http.request(
            {
                host: "127.0.0.1",
                port,
                path: `/events?clientId=${encodeURIComponent(clientId)}`,
                method: "GET",
                headers: {
                    ...(origin ? { Origin: origin } : {}),
                    ...(token ? { "x-canvas-agent-token": token } : {}),
                },
            },
            (res) => {
                if (res.statusCode !== 200) {
                    const chunks = [];
                    res.on("data", (chunk) => chunks.push(chunk));
                    res.on("end", () => resolve({ status: res.statusCode, body: Buffer.concat(chunks).toString("utf8") }));
                    return;
                }
                const pushEvent = (evt) => {
                    if (waiters.length > 0) {
                        waiters.shift()(evt);
                    } else {
                        events.push(evt);
                    }
                };
                res.setEncoding("utf8");
                res.on("data", (chunk) => {
                    buffer += chunk;
                    while (true) {
                        const split = buffer.indexOf("\n\n");
                        if (split < 0) break;
                        const block = buffer.slice(0, split);
                        buffer = buffer.slice(split + 2);
                        if (!block || block.startsWith(":")) {
                            pushEvent({ comment: block });
                            continue;
                        }
                        let eventName = "message";
                        let dataRaw = "";
                        for (const line of block.split("\n")) {
                            if (line.startsWith("event:")) eventName = line.slice(6).trim();
                            else if (line.startsWith("data:")) dataRaw += line.slice(5).trim();
                        }
                        pushEvent({ event: eventName, data: dataRaw ? JSON.parse(dataRaw) : null });
                    }
                });
                const nextEvent = (predicate = () => true, timeoutMs = 3000) =>
                    new Promise((resolveEvent, rejectEvent) => {
                        for (let i = 0; i < events.length; i += 1) {
                            if (predicate(events[i])) {
                                resolveEvent(events.splice(i, 1)[0]);
                                return;
                            }
                        }
                        const timer = setTimeout(() => rejectEvent(new Error("等待 SSE 事件超时")), timeoutMs);
                        const check = (evt) => {
                            if (predicate(evt)) {
                                clearTimeout(timer);
                                resolveEvent(evt);
                            } else {
                                waiters.push(check);
                            }
                        };
                        waiters.push(check);
                    });
                resolve({
                    status: res.statusCode,
                    headers: res.headers,
                    nextEvent,
                    disconnect: () => {
                        req.destroy();
                        res.destroy();
                    },
                });
            },
        );
        req.on("error", reject);
        req.end();
    });
}

test("辅助校验：normalizeOrigin、tokenMatches 与 parseCanvasTargetUrl 边界行为", () => {
    assert.equal(normalizeOrigin("https://canvas.example.com"), "https://canvas.example.com");
    assert.equal(normalizeOrigin("https://canvas.example.com/path"), null);
    assert.equal(normalizeOrigin("null"), null);
    assert.equal(normalizeOrigin("ftp://canvas.example.com"), null);

    assert.equal(tokenMatches("abc", "abc"), true);
    assert.equal(tokenMatches("abc", "abd"), false);
    assert.equal(tokenMatches("abc", ""), false);

    assert.equal(parseCanvasTargetUrl("https://canvas.example.com/canvas/p-1").pathname, "/canvas/p-1");
    assert.throws(() => parseCanvasTargetUrl("https://user:pass@canvas.example.com/canvas/p-1"));
    assert.throws(() => parseCanvasTargetUrl("https://canvas.example.com/other/p-1"));
});

test("HTTP 核心路由：/config、/connect、/tools、/tools/call 与 /result 全流程与参数校验", async () => {
    const server = await startAgentServer({
        rpcExecutor: async (session, method, params, generation) => {
            session.codexGeneration = generation;
            return { echoedMethod: method, echoedParams: params };
        },
    });
    try {
        // 1. /config 本机健康探测返回最小非敏感状态，持 Token 返回完整配置，/events 校验参数
        const noAuthConfig = await fetch(`${server.baseUrl}/config`);
        assert.equal(noAuthConfig.status, 200);
        assert.deepEqual(await noAuthConfig.json(), { running: true, hasToken: true });

        const okConfig = await fetch(`${server.baseUrl}/config`, {
            headers: { "x-canvas-agent-token": TEST_TOKEN },
        });
        assert.equal(okConfig.status, 200);
        assert.deepEqual(await okConfig.json(), { url: server.baseUrl, hasToken: true });

        const missingClientSse = await fetch(`${server.baseUrl}/events`, {
            headers: { Origin: ORIGIN_A, "x-canvas-agent-token": TEST_TOKEN },
        });
        assert.equal(missingClientSse.status, 400);

        // 2. 打开 SSE 后注册画布与工具
        const sse = await openSseClient({ port: server.port, clientId: "client-1" });
        assert.equal(sse.status, 200);
        assert.match(String(sse.headers["content-type"]), /text\/event-stream/);
        const connectedComment = await sse.nextEvent((evt) => evt.comment === ": connected");
        assert.equal(connectedComment.comment, ": connected");

        // 未 connect 前 /tools 拒绝
        const toolsBeforeConnect = await fetch(`${server.baseUrl}/tools?clientId=client-1`, {
            headers: { "x-canvas-agent-token": TEST_TOKEN },
        });
        assert.equal(toolsBeforeConnect.status, 400);

        // /connect 参数不完整拒绝
        const badConnect = await fetch(`${server.baseUrl}/connect`, {
            method: "POST",
            headers: { Origin: ORIGIN_A, "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({ clientId: "client-1", canvasId: "" }),
        });
        assert.equal(badConnect.status, 400);

        // 正常 /connect 并开启 videoMedia
        const okConnect = await fetch(`${server.baseUrl}/connect`, {
            method: "POST",
            headers: { Origin: ORIGIN_A, "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({
                clientId: "client-1",
                canvasId: "canvas-1",
                videoMedia: true,
                tools: [{ name: "create_node", description: "创建节点", inputSchema: { type: "object" } }],
            }),
        });
        assert.equal(okConnect.status, 200);
        assert.deepEqual(await okConnect.json(), { serviceId: "svc-index-test" });

        // 同 clientId 绑定不同 canvasId 报 409 冲突
        const conflictConnect = await fetch(`${server.baseUrl}/connect`, {
            method: "POST",
            headers: { Origin: ORIGIN_A, "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({ clientId: "client-1", canvasId: "canvas-2", tools: [] }),
        });
        assert.equal(conflictConnect.status, 409);

        // /tools 返回 create_node + extract_video_frames
        const toolsResp = await fetch(`${server.baseUrl}/tools?clientId=client-1`, {
            headers: { "x-canvas-agent-token": TEST_TOKEN },
        });
        assert.equal(toolsResp.status, 200);
        const tools = await toolsResp.json();
        assert.deepEqual(tools.map((item) => item.name), ["create_node", "extract_video_frames"]);

        // 3. /tools/call 经 SSE 推送 tool 事件，画布通过 /result 回传成功结果
        const callPromise = fetch(`${server.baseUrl}/tools/call`, {
            method: "POST",
            headers: { "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({ clientId: "client-1", name: "create_node", arguments: { title: "海报" } }),
        });
        const toolEvent = await sse.nextEvent((evt) => evt.event === "tool");
        assert.equal(toolEvent.data.name, "create_node");
        assert.deepEqual(toolEvent.data.arguments, { title: "海报" });

        const resultResp = await fetch(`${server.baseUrl}/result`, {
            method: "POST",
            headers: { Origin: ORIGIN_A, "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({ clientId: "client-1", requestId: toolEvent.data.requestId, result: { ok: true, nodeId: "n-1" } }),
        });
        assert.equal(resultResp.status, 200);

        const callResp = await callPromise;
        assert.equal(callResp.status, 200);
        assert.deepEqual(await callResp.json(), { ok: true, nodeId: "n-1" });

        // 4. /rpc 与 /reply 路由透传与 generation 头
        const rpcResp = await fetch(`${server.baseUrl}/rpc`, {
            method: "POST",
            headers: { Origin: ORIGIN_A, "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({ clientId: "client-1", method: "model/list", params: { page: 1 }, generation: 3 }),
        });
        assert.equal(rpcResp.status, 200);
        assert.equal(rpcResp.headers.get("x-canvas-agent-generation"), "3");
        assert.deepEqual(await rpcResp.json(), { echoedMethod: "model/list", echoedParams: { page: 1 } });

        sse.disconnect();
    } finally {
        await server.close();
    }
});

test("SSE /events 断连回收会话、拒绝在途工具，并拒绝跨 Origin 劫持同 clientId", async () => {
    const server = await startAgentServer({ explicitOrigins: [ORIGIN_A, ORIGIN_B], maxSessions: 1 });
    try {
        const sse = await openSseClient({ port: server.port, clientId: "client-drop", origin: ORIGIN_A });
        assert.equal(sse.status, 200);
        await sse.nextEvent((evt) => evt.comment === ": connected");

        // 另一 Origin 试图接入同一 clientId 被 403 拒绝
        const hijackResp = await openSseClient({ port: server.port, clientId: "client-drop", origin: ORIGIN_B });
        assert.equal(hijackResp.status, 403);

        // 连接上限 maxSessions=1 时新 clientId 被 429 拒绝
        const overflowResp = await openSseClient({ port: server.port, clientId: "client-second", origin: ORIGIN_A });
        assert.equal(overflowResp.status, 429);

        await fetch(`${server.baseUrl}/connect`, {
            method: "POST",
            headers: { Origin: ORIGIN_A, "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({
                clientId: "client-drop",
                canvasId: "canvas-drop",
                tools: [{ name: "slow_tool", description: "慢工具", inputSchema: { type: "object" } }],
            }),
        });

        const callPromise = fetch(`${server.baseUrl}/tools/call`, {
            method: "POST",
            headers: { "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({ clientId: "client-drop", name: "slow_tool", arguments: {} }),
        });
        await sse.nextEvent((evt) => evt.event === "tool");

        // 客户端主动断开 SSE 连接：会话必须回收且挂起的工具调用立即失败返回
        sse.disconnect();

        const callResp = await callPromise;
        assert.equal(callResp.status, 400);
        const errPayload = await callResp.json();
        assert.match(errPayload.error, /画布已断开/);

        // 等待服务端关闭回调清理完毕后 sessions 为空，可重新建立新会话
        await new Promise((resolve) => setTimeout(resolve, 20));
        assert.equal(server.instance.sessions.size, 0);
    } finally {
        await server.close();
    }
});

test("视频取帧：参数校验、analysisId 续取闭环与异常区间错误透传", async () => {
    const readerCalls = [];
    const server = await startAgentServer({
        videoFrameReader: async (upload, opts, _signal, acknowledge) => {
            readerCalls.push({ isUrl: typeof upload === "string", opts });
            if (opts.startMs < 0 || (opts.endMs !== undefined && opts.endMs <= opts.startMs)) {
                throw new Error("视频取帧区间无效");
            }
            acknowledge();
            return [
                { type: "text", text: JSON.stringify({ analysisId: opts.analysisId, nextStartMs: 2000 }) },
                { type: "text", text: "视频时间 0 毫秒" },
            ];
        },
    });
    try {
        const sse = await openSseClient({ port: server.port, clientId: "client-video" });
        await sse.nextEvent((evt) => evt.comment === ": connected");
        await fetch(`${server.baseUrl}/connect`, {
            method: "POST",
            headers: { Origin: ORIGIN_A, "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({ clientId: "client-video", canvasId: "canvas-v", videoMedia: true, tools: [] }),
        });

        // 1. 参数校验：缺 nodeId / 未传 newAnalysis 且无 analysisId / 同时传 newAnalysis+analysisId / 不存在的 analysisId
        const invalidCases = [
            { args: { newAnalysis: true }, want: /缺少视频节点标识/ },
            { args: { nodeId: "v-1" }, want: /首次调用请传 newAnalysis: true/ },
            { args: { nodeId: "v-1", newAnalysis: true, analysisId: "an-dup" }, want: /不能传 analysisId/ },
            { args: { nodeId: "v-1", analysisId: "an-missing" }, want: /视频分析任务不存在/ },
        ];
        for (const tc of invalidCases) {
            const resp = await fetch(`${server.baseUrl}/tools/call`, {
                method: "POST",
                headers: { "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
                body: JSON.stringify({ clientId: "client-video", name: "extract_video_frames", arguments: tc.args }),
            });
            const body = await resp.json();
            assert.match(String(body.error), tc.want);
        }

        // 2. 首次取帧成功并分配 analysisId
        const firstCall = fetch(`${server.baseUrl}/tools/call`, {
            method: "POST",
            headers: { "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({
                clientId: "client-video",
                name: "extract_video_frames",
                arguments: { nodeId: "v-1", newAnalysis: true, startMs: 0, endMs: 2000 },
            }),
        });
        const firstEvent = await sse.nextEvent((evt) => evt.event === "tool");
        const assignedAnalysisId = firstEvent.data.arguments.analysisId;
        assert.ok(assignedAnalysisId);

        const uploadResp = await fetch(
            `${server.baseUrl}/result?clientId=client-video&requestId=${encodeURIComponent(firstEvent.data.requestId)}`,
            {
                method: "POST",
                headers: {
                    Origin: ORIGIN_A,
                    "Content-Type": "application/octet-stream",
                    "x-canvas-agent-token": TEST_TOKEN,
                },
                body: Buffer.from("fake-mp4-bytes"),
            },
        );
        assert.equal(uploadResp.status, 200);

        const firstResult = await (await firstCall).json();
        assert.equal(firstResult.content.length, 2);
        assert.equal(JSON.parse(firstResult.content[0].text).analysisId, assignedAnalysisId);

        // 3. 携带 analysisId 但传无效时间区间（endMs <= startMs）时正确返回错误并清理 pending
        const badRangeCall = fetch(`${server.baseUrl}/tools/call`, {
            method: "POST",
            headers: { "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({
                clientId: "client-video",
                name: "extract_video_frames",
                arguments: { nodeId: "v-1", analysisId: assignedAnalysisId, startMs: 3000, endMs: 1000 },
            }),
        });
        const secondEvent = await sse.nextEvent((evt) => evt.event === "tool");
        await fetch(`${server.baseUrl}/result`, {
            method: "POST",
            headers: { Origin: ORIGIN_A, "Content-Type": "application/json", "x-canvas-agent-token": TEST_TOKEN },
            body: JSON.stringify({
                clientId: "client-video",
                requestId: secondEvent.data.requestId,
                videoUrl: "https://cdn.example.com/demo.mp4",
            }),
        });
        const badRangeResult = await (await badRangeCall).json();
        assert.match(String(badRangeResult.error), /视频取帧区间无效/);
        assert.equal(readerCalls.length, 2);
        assert.equal(server.instance.sessions.get("client-video")?.toolsPending.size, 0);

        sse.disconnect();
    } finally {
        await server.close();
    }
});
