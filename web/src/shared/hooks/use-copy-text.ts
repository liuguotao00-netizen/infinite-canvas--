import { App } from "antd";

function copyWithTextareaFallback(value: string): boolean {
    if (typeof document === "undefined" || !document.body) return false;
    const textarea = document.createElement("textarea");
    textarea.value = value;
    textarea.setAttribute("readonly", "");
    textarea.style.position = "fixed";
    textarea.style.top = "-9999px";
    textarea.style.opacity = "0";
    document.body.appendChild(textarea);
    const selection = document.getSelection();
    const previousRange = selection && selection.rangeCount > 0 ? selection.getRangeAt(0) : null;
    textarea.focus();
    textarea.select();
    let copied = false;
    try {
        copied = document.execCommand("copy");
    } catch {
        copied = false;
    } finally {
        document.body.removeChild(textarea);
        if (selection && previousRange) {
            selection.removeAllRanges();
            selection.addRange(previousRange);
        }
    }
    return copied;
}

/** 优先使用原生 Clipboard API，失败或非安全上下文时降级为临时 textarea 复制。 */
async function copyText(value: string): Promise<boolean> {
    if (typeof navigator !== "undefined" && navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
        try {
            await navigator.clipboard.writeText(value);
            return true;
        } catch {
            // 权限受限或非焦点上下文时回退 textarea 降级方案。
        }
    }
    return copyWithTextareaFallback(value);
}

/** 唯一剪贴板复制 Hook（基于原生 Clipboard API 与轻量降级方案）。 */
export function useCopyText() {
    const { message } = App.useApp();

    return (value: string, successText = "已复制") => {
        void copyText(value).then((ok) => {
            if (ok) message.success(successText);
            else message.error("复制失败，请手动复制");
        });
    };
}
