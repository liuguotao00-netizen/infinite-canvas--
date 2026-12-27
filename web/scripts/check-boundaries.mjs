#!/usr/bin/env node
/**
 * 前端依赖边界检查（零容忍硬断言版，已移除迁移期基线豁免）。
 *
 * 检查项：
 * 1. 排除 macOS AppleDouble（._*）与构建/依赖目录；
 * 2. 通过 TypeScript AST 扫描静态 import/export、动态 import()、require() 与 import("...") 类型引用；
 * 3. 禁止 axios；
 * 4. 裸 fetch 仅允许 shared/api/client.ts；
 * 5. 旧层边界：app/lib/services/components/stores 的既有依赖方向约束；
 * 6. features 边界：feature 间只允许通过对方 index.ts 公开入口，shared 不依赖 feature/store/旧层；
 * 7. 单文件 >1200 行直接报错（generated/测试文件豁免）；
 * 8. 禁止自写 IndexedDB/队列/状态机替代实现（直接 indexedDB API / 自定义 Queue/StateMachine /
 *    Promise tail 链 / Map<..., Promise> / 手写重试循环 / 手写 SSE 解析）；
 * 8.1 禁止未使用的命名导出与死文件（零导出且无副作用引用 / 仅被测试文件引用而无生产引用）；
 * 9. 禁止 localforage（本地持久化统一使用 idb）；
 * 10. 运行时循环依赖检测（静态 + 动态 import()/require() 全部运行时边）；
 * 11. app/ 禁止深层穿透 feature 内部私有文件（仅允许 index/pages/bootstrap 公共入口）；
 * 12. --graph 输出运行时依赖图，--report 输出 feature 依赖报告。
 */
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";

const SCRIPT_DIR = path.dirname(fileURLToPath(import.meta.url));
export const DEFAULT_SRC_ROOT = path.resolve(SCRIPT_DIR, "..", "src");
export const LARGE_FILE_LIMIT = 1200;
const IGNORED_DIRS = new Set([".git", "node_modules", "dist", "coverage", "build"]);
const SOURCE_FILE = /\.(tsx?|mts|cts|jsx?|mjs|cjs)$/;
const LARGE_FILE_EXEMPT = /(\.generated\.[^./]+$|\.test\.[^./]+$|\.spec\.[^./]+$)/;
const BARE_FETCH_ALLOWED = new Set(["shared/api/client.ts"]);

function toPosix(value) {
    return value.split(path.sep).join("/");
}

/** 递归收集源文件；任何以 ._ 开头的 AppleDouble 文件/目录一律跳过。 */
export function walkSourceFiles(dir, out = []) {
    if (!fs.existsSync(dir)) return out;
    for (const entry of fs.readdirSync(dir, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
        if (entry.name.startsWith("._")) continue;
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) {
            if (IGNORED_DIRS.has(entry.name)) continue;
            walkSourceFiles(full, out);
            continue;
        }
        if (!SOURCE_FILE.test(entry.name) || entry.name.endsWith(".d.ts")) continue;
        out.push(full);
    }
    return out;
}

function scriptKindFor(file) {
    if (file.endsWith(".tsx")) return ts.ScriptKind.TSX;
    if (file.endsWith(".jsx")) return ts.ScriptKind.JSX;
    if (file.endsWith(".js") || file.endsWith(".mjs") || file.endsWith(".cjs")) return ts.ScriptKind.JS;
    return ts.ScriptKind.TS;
}

function literalText(node) {
    if (node && (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node))) return node.text;
    return null;
}

/**
 * 使用 TypeScript AST 收集 import/export/动态 import/require/import 类型节点。
 * 返回 kind 为 static|type|dynamic|require，runtime = !typeOnly。
 */
export function collectImports(file, code) {
    const sourceFile = ts.createSourceFile(file, code, ts.ScriptTarget.Latest, true, scriptKindFor(file));
    const imports = [];

    const push = (spec, kind, line, names = ["*"], extra = {}) => {
        if (!spec) return;
        imports.push({ spec, kind, typeOnly: kind === "type", dynamic: kind === "dynamic" || kind === "require", line, names, ...extra });
    };

    const visit = (node) => {
        if (ts.isImportDeclaration(node)) {
            const spec = literalText(node.moduleSpecifier);
            const typeOnly = node.importClause?.isTypeOnly === true;
            const line = sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile)).line + 1;
            const names = [];
            const clause = node.importClause;
            let namespaceLocal = null;
            if (!clause) {
                push(spec, "static", line, [], { sideEffect: true });
                return;
            }
            if (clause.name) names.push("default");
            const bindings = clause?.namedBindings;
            if (bindings && ts.isNamespaceImport(bindings)) {
                names.push("*");
                namespaceLocal = bindings.name.text;
            } else if (bindings && ts.isNamedImports(bindings)) {
                for (const element of bindings.elements) names.push((element.propertyName || element.name).text);
            }
            push(spec, typeOnly ? "type" : "static", line, names.length ? names : ["*"], namespaceLocal ? { namespaceLocal } : {});
            return;
        }
        if (ts.isExportDeclaration(node) && node.moduleSpecifier) {
            const spec = literalText(node.moduleSpecifier);
            const line = sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile)).line + 1;
            const names = [];
            const reexportNames = [];
            if (node.exportClause && ts.isNamedExports(node.exportClause)) {
                for (const element of node.exportClause.elements) {
                    const imported = (element.propertyName || element.name).text;
                    names.push(imported);
                    reexportNames.push({ imported, exported: element.name.text });
                }
            } else {
                names.push("*");
            }
            push(spec, node.isTypeOnly ? "type" : "static", line, names.length ? names : ["*"], { starExport: names.includes("*"), reexportNames });
            return;
        }
        if (ts.isImportEqualsDeclaration(node) && ts.isExternalModuleReference(node.moduleReference)) {
            const spec = literalText(node.moduleReference.expression);
            const line = sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile)).line + 1;
            push(spec, "require", line);
            return;
        }
        if (ts.isImportTypeNode(node)) {
            // `as import("@/stores/x").Type` 是纯类型引用，单独标记避免误判为运行时动态 import。
            const argument = node.argument;
            const spec = argument && ts.isLiteralTypeNode(argument) ? literalText(argument.literal) : null;
            const line = sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile)).line + 1;
            push(spec, "type", line);
            return;
        }
        if (ts.isCallExpression(node)) {
            const isDynamicImport = node.expression.kind === ts.SyntaxKind.ImportKeyword;
            const isRequire = ts.isIdentifier(node.expression) && node.expression.text === "require";
            if ((isDynamicImport || isRequire) && node.arguments.length > 0) {
                const spec = literalText(node.arguments[0]);
                const line = sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile)).line + 1;
                push(spec, isDynamicImport ? "dynamic" : "require", line);
            }
        }
        if (ts.isNewExpression(node) && ts.isIdentifier(node.expression) && node.expression.text === "URL" && node.arguments && node.arguments.length >= 2) {
            const spec = literalText(node.arguments[0]);
            const baseText = node.arguments[1].getText(sourceFile).replace(/\s+/g, "");
            if (spec && baseText === "import.meta.url") {
                const line = sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile)).line + 1;
                push(spec, "url", line, [], { sideEffect: true });
            }
        }
        ts.forEachChild(node, visit);
    };
    visit(sourceFile);
    return { sourceFile, imports };
}

/**
 * 收集文件的命名导出符号：用于未使用导出检查。
 * 默认导出与 index 桶文件不参与（桶文件是公共入口）。
 */
