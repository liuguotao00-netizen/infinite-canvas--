import { safeRandomUUID } from "@/shared/lib/safe-random-uuid";

const DEVICE_ID_KEY = "mfncanvas-device-id-v1";

export function getDeviceId() {
    if (typeof window === "undefined") return "";
    const saved = localStorage.getItem(DEVICE_ID_KEY);
    if (saved) return saved;
    const id = safeRandomUUID();
    localStorage.setItem(DEVICE_ID_KEY, id);
    return id;
}