import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { analyzeProject } from "./check-boundaries.mjs";

function createFixture(t, files) {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "mfn-boundaries-"));
    const srcRoot = path.join(root, "src");
    for (const [rel, content] of Object.entries(files)) {
        const full = path.join(srcRoot, rel);
        fs.mkdirSync(path.dirname(full), { recursive: true });
        fs.writeFileSync(full, content);
    }
    t.after(() => fs.rmSync(root, { recursive: true, force: true }));
    return { srcRoot };
}

function keysOf(result) {
    return new Set(result.violations.map((item) => item.key));
}

test("画布纯域禁止从相对路径、别名、重导出和异步入口反向访问宿主", (t) => {
    const cases = {
        "editor/document.ts": 'export { x } from "../workspace/hooks/use-x";',
        "editor/history.ts": 'import("@/features/canvas/lib/../stores/session");',
        "connection/policy.ts": 'import type { Drag } from "react";',
        "interaction/coordinator.ts": 'import "zustand/vanilla";',
        "viewport/geometry.ts": 'import "./browser";',
        "media/domain/media.ts": 'import "../application/actions";',
        "media/application/actions.ts": 'import("../adapters/browser");',
        "generation/domain/config.ts": 'import "../../workspace/components/panel";',
        "generation/application/retry.ts": 'require("../../../../shared/api/client");',
    };
    const fixture = createFixture(t, Object.fromEntries(Object.entries(cases).map(([key, value]) => [`features/canvas/${key}`, value])));
    const bad = analyzeProject(fixture).violations.filter(({ kind }) => kind === "canvas-core-dependency");
    assert.deepEqual(bad.map(({ rel }) => rel).sort(), Object.keys(cases).map((key) => `features/canvas/${key}`).sort());
});

test("画布纯域不能读 DOM、网络、帧时钟；shared 类型也不能反向引用 feature", (t) => {
    const result = analyzeProject(createFixture(t, {
        "features/canvas/viewport/geometry.ts": 'document.querySelector("main"); globalThis["fetch"]("/"); requestAnimationFrame(run); new WebSocket(url);',
        "shared/types/media.ts": 'export type { Source } from "../../features/canvas/media/domain/media";',
    }));
    assert.deepEqual(result.violations.filter((v) => v.kind === "canvas-core-browser").map((v) => v.detail).sort(), ["WebSocket", "document", "fetch", "requestAnimationFrame"]);
    assert.ok(result.violations.some((v) => v.kind === "shared-boundary"));
});

test("画布展示层禁用直接编解码、Worker、旧策略与重复镜头", (t) => {
    const result = analyzeProject(createFixture(t, {
        "features/canvas/components/dialog.tsx": 'import("@ffmpeg/ffmpeg"); new Worker(url); import "./decode?worker";',
        "features/canvas/workspace/[id]/hooks/use-canvas-interactions.ts": 'function reasonFor() {} const getConnectionDropTarget = () => 1; new ViewportController();',
        "features/canvas/workspace/[id]/hooks/use-canvas-history.ts": 'new CanvasEditor();',
        "features/canvas/workspace/components/panel.ts": 'import "mediabunny"; import "./canvas-node-prompt-config"; useCanvasViewportTransition(); function buildNodeConfig() {}',
    }));
    for (const [kind, count] of Object.entries({ "canvas-ui-adapter": 3, "canvas-duplicate-implementation": 4, "canvas-removed-path": 2, "canvas-session-owner": 2 })) {
        assert.equal(result.violations.filter((v) => v.kind === kind).length, count, kind);
    }
});

