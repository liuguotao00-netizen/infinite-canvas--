import { spawn } from "node:child_process";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { createInterface } from "node:readline";
import { ReplyStream, suggestionPrompt } from "./suggestions.mjs";

const require = createRequire(import.meta.url);
// 延迟解析 Codex CLI 路径，避免模块导入期即强依赖可选依赖包，同时支持测试注入。
function resolveCodexBinary() {
    return join(dirname(require.resolve("@openai/codex/package.json")), "bin/codex.js");
}

// 仅向 Codex 子进程透传运行必需的最小环境变量白名单，防止宿主机凭据（如数据库 DSN、云密钥、服务 Token）泄漏。
const CODEX_ENV_ALLOWLIST = [
    "PATH",
    "HOME",
    "LANG",
    "LC_ALL",
    "TMPDIR",
    "TEMP",
    "TMP",
    "USER",
    "LOGNAME",
    "SHELL",
    "TERM",
    "XDG_CONFIG_HOME",
    "XDG_CACHE_HOME",
    "XDG_DATA_HOME",
    "XDG_STATE_HOME",
    "SYSTEMROOT",
    "SystemRoot",
    "COMSPEC",
    "ComSpec",
    "USERPROFILE",
    "APPDATA",
    "LOCALAPPDATA",
    "HOMEDRIVE",
    "HOMEPATH",
    "PATHEXT",
    "CODEX_HOME",
    "OPENAI_API_KEY",
    "OPENAI_BASE_URL",
    "OPENAI_ORG_ID",
    "OPENAI_PROJECT",
    "HTTP_PROXY",
    "HTTPS_PROXY",
    "NO_PROXY",
    "http_proxy",
    "https_proxy",
    "no_proxy",
    "NODE_EXTRA_CA_CERTS",
    "SSL_CERT_FILE",
    "SSL_CERT_DIR",
];

/** 构造最小化 Codex CLI 环境变量白名单，绝不继承宿主机全量 process.env。 */
export function buildCodexEnv(sourceEnv = process.env, platform = process.platform) {
    const env = {};
    if (sourceEnv && typeof sourceEnv === "object") {
        for (const key of CODEX_ENV_ALLOWLIST) {
            const value = sourceEnv[key];
            if (typeof value === "string" && value.length > 0) {
                env[key] = value;
            }
        }
    }
    if (!env.PATH && platform !== "win32") {
        env.PATH = "/usr/local/bin:/usr/bin:/bin";
    }
    return env;
}

export class CodexClient {
    replies = new ReplyStream();
    pending = new Map();
    approvals = new Set();
    nextId = 0;
    stopped = false;

    constructor(emit, options = {}) {
        const spawnProcess = options.spawnProcess ?? spawn;
        const binary = options.binaryPath ?? resolveCodexBinary();
        this.platform = options.platform ?? process.platform;
        this.killProcess = options.killProcess ?? ((pid, sig) => process.kill(pid, sig));
        this.killGraceMs = options.killGraceMs ?? 2_000;
        this.emit = emit;
        this.child = spawnProcess(process.execPath, [binary, "app-server", "--disable", "image_generation"], {
            stdio: ["pipe", "pipe", "pipe"],
            detached: this.platform !== "win32",
            windowsHide: true,
            env: buildCodexEnv(options.env ?? process.env, this.platform),
        });
        this.rl = createInterface({ input: this.child.stdout });
        this.rl.on("line", (line) => {
            try {
                const message = JSON.parse(line);
                if (!message || typeof message !== "object") return;
                if (message.method) {
                    if (message.id !== undefined) this.approvals.add(message.id);
                    if (message.method === "serverRequest/resolved" && message.params?.requestId !== undefined) {
                        this.approvals.delete(message.params.requestId);
                    }
                    if (this.replies.accept(message)) this.emit("rpc", message);
                } else {
                    const pending = this.pending.get(message.id);
                    if (!pending) return;
                    clearTimeout(pending.timer);
                    this.pending.delete(message.id);
                    if (message.error) pending.reject(new Error(message.error?.message || "Codex 请求失败"));
                    else {
                        this.replies.cleanHistory(message.result);
                        pending.resolve(message.result);
                    }
                }
            } catch (error) {
                this.close(new Error("Codex 输出解析失败：" + error.message));
            }
        });
        this.child.stderr?.resume();
        this.child.stdin?.on("error", (error) => this.close(error));
        this.child.on("error", (error) => this.close(error));
        this.child.on("exit", (code) => this.close(new Error("Codex 已退出：" + code)));
        this.ready = this.request("initialize", {
            clientInfo: { name: "mfncanvas", title: "没烦恼创作", version: "0.1.6" },
            capabilities: { experimentalApi: true, requestAttestation: false },
        }).then(() => this.write({ method: "initialized" }));
    }

