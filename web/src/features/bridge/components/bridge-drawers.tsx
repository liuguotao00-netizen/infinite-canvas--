import { App, Button, Drawer } from "antd";
import { AlertTriangle, Check, Copy, Download, ExternalLink, FileText, ShieldCheck } from "lucide-react";
import { useState, type ReactNode } from "react";

import { cn } from "@/shared/lib/utils";
import {
    BRIDGE_SECURITY_ITEMS,
    type AgentIntegrationGuide,
} from "../lib/cli-docs-data";
import type { BridgeReleaseManifest } from "../lib/types";

type DesktopOsChoice = "darwin-arm64" | "darwin-amd64" | "windows" | "linux";

function detectCurrentOs(): DesktopOsChoice {
    if (typeof navigator === "undefined") return "darwin-arm64";
    const ua = `${navigator.userAgent} ${navigator.platform}`.toLowerCase();
    if (ua.includes("win")) return "windows";
    if (ua.includes("mac")) return "darwin-arm64";
    return "linux";
}

/**
 * 沉稳深色终端代码卡（浅深色模式下均保持高对比度可读性，带一键复制反馈）。
 */
function TerminalCodeCard({
    title,
    code,
    cardKey,
    copiedKey,
    onCopy,
}: {
    title: string;
    code: string;
    cardKey: string;
    copiedKey: string | null;
    onCopy: (text: string, label: string, key: string) => void;
}) {
    const isCopied = copiedKey === cardKey;
    return (
        <div className="overflow-hidden rounded-[10px] border border-white/[0.08] bg-[#141417] dark:bg-[#0c0c0f]">
            <div className="flex items-center justify-between gap-2 bg-[#1c1c21] px-3 py-2 text-[11.5px] text-zinc-400 dark:bg-[#15151a]">
                <span className="truncate font-medium">{title}</span>
                <button
                    type="button"
                    className={cn(
                        "inline-flex h-6 shrink-0 cursor-pointer items-center gap-1 rounded-[5px] border px-2 text-[11px] font-medium transition",
                        isCopied
                            ? "border-emerald-400/45 bg-emerald-500/10 text-emerald-400"
                            : "border-white/15 bg-white/[0.06] text-zinc-200 hover:bg-white/[0.14]",
                    )}
                    onClick={() => onCopy(code, title, cardKey)}
                    aria-label={`复制 ${title}`}
                >
                    {isCopied ? <Check className="size-3" aria-hidden="true" /> : <Copy className="size-3" aria-hidden="true" />}
                    <span>{isCopied ? "已复制" : "复制"}</span>
                </button>
            </div>
            <pre className="m-0 overflow-x-auto p-3.5 font-mono text-xs leading-relaxed text-zinc-200">
                <code>{code}</code>
            </pre>
        </div>
    );
}

function DrawerStepHeading({ index, title }: { index: number; title: string }) {
    return (
        <h3 className="m-0 flex items-center gap-2 text-[13px] font-semibold text-zinc-950 dark:text-zinc-100">
            <span
                className="inline-flex size-5 shrink-0 items-center justify-center rounded-full border border-zinc-950/10 bg-zinc-100 text-[11px] font-semibold text-zinc-700 dark:border-white/10 dark:bg-white/[0.07] dark:text-zinc-200"
                aria-hidden="true"
            >
                {index}
            </span>
            <span>{title}</span>
        </h3>
    );
}

function DrawerHeaderTitle({ title, subtitle }: { title: string; subtitle: string }) {
    return (
        <div className="pr-4">
            <div className="text-[15.5px] font-semibold tracking-tight text-zinc-950 dark:text-zinc-100">
                {title}
            </div>
            <div className="mt-0.5 text-xs font-normal text-zinc-500 dark:text-zinc-400">{subtitle}</div>
        </div>
    );
}

function useDrawerClipboard() {
    const { message } = App.useApp();
    const [copiedKey, setCopiedKey] = useState<string | null>(null);

    const handleCopy = (text: string, label: string, key: string) => {
        void navigator.clipboard
            ?.writeText(text)
            .then(() => {
                setCopiedKey(key);
                message.success(`已复制${label}`);
                window.setTimeout(() => {
                    setCopiedKey((current) => (current === key ? null : current));
                }, 1600);
            })
            .catch(() => message.warning("复制失败，请手动选中复制"));
    };

    return { copiedKey, handleCopy };
}

