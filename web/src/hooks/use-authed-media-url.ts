import { useEffect, useState } from "react";

import { apiGetBlob } from "@/services/api/request";
import { useUserStore } from "@/stores/use-user-store";

type MediaState = {
    url: string;
    loading: boolean;
    error: boolean;
};

/** 同一站点的 `/api/...` 媒体接口需要 Bearer 鉴权，这里用登录态拉取 Blob 并转成本地对象 URL。 */
export function useAuthedMediaUrl(source?: string | null): MediaState {
    const token = useUserStore((state) => state.token);
    const [state, setState] = useState<MediaState>({ url: "", loading: Boolean(source), error: false });

    useEffect(() => {
        if (!source) {
            setState({ url: "", loading: false, error: false });
            return;
        }
        if (!source.startsWith("/api/")) {
            setState({ url: source, loading: false, error: false });
            return;
        }
        let active = true;
        let objectUrl = "";
        setState({ url: "", loading: true, error: false });
        void apiGetBlob(source, token || undefined)
            .then((blob) => {
                if (!active) return;
                objectUrl = URL.createObjectURL(blob);
                setState({ url: objectUrl, loading: false, error: false });
            })
            .catch(() => {
                if (active) setState({ url: "", loading: false, error: true });
            });
        return () => {
            active = false;
            if (objectUrl) URL.revokeObjectURL(objectUrl);
        };
    }, [source, token]);

    return state;
}
