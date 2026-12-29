import fs from "node:fs";
import path from "node:path";
import ts from "typescript";

const IGNORED_DIRS = new Set([".git", "node_modules", "dist", "coverage", "build"]);
const SOURCE_FILE = /\.(tsx?|mts|cts|jsx?|mjs|cjs)$/;

export function toPosix(value) {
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

export function literalText(node) {
    if (node && (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node))) return node.text;
    return null;
}

/**
 * 使用 TypeScript AST 收集 import/export/动态 import/require/import 类型节点。
 * 返回 kind 为 static|type|dynamic|require|url。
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

/** 收集文件的命名导出符号，用于未使用导出与死文件检查。 */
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

/** 收集命名空间导入成员访问（`ns.prop`）；无法静态确定时标记 escaped。 */
export function collectNamespaceMemberUsage(sourceFile, localName) {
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

/** 检测 AST 中的裸 fetch 调用与直接 indexedDB API 使用。 */
export function scanAstUsages(sourceFile) {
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

export function stripComments(code) {
    return code.replace(/\/\*[\s\S]*?\*\//g, "").replace(/(^|[^:])\/\/.*$/gm, "$1");
}

export function scanCustomRuntime(code) {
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

/** 检测手写队列/状态机/重试/SSE 替代实现（业务代码统一使用 p-queue / p-retry / xstate / eventsource-parser）。 */
export function scanHandwrittenRuntime(code) {
    const cleaned = stripComments(code);
    const hits = [];
    const add = (kind) => { if (!hits.includes(kind)) hits.push(kind); };
    if (/new\s+Map\s*<(?:[^<>]|<[^<>]*>)*,\s*Promise\s*</.test(cleaned)) add("promise-map-queue");
    if (/(?:let|const|var)\s+[A-Za-z_$][\w$]*(?:Tail|Chain|tails|chain)[\w$]*\s*(?::[^=]+)?=\s*(?:new\s+Map|Promise\.resolve\()/.test(cleaned)) add("promise-tail-chain");
    for (const match of cleaned.matchAll(/(?:let|const|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=\n]+)?=\s*Promise\.resolve\(\s*\)/g)) {
        const name = match[1];
        const escaped = name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
        if (new RegExp(`\\b${escaped}\\s*=\\s*${escaped}\\s*\\.then\\(`).test(cleaned) || new RegExp(`\\b${escaped}\\s*\\.then\\(`).test(cleaned)) {
            add("promise-tail-chain");
        }
    }
    if (/\.then\(\s*\([^)]*\)\s*=>\s*undefined\s*\)\s*\.then\(/.test(cleaned) || /\.then\(\s*\([^)]*\)\s*=>\s*gate\s*\)/.test(cleaned)) add("promise-tail-chain");
    if (/for\s*\(\s*(?:let|var)\s+attempt\b/.test(cleaned) || /while\s*\([^)]*\bretriesLeft\b/.test(cleaned) || /for\s*\([^;]*;\s*;\s*attempt\+\+\s*\)/.test(cleaned)) add("manual-retry-loop");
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

export function normalizeDepRel(depRel) {
    if (!depRel) return "";
    return depRel.replace(/\.(?:tsx?|mts|cts|jsx?|mjs|cjs)$/, "");
}

/** 判断规范解析后的 depRel 是否命中指定模块或其子路径（封堵 ../ 相对路径绕过）。 */
export function matchesDepPath(depRel, targetPrefix) {
    const norm = normalizeDepRel(depRel);
    if (!norm) return false;
    const clean = targetPrefix.replace(/\/+$/, "");
    return norm === clean || norm === `${clean}/index` || norm.startsWith(`${clean}/`);
}

/** 判断规范解析后的 depRel 是否精确指向某模块入口（含 index 入口）。 */
export function isDepModule(depRel, targetPath) {
    const norm = normalizeDepRel(depRel);
    if (!norm) return false;
    const clean = targetPath.replace(/\/+$/, "");
    return norm === clean || norm === `${clean}/index`;
}

/** 判断原始导入串 spec 是否匹配指定第三方包或其子路径。 */
export function matchesPackage(spec, pkg) {
    return spec === pkg || spec.startsWith(`${pkg}/`);
}
