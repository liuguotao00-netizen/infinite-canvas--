/** 管理端模型能力中文名称与下拉选项的唯一规范源（跨日志、模型目录、兑换码与请求协议页复用）。 */
export const ADMIN_CAPABILITY_LABELS = {
    text: "文本",
    image: "图片",
    video: "视频",
    audio: "音频",
} as const;

type AdminCapabilityKey = keyof typeof ADMIN_CAPABILITY_LABELS;

export const ADMIN_CAPABILITY_OPTIONS: Array<{ label: string; value: AdminCapabilityKey }> = [
    { label: ADMIN_CAPABILITY_LABELS.text, value: "text" },
    { label: ADMIN_CAPABILITY_LABELS.image, value: "image" },
    { label: ADMIN_CAPABILITY_LABELS.video, value: "video" },
    { label: ADMIN_CAPABILITY_LABELS.audio, value: "audio" },
];

/** 按规范能力键返回中文标签，未命中时返回指定兜底文案。 */
export function formatAdminCapabilityLabel(value?: string | null, fallback = "未知"): string {
    const key = (value || "").trim().toLowerCase();
    if (key in ADMIN_CAPABILITY_LABELS) {
        return ADMIN_CAPABILITY_LABELS[key as AdminCapabilityKey];
    }
    return fallback;
}
