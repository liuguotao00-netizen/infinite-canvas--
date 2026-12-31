import { App, Modal } from "antd";
import {
    Activity,
    Laptop,
    Pause,
    Play,
    Server,
    Trash2,
} from "lucide-react";
import { useState } from "react";

import { cn } from "@/shared/lib/utils";
import { getBridgeOsLabel } from "../lib/labels";
import type { BridgeDevice } from "../lib/types";
import { createBridgeJob, revokeBridgeDevice, updateBridgeDevice } from "../services/bridge-api";

/** 从设备真实探测快照中提取简洁的能力标签（GPU / ComfyUI / 剪映 / FFmpeg / 白名单 MCP）。 */
function extractCapabilityBadges(dev: BridgeDevice): string[] {
    const badges: string[] = [];
    const probe = dev.capabilities?.probe;
    const tools = probe?.detectedTools ?? {};
    const adapters = new Set((probe?.adapters ?? []).map((item) => item.toLowerCase()));

    if (probe?.gpuName) {
        const vram = probe.gpuVramMb ? ` ${Math.round(probe.gpuVramMb / 1024)}GB` : "";
        badges.push(`${probe.gpuName}${vram}`);
    }
    if (tools.comfyui || adapters.has("comfyui")) {
        badges.push("ComfyUI");
    }
    if (probe?.jianyingDraftsDetected || tools.jianying || adapters.has("jianying")) {
        badges.push("剪映");
    }
    if (tools.ffmpeg) {
        badges.push("FFmpeg");
    }
    const mcpCount = (dev.capabilities?.mcpServers ?? []).reduce(
        (sum, s) => sum + (s.tools ?? []).filter((t) => t.whitelisted).length,
        0,
    );
    if (mcpCount > 0) {
        badges.push(`MCP ${mcpCount}`);
    }
    return badges;
}

/**
 * 已绑定设备单层精密列表。
 * 展示真实探测出的能力概要（GPU / ComfyUI / 剪映 / FFmpeg / 白名单 MCP 数），保留探测、暂停/恢复、详情与撤销。
 */
