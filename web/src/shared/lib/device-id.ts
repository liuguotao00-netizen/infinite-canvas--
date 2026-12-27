import { safeRandomUUID } from "@/shared/lib/safe-random-uuid";
import { safeLocalStorage } from "@/shared/lib/safe-storage";

const DEVICE_ID_KEY = "mfncanvas-device-id-v1";

export function getDeviceId() {
    if (typeof window === "undefined") return "";
    const saved = safeLocalStorage.getItem(DEVICE_ID_KEY);
    if (saved) return saved;
    const id = safeRandomUUID();
    safeLocalStorage.setItem(DEVICE_ID_KEY, id);
    return id;
}