import path from "node:path";
import { matchesDepPath, toPosix } from "./ast-scan.mjs";

export const RUNTIME_FEATURE = "runtime";
export const INDEX_FILE = /(^|\/)index\.(tsx?|mts|cts)$/;

/**
 * Feature 方向矩阵（DAG，允许的 feature→feature 依赖，只减不增）：
 * 分层：shared 基础能力 → auth/asset-state/plugins/prompts（叶子）→ workflows/assets →
 * canvas/inspiration → workbench → account/layout → admin。
 * runtime 为组合根，不参与 feature 间依赖（仅 app 可消费）。
 */
export const FEATURE_DEPENDENCY_MATRIX = {
    auth: [],
    "asset-state": [],
    bridge: [],
    plugins: [],
    prompts: [],
    workflows: ["assets"],
    assets: ["asset-state"],
    canvas: ["assets", "asset-state", "bridge", "plugins", "prompts"],
    inspiration: ["asset-state", "assets", "prompts"],
    workbench: ["assets", "prompts", "workflows"],
    account: ["auth"],
    layout: ["account", "bridge", "plugins"],
    admin: ["account", "layout", "plugins", "workflows"],
};

export function pathKind(rel) {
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

export function featureName(rel) {
    const match = /^features\/([^/]+)\//.exec(rel);
    return match ? match[1] : "";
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

/** 单条导入语句的通用层边界、feature 入口隔离、shared 边界与 runtime 组合根反向导入检查。 */
export function checkImportLayerRules({ rel, kind, isTestFile, entry, depRel, addViolation }) {
    const { spec } = entry;
    const targetKind = depRel ? pathKind(depRel) : "";
    const targetsApp = targetKind === "app";
    const targetsStores = targetKind === "stores";
    const targetsComponents = targetKind === "components";
    const targetsFeatures = targetKind === "features";
    const targetsLegacyLayer = targetKind === "lib" || targetKind === "services" || targetKind === "components";

    if (matchesDepPath(depRel, "shared/ui")) {
        addViolation("no-legacy-shared-ui", rel, spec, `${rel}: 禁止引用已移除的 src/shared/ui/（${spec}），请改用 @/shared/components/ui/`);
    }

    const isRuntimeTarget = matchesDepPath(depRel, "features/runtime");
    if (isRuntimeTarget && !rel.startsWith("app/") && !rel.startsWith("features/runtime/")) {
        addViolation("runtime-reverse-import", rel, spec, `${rel}: 禁止 feature/业务层反向依赖运行的组合根（${spec}），请通过 shared 具名运行时端口调用`);
    }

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
        if (!isTestFile && rel !== "shared/runtime-bridge.ts" && matchesDepPath(depRel, "shared/runtime-bridge")) {
            addViolation(
                "shared-no-runtime-bridge",
                rel,
                spec,
                `${rel}: shared 层纯基础设施禁止反向依赖 shared/runtime-bridge（${spec}），请将编排用例归位至具体 feature`,
            );
        }
    }
}

/** 汇总级检查：导出传播、死文件、未使用导出、Feature DAG 方向与循环、文件级运行时循环。 */
export function checkProjectGraphRules({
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
}) {
    // 使用关系传播：仅把真正被消费的导出名经由 starExport / namedReexport 传播给目标模块。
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

    // Feature 级循环检测。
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

    return { usedNamesByRel, reportedCycles, featureCycles };
}
