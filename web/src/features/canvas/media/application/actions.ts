import type { CanvasNodeData } from "@/shared/types/canvas";
import { canvasMediaBaseName, mediaSource, validateClip, type AudioClip, type ImageCropRect, type ImageSplitParams, type ImageUpscaleParams, type MediaSource } from "../domain/media";
import { normalizeSubtitleEntries, serializeSrt, subtitleDownloadFileName } from "../domain/video-subtitle";

/** 编解码产物由组合根决定，应用层无文件系统、浏览器或存储实现依赖。 */
export interface MediaPorts<Image, Audio> {
    resolve(source: MediaSource): Promise<string>;
    download(url: string, source: MediaSource, basename: string): Promise<void>;
    audio(url: string, name: string, clip?: AudioClip): Promise<Audio>;
    crop(url: string, crop: ImageCropRect): Promise<Image>;
    split(url: string, params: ImageSplitParams): Promise<{ row: number; column: number; dataUrl: string }[]>;
    upscale(url: string, params: ImageUpscaleParams): Promise<Image>;
    saveText(filename: string, text: string, mimeType: string): Promise<void>;
}

/** 处理前统一校验并解析原件；写入由现有图片上传、音频导入及文档提交端口完成。 */
export function createMediaActions<Image, Audio>(ports: MediaPorts<Image, Audio>) {
    async function resolve(node: CanvasNodeData, kind?: "image" | "video" | "audio") {
        const source = mediaSource(node);
        if (kind && source.kind !== kind) throw new Error("媒体类型不匹配");
        const url = await ports.resolve(source);
        if (!url) throw new Error("找不到媒体原件");
        return url;
    }
    return {
        resolve,
        async download(node: CanvasNodeData) {
            await ports.download(await resolve(node), mediaSource(node), canvasMediaBaseName(node));
        },
        async audio(node: CanvasNodeData, clip?: AudioClip, duration?: number) {
            if (node.type !== "video" && node.type !== "audio") throw new Error("需要视频或音频节点");
            if (clip) validateClip(clip, duration);
            return ports.audio(await resolve(node), `${node.title || (clip ? "音频" : "视频")} ${clip ? "截取" : "音频"}.wav`, clip);
        },
        async crop(node: CanvasNodeData, crop: ImageCropRect) {
            return ports.crop(await resolve(node, "image"), crop);
        },
        async split(node: CanvasNodeData, params: ImageSplitParams) {
            return ports.split(await resolve(node, "image"), params);
        },
        async upscale(node: CanvasNodeData, params: ImageUpscaleParams) {
            return ports.upscale(await resolve(node, "image"), params);
        },
        /** 字幕 SRT 仅从节点已有 subtitleEntries 序列化下载，不伪造或自动生成字幕。 */
        async downloadSubtitles(node: CanvasNodeData) {
            if (node.type !== "video") throw new Error("仅视频节点支持下载字幕");
            const entries = normalizeSubtitleEntries(node.metadata?.subtitleEntries);
            if (!entries?.length) throw new Error("当前视频没有字幕数据");
            const text = serializeSrt(entries);
            if (!text) throw new Error("当前视频没有字幕数据");
            await ports.saveText(subtitleDownloadFileName(node.title), text, "application/x-subrip;charset=utf-8");
        },
    };
}
