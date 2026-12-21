import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { analyzeProject, describeNonInteractiveMode, updateBaseline, writeBaseline } from "./check-boundaries.mjs";

function createFixture(t, files) {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "mfn-boundaries-"));
    const srcRoot = path.join(root, "src");
    for (const [rel, content] of Object.entries(files)) {
        const full = path.join(srcRoot, rel);
        fs.mkdirSync(path.dirname(full), { recursive: true });
        fs.writeFileSync(full, content);
    }
    t.after(() => fs.rmSync(root, { recursive: true, force: true }));
    return { srcRoot, baselinePath: path.join(root, "baseline.json") };
}

function keysOf(result) {
    return new Set(result.violations.map((item) => item.key));
}

test("excludes AppleDouble sidecar files and ignored directories", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "lib/a.ts": "export default 1;",
        "lib/._a.ts": "ignored",
        "node_modules/pkg/index.ts": "export const pkg = 1;",
        "dist/bundle.js": "export const dist = 1;",
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    assert.equal(result.fileCount, 1);
    assert.deepEqual(result.errors, []);
});

test("bans axios and legacy localforage imports", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "lib/a.ts": 'import axios from "axios";\nimport localforage from "localforage";\nexport const a = axios;\n',
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    const keys = keysOf(result);
    assert.ok(keys.has("no-axios|lib/a.ts|axios"));
    assert.ok(keys.has("legacy-storage|lib/a.ts|localforage"));
    assert.ok(result.errors.length >= 2);
});

test("scans dynamic import and require but keeps type-only import separate", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "stores/use-x.ts": "export const x = 1;",
        "lib/dyn.ts": 'export async function load() {\n  const a = await import("@/stores/use-x");\n  const b = require("@/stores/use-x");\n  return [a, b];\n}\n',
        "lib/type-only.ts": 'export type X = import("@/stores/use-x").X;\n',
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    const counts = result.violationCounts;
    assert.equal(counts.get("dynamic-import-stores|lib/dyn.ts|@/stores/use-x"), 2);
    assert.equal(counts.get("dynamic-import-stores|lib/type-only.ts|@/stores/use-x"), undefined);
    // 类型引用仍受旧层边界约束（lib 不得依赖 stores），因此会有 layer-boundary。
    assert.equal(counts.get("layer-boundary|lib/type-only.ts|@/stores/use-x:stores"), 1);
});

test("bare fetch is only allowed in shared/api/client.ts", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "services/api/request.ts": 'export const a = () => fetch("/api/a");\n',
        "shared/api/client.ts": 'export const b = () => window.fetch("/api/b");\n',
        "lib/other.ts": 'export const c = () => fetch("/api/c");\nexport const d = () => globalThis["fetch"]("/api/d");\n',
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    const counts = result.violationCounts;
    assert.equal(counts.get("no-bare-fetch|services/api/request.ts|fetch"), 1);
    assert.equal(counts.get("no-bare-fetch|shared/api/client.ts|fetch"), undefined);
    assert.equal(counts.get("no-bare-fetch|lib/other.ts|fetch"), 2);
});

test("enforces feature public entry, feature isolation and shared boundaries", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "features/workbench/index.ts": "export const workbench = 1;",
        "features/workbench/internal/secret.ts": "export const secret = 1;",
        "features/canvas/internal/local.ts": "export const local = 1;",
        "states/use-x.ts": "export const x = 1;",
        "stores/use-x.ts": "export const x = 1;",
        "services/old.ts": "export const old = 1;",
        "features/canvas/bad.ts": [
            'import { secret } from "@/features/workbench/internal/secret";',
            'import { workbench } from "@/features/workbench/index";',
            'import { local } from "@/features/canvas/internal/local";',
            'import { x } from "@/stores/use-x";',
            'import { app } from "@/app/page";',
        ].join("\n"),
        "shared/bad.ts": [
            'import { workbench } from "@/features/workbench/index";',
            'import { x } from "@/stores/use-x";',
            'import { old } from "@/services/old";',
            'import { app } from "@/app/page";',
        ].join("\n"),
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    const keys = keysOf(result);
    assert.ok(keys.has("feature-boundary|features/canvas/bad.ts|@/features/workbench/internal/secret:deep"));
    assert.ok(!keys.has("feature-boundary|features/canvas/bad.ts|@/features/workbench/index:deep"));
    assert.ok(!keys.has("feature-boundary|features/canvas/bad.ts|@/features/canvas/internal/local:deep"));
    assert.ok(keys.has("feature-boundary|features/canvas/bad.ts|@/stores/use-x:stores"));
    assert.ok(keys.has("feature-boundary|features/canvas/bad.ts|@/app/page:app"));
    assert.ok(keys.has("shared-boundary|shared/bad.ts|@/features/workbench/index:forbidden"));
    assert.ok(keys.has("shared-boundary|shared/bad.ts|@/stores/use-x:forbidden"));
    assert.ok(keys.has("shared-boundary|shared/bad.ts|@/services/old:legacy"));
    assert.ok(keys.has("shared-boundary|shared/bad.ts|@/app/page:forbidden"));
});

