import { useCallback, useMemo, useState } from "react";
import { App } from "antd";
import { APP_VERSION } from "@/shared/constant/env";
import { type ReleaseInfo } from "@/features/layout/lib/release";

function readLocalReleases(): ReleaseInfo[] {
    try {
        return JSON.parse(import.meta.env.VITE_APP_RELEASES || "[]");
    } catch {
        return [];
    }
}

export function useVersionCheck() {
    const currentVersion = APP_VERSION;
    const { message } = App.useApp();
    const localReleases = useMemo(readLocalReleases, []);
    const latestVersion = currentVersion;
    const [releases] = useState<ReleaseInfo[]>(localReleases);
    const [checking, setChecking] = useState(false);
    const [open, setOpen] = useState(false);

    const checkLatestRelease = useCallback(
        async (showMessage = false) => {
            setChecking(true);
            try {
                if (showMessage) message.success("当前已是最新版本");
                return true;
            } finally {
                setChecking(false);
            }
        },
        [message],
    );

    const openReleaseModal = useCallback(() => {
        setOpen(true);
    }, []);

    return {
        open,
        setOpen,
        openReleaseModal,
        latestVersion,
        releases,
        checking,
        hasNewVersion: false,
        checkLatestRelease,
    };
}
