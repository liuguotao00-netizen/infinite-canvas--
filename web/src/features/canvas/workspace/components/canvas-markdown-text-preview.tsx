import { type CSSProperties, type ReactNode } from "react";
import { Streamdown } from "streamdown";

import { ExternalLink } from "@/shared/components/ui/external-link";
import type { CanvasTheme } from "@/shared/lib/canvas-theme";
import { cn } from "@/shared/lib/utils";

const MARKDOWN_COMPONENTS = {
    a: ({ node: _node, href, children, ...props }: Record<string, unknown> & { node?: unknown; href?: string; children?: ReactNode }) => (
        <ExternalLink {...props} href={typeof href === "string" ? href : undefined}>
            {children}
        </ExternalLink>
    ),
} as never;

const MARKDOWN_CLASS = cn(
    "whitespace-normal break-words select-text",
    "[&_p]:my-1.5 [&_p:first-child]:mt-0 [&_p:last-child]:mb-0",
    "[&_h1]:my-2 [&_h1]:text-[1.55em] [&_h1]:font-semibold [&_h2]:my-2 [&_h2]:text-[1.3em] [&_h2]:font-semibold [&_h3]:my-2 [&_h3]:text-[1.12em] [&_h3]:font-semibold",
    "[&_ul]:my-2 [&_ul]:list-disc [&_ul]:pl-5 [&_ol]:my-2 [&_ol]:list-decimal [&_ol]:pl-5 [&_li]:my-0.5",
    "[&_blockquote]:my-2 [&_blockquote]:rounded-md [&_blockquote]:border-l-2 [&_blockquote]:pl-3 [&_blockquote]:opacity-75",
    "[&_a]:underline [&_a]:underline-offset-2",
    "[&_code]:rounded [&_code]:bg-black/6 [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono dark:[&_code]:bg-white/10",
    "[&_pre]:my-2 [&_pre]:overflow-x-auto [&_pre]:rounded-md [&_pre]:bg-black/90 [&_pre]:p-2 [&_pre]:text-white [&_pre_code]:bg-transparent [&_pre_code]:p-0",
    "[&_hr]:my-3 [&_hr]:border-0 [&_hr]:border-t [&_hr]:border-current [&_hr]:opacity-20",
    "[&_table]:my-2 [&_table]:w-full [&_table]:border-collapse [&_th]:border-b [&_th]:border-current/20 [&_th]:px-2 [&_th]:py-1 [&_th]:text-left [&_td]:border-b [&_td]:border-current/15 [&_td]:px-2 [&_td]:py-1",
    "[&_img]:max-w-full [&_img]:rounded-md",
);

type MarkdownTextPreviewProps = {
    content: string;
    theme: CanvasTheme;
    fontSize?: number;
    placeholder?: string;
    className?: string;
};

/** 文本节点的 Markdown 预览，使用 Streamdown 静态模式渲染。 */
export function MarkdownTextPreview({ content, theme, fontSize, placeholder = "双击编辑文字", className }: MarkdownTextPreviewProps) {
    const style: CSSProperties = {
        color: theme.node.text,
        ...(fontSize ? { fontSize: `${fontSize}px`, lineHeight: `${Math.round(fontSize * 1.65)}px` } : {}),
    };
    if (!content.trim()) {
        return (
            <div className={cn("h-full w-full overflow-y-auto break-words bg-transparent px-4 py-4", className)} style={style} data-canvas-no-zoom onWheelCapture={(event) => event.stopPropagation()}>
                <span style={{ color: theme.node.placeholder }}>{placeholder}</span>
            </div>
        );
    }
    return (
        <div className={cn("h-full w-full overflow-y-auto overflow-x-hidden break-words bg-transparent px-4 py-4", className)} style={style} data-canvas-no-zoom onWheelCapture={(event) => event.stopPropagation()}>
            <div className={MARKDOWN_CLASS}>
                <Streamdown mode="static" components={MARKDOWN_COMPONENTS}>
                    {content}
                </Streamdown>
            </div>
        </div>
    );
}
