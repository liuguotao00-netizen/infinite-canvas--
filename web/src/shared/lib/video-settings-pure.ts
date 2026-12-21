/** 统一分辨率键：仅保留小写规范值（如 720p / 2k）；不再接受/换算旧数字无 p 写法。 */
export function normalizeVideoResolutionValue(value: string) {
    return value.trim().toLowerCase();
}
