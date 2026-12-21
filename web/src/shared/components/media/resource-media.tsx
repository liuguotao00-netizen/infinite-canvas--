"use client";

import type { AudioHTMLAttributes, ImgHTMLAttributes, VideoHTMLAttributes } from "react";

import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import type { ResourceAccessVariant } from "@/shared/api/resources";

type ResourceMediaSourceProps = {
    storageKey?: string | null;
    src?: string;
    variant?: ResourceAccessVariant;
};

/** `<img>` 包装：资源引用优先解析对象存储签名直链，失败时回退同源地址。 */
export function ResourceImage({ storageKey, src = "", variant = "original", ...props }: Omit<ImgHTMLAttributes<HTMLImageElement>, "src"> & ResourceMediaSourceProps) {
    const resolved = useResourceAccessUrl(storageKey, src, { variant });
    return <img {...props} src={resolved || undefined} />;
}

/** `<video>` 包装：资源引用优先解析对象存储签名直链，默认使用 playback 变体。 */
export function ResourceVideo({ storageKey, src = "", variant = "playback", ...props }: Omit<VideoHTMLAttributes<HTMLVideoElement>, "src"> & ResourceMediaSourceProps) {
    const resolved = useResourceAccessUrl(storageKey, src, { variant });
    return <video {...props} src={resolved || undefined} />;
}

/** `<audio>` 包装：资源引用优先解析对象存储签名直链，失败时回退同源地址。 */
export function ResourceAudio({ storageKey, src = "", variant = "original", ...props }: Omit<AudioHTMLAttributes<HTMLAudioElement>, "src"> & ResourceMediaSourceProps) {
    const resolved = useResourceAccessUrl(storageKey, src, { variant });
    return <audio {...props} src={resolved || undefined} />;
}