export function collectExports(sourceFile) {
    const exports = [];
    let hasDefaultExport = false;
    let hasStarExport = false;
    const lineOf = (node) => sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile)).line + 1;
    const hasExportKeyword = (node) => Boolean(node.modifiers?.some((modifier) => modifier.kind === ts.SyntaxKind.ExportKeyword));
    const hasDefaultKeyword = (node) => Boolean(node.modifiers?.some((modifier) => modifier.kind === ts.SyntaxKind.DefaultKeyword));
    for (const statement of sourceFile.statements) {
        if (ts.isExportAssignment(statement)) {
            hasDefaultExport = true;
            continue;
        }
        if (ts.isExportDeclaration(statement)) {
            if (statement.exportClause && ts.isNamedExports(statement.exportClause)) {
                for (const element of statement.exportClause.elements) {
                    if (element.name.text === "default") hasDefaultExport = true;
                    else exports.push({ name: element.name.text, line: lineOf(element) });
                }
            } else {
                hasStarExport = true;
            }
            continue;
        }
        if (!hasExportKeyword(statement)) continue;
        if (hasDefaultKeyword(statement)) {
            hasDefaultExport = true;
            continue;
        }
        if (ts.isVariableStatement(statement)) {
            for (const declaration of statement.declarationList.declarations) {
                if (ts.isIdentifier(declaration.name)) exports.push({ name: declaration.name.text, line: lineOf(declaration) });
            }
        } else if ((ts.isFunctionDeclaration(statement) || ts.isClassDeclaration(statement) || ts.isInterfaceDeclaration(statement) || ts.isTypeAliasDeclaration(statement) || ts.isEnumDeclaration(statement)) && statement.name) {
            exports.push({ name: statement.name.text, line: lineOf(statement) });
        }
    }
    exports.hasDefaultExport = hasDefaultExport;
    exports.hasStarExport = hasStarExport;
    return exports;
}

