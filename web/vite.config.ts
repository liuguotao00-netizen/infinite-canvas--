import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, loadEnv } from "vite";
import { parseChangelog } from "./src/shared/lib/release";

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

export default defineConfig(({ mode }) => {
    const env = loadEnv(mode, repoRoot, "");
    const apiTarget = (env.API_BASE_URL || process.env.API_BASE_URL || "http://127.0.0.1:8080").replace(/\/$/, "");
    const { version, releases } = readReleaseEnv();

    return {
        plugins: [react(), tailwindcss()],
        resolve: {
            alias: {
                "@": resolve(webDir, "src"),
            },
        },
        // Avoid clashing with the /assets product route.
        build: {
            outDir: "dist",
            assetsDir: "static",
            emptyOutDir: true,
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