/**
 * 「连接新电脑」右侧滑抽屉：
 * 步骤 1：桌面客户端下载（按当前 OS 推荐主按钮 + Windows / macOS / Linux 选项 + SHA256SUMS + 克制未签名提示）；
 * 步骤 2：零配对码浏览器一键授权说明 + 2 行终端快速安装命令 + 在线预览 SKILL.md 轻量入口。
 */
export function BridgeConnectDrawer({
    open,
    onClose,
    origin,
    release,
    onOpenSkillPreview,
}: {
    open: boolean;
    onClose: () => void;
    origin: string;
    release?: BridgeReleaseManifest;
    onOpenSkillPreview: () => void;
}) {
    const { copiedKey, handleCopy } = useDrawerClipboard();
    const [selectedOs, setSelectedOs] = useState<DesktopOsChoice>(detectCurrentOs);

    const artifacts = release?.artifacts ?? [];
    const findArtifact = (platform: string, arch?: string) =>
        artifacts.find((item) => item.platform === platform && (!arch || item.arch === arch));

    const osOptions: Array<{
        id: DesktopOsChoice;
        label: string;
        shortLabel: string;
        artifact?: BridgeReleaseManifest["artifacts"][number];
    }> = [
        {
            id: "darwin-arm64",
            label: "macOS (Apple 芯片)",
            shortLabel: "macOS Apple 芯片",
            artifact: findArtifact("darwin", "arm64"),
        },
        {
            id: "darwin-amd64",
            label: "macOS (Intel)",
            shortLabel: "macOS Intel",
            artifact: findArtifact("darwin", "amd64"),
        },
        {
            id: "windows",
            label: "Windows",
            shortLabel: "Windows 64 位",
            artifact: findArtifact("windows", "amd64"),
        },
        {
            id: "linux",
            label: "Linux",
            shortLabel: "Linux 无头版",
            artifact: findArtifact("linux", "amd64"),
        },
    ];

    const currentOption = osOptions.find((item) => item.id === selectedOs) ?? osOptions[0]!;
    const installShUrl = release?.installScript || `${origin}/bridge/install.sh`;
    const installPsUrl = release?.windowsScript || `${origin}/bridge/install.ps1`;
    const isWindows = selectedOs === "windows";
    const terminalCommand = isWindows
        ? `irm ${installPsUrl} | iex\nmfn login --server ${origin} && mfn start`
        : `curl -fsSL ${installShUrl} | sh\nmfn login --server ${origin} && mfn start`;

    return (
        <Drawer
            open={open}
            onClose={onClose}
            width={480}
            destroyOnHidden
            title={
                <DrawerHeaderTitle
                    title="连接新电脑"
                    subtitle="下载客户端并在浏览器点一下「允许授权」，无需输入配对码"
                />
            }
        >
            <div className="space-y-6">
                {release?.unsignedNotice ? (
                    <div
                        className="flex items-start gap-2 rounded-lg border border-amber-500/25 bg-amber-500/[0.08] px-3 py-2.5 text-xs leading-5 text-amber-800 dark:text-amber-200"
                        role="note"
                    >
                        <AlertTriangle className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
                        <span>{release.unsignedNotice}</span>
                    </div>
                ) : null}

                {/* 步骤 1：桌面客户端下载 */}
                <section className="space-y-3">
                    <DrawerStepHeading index={1} title="下载并打开桌面客户端" />
                    <p className="m-0 text-xs leading-5 text-zinc-500 dark:text-zinc-400">
                        自动识别本机 ComfyUI、剪映草稿箱与 FFmpeg，关闭窗口后在系统托盘后台保活。
                    </p>

                    <div className="flex flex-wrap gap-1.5" role="group" aria-label="选择系统平台">
                        {osOptions.map((opt) => {
                            const active = opt.id === selectedOs;
                            return (
                                <button
                                    key={opt.id}
                                    type="button"
                                    onClick={() => setSelectedOs(opt.id)}
                                    className={cn(
                                        "inline-flex h-8 cursor-pointer items-center rounded-lg border px-2.5 text-xs font-medium transition",
                                        active
                                            ? "border-zinc-950 bg-zinc-950 text-white dark:border-zinc-100 dark:bg-zinc-100 dark:text-zinc-950"
                                            : "border-zinc-950/10 bg-white text-zinc-700 hover:bg-zinc-100 dark:border-white/10 dark:bg-zinc-900 dark:text-zinc-300 dark:hover:bg-white/[0.08]",
                                    )}
                                >
                                    {opt.label}
                                </button>
                            );
                        })}
                    </div>

                    <div className="flex flex-wrap items-center gap-2 pt-0.5">
                        {currentOption.artifact ? (
                            <Button
                                type="primary"
                                icon={<Download className="size-3.5" />}
                                href={currentOption.artifact.url}
                                target="_blank"
                                rel="noreferrer"
                            >
                                下载 {currentOption.shortLabel}
                                {currentOption.artifact.sizeLabel ? ` (${currentOption.artifact.sizeLabel})` : ""}
                            </Button>
                        ) : (
                            <span className="text-xs text-zinc-500 dark:text-zinc-400">
                                当前系统推荐使用下方终端一键安装命令（自动校验 SHA256）。
                            </span>
                        )}
                        {release?.checksumsUrl ? (
                            <a
                                href={release.checksumsUrl}
                                target="_blank"
                                rel="noreferrer"
                                className="inline-flex items-center gap-1 text-xs text-zinc-500 transition hover:text-zinc-950 dark:text-zinc-400 dark:hover:text-zinc-100"
                            >
                                <span>SHA256SUMS</span>
                                <ExternalLink className="size-3" aria-hidden="true" />
                            </a>
                        ) : null}
                    </div>
                </section>

                {/* 步骤 2：零配对码授权 + 终端安装 */}
                <section className="space-y-3">
                    <DrawerStepHeading index={2} title="浏览器一键授权（或终端快速接入）" />
                    <p className="m-0 text-xs leading-5 text-zinc-500 dark:text-zinc-400">
                        打开客户端后点击「绑定没烦恼账号」，在浏览器确认并点「允许授权」即可完成绑定（零配对码）。开发者或远程 Linux GPU 机也可直接运行下方 2 行命令：
                    </p>

                    <TerminalCodeCard
                        title={isWindows ? "Windows PowerShell" : "macOS / Linux 终端"}
                        code={terminalCommand}
                        cardKey={`connect-cli-${selectedOs}`}
                        copiedKey={copiedKey}
                        onCopy={handleCopy}
                    />

                    <div className="flex items-center justify-between pt-1">
                        <span className="text-[11.5px] text-zinc-400 dark:text-zinc-500">
                            站点地址：<code className="font-mono">{origin}</code>
                        </span>
                        <button
                            type="button"
                            onClick={onOpenSkillPreview}
                            className="inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-xs font-medium text-zinc-500 transition hover:text-zinc-950 dark:text-zinc-400 dark:hover:text-zinc-100"
                        >
                            <FileText className="size-3.5" aria-hidden="true" />
                            <span>在线预览 SKILL.md</span>
                        </button>
                    </div>
                </section>
            </div>
        </Drawer>
    );
}

