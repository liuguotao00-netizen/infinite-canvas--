import { useQuery } from "@tanstack/react-query";
import {
    getBridgeLatestRelease,
    listBridgeDevices,
    listBridgeJobs,
} from "../services/bridge-api";

/**
 * Bridge 模块统一 TanStack Query Hooks：
 * 设备查询键固定为 `["bridge", userId, "devices"]`，使画布底栏胶囊与 `/bridge` 管理中心零闪烁共享缓存；
 * 当 `!localBridgeEnabled` 或未登录时严格禁用请求。
 */

export function useBridgeDevicesQuery(
    userId: string | undefined,
    localBridgeEnabled: boolean,
    options?: { refetchInterval?: number },
) {
    return useQuery({
        queryKey: ["bridge", userId, "devices"],
        queryFn: ({ signal }) => listBridgeDevices(signal),
        enabled: Boolean(userId && localBridgeEnabled),
        staleTime: 15_000,
        refetchInterval: options?.refetchInterval,
        retry: false,
    });
}

export function useBridgeLatestReleaseQuery(localBridgeEnabled: boolean) {
    return useQuery({
        queryKey: ["bridge", "release-latest"],
        queryFn: ({ signal }) => getBridgeLatestRelease(signal),
        enabled: Boolean(localBridgeEnabled),
        staleTime: 60_000,
        retry: false,
    });
}

export function useBridgeJobsQuery(userId: string | undefined, localBridgeEnabled: boolean) {
    return useQuery({
        queryKey: ["bridge", userId, "jobs"],
        queryFn: ({ signal }) => listBridgeJobs({ limit: 30 }, signal),
        enabled: Boolean(userId && localBridgeEnabled),
        refetchInterval: 6_000,
        retry: false,
    });
}
