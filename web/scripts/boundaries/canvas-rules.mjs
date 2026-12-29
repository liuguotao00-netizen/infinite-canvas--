import ts from "typescript";
import { isDepModule, literalText, matchesDepPath, matchesPackage, resolveTarget } from "./ast-scan.mjs";

const CANVAS_ROOT = "features/canvas/";
const CANVAS_ADAPTER = /^(?:(?:viewport|interaction|connection)\/(?:browser|live)(?:[./]|$)|rendering\/browser(?:[./]|$)|(?:media|generation)\/(?:adapters|workers)\/)/;
const PURE_CANVAS_PATH = /^(?:editor\/|(?:interaction|connection|viewport)\/|(?:media|generation)\/(?:domain|application)\/|lib\/(?:canvas-(?:wheel-intent|selection|spatial-index|history|change-origin|operations|leafer-viewport|connection-tilt)|node-resize-geometry|generation-contract)\.)/;
const REMOVED_PATH = /(?:^|\/)(?:use-canvas-viewport-transition|canvas-live-viewport|canvas-node-prompt-config|use-canvas-media-tools|canvas-connection-hit-test|canvas-video-audio-extract|canvas-audio-trim)(?:\.[cm]?[jt]sx?)?$/;
const BROWSER_NAMES = new Set([
    "window", "navigator", "localStorage", "sessionStorage", "indexedDB", "requestAnimationFrame", "cancelAnimationFrame",
    "matchMedia", "fetch", "XMLHttpRequest", "EventSource", "WebSocket", "Image", "Audio", "AudioContext", "Worker",
    "SharedWorker", "FileReader", "MutationObserver", "ResizeObserver", "DOMParser", "OffscreenCanvas", "getComputedStyle",
    "HTMLElement", "Element", "Document", "HTMLCanvasElement", "HTMLVideoElement", "HTMLImageElement", "PointerEvent", "WheelEvent", "MouseEvent",
]);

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

/** 画布纯域与展示层宿主/编解码/会话归属边界检查。 */
export function checkCanvasArchitecture(rel, source, imports, report) {
    if (!rel.startsWith(CANVAS_ROOT) || /\.(test|spec)\./.test(rel)) return;
    const file = rel.slice(CANVAS_ROOT.length);
    const pure = PURE_CANVAS_PATH.test(file) && !CANVAS_ADAPTER.test(file);
    const ui = /^(?:workspace|components|hooks)\//.test(file);
    const root = /^(?:workspace\/\[id\]\/(?:hooks\/use-canvas-editor\.ts|canvas-client-page\.tsx)|workspace\/shared-canvas-page\.tsx)$/.test(file);
    const fail = (kind, detail) => report(kind, rel, detail, `${rel}: ${kind}，请通过项目组合根和注入端口访问 ${detail}`);
    if (REMOVED_PATH.test(file)) fail("canvas-removed-path", file);
    for (const { spec, depRel, typeOnly } of imports) {
        const dep = depRel || spec;
        const local = dep.startsWith(CANVAS_ROOT) ? dep.slice(CANVAS_ROOT.length) : "";
        if (REMOVED_PATH.test(local) || /^mediabunny(?:\/|$)/.test(spec)) fail("canvas-removed-path", spec);
        const codec = /^(?:@ffmpeg\/|ffmpeg(?:[./]|$)|onnxruntime-web\b|demucs-web\b)|(?:^|[./?&-])(?:ffmpeg|workers?|sharedworker)(?:[./?&-]|$)/i.test(dep) || /[?&](?:worker|sharedworker)\b/i.test(spec);
        if (ui && (codec || (!root && /^media\/adapters\//.test(local)))) fail("canvas-ui-adapter", spec);
        if (!pure) continue;
        const external = /^(?:react(?:-dom)?|zustand|antd|idb|axios|ky|node-fetch|file-saver|@tanstack\/react-query|@leafer-ui\/[^/]+|leafer-ui)(?:\/|$)/.test(spec);
        const upper = /^(?:app|stores|hooks|components)\/|(?:^|\/)(?:components|workspace|hooks|stores?|ui|adapters?|workers?|rendering)(?:[./]|$)|^shared\/(?:runtime-bridge|media|api|auth)(?:[./]|$)|^shared\/lib\/(?:indexed-db-storage|idb-store|scoped-idb-store)/.test(dep);
        const service = /^services\//.test(local) && !(typeOnly && local.replace(/\.ts$/, "") === "services/canvas-document-commands");
        const otherFeature = dep.startsWith("features/") && (!local || /^index(?:\.|$)/.test(local));
        const reverse = /\/domain\//.test(file) && /^(?:editor|[^/]+\/application)\//.test(local);
        const dto = typeOnly && file === "lib/canvas-operations.ts" && dep.replace(/\.ts$/, "") === "shared/api/user-data";
        if (external || (upper && !dto) || codec || service || otherFeature || reverse || CANVAS_ADAPTER.test(local) || /\.(?:tsx|jsx|css|scss)$/.test(dep)) fail("canvas-core-dependency", spec);
    }
    const visit = (node) => {
        const parent = node.parent;
        if (pure && ts.isIdentifier(node) && (BROWSER_NAMES.has(node.text) || node.text === "document")) {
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
            if (BROWSER_NAMES.has(key) || key === "document") fail("canvas-core-browser", key);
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

/** 终态画布分层与历史硬切防反弹检查（domain/application/sync/collab/drag/lease/ui）。 */
export function checkCanvasTerminalRules({ rel, file, srcRoot, code, stripped, sourceFile, imports, addViolation }) {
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
}
