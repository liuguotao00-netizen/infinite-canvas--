import type { MouseEvent, ReactNode } from "react";

/** 工作台上传区统一文字链接按钮（渐变文字）。 */
export function WorkbenchLinkButton({
    children,
    onClick,
    className = "",
}: {
    children: ReactNode;
    onClick?: (event: MouseEvent<HTMLButtonElement>) => void;
    className?: string;
}) {
    return (
        <button
            type="button"
            onClick={onClick}
            className={`inline-flex items-center rounded-sm font-medium transition-opacity hover:opacity-75 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-sky-400/60 ${className}`}
            style={{
                backgroundImage: "linear-gradient(121deg, rgb(0, 243, 255), rgb(0, 164, 255) 21%, rgb(0, 110, 255))",
                WebkitBackgroundClip: "text",
                backgroundClip: "text",
                color: "transparent",
                WebkitTextFillColor: "transparent",
            }}
        >
            {children}
        </button>
    );
}