/**
 * 单个本地 AI 工具配置右侧滑抽屉（免令牌 2 步本机接入）。
 */
export function BridgeAgentConfigDrawer({
    guide,
    onClose,
    origin,
}: {
    guide: AgentIntegrationGuide | null;
    onClose: () => void;
    origin: string;
}) {
    const { copiedKey, handleCopy } = useDrawerClipboard();

    return (
        <Drawer
            open={Boolean(guide)}
            onClose={onClose}
            width={480}
            destroyOnHidden
            title={
                guide ? (
                    <DrawerHeaderTitle title={`接入 ${guide.name}`} subtitle={guide.drawerSubtitle} />
                ) : null
            }
        >
            {guide ? (
                <div className="space-y-6">
                    {/* 步骤 1：一键安装 Skill + MCP */}
                    <section className="space-y-2.5">
                        <DrawerStepHeading index={1} title="安装 Skill Pack 并写入本地 MCP 配置" />
                        <p className="m-0 text-xs leading-5 text-zinc-500 dark:text-zinc-400">
                            直接复用本机 <code className="font-mono">mfn</code> 已绑定的 Ed25519 账号凭据，无需生成或粘贴任何云端令牌。
                        </p>
                        <TerminalCodeCard
                            title={guide.quickInstallTitle}
                            code={guide.quickInstallCode(origin)}
                            cardKey={`agent-quick-${guide.id}`}
                            copiedKey={copiedKey}
                            onCopy={handleCopy}
                        />
                    </section>

                    {/* 步骤 2：手动配置参考与验证提示词 */}
                    <section className="space-y-3">
                        <DrawerStepHeading index={2} title="手动配置参考与验证提示词" />
                        <div className="space-y-1 text-xs text-zinc-500 dark:text-zinc-400">
                            <div>
                                Skill 目录：<code className="font-mono text-zinc-700 dark:text-zinc-300">{guide.skillPath}</code>
                            </div>
                            <div>
                                MCP 配置：<code className="font-mono text-zinc-700 dark:text-zinc-300">{guide.mcpConfigPath}</code>
                            </div>
                        </div>

                        <TerminalCodeCard
                            title={guide.manualConfigTitle}
                            code={guide.manualConfigCode(origin)}
                            cardKey={`agent-manual-${guide.id}`}
                            copiedKey={copiedKey}
                            onCopy={handleCopy}
                        />

                        <div className="rounded-lg border border-zinc-950/[0.08] bg-zinc-50/80 p-3 dark:border-white/[0.08] dark:bg-white/[0.03]">
                            <div className="mb-1.5 flex items-center justify-between gap-2">
                                <span className="text-[11.5px] font-medium text-zinc-600 dark:text-zinc-300">
                                    验证提示词（新开对话发送测试）
                                </span>
                                <button
                                    type="button"
                                    className="inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-[11.5px] font-medium text-zinc-500 transition hover:text-zinc-950 dark:text-zinc-400 dark:hover:text-zinc-100"
                                    onClick={() => handleCopy(guide.verifyPrompt, "验证提示词", `verify-${guide.id}`)}
                                >
                                    {copiedKey === `verify-${guide.id}` ? (
                                        <Check className="size-3 text-emerald-500" aria-hidden="true" />
                                    ) : (
                                        <Copy className="size-3" aria-hidden="true" />
                                    )}
                                    <span>{copiedKey === `verify-${guide.id}` ? "已复制" : "复制"}</span>
                                </button>
                            </div>
                            <p className="m-0 text-xs leading-5 text-zinc-800 dark:text-zinc-200">{guide.verifyPrompt}</p>
                        </div>

                        {guide.tips.length > 0 ? (
                            <ul className="m-0 list-disc space-y-1 pl-4 text-xs leading-5 text-zinc-500 dark:text-zinc-400">
                                {guide.tips.map((tip) => (
                                    <li key={tip}>{tip}</li>
                                ))}
                            </ul>
                        ) : null}
                    </section>
                </div>
            ) : null}
        </Drawer>
    );
}

