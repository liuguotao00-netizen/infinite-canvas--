#!/usr/bin/env node
/**
 * 前端依赖边界检查（阶段 0 增强版）。
 *
 * 检查项：
 * 1. 排除 macOS AppleDouble（._*）与构建/依赖目录；
 * 2. 通过 TypeScript AST 扫描静态 import/export、动态 import()、require() 与 import("...") 类型引用；
 * 3. 禁止 axios（迁移期基线白名单只减不增）；
 * 4. 裸 fetch 仅允许 shared/api/client.ts（旧 services/api/request.ts 白名单已移除）；
 * 5. 旧层边界：app/lib/services/components/stores 的既有依赖方向约束；
 * 6. features 边界：feature 间只允许通过对方 index.ts 公开入口，shared 不依赖 feature/store/旧层；
 * 7. 单文件 >1200 行报错（generated/测试文件豁免，迁移期基线记录现有最大行数，只减不增）；
 * 8. 禁止自写 IndexedDB/队列/状态机替代实现（直接 indexedDB API / 自定义 Queue/StateMachine /
 *    Promise tail 链 / Map<..., Promise> / 手写重试循环 / 手写 SSE 解析）；
 * 8.1 禁止未使用的命名导出（index 桶文件/测试/生成文件豁免）；
 * 9. 禁止新增 localforage（阶段 3 迁移到 idb，现有文件进入迁移基线）；
 * 10. 静态运行时循环依赖检测；
 * 11. --graph 输出静态运行时依赖图；--update-baseline 仅允许本地交互终端执行，
 *     且只允许清理/缩减既有基线（禁止新增或增长，CI/非交互环境拒绝更新）。
 */
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";

const SCRIPT_DIR = path.dirname(fileURLToPath(import.meta.url));
export const DEFAULT_SRC_ROOT = path.resolve(SCRIPT_DIR, "..", "src");
export const DEFAULT_BASELINE_PATH = path.resolve(SCRIPT_DIR, "check-boundaries.baseline.json");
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
    const lineOf = (node) => sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile)).line + 1;
    const hasExportModifier = (node) =>
        Boolean(node.modifiers?.some((modifier) => modifier.kind === ts.SyntaxKind.ExportKeyword)) &&
        !node.modifiers?.some((modifier) => modifier.kind === ts.SyntaxKind.DefaultKeyword);
    for (const statement of sourceFile.statements) {
        if (ts.isExportDeclaration(statement)) {
            if (statement.exportClause && ts.isNamedExports(statement.exportClause)) {
                for (const element of statement.exportClause.elements) exports.push({ name: element.name.text, line: lineOf(element) });
            }
            continue;
        }
        if (!hasExportModifier(statement)) continue;
        if (ts.isVariableStatement(statement)) {
            for (const declaration of statement.declarationList.declarations) {
                if (ts.isIdentifier(declaration.name)) exports.push({ name: declaration.name.text, line: lineOf(declaration) });
            }
        } else if ((ts.isFunctionDeclaration(statement) || ts.isClassDeclaration(statement) || ts.isInterfaceDeclaration(statement) || ts.isTypeAliasDeclaration(statement) || ts.isEnumDeclaration(statement)) && statement.name) {
            exports.push({ name: statement.name.text, line: lineOf(statement) });
        }
    }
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
    workbench: ["assets", "canvas", "prompts", "workflows"],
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

function featureImportTarget(entry, depRel) {
    if (entry.spec.startsWith("@/features/")) {
        const rest = entry.spec.slice("@/features/".length);
        const slash = rest.indexOf("/");
        return { name: slash >= 0 ? rest.slice(0, slash) : rest, rest: slash >= 0 ? rest.slice(slash + 1) : "" };
    }
    if (depRel.startsWith("features/")) {
        const rest = depRel.slice("features/".length);
        const slash = rest.indexOf("/");
        return { name: slash >= 0 ? rest.slice(0, slash) : rest, rest: slash >= 0 ? rest.slice(slash + 1) : "" };
    }
    return null;
}

