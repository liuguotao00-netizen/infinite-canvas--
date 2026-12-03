"use client";

import qw from "@ali/qwenwork-app-sdk";

import { QWEN_OPEN_APP_ID, resolveQwenPortalOrigin } from "@/lib/qwen/config";
import {
    QWAPP_SHELL_CHANNEL,
    getParentOrigin,
    isQwenShellEmbed,
    postToQwenShell,
} from "@/lib/qwen/shell-bridge";

export type QwenHostBridge = {
    connected: boolean;
    connect: (options?: { portalOrigin?: string; timeoutMs?: number }) => Promise<void>;
    getAuthorizationCode: () => Promise<string>;
    updateModelContextText: (text: string) => Promise<void>;
    sendUserMessage: (text: string) => Promise<void>;
    registerTool: typeof qw.registerTool;
    sendToolListChanged: typeof qw.sendToolListChanged;
    close: () => Promise<void>;
};

let connecting: Promise<void> | null = null;
let connected = false;
let shellAuthCode = "";
let shellMode = false;

type ToolHandler = (args: Record<string, unknown>) => unknown | Promise<unknown>;

const shellToolHandlers = new Map<string, ToolHandler>();
const authWaiters = new Set<{
    resolve: (code: string) => void;
    reject: (error: Error) => void;
    timer: number;
}>();

function readAuthCode(result: unknown): string {
    if (!result || typeof result !== "object") return "";
    const record = result as Record<string, unknown>;
    for (const key of ["authorizationCode", "authCode", "code"]) {
        const value = record[key];
        if (typeof value === "string" && value.trim()) return value.trim();
    }
    return "";
}

function settleAuth(code: string) {
    shellAuthCode = code;
    for (const waiter of authWaiters) {
        window.clearTimeout(waiter.timer);
        waiter.resolve(code);
    }
    authWaiters.clear();
}

let shellAuthRejected: Error | null = null;

function rejectAuthWaiters(error: Error) {
    shellAuthRejected = error;
    for (const waiter of authWaiters) {
        window.clearTimeout(waiter.timer);
        waiter.reject(error);
    }
    authWaiters.clear();
}

function onShellMessage(event: MessageEvent) {
    if (event.source !== window.parent) return;
    const data = event.data as {
        channel?: string;
        type?: string;
        authorizationCode?: string;
        reason?: string;
        callId?: string;
        name?: string;
        args?: Record<string, unknown>;
    };
    if (!data || data.channel !== QWAPP_SHELL_CHANNEL) return;

    if (data.type === "auth" && typeof data.authorizationCode === "string") {
        settleAuth(data.authorizationCode.trim());
        return;
    }

    if (data.type === "authUnavailable") {
        rejectAuthWaiters(new Error(data.reason || "QWAPP 壳未能提供授权码"));
        return;
    }

    if (data.type === "toolCall" && data.callId && data.name) {
        const handler = shellToolHandlers.get(data.name);
        void (async () => {
            try {
                if (!handler) throw new Error(`未注册工具：${data.name}`);
                const result = await handler(data.args || {});
                postToQwenShell({ type: "toolResult", callId: data.callId, ok: true, result });
            } catch (error) {
                postToQwenShell({
                    type: "toolResult",
                    callId: data.callId,
                    ok: false,
                    error: error instanceof Error ? error.message : String(error),
                });
            }
        })();
    }
}

function ensureShellListener() {
    if (typeof window === "undefined") return;
    window.removeEventListener("message", onShellMessage);
    window.addEventListener("message", onShellMessage);
}

async function connectViaShell(_timeoutMs = 60_000) {
    ensureShellListener();
    shellMode = true;
    postToQwenShell({ type: "ready" }, getParentOrigin() || "*");
    connected = true;
}

async function waitForShellAuth(timeoutMs: number) {
    if (shellAuthCode) return shellAuthCode;
    if (shellAuthRejected) throw shellAuthRejected;
    return await new Promise<string>((resolve, reject) => {
        const timer = window.setTimeout(() => {
            authWaiters.delete(waiter);
            reject(new Error("等待 QWAPP 壳授权码超时"));
        }, timeoutMs);
        const waiter = { resolve, reject, timer };
        authWaiters.add(waiter);
        postToQwenShell({ type: "ready" }, getParentOrigin() || "*");
    });
}

function registerToolViaShell(
    name: string,
    meta: Parameters<typeof qw.registerTool>[1],
    handler: Parameters<typeof qw.registerTool>[2],
) {
    shellToolHandlers.set(name, handler as ToolHandler);
    postToQwenShell({
        type: "registerTool",
        name,
        meta: meta as Record<string, unknown>,
    });
    return {
        remove() {
            shellToolHandlers.delete(name);
            postToQwenShell({ type: "removeTool", name });
        },
    };
}

export const qwenHostBridge: QwenHostBridge = {
    get connected() {
        return connected;
    },
    async connect(options = {}) {
        if (connected) return;
        if (connecting) return connecting;
        connecting = (async () => {
            if (isQwenShellEmbed()) {
                await connectViaShell(options.timeoutMs ?? 60_000);
                return;
            }
            const portalOrigin = options.portalOrigin || resolveQwenPortalOrigin();
            await qw.connect({
                portalOrigin,
                timeout: options.timeoutMs ?? 60_000,
            });
            connected = true;
            shellMode = false;
        })();
        try {
            await connecting;
        } finally {
            connecting = null;
        }
    },
    async getAuthorizationCode() {
        if (shellMode || isQwenShellEmbed()) {
            return waitForShellAuth(60_000);
        }
        const result = await qw.auth.getAuthorizationCode({ appId: QWEN_OPEN_APP_ID });
        const code = readAuthCode(result);
        if (!code) throw new Error("宿主未返回授权码");
        return code;
    },
    async updateModelContextText(text: string) {
        if (shellMode || isQwenShellEmbed()) {
            postToQwenShell({ type: "updateModelContext", text });
            return;
        }
        await qw.updateModelContext({
            content: [{ type: "text", text }],
        });
    },
    async sendUserMessage(text: string) {
        if (shellMode || isQwenShellEmbed()) {
            postToQwenShell({ type: "sendMessage", text });
            return;
        }
        await qw.sendMessage({
            role: "user",
            content: [{ type: "text", text }],
        });
    },
    registerTool: ((...args: Parameters<typeof qw.registerTool>) => {
        if (shellMode || isQwenShellEmbed()) {
            return registerToolViaShell(args[0], args[1], args[2]);
        }
        return qw.registerTool(...args);
    }) as typeof qw.registerTool,
    sendToolListChanged: ((...args: Parameters<typeof qw.sendToolListChanged>) => {
        if (shellMode || isQwenShellEmbed()) {
            postToQwenShell({ type: "sendToolListChanged" });
            return Promise.resolve();
        }
        return qw.sendToolListChanged(...args);
    }) as typeof qw.sendToolListChanged,
    async close() {
        if (!connected) return;
        try {
            if (!shellMode) await qw.close();
        } finally {
            connected = false;
            shellMode = false;
            shellToolHandlers.clear();
        }
    },
};

export function getQw() {
    return qw;
}
