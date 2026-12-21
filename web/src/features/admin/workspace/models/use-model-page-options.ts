import { useMemo } from "react";
import type { RequestProtocol } from "@/features/admin/services/api/request-protocols";

/** 管理端模型筛选/协议版本下拉选项派生。 */
export function useModelPageOptions(input: { open: boolean; watchedProtocol: string; requestProtocols: RequestProtocol[]; channels: { id: string; name: string }[] }) {
    const { open, watchedProtocol, requestProtocols, channels } = input;
    const protocolReleases = useMemo(() => {
        const protocol = open ? watchedProtocol : "";
        if (!protocol) return [];
        const item = requestProtocols.find((entry) => entry.providerId === protocol);
        return item?.releases || [];
    }, [requestProtocols, watchedProtocol, open]);

    const protocolReleaseOptions = useMemo(
        () =>
            protocolReleases.map((release) => ({
                value: release.sha256,
                label: `v${release.version} · ${release.sha256.slice(0, 12)}${release.current ? "（当前）" : ""}`,
            })),
        [protocolReleases],
    );

    const channelFilterOptions = useMemo(
        () => [{ label: "全部渠道", value: "all" }, ...channels.map((channel) => ({ label: channel.name, value: channel.id }))],
        [channels],
    );
    return { protocolReleases, protocolReleaseOptions, channelFilterOptions };
}
