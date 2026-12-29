const FOCUS_PULSE_MS = 900;

let activeHoverElement: HTMLElement | null = null;
const pulseTimers = new Map<HTMLElement, ReturnType<typeof setTimeout>>();

function queryCanvasNodeElement(nodeId: string): HTMLElement | null {
    if (typeof document === "undefined" || !nodeId) return null;
    const escapedId = typeof CSS !== "undefined" && typeof CSS.escape === "function" ? CSS.escape(nodeId) : nodeId.replace(/"/g, '\\"');
    return document.querySelector<HTMLElement>(`[data-node-id="${escapedId}"]`);
}

/** 悬停对话内节点芯片或变更行时，在画布对应节点上切换轻量边框高亮（纯 DOM 属性，零 React 重渲染）。 */
export function setCanvasAgentHoverHighlight(nodeId: string | null) {
    if (activeHoverElement) {
        delete activeHoverElement.dataset.agentHoverHighlight;
        activeHoverElement = null;
    }
    if (!nodeId) return;
    const element = queryCanvasNodeElement(nodeId);
    if (!element) return;
    element.dataset.agentHoverHighlight = "true";
    activeHoverElement = element;
}

/** 点击定位单节点或多节点后触发短促脉冲框选反馈，让用户瞬间锁定落点。 */
export function pulseCanvasAgentFocusNodes(nodeIds: readonly string[]) {
    for (const nodeId of nodeIds.slice(0, 12)) {
        const element = queryCanvasNodeElement(nodeId);
        if (!element) continue;
        const previous = pulseTimers.get(element);
        if (previous) clearTimeout(previous);
        delete element.dataset.agentFocusPulse;
        void element.offsetWidth;
        element.dataset.agentFocusPulse = "true";
        pulseTimers.set(
            element,
            setTimeout(() => {
                delete element.dataset.agentFocusPulse;
                pulseTimers.delete(element);
            }, FOCUS_PULSE_MS),
        );
    }
}
