import type { NextConfig } from "next";
import { PHASE_DEVELOPMENT_SERVER } from "next/constants";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, resolve } from "node:path";
import { parseChangelog } from "@/lib/release";

const webDir = dirname(fileURLToPath(import.meta.url));
const localVersion = readFileSync(resolve(webDir, "../VERSION"), "utf8").trim() || "dev";
const localChangelog = readFileSync(resolve(webDir, "../CHANGELOG.md"), "utf8");

function frameAncestorsCSP(): string {
    const configured = (process.env.QWEN_FRAME_ANCESTORS || process.env.NEXT_PUBLIC_QWEN_FRAME_ANCESTORS || "")
        .split(/[\s,]+/)
        .map((item) => item.trim())
        .filter(Boolean);
    // QWAPP View 祖先常为不透明/自定义 origin，仅写 qwapp: 仍可能被拦 → 白屏。
    // * 允许安装包 iframe 嵌入；也可用 QWEN_FRAME_ANCESTORS 覆盖收紧。
    const defaults = [
        "'self'",
        "*",
        "https://*.qwenwork.cn",
        "https://qwenwork.cn",
        "https://*.mulerun.cn",
        "qwapp:",
    ];
    const origins = [...new Set([...defaults, ...configured])];
    return `frame-ancestors ${origins.join(" ")}`;
}

export default function nextConfig(phase: string): NextConfig {
    const isDev = phase === PHASE_DEVELOPMENT_SERVER;
    const releases = parseChangelog(localChangelog);

    return {
        output: "standalone",
        // 允许被千问 / QWAPP 等跨源壳嵌入时访问开发资源
        allowedDevOrigins: isDev ? ["127.0.0.1", "localhost", "*.qwenwork.cn", "*.mulerun.cn"] : [],
        typescript: {
            ignoreBuildErrors: true,
        },
        env: {
            NEXT_PUBLIC_APP_VERSION: localVersion,
            NEXT_PUBLIC_APP_RELEASES: JSON.stringify(releases),
        },
        async headers() {
            return [
                {
                    source: "/:path*",
                    headers: [
                        // 允许千问宿主 / Portal 嵌套；勿再设 X-Frame-Options: DENY。
                        { key: "Content-Security-Policy", value: frameAncestorsCSP() },
                    ],
                },
            ];
        },
    };
}