export function BridgeDevicesGrid({
    devices,
    onRefresh,
    onInspectDevice,
}: {
    devices: BridgeDevice[];
    onRefresh: () => void;
    onInspectDevice: (device: BridgeDevice) => void;
}) {
    const { message } = App.useApp();
    const [probingDeviceId, setProbingDeviceId] = useState<string | null>(null);
    const [revokeTarget, setRevokeTarget] = useState<BridgeDevice | null>(null);

    const handleProbe = async (device: BridgeDevice) => {
        setProbingDeviceId(device.id);
        try {
            await createBridgeJob({
                deviceId: device.id,
                command: "probe.system",
                arguments: {},
                timeoutSec: 20,
                summary: "环境探测与软件检测",
            });
            message.success(`已向「${device.name}」发送探测任务`);
            onRefresh();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "发送探测失败");
        } finally {
            setProbingDeviceId(null);
        }
    };

    const handleTogglePause = async (device: BridgeDevice) => {
        try {
            await updateBridgeDevice(device.id, { paused: !device.paused });
            message.success(device.paused ? "已恢复接单" : "已暂停接单");
            onRefresh();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "更新失败");
        }
    };

    const handleRevoke = async () => {
        if (!revokeTarget) return;
        try {
            await revokeBridgeDevice(revokeTarget.id);
            message.success("设备已撤销");
            setRevokeTarget(null);
            onRefresh();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "撤销失败");
        }
    };

    if (devices.length === 0) {
        return null;
    }

    return (
        <section aria-label="已绑定设备">
            <div className="border-t border-zinc-950/[0.08] dark:border-white/[0.08]">
                <div className="divide-y divide-zinc-950/[0.08] dark:divide-white/[0.08]">
                    {devices.map((dev) => {
                        const trust = dev.capabilities?.trustProfile;
                        const capabilityBadges = extractCapabilityBadges(dev);
                        const isOnline = dev.status === "active" && dev.connectionState === "online";
                        const isSuspect = dev.status === "active" && dev.connectionState === "suspect";
                        const isLinuxServer = dev.platform === "linux";
                        const grantedMcpCount = trust?.mcpServers?.length ?? dev.capabilities?.mcpServers?.length ?? 0;

                        return (
                            <article
                                key={dev.id}
                                className="flex flex-col justify-between gap-3 px-1 py-4 transition-colors sm:flex-row sm:items-center"
                            >
                                <div className="flex min-w-0 items-center gap-3.5">
                                    <div className="relative flex size-10 shrink-0 items-center justify-center rounded-[10px] bg-zinc-100 text-zinc-900 shadow-[inset_0_0_0_1px_rgba(9,9,11,0.08)] dark:bg-white/[0.06] dark:text-zinc-100 dark:shadow-[inset_0_0_0_1px_rgba(255,255,255,0.08)]">
                                        {isLinuxServer ? (
                                            <Server className="size-[18px]" strokeWidth={1.6} aria-hidden="true" />
                                        ) : (
                                            <Laptop className="size-[18px]" strokeWidth={1.6} aria-hidden="true" />
                                        )}
                                        <span
                                            className={cn(
                                                "absolute -right-0.5 -bottom-0.5 size-2.5 rounded-full border-2 border-white dark:border-[#111114]",
                                                dev.status === "revoked"
                                                    ? "bg-rose-500"
                                                    : isOnline
                                                      ? "bg-emerald-500"
                                                      : isSuspect
                                                        ? "bg-amber-500"
                                                        : "bg-zinc-400",
                                            )}
                                            aria-hidden="true"
                                        />
                                    </div>

                                    <div className="min-w-0">
                                        <div className="flex flex-wrap items-center gap-2">
                                            <span className="truncate text-sm font-semibold tracking-tight text-zinc-950 dark:text-zinc-100">
                                                {dev.name}
                                            </span>
                                            <span
                                                className={cn(
                                                    "inline-flex h-5 items-center rounded px-1.5 text-[11px] font-medium",
                                                    dev.status === "revoked"
                                                        ? "bg-rose-500/10 text-rose-700 dark:text-rose-400"
                                                        : isOnline
                                                          ? dev.paused
                                                              ? "bg-amber-500/10 text-amber-700 dark:text-amber-300"
                                                              : "bg-emerald-500/10 text-emerald-700 dark:text-emerald-400"
                                                          : isSuspect
                                                            ? "bg-amber-500/10 text-amber-700 dark:text-amber-300"
                                                            : "bg-zinc-100 text-zinc-600 dark:bg-white/[0.07] dark:text-zinc-400",
                                                )}
                                            >
                                                {dev.status === "revoked"
                                                    ? "已撤销"
                                                    : isOnline
                                                      ? dev.paused
                                                          ? "已暂停"
                                                          : "在线"
                                                      : isSuspect
                                                        ? "失联可疑"
                                                        : "离线"}
                                            </span>
                                            <span className="inline-flex h-5 items-center rounded bg-zinc-100 px-1.5 font-mono text-[11px] font-medium text-zinc-600 dark:bg-white/[0.07] dark:text-zinc-400">
                                                v{dev.clientVersion}
                                            </span>
                                            {capabilityBadges.map((label) => (
                                                <span
                                                    key={label}
                                                    className="inline-flex h-5 items-center rounded bg-zinc-100 px-1.5 text-[11px] font-medium text-zinc-600 dark:bg-white/[0.07] dark:text-zinc-300"
                                                >
                                                    {label}
                                                </span>
                                            ))}
                                        </div>

                                        <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-zinc-500 dark:text-zinc-400">
                                            <span>{getBridgeOsLabel(dev.platform, dev.arch).full}</span>
                                            <span aria-hidden="true">·</span>
                                            <span>
                                                授权 v{trust?.grantRevision ?? dev.grantRevision} · MCP 服务 {grantedMcpCount}
                                            </span>
                                            {isOnline ? (
                                                <>
                                                    <span aria-hidden="true">·</span>
                                                    <span className="inline-flex items-center gap-1.5 text-emerald-700 dark:text-emerald-400">
                                                        <span className="inline-flex h-2.5 items-end gap-[1.5px]" aria-hidden="true">
                                                            <span className="h-1 w-[2px] rounded-xs bg-emerald-500" />
                                                            <span className="h-1.5 w-[2px] rounded-xs bg-emerald-500" />
                                                            <span className="h-2.5 w-[2px] rounded-xs bg-emerald-500" />
                                                        </span>
                                                        <span className="font-mono text-[11px] tabular-nums">WSS</span>
                                                    </span>
                                                </>
                                            ) : null}
                                        </div>
                                    </div>
                                </div>

                                <div className="flex shrink-0 flex-wrap items-center gap-1">
                                    {dev.status === "active" ? (
                                        <>
                                            <button
                                                type="button"
                                                disabled={!isOnline || dev.paused || probingDeviceId === dev.id}
                                                className="inline-flex h-[30px] cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-xs font-medium text-zinc-600 transition hover:bg-zinc-100 hover:text-zinc-950 disabled:cursor-not-allowed disabled:opacity-40 dark:text-zinc-400 dark:hover:bg-white/[0.06] dark:hover:text-zinc-100"
                                                onClick={() => void handleProbe(dev)}
                                            >
                                                <Activity className="size-3.5" strokeWidth={1.6} />
                                                <span>{probingDeviceId === dev.id ? "探测中…" : "探测"}</span>
                                            </button>
                                            <button
                                                type="button"
                                                className="inline-flex h-[30px] cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-xs font-medium text-zinc-600 transition hover:bg-zinc-100 hover:text-zinc-950 dark:text-zinc-400 dark:hover:bg-white/[0.06] dark:hover:text-zinc-100"
                                                onClick={() => void handleTogglePause(dev)}
                                            >
                                                {dev.paused ? (
                                                    <Play className="size-3.5" strokeWidth={1.6} />
                                                ) : (
                                                    <Pause className="size-3.5" strokeWidth={1.6} />
                                                )}
                                                <span>{dev.paused ? "恢复" : "暂停"}</span>
                                            </button>
                                        </>
                                    ) : null}
                                    <button
                                        type="button"
                                        className="inline-flex h-[30px] cursor-pointer items-center rounded-md px-2.5 text-xs font-medium text-zinc-600 transition hover:bg-zinc-100 hover:text-zinc-950 dark:text-zinc-400 dark:hover:bg-white/[0.06] dark:hover:text-zinc-100"
                                        onClick={() => onInspectDevice(dev)}
                                    >
                                        详情
                                    </button>
                                    {dev.status === "active" ? (
                                        <button
                                            type="button"
                                            className="inline-flex h-[30px] cursor-pointer items-center gap-1 rounded-md px-2.5 text-xs font-medium text-zinc-500 transition hover:bg-rose-500/10 hover:text-rose-700 dark:text-zinc-400 dark:hover:bg-rose-500/15 dark:hover:text-rose-400"
                                            onClick={() => setRevokeTarget(dev)}
                                        >
                                            <Trash2 className="size-3.5" strokeWidth={1.6} />
                                            <span>解除</span>
                                        </button>
                                    ) : null}
                                </div>
                            </article>
                        );
                    })}
                </div>
            </div>

            <Modal
                open={Boolean(revokeTarget)}
                onCancel={() => setRevokeTarget(null)}
                onOk={() => void handleRevoke()}
                title="确认解除绑定"
                okText="解除绑定"
                okButtonProps={{ danger: true }}
                centered
                destroyOnHidden
            >
                <p className="m-0 text-sm text-zinc-600 dark:text-zinc-400">
                    解除「{revokeTarget?.name}」的绑定后，服务端会立即断开连接并拒绝所有新派发；已在电脑端启动的本地进程需在电脑上自行停止。
                </p>
            </Modal>
        </section>
    );
}
