import { Loader2, Sparkles, Square } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import type { CanvasAssistantMessage } from "@/shared/types/canvas";

type CanvasAssistantStatusStripProps = {
    colorTheme: "light" | "dark";
    isDraftProject?: boolean;
    isRunning: boolean;
    messages: readonly CanvasAssistantMessage[];
    onStop?: () => void;
};

function latestActivityText(messages: readonly CanvasAssistantMessage[]): string | undefined {
    for (let index = messages.length - 1; index >= 0; index -= 1) {
        const message = messages[index];
        if (message?.role !== "assistant") continue;
        if (message.activity?.trim()) return message.activity.trim();
        if (message.status === "thinking" || message.status === "running" || message.status === "waiting") {
            return message.status === "waiting" ? "等待确认或后台任务完成" : "Agent 正在处理中…";
        }
        break;
    }
    return undefined;
}

/**
 * 画布助手顶部状态/工作/提示条：
 * - 运行/等待阶段展示当前活动摘要与快捷停止入口；
 * - 未物化草稿态展示轻提示，无状态可展示时返回 null 零占位。
 */
export function CanvasAssistantStatusStrip({
    colorTheme,
    isDraftProject,
    isRunning,
    messages,
    onStop,
}: CanvasAssistantStatusStripProps) {
    const theme = canvasThemes[colorTheme];
    const activity = isRunning ? latestActivityText(messages) : undefined;
    if (!activity && !isDraftProject) return null;

    return (
        <div
            data-slot="canvas-assistant-status-strip"
            className="flex shrink-0 items-center justify-between gap-2 border-b px-3.5 py-1.5 text-[11.5px]"
            style={{
                borderColor: colorTheme === "dark" ? "rgba(255, 255, 255, 0.08)" : theme.node.stroke,
                background: `color-mix(in srgb, ${theme.node.text} 3%, transparent)`,
                color: theme.node.muted,
            }}
        >
            <div className="flex min-w-0 items-center gap-1.5">
                {activity ? (
                    <Loader2 className="size-3 shrink-0 animate-spin opacity-80" aria-hidden="true" />
                ) : (
                    <Sparkles className="size-3 shrink-0 opacity-70" aria-hidden="true" />
                )}
                <span className="truncate">
                    {activity || "草稿画布尚未保存，发送消息或添加节点后将自动物化"}
                </span>
            </div>
            {activity && onStop ? (
                <button
                    type="button"
                    onClick={onStop}
                    aria-label="停止当前 Agent 运行"
                    className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium transition-opacity hover:opacity-100 opacity-80"
                    style={{ color: theme.node.text }}
                >
                    <Square className="size-2.5 fill-current" aria-hidden="true" />
                    <span>停止</span>
                </button>
            ) : null}
        </div>
    );
}
