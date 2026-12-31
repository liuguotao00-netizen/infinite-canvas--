import { Tooltip } from "antd";
import { Laptop } from "lucide-react";
import { Link } from "react-router";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { useBridgeDevicesQuery } from "../hooks/use-bridge-queries";

/**
 * 画布云端 Agent 输入框底栏「本地连接」胶囊（由 L4 组合根插槽注入）：
 * - `!localBridgeEnabled` 时返回 `null` 且绝不发起任何 API 请求；
 * - 与 `/bridge` 页面共享 `["bridge", userId, "devices"]` Query 缓存；
 * - 有在线设备显示 `本机 · N`，无在线设备显示 `接入电脑`，点击跳转 `/bridge`。
 */
export function CanvasBridgeConnectorPill() {
    const userId = useUserStore((state) => state.user?.id);
    const localBridgeEnabled = useConfigStore((state) => state.publicSettings?.features?.localBridgeEnabled === true);
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];

    const devicesQuery = useBridgeDevicesQuery(userId, localBridgeEnabled);

    if (!localBridgeEnabled) return null;

    const onlineCount = (devicesQuery.data?.devices ?? []).filter(
        (d) => d.status === "active" && d.connectionState === "online",
    ).length;

    const label = onlineCount > 0 ? `本机 · ${onlineCount}` : "接入电脑";
    const tooltip =
        onlineCount > 0
            ? `${onlineCount} 台本地电脑在线，点击管理本地连接`
            : "接入本地电脑执行受控 MCP、FFmpeg、剪映草稿或终端 Agent";

    return (
        <Tooltip title={tooltip}>
            <Link
                to="/bridge"
                aria-label={label}
                className="inline-flex h-7 shrink-0 items-center gap-1.5 rounded-lg px-2 text-xs font-medium no-underline transition-colors"
                style={{
                    color: onlineCount > 0 ? (colorTheme === "dark" ? "#6ee7b7" : "#047857") : theme.node.muted,
                    background:
                        onlineCount > 0
                            ? colorTheme === "dark"
                                ? "rgba(16, 185, 129, 0.14)"
                                : "rgba(5, 150, 105, 0.085)"
                            : theme.toolbar.itemHover,
                }}
            >
                {onlineCount > 0 ? (
                    <span className="size-1.5 shrink-0 rounded-full bg-emerald-500" aria-hidden="true" />
                ) : (
                    <Laptop className="size-3.5 shrink-0" aria-hidden="true" />
                )}
                <span className="whitespace-nowrap">{label}</span>
            </Link>
        </Tooltip>
    );
}
