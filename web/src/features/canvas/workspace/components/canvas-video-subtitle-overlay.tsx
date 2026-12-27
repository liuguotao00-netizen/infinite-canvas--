import type { CanvasSubtitleEntry, CanvasSubtitleStyle } from "@/shared/types/canvas";
import { subtitleActiveEntry, subtitleOverlayStyles } from "../../media/domain/video-subtitle";

/** 画布视频节点实时字幕叠加：只在存在激活字幕时展示，纯展示层不拦截拖拽与播放器控件。 */
export function CanvasVideoSubtitleOverlay({ entries, style, timeMs }: { entries: CanvasSubtitleEntry[] | undefined; style: CanvasSubtitleStyle; timeMs: number }) {
    const active = subtitleActiveEntry(entries, timeMs);
    if (!active?.text.trim()) return null;
    const styles = subtitleOverlayStyles(style);
    return (
        <div className="pointer-events-none absolute z-10 flex justify-center" style={styles.container}>
            <span className="max-w-full whitespace-pre-wrap text-center" style={styles.text}>
                {active.text}
            </span>
        </div>
    );
}