function isFeatureEntry(entry, target) {
    if (!target) return false;
    if (target.rest === "") return true; // @/features/other
    if (entry.spec === `@/features/${target.name}/index`) return true;
    return target.rest === "index.ts" || target.rest === "index.tsx";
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

function emptyBaseline() {
    return { version: 1, violations: {}, largeFiles: {} };
}

export function loadBaseline(baselinePath) {
    if (!baselinePath || !fs.existsSync(baselinePath)) return emptyBaseline();
    const parsed = JSON.parse(fs.readFileSync(baselinePath, "utf8"));
    return {
        version: parsed.version ?? 1,
        violations: parsed.violations && typeof parsed.violations === "object" ? parsed.violations : {},
        largeFiles: parsed.largeFiles && typeof parsed.largeFiles === "object" ? parsed.largeFiles : {},
    };
}

/**
 * 执行边界分析并返回完整结果，不直接退出进程，便于测试复用。
 * @param {{srcRoot?: string, baselinePath?: string}} options
 */
export function analyzeProject(options = {}) {
    const srcRoot = options.srcRoot || DEFAULT_SRC_ROOT;
    const baselinePath = options.baselinePath || DEFAULT_BASELINE_PATH;
    const baseline = loadBaseline(baselinePath);
    const files = walkSourceFiles(srcRoot);

    const violations = [];
    const largeFiles = {};
    const staticGraph = new Map();
    const graphEdges = [];
    const violationCounts = new Map();
    const violationMeta = new Map();
    const importedNamesByRel = new Map();
    const allExportsUsed = new Set();
    const exportsByRel = new Map();
    const starExportEdges = new Map();
    const namedReexportEdges = new Map();
    const featureEdges = new Map();

    const addViolation = (kind, rel, detail, message) => {
        const key = `${kind}|${rel}|${detail}`;
        violations.push({ kind, rel, detail, key, message });
        violationCounts.set(key, (violationCounts.get(key) || 0) + 1);
        if (!violationMeta.has(key)) violationMeta.set(key, message);
    };

    for (const file of files) {
        const rel = toPosix(path.relative(srcRoot, file));
        const code = fs.readFileSync(file, "utf8");
        const kind = pathKind(rel);
        const { sourceFile, imports } = collectImports(file, code);
        const deps = new Set();
        const namespaceImports = [];

        for (const entry of imports) {
            const { spec } = entry;
            const target = resolveTarget(file, spec, srcRoot);
            const depRel = target.rel;
            const targetKind = depRel ? pathKind(depRel) : "";
            const targetsApp = spec.startsWith("@/app/") || targetKind === "app" || depRel.startsWith("app/");
            const targetsStores = spec.startsWith("@/stores/") || targetKind === "stores";
            const targetsComponents = spec.startsWith("@/components/") || targetKind === "components";
            const targetsFeatures = spec.startsWith("@/features/") || targetKind === "features";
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

            const isRuntimeTarget = spec === "@/features/runtime" || spec.startsWith("@/features/runtime/") || depRel === "features/runtime.ts" || depRel === "features/runtime/index.ts" || depRel.startsWith("features/runtime/");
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
                    const targetFeature = featureImportTarget(entry, depRel);
                    if (targetFeature && targetFeature.name !== own && !isFeatureEntry(entry, targetFeature)) {
                        addViolation("feature-boundary", rel, `${spec}:deep`, `${rel}: feature 间禁止深层引用（${spec}），只能通过 @/features/${targetFeature.name}/index 公开入口`);
                    }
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

            // 静态运行时依赖图与循环检测只纳入静态 import/export；动态加载不形成静态模块环。
            if (entry.kind === "static" && target.resolved && /\.(tsx?|mts|cts|jsx?|mjs|cjs)$/.test(target.resolved)) {
                const depAbs = path.resolve(target.resolved);
                deps.add(depAbs);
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
        staticGraph.set(file, deps);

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
            if (!depRel || entry.sideEffect || entry.starExport || entry.namespaceLocal) continue;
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

    // 静态运行时循环检测（三色 DFS）。
    const colors = new Map();
    const stack = [];
    const reportedCycles = new Set();
    const visit = (node) => {
        colors.set(node, 1);
        stack.push(node);
        for (const dep of staticGraph.get(node) || []) {
            const state = colors.get(dep) || 0;
            if (state === 0) visit(dep);
            else if (state === 1) {
                const cycle = stack.slice(stack.indexOf(dep)).concat(dep).map((item) => toPosix(path.relative(srcRoot, item)));
                const key = cycle.join(" -> ");
                if (!reportedCycles.has(key)) {
                    reportedCycles.add(key);
                    addViolation("static-cycle", cycle[0], key, `静态循环依赖: ${key}`);
                }
            }
        }
        stack.pop();
        colors.set(node, 2);
    };
    for (const file of files) {
        if ((colors.get(file) || 0) === 0) visit(file);
    }

    // 对比迁移期基线：当前数量/行数不得超过基线，基线只减不增。
    const errors = [];
    const staleBaseline = [];
    for (const [key, count] of [...violationCounts.entries()].sort(([a], [b]) => a.localeCompare(b))) {
        const allowed = Number(baseline.violations[key] || 0);
        if (count > allowed) {
            errors.push(`${violationMeta.get(key)}（${key}，当前 ${count} 次，基线允许 ${allowed} 次）`);
        }
    }
    for (const key of Object.keys(baseline.violations || {})) {
        if (!violationCounts.has(key)) staleBaseline.push(`违规基线项已清零，可删除：${key}`);
    }
    for (const [rel, lines] of Object.entries(largeFiles).sort(([a], [b]) => a.localeCompare(b))) {
        const allowed = Number(baseline.largeFiles?.[rel] || LARGE_FILE_LIMIT);
        if (lines > allowed) {
            const suffix = allowed > LARGE_FILE_LIMIT ? `（基线允许上限 ${allowed}，只减不增）` : "";
            errors.push(`${rel}: 单文件 ${lines} 行超过阈值 ${LARGE_FILE_LIMIT}${suffix}`);
        }
    }
    for (const rel of Object.keys(baseline.largeFiles || {})) {
        if (!(rel in largeFiles)) staleBaseline.push(`大文件基线项已降到阈值内或删除，可清理：${rel}`);
    }

    const currentBaseline = {
        version: 1,
        violations: Object.fromEntries([...violationCounts.entries()].sort(([a], [b]) => a.localeCompare(b))),
        largeFiles: Object.fromEntries(Object.entries(largeFiles).sort(([a], [b]) => a.localeCompare(b))),
    };

    return {
        srcRoot,
        baselinePath,
        files,
        fileCount: files.length,
        violations,
        violationCounts,
        largeFiles,
        errors,
        staleBaseline,
        graphEdges: graphEdges.sort(),
        currentBaseline,
        cycleCount: reportedCycles.size,
        featureEdges: Object.fromEntries([...featureEdges.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([from, targets]) => [from, [...targets].sort()])),
        featureCycleCount: featureCycles.size,
        usedNames: Object.fromEntries([...usedNamesByRel.entries()].map(([rel, names]) => [rel, [...names].sort()])),
    };
}

export function writeBaseline(baselinePath, baseline) {
    fs.writeFileSync(baselinePath, `${JSON.stringify(baseline, null, 2)}\n`);
}

const CI_TRUTHY = (value) => Boolean(value) && value !== "0" && value.toLowerCase() !== "false";

/** CI 或非交互终端禁止自动更新基线，避免在流水线/无人值守环境放宽门禁。 */
export function describeNonInteractiveMode(env = process.env, isTTY = Boolean(process.stdin && process.stdin.isTTY)) {
    if (CI_TRUTHY(env.CI)) return "检测到 CI 环境";
    if (!isTTY) return "当前为非交互终端";
    return "";
}

/**
 * 规划基线更新：只允许保持不变或缩减（删除/降低），禁止新增任何违规/大文件基线项或使违规数/行数增长。
 * 返回 { errors, baseline, removed, shrunk }；errors 非空时调用方不得写入基线。
 */
export function planBaselineUpdate(currentBaseline, baseline) {
    const errors = [];
    const removed = [];
    const shrunk = [];
    const nextViolations = {};
    const nextLargeFiles = {};
    const currentViolations = currentBaseline?.violations || {};
    const currentLargeFiles = currentBaseline?.largeFiles || {};
    const baseViolations = baseline?.violations || {};
    const baseLargeFiles = baseline?.largeFiles || {};

    for (const [key, countValue] of Object.entries(currentViolations).sort(([a], [b]) => a.localeCompare(b))) {
        const count = Number(countValue);
        const hasBase = Object.prototype.hasOwnProperty.call(baseViolations, key);
        const allowed = Number(baseViolations[key] || 0);
        if (!hasBase) {
            errors.push(`禁止新增违规基线项：${key}（当前 ${count} 次，基线中不存在）`);
            continue;
        }
        if (count > allowed) {
            errors.push(`禁止基线违规次数增长：${key}（基线允许 ${allowed} 次，当前 ${count} 次）`);
            continue;
        }
        nextViolations[key] = count;
        if (count < allowed) shrunk.push(`${key}: ${allowed} -> ${count}`);
    }
    for (const key of Object.keys(baseViolations).sort((a, b) => a.localeCompare(b))) {
        if (!Object.prototype.hasOwnProperty.call(currentViolations, key)) removed.push(`违规基线项已清零，移除：${key}`);
    }

    for (const [rel, linesValue] of Object.entries(currentLargeFiles).sort(([a], [b]) => a.localeCompare(b))) {
        const lines = Number(linesValue);
        const hasBase = Object.prototype.hasOwnProperty.call(baseLargeFiles, rel);
        const allowed = Number(baseLargeFiles[rel] || 0);
        if (!hasBase) {
            errors.push(`禁止新增大文件基线项：${rel}（当前 ${lines} 行，基线中不存在）`);
            continue;
        }
        if (lines > allowed) {
            errors.push(`禁止大文件基线行数增长：${rel}（基线允许 ${allowed} 行，当前 ${lines} 行）`);
            continue;
        }
        nextLargeFiles[rel] = lines;
        if (lines < allowed) shrunk.push(`${rel}: ${allowed} -> ${lines}`);
    }
    for (const rel of Object.keys(baseLargeFiles).sort((a, b) => a.localeCompare(b))) {
        if (!Object.prototype.hasOwnProperty.call(currentLargeFiles, rel)) removed.push(`大文件基线项已降到阈值内或删除，移除：${rel}`);
    }

    return {
        errors,
        baseline: { version: 1, violations: nextViolations, largeFiles: nextLargeFiles },
        removed,
        shrunk,
    };
}

/**
 * 执行基线更新：仅允许交互式本地终端调用，且只能清理/缩减既有基线；存在新增或增长时拒绝写入。
 * 返回 { ok, errors, written, removed, shrunk }。
 */
export function updateBaseline(options = {}) {
    const baselinePath = options.baselinePath || DEFAULT_BASELINE_PATH;
    const currentBaseline = options.currentBaseline;
    const env = options.env || process.env;
    const isTTY = options.isTTY ?? Boolean(process.stdin && process.stdin.isTTY);
    const blockReason = describeNonInteractiveMode(env, isTTY);
    if (blockReason) {
        return {
            ok: false,
            written: false,
            errors: [`${blockReason}：禁止自动更新边界基线（--update-baseline 仅允许在本地交互终端执行）`],
            removed: [],
            shrunk: [],
        };
    }
    const baseline = options.baseline || loadBaseline(baselinePath);
    const plan = planBaselineUpdate(currentBaseline, baseline);
    if (plan.errors.length > 0) {
        return { ok: false, written: false, errors: plan.errors, removed: plan.removed, shrunk: plan.shrunk };
    }
    const nextText = `${JSON.stringify(plan.baseline, null, 2)}\n`;
    const currentText = fs.existsSync(baselinePath) ? fs.readFileSync(baselinePath, "utf8") : null;
    let written = false;
    if (currentText !== nextText) {
        writeBaseline(baselinePath, plan.baseline);
        written = true;
    }
    return { ok: true, written, errors: [], removed: plan.removed, shrunk: plan.shrunk };
}

function main() {
    const args = process.argv.slice(2);
    const updateBaselineFlag = args.includes("--update-baseline");
    const printGraph = args.includes("--graph");
    const printReport = args.includes("--report");
    const result = analyzeProject();

    if (updateBaselineFlag) {
        const update = updateBaseline({ baselinePath: DEFAULT_BASELINE_PATH, currentBaseline: result.currentBaseline });
        if (!update.ok) {
            console.error(`拒绝更新前端边界基线，共 ${update.errors.length} 项：`);
            for (const err of update.errors) console.error(`  - ${err}`);
            process.exit(1);
        }
        for (const note of update.removed) console.log(`  - 清理：${note}`);
        for (const note of update.shrunk) console.log(`  - 缩减：${note}`);
        console.log(
            `已更新前端边界迁移基线：${result.fileCount} 个源文件，${Object.keys(result.currentBaseline.violations).length} 类既有违规，${Object.keys(result.currentBaseline.largeFiles).length} 个超大文件${update.written ? "" : "（无变化）"}`,
        );
        return;
    }

    if (printGraph) {
        for (const edge of result.graphEdges) console.log(edge);
    }
    if (printReport) {
        console.log(`架构报告：${result.fileCount} 个源文件，feature 依赖图：`);
        for (const [from, targets] of Object.entries(result.featureEdges)) console.log(`  ${from} -> ${targets.join(", ") || "(none)"}`);
        console.log(`feature 级循环：${result.featureCycleCount}，静态运行时循环：${result.cycleCount}`);
    }
    if (result.staleBaseline.length > 0) {
        console.log(`提示：有 ${result.staleBaseline.length} 项迁移基线已可清理（不阻塞）：`);
        for (const note of result.staleBaseline.slice(0, 20)) console.log(`  - ${note}`);
    }
    if (result.errors.length > 0) {
        console.error(`依赖边界检查失败，共 ${result.errors.length} 项：`);
        for (const err of result.errors) console.error(`  - ${err}`);
        process.exit(1);
    }
    console.log(`依赖边界检查通过（扫描 ${result.fileCount} 个源文件，0 新增违规，${result.cycleCount} 静态循环，${result.featureCycleCount} feature 级循环）`);
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
    main();
}
