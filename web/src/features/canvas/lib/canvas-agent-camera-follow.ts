const CAMERA_FOLLOW_STORAGE_KEY = "canvas-agent-camera-follow:v1";

const listeners = new Set<() => void>();

function notifyListeners() {
    for (const listener of listeners) {
        listener();
    }
}

/** 读取「Agent 镜头跟随」开关偏好，默认开启；存储不可用或读取异常时安全回退为开启。 */
export function readCanvasAgentCameraFollow(): boolean {
    if (typeof window === "undefined") return true;
    try {
        const raw = window.localStorage.getItem(CAMERA_FOLLOW_STORAGE_KEY);
        if (raw === null) return true;
        return raw !== "0" && raw !== "false";
    } catch {
        return true;
    }
}

/** 持久化「Agent 镜头跟随」开关偏好，并同步通知当前窗口订阅方立即生效。 */
export function persistCanvasAgentCameraFollow(enabled: boolean): void {
    if (typeof window === "undefined") return;
    try {
        window.localStorage.setItem(CAMERA_FOLLOW_STORAGE_KEY, enabled ? "1" : "0");
    } catch {
        // 隐私模式或配额受限时忽略持久化失败，仍通知当前会话订阅方。
    }
    notifyListeners();
}

/** 订阅「Agent 镜头跟随」开关变化（兼容同页即时切换与跨标签页 `storage` 同步）。 */
export function subscribeCanvasAgentCameraFollow(listener: () => void): () => void {
    listeners.add(listener);
    if (typeof window === "undefined") {
        return () => {
            listeners.delete(listener);
        };
    }
    const onStorage = (event: StorageEvent) => {
        if (event.key === null || event.key === CAMERA_FOLLOW_STORAGE_KEY) {
            listener();
        }
    };
    window.addEventListener("storage", onStorage);
    return () => {
        listeners.delete(listener);
        window.removeEventListener("storage", onStorage);
    };
}
