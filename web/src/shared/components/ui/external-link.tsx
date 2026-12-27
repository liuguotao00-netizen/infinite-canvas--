import type { ComponentPropsWithoutRef, ReactNode } from "react";

import { sanitizeExternalHref } from "@/shared/lib/safe-url";

type ExternalLinkProps = Omit<ComponentPropsWithoutRef<"a">, "href" | "rel" | "target"> & {
    href?: string | null;
    children?: ReactNode;
    fallbackAsSpan?: boolean;
};

/**
 * 受控外部链接组件：
 * - 强制经 `sanitizeExternalHref` 过滤协议（仅放行 http:/https:/mailto:）；
 * - 固定附加 `target="_blank"` 与 `rel="noopener noreferrer"` 防止 tabnabbing；
 * - 链接非法时降级渲染为不可点击 `<span>`（或无 href 文本），避免危险协议落入 DOM。
 */
export function ExternalLink({ href, children, className, style, title, fallbackAsSpan = true, ...rest }: ExternalLinkProps) {
    const safeHref = sanitizeExternalHref(href);
    if (!safeHref) {
        if (!fallbackAsSpan) return <>{children}</>;
        return (
            <span className={className} style={style} title={title}>
                {children}
            </span>
        );
    }
    return (
        <a {...rest} href={safeHref} target="_blank" rel="noopener noreferrer" className={className} style={style} title={title}>
            {children}
        </a>
    );
}
