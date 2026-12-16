export type ResourceStorageLocation = "oss" | "local" | "none";

export function resourceStorageLocation(storageKey?: string): ResourceStorageLocation {
    if (!storageKey) return "none";
    return storageKey.startsWith("resource:") ? "oss" : "local";
}

export function resourceStorageLabel(storageKey?: string) {
    const location = resourceStorageLocation(storageKey);
    if (location === "oss") return "已上传";
    if (location === "local") return "本地";
    return "未同步";
}

export function resourceStorageTitle(storageKey?: string) {
    const location = resourceStorageLocation(storageKey);
    if (location === "oss") return "已上传到对象存储，并以账号资源同步";
    if (location === "local") return "保存在当前浏览器本地，通常是对象存储未启用或上传失败后的降级";
    return "还没有可同步的资源标识";
}

/** antd Tag color：已上传绿、本地金、未同步默认。 */
export function resourceStorageTagColor(storageKey?: string): "green" | "gold" | "default" {
    const location = resourceStorageLocation(storageKey);
    if (location === "oss") return "green";
    if (location === "local") return "gold";
    return "default";
}
