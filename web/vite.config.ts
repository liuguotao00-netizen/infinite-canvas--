import { cpSync, existsSync, readFileSync } from "node:fs";
import { dirname, extname, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, loadEnv, type Plugin } from "vite";
import { parseChangelog } from "./src/features/layout/lib/release";

const webDir = dirname(fileURLToPath(import.meta.url));
const repoRoot = resolve(webDir, "..");

function readReleaseEnv() {
    let version = "dev";
    let releases = "[]";
    try {
        version = readFileSync(resolve(repoRoot, "VERSION"), "utf8").trim() || "dev";
    } catch {
        /* optional in partial checkouts */
    }
    try {
        releases = JSON.stringify(parseChangelog(readFileSync(resolve(repoRoot, "CHANGELOG.md"), "utf8")));
    } catch {
        /* optional */
    }
    return { version, releases };
}

/** 提取 node_modules 包名（支持 scoped 包与嵌套路径），用于稳定长效分包。 */
function nodeModulePackageName(id: string): string | null {
    const normalized = id.replace(/\\/g, "/");
    const marker = "/node_modules/";
    const lastIndex = normalized.lastIndexOf(marker);
    if (lastIndex < 0) return null;
    const rest = normalized.slice(lastIndex + marker.length);
    const parts = rest.split("/");
    if (!parts[0]) return null;
    if (parts[0].startsWith("@") && parts[1]) return `${parts[0]}/${parts[1]}`;
    return parts[0];
}

const REACT_CORE_PACKAGES = new Set([
    "react",
    "react-dom",
    "scheduler",
    "react-router",
    "react-router-dom",
    "@tanstack/react-query",
    "@tanstack/query-core",
    "zustand",
    "use-sync-external-store",
    // 极小公共运行时 helper 固定在首屏基础层，防止被懒加载重型分包误吸附造成首屏反向 preload。
    "clsx",
    "@babel/runtime",
    "react-is",
    "tslib",
]);

/** 仅首屏与通用弹窗共用、体积受控的 Ant Design 基础引擎层（不含 Table/DatePicker/Tree/ProComponents 等管理端重型组件）。 */
const ANTD_CORE_PACKAGES = new Set([
    "@ant-design/cssinjs",
    "@ant-design/cssinjs-utils",
    "@ant-design/colors",
    "@ant-design/fast-color",
    "@ctrl/tinycolor",
    "stylis",
    "dayjs",
    "@rc-component/util",
    "@rc-component/context",
    "@rc-component/portal",
    "@rc-component/motion",
    "@rc-component/resize-observer",
    "@rc-component/trigger",
    "@rc-component/overflow",
    "@rc-component/tooltip",
    "@rc-component/dialog",
    "@rc-component/dropdown",
    "@rc-component/notification",
    "throttle-debounce",
    "compute-scroll-into-view",
    "scroll-into-view-if-needed",
    "is-mobile",
]);

const ADMIN_CHART_PACKAGES = new Set([
    "recharts",
    "recharts-scale",
    "victory-vendor",
    "decimal.js-light",
]);

const MARKDOWN_CORE_PACKAGES = new Set([
    "streamdown",
    "@assistant-ui/react",
    "@assistant-ui/react-streamdown",
    "unified",
    "vfile",
    "vfile-message",
    "unist-util-visit",
    "unist-util-is",
    "mdast-util-from-markdown",
    "mdast-util-to-hast",
    "hast-util-to-jsx-runtime",
    "micromark",
]);

/**
 * 按依赖域划分稳定 vendor 分包：
 * - 首屏核心仅包含 React 基础栈与 Ant Design 轻量样式/浮层引擎，不包含虚拟列表与管理端重型组件；
 * - 管理端专属重型依赖（ProComponents / Recharts / CodeMirror）与画布/内容重型依赖（Tiptap / Markdown / Leafer / Three / FFmpeg）
 *   各自独立按需懒加载，且零反向依赖首屏。
 */
function resolveManualChunk(id: string): string | undefined {
    const normalized = id.replace(/\\/g, "/");
    // 将 Vite 运行时 preload-helper / commonjsHelpers 钉在首屏核心 vendor-react，避免被懒加载分包吸走导致首屏反向 preload。
    if (normalized.includes("vite/preload-helper") || normalized.includes("commonjsHelpers")) {
        return "vendor-react";
    }
    const pkg = nodeModulePackageName(normalized);
    if (!pkg) return undefined;

    if (REACT_CORE_PACKAGES.has(pkg)) return "vendor-react";
    if (ANTD_CORE_PACKAGES.has(pkg) || pkg.startsWith("@emotion/")) return "vendor-antd-core";
    if (pkg === "@ant-design/pro-components" || pkg.startsWith("@ant-design/pro-")) return "vendor-antd-pro";
    if (ADMIN_CHART_PACKAGES.has(pkg) || pkg.startsWith("d3-")) return "vendor-admin-charts";
    if (
        pkg === "codemirror" ||
        pkg === "style-mod" ||
        pkg === "@uiw/react-codemirror" ||
        pkg.startsWith("@uiw/codemirror-") ||
        pkg.startsWith("@codemirror/") ||
        pkg.startsWith("@lezer/")
    ) {
        return "vendor-admin-editor";
    }
    if (pkg === "w3c-keyname") return "vendor-keyname";
    if (pkg.startsWith("@tiptap/") || pkg.startsWith("prosemirror-") || pkg === "orderedmap" || pkg === "rope-sequence") {
        return "vendor-tiptap";
    }
    if (pkg === "@excalidraw/excalidraw" || pkg.startsWith("@excalidraw/")) {
        return "vendor-excalidraw";
    }
    if (pkg === "leafer-ui" || pkg.startsWith("@leafer")) return "vendor-media";
    if (pkg === "three") return "vendor-media-panorama";
    if (pkg.startsWith("@ffmpeg/") || pkg === "demucs-web" || pkg === "onnxruntime-web" || pkg.startsWith("@mediapipe/")) return "vendor-media-codec";
    if (
        MARKDOWN_CORE_PACKAGES.has(pkg) ||
        pkg.startsWith("remark-") ||
        pkg.startsWith("rehype-") ||
        pkg.startsWith("micromark-") ||
        pkg.startsWith("mdast-") ||
        pkg.startsWith("hast-")
    ) {
        return "vendor-markdown";
    }
    return undefined;
}

