#!/usr/bin/env node
/**
 * 前端依赖边界检查（零容忍硬断言模块化版）：
 * - `boundaries/ast-scan.mjs`：AST 扫描与路径解析；
 * - `boundaries/feature-rules.mjs`：旧层/shared/app/feature DAG、循环与死代码检测；
 * - `boundaries/canvas-rules.mjs`：画布纯域、应用层、同步/协作/拖动/租约与硬切门禁；
 * - `boundaries/agent-rules.mjs`：Agent 四层物理目录整目录守卫（core/skills/hooks/ui/primitives/shared）；
 * - `boundaries/media-rules.mjs`：唯一权威媒体组件守卫；
 * - 同时对 src 目录与 scripts 下全部 .mjs 文件自身执行单文件 <= 1200 行自检。
 */
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import {
    collectExports,
    collectImports,
    collectNamespaceMemberUsage,
    resolveTarget,
    scanAstUsages,
    scanCustomRuntime,
    scanHandwrittenRuntime,
    stripComments,
    toPosix,
    walkSourceFiles,
} from "./boundaries/ast-scan.mjs";
import { checkAgentWorkspaceRules } from "./boundaries/agent-rules.mjs";
import { checkCanvasArchitecture, checkCanvasTerminalRules } from "./boundaries/canvas-rules.mjs";
import {
    checkImportLayerRules,
    checkProjectGraphRules,
    FEATURE_DEPENDENCY_MATRIX,
    featureName,
    INDEX_FILE,
    pathKind,
    RUNTIME_FEATURE,
} from "./boundaries/feature-rules.mjs";
import { checkMediaRules } from "./boundaries/media-rules.mjs";

const SCRIPT_DIR = path.dirname(fileURLToPath(import.meta.url));
export const DEFAULT_SRC_ROOT = path.resolve(SCRIPT_DIR, "..", "src");
export const LARGE_FILE_LIMIT = 1200;
const LARGE_FILE_EXEMPT = /(\.generated\.[^./]+$|\.test\.[^./]+$|\.spec\.[^./]+$)/;
const BARE_FETCH_ALLOWED = new Set(["shared/api/client.ts"]);

export {
    FEATURE_DEPENDENCY_MATRIX,
    walkSourceFiles,
    collectImports,
    collectExports,
    scanHandwrittenRuntime,
    resolveTarget,
};

/** 扫描 scripts 目录下的 .mjs 文件长度，防止门禁脚本或工程脚本再度越过 1200 行红线。 */
function checkScriptFileSizes(projectRoot, largeFiles) {
    const scriptsDir = path.join(projectRoot, "scripts");
    if (!fs.existsSync(scriptsDir)) return;
    for (const file of walkSourceFiles(scriptsDir)) {
        if (!file.endsWith(".mjs")) continue;
        const rel = toPosix(path.relative(projectRoot, file));
        if (LARGE_FILE_EXEMPT.test(rel)) continue;
        const lineCount = fs.readFileSync(file, "utf8").split(/\r\n|\r|\n/).length;
        if (lineCount > LARGE_FILE_LIMIT) {
            largeFiles[rel] = lineCount;
        }
    }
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

            if (spec === "axios" || spec.startsWith("axios/")) {
                addViolation("no-axios", rel, spec, `${rel}: 禁止使用 axios（${spec}），统一走 @/shared/api/client`);
            }
            if (spec === "localforage" || spec.startsWith("localforage/")) {
                addViolation("legacy-storage", rel, spec, `${rel}: 禁止使用 localforage（${spec}），本地持久化统一使用 idb（禁止新增旧缓存）`);
            }
            if (!depRel || spec.endsWith(".css")) continue;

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

            checkImportLayerRules({ rel, kind, isTestFile, entry, depRel, addViolation });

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

        const stripped = stripComments(code);
        checkCanvasArchitecture(rel, sourceFile, imports, addViolation);
        checkAgentWorkspaceRules(rel, imports, stripped, addViolation);
        checkCanvasTerminalRules({ rel, file, srcRoot, code, stripped, sourceFile, imports, addViolation });
        checkMediaRules(rel, sourceFile, stripped, addViolation);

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
        for (const runtimeKind of scanHandwrittenRuntime(code)) {
            addViolation("no-custom-runtime", rel, runtimeKind, `${rel}: 禁止手写队列/重试/SSE 替代实现（${runtimeKind}），请使用 p-queue / p-retry / eventsource-parser`);
        }

        exportsByRel.set(rel, collectExports(sourceFile));

        const lineCount = code.split(/\r\n|\r|\n/).length;
        if (lineCount > LARGE_FILE_LIMIT && !LARGE_FILE_EXEMPT.test(rel)) {
            largeFiles[rel] = lineCount;
        }
    }

    // 外部消费者（vite.config / e2e 等位于 src 外的文件）对 src 导出的引用也计入“已使用”。
    const projectRoot = path.dirname(srcRoot);
    checkScriptFileSizes(projectRoot, largeFiles);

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

    const { usedNamesByRel, reportedCycles, featureCycles } = checkProjectGraphRules({
        srcRoot,
        files,
        exportsByRel,
        importedNamesByRel,
        allExportsUsed,
        starExportEdges,
        namedReexportEdges,
        prodReferrersByRel,
        testReferrersByRel,
        sideEffectTargets,
        featureEdges,
        runtimeGraph,
        runtimeEdgeKinds,
        addViolation,
    });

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