test("允许文档端口、泛型产物、浏览器适配器、组合根及普通组件同名属性", (t) => {
    const result = analyzeProject(createFixture(t, {
        "features/canvas/editor/document.ts": 'export default function apply(document: Port) { document.commit(document.read()); }',
        "features/canvas/media/application/actions.ts": 'export default class Actions<Image, Audio> { convert(input: Image): Audio { return input as unknown as Audio; } }',
        "features/canvas/media/adapters/ffmpeg.ts": 'import "@ffmpeg/ffmpeg"; export default function run() { return new Worker(url); }',
        "features/canvas/viewport/browser.ts": 'export default function tick(cb: FrameRequestCallback) { window.requestAnimationFrame(cb); }',
        "features/canvas/rendering/browser/live.ts": 'export default function mount() { return document.querySelector("main"); }',
        "features/canvas/workspace/[id]/hooks/use-canvas-editor.ts": 'import "../../../media/adapters/browser"; export default function boot() { return new CanvasEditor(); }',
        "features/canvas/workspace/components/panel.ts": 'export default function panel() { const label = "buildNodeConfig"; tools.reasonFor(); const type = Kind.Audio; return [label, type]; }',
    }));
    assert.deepEqual(result.errors, []);
});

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

test("enforces strict 1200 line limit with generated/test exemptions and zero baseline tolerance", (t) => {
    const lines = (count) => [...Array.from({ length: count - 1 }, (_, i) => `// line ${i}`), "export default 1;"].join("\n");
    const { srcRoot } = createFixture(t, {
        "lib/big.ts": lines(1210),
        "lib/ok.ts": lines(1199),
        "lib/generated.generated.ts": lines(1500),
        "lib/generated.test.ts": lines(1500),
    });
    const result = analyzeProject({ srcRoot });
    assert.ok(result.errors.some((err) => err.includes("lib/big.ts") && err.includes("超过阈值")));
    assert.ok(!result.errors.some((err) => err.includes("lib/ok.ts")));
    assert.ok(!result.errors.some((err) => err.includes("generated")));
});

