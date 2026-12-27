import { createIdbStore } from "@/shared/lib/idb-store";
import { createScopedIdbStore } from "@/shared/lib/scoped-idb-store";
import type { CanvasClipboard } from "../workspace/utils/canvas-clipboard";

/** 同账号短期复制包：按账号 scope 隔离写入 IndexedDB，刷新/同源多标签可恢复；过期或切号拒绝。 */
const CANVAS_CLIPBOARD_TTL_MS = 30 * 60 * 1000;
const CLIPBOARD_VERSION = 2;
const CLIPBOARD_KEY = "latest";

type StoredCanvasClipboard = {
    version: number;
    expiresAt: number;
    clipboard: CanvasClipboard;
};

const clipboardStore = createScopedIdbStore(createIdbStore("mfncanvas", "canvas_clipboard"));

export function isCanvasClipboardRecordExpired(record: { version?: number; expiresAt?: number } | null | undefined, now = Date.now()) {
    return !record || record.version !== CLIPBOARD_VERSION || !Number.isFinite(record.expiresAt) || (record.expiresAt as number) <= now;
}

export async function saveCanvasClipboard(clipboard: CanvasClipboard, now = Date.now()) {
    const record: StoredCanvasClipboard = { version: CLIPBOARD_VERSION, expiresAt: now + CANVAS_CLIPBOARD_TTL_MS, clipboard };
    await clipboardStore.setItem(CLIPBOARD_KEY, record);
}

/** 读取当前账号 scope 的复制包；token 必须与系统剪贴板不透明标记一致，否则视为用户已复制其他系统内容。 */
export async function loadCanvasClipboard(token?: string, now = Date.now()): Promise<CanvasClipboard | null> {
    let stored: StoredCanvasClipboard | null;
    try {
        stored = await clipboardStore.getItem<StoredCanvasClipboard>(CLIPBOARD_KEY);
    } catch {
        return null;
    }
    if (isCanvasClipboardRecordExpired(stored, now)) return null;
    const clipboard = stored?.clipboard;
    if (!clipboard || !Array.isArray(clipboard.nodes) || !Array.isArray(clipboard.connections)) return null;
    if (token && clipboard.token !== token) return null;
    return clipboard;
}
