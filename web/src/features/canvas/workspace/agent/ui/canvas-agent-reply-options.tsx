import { ArrowRight } from "lucide-react";
import type { SyntheticEvent } from "react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { AgentReplyOption } from "../core/agent-reply-options";

type AgentReplyOptionCardsProps = {
    options: readonly AgentReplyOption[];
    onSelect: (option: AgentReplyOption) => void;
    disabled?: boolean;
    label?: string;
};

const stop = (event: SyntheticEvent) => event.stopPropagation();

/**
 * 可点击的 Agent 回复选项卡片：点击即作为用户消息发送，免去手动输入编号。
 */
export function AgentReplyOptionCards({ options, onSelect, disabled = false, label = "快捷选择下一步" }: AgentReplyOptionCardsProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    return (
        <div className="mt-2 flex flex-col gap-1.5" role="group" aria-label={label}>
            {options.map((option) => (
                <button
                    key={`${option.marker}-${option.text}`}
                    type="button"
                    disabled={disabled}
                    title={option.text}
                    onMouseDown={stop}
                    onPointerDown={stop}
                    onClick={(event) => {
                        stop(event);
                        onSelect(option);
                    }}
                    className="group/opt flex w-full cursor-pointer items-center gap-2.5 rounded-xl border px-3 py-2 text-left transition-all hover:border-foreground/30 disabled:cursor-not-allowed disabled:opacity-50"
                    style={{
                        borderColor: theme.node.stroke,
                        background: `color-mix(in srgb, ${theme.node.text} 3%, transparent)`,
                        color: theme.node.text,
                    }}
                >
                    <span
                        className="grid size-5 shrink-0 place-items-center rounded-md text-[11px] font-semibold"
                        style={{
                            background: `color-mix(in srgb, ${theme.node.text} 10%, transparent)`,
                            color: theme.node.text,
                        }}
                        aria-hidden="true"
                    >
                        {option.marker}
                    </span>
                    <span className="min-w-0 flex-1">
                        <span className="block truncate text-xs font-medium leading-4">{option.title}</span>
                        {option.detail ? (
                            <span className="mt-0.5 block truncate text-[11px] leading-4" style={{ color: theme.node.muted }}>
                                {option.detail}
                            </span>
                        ) : null}
                    </span>
                    <ArrowRight
                        className="size-3.5 shrink-0 opacity-45 transition-transform group-hover/opt:translate-x-0.5 group-hover/opt:opacity-90"
                        style={{ color: theme.node.muted }}
                        aria-hidden="true"
                    />
                </button>
            ))}
        </div>
    );
}