test("enforces 1200 line limit with generated/test exemptions and shrink-only baseline", (t) => {
    const lines = (count) => Array.from({ length: count }, (_, i) => `// line ${i}`).join("\n");
    const { srcRoot, baselinePath } = createFixture(t, {
        "lib/big.ts": lines(1210),
        "lib/ok.ts": lines(1199),
        "lib/generated.generated.ts": lines(1500),
        "lib/generated.test.ts": lines(1500),
    });
    let result = analyzeProject({ srcRoot, baselinePath });
    assert.ok(result.errors.some((err) => err.includes("lib/big.ts") && err.includes("超过阈值")));
    assert.ok(!result.errors.some((err) => err.includes("generated")));

    writeBaseline(baselinePath, {
        version: 1,
        violations: {},
        largeFiles: { "lib/big.ts": 1210 },
    });
    result = analyzeProject({ srcRoot, baselinePath });
    assert.ok(!result.errors.some((err) => err.includes("lib/big.ts")));

    fs.writeFileSync(path.join(srcRoot, "lib/big.ts"), lines(1212));
    result = analyzeProject({ srcRoot, baselinePath });
    assert.ok(result.errors.some((err) => err.includes("基线允许上限 1210")));
});

test("baseline allows existing violation counts but rejects any new violation", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "lib/a.ts": 'import axios from "axios";\nexport const a = axios;\n',
    });
    let initial = analyzeProject({ srcRoot, baselinePath });
    writeBaseline(baselinePath, initial.currentBaseline);
    let result = analyzeProject({ srcRoot, baselinePath });
    assert.deepEqual(result.errors, []);

    fs.writeFileSync(path.join(srcRoot, "lib/a.ts"), 'import axios from "axios";\nimport localforage from "localforage";\nexport const a = [axios, localforage];\n');
    result = analyzeProject({ srcRoot, baselinePath });
    assert.ok(result.errors.some((err) => err.includes("legacy-storage")));
});

test("detects static cycles, direct indexedDB usage, and custom queue/state machine classes", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "lib/a.ts": 'import { b } from "./b";\nexport const a = b;\n',
        "lib/b.ts": 'import { a } from "./a";\nexport const b = a;\n',
        "lib/idb.ts": 'indexedDB.open("demo");\nclass CustomQueue {}\nfunction WorkflowStateMachine() {}\n',
        "lib/safe.ts": 'export const featureDetect = typeof window.indexedDB !== "undefined";\n',
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    assert.ok(result.violations.some((item) => item.kind === "static-cycle"));
    const counts = result.violationCounts;
    assert.equal(counts.get("no-custom-indexeddb|lib/idb.ts|indexedDB"), 1);
    assert.ok(counts.has("no-custom-runtime|lib/idb.ts|CustomQueue"));
    assert.ok(counts.has("no-custom-runtime|lib/idb.ts|WorkflowStateMachine"));
    assert.equal(counts.get("no-custom-indexeddb|lib/safe.ts|indexedDB"), undefined);
});

test("emits a runtime dependency graph", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "lib/a.ts": 'import { b } from "./b";\nexport default b;\n',
        "lib/b.ts": "const b = 1;\nexport default b;\n",
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    assert.ok(result.graphEdges.includes("lib/a.ts -> lib/b.ts"));
    assert.deepEqual(result.errors, []);
});


test("detects handwritten promise queues, retry loops, manual SSE and unused exports", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "lib/queue.ts": [
            'const tails = new Map<string, Promise<void>>();',
            'let syncTail: Promise<void> = Promise.resolve();',
            'export function run() { syncTail = syncTail.then(() => undefined).then(() => undefined); return tails; }',
        ].join("\n"),
        "lib/retry.ts": "export async function go() { for (let attempt = 0; attempt < 3; attempt++) { try { await Promise.resolve(); } catch { await new Promise((r) => setTimeout(r, 10)); } } }\n",
        "lib/sse.ts": 'export function parse(block: string) { for (const line of block.split("\\n\\n")) { if (line.startsWith("data:")) return line; } return ""; }\n',
        "lib/a.ts": "export const used = 1;\nexport const unused = 2;\n",
        "lib/b.ts": 'import { used } from "./a";\nexport const b = used;\n',
        "lib/clean.ts": 'import PQueue from "p-queue";\nexport const queue = new PQueue({ concurrency: 1 });\n',
        "lib/index.ts": "export const barrelOnly = 1;\n",
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    const keys = keysOf(result);
    assert.ok(keys.has("no-custom-runtime|lib/queue.ts|promise-map-queue"));
    assert.ok(keys.has("no-custom-runtime|lib/queue.ts|promise-tail-chain"));
    assert.ok(keys.has("no-custom-runtime|lib/retry.ts|manual-retry-loop"));
    assert.ok(keys.has("no-custom-runtime|lib/sse.ts|manual-sse-parser"));
    assert.ok(keys.has("unused-export|lib/a.ts|unused"));
    assert.ok(!keys.has("unused-export|lib/a.ts|used"));
    assert.ok(!result.violations.some((item) => item.rel === "lib/clean.ts" && item.kind === "no-custom-runtime"));
    // index 桶不再整体豁免未使用导出检查。
    assert.ok(keys.has("unused-export|lib/index.ts|barrelOnly"));
});

