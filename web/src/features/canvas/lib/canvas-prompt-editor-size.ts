/**
 * 画布提示词编辑器纯数学尺寸钳位与常量（纯领域层：零 DOM / 零 Storage / 零 React）。
 */

export const PROMPT_INPUT_MIN_HEIGHT = 72;
export const PROMPT_INPUT_DEFAULT_HEIGHT = 104;
export const PROMPT_INPUT_MAX_HEIGHT = 360;

export const PROMPT_FONT_SIZE_MIN = 12;
export const PROMPT_FONT_SIZE_DEFAULT = 14;
export const PROMPT_FONT_SIZE_MAX = 20;

const PROMPT_MODAL_MIN_WIDTH = 560;
export const PROMPT_MODAL_DEFAULT_WIDTH = 860;
const PROMPT_MODAL_MIN_HEIGHT = 420;
export const PROMPT_MODAL_DEFAULT_HEIGHT = 560;
export const PROMPT_MODAL_VIEWPORT_MARGIN = 32;

export function clampPromptInputHeight(height: number): number {
    if (!Number.isFinite(height)) return PROMPT_INPUT_DEFAULT_HEIGHT;
    return Math.round(Math.min(PROMPT_INPUT_MAX_HEIGHT, Math.max(PROMPT_INPUT_MIN_HEIGHT, height)));
}

export function clampPromptFontSize(fontSize: number): number {
    if (!Number.isFinite(fontSize)) return PROMPT_FONT_SIZE_DEFAULT;
    return Math.round(Math.min(PROMPT_FONT_SIZE_MAX, Math.max(PROMPT_FONT_SIZE_MIN, fontSize)));
}

export function clampPromptModalSize(
    size: { width: number; height: number },
    viewport: { width: number; height: number },
): { width: number; height: number } {
    const maxWidth = Math.max(PROMPT_MODAL_MIN_WIDTH, Math.round(viewport.width - PROMPT_MODAL_VIEWPORT_MARGIN));
    const maxHeight = Math.max(PROMPT_MODAL_MIN_HEIGHT, Math.round(viewport.height - PROMPT_MODAL_VIEWPORT_MARGIN));
    const width = Number.isFinite(size.width)
        ? Math.round(Math.min(maxWidth, Math.max(PROMPT_MODAL_MIN_WIDTH, size.width)))
        : Math.min(maxWidth, PROMPT_MODAL_DEFAULT_WIDTH);
    const height = Number.isFinite(size.height)
        ? Math.round(Math.min(maxHeight, Math.max(PROMPT_MODAL_MIN_HEIGHT, size.height)))
        : Math.min(maxHeight, PROMPT_MODAL_DEFAULT_HEIGHT);
    return { width, height };
}
