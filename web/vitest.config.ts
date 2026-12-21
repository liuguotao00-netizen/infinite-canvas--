import { fileURLToPath, URL } from "node:url";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

export default defineConfig({
    plugins: [react()],
    resolve: {
        alias: {
            "@": fileURLToPath(new URL("./src", import.meta.url)),
        },
    },
    test: {
        environment: "jsdom",
        setupFiles: ["./src/test/setup.ts"],
        include: ["src/**/*.test.{ts,tsx}"],
        // 排除 macOS AppleDouble 侧车文件，避免测试收集器误扫二进制资源叉。
        exclude: ["**/node_modules/**", "**/dist/**", "**/._*"],
        restoreMocks: true,
        clearMocks: true,
    },
});
