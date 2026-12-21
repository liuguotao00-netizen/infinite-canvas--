/** 本地已保存、云端待同步时的提示文案（纯函数，不进入运行时端口）。 */
export function localSavedRemotePendingMessage(localMessage: string, error: unknown) {
    const reason = error instanceof Error ? error.message : "远端同步失败";
    return `${localMessage}，${reason}`;
}