export default defineConfig(({ mode }) => {
    const env = loadEnv(mode, repoRoot, "");
    const apiTarget = (env.API_BASE_URL || process.env.API_BASE_URL || "http://127.0.0.1:8080").replace(/\/$/, "");
    const { version, releases } = readReleaseEnv();
    const excalidrawDistDir = resolve(webDir, "node_modules/@excalidraw/excalidraw/dist/prod");
    const excalidrawAssetDirs = ["fonts", "locales", "data"];
    const excalidrawMimeByExt: Record<string, string> = {
        ".woff2": "font/woff2",
        ".woff": "font/woff",
        ".ttf": "font/ttf",
        ".json": "application/json; charset=utf-8",
        ".js": "application/javascript; charset=utf-8",
        ".css": "text/css; charset=utf-8",
    };
    /** 自托管 Excalidraw 静态字体与本地化资产，消除私有化/内网部署下的外网 CDN 依赖。 */
    const excalidrawLocalAssetsPlugin = (): Plugin => ({
        name: "excalidraw-local-assets",
        configureServer(server) {
            server.middlewares.use("/excalidraw-assets", (req, res, next) => {
                const rawPath = (req.url || "").split("?")[0] || "";
                const cleaned = rawPath.replace(/^\/+/, "");
                if (!cleaned || cleaned.includes("..")) {
                    next();
                    return;
                }
                const target = resolve(excalidrawDistDir, cleaned);
                if (!target.startsWith(excalidrawDistDir + sep) || !existsSync(target)) {
                    next();
                    return;
                }
                try {
                    const content = readFileSync(target);
                    res.setHeader("Content-Type", excalidrawMimeByExt[extname(target).toLowerCase()] || "application/octet-stream");
                    res.setHeader("Cache-Control", "public, max-age=3600");
                    res.end(content);
                } catch {
                    next();
                }
            });
        },
        closeBundle() {
            const targetBase = resolve(webDir, "dist/excalidraw-assets");
            for (const dir of excalidrawAssetDirs) {
                const src = resolve(excalidrawDistDir, dir);
                if (!existsSync(src)) continue;
                cpSync(src, resolve(targetBase, dir), {
                    recursive: true,
                    filter: (srcPath) => !srcPath.split("/").pop()?.startsWith("._"),
                });
            }
        },
    });

    return {
        plugins: [react(), tailwindcss(), excalidrawLocalAssetsPlugin()],
        // Demucs 分离 Worker 使用 ES 模块并按需加载 ONNX/WASM。
        worker: { format: "es" },
        resolve: {
            alias: {
                "@": resolve(webDir, "src"),
            },
        },
        optimizeDeps: {
            // 启动时完整扫描全部懒加载路由源码（排除测试），杜绝首次进入 /admin 或 /bridge 时动态重编译触发 504 Outdated Optimize Dep。
            entries: ["index.html", "src/**/*.{ts,tsx}", "!src/**/*.test.{ts,tsx}", "!src/**/*.spec.{ts,tsx}"],
            include: ["@ant-design/pro-components", "antd", "file-saver", "fflate"],
        },
        // Avoid clashing with the /assets product route.
        build: {
            outDir: "dist",
            assetsDir: "static",
            emptyOutDir: true,
            rollupOptions: {
                output: {
                    manualChunks: resolveManualChunk,
                },
            },
        },
        define: {
            "import.meta.env.VITE_APP_VERSION": JSON.stringify(version),
            "import.meta.env.VITE_APP_RELEASES": JSON.stringify(releases),
        },
        server: {
            host: "0.0.0.0",
            port: 3000,
            proxy: {
                "/api": {
                    target: apiTarget,
                    // 保留浏览器原始 Host/Origin，让后端同源 CSRF 校验在开发代理下也能通过。
                    changeOrigin: false,
                    ws: true,
                    timeout: 300_000,
                    proxyTimeout: 300_000,
                },
            },
        },
        preview: {
            host: true,
            port: 3000,
            proxy: {
                "/api": {
                    target: apiTarget,
                    // 保留浏览器原始 Host/Origin，让后端同源 CSRF 校验在开发代理下也能通过。
                    changeOrigin: false,
                    ws: true,
                    timeout: 300_000,
                    proxyTimeout: 300_000,
                },
            },
        },
    };
});