/**
 * 「安全边界与说明」右侧滑抽屉。
 */
export function BridgeSecurityDrawer({
    open,
    onClose,
    extraFooter,
}: {
    open: boolean;
    onClose: () => void;
    extraFooter?: ReactNode;
}) {
    return (
        <Drawer
            open={open}
            onClose={onClose}
            width={480}
            destroyOnHidden
            title={
                <DrawerHeaderTitle
                    title="安全边界与说明"
                    subtitle="本地连接始终坚持最小权限与零私钥上传原则"
                />
            }
        >
            <div className="space-y-5">
                {BRIDGE_SECURITY_ITEMS.map((item) => (
                    <section key={item.id} className="space-y-1.5">
                        <h3 className="m-0 flex items-center gap-2 text-[13px] font-semibold text-zinc-950 dark:text-zinc-100">
                            <ShieldCheck className="size-3.5 shrink-0 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
                            <span>{item.title}</span>
                        </h3>
                        <p className="m-0 pl-5 text-xs leading-5 text-zinc-500 dark:text-zinc-400">
                            {item.description}
                        </p>
                    </section>
                ))}
                {extraFooter ? <div className="border-t border-zinc-950/[0.08] pt-4 dark:border-white/[0.08]">{extraFooter}</div> : null}
            </div>
        </Drawer>
    );
}
