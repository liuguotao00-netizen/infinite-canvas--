import { expect, test } from "vitest";
import {
    DEFAULT_SUBTITLE_STYLE,
    normalizeSubtitleEntries,
    normalizeSubtitleStyle,
    parseSrt,
    serializeSrt,
    subtitleActiveEntry,
    subtitleDownloadFileName,
    subtitleOverlayStyles,
} from "./video-subtitle";
import { normalizeVideoDepth, normalizeVideoEditOperation, normalizeVideoEnhance } from "./video-metadata";

test("字幕条目与样式规范化幂等并过滤非法项", () => {
    expect(normalizeSubtitleEntries([
        { index: 1, startMs: 0, endMs: 1200, text: " 字幕一 " },
        { index: 0, startMs: 2000, endMs: 1000, text: "倒置" },
        { index: 3, startMs: 1500, endMs: 2600, text: "  " },
    ])).toEqual([{ index: 1, startMs: 0, endMs: 1200, text: "字幕一" }]);
    expect(normalizeSubtitleEntries("bad")).toBeUndefined();
    const style = normalizeSubtitleStyle({ fontSize: -5, position: "left", highlightAnimation: "bounce", maxCharsPerEntry: 99 });
    expect(style).toMatchObject({ ...DEFAULT_SUBTITLE_STYLE, fontSize: 1, maxCharsPerEntry: 60 });
    expect(normalizeSubtitleStyle({ position: "top", highlightAnimation: "wipe", maxCharsPerEntry: 10 })).toMatchObject({ position: "top", highlightAnimation: "wipe", maxCharsPerEntry: 20 });
});

test("SRT 解析与序列化往返保留时间码与多行文本", () => {
    const srt = "\uFEFF1\r\n00:00:00,000 --> 00:00:01,200\r\n第一行\r\n第二行\r\n\r\n2\r\n00:00:02,500 --> 00:00:03,000\r\n字幕二\r\n\r\n非法块\r\n";
    const entries = parseSrt(srt);
    expect(entries).toEqual([
        { index: 1, startMs: 0, endMs: 1200, text: "第一行\n第二行" },
        { index: 2, startMs: 2500, endMs: 3000, text: "字幕二" },
    ]);
    expect(serializeSrt(entries)).toBe("1\n00:00:00,000 --> 00:00:01,200\n第一行\n第二行\n\n2\n00:00:02,500 --> 00:00:03,000\n字幕二\n");
    expect(serializeSrt([])).toBe("");
    expect(parseSrt("")).toEqual([]);
});

test("字幕激活判定、样式映射与下载文件名", () => {
    const entries = [{ index: 1, startMs: 1000, endMs: 2000, text: "字幕" }];
    expect(subtitleActiveEntry(entries, 999)).toBeUndefined();
    expect(subtitleActiveEntry(entries, 1000)?.text).toBe("字幕");
    expect(subtitleActiveEntry(entries, 2000)).toBeUndefined();
    expect(subtitleActiveEntry(undefined, 1000)).toBeUndefined();
    const styles = subtitleOverlayStyles({ ...DEFAULT_SUBTITLE_STYLE, position: "center", fontSize: 22, highlightPaddingX: 8, highlightPaddingY: 3, highlightRadius: 6 });
    expect(styles.container).toMatchObject({ top: "50%", transform: "translateY(-50%)" });
    expect(styles.text).toMatchObject({ fontSize: 22, color: "#ffffff" });
    expect(styles.highlight).toMatchObject({ borderRadius: 6, padding: "3px 8px", backgroundColor: "#111111" });
    expect(subtitleDownloadFileName("视频/一")).toBe("视频-一.srt");
    expect(subtitleDownloadFileName()).toBe("字幕.srt");
});

test("视频编辑操作/增强/深度元数据规范化", () => {
    expect(normalizeVideoEditOperation(" enhance ")).toBe("enhance");
    expect(normalizeVideoEditOperation("unknown")).toBeUndefined();
    expect(normalizeVideoEditOperation(12)).toBeUndefined();
    expect(normalizeVideoEnhance({ sourceNodeId: " s ", model: "m", resolution: "1080p", fps: 30, bitrateLevel: "high", bitrate: 8_000_000, extra: 1 })).toEqual({ sourceNodeId: "s", model: "m", resolution: "1080p", fps: 30, bitrateLevel: "high", bitrate: 8_000_000 });
    expect(normalizeVideoEnhance({ sourceNodeId: "", model: "m", resolution: "1080p" })).toBeUndefined();
    expect(normalizeVideoDepth({ sourceNodeId: "s", model: "d", extra: 1 })).toEqual({ sourceNodeId: "s", model: "d" });
});
