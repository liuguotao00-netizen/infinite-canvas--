

export function imageReferenceLabel(index: number) {
    return `图片${index + 1}`;
}

/** 一键独立去背景规范提示词（全仓唯一单源，供画布图层拆解、画布商品卡与 /assets 资产库共享）。 */
export function buildSharedRemoveBackgroundPrompt(): string {
    return "移除图片背景，完整保留画面主体轮廓、细节与自然边缘，输出真实透明背景（alpha=0）的 PNG，保持原图构图、位置与比例不变，不要裁切、不要居中重排、不要用棋盘格或纯色背景冒充透明。";
}


