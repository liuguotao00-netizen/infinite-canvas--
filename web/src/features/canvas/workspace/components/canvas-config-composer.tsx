import { useMemo } from "react";
import type { MouseEvent, PointerEvent, ReactNode } from "react";
import { Button } from "antd";
import { X } from "lucide-react";

import { canvasGlassPanelSurface, CANVAS_GLASS_BACKDROP_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { normalizeNodeIdMentions } from "@/features/canvas/lib/canvas-prompt-tokens";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { CanvasPromptChipInput } from "../shared/canvas-prompt-chip-input";

type CanvasConfigComposerProps = {
    value: string;
    references: CanvasResourceReference[];
    children: ReactNode;
    onChange: (value: string) => void;
    onClose: () => void;
};

/** Config 节点组装提示词面板：直接复用统一 CanvasPromptChipInput，保证胶囊、缩略图预览与 `@` 触发规则全画布单源一致。 */
export function CanvasConfigComposer({ value, references, children, onChange, onClose }: CanvasConfigComposerProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const normalizedValue = useMemo(() => normalizeNodeIdMentions(value, references), [references, value]);

    const stopCanvasInteraction = (event: PointerEvent | MouseEvent) => event.stopPropagation();

    return (
        <div
            data-canvas-no-zoom
            className={`rounded-2xl border p-3 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
            style={canvasGlassPanelSurface(colorTheme)}
            onMouseDown={stopCanvasInteraction}
            onPointerDown={stopCanvasInteraction}
            onWheel={(event) => event.stopPropagation()}
        >
            <div className="mb-2 flex items-center justify-between gap-2">
                <div className="flex min-w-0 items-baseline gap-2">
                    <div className="shrink-0 text-xs font-semibold">组装提示词</div>
                    <div className="truncate text-[11px] opacity-55">@ 引用已连接素材，发送前按当前连接重新编号</div>
                </div>
                <Button size="small" type="text" className="!h-7 !w-7 !min-w-7 !p-0" icon={<X className="size-3.5" />} onClick={onClose} aria-label="关闭组装提示词" />
            </div>
            {children}
            <CanvasPromptChipInput
                value={normalizedValue}
                references={references}
                onChange={onChange}
                sendOnEnter={false}
                className="h-64 w-full cursor-text overflow-y-auto rounded-xl px-3 py-2 text-sm leading-7 outline-none"
                style={{ background: "transparent", color: theme.node.text }}
                placeholder="输入提示词，按 @ 引用连接的图片、视频、音频或文本"
                placeholderClassName="leading-7"
            />
        </div>
    );
}
