"use client";

import { useEffect, useRef, useState } from "react";
import { IframeRelay, readInitialHostContext, withInitialHostContext } from "@ali/qwenwork-app-sdk/browser";

import { QWEN_PORTAL_BUSINESS_PATH, resolveQwenPortalOrigin } from "@/lib/qwen/config";

/**
 * 千问 Portal Relay 入口。
 * 宿主清单应登记本页 URL（如 https://ai.meifannao.cn/qwen-portal）。
 * 内层业务页通过 qw.connect({ portalOrigin }) 建链。
 */
export default function QwenPortalPage() {
    const frameRef = useRef<HTMLIFrameElement>(null);
    const [status, setStatus] = useState("正在准备 Relay…");

    useEffect(() => {
        const frame = frameRef.current;
        if (!frame) return;

        const portalOrigin = resolveQwenPortalOrigin();
        const businessOrigin = portalOrigin;
        const initialEnvironment = readInitialHostContext();
        const businessUrl = withInitialHostContext(
            `${businessOrigin}${QWEN_PORTAL_BUSINESS_PATH}${typeof window !== "undefined" ? window.location.search : ""}`,
            initialEnvironment,
        );

        let relay: IframeRelay | undefined;
        let canceled = false;

        const start = async () => {
            const initialLoad = new Promise<void>((resolve) => {
                frame.addEventListener("load", () => resolve(), { once: true });
            });
            // 先挂空文档，便于 IframeRelay 绑定 contentWindow，再 start 后切业务 URL。
            frame.src = "about:blank";
            await initialLoad;
            if (canceled) return;

            relay = new IframeRelay(frame.contentWindow!, {
                targetOrigin: businessOrigin,
                iframe: frame,
                handshakeTimeoutMs: 60_000,
            });
            relay.onerror = (error) => {
                setStatus(`中继错误：${error.name} · ${error.message}`);
            };
            relay.onclose = () => setStatus("Relay 已关闭");
            await relay.start();
            if (canceled) return;
            setStatus("Relay 已绑定，正在加载画布…");
            frame.src = businessUrl;
        };

        void start().catch((error) => {
            setStatus(`Portal 启动失败：${error instanceof Error ? error.message : String(error)}`);
        });

        return () => {
            canceled = true;
            void relay?.close();
        };
    }, []);

    return (
        <div className="flex h-dvh w-full flex-col bg-background text-foreground">
            <div className="shrink-0 border-b border-stone-200 px-4 py-2 text-xs text-stone-500 dark:border-stone-800 dark:text-stone-400">
                千问 Portal · {status}
            </div>
            <iframe
                ref={frameRef}
                title="没烦恼创作"
                name="qwen-business-relay"
                className="min-h-0 w-full flex-1 border-0"
                sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-downloads"
            />
        </div>
    );
}
