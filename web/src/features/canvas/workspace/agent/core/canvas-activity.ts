import { foldCanvasAgentToolEvents } from "@/features/canvas/lib/canvas-agent-tool-presentation";
import type { CanvasAgentToolEvent, CanvasAssistantActivitySegment as Segment, CanvasAssistantMessage } from "@/shared/types/canvas";

/** API 只在连续事件消费时调用，Codex 按回调顺序调用。工具首次出现占位，后续回执只更新事实。 */
export function appendActivity(timeline: Segment[] = [], value: string | { callId: string }, sequence = timeline.length): Segment[] {
    if (typeof value !== "string") {
        const { callId } = value;
        if (!callId || timeline.some((part) => part.kind === "tool" && part.callId === callId)) return timeline;
        return [...timeline, { kind: "tool", id: `tool-${callId}`, callId }];
    }
    if (!value) return timeline;
    const last = timeline.at(-1);
    return last?.kind === "reasoning"
        ? [...timeline.slice(0, -1), { ...last, text: last.text + value }]
        : [...timeline, { kind: "reasoning", id: `reasoning-${sequence}`, text: value }];
}

/** 重试丢弃的是 Unicode 码点数；跨工具向前裁剪，工具位置不变。 */
export function discardReasoning(timeline: Segment[], count: number) {
    const result = timeline.slice();
    for (let i = result.length - 1; i >= 0 && count > 0; i--) {
        const part = result[i]!;
        if (part.kind !== "reasoning") continue;
        const chars = Array.from(part.text);
        if (count >= chars.length) result.splice(i, 1);
        else result[i] = { ...part, text: chars.slice(0, -count).join("") };
        count -= chars.length;
    }
    return result;
}

export function upsertToolEvent(events: CanvasAgentToolEvent[], card: CanvasAgentToolEvent) {
    const index = events.findIndex((item) => item.id === card.id);
    if (index < 0) return [...events, card];
    const result = events.slice();
    result[index] = card;
    return result;
}

type Activity = { kind: "reasoning"; key: string; text: string; streaming: boolean }
    | ({ kind: "tool" } & ReturnType<typeof foldCanvasAgentToolEvents>[number]);

/** 时间线是唯一顺序源。快照中尚未定位的事实不参与排列，只有独立审批宿主可以单独恢复。 */
export function projectActivity(message: Pick<CanvasAssistantMessage, "activityTimeline" | "toolEvents" | "status">): Activity[] {
    const timeline = message.activityTimeline ?? [];
    const facts = new Map(message.toolEvents?.map((item) => [item.id, item]));
    const result: Activity[] = [];
    const adjacent: CanvasAgentToolEvent[] = [];
    const flush = () => {
        for (const group of foldCanvasAgentToolEvents(adjacent)) result.push({ kind: "tool", ...group });
        adjacent.length = 0;
    };
    for (const part of timeline) {
        if (part.kind === "reasoning") {
            flush();
            if (part.text.trim()) result.push({ kind: "reasoning", key: part.id, text: part.text, streaming: message.status === "thinking" && part === timeline.at(-1) });
            continue;
        }
        const event = facts.get(part.callId);
        if (!event) { flush(); continue; }
        facts.delete(part.callId);
        adjacent.push(event);
    }
    flush();
    return result;
}