    write(message) {
        if (this.stopped) throw new Error("Codex 已断开");
        this.child.stdin.write(JSON.stringify(message) + "\n");
    }

    request(method, params) {
        if (method === "thread/start" || method === "thread/resume") {
            const safeParams = params && typeof params === "object" ? params : {};
            const instructions = typeof safeParams.developerInstructions === "string" ? safeParams.developerInstructions : "";
            params = { ...safeParams, developerInstructions: instructions + suggestionPrompt };
        }
        return new Promise((resolve, reject) => {
            const id = ++this.nextId;
            const timer = setTimeout(() => {
                this.close(new Error("Codex 请求超时：" + method));
            }, 90000);
            this.pending.set(id, { resolve, reject, timer });
            try { this.write({ id, method, params }); }
            catch (error) {
                clearTimeout(timer);
                this.pending.delete(id);
                reject(error);
            }
        });
    }

    reply(id, result, error) {
        if (!this.approvals.delete(id)) return;
        this.write(error ? { id, error } : { id, result });
    }

    close(error = new Error("画布连接已关闭")) {
        if (this.stopped) return;
        this.stopped = true;
        const disconnectError = error instanceof Error ? error : new Error(error?.message || "画布连接已关闭");
        for (const pending of this.pending.values()) {
            clearTimeout(pending.timer);
            pending.reject(disconnectError);
        }
        this.pending.clear();
        this.approvals.clear();
        // 流关闭时清理所有未完成轮次缓存，防止长时间运行累积内存。
        this.replies.close();
        this.rl?.close();
        this.child?.stdin?.destroy?.();
        this.child?.stdout?.destroy?.();
        this.child?.stderr?.destroy?.();
        const isAlive = this.child?.pid && this.child.exitCode === null && this.child.signalCode === null;
        if (this.platform === "win32" && isAlive) {
            spawn("taskkill", ["/PID", String(this.child.pid), "/T", "/F"], { windowsHide: true, stdio: "ignore" })
                .on("error", () => this.child?.kill?.());
        } else if (this.platform !== "win32" && isAlive) {
            // 非 Windows 对进程组（-pid）先发 SIGTERM，2s 宽限期后升级 SIGKILL，防止孙进程孤儿泄漏。
            const pgid = -this.child.pid;
            let groupSignaled = false;
            try {
                this.killProcess(pgid, "SIGTERM");
                groupSignaled = true;
            } catch (err) {
                if (err?.code !== "ESRCH") {
                    try { this.child?.kill?.("SIGTERM"); } catch { /* ignore */ }
                } else {
                    try { this.child?.kill?.("SIGTERM"); } catch { /* ignore */ }
                }
            }
            if (groupSignaled) {
                const forceTimer = setTimeout(() => {
                    if (this.child?.exitCode !== null || this.child?.signalCode !== null) return;
                    try {
                        this.killProcess(pgid, "SIGKILL");
                    } catch (err) {
                        if (err?.code !== "ESRCH") {
                            try { this.child?.kill?.("SIGKILL"); } catch { /* ignore */ }
                        }
                    }
                }, this.killGraceMs);
                forceTimer.unref?.();
                this.child?.once?.("exit", () => clearTimeout(forceTimer));
            }
        } else {
            this.child?.kill?.();
        }
        this.emit("rpc", { method: "bridge/disconnected", params: { message: disconnectError.message } });
    }
}