test("rejects any violation with zero tolerance (no baseline exemptions)", (t) => {
    const { srcRoot } = createFixture(t, {
        "lib/a.ts": 'import axios from "axios";\nimport localforage from "localforage";\nexport const a = [axios, localforage];\n',
    });
    const result = analyzeProject({ srcRoot });
    assert.ok(result.errors.some((err) => err.includes("no-axios")));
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



test("enforces terminal architecture layering and hard-cut legacy bans", (t) => {
    const { srcRoot, baselinePath } = createFixture(t, {
        "features/canvas/lib/bad-domain.ts": [
            'import { useState } from "react";',
            'import { useCanvasStore } from "@/features/canvas";',
            'import { apiGet } from "@/shared/api/client";',
            "export const bad = [useState, useCanvasStore, apiGet];",
        ].join("\n"),
        "features/canvas/lib/ok-domain.ts": [
            'import type { CanvasProject } from "@/shared/types/canvas";',
            'import type { CanvasOperation } from "@/shared/api/user-data";',
            "export const ok = (project: CanvasProject, operation: CanvasOperation) => [project, operation];",
        ].join("\n"),
        "features/canvas/services/bad-app.ts": [
            'import { useAssetStore } from "@/features/asset-state";',
            'import { getClientRuntime } from "@/shared/runtime-bridge";',
            "export const bad = [useAssetStore, getClientRuntime];",
        ].join("\n"),
        "features/canvas/services/canvas-media-assets.ts": [
            'import { saveRemoteUserDataNow } from "@/shared/runtime-bridge";',
            'import { canvasEditLeases } from "./canvas-edit-leases";',
            "export const bad = [saveRemoteUserDataNow, canvasEditLeases];",
        ].join("\n"),
        "features/canvas/services/user-data-sync.ts": [
            'const parsed = JSON.parse("{}");',
            "export const compat = parsed.version === 1;",
        ].join("\n"),
        "features/canvas/services/sync/second-queue.ts": 'const queue = new PQueue({ concurrency: 1 });\nexport const q = queue;\n',
        "features/canvas/workspace/components/canvas-collaboration-layer.tsx": [
            'import { useCanvasStore } from "@/features/canvas/stores/use-canvas-store";',
            'import { writeCanvasStorageDocument } from "@/shared/lib/indexed-db-storage";',
            "export const bad = [useCanvasStore, writeCanvasStorageDocument];",
        ].join("\n"),
        "features/canvas/workspace/[id]/hooks/use-canvas-project-restore.ts": 'import { canvasEditLeases } from "@/features/canvas/services/canvas-edit-leases";\nexport const bad = () => canvasEditLeases.input("c", "n");\n',
        "features/canvas/workspace/[id]/hooks/use-canvas-selection-controller.ts": [
            'import { useCanvasStore } from "@/features/canvas";',
            "export function bad(store: { updateProject: (id: string, patch: object) => void }) { store.updateProject('p', {}); return useCanvasStore; }",
        ].join("\n"),
        "features/canvas/workspace/components/mfncanvas.tsx": 'export function legacyGrid() { return applyViewportToDom; }',
        "features/canvas/workspace/components/canvas-node.tsx": 'export const legacyResize = () => window.addEventListener("mousemove", () => undefined);',
        "features/canvas/workspace/components/legacy-draft.tsx": "export const legacyDraft = () => mouseWorld;",
        "features/canvas/lib/legacy-selection.ts": "export const legacySelection = { additive: true };",
        "features/canvas/workspace/legacy-viewport-focus.ts": "export const legacy = () => [focusAnimationRef, getAgentNodesBounds, viewportAnimationRef];",
        "features/canvas/workspace/bad-ui.tsx": [
            'import { useAssetStore } from "@/features/asset-state";',
            "export function add(asset: object) { useAssetStore.getState().addAsset(asset as never); useAssetStore.setState({}); }",
        ].join("\n"),
        "features/canvas/workspace/ok-ui.tsx": [
            'import { useAssetStore } from "@/features/asset-state";',
            "export const read = () => useAssetStore.getState().assets;",
            'import { attachCanvasNodeAsset } from "@/features/canvas/lib/old";',
            "export const legacy = attachCanvasNodeAsset;",
        ].join("\n"),
        "shared/api/user-data.ts": "export type CanvasEditProof = { nodeId: string; field: string; sessionId: string; token: string };\n",
        "features/canvas/workspace/agent/server-events.ts": [
            "export function reduce(payload: { code?: string }) {",
            '  switch (payload.code) { case "tool_completed": if (payload.code === "waiting_approval") return { status: "waiting" }; }',
            "}",
        ].join("\n"),
        "features/canvas/services/shadow-store.ts": 'import { create } from "zustand";\nexport const shadow = create(() => ({ nodes: [] }));\n',
        "features/canvas/stores/use-canvas-store.ts": 'import { create } from "zustand";\nexport const useCanvasStore = create(() => ({ projects: [] }));\n',
    });
    const result = analyzeProject({ srcRoot, baselinePath });
    const keys = keysOf(result);
    assert.ok(keys.has("domain-boundary|features/canvas/lib/bad-domain.ts|react"));
    assert.ok(keys.has("domain-boundary|features/canvas/lib/bad-domain.ts|@/features/canvas"));
    assert.ok(keys.has("domain-boundary|features/canvas/lib/bad-domain.ts|@/shared/api/client"));
    assert.ok(![...keys].some((key) => key.startsWith("domain-boundary|features/canvas/lib/ok-domain.ts")));
    assert.ok(keys.has("application-boundary|features/canvas/services/bad-app.ts|@/features/asset-state"));
    assert.ok(keys.has("application-boundary|features/canvas/services/bad-app.ts|@/shared/runtime-bridge"));
    assert.ok(keys.has("media-service-boundary|features/canvas/services/canvas-media-assets.ts|@/shared/runtime-bridge"));
    assert.ok(keys.has("media-service-boundary|features/canvas/services/canvas-media-assets.ts|./canvas-edit-leases"));
    assert.ok(keys.has("legacy-compat|features/canvas/services/user-data-sync.ts|compat"));
    assert.ok(keys.has("second-sync-queue|features/canvas/services/sync/second-queue.ts|PQueue"));
    assert.ok(keys.has("collab-layer-boundary|features/canvas/workspace/components/canvas-collaboration-layer.tsx|@/features/canvas/stores/use-canvas-store"));
    assert.ok(keys.has("drag-preview-boundary|features/canvas/workspace/[id]/hooks/use-canvas-selection-controller.ts|updateProject"));
    assert.ok(keys.has("interaction-hardcut|features/canvas/workspace/components/mfncanvas.tsx|viewport-grid-dual-track"));
    assert.ok(keys.has("interaction-hardcut|features/canvas/workspace/components/canvas-node.tsx|resize-window-listener"));
    assert.ok(keys.has("legacy-draft-state|features/canvas/workspace/components/legacy-draft.tsx|mouseWorld"));
    assert.ok(keys.has("selection-additive|features/canvas/lib/legacy-selection.ts|additive"));
    assert.ok(keys.has("interaction-hardcut|features/canvas/workspace/legacy-viewport-focus.ts|legacy-viewport-focus"));
    assert.ok(keys.has("lease-input-source|features/canvas/workspace/[id]/hooks/use-canvas-project-restore.ts|input"));
    assert.ok(keys.has("ui-asset-write|features/canvas/workspace/bad-ui.tsx|asset-store-write"));
    assert.ok(!keys.has("ui-asset-write|features/canvas/workspace/ok-ui.tsx|asset-store-write"));
    assert.ok(keys.has("legacy-media-helper|features/canvas/workspace/ok-ui.tsx|helper"));
    assert.ok(keys.has("field-lease|shared/api/user-data.ts|field"));
    assert.ok(keys.has("legacy-event|features/canvas/workspace/agent/server-events.ts|tool_completed-waiting"));
    assert.ok(keys.has("shadow-document-store|features/canvas/services/shadow-store.ts|zustand"));
    assert.ok(!keys.has("shadow-document-store|features/canvas/stores/use-canvas-store.ts|zustand"));
});

test("通过相对路径 ../ 或路径折叠绕过边界规则同样会被规范解析后的 depRel 拦截", (t) => {
    const { srcRoot } = createFixture(t, {
        "shared/api/client.ts": "export const apiGet = () => null;\n",
        "shared/lib/indexed-db-storage.ts": "export const writeDoc = () => null;\n",
        "shared/runtime-bridge.ts": "export const getRuntime = () => null;\n",
        "features/asset-state/index.ts": "export const useAssetStore = { getState: () => ({ addAsset: () => undefined }) };\n",
        "features/workbench/internal/secret.ts": "export const secret = 1;\n",
        "features/canvas/stores/use-canvas-store.ts": "export const useCanvasStore = () => null;\n",
        "features/canvas/services/sync/session.ts": "export const syncSession = () => null;\n",
        "features/canvas/lib/relative-bypass.ts": [
            'import { useCanvasStore } from "../stores/use-canvas-store";',
            'import { apiGet } from "../../../shared/api/client";',
            'import { secret } from "@/features/canvas/lib/../../workbench/internal/secret";',
            "export const bad = [useCanvasStore, apiGet, secret];",
        ].join("\n"),
        "features/canvas/services/relative-app.ts": [
            'import { useCanvasStore } from "../stores/use-canvas-store";',
            'import { useAssetStore } from "../../asset-state";',
            'import { apiGet } from "../../../shared/api/client";',
            "export const bad = [useCanvasStore, useAssetStore, apiGet];",
        ].join("\n"),
        "features/canvas/services/canvas-media-assets.ts": [
            'import { apiGet } from "../../../shared/api/client";',
            'import { syncSession } from "../services/sync/session";',
            "export const bad = [apiGet, syncSession];",
        ].join("\n"),
        "features/canvas/workspace/components/canvas-collaboration-layer.tsx": [
            'import { useCanvasStore } from "../../stores/use-canvas-store";',
            'import { writeDoc } from "../../../../shared/lib/indexed-db-storage";',
            'import { getRuntime } from "../../../../shared/runtime-bridge";',
            "export const bad = [useCanvasStore, writeDoc, getRuntime];",
        ].join("\n"),
        "features/canvas/workspace/[id]/hooks/use-canvas-selection-controller.ts": [
            'import { useCanvasStore } from "../../../stores/use-canvas-store";',
            'import { syncSession } from "../../../services/sync/session";',
            'import { writeDoc } from "../../../../../shared/lib/indexed-db-storage";',
            "export const bad = [useCanvasStore, syncSession, writeDoc];",
        ].join("\n"),
        "features/canvas/workspace/ui-relative-bypass.tsx": [
            'import { apiGet } from "../../../shared/api/client";',
            'import { useAssetStore } from "../../asset-state";',
            "export const bad = () => { useAssetStore.getState().addAsset({}); return apiGet; };",
        ].join("\n"),
    });
    const result = analyzeProject({ srcRoot });
    const keys = keysOf(result);
    assert.ok(keys.has("domain-boundary|features/canvas/lib/relative-bypass.ts|../stores/use-canvas-store"));
    assert.ok(keys.has("domain-boundary|features/canvas/lib/relative-bypass.ts|../../../shared/api/client"));
    assert.ok(keys.has("feature-boundary|features/canvas/lib/relative-bypass.ts|@/features/canvas/lib/../../workbench/internal/secret:deep"));
    assert.ok(keys.has("application-boundary|features/canvas/services/relative-app.ts|../stores/use-canvas-store"));
    assert.ok(keys.has("application-boundary|features/canvas/services/relative-app.ts|../../asset-state"));
    assert.ok(keys.has("application-adapter-boundary|features/canvas/services/relative-app.ts|../../../shared/api/client"));
    assert.ok(keys.has("media-service-boundary|features/canvas/services/canvas-media-assets.ts|../../../shared/api/client"));
    assert.ok(keys.has("media-service-boundary|features/canvas/services/canvas-media-assets.ts|../services/sync/session"));
    assert.ok(keys.has("collab-layer-boundary|features/canvas/workspace/components/canvas-collaboration-layer.tsx|../../stores/use-canvas-store"));
    assert.ok(keys.has("collab-layer-boundary|features/canvas/workspace/components/canvas-collaboration-layer.tsx|../../../../shared/lib/indexed-db-storage"));
    assert.ok(keys.has("collab-layer-boundary|features/canvas/workspace/components/canvas-collaboration-layer.tsx|../../../../shared/runtime-bridge"));
    assert.ok(keys.has("drag-preview-boundary|features/canvas/workspace/[id]/hooks/use-canvas-selection-controller.ts|../../../stores/use-canvas-store"));
    assert.ok(keys.has("drag-preview-boundary|features/canvas/workspace/[id]/hooks/use-canvas-selection-controller.ts|../../../services/sync/session"));
    assert.ok(keys.has("drag-preview-boundary|features/canvas/workspace/[id]/hooks/use-canvas-selection-controller.ts|../../../../../shared/lib/indexed-db-storage"));
    assert.ok(keys.has("ui-api-boundary|features/canvas/workspace/ui-relative-bypass.tsx|../../../shared/api/client"));
    assert.ok(keys.has("ui-asset-write|features/canvas/workspace/ui-relative-bypass.tsx|asset-store-write"));
});

test("禁止重建或保留 src/shared/ui 目录及源码与导入", (t) => {
    // 1. 含源码文件与导入时拦截目录、文件及引用
    const withFiles = createFixture(t, {
        "shared/ui/select.tsx": "export const Select = () => null;\n",
        "app/page.tsx": 'import { Select } from "@/shared/ui/select";\nexport const Page = Select;\n',
    });
    const fileResult = analyzeProject(withFiles);
    const fileKeys = keysOf(fileResult);
    assert.ok(fileKeys.has("no-legacy-shared-ui|shared/ui|directory"));
    assert.ok(fileKeys.has("no-legacy-shared-ui|shared/ui/select.tsx|file"));
    assert.ok(fileKeys.has("no-legacy-shared-ui|app/page.tsx|@/shared/ui/select"));

    // 2. 即使仅存在空 src/shared/ui 目录也直接拦截
    const emptyDirFixture = createFixture(t, {
        "shared/components/ui/button.tsx": "export const Button = () => null;\n",
        "app/page.tsx": 'import { Button } from "@/shared/components/ui/button";\nexport default Button;\n',
    });
    fs.mkdirSync(path.join(emptyDirFixture.srcRoot, "shared", "ui"), { recursive: true });
    const emptyResult = analyzeProject(emptyDirFixture);
    assert.ok(keysOf(emptyResult).has("no-legacy-shared-ui|shared/ui|directory"));
});

test("动态 import() 参与运行时循环依赖检测", (t) => {
    const { srcRoot } = createFixture(t, {
        "shared/a.ts": 'import { b } from "./b";\nexport const a = () => b();\n',
        "shared/b.ts": 'export async function b() { const m = await import("./a"); return m.a; }\n',
    });
    const result = analyzeProject({ srcRoot });
    assert.ok(result.violations.some((item) => item.kind === "runtime-cycle"));
    assert.ok(result.cycleCount >= 1);
});

test("检测零导出死文件与仅被测试引用的死文件，放行副作用导入、Web Worker URL 与测试夹具", (t) => {
    const { srcRoot } = createFixture(t, {
        "shared/no-exports.ts": "function orphan() { return 1; }\n",
        "shared/side-effect.ts": "console.log('init');\n",
        "shared/worker.ts": "self.onmessage = () => undefined;\n",
        "shared/test-only.ts": "export const helper = () => 42;\n",
        "shared/test-only.test.ts": 'import { helper } from "./test-only";\nhelper();\n',
        "shared/demo-test-fixture.ts": "export const fixture = 1;\n",
        "shared/demo.test.ts": 'import { fixture } from "./demo-test-fixture";\nconsole.log(fixture);\n',
        "app/main.tsx": [
            'import "@/shared/side-effect";',
            'export const w = new Worker(new URL("../shared/worker.ts", import.meta.url));',
        ].join("\n"),
    });
    const result = analyzeProject({ srcRoot });
    const keys = keysOf(result);
    assert.ok(keys.has("dead-file|shared/no-exports.ts|no-exports"));
    assert.ok(keys.has("dead-file|shared/test-only.ts|test-only"));
    assert.ok(!keys.has("dead-file|shared/side-effect.ts|no-exports"));
    assert.ok(!keys.has("dead-file|shared/worker.ts|no-exports"));
    assert.ok(!keys.has("dead-file|shared/demo-test-fixture.ts|test-only"));
});

test("硬禁 workbench -> canvas 方向依赖", (t) => {
    const { srcRoot } = createFixture(t, {
        "features/canvas/index.ts": "export const canvas = 1;\n",
        "features/workbench/index.ts": 'import { canvas } from "@/features/canvas";\nexport const wb = canvas;\n',
    });
    const result = analyzeProject({ srcRoot });
    assert.ok(keysOf(result).has("feature-direction|features/workbench|workbench->canvas"));
});

test("禁止 app/ 深层穿透 feature 内部私有文件，允许 index/pages/bootstrap 公共入口", (t) => {
    const { srcRoot } = createFixture(t, {
        "features/canvas/index.ts": "export const store = 1;\n",
        "features/canvas/pages.ts": "export const Page = () => null;\n",
        "features/canvas/bootstrap.ts": "export const boot = () => undefined;\n",
        "features/canvas/workspace/private-panel.tsx": "export const Secret = () => null;\n",
        "app/ok.tsx": [
            'import { store } from "@/features/canvas";',
            'import { Page } from "@/features/canvas/pages";',
            'import { boot } from "@/features/canvas/bootstrap";',
            "export default function Ok() { return [store, Page, boot]; }",
        ].join("\n"),
        "app/bad.tsx": [
            'import { Secret } from "@/features/canvas/workspace/private-panel";',
            "export default function Bad() { return Secret(); }",
        ].join("\n"),
    });
    const result = analyzeProject({ srcRoot });
    const keys = keysOf(result);
    assert.ok(keys.has("app-feature-boundary|app/bad.tsx|@/features/canvas/workspace/private-panel:deep"));
    assert.ok(![...keys].some((k) => k.startsWith("app-feature-boundary|app/ok.tsx|")));
});

test("全仓唯一媒体入口守卫：禁止业务 JSX 写原生 <video>/<audio> 或手写解码器释放，放行权威组件与离屏工具", (t) => {
    const { srcRoot } = createFixture(t, {
        "shared/lib/media-decoder.ts": "export function releaseMediaElementDecoder(_media: unknown) {}\n",
        "shared/components/media/resource-media.tsx": [
            'import { releaseMediaElementDecoder } from "@/shared/lib/media-decoder";',
            "export function ResourceVideo() { releaseMediaElementDecoder(null); return <video />; }",
            "export function ResourceAudio() { return <audio />; }",
        ].join("\n"),
        "features/canvas/lib/offscreen-capture.ts": [
            'import { releaseMediaElementDecoder } from "@/shared/lib/media-decoder";',
            "export function capture() { releaseMediaElementDecoder(null); }",
        ].join("\n"),
        "features/canvas/workspace/bad-video.tsx": [
            'import { releaseMediaElementDecoder } from "@/shared/lib/media-decoder";',
            "export function BadVideo() { releaseMediaElementDecoder(null); return <video src='x' />; }",
        ].join("\n"),
        "features/canvas/workspace/bad-audio.tsx": "export function BadAudio() { return <audio src='a' />; }\n",
        "features/canvas/workspace/bad-wrapper.ts": "export const x = releaseVideoElementDecoder;\n",
        "app/entry.tsx": [
            'import { ResourceVideo, ResourceAudio } from "@/shared/components/media/resource-media";',
            'import { capture } from "@/features/canvas/lib/offscreen-capture";',
            "export default function Entry() { capture(); return [ResourceVideo, ResourceAudio]; }",
        ].join("\n"),
    });
    const result = analyzeProject({ srcRoot });
    const keys = keysOf(result);
    assert.ok(keys.has("no-raw-media-element|features/canvas/workspace/bad-video.tsx|video"));
    assert.ok(keys.has("no-ui-manual-media-decoder-release|features/canvas/workspace/bad-video.tsx|releaseMediaElementDecoder"));
    assert.ok(keys.has("no-raw-media-element|features/canvas/workspace/bad-audio.tsx|audio"));
    assert.ok(keys.has("no-ui-manual-media-decoder-release|features/canvas/workspace/bad-wrapper.ts|releaseVideoElementDecoder"));
    assert.ok(![...keys].some((k) => k.includes("shared/components/media/resource-media.tsx")));
    assert.ok(![...keys].some((k) => k.includes("features/canvas/lib/offscreen-capture.ts")));
});

test("Agent 四层整目录门禁：core/skills 纯 TS、primitives 零业务服务与 Store、shared 禁反导 agent/components、agent 禁反导 components", (t) => {
    const { srcRoot } = createFixture(t, {
        "shared/stores/use-theme-store.ts": "export const useThemeStore = () => ({});\n",
        "features/canvas/services/api/agent-run.ts": "export const run = () => null;\n",
        "features/canvas/workspace/primitives/ok-primitive.ts": "export const ok = 1;\n",
        "features/canvas/workspace/primitives/bad-store.ts": 'import { useThemeStore } from "@/shared/stores/use-theme-store";\nexport const x = useThemeStore;\n',
        "features/canvas/workspace/primitives/bad-service.ts": 'import { run } from "@/features/canvas/services/api/agent-run";\nexport const x = run;\n',
        "features/canvas/workspace/primitives/bad-shared.ts": 'import { Chip } from "../shared/chip";\nexport const x = Chip;\n',
        "features/canvas/workspace/shared/chip.tsx": "export const Chip = () => null;\n",
        "features/canvas/workspace/shared/bad-agent.ts": 'import { runCore } from "../agent/core/ctrl";\nexport const x = runCore;\n',
        "features/canvas/workspace/shared/bad-component.ts": 'import { Panel } from "../components/panel";\nexport const x = Panel;\n',
        "features/canvas/workspace/components/panel.tsx": "export const Panel = () => null;\n",
        "features/canvas/workspace/agent/hooks/use-x.ts": "export const useX = () => null;\n",
        "features/canvas/workspace/agent/ui/view.tsx": 'import { Panel } from "../../components/panel";\nexport const View = () => Panel();\n',
        "features/canvas/workspace/agent/core/ctrl.ts": "export const runCore = () => 1;\n",
        "features/canvas/workspace/agent/core/bad-react.ts": 'import { useState } from "react";\nexport const x = useState;\n',
        "features/canvas/workspace/agent/core/bad-hooks.ts": 'import { useX } from "../hooks/use-x";\nexport const x = useX;\n',
        "features/canvas/workspace/agent/core/bad-ui.ts": 'import { View } from "../ui/view";\nexport const x = View;\n',
        "features/canvas/workspace/agent/core/bad-primitives.ts": 'import { ok } from "../../primitives/ok-primitive";\nexport const x = ok;\n',
        "features/canvas/workspace/agent/core/bad-shared.ts": 'import { Chip } from "../../shared/chip";\nexport const x = Chip;\n',
        "features/canvas/workspace/agent/core/bad-tsx.tsx": "export const Bad = () => null;\n",
        "features/canvas/workspace/agent/skills/bad-skill.ts": 'import type { ReactNode } from "react";\nexport type X = ReactNode;\n',
    });
    const result = analyzeProject({ srcRoot });
    const l2Violations = result.violations.filter((v) => v.kind === "canvas-agent-l2-pure").map((v) => v.rel).sort();
    assert.deepEqual(l2Violations, [
        "features/canvas/workspace/agent/core/bad-hooks.ts",
        "features/canvas/workspace/agent/core/bad-primitives.ts",
        "features/canvas/workspace/agent/core/bad-react.ts",
        "features/canvas/workspace/agent/core/bad-shared.ts",
        "features/canvas/workspace/agent/core/bad-tsx.tsx",
        "features/canvas/workspace/agent/core/bad-ui.ts",
        "features/canvas/workspace/agent/skills/bad-skill.ts",
    ]);
    const primViolations = result.violations.filter((v) => v.kind === "canvas-primitives-boundary").map((v) => v.rel).sort();
    assert.deepEqual(primViolations, [
        "features/canvas/workspace/primitives/bad-service.ts",
        "features/canvas/workspace/primitives/bad-shared.ts",
        "features/canvas/workspace/primitives/bad-store.ts",
    ]);
    const sharedViolations = result.violations.filter((v) => v.kind === "canvas-shared-boundary").map((v) => v.rel).sort();
    assert.deepEqual(sharedViolations, [
        "features/canvas/workspace/shared/bad-agent.ts",
        "features/canvas/workspace/shared/bad-component.ts",
    ]);
    const reverseViolations = result.violations.filter((v) => v.kind === "canvas-agent-reverse-import").map((v) => v.rel).sort();
    assert.deepEqual(reverseViolations, [
        "features/canvas/workspace/agent/ui/view.tsx",
    ]);
});

test("web/scripts/**/*.mjs 自身纳入单文件 1200 行阈值自检", (t) => {
    const { srcRoot } = createFixture(t, {
        "lib/ok.ts": "export default 1;\n",
    });
    const projectRoot = path.dirname(srcRoot);
    const scriptsDir = path.join(projectRoot, "scripts");
    fs.mkdirSync(scriptsDir, { recursive: true });
    const bigScript = [...Array.from({ length: 1205 }, (_, i) => `// line ${i}`), "export const x = 1;"].join("\n");
    fs.writeFileSync(path.join(scriptsDir, "too-big.mjs"), bigScript);
    fs.writeFileSync(path.join(scriptsDir, "too-big.test.mjs"), bigScript);

    const result = analyzeProject({ srcRoot });
    assert.ok(result.errors.some((err) => err.includes("scripts/too-big.mjs") && err.includes("超过阈值")));
    assert.ok(!result.errors.some((err) => err.includes("scripts/too-big.test.mjs")));
});

test("shared 层其他生产文件禁止反向导入 shared/runtime-bridge（shared-no-runtime-bridge）", (t) => {
    const { srcRoot } = createFixture(t, {
        "shared/runtime-bridge.ts": "export const runTask = () => null;\n",
        "shared/media/bad-runner.ts": 'import { runTask } from "@/shared/runtime-bridge";\nexport const run = () => runTask();\n',
        "shared/runtime-bridge.test.ts": 'import { runTask } from "@/shared/runtime-bridge";\nrunTask();\n',
        "app/main.tsx": 'import { run } from "@/shared/media/bad-runner";\nexport const x = run;\n',
    });
    const result = analyzeProject({ srcRoot });
    const keys = keysOf(result);
    assert.ok(keys.has("shared-no-runtime-bridge|shared/media/bad-runner.ts|@/shared/runtime-bridge"));
    assert.ok(!keys.has("shared-no-runtime-bridge|shared/runtime-bridge.test.ts|@/shared/runtime-bridge"));
});
