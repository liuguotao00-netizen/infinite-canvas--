import { matchesDepPath, matchesPackage } from "./ast-scan.mjs";

const CANVAS_ROOT = "features/canvas/";

/**
 * 画布 Agent 四层物理目录整目录门禁（以目录边界替代脆弱文件名白名单）：
 * - L0 `workspace/primitives/**`：零服务、零 Store、零 Agent、零 Components、零 Shared；
 * - L1 `workspace/shared/**`：跨面板业务共享件，严禁依赖 `workspace/agent/**` 与 `workspace/components/**`；
 * - L2 `workspace/agent/core/**` & `workspace/agent/skills/**`：整目录纯 TS，严禁导入 react/react-dom/.tsx/.jsx、hooks/ui/primitives/shared/components；
 * - L2.5/L3 `workspace/agent/**`：严禁反向导入 `workspace/components/**`。
 */
export function checkAgentWorkspaceRules(rel, imports, stripped, addViolation) {
    if (!rel.startsWith(CANVAS_ROOT) || /\.(test|spec)\./.test(rel)) return;
    const file = rel.slice(CANVAS_ROOT.length);

    const isAgentWorkspace = /^workspace\/agent\//.test(file);
    const isAgentPureCore = /^workspace\/agent\/(?:core|skills)\//.test(file);
    const isPrimitivesWorkspace = /^workspace\/primitives\//.test(file);
    const isSharedWorkspace = /^workspace\/shared\//.test(file);

    if (isAgentPureCore && /\.(?:tsx|jsx)$/.test(file)) {
        addViolation(
            "canvas-agent-l2-pure",
            rel,
            file,
            `${rel}: workspace/agent/core/ 与 skills/ 为纯 TS 层，禁止存放 .tsx/.jsx 文件`,
        );
    }

    for (const { spec, depRel } of imports) {
        const dep = depRel || spec;
        const local = dep.startsWith(CANVAS_ROOT) ? dep.slice(CANVAS_ROOT.length) : "";

        if (isAgentWorkspace && /^workspace\/components\//.test(local)) {
            addViolation(
                "canvas-agent-reverse-import",
                rel,
                spec,
                `${rel}: 禁止 workspace/agent/ 反向导入 workspace/components/（${spec}），请将跨面板复用件迁入 workspace/shared/ 或纯原语迁入 workspace/primitives/`,
            );
        }

        if (isAgentPureCore) {
            const forbiddenReact = matchesPackage(spec, "react") || matchesPackage(spec, "react-dom");
            const forbiddenJsx = /\.(?:tsx|jsx)$/.test(dep);
            const forbiddenUpper =
                /^workspace\/agent\/(?:hooks|ui)\//.test(local)
                || /^workspace\/(?:primitives|shared|components)\//.test(local);
            if (forbiddenReact || forbiddenJsx || forbiddenUpper) {
                addViolation(
                    "canvas-agent-l2-pure",
                    rel,
                    spec,
                    `${rel}: workspace/agent/core/ 与 skills/ 禁止导入 React、.tsx/.jsx、agent/hooks、agent/ui、primitives、shared 或 components（${spec}）`,
                );
            }
        }

        if (isPrimitivesWorkspace) {
            const forbidden =
                /^workspace\/(?:agent|components|shared)\//.test(local)
                || /^services\//.test(local)
                || matchesDepPath(depRel, "shared/stores")
                || matchesDepPath(depRel, "features/canvas/stores");
            if (forbidden) {
                addViolation(
                    "canvas-primitives-boundary",
                    rel,
                    spec,
                    `${rel}: workspace/primitives/ 必须保持真正纯 L0 展示原语，禁止导入 services/stores/workspace/agent/shared/components（${spec}）`,
                );
            }
        }

        if (isSharedWorkspace && (/^workspace\/agent\//.test(local) || /^workspace\/components\//.test(local))) {
            addViolation(
                "canvas-shared-boundary",
                rel,
                spec,
                `${rel}: workspace/shared/ 仅承载跨面板共享件，禁止反向导入 workspace/agent/ 或 workspace/components/（${spec}）`,
            );
        }
    }

    const isServerEventsFile =
        /^workspace\/agent\/core\/server-events\//.test(file)
        || file === "workspace/agent/server-events.ts";
    if (isServerEventsFile && /case\s+["']tool_completed["'][\s\S]{0,320}waiting_approval[\s\S]{0,200}status\s*:\s*["']waiting["']/.test(stripped)) {
        addViolation("legacy-event", rel, "tool_completed-waiting", `${rel}: 禁止旧 tool_completed + waiting_approval 兼容归约`);
    }
}