/** 检测手写队列/状态机/重试/SSE 替代实现（应在业务代码统一使用 p-queue / p-retry / xstate / eventsource-parser）。 */
export function scanHandwrittenRuntime(code) {
    const cleaned = stripComments(code);
    const hits = [];
    const add = (kind) => { if (!hits.includes(kind)) hits.push(kind); };
    // Map<..., Promise> 手写串行锁表
    if (/new\s+Map\s*<(?:[^<>]|<[^<>]*>)*,\s*Promise\s*</.test(cleaned)) add("promise-map-queue");
    // Promise.resolve() 尾链或命名 tail/chain 变量的串行队列
    if (/(?:let|const|var)\s+[A-Za-z_$][\w$]*(?:Tail|Chain|tails|chain)[\w$]*\s*(?::[^=]+)?=\s*(?:new\s+Map|Promise\.resolve\()/.test(cleaned)) add("promise-tail-chain");
    for (const match of cleaned.matchAll(/(?:let|const|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=\n]+)?=\s*Promise\.resolve\(\s*\)/g)) {
        const name = match[1];
        const escaped = name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
        if (new RegExp(`\\b${escaped}\\s*=\\s*${escaped}\\s*\\.then\\(`).test(cleaned) || new RegExp(`\\b${escaped}\\s*\\.then\\(`).test(cleaned)) {
            add("promise-tail-chain");
        }
    }
    if (/\.then\(\s*\([^)]*\)\s*=>\s*undefined\s*\)\s*\.then\(/.test(cleaned) || /\.then\(\s*\([^)]*\)\s*=>\s*gate\s*\)/.test(cleaned)) add("promise-tail-chain");
    // 手写有限重试/退避循环（attempt + catch + 延时/重试）
    if (/for\s*\(\s*(?:let|var)\s+attempt\b/.test(cleaned) || /while\s*\([^)]*\bretriesLeft\b/.test(cleaned) || /for\s*\([^;]*;\s*;\s*attempt\+\+\s*\)/.test(cleaned)) add("manual-retry-loop");
    // 手写 SSE 解析（data:/event: 字段切分与空行分帧）
    if (/split\(\s*\/?\\r\?\\n\\r\?\\n\s*\/?\s*\)/.test(cleaned) || /line\.startsWith\(\s*["'](?:data|event|id):/.test(cleaned) || /field\s*===\s*["']data["']/.test(cleaned)) add("manual-sse-parser");
    return hits;
}

function resolveLocalFile(base) {
    const candidates = [base, `${base}.ts`, `${base}.tsx`, `${base}.mts`, `${base}.js`, `${base}.jsx`, path.join(base, "index.ts"), path.join(base, "index.tsx")];
    for (const candidate of candidates) {
        if (fs.existsSync(candidate) && fs.statSync(candidate).isFile()) return candidate;
    }
    return null;
}

/** 解析 @/ 与相对路径；找不到物理文件时仍返回逻辑路径，便于检查尚不存在的深层引用。 */
export function resolveTarget(fromFile, spec, srcRoot) {
    if (!spec || spec.endsWith(".css") || spec.endsWith(".scss") || spec.endsWith(".less")) return { rel: "", resolved: null };
    let base;
    if (spec.startsWith("@/")) base = path.join(srcRoot, spec.slice(2));
    else if (spec.startsWith(".")) base = path.resolve(path.dirname(fromFile), spec);
    else return { rel: "", resolved: null };
    const resolved = resolveLocalFile(base);
    const rel = toPosix(path.relative(srcRoot, resolved ?? base));
    if (rel.startsWith("..")) return { rel: "", resolved: null };
    return { rel, resolved };
}

/** 去掉源码文件扩展名，用于对规范解析后的仓库相对路径 depRel 做统一比对。 */
function normalizeDepRel(depRel) {
    if (!depRel) return "";
    return depRel.replace(/\.(?:tsx?|mts|cts|jsx?|mjs|cjs)$/, "");
}

/** 判断规范解析后的 depRel 是否命中指定模块或其子路径（封堵 ../ 相对路径绕过）。 */
function matchesDepPath(depRel, targetPrefix) {
    const norm = normalizeDepRel(depRel);
    if (!norm) return false;
    const clean = targetPrefix.replace(/\/+$/, "");
    return norm === clean || norm === `${clean}/index` || norm.startsWith(`${clean}/`);
}

/** 判断规范解析后的 depRel 是否精确指向某模块入口（含 index 入口）。 */
function isDepModule(depRel, targetPath) {
    const norm = normalizeDepRel(depRel);
    if (!norm) return false;
    const clean = targetPath.replace(/\/+$/, "");
    return norm === clean || norm === `${clean}/index`;
}

/** 判断原始导入串 spec 是否匹配指定第三方包或其子路径。 */
function matchesPackage(spec, pkg) {
    return spec === pkg || spec.startsWith(`${pkg}/`);
}

function pathKind(rel) {
    if (rel.startsWith("app/")) return "app";
    if (rel.startsWith("features/")) return "features";
    if (rel.startsWith("shared/")) return "shared";
    if (rel.startsWith("lib/")) return "lib";
    if (rel.startsWith("services/")) return "services";
    if (rel.startsWith("components/")) return "components";
    if (rel.startsWith("stores/")) return "stores";
    if (rel.startsWith("hooks/")) return "hooks";
    return "other";
}

function featureName(rel) {
    const match = /^features\/([^/]+)\//.exec(rel);
    return match ? match[1] : "";
}

const RUNTIME_FEATURE = "runtime";
const INDEX_FILE = /(^|\/)index\.(tsx?|mts|cts)$/;

/**
 * Feature 方向矩阵（DAG，允许的 feature→feature 依赖，只减不增）：
 * 分层：shared 基础能力 → auth/asset-state/plugins/prompts（叶子）→ workflows/assets →
 * canvas/inspiration → workbench → account/layout → admin。
 * runtime 为组合根，不参与 feature 间依赖（仅 app 可消费）。
 */
export const FEATURE_DEPENDENCY_MATRIX = {
    auth: [],
    "asset-state": [],
    plugins: [],
    prompts: [],
    workflows: ["assets"],
    assets: ["asset-state"],
    canvas: ["assets", "asset-state", "plugins", "prompts"],
    inspiration: ["asset-state", "assets", "prompts"],
    workbench: ["assets", "prompts", "workflows"],
    account: ["auth"],
    layout: ["account", "plugins"],
    admin: ["account", "layout", "plugins", "workflows"],
};

/** 收集命名空间导入成员访问（`ns.prop`）；无法静态确定时标记 escaped。 */
function collectNamespaceMemberUsage(sourceFile, localName) {
    const props = new Set();
    let escaped = false;
    const visit = (node) => {
        if (ts.isIdentifier(node) && node.text === localName) {
            const parent = node.parent;
            if (parent && ts.isNamespaceImport(parent)) return;
            if (parent && ts.isPropertyAccessExpression(parent) && parent.expression === node) {
                props.add(parent.name.text);
                return;
            }
            if (parent && ts.isElementAccessExpression(parent) && parent.expression === node) {
                const key = literalText(parent.argumentExpression);
                if (key) props.add(key);
                else escaped = true;
                return;
            }
            if (parent && ts.isQualifiedName(parent) && parent.left === node) {
                props.add(parent.right.text);
                return;
            }
            escaped = true;
            return;
        }
        ts.forEachChild(node, visit);
    };
    visit(sourceFile);
    return { props, escaped };
}

function featureImportTarget(depRel) {
    if (depRel.startsWith("features/")) {
        const rest = depRel.slice("features/".length);
        const slash = rest.indexOf("/");
        return { name: slash >= 0 ? rest.slice(0, slash) : rest, rest: slash >= 0 ? rest.slice(slash + 1) : "" };
    }
    return null;
}

function isFeatureEntry(target) {
    if (!target) return false;
    if (target.rest === "" || target.rest === "index") return true;
    return target.rest === "index.ts" || target.rest === "index.tsx";
}

/** app 层允许访问 feature 的公开入口（index / pages / bootstrap），禁止穿透其他内部私有文件。 */
function isAppFeatureEntry(target) {
    if (!target) return false;
    if (isFeatureEntry(target)) return true;
    return /^(?:pages|bootstrap)(?:\.tsx?)?$/.test(target.rest);
}

/** 检测 AST 中的裸 fetch 调用与直接 indexedDB API 使用。 */
function scanAstUsages(sourceFile) {
    let bareFetch = 0;
    let indexedDb = 0;
    const indexedDbNames = new Set(["open", "deleteDatabase", "transaction"]);
    const isIndexedDbExpr = (node) => {
        if (ts.isIdentifier(node) && node.text === "indexedDB") return true;
        if (ts.isPropertyAccessExpression(node) && node.name.text === "indexedDB") return true;
        return false;
    };
    const visit = (node) => {
        if (ts.isCallExpression(node)) {
            const expr = node.expression;
            if (ts.isIdentifier(expr) && expr.text === "fetch") {
                bareFetch++;
            } else if (ts.isPropertyAccessExpression(expr) && expr.name.text === "fetch") {
                if (ts.isIdentifier(expr.expression) && ["window", "globalThis", "self", "global"].includes(expr.expression.text)) bareFetch++;
            } else if (ts.isElementAccessExpression(expr) && literalText(expr.argumentExpression) === "fetch") {
                if (ts.isIdentifier(expr.expression) && ["window", "globalThis", "self", "global"].includes(expr.expression.text)) bareFetch++;
            }
        }
        if (ts.isPropertyAccessExpression(node) && indexedDbNames.has(node.name.text) && isIndexedDbExpr(node.expression)) {
            indexedDb++;
        }
        if (ts.isElementAccessExpression(node) && indexedDbNames.has(literalText(node.argumentExpression) || "") && isIndexedDbExpr(node.expression)) {
            indexedDb++;
        }
        ts.forEachChild(node, visit);
    };
    visit(sourceFile);
    return { bareFetch, indexedDb };
}

function stripComments(code) {
    return code.replace(/\/\*[\s\S]*?\*\//g, "").replace(/(^|[^:])\/\/.*$/gm, "$1");
}

function scanCustomRuntime(code) {
    const cleaned = stripComments(code);
    const hits = [];
    const patterns = [
        /\bclass\s+([A-Za-z_$][\w$]*(?:Queue|StateMachine|WorkflowMachine))\b/g,
        /\bfunction\s+([A-Za-z_$][\w$]*(?:Queue|StateMachine|WorkflowMachine))\s*\(/g,
        /\b(?:const|let|var)\s+([A-Za-z_$][\w$]*(?:Queue|StateMachine|WorkflowMachine))\s*=\s*(?:class|function|\([^)]*\)\s*=>)/g,
    ];
    for (const pattern of patterns) {
        for (const match of cleaned.matchAll(pattern)) hits.push(match[1]);
    }
    return hits;
}

const DOMAIN_FORBIDDEN_PACKAGES = ["react", "react-dom", "zustand", "idb"];
const DOMAIN_FORBIDDEN_PATHS = [
    "shared/stores",
    "shared/lib/indexed-db-storage",
    "shared/runtime-bridge",
    "shared/media",
    "shared/api/client",
    "shared/api/user-data",
];
const CANVAS_DOMAIN_ALLOWED_PATHS = [
    "features/canvas/lib",
    "features/canvas/media/domain",
    "features/canvas/generation/domain",
    "features/canvas/types",
    "features/canvas/viewport/geometry",
];
const APPLICATION_FORBIDDEN_PACKAGES = ["react", "react-dom", "zustand"];
const APPLICATION_FORBIDDEN_PATHS = [
    "features/canvas/workspace",
    "features/canvas/stores",
    "features/canvas/components",
    "features/asset-state",
    "shared/stores",
    "shared/runtime-bridge",
    "features/runtime",
];
const APPLICATION_FORBIDDEN_ADAPTER_PATHS = [
    "shared/api/client",
    "shared/api/user-data",
    "shared/api/canvas-tasks",
    "shared/media/pending-media-sync",
];
const LEGACY_MEDIA_HELPERS = /\b(attachCanvasNodeAsset|repairMissingCanvasAssets|prepareCanvasMediaNodeAsset|persistCanvasNodeAsset)\b/;
const LEGACY_COMPAT_PATTERN = /\bversion\s*[!=]==?\s*1\b|\bversion\s*<=\s*1\b|\blegacy\b|\bcompat(?:ible)?\b|兼容旧|旧格式兼容/i;
const ASSET_WRITE_METHODS = new Set(["setState", "addAsset", "updateAsset", "updateAssets", "setAssets", "removeAsset", "removeAssets", "addGenerationAsset"]);

/** UI 不得直接写素材 Store（读取素材列表用于资源清理允许）。 */
function scanUiAssetStoreWrites(sourceFile, importedAssetNames) {
    if (!importedAssetNames.size) return 0;
    let hits = 0;
    const visit = (node) => {
        if (ts.isCallExpression(node) && ts.isPropertyAccessExpression(node.expression)) {
            const method = node.expression.name.text;
            if (ASSET_WRITE_METHODS.has(method)) {
                const receiverText = node.expression.expression.getText(sourceFile);
                if ([...importedAssetNames].some((name) => new RegExp(`\\b${name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}\\b`).test(receiverText))) hits++;
            }
        }
        ts.forEachChild(node, visit);
    };
    visit(sourceFile);
    return hits;
}

function assetStoreImportNames(sourceFile, fromFile, srcRoot) {
    const names = new Set();
    const visit = (node) => {
        if (ts.isImportDeclaration(node) && ts.isStringLiteral(node.moduleSpecifier)) {
            const { rel: depRel } = resolveTarget(fromFile, node.moduleSpecifier.text, srcRoot);
            if (matchesDepPath(depRel, "features/asset-state")) {
                const bindings = node.importClause?.namedBindings;
                if (bindings && ts.isNamedImports(bindings)) {
                    for (const element of bindings.elements) names.add(element.name.text);
                } else if (bindings && ts.isNamespaceImport(bindings)) {
                    names.add(bindings.name.text);
                }
            }
        }
        ts.forEachChild(node, visit);
    };
    visit(sourceFile);
    return names;
}

const canvasRoot = "features/canvas/";
const canvasAdapter = /^(?:(?:viewport|interaction|connection)\/(?:browser|live)(?:[./]|$)|rendering\/browser(?:[./]|$)|(?:media|generation)\/(?:adapters|workers)\/)/;
const pureCanvasPath = /^(?:editor\/|(?:interaction|connection|viewport)\/|(?:media|generation)\/(?:domain|application)\/|lib\/(?:canvas-(?:wheel-intent|selection|spatial-index|history|change-origin|operations|leafer-viewport|connection-tilt)|node-resize-geometry|generation-contract)\.)/;
const removedPath = /(?:^|\/)(?:use-canvas-viewport-transition|canvas-live-viewport|canvas-node-prompt-config|use-canvas-media-tools|canvas-connection-hit-test|canvas-video-audio-extract|canvas-audio-trim)(?:\.[cm]?[jt]sx?)?$/;
const browserNames = new Set(["window", "navigator", "localStorage", "sessionStorage", "indexedDB", "requestAnimationFrame", "cancelAnimationFrame", "matchMedia", "fetch", "XMLHttpRequest", "EventSource", "WebSocket", "Image", "Audio", "AudioContext", "Worker", "SharedWorker", "FileReader", "MutationObserver", "ResizeObserver", "DOMParser", "OffscreenCanvas", "getComputedStyle", "HTMLElement", "Element", "Document", "HTMLCanvasElement", "HTMLVideoElement", "HTMLImageElement", "PointerEvent", "WheelEvent", "MouseEvent"]);

/** 仅检查画布业务内核和装配方向；现有 lib 中的非纯模块不凭目录一概判为纯函数。 */
function checkCanvasArchitecture(rel, source, imports, report) {
    if (!rel.startsWith(canvasRoot) || /\.(test|spec)\./.test(rel)) return;
    const file = rel.slice(canvasRoot.length);
    const pure = pureCanvasPath.test(file) && !canvasAdapter.test(file);
    const ui = /^(?:workspace|components|hooks)\//.test(file);
    const root = /^(?:workspace\/\[id\]\/(?:hooks\/use-canvas-editor\.ts|canvas-client-page\.tsx)|workspace\/shared-canvas-page\.tsx)$/.test(file);
    const fail = (kind, detail) => report(kind, rel, detail, `${rel}: ${kind}，请通过项目组合根和注入端口访问 ${detail}`);
    if (removedPath.test(file)) fail("canvas-removed-path", file);
    for (const { spec, depRel, typeOnly } of imports) {
        const dep = depRel || spec;
        const local = dep.startsWith(canvasRoot) ? dep.slice(canvasRoot.length) : "";
        if (removedPath.test(local) || /^mediabunny(?:\/|$)/.test(spec)) fail("canvas-removed-path", spec);
        const codec = /^(?:@ffmpeg\/|ffmpeg(?:[./]|$)|onnxruntime-web\b|demucs-web\b)|(?:^|[./?&-])(?:ffmpeg|workers?|sharedworker)(?:[./?&-]|$)/i.test(dep) || /[?&](?:worker|sharedworker)\b/i.test(spec);
        if (ui && (codec || (!root && /^media\/adapters\//.test(local)))) fail("canvas-ui-adapter", spec);
        if (!pure) continue;
        const external = /^(?:react(?:-dom)?|zustand|antd|idb|axios|ky|node-fetch|file-saver|@tanstack\/react-query|@leafer-ui\/[^/]+|leafer-ui)(?:\/|$)/.test(spec);
        const upper = /^(?:app|stores|hooks|components)\/|(?:^|\/)(?:components|workspace|hooks|stores?|ui|adapters?|workers?|rendering)(?:[./]|$)|^shared\/(?:runtime-bridge|media|api|auth)(?:[./]|$)|^shared\/lib\/(?:indexed-db-storage|idb-store|scoped-idb-store)/.test(dep);
        const service = /^services\//.test(local) && !(typeOnly && local.replace(/\.ts$/, "") === "services/canvas-document-commands");
        const otherFeature = dep.startsWith("features/") && (!local || /^index(?:\.|$)/.test(local));
        const reverse = /\/domain\//.test(file) && /^(?:editor|[^/]+\/application)\//.test(local);
        const dto = typeOnly && file === "lib/canvas-operations.ts" && dep.replace(/\.ts$/, "") === "shared/api/user-data";
        if (external || (upper && !dto) || codec || service || otherFeature || reverse || canvasAdapter.test(local) || /\.(?:tsx|jsx|css|scss)$/.test(dep)) fail("canvas-core-dependency", spec);
    }
    const visit = (node) => {
        const parent = node.parent;
        if (pure && ts.isIdentifier(node) && (browserNames.has(node.text) || node.text === "document")) {
            if (ts.isTypeReferenceNode(parent) && ts.findAncestor(parent, (scope) => scope.typeParameters?.some((param) => param.name.text === node.text))) return;
            const member = ts.isPropertyAccessExpression(parent) && parent.name === node;
            const name = parent.name === node && !ts.isShorthandPropertyAssignment(parent);
            // EditorDocument 是注入的文档端口，document.read/commit 不等于浏览器 document。
            const port = node.text === "document" && ts.isPropertyAccessExpression(parent) && parent.expression === node && ["read", "commit"].includes(parent.name.text);
            if (member ? ["globalThis", "self"].includes(parent.expression.getText(source)) : !name && !port && node.text !== "document") fail("canvas-core-browser", node.text);
            if (node.text === "document" && !member && !name && !port && (ts.isPropertyAccessExpression(parent) || ts.isElementAccessExpression(parent) || ts.isTypeOfExpression(parent))) fail("canvas-core-browser", node.text);
        }
        if (pure && ts.isElementAccessExpression(node) && ["globalThis", "self"].includes(node.expression.getText(source))) {
            const key = literalText(node.argumentExpression);
            if (browserNames.has(key) || key === "document") fail("canvas-core-browser", key);
        }
        if (pure && (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node) || ts.isJsxFragment(node))) fail("canvas-core-browser", "JSX");
        if (ui && ts.isNewExpression(node)) {
            const name = node.expression.getText(source).split(".").pop();
            if (["Worker", "SharedWorker", "FFmpeg"].includes(name)) fail("canvas-ui-adapter", name);
            if ((!root && name === "CanvasEditor") || (name === "ViewportController" && file !== "workspace/components/mfncanvas.tsx")) fail("canvas-session-owner", name);
        }
        if (ui && (ts.isFunctionDeclaration(node) || ts.isVariableDeclaration(node) || ts.isMethodDeclaration(node) || ts.isCallExpression(node))) {
            const name = (ts.isCallExpression(node) ? node.expression : node.name)?.getText(source);
            if (["buildNodeConfig", "useCanvasViewportTransition", "getConnectionDropTarget"].includes(name) ||
                (/use-canvas-(?:interactions|selection-controller)\.ts$/.test(file) && ["reasonFor", "connectNodes", "handleConnectStart", "createConnectedNode"].includes(name))) fail("canvas-duplicate-implementation", name);
        }
        ts.forEachChild(node, visit);
    };
    if (pure || ui) visit(source);
}

/**
 * 执行边界分析并返回完整结果，不直接退出进程，便于测试复用。
 * @param {{srcRoot?: string}} options
 */
export function analyzeProject(options = {}) {
    const srcRoot = options.srcRoot || DEFAULT_SRC_ROOT;
    const files = walkSourceFiles(srcRoot);

    const violations = [];
    const largeFiles = {};
    const runtimeGraph = new Map();
    const runtimeEdgeKinds = new Map();
    const graphEdges = [];
    const violationCounts = new Map();
    const violationMeta = new Map();
    const importedNamesByRel = new Map();
    const allExportsUsed = new Set();
    const exportsByRel = new Map();
    const starExportEdges = new Map();
    const namedReexportEdges = new Map();
    const featureEdges = new Map();
    const prodReferrersByRel = new Map();
    const testReferrersByRel = new Map();
    const sideEffectTargets = new Set();

    const addViolation = (kind, rel, detail, message) => {
        const key = `${kind}|${rel}|${detail}`;
        violations.push({ kind, rel, detail, key, message });
        violationCounts.set(key, (violationCounts.get(key) || 0) + 1);
        if (!violationMeta.has(key)) violationMeta.set(key, message);
    };

    // 唯一共享 UI 目录为 src/shared/components/ui/，禁止重新建立或保留旧 src/shared/ui/ 目录。
    if (fs.existsSync(path.join(srcRoot, "shared", "ui"))) {
        addViolation("no-legacy-shared-ui", "shared/ui", "directory", "shared/ui: 禁止存在 src/shared/ui/ 目录，共享 UI 原语统一位于 src/shared/components/ui/");
    }

    for (const file of files) {
        const rel = toPosix(path.relative(srcRoot, file));
        if (rel.startsWith("shared/ui/")) {
            addViolation("no-legacy-shared-ui", rel, "file", `${rel}: 禁止在 src/shared/ui/ 下存放源码，请统一使用 src/shared/components/ui/`);
        }
        const code = fs.readFileSync(file, "utf8");
        const kind = pathKind(rel);
        const isTestFile = /\.(test|spec)\.[^./]+$/.test(rel);
        const { sourceFile, imports } = collectImports(file, code);
        const deps = new Set();
        const namespaceImports = [];

        for (const entry of imports) {
            const { spec } = entry;
            const target = resolveTarget(file, spec, srcRoot);
            const depRel = target.rel;
            entry.depRel = depRel;
            const targetKind = depRel ? pathKind(depRel) : "";
            const targetsApp = targetKind === "app";
            const targetsStores = targetKind === "stores";
            const targetsComponents = targetKind === "components";
            const targetsFeatures = targetKind === "features";
            const targetsLegacyLayer = targetKind === "lib" || targetKind === "services" || targetKind === "components";

            // 第三方依赖禁令：axios 与 localforage 通过迁移期基线只减不增（阶段 3 清零）。
            if (spec === "axios" || spec.startsWith("axios/")) {
                addViolation("no-axios", rel, spec, `${rel}: 禁止使用 axios（${spec}），统一走 @/shared/api/client`);
            }
            if (spec === "localforage" || spec.startsWith("localforage/")) {
                addViolation("legacy-storage", rel, spec, `${rel}: 禁止使用 localforage（${spec}），本地持久化统一使用 idb（禁止新增旧缓存）`);
            }

            if (!depRel || spec.endsWith(".css")) {
                continue;
            }

            if (isTestFile) {
                let refs = testReferrersByRel.get(depRel);
                if (!refs) testReferrersByRel.set(depRel, (refs = new Set()));
                refs.add(rel);
            } else {
                let refs = prodReferrersByRel.get(depRel);
                if (!refs) prodReferrersByRel.set(depRel, (refs = new Set()));
                refs.add(rel);
                if (entry.sideEffect) sideEffectTargets.add(depRel);
            }

            if (matchesDepPath(depRel, "shared/ui")) {
                addViolation("no-legacy-shared-ui", rel, spec, `${rel}: 禁止引用已移除的 src/shared/ui/（${spec}），请改用 @/shared/components/ui/`);
            }

            const isRuntimeTarget = matchesDepPath(depRel, "features/runtime");
            if (isRuntimeTarget && !rel.startsWith("app/") && !rel.startsWith("features/runtime/")) {
                addViolation("runtime-reverse-import", rel, spec, `${rel}: 禁止 feature/业务层反向依赖运行的组合根（${spec}），请通过 shared 具名运行时端口调用`);
            }

            if (entry.sideEffect) {
                // 副作用导入不消费任何导出名。
            } else if (entry.starExport) {
                if (INDEX_FILE.test(rel)) {
                    addViolation("barrel-export-star", rel, spec, `${rel}: index.ts 禁止裸 export *（${spec}），请改为显式导出清单`);
                }
                let starTargets = starExportEdges.get(rel);
                if (!starTargets) starExportEdges.set(rel, (starTargets = new Set()));
                starTargets.add(depRel);
            } else if (entry.reexportNames && entry.reexportNames.length) {
                let edges = namedReexportEdges.get(rel);
                if (!edges) namedReexportEdges.set(rel, (edges = []));
                for (const item of entry.reexportNames) edges.push({ depRel, imported: item.imported, exported: item.exported });
            } else if (entry.namespaceLocal) {
                namespaceImports.push({ depRel, local: entry.namespaceLocal });
            } else {
                for (const name of entry.names || []) {
                    if (name === "*") {
                        // 动态 import() 等模块对象访问：无法静态枚举，保守视为全量使用。
                        allExportsUsed.add(depRel);
                    } else {
                        let names = importedNamesByRel.get(depRel);
                        if (!names) importedNamesByRel.set(depRel, (names = new Set()));
                        names.add(name);
                    }
                }
            }

            const ownFeature = featureName(rel);
            const depFeature = featureName(depRel);
            if (ownFeature && depFeature && ownFeature !== depFeature && ownFeature !== RUNTIME_FEATURE && depFeature !== RUNTIME_FEATURE) {
                let targets = featureEdges.get(ownFeature);
                if (!targets) featureEdges.set(ownFeature, (targets = new Set()));
                targets.add(depFeature);
            }

            // 动态 import()/require() 不得再绕过边界读取全局 stores。
            if (entry.dynamic && targetsStores) {
                addViolation("dynamic-import-stores", rel, spec, `${rel}: 禁止动态 import/require stores（${spec}），依赖必须由构造器/端口显式注入`);
            }

            if (kind !== "app" && targetsApp) {
                addViolation("layer-boundary", rel, `${spec}:app`, `${rel}: 禁止从 app/ 导入（${spec}）`);
            }
            if ((kind === "lib" || kind === "services") && targetsStores) {
                addViolation("layer-boundary", rel, `${spec}:stores`, `${rel}: 禁止依赖 stores/（${spec}）`);
            }
            if ((kind === "lib" || kind === "services") && targetsComponents) {
                addViolation("layer-boundary", rel, `${spec}:components`, `${rel}: 禁止依赖 components/（${spec}）`);
            }

            if (kind === "features") {
                if (targetsApp) {
                    addViolation("feature-boundary", rel, `${spec}:app`, `${rel}: feature 禁止依赖 app/（${spec}）`);
                }
                if (targetsStores) {
                    addViolation("feature-boundary", rel, `${spec}:stores`, `${rel}: feature 禁止依赖旧全局 stores/（${spec}），状态应归属自身 feature store`);
                }
                if (targetsFeatures) {
                    const own = featureName(rel);
                    const targetFeature = featureImportTarget(depRel);
                    if (targetFeature && targetFeature.name !== own && !isFeatureEntry(targetFeature)) {
                        addViolation("feature-boundary", rel, `${spec}:deep`, `${rel}: feature 间禁止深层引用（${spec}），只能通过 @/features/${targetFeature.name}/index 公开入口`);
                    }
                }
            }

            if (kind === "app" && !isTestFile && targetsFeatures) {
                const targetFeature = featureImportTarget(depRel);
                if (targetFeature && !isAppFeatureEntry(targetFeature)) {
                    addViolation("app-feature-boundary", rel, `${spec}:deep`, `${rel}: app 层禁止深层穿透 feature 内部私有文件（${spec}），请改走 @/features/${targetFeature.name}/{index,pages,bootstrap} 公共入口`);
                }
            }

            if (kind === "shared") {
                if (targetsApp || targetsFeatures || targetsStores) {
                    addViolation("shared-boundary", rel, `${spec}:forbidden`, `${rel}: shared 禁止依赖 app/features/stores（${spec}）`);
                }
                if (targetsLegacyLayer) {
                    addViolation("shared-boundary", rel, `${spec}:legacy`, `${rel}: shared 禁止依赖旧业务层 lib/services/components（${spec}）`);
                }
            }

            // 运行时依赖图与循环检测纳入静态 import/export 与动态 import()/require() 全部运行时边。
            if ((entry.kind === "static" || entry.kind === "dynamic" || entry.kind === "require") && target.resolved && /\.(tsx?|mts|cts|jsx?|mjs|cjs)$/.test(target.resolved)) {
                const depAbs = path.resolve(target.resolved);
                deps.add(depAbs);
                const edgeKey = `${file}->${depAbs}`;
                if (runtimeEdgeKinds.get(edgeKey) !== "static") {
                    runtimeEdgeKinds.set(edgeKey, entry.kind === "static" ? "static" : "dynamic");
                }
                graphEdges.push(`${rel} -> ${toPosix(path.relative(srcRoot, depAbs))}`);
            }
        }
        for (const { depRel, local } of namespaceImports) {
            const { props, escaped } = collectNamespaceMemberUsage(sourceFile, local);
            if (escaped) {
                allExportsUsed.add(depRel);
                continue;
            }
            let names = importedNamesByRel.get(depRel);
            if (!names) importedNamesByRel.set(depRel, (names = new Set()));
            for (const prop of props) names.add(prop);
        }
        runtimeGraph.set(file, deps);

        checkCanvasArchitecture(rel, sourceFile, imports, addViolation);
        const usages = scanAstUsages(sourceFile);
        if (usages.bareFetch > 0 && !BARE_FETCH_ALLOWED.has(rel)) {
            for (let i = 0; i < usages.bareFetch; i++) {
                addViolation("no-bare-fetch", rel, "fetch", `${rel}: 禁止裸 fetch，请统一使用 @/shared/api/client`);
            }
        }
        if (usages.indexedDb > 0) {
            for (let i = 0; i < usages.indexedDb; i++) {
                addViolation("no-custom-indexeddb", rel, "indexedDB", `${rel}: 禁止直接使用 indexedDB.open/deleteDatabase/transaction，统一使用 idb 封装`);
            }
        }
        for (const name of scanCustomRuntime(code)) {
            addViolation("no-custom-runtime", rel, name, `${rel}: 禁止自写队列/状态机（${name}），请使用 p-queue / p-retry / xstate`);
        }
        for (const kind of scanHandwrittenRuntime(code)) {
            addViolation("no-custom-runtime", rel, kind, `${rel}: 禁止手写队列/重试/SSE 替代实现（${kind}），请使用 p-queue / p-retry / eventsource-parser`);
        }
        // 终态架构分层门禁：domain → application → ports ← adapters ← runtime 装配。
        const stripped = stripComments(code);
        const isCanvasDomain = rel.startsWith("features/canvas/lib/");
        const isCanvasInfrastructureAdapter = rel.startsWith("features/canvas/services/api/")
            || rel.startsWith("features/canvas/services/adapters/")
            || [
                "features/canvas/services/canvas-realtime-client.ts",
                "features/canvas/services/canvas-realtime.ts",
                "features/canvas/services/canvas-image-layer-compositor.ts",
                "features/canvas/services/canvas-image-rotation.ts",
                "features/canvas/services/canvas-missing-resources.ts",
                "features/canvas/services/generation/generation-task-output-assets.ts",
            ].includes(rel);
        const isCanvasApplication = rel.startsWith("features/canvas/services/") && !isCanvasInfrastructureAdapter;
        const isCanvasUi = rel.startsWith("features/canvas/workspace/") || rel.startsWith("features/canvas/components/");
        const isMediaAssetService = rel === "features/canvas/services/canvas-media-assets.ts";
        const isCollabLayer = rel === "features/canvas/workspace/components/canvas-collaboration-layer.tsx";
        const isDragHook = rel === "features/canvas/workspace/[id]/hooks/use-canvas-selection-controller.ts";
        for (const entry of imports) {
            const { spec, depRel } = entry;
            if (isCanvasDomain && !entry.typeOnly) {
                const forbiddenPkg = DOMAIN_FORBIDDEN_PACKAGES.some((pkg) => matchesPackage(spec, pkg));
                const forbiddenPath = DOMAIN_FORBIDDEN_PATHS.some((prefix) => matchesDepPath(depRel, prefix));
                const forbiddenFeature = Boolean(depRel) && depRel.startsWith("features/") && !CANVAS_DOMAIN_ALLOWED_PATHS.some((prefix) => matchesDepPath(depRel, prefix));
                if (forbiddenPkg || forbiddenPath || forbiddenFeature) {
                    addViolation("domain-boundary", rel, spec, `${rel}: domain 纯领域层禁止运行时依赖 UI/Store/网络/存储（${spec}）`);
                }
            }
            if (isCanvasApplication && !entry.typeOnly && !/\.test\./.test(rel)) {
                const forbiddenAppPkg = APPLICATION_FORBIDDEN_PACKAGES.some((pkg) => matchesPackage(spec, pkg));
                const forbiddenAppPath = isDepModule(depRel, "features/canvas") || APPLICATION_FORBIDDEN_PATHS.some((prefix) => matchesDepPath(depRel, prefix));
                if (forbiddenAppPkg || forbiddenAppPath) {
                    addViolation("application-boundary", rel, spec, `${rel}: application 用例层禁止依赖 UI/Store/素材 Store/组合根（${spec}）`);
                }
                if (APPLICATION_FORBIDDEN_ADAPTER_PATHS.some((prefix) => matchesDepPath(depRel, prefix))) {
                    addViolation("application-adapter-boundary", rel, spec, `${rel}: application 用例层禁止直接导入 HTTP/媒体适配器（${spec}），请通过端口注入`);
                }
            }
            if (
                isMediaAssetService
                && (
                    matchesDepPath(depRel, "features/canvas/services/sync")
                    || matchesDepPath(depRel, "shared/api")
                    || matchesDepPath(depRel, "shared/media")
                    || matchesDepPath(depRel, "shared/runtime-bridge")
                    || depRel.includes("user-data-sync")
                    || depRel.includes("canvas-edit-leases")
                    || depRel.includes("canvas-mutation-batches")
                    || depRel.includes("canvas-document-commands")
                    || depRel.includes("runtime-bridge")
                )
            ) {
                addViolation("media-service-boundary", rel, spec, `${rel}: 本地媒体绑定服务禁止反向依赖同步/网络/传输层（${spec}）`);
            }
            if (
                isCollabLayer
                && (
                    isDepModule(depRel, "features/canvas")
                    || matchesDepPath(depRel, "features/canvas/stores")
                    || matchesDepPath(depRel, "shared/lib/indexed-db-storage")
                    || matchesDepPath(depRel, "features/runtime")
                    || depRel.includes("user-data-sync")
                    || depRel.includes("canvas-document-commands")
                    || depRel.includes("runtime-bridge")
                )
            ) {
                addViolation("collab-layer-boundary", rel, spec, `${rel}: 协作层只处理临时在线/光标/拖动预览，禁止直接落盘或重建文档（${spec}）`);
            }
            if (
                isDragHook
                && (
                    matchesDepPath(depRel, "shared/lib/indexed-db-storage")
                    || matchesDepPath(depRel, "features/canvas/stores")
                    || matchesDepPath(depRel, "features/canvas/services/sync")
                    || depRel.includes("canvas-document-commands")
                    || depRel.includes("runtime-bridge")
                )
            ) {
                addViolation("drag-preview-boundary", rel, spec, `${rel}: 拖动预览阶段禁止直接落盘/写文档（${spec}）`);
            }
        }
        if (isCanvasUi) {
            const writes = scanUiAssetStoreWrites(sourceFile, assetStoreImportNames(sourceFile, file, srcRoot));
            for (let i = 0; i < writes; i++) {
                addViolation("ui-asset-write", rel, "asset-store-write", `${rel}: UI 禁止直接写素材 Store 或散写资产绑定，请走文档写入边界与 CanvasMediaAssetService`);
            }
            for (const entry of imports) {
                if (!entry.typeOnly && matchesDepPath(entry.depRel, "shared/api/client")) {
                    addViolation("ui-api-boundary", rel, entry.spec, `${rel}: UI 禁止直接调用共享 HTTP 客户端，请通过应用命令/具名适配器端口`);
                }
            }
        }
        if (!/\.test\./.test(rel) && LEGACY_MEDIA_HELPERS.test(stripped)) {
            addViolation("legacy-media-helper", rel, "helper", `${rel}: 已硬切移除旧媒体绑定/修复 helper，请使用文档写入边界与 CanvasMediaAssetService`);
        }
        if (!/\.test\./.test(rel) && /features\/canvas\/services\/(sync\/mutations|user-data-sync|user-data-sync-canvas|user-data-sync-pipeline)\.ts$/.test(rel) && LEGACY_COMPAT_PATTERN.test(stripped)) {
            addViolation("legacy-compat", rel, "compat", `${rel}: 禁止保留旧摘要/旧 journal 版本兼容分支`);
        }
        if (/\bthin-scrollbar\b/.test(stripped)) {
            addViolation("legacy-compat", rel, "thin-scrollbar", `${rel}: .thin-scrollbar 样式已移除，请依赖全局滚动条或显式使用 [scrollbar-gutter:stable]`);
        }
        if ((rel === "shared/api/user-data.ts" || rel === "features/canvas/services/canvas-edit-leases.ts") && (/type CanvasEditProof = \{[^}]*\bfield\b/.test(stripped) || /\bfield\s*:\s*(?:[A-Za-z_$][\w$]*|["'][\w.-]+["'])/.test(stripped))) {
            addViolation("field-lease", rel, "field", `${rel}: 租约按节点唯一，禁止字段级 field 维度`);
        }
        if (rel.endsWith("workspace/agent/server-events.ts") && /case\s+["']tool_completed["'][\s\S]{0,320}waiting_approval[\s\S]{0,200}status\s*:\s*["']waiting["']/.test(stripped)) {
            addViolation("legacy-event", rel, "tool_completed-waiting", `${rel}: 禁止旧 tool_completed + waiting_approval 兼容归约`);
        }
        if (isDragHook && /\bupdateProject\s*\(/.test(stripped)) {
            addViolation("drag-preview-boundary", rel, "updateProject", `${rel}: 拖动过程禁止写文档 Store`);
        }
        if (!/\.test\./.test(rel) && rel.startsWith("features/canvas/") && /\badditive\b/.test(stripped)) {
            addViolation("selection-additive", rel, "additive", `${rel}: 已硬切移除 SelectionBox.additive，请使用 strategy + hitMode`);
        }
        if (!/\.test\./.test(rel) && (rel.startsWith("features/canvas/workspace/") || rel === "shared/types/canvas.ts") && /\bmouseWorld\b/.test(stripped)) {
            addViolation("legacy-draft-state", rel, "mouseWorld", `${rel}: 连线创建草稿禁止保留 mouseWorld React 高频状态`);
        }
        if (!/\.test\./.test(rel) && rel === "features/canvas/workspace/components/mfncanvas.tsx" && /\bapplyViewportToDom\b/.test(stripped)) {
            addViolation("interaction-hardcut", rel, "viewport-grid-dual-track", `${rel}: 禁止保留自建网格/视口双轨同步`);
        }
        if (!/\.test\./.test(rel) && rel === "features/canvas/workspace/components/canvas-node.tsx" && /addEventListener\(\s*["']mousemove["']/.test(stripped)) {
            addViolation("interaction-hardcut", rel, "resize-window-listener", `${rel}: 节点 resize 禁止使用 window mousemove 管理`);
        }
        if (!/\.test\./.test(rel) && rel.startsWith("features/canvas/") && /\b(focusAnimationRef|getAgentNodesBounds|viewportAnimationRef)\b/.test(stripped)) {
            addViolation("interaction-hardcut", rel, "legacy-viewport-focus", `${rel}: 已硬切移除旧 focusAnimationRef/getAgentNodesBounds/重复视口动画实现`);
        }
        if (!/\.test\./.test(rel) && /canvasEditLeases\.input\s*\(/.test(stripped) && !/workspace\/\[id\]\/hooks\/(use-canvas-node-actions|use-canvas-history)\.ts$/.test(rel)) {
            addViolation("lease-input-source", rel, "input", `${rel}: 只有真实用户文本输入/文本撤销重做入口可申请作者文本租约`);
        }
        if (/features\/canvas\/services\/(sync|user-data-sync|canvas-document-commands|canvas-edit-leases)/.test(rel) && !rel.endsWith("services/sync/session.ts") && /\bnew\s+PQueue\s*\(/.test(stripped)) {
            addViolation("second-sync-queue", rel, "PQueue", `${rel}: 画布同步只允许唯一会话队列，禁止第二同步队列`);
        }
        if ((isCanvasDomain || isCanvasApplication) && /\bfrom\s+["']zustand["']/.test(code)) {
            addViolation("shadow-document-store", rel, "zustand", `${rel}: domain/application 禁止建立影子文档 Store`);
        }

        exportsByRel.set(rel, collectExports(sourceFile));

        const lineCount = code.split(/\r\n|\r|\n/).length;
        if (lineCount > LARGE_FILE_LIMIT && !LARGE_FILE_EXEMPT.test(rel)) {
            largeFiles[rel] = lineCount;
        }
    }

    // 外部消费者（vite.config / e2e 等位于 src 外的文件）对 src 导出的引用也计入“已使用”，避免误删对外契约。
    const projectRoot = path.dirname(srcRoot);
    const externalFiles = [];
    for (const candidate of ["vite.config.ts", "vitest.config.ts", "playwright.config.ts"]) {
        const full = path.join(projectRoot, candidate);
        if (fs.existsSync(full)) externalFiles.push(full);
    }
    const e2eDir = path.join(projectRoot, "e2e");
    if (fs.existsSync(e2eDir)) externalFiles.push(...walkSourceFiles(e2eDir));
    for (const externalFile of externalFiles) {
        const code = fs.readFileSync(externalFile, "utf8");
        const { imports } = collectImports(externalFile, code);
        for (const entry of imports) {
            const { rel: depRel } = resolveTarget(externalFile, entry.spec, srcRoot);
            if (!depRel) continue;
            let refs = prodReferrersByRel.get(depRel);
            if (!refs) prodReferrersByRel.set(depRel, (refs = new Set()));
            refs.add(`external:${toPosix(path.relative(projectRoot, externalFile))}`);
            if (entry.sideEffect) sideEffectTargets.add(depRel);
            if (entry.sideEffect || entry.starExport || entry.namespaceLocal) continue;
            for (const name of entry.names || []) {
                if (name === "*") continue;
                let names = importedNamesByRel.get(depRel);
                if (!names) importedNamesByRel.set(depRel, (names = new Set()));
                names.add(name);
            }
        }
    }

    // 使用关系传播：命名空间/桶文件 export * 不再整体豁免，只把真正被消费的导出名传播给目标模块。
    const usedNamesByRel = new Map();
    for (const [rel, names] of importedNamesByRel.entries()) usedNamesByRel.set(rel, new Set(names));
    for (const rel of allExportsUsed) {
        if (!usedNamesByRel.has(rel)) usedNamesByRel.set(rel, new Set());
        usedNamesByRel.get(rel).add("*");
    }
    let propagationChanged = true;
    while (propagationChanged) {
        propagationChanged = false;
        const markUsed = (target, name) => {
            let targetUsed = usedNamesByRel.get(target);
            if (!targetUsed) usedNamesByRel.set(target, (targetUsed = new Set()));
            if (!targetUsed.has(name)) {
                targetUsed.add(name);
                propagationChanged = true;
            }
        };
        for (const [rel, targets] of starExportEdges.entries()) {
            const ownUsed = usedNamesByRel.get(rel);
            if (!ownUsed || ownUsed.size === 0) continue;
            const allUsed = ownUsed.has("*");
            for (const target of targets) {
                if (allUsed) markUsed(target, "*");
                else for (const name of ownUsed) markUsed(target, name);
            }
        }
        for (const [rel, edges] of namedReexportEdges.entries()) {
            const ownUsed = usedNamesByRel.get(rel);
            if (!ownUsed || ownUsed.size === 0) continue;
            const allUsed = ownUsed.has("*");
            for (const edge of edges) {
                if (allUsed || ownUsed.has(edge.exported)) markUsed(edge.depRel, edge.imported);
            }
        }
    }

    // 死文件检测：拦截零导出（无副作用/URL 引用）文件，以及仅被测试文件引用而无任何生产引用的死文件。
    const deadFileExempt = (rel) =>
        /\.generated\./.test(rel)
        || /\.(test|spec)\.[^./]+$/.test(rel)
        || /(?:^|\/)test\//.test(rel)
        || /(?:-test-fixture|-test-helpers|\.fixture)\.[^./]+$/.test(rel)
        || rel === "app/main.tsx";
    for (const [rel, exports] of exportsByRel.entries()) {
        if (deadFileExempt(rel)) continue;
        const hasAnyExport = exports.length > 0 || exports.hasDefaultExport || exports.hasStarExport;
        const prodRefCount = prodReferrersByRel.get(rel)?.size || 0;
        const testRefCount = testReferrersByRel.get(rel)?.size || 0;
        if (!hasAnyExport && !sideEffectTargets.has(rel)) {
            addViolation("dead-file", rel, "no-exports", `${rel}: 死文件（无任何导出且未被副作用/URL 导入），请删除或显式导出`);
            continue;
        }
        if (testRefCount > 0 && prodRefCount === 0) {
            addViolation("dead-file", rel, "test-only", `${rel}: 死文件（仅被测试文件引用而无任何生产代码引用），请删除或接入生产路径`);
        }
    }

    // 未使用导出检查：所有非生成/测试文件（含 index 桶）中，导出符号未被任何文件消费即报错。
    for (const [rel, exports] of exportsByRel.entries()) {
        if (/\.generated\./.test(rel) || /\.(test|spec)\.[^./]+$/.test(rel)) continue;
        if (allExportsUsed.has(rel)) continue;
        const usedNames = usedNamesByRel.get(rel) || new Set();
        if (usedNames.has("*")) continue;
        for (const item of exports) {
            if (usedNames.has(item.name)) continue;
            addViolation("unused-export", rel, item.name, `${rel}: 导出 ${item.name} 未被任何文件使用，请删除未使用导出`);
        }
    }

    // Feature 方向矩阵校验（严格 DAG，不允许例外）。
    for (const [from, targets] of featureEdges.entries()) {
        const allowed = new Set(FEATURE_DEPENDENCY_MATRIX[from] || []);
        for (const to of [...targets].sort()) {
            if (allowed.has(to)) continue;
            addViolation("feature-direction", `features/${from}`, `${from}->${to}`, `feature 依赖方向违规：${from} -> ${to} 不在方向矩阵允许列表（请通过 shared 层解耦）`);
        }
    }

    // Feature 级循环检测（跨 feature 的任意 import/type/dynamic 依赖均计算）。
    const featureCycles = new Set();
    const fColors = new Map();
    const fStack = [];
    const featureNodes = new Set();
    for (const [from, targets] of featureEdges.entries()) {
        featureNodes.add(from);
        for (const to of targets) featureNodes.add(to);
    }
    const visitFeature = (node) => {
        fColors.set(node, 1);
        fStack.push(node);
        for (const dep of featureEdges.get(node) || []) {
            const state = fColors.get(dep) || 0;
            if (state === 0) visitFeature(dep);
            else if (state === 1) {
                const cycle = fStack.slice(fStack.indexOf(dep)).concat(dep).join(" -> ");
                if (!featureCycles.has(cycle)) {
                    featureCycles.add(cycle);
                    addViolation("feature-cycle", `features/${dep}`, cycle, `feature 级循环依赖：${cycle}`);
                }
            }
        }
        fStack.pop();
        fColors.set(node, 2);
    };
    for (const node of [...featureNodes].sort()) {
        if ((fColors.get(node) || 0) === 0) visitFeature(node);
    }

    // 运行时循环检测（三色 DFS，覆盖静态 import/export 与动态 import()/require() 全部运行时边）。
    const colors = new Map();
    const stack = [];
    const reportedCycles = new Set();
    const visit = (node) => {
        colors.set(node, 1);
        stack.push(node);
        for (const dep of runtimeGraph.get(node) || []) {
            const state = colors.get(dep) || 0;
            if (state === 0) visit(dep);
            else if (state === 1) {
                const cycleNodes = stack.slice(stack.indexOf(dep)).concat(dep);
                let hasDynamicEdge = false;
                for (let i = 0; i < cycleNodes.length - 1; i++) {
                    if (runtimeEdgeKinds.get(`${cycleNodes[i]}->${cycleNodes[i + 1]}`) === "dynamic") {
                        hasDynamicEdge = true;
                        break;
                    }
                }
                const cycle = cycleNodes.map((item) => toPosix(path.relative(srcRoot, item)));
                const key = cycle.join(" -> ");
                if (!reportedCycles.has(key)) {
                    reportedCycles.add(key);
                    if (hasDynamicEdge) {
                        addViolation("runtime-cycle", cycle[0], key, `运行时循环依赖（含动态 import）: ${key}`);
                    } else {
                        addViolation("static-cycle", cycle[0], key, `静态循环依赖: ${key}`);
                    }
                }
            }
        }
        stack.pop();
        colors.set(node, 2);
    };
    for (const file of files) {
        if ((colors.get(file) || 0) === 0) visit(file);
    }

    // 零容忍硬断言：任何边界违规或超长文件均直接报错，不再允许基线豁免。
    const errors = [];
    for (const [key, count] of [...violationCounts.entries()].sort(([a], [b]) => a.localeCompare(b))) {
        errors.push(`${violationMeta.get(key)}（${key}，当前 ${count} 次）`);
    }
    for (const [rel, lines] of Object.entries(largeFiles).sort(([a], [b]) => a.localeCompare(b))) {
        errors.push(`${rel}: 单文件 ${lines} 行超过阈值 ${LARGE_FILE_LIMIT}`);
    }

    return {
        srcRoot,
        files,
        fileCount: files.length,
        violations,
        violationCounts,
        largeFiles,
        errors,
        graphEdges: graphEdges.sort(),
        cycleCount: reportedCycles.size,
        featureEdges: Object.fromEntries([...featureEdges.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([from, targets]) => [from, [...targets].sort()])),
        featureCycleCount: featureCycles.size,
        usedNames: Object.fromEntries([...usedNamesByRel.entries()].map(([rel, names]) => [rel, [...names].sort()])),
    };
}

function main() {
    const args = process.argv.slice(2);
    const printGraph = args.includes("--graph");
    const printReport = args.includes("--report");
    const result = analyzeProject();

    if (printGraph) {
        for (const edge of result.graphEdges) console.log(edge);
    }
    if (printReport) {
        console.log(`架构报告：${result.fileCount} 个源文件，feature 依赖图：`);
        for (const [from, targets] of Object.entries(result.featureEdges)) console.log(`  ${from} -> ${targets.join(", ") || "(none)"}`);
        console.log(`feature 级循环：${result.featureCycleCount}，静态运行时循环：${result.cycleCount}`);
    }
    if (result.errors.length > 0) {
        console.error(`依赖边界检查失败，共 ${result.errors.length} 项：`);
        for (const err of result.errors) console.error(`  - ${err}`);
        process.exit(1);
    }
    console.log(`依赖边界检查通过（扫描 ${result.fileCount} 个源文件，0 违规，${result.cycleCount} 运行时循环，${result.featureCycleCount} feature 级循环）`);
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
    main();
}