test("detects feature-level cycles and direction matrix violations", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "features/alpha/index.ts": 'import { beta } from "@/features/beta";\nexport const alpha = beta;\n',
        "features/beta/index.ts": 'import { alpha } from "@/features/alpha";\nexport const beta = alpha + 1;\n',
        "features/auth/index.ts": 'import { canvas } from "@/features/canvas";\nexport const auth = canvas;\n',
        "features/canvas/index.ts": "export const canvas = 1;\n",
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    const keys = keysOf(result);
    assert.ok([...keys].some((key) => key.startsWith("feature-cycle|")));
    assert.ok(keys.has("feature-direction|features/auth|auth->canvas"));
});

test("rejects feature -> runtime reverse imports for static, type-only and dynamic imports while allowing app", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "features/runtime/index.ts": "export const runtime = 1;\n",
        "features/canvas/index.ts": [
            'import { runtime } from "@/features/runtime";',
            'export type RT = import("@/features/runtime").RT;',
            'export async function load() { return import("@/features/runtime"); }',
            "export const value = runtime;",
        ].join("\n"),
        "app/main.tsx": 'import { runtime } from "@/features/runtime";\nexport const app = runtime;\n',
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    const counts = result.violationCounts;
    assert.equal(counts.get("runtime-reverse-import|features/canvas/index.ts|@/features/runtime"), 3);
    assert.equal(counts.get("runtime-reverse-import|app/main.tsx|@/features/runtime"), undefined);
});

test("rejects export * barrels and namespace imports no longer exempt unused exports", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "lib/a.ts": "export const used = 1;\nexport const unused = 2;\n",
        "lib/index.ts": 'export * from "./a";\nexport const barrelOnly = 3;\n',
        "lib/consumer.ts": 'import * as ns from "./a";\nexport const value = ns.used;\n',
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    const keys = keysOf(result);
    assert.ok(keys.has("barrel-export-star|lib/index.ts|./a"));
    assert.ok(keys.has("unused-export|lib/index.ts|barrelOnly"));
    assert.ok(keys.has("unused-export|lib/a.ts|unused"));
    assert.ok(!keys.has("unused-export|lib/a.ts|used"));
});

test("rejects type-only and dynamic deep feature imports", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "features/workbench/index.ts": "export const workbench = 1;\nexport type Work = { id: string };\n",
        "features/workbench/internal/secret.ts": "export const secret = 1;\nexport type Secret = string;\n",
        "features/canvas/bad.ts": [
            'import type { Work } from "@/features/workbench";',
            'export type T = import("@/features/workbench/internal/secret").Secret;',
            'export async function load() { return import("@/features/workbench/internal/secret"); }',
            "export const w: Work | null = null;",
        ].join("\n"),
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    const counts = result.violationCounts;
    assert.equal(counts.get("feature-boundary|features/canvas/bad.ts|@/features/workbench/internal/secret:deep"), 2);
    assert.equal(counts.get("feature-boundary|features/canvas/bad.ts|@/features/workbench:deep"), undefined);
});

test("detects arbitrary promise tail chains and nested Map Promise queues", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "lib/tail.ts": [
            "let sync = Promise.resolve();",
            "export function run() { sync = sync.then(() => undefined); return sync; }",
            "const locks = new Map<string, Promise<Array<string>>>();",
            "export const value = locks;",
        ].join("\n"),
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    const counts = result.violationCounts;
    assert.ok(counts.has("no-custom-runtime|lib/tail.ts|promise-tail-chain"));
    assert.ok(counts.has("no-custom-runtime|lib/tail.ts|promise-map-queue"));
});

