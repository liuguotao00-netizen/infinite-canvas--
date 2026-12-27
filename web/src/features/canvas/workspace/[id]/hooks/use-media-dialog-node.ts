import { useEffect, useState } from "react";
import type { CanvasNodeData } from "@/shared/types/canvas";
import type { CanvasSession } from "./use-canvas-editor";

/** 编辑器只消费临时投影；关闭弹窗或换源后不应用过期解析结果。 */
export function useMediaDialogNode(node: CanvasNodeData | null, message: { error(text: string): void }, media: CanvasSession["media"]) {
    const [resolved, setResolved] = useState<{ key: string; url: string }>();
    const key = node?.metadata?.storageKey;
    const content = node?.metadata?.content;
    useEffect(() => {
        if (!node || !key || content) return;
        let cancelled = false;
        void media.resolve(node).then((url) => {
            if (!cancelled) setResolved({ key, url });
        }, () => {
            if (!cancelled) message.error("媒体原件读取失败");
        });
        return () => { cancelled = true; };
    }, [key, content, node?.id, message]);
    if (!node || !key || content || resolved?.key !== key) return node;
    return { ...node, metadata: { ...node.metadata, content: resolved.url } };
}
