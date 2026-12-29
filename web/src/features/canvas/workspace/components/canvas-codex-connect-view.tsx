import { useEffect, useState } from "react";
import { Button, Input, Tooltip } from "antd";
import { ChevronDown, Copy, KeyRound, Link2, MessageSquare, PlugZap } from "lucide-react";
import { useCopyText } from "@/shared/hooks/use-copy-text";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { useCodexAgent } from "../agent/hooks/use-codex-agent";

const pluginCommand = "codex plugin marketplace add ./canvas-agent\ncodex plugin add canvas-agent@mfncanvas";

function buildStartBridgeCommand(): string {
    const currentOrigin = typeof window !== "undefined" ? (window.location?.origin || "").trim() : "";
    if (!currentOrigin || currentOrigin === "null") {
        return "npx -y @mfncanvas/canvas-agent@latest";
    }
    return `npx -y @mfncanvas/canvas-agent@latest --origin ${currentOrigin}`;
}

export function CanvasCodexConnectView({ agent, onChat }: {
    agent: Pick<ReturnType<typeof useCodexAgent>, "connection" | "status" | "error" | "connect" | "disconnect">;
    onChat: () => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const copyText = useCopyText();
    const [draft, setDraft] = useState(agent.connection);
    const startCommand = buildStartBridgeCommand();
    const connected = agent.status === "ready";
    const connecting = agent.status === "connecting";
    const statusText = { idle: "未连接", connecting: "连接中", ready: "已连接", error: "连接失败" }[agent.status];
    useEffect(() => setDraft(agent.connection), [agent.connection.endpoint, agent.connection.token]);

    const statusDotClass = connected
        ? "bg-emerald-500"
        : connecting
            ? "bg-amber-500 animate-pulse"
            : agent.status === "error"
                ? "bg-red-500"
                : "bg-foreground/30";

    const commandBlock = (command: string, label?: string) => (
        <div
            className="flex items-center gap-2 rounded-lg border px-2.5 py-2"
            style={{
                borderColor: theme.node.stroke,
                background: colorTheme === "dark" ? "rgba(255, 255, 255, 0.03)" : "rgba(24, 24, 27, 0.025)",
            }}
        >
            {label ? <span className="shrink-0 text-[11px]" style={{ color: theme.node.muted }}>{label}</span> : null}
            <code className="min-w-0 flex-1 overflow-x-auto whitespace-pre text-[11px] leading-5">{command}</code>
            <Tooltip title="复制命令">
                <Button
                    type="text"
                    size="small"
                    className="!size-6 !min-w-6 shrink-0"
                    style={{ color: theme.node.muted }}
                    icon={<Copy className="size-3.5" />}
                    onClick={() => copyText(command, "命令已复制")}
                    aria-label={label ? `复制${label}命令` : "复制命令"}
                />
            </Tooltip>
        </div>
    );

    return (
        <div className="space-y-4 text-xs">
            {/* 首屏直接置顶连接配置卡，省去每次滚动长教程 */}
            <div
                className="rounded-xl border p-3.5"
                style={{
                    borderColor: theme.node.stroke,
                    background: colorTheme === "dark" ? "rgba(255, 255, 255, 0.025)" : "rgba(24, 24, 27, 0.015)",
                }}
            >
                <div className="flex items-center justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-2">
                        <span className="text-sm font-medium">本地桥接连接</span>
                        <span className="inline-flex items-center gap-1.5 text-[11px]" style={{ color: connected ? theme.node.text : theme.node.muted }}>
                            <span className={`size-1.5 rounded-full ${statusDotClass}`} aria-hidden="true" />
                            <span>{statusText}</span>
                        </span>
                    </div>
                    <Button
                        size="small"
                        type={connected || connecting ? "default" : "primary"}
                        className="!h-7 !rounded-lg !px-2.5 !text-xs"
                        icon={<PlugZap className="size-3.5" />}
                        onClick={async () => {
                            if (connected || connecting) agent.disconnect();
                            else if (await agent.connect(draft)) onChat();
                        }}
                    >
                        {connected || connecting ? "断开" : "连接"}
                    </Button>
                </div>
                <p className="mt-1 text-xs leading-5" style={{ color: theme.node.muted }}>
                    通过 Codex 插件打开会自动带入信息，也可手动粘贴本地地址与 Token。
                </p>

                <div className="mt-3 space-y-2.5">
                    <label className="block space-y-1">
                        <span className="text-xs font-medium" style={{ color: theme.node.muted }}>本地地址</span>
                        <Input
                            prefix={<Link2 className="mr-1 size-3.5" style={{ color: theme.node.faint }} />}
                            aria-label="本地 Agent 地址"
                            value={draft.endpoint}
                            onChange={(event) => setDraft((current) => ({ ...current, endpoint: event.target.value }))}
                            placeholder="http://127.0.0.1:3210"
                        />
                    </label>
                    <label className="block space-y-1">
                        <span className="text-xs font-medium" style={{ color: theme.node.muted }}>连接 Token</span>
                        <Input.Password
                            prefix={<KeyRound className="mr-1 size-3.5" style={{ color: theme.node.faint }} />}
                            aria-label="连接 Token"
                            value={draft.token}
                            onChange={(event) => setDraft((current) => ({ ...current, token: event.target.value }))}
                            placeholder="插件自动填入，或粘贴 Connect token"
                        />
                    </label>
                    {agent.error ? <p role="alert" className="text-xs leading-5 text-red-500">{agent.error}</p> : null}
                    {connected ? (
                        <Button type="primary" block className="!h-8 !rounded-lg !text-xs" icon={<MessageSquare className="size-3.5" />} onClick={onChat}>
                            进入外部 Agent 对话
                        </Button>
                    ) : null}
                </div>
            </div>

            {/* 两种接入方式精简排布 */}
            <div className="space-y-3 px-0.5">
                <div className="space-y-1.5">
                    <h3 className="text-[13px] font-medium">方式一：Codex 插件接入</h3>
                    <p className="leading-5" style={{ color: theme.node.muted }}>
                        安装插件后新建对话并说“帮我打开并连接到没烦恼创作”，将自动启动桥接并带入 Token。
                    </p>
                    {commandBlock(pluginCommand)}
                </div>

                <div className="space-y-1.5 border-t pt-3" style={{ borderColor: theme.node.stroke }}>
                    <h3 className="text-[13px] font-medium">方式二：直接启动本地桥接</h3>
                    <p className="leading-5" style={{ color: theme.node.muted }}>
                        在终端运行下方命令启动服务，将打印出的 Connect token 粘贴到上方即可。
                    </p>
                    {commandBlock(startCommand)}
                </div>

                <details className="group border-t pt-2.5" style={{ borderColor: theme.node.stroke }}>
                    <summary className="flex cursor-pointer list-none items-center justify-between text-xs font-medium opacity-75 transition-opacity hover:opacity-100 [&::-webkit-details-marker]:hidden">
                        <span>通用 MCP 与卸载命令</span>
                        <ChevronDown className="size-3.5 transition-transform group-open:rotate-180" aria-hidden="true" />
                    </summary>
                    <div className="mt-2 space-y-1.5">
                        <p className="leading-5" style={{ color: theme.node.muted }}>
                            适用于 Claude Code、Cursor 等任意支持 MCP 的外部工具：
                        </p>
                        {commandBlock("npx -y @mfncanvas/canvas-agent@latest mcp", "MCP 命令")}
                        {commandBlock("codex plugin remove canvas-agent", "移除插件")}
                        {commandBlock("codex mcp remove mfncanvas", "移除 MCP")}
                    </div>
                </details>
            </div>
        </div>
    );
}
