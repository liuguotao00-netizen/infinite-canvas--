import { saveAs } from "file-saver";
import { downloadRemoteMedia, resolveMediaUrl } from "@/shared/media/file-storage";
import { downloadGeneratedImage, resolveImageUrl, uploadImage, type UploadedImage } from "@/shared/media/image-storage";
import { createMediaActions } from "../application/actions";
import { cropDataUrl, splitDataUrl, upscaleDataUrl } from "./image-data";

/** 原件操作不请求视频播放变体。FFmpeg 及其工作线程只在用户确认处理时载入。 */
export function browserMedia(signal: AbortSignal) {
    const saveImage = async (source: Promise<string | Blob>) => {
        const url = await source;
        signal.throwIfAborted();
        return uploadImage(url);
    };
    return createMediaActions<UploadedImage, File>({
        async resolve({ kind, storageKey, content }) {
            signal.throwIfAborted();
            const url = await (kind === "image" ? resolveImageUrl(storageKey, content) : resolveMediaUrl(storageKey, content));
            signal.throwIfAborted();
            return url;
        },
        async download(url, source, basename) {
            if (source.kind === "image") return void await downloadGeneratedImage(url, basename, source.mimeType, { jpeg: true });
            const blob = await downloadRemoteMedia(url);
            signal.throwIfAborted();
            const extension = (source.mimeType || blob.type).split(";")[0].split("/")[1]?.replace(/^mpeg$/, "mp3").replace(/^x-wav$/, "wav");
            saveAs(blob, `${basename}.${extension || (source.kind === "video" ? "mp4" : "mp3")}`);
        },
        async audio(url, name, clip) {
            const [{ extractWav }, blob] = await Promise.all([import("./ffmpeg"), downloadRemoteMedia(url)]);
            return extractWav(blob, name, signal, clip);
        },
        crop: (url, params) => saveImage(cropDataUrl(url, params)),
        split: splitDataUrl,
        upscale: (url, params) => saveImage(upscaleDataUrl(url, params)),
        async saveText(filename, text, mimeType) {
            signal.throwIfAborted();
            saveAs(new Blob([text], { type: mimeType }), filename);
        },
    });
}
