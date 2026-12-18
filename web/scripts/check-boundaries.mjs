#!/usr/bin/env node
/**
 * 前端依赖边界检查：
 * 1. 非 app/ 目录不得静态引用 @/app/（样式入口 main.tsx -> app/globals.css 除外）
 * 2. lib/ 不得静态引用 @/stores/，且 lib/ services/ 不得引用 @/components/
 * 3. services/ 不得静态引用 @/stores/（统一通过 services/store-bridge 回调状态）
 * 4. 裸 fetch 只能出现在 services/api/request.ts（统一走 requestResponse / requestBlob）
 * 5. web/src 内不允许静态运行时文件级循环依赖
 */
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..", "src");
const SEP = path.sep;

function walk(dir, out = []) {
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) walk(full, out);
        else if (/\.(tsx?|mts)$/.test(entry.name) && !entry.name.endsWith(".d.ts")) out.push(full);
    }
    return out;
}

function resolveImport(fromFile, spec) {
    let base;
    if (spec.startsWith("@/")) base = path.join(root, spec.slice(2));
    else if (spec.startsWith(".")) base = path.resolve(path.dirname(fromFile), spec);
    else return null;
    for (const ext of ["", ".ts", ".tsx", "/index.ts", "/index.tsx"]) {
        const candidate = base + ext;
        if (fs.existsSync(candidate) && fs.statSync(candidate).isFile()) return candidate;
    }
    return null;
}

function stripComments(code) {
    return code.replace(/\/\*[\s\S]*?\*\//g, "").replace(/(^|[^:])\/\/.*$/gm, "$1");
}

// 仅用于裸 fetch 扫描时移除字符串/模板字面量，避免文案里的 fetch( 误报。
function stripStringLiterals(code) {
    let output = "";
    let quote = "";
    let escaped = false;
    for (let i = 0; i < code.length; i++) {
        const char = code[i];
        if (!quote) {
            if (char === '"' || char === "'" || char === "`") {
                quote = char;
                output += " ";
            } else {
                output += char;
            }
            continue;
        }
        if (escaped) {
            escaped = false;
            continue;
        }
        if (char === "\\") {
            escaped = true;
            continue;
        }
        if (char === quote) quote = "";
    }
    return output;
}

function collectImports(file) {
    const code = stripComments(fs.readFileSync(file, "utf8"));
    const runtime = [];
    const typeOnly = [];
    const runtimePatterns = [
        /^\s*import\s+(?!type\b)(?:[^;'"]*?\s+from\s+)?["']([^"']+)["']/gm,
        /^\s*export\s+(?!type\b)(?:[^;'"]*?\s+from\s+)["']([^"']+)["']/gm,
    ];
    const typePatterns = [
        /^\s*import\s+type\s+(?:[^;'"]*?\s+from\s+)?["']([^"']+)["']/gm,
        /^\s*export\s+type\s+(?:[^;'"]*?\s+from\s+)["']([^"']+)["']/gm,
    ];
    for (const re of runtimePatterns) for (const match of code.matchAll(re)) runtime.push(match[1]);
    for (const re of typePatterns) for (const match of code.matchAll(re)) typeOnly.push(match[1]);
    return { runtime, typeOnly };
}

function pathKind(rel) {
    if (rel.startsWith("app" + SEP)) return "app";
    if (rel.startsWith("lib" + SEP)) return "lib";
    if (rel.startsWith("services" + SEP)) return "services";
    if (rel.startsWith("components" + SEP)) return "components";
    if (rel.startsWith("stores" + SEP)) return "stores";
    return "other";
}

const files = walk(root);
const errors = [];
const graph = new Map();

for (const file of files) {
    const rel = path.relative(root, file);
    const kind = pathKind(rel);
    const { runtime, typeOnly } = collectImports(file);
    const raw = stripComments(fs.readFileSync(file, "utf8"));
    const forFetch = stripStringLiterals(raw);
    if (rel !== path.join("services", "api", "request.ts")) {
        const bareFetch = /(?:\b(?:window|globalThis|self)\.fetch\s*\(|(?<![\w$.])fetch\s*\(|\[\s*["']fetch["']\s*\]\s*\()/m;
        if (bareFetch.test(forFetch)) {
            errors.push(`${rel}: 禁止裸 fetch，请统一使用 @/services/api/request 的 requestResponse / requestBlob`);
        }
    }
    const deps = new Set();
    for (const spec of [...runtime, ...typeOnly]) {
        if (spec.endsWith(".css")) continue;
        const resolved = resolveImport(file, spec);
        const resolvedRel = resolved ? path.relative(root, resolved) : "";
        const targetKind = resolvedRel ? pathKind(resolvedRel) : "";
        const targetsApp = spec.startsWith("@/app/") || targetKind === "app";
        const targetsStores = spec.startsWith("@/stores/") || targetKind === "stores";
        const targetsComponents = spec.startsWith("@/components/") || targetKind === "components";
        if (kind !== "app" && targetsApp) errors.push(`${rel}: 禁止从 app/ 导入（${spec}）`);
        if ((kind === "lib" || kind === "services") && targetsStores) errors.push(`${rel}: 禁止静态依赖 stores/（${spec}）`);
        if ((kind === "lib" || kind === "services") && targetsComponents) errors.push(`${rel}: 禁止依赖 components/（${spec}）`);
    }
    for (const spec of runtime) {
        if (spec.endsWith(".css")) continue;
        if (spec.startsWith("@/") || spec.startsWith(".")) {
            const resolved = resolveImport(file, spec);
            if (resolved && /\.(tsx?|mts)$/.test(resolved)) deps.add(resolved);
        }
    }
    graph.set(file, deps);
}

// 静态运行时循环检测（三色 DFS）
const color = new Map();
const stack = [];
const reported = new Set();
function visit(node) {
    color.set(node, 1);
    stack.push(node);
    for (const dep of graph.get(node) || []) {
        const state = color.get(dep) || 0;
        if (state === 0) visit(dep);
        else if (state === 1) {
            const cycle = stack.slice(stack.indexOf(dep)).concat(dep).map((f) => path.relative(root, f));
            const key = cycle.join(" -> ");
            if (!reported.has(key)) {
                reported.add(key);
                errors.push(`静态循环依赖: ${key}`);
            }
        }
    }
    stack.pop();
    color.set(node, 2);
}
for (const file of files) if ((color.get(file) || 0) === 0) visit(file);

if (errors.length) {
    console.error(`依赖边界检查失败，共 ${errors.length} 项：`);
    for (const err of errors) console.error(`  - ${err}`);
    process.exit(1);
}
console.log(`依赖边界检查通过（扫描 ${files.length} 个源文件，0 违规，0 静态循环）`);
