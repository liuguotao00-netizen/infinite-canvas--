import { useState } from "react";
import { Popover, Switch, Tooltip } from "antd";
import { AtSign, Link2, Sparkles } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";

type CanvasPromptReferenceToolsProps = {
    canAutoMention: boolean;
    autoLinkEnabled: boolean;
    onAutoMention: () => void;
    onAutoLinkChange: (enabled: boolean) => void;
    getPopupContainer?: (triggerNode: HTMLElement) => HTMLElement;
};

/**
 * 提示词面板底栏「智能引用」弹层（独立子模块，防提示词主面板膨胀）：
 * - AutoLink：输入素材序号/名称（如 `图1`）按 `Tab` 原地转为 `@引用` 芯片；
 * - 一键引用全文：扫描正文中未转化的素材引用并批量转换为规范 `@label`。
 */
export function CanvasPromptReferenceTools({
    canAutoMention,
    autoLinkEnabled,
    onAutoMention,
    onAutoLinkChange,
    getPopupContainer,
}: CanvasPromptReferenceToolsProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [open, setOpen] = useState(false);

    return (
        <Popover
            open={open}
            onOpenChange={setOpen}
            trigger="click"
            placement="topRight"
            arrow={false}
            getPopupContainer={getPopupContainer}
            content={
                <div
                    className="w-60 space-y-2.5 p-0.5 text-xs"
                    style={{ color: theme.node.text }}
                    data-canvas-no-zoom
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                >
                    <div>
                        <div className="font-medium leading-5">智能引用</div>
                        <div className="mt-0.5 text-[11px] leading-4" style={{ color: theme.node.muted }}>
                            输入素材序号或名称（如 图1）后按 Tab，可快速转为 @引用
                        </div>
                    </div>
                    <div className="flex items-center justify-between gap-3">
                        <span className="inline-flex items-center gap-1.5 font-medium">
                            <Link2 className="size-3.5 opacity-75" aria-hidden="true" />
                            <span>AutoLink (Tab)</span>
                        </span>
                        <Switch
                            size="small"
                            aria-label="AutoLink 开关"
                            checked={autoLinkEnabled}
                            onChange={onAutoLinkChange}
                        />
                    </div>
                    <button
                        type="button"
                        disabled={!canAutoMention}
                        onClick={() => {
                            onAutoMention();
                            setOpen(false);
                        }}
                        className="flex h-8 w-full cursor-pointer items-center justify-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition-colors hover:bg-black/[0.05] disabled:cursor-not-allowed disabled:opacity-40 dark:hover:bg-white/[0.08]"
                        style={{
                            borderColor: theme.node.stroke,
                            color: theme.node.text,
                        }}
                    >
                        <AtSign className="size-3.5" aria-hidden="true" />
                        <span>一键引用全文</span>
                    </button>
                </div>
            }
        >
            <Tooltip title="智能引用（Tab 自动补全 / 一键引用全文）">
                <button
                    type="button"
                    aria-label="智能引用"
                    className="relative grid size-7 shrink-0 cursor-pointer place-items-center rounded-full transition-colors hover:bg-black/[0.06] dark:hover:bg-white/[0.08]"
                    style={{ color: canAutoMention ? theme.node.text : theme.node.muted }}
                >
                    <Sparkles className="size-3.5" />
                    {canAutoMention ? (
                        <span
                            aria-hidden="true"
                            className="absolute right-1 top-1 size-1.5 rounded-full"
                            style={{ background: theme.node.text }}
                        />
                    ) : null}
                </button>
            </Tooltip>
        </Popover>
    );
}
