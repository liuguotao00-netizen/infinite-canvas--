/** 画布侧栏共享常量：拖拽 MIME、分页大小与素材筛选选项。 */
export const CANVAS_ASSET_DRAG_TYPE = "application/x-mfncanvas-asset";
export const ASSET_PAGE_SIZE = 12;
export const PROMPT_CACHE_TIME = 24 * 60 * 60 * 1000;
export const ASSET_TYPE_OPTIONS = [
    { label: "全部", value: "" },
    { label: "文本", value: "text" },
    { label: "图片", value: "image" },
    { label: "视频", value: "video" },
    { label: "音频", value: "audio" },
];
