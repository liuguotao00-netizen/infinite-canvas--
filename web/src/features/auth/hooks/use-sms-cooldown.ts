import { useEffect, useState } from "react";

import type { SmsScene } from "@/shared/api/auth";
import { safeLocalStorage } from "@/shared/lib/safe-storage";

function storageKey(scene: SmsScene, phone: string) {
    return `sms-cooldown:${scene}:${phone.replace(/\D/g, "")}`;
}

export function useSmsCooldown(scene: SmsScene, phone: string) {
    const [seconds, setSeconds] = useState(0);

    useEffect(() => {
        const normalized = phone.replace(/\D/g, "");
        if (!normalized) {
            setSeconds(0);
            return;
        }
        const key = storageKey(scene, normalized);
        const saved = Number(safeLocalStorage.getItem(key) || 0);
        const remain = Math.max(0, Math.ceil((saved - Date.now()) / 1000));
        setSeconds(remain);
    }, [scene, phone]);

    useEffect(() => {
        if (seconds <= 0) return;
        const timer = window.setInterval(() => {
            setSeconds((current) => (current > 0 ? current - 1 : 0));
        }, 1000);
        return () => window.clearInterval(timer);
    }, [seconds]);

    const start = (retryAfterSeconds: number) => {
        const normalized = phone.replace(/\D/g, "");
        if (!normalized) return;
        const until = Date.now() + retryAfterSeconds * 1000;
        safeLocalStorage.setItem(storageKey(scene, normalized), String(until));
        setSeconds(retryAfterSeconds);
    };

    return { seconds, start, disabled: seconds > 0 };
}