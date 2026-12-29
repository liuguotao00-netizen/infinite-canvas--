/**
 * Agent 面板停靠与自由浮动窗口纯域几何（L1 纯 TS，零 React/DOM）：
 * - 宽屏（>= 1024px）允许用户在「右侧停靠」与「自由浮动」间一键切换；
 * - 窄屏自动强制以浮动层展示，避免挤压画布视口。
 */

export type AgentPanelDockMode = "docked" | "floating";

export type AgentFloatingBounds = {
    x: number;
    y: number;
    width: number;
    height: number;
};

export const AGENT_DOCK_MIN_VIEWPORT = 1024;
const AGENT_FLOATING_MIN_WIDTH = 340;
const AGENT_FLOATING_MAX_WIDTH = 680;
const AGENT_FLOATING_MIN_HEIGHT = 420;
const AGENT_FLOATING_MARGIN = 16;
const AGENT_FLOATING_TOP_INSET = 64;
const AGENT_DOCK_STORAGE_KEY = "mfncanvas:agent-panel-dock";

function clamp(value: number, min: number, max: number): number {
    return Math.min(Math.max(value, min), Math.max(min, max));
}

/** 计算给定视口尺寸下的默认浮动窗口坐标与宽高（靠右下舒适位置）。 */
export function defaultAgentFloatingBounds(viewportWidth: number, viewportHeight: number, preferredWidth = 420): AgentFloatingBounds {
    const maxWidth = Math.max(AGENT_FLOATING_MIN_WIDTH, Math.min(AGENT_FLOATING_MAX_WIDTH, viewportWidth - AGENT_FLOATING_MARGIN * 2));
    const width = clamp(preferredWidth, AGENT_FLOATING_MIN_WIDTH, maxWidth);
    const maxHeight = Math.max(AGENT_FLOATING_MIN_HEIGHT, viewportHeight - AGENT_FLOATING_TOP_INSET - AGENT_FLOATING_MARGIN);
    const height = clamp(Math.round(viewportHeight * 0.78), AGENT_FLOATING_MIN_HEIGHT, maxHeight);
    return {
        x: Math.max(AGENT_FLOATING_MARGIN, viewportWidth - width - AGENT_FLOATING_MARGIN),
        y: Math.max(AGENT_FLOATING_TOP_INSET, viewportHeight - height - AGENT_FLOATING_MARGIN),
        width,
        height,
    };
}

/** 将浮动窗口夹紧在当前视口可见范围内，防止拖拽越界或缩放窗口后丢失标题栏。 */
export function clampAgentFloatingBounds(
    bounds: AgentFloatingBounds,
    viewportWidth: number,
    viewportHeight: number,
): AgentFloatingBounds {
    const safeVW = Math.max(AGENT_FLOATING_MIN_WIDTH + AGENT_FLOATING_MARGIN * 2, viewportWidth);
    const safeVH = Math.max(AGENT_FLOATING_MIN_HEIGHT + AGENT_FLOATING_MARGIN * 2, viewportHeight);
    const maxWidth = Math.min(AGENT_FLOATING_MAX_WIDTH, safeVW - AGENT_FLOATING_MARGIN * 2);
    const maxHeight = Math.max(AGENT_FLOATING_MIN_HEIGHT, safeVH - AGENT_FLOATING_MARGIN * 2);
    const width = clamp(Math.round(bounds.width), AGENT_FLOATING_MIN_WIDTH, maxWidth);
    const height = clamp(Math.round(bounds.height), AGENT_FLOATING_MIN_HEIGHT, maxHeight);
    const x = clamp(Math.round(bounds.x), AGENT_FLOATING_MARGIN, safeVW - width - AGENT_FLOATING_MARGIN);
    const y = clamp(Math.round(bounds.y), AGENT_FLOATING_MARGIN, safeVH - height - AGENT_FLOATING_MARGIN);
    return { x, y, width, height };
}

/** 判断当前视口是否允许右侧停靠；窄屏强制浮动。 */
export function resolveEffectiveAgentDockMode(preferred: AgentPanelDockMode, viewportWidth: number): AgentPanelDockMode {
    if (viewportWidth < AGENT_DOCK_MIN_VIEWPORT) return "floating";
    return preferred;
}

export function readAgentPanelDockPreference(): AgentPanelDockMode {
    if (typeof window === "undefined") return "docked";
    try {
        return window.localStorage.getItem(AGENT_DOCK_STORAGE_KEY) === "floating" ? "floating" : "docked";
    } catch {
        return "docked";
    }
}

export function writeAgentPanelDockPreference(mode: AgentPanelDockMode): void {
    if (typeof window === "undefined") return;
    try {
        window.localStorage.setItem(AGENT_DOCK_STORAGE_KEY, mode);
    } catch {
        // 忽略受限环境写入失败
    }
}