test("--update-baseline refuses to add new violation or large-file baseline entries or grow counts", (t) => {
    const lines = (count) => Array.from({ length: count }, (_, i) => `// line ${i}`).join("\n");
    const { srcRoot, baselinePath } = createFixture(t, {
        "lib/a.ts": 'import axios from "axios";\nimport axios2 from "axios";\nconsole.log(axios, axios2);\n',
        "lib/big.ts": lines(1250),
    });
    writeBaseline(baselinePath, { version: 1, violations: {}, largeFiles: {} });
    const before = fs.readFileSync(baselinePath, "utf8");
    const result = analyzeProject({ srcRoot, baselinePath });
    assert.ok(result.errors.length > 0);

    // 当前基线为空：任何新增都必须报错拒绝，且不得写入基线文件。
    const initial = updateBaseline({ baselinePath, currentBaseline: result.currentBaseline, env: {}, isTTY: true });
    assert.equal(initial.ok, false);
    assert.equal(initial.written, false);
    assert.ok(initial.errors.some((err) => err.includes("禁止新增违规基线项") && err.includes("no-axios|lib/a.ts|axios")));
    assert.ok(initial.errors.some((err) => err.includes("禁止新增大文件基线项") && err.includes("lib/big.ts")));
    assert.equal(fs.readFileSync(baselinePath, "utf8"), before);

    // 基线已有项：违规次数或大文件行数增长同样被拒绝。
    writeBaseline(baselinePath, {
        version: 1,
        violations: { "no-axios|lib/a.ts|axios": 1 },
        largeFiles: { "lib/big.ts": 1240 },
    });
    const grownBefore = fs.readFileSync(baselinePath, "utf8");
    const grown = updateBaseline({ baselinePath, currentBaseline: result.currentBaseline, env: {}, isTTY: true });
    assert.equal(grown.ok, false);
    assert.equal(grown.written, false);
    assert.ok(grown.errors.some((err) => err.includes("禁止基线违规次数增长")));
    assert.ok(grown.errors.some((err) => err.includes("禁止大文件基线行数增长")));
    assert.equal(fs.readFileSync(baselinePath, "utf8"), grownBefore);
});

test("--update-baseline removes stale entries and shrinks existing baseline items", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "lib/a.ts": 'import axios from "axios";\nconsole.log(axios);\n',
    });
    writeBaseline(baselinePath, {
        version: 1,
        violations: {
            "no-axios|lib/a.ts|axios": 2,
            "legacy-storage|lib/gone.ts|localforage": 1,
        },
        largeFiles: { "lib/old-big.ts": 1300 },
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    const update = updateBaseline({ baselinePath, currentBaseline: result.currentBaseline, env: {}, isTTY: true });
    assert.equal(update.ok, true);
    assert.equal(update.written, true);
    assert.ok(update.removed.some((note) => note.includes("legacy-storage|lib/gone.ts|localforage")));
    assert.ok(update.removed.some((note) => note.includes("lib/old-big.ts")));
    assert.ok(update.shrunk.some((note) => note.includes("no-axios|lib/a.ts|axios: 2 -> 1")));
    const saved = JSON.parse(fs.readFileSync(baselinePath, "utf8"));
    assert.deepEqual(saved, {
        version: 1,
        violations: { "no-axios|lib/a.ts|axios": 1 },
        largeFiles: {},
    });
    // 清理/缩减后的基线仍可通过边界检查。
    assert.deepEqual(analyzeProject({ srcRoot, baselinePath }).errors, []);

    // 再次更新应幂等且不重复写入。
    const again = updateBaseline({ baselinePath, currentBaseline: result.currentBaseline, env: {}, isTTY: true });
    assert.equal(again.ok, true);
    assert.equal(again.written, false);
});

test("--update-baseline is rejected in CI and non-interactive terminals", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, { "lib/a.ts": "console.log(1);\n" });
    writeBaseline(baselinePath, { version: 1, violations: {}, largeFiles: {} });
    const result = analyzeProject({ srcRoot, baselinePath });

    const inCI = updateBaseline({ baselinePath, currentBaseline: result.currentBaseline, env: { CI: "true" }, isTTY: true });
    assert.equal(inCI.ok, false);
    assert.equal(inCI.written, false);
    assert.ok(inCI.errors.some((err) => err.includes("CI 环境")));
    const nonTty = updateBaseline({ baselinePath, currentBaseline: result.currentBaseline, env: {}, isTTY: false });
    assert.equal(nonTty.ok, false);
    assert.equal(nonTty.written, false);
    assert.ok(nonTty.errors.some((err) => err.includes("非交互终端")));
    assert.equal(describeNonInteractiveMode({ CI: "1" }, true).includes("CI"), true);
    assert.equal(describeNonInteractiveMode({ CI: "false" }, true), "");
    assert.equal(describeNonInteractiveMode({}, true), "");
});

