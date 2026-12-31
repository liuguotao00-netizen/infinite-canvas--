import { useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Modal, Spin } from "antd";
import {
    Activity,
    AlertCircle,
    Copy,
    Download,
    Monitor,
    RefreshCw,
    Sparkles,
} from "lucide-react";
import { useMemo, useState } from "react";
import { Link } from "react-router";

import { cn } from "@/shared/lib/utils";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { BridgeDeviceDetailModal } from "../components/bridge-device-detail-modal";
import { BridgeDevicesGrid } from "../components/bridge-devices-grid";
import {
    BridgeAgentConfigDrawer,
    BridgeConnectDrawer,
    BridgeSecurityDrawer,
} from "../components/bridge-drawers";
import { BridgeJobDetailModal } from "../components/bridge-job-detail-modal";
import { BridgeJobsTable } from "../components/bridge-jobs-table";
import {
    useBridgeDevicesQuery,
    useBridgeJobsQuery,
    useBridgeLatestReleaseQuery,
} from "../hooks/use-bridge-queries";
import {
    AGENT_INTEGRATION_GUIDES,
    type AgentIntegrationGuide,
} from "../lib/cli-docs-data";
import {
    downloadBridgeSkillZip,
    extractBridgeSkillMarkdown,
    fetchBridgeSkillBundle,
} from "../lib/skill-zip";
import type { BridgeDevice, BridgeJob } from "../lib/types";

type BridgeViewKey = "devices" | "ai" | "jobs";

/**
 * `/bridge` 本地连接极简工作台（v2：左轻导航 224px + 右单焦点列表 + 右侧滑抽屉）。
 * 单轨本机接入模式：零云端令牌、零主屏代码墙平铺、零多层嵌套 Tab。
 */
export default function BridgePage() {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const userId = useUserStore((state) => state.user?.id);
    const publicSettings = useConfigStore((state) => state.publicSettings);
    const localBridgeEnabled = publicSettings?.features?.localBridgeEnabled === true;
    const featureExplicitlyDisabled =
        publicSettings !== null && publicSettings.features?.localBridgeEnabled !== true;

    const origin = typeof window === "undefined" ? "" : window.location.origin;

    const [activeView, setActiveView] = useState<BridgeViewKey>("devices");
    const [connectDrawerOpen, setConnectDrawerOpen] = useState(false);
    const [activeAgentGuide, setActiveAgentGuide] = useState<AgentIntegrationGuide | null>(null);
    const [securityDrawerOpen, setSecurityDrawerOpen] = useState(false);
    const [skillPreviewOpen, setSkillPreviewOpen] = useState(false);
    const [inspectDevice, setInspectDevice] = useState<BridgeDevice | null>(null);
    const [inspectJob, setInspectJob] = useState<BridgeJob | null>(null);

    const releaseQuery = useBridgeLatestReleaseQuery(localBridgeEnabled);
    const devicesQuery = useBridgeDevicesQuery(userId, localBridgeEnabled, { refetchInterval: 8_000 });
    const jobsQuery = useBridgeJobsQuery(userId, localBridgeEnabled);

    const devices = devicesQuery.data?.devices ?? [];
    const jobs = jobsQuery.data?.jobs ?? [];

    const activeDevices = useMemo(() => devices.filter((d) => d.status === "active"), [devices]);
    const onlineCount = useMemo(
        () => activeDevices.filter((d) => d.connectionState === "online").length,
        [activeDevices],
    );
    const pendingAttentionCount = useMemo(
        () =>
            jobs.filter(
                (j) =>
                    j.executionPhase === "awaiting_local_elevation" ||
                    (j.reconcileState === "outcome_unknown" &&
                        !["succeeded", "failed", "cancelled", "rejected"].includes(j.executionPhase)),
            ).length,
        [jobs],
    );

    const skillBundleQuery = useQuery({
        queryKey: ["bridge", "skill-bundle", origin],
        queryFn: ({ signal }) => fetchBridgeSkillBundle(signal),
        enabled: skillPreviewOpen,
        staleTime: 5 * 60_000,
    });
    const skillMarkdown = extractBridgeSkillMarkdown(skillBundleQuery.data);

    const refreshAll = () => {
        void queryClient.invalidateQueries({ queryKey: ["bridge", userId] });
    };

    const handleDownloadSkill = async () => {
        try {
            await downloadBridgeSkillZip();
            message.success("已下载 mfn-bridge-skill.zip");
        } catch {
            message.error("打包下载失败，请稍后重试或预览复制内容");
        }
    };

    const handleCopySkill = () => {
        if (!skillMarkdown) return;
        void navigator.clipboard
            ?.writeText(skillMarkdown)
            .then(() => message.success("已复制 SKILL.md 全文"))
            .catch(() => message.warning("复制失败，请手动选中复制"));
    };

    // 开关关闭态：极简居中提示，零设备/任务/安装包请求
    if (featureExplicitlyDisabled) {
        return (
            <main className="flex h-full items-center justify-center overflow-y-auto bg-white px-6 py-12 text-zinc-950 dark:bg-[#0b0b0d] dark:text-zinc-100">
                <div className="w-full max-w-[420px] rounded-2xl border border-zinc-950/[0.08] bg-[#f8f8f9] px-8 py-10 text-center dark:border-white/[0.08] dark:bg-[#141418]">
                    <div className="mx-auto flex size-10 items-center justify-center rounded-xl border border-zinc-950/[0.08] bg-white text-zinc-700 dark:border-white/[0.08] dark:bg-[#1c1c22] dark:text-zinc-200">
                        <Monitor className="size-[18px]" strokeWidth={1.6} aria-hidden="true" />
                    </div>
                    <h1 className="mt-4 mb-2 text-base font-semibold tracking-tight text-zinc-950 dark:text-zinc-100">
                        本地连接暂未开放
                    </h1>
                    <p className="mx-auto mb-6 text-[13px] leading-6 text-zinc-500 dark:text-zinc-400">
                        当前站点尚未开启本地连接功能。如需连接本机 ComfyUI、剪映草稿箱或本地 AI 工具，请联系管理员在后台开启。
                    </p>
                    <Link to="/canvas">
                        <Button type="primary">返回无限画布</Button>
                    </Link>
                </div>
            </main>
        );
    }

    const navItems: Array<{
        key: BridgeViewKey;
        label: string;
        icon: typeof Monitor;
        count: number;
    }> = [
        { key: "devices", label: "我的电脑", icon: Monitor, count: devices.length },
        { key: "ai", label: "AI 工具接入", icon: Sparkles, count: AGENT_INTEGRATION_GUIDES.length },
        { key: "jobs", label: "运行记录", icon: Activity, count: jobs.length },
    ];

    const sideStatusText =
        onlineCount > 0
            ? `${onlineCount} 台电脑在线`
            : activeDevices.length > 0
              ? `${activeDevices.length} 台已绑定 · 离线`
              : "尚未连接电脑";

    return (
        <div className="flex h-full flex-col overflow-hidden bg-white text-zinc-950 md:flex-row dark:bg-[#0b0b0d] dark:text-zinc-100">
            {/* 左侧轻导航（桌面端固定 224px；移动端自动折叠为顶栏横排导航） */}
            <aside className="flex shrink-0 flex-col gap-4 border-b border-zinc-950/[0.08] bg-[#f8f8f9] px-4 py-4 md:w-[224px] md:gap-5 md:border-r md:border-b-0 md:px-3 md:py-6 dark:border-white/[0.08] dark:bg-[#0f0f12]">
                <div className="flex items-center justify-between gap-2 md:block md:px-2.5">
                    <div>
                        <h2 className="m-0 text-[15px] font-semibold tracking-tight text-zinc-950 dark:text-zinc-100">
                            本地连接
                        </h2>
                        <div className="mt-1 flex items-center gap-1.5 text-xs text-zinc-500 dark:text-zinc-400">
                            <span
                                className={cn(
                                    "inline-block size-[7px] shrink-0 rounded-full",
                                    onlineCount > 0
                                        ? "bg-emerald-500 shadow-[0_0_0_3px_rgba(16,185,129,0.14)]"
                                        : "bg-zinc-400 dark:bg-zinc-600",
                                )}
                                aria-hidden="true"
                            />
                            <span className="tabular-nums">{sideStatusText}</span>
                        </div>
                    </div>

                    {/* 移动端次入口快捷链接 */}
                    <div className="flex items-center gap-3 md:hidden">
                        <button
                            type="button"
                            className="cursor-pointer border-0 bg-transparent p-0 text-xs text-zinc-500 hover:text-zinc-950 dark:text-zinc-400 dark:hover:text-zinc-100"
                            onClick={() => setSecurityDrawerOpen(true)}
                        >
                            安全说明
                        </button>
                        <button
                            type="button"
                            className="cursor-pointer border-0 bg-transparent p-0 text-xs text-zinc-500 hover:text-zinc-950 dark:text-zinc-400 dark:hover:text-zinc-100"
                            onClick={() => void handleDownloadSkill()}
                        >
                            Skill 包
                        </button>
                    </div>
                </div>

                <nav
                    className="flex flex-row gap-1 overflow-x-auto md:flex-col md:gap-0.5 md:overflow-visible"
                    aria-label="本地连接导航"
                >
                    {navItems.map((item) => {
                        const Icon = item.icon;
                        const active = activeView === item.key;
                        return (
                            <button
                                key={item.key}
                                type="button"
                                aria-current={active ? "page" : undefined}
                                onClick={() => setActiveView(item.key)}
                                className={cn(
                                    "flex h-[34px] shrink-0 cursor-pointer items-center justify-between gap-2.5 rounded-lg border-0 px-2.5 text-left text-[13px] font-medium transition-colors",
                                    active
                                        ? "bg-zinc-950/[0.06] text-zinc-950 dark:bg-white/[0.08] dark:text-zinc-100"
                                        : "bg-transparent text-zinc-500 hover:bg-zinc-950/[0.04] hover:text-zinc-950 dark:text-zinc-400 dark:hover:bg-white/[0.05] dark:hover:text-zinc-100",
                                )}
                            >
                                <span className="flex items-center gap-2">
                                    <Icon className="size-[15px] shrink-0" strokeWidth={1.7} aria-hidden="true" />
                                    <span>{item.label}</span>
                                </span>
                                <span className="font-mono text-[11.5px] tabular-nums text-zinc-400 dark:text-zinc-500">
                                    {item.count}
                                </span>
                            </button>
                        );
                    })}
                </nav>

                {/* 左侧栏底部轻量次入口（桌面端） */}
                <div className="mt-auto hidden flex-col gap-1.5 border-t border-zinc-950/[0.08] px-2.5 pt-3 md:flex dark:border-white/[0.08]">
                    <button
                        type="button"
                        onClick={() => setSecurityDrawerOpen(true)}
                        className="cursor-pointer border-0 bg-transparent py-1 text-left text-xs text-zinc-500 transition-colors hover:text-zinc-950 dark:text-zinc-400 dark:hover:text-zinc-100"
                    >
                        安全边界与说明
                    </button>
                    <button
                        type="button"
                        onClick={() => void handleDownloadSkill()}
                        className="cursor-pointer border-0 bg-transparent py-1 text-left text-xs text-zinc-500 transition-colors hover:text-zinc-950 dark:text-zinc-400 dark:hover:text-zinc-100"
                    >
                        下载 Skill 包 (.zip)
                    </button>
                </div>
            </aside>

            {/* 右侧单焦点工作区 */}
            <main className="min-w-0 flex-1 overflow-y-auto px-5 py-7 md:px-12 md:py-9">
                <div className="mx-auto max-w-[740px]">
                    {/* ==================== 视图 1：我的电脑 ==================== */}
                    {activeView === "devices" ? (
                        <section aria-label="我的电脑">
                            <header className="mb-7 flex flex-wrap items-start justify-between gap-4">
                                <div>
                                    <h1 className="m-0 text-xl font-semibold tracking-tight text-zinc-950 dark:text-zinc-100">
                                        我的电脑
                                    </h1>
                                    <p className="mt-1 mb-0 text-[13px] text-zinc-500 dark:text-zinc-400">
                                        把电脑上的 ComfyUI、剪映草稿箱与本地素材接到在线画布。
                                    </p>
                                </div>
                                <div className="flex items-center gap-2">
                                    <button
                                        type="button"
                                        aria-label="刷新设备列表"
                                        title="刷新"
                                        onClick={refreshAll}
                                        className="inline-flex size-[34px] cursor-pointer items-center justify-center rounded-lg border border-zinc-950/[0.08] bg-white text-zinc-500 transition hover:bg-zinc-100 hover:text-zinc-950 dark:border-white/[0.08] dark:bg-[#141418] dark:text-zinc-400 dark:hover:bg-white/[0.08] dark:hover:text-zinc-100"
                                    >
                                        <RefreshCw className="size-3.5" strokeWidth={1.6} />
                                    </button>
                                    <button
                                        type="button"
                                        onClick={() => setConnectDrawerOpen(true)}
                                        className="inline-flex h-[34px] cursor-pointer items-center rounded-lg border-0 bg-zinc-950 px-3.5 text-[12.5px] font-medium text-white transition hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-950 dark:hover:bg-zinc-200"
                                    >
                                        连接新电脑
                                    </button>
                                </div>
                            </header>

                            {pendingAttentionCount > 0 ? (
                                <div
                                    className="mb-5 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/25 bg-amber-500/[0.08] px-3.5 py-2.5 text-xs text-amber-800 dark:text-amber-300"
                                    role="status"
                                >
                                    <span className="inline-flex items-center gap-2">
                                        <AlertCircle className="size-3.5 shrink-0" strokeWidth={1.6} />
                                        <span>
                                            当前有 <strong className="font-mono">{pendingAttentionCount}</strong> 条本地任务需本机确认或人工核对
                                        </span>
                                    </span>
                                    <button
                                        type="button"
                                        onClick={() => setActiveView("jobs")}
                                        className="cursor-pointer border-0 bg-transparent p-0 text-xs font-medium text-amber-900 underline underline-offset-2 dark:text-amber-200"
                                    >
                                        前往处理
                                    </button>
                                </div>
                            ) : null}

                            {devices.length > 0 ? (
                                <BridgeDevicesGrid
                                    devices={devices}
                                    onRefresh={refreshAll}
                                    onInspectDevice={setInspectDevice}
                                />
                            ) : !devicesQuery.isLoading ? (
                                <div className="mt-4 rounded-2xl border border-dashed border-zinc-950/15 bg-[#f8f8f9] px-8 py-12 text-center dark:border-white/15 dark:bg-[#141418]">
                                    <div className="mx-auto flex size-9 items-center justify-center rounded-lg border border-zinc-950/[0.08] bg-white text-zinc-700 dark:border-white/[0.08] dark:bg-[#1c1c22] dark:text-zinc-200">
                                        <Monitor className="size-4" strokeWidth={1.6} aria-hidden="true" />
                                    </div>
                                    <h2 className="mt-3 mb-1.5 text-[15.5px] font-semibold text-zinc-950 dark:text-zinc-100">
                                        还没有连接电脑
                                    </h2>
                                    <p className="mx-auto mb-5 max-w-[400px] text-[13px] leading-6 text-zinc-500 dark:text-zinc-400">
                                        下载桌面客户端并在浏览器点一下「允许授权」，即可让画布直接调用本机 ComfyUI、剪映草稿箱与本地 AI 工具。
                                    </p>
                                    <div className="flex items-center justify-center gap-2">
                                        <button
                                            type="button"
                                            onClick={() => setConnectDrawerOpen(true)}
                                            className="inline-flex h-[34px] cursor-pointer items-center rounded-lg border-0 bg-zinc-950 px-4 text-[12.5px] font-medium text-white transition hover:bg-zinc-800 dark:bg-zinc-100 dark:text-zinc-950 dark:hover:bg-zinc-200"
                                        >
                                            连接这台电脑
                                        </button>
                                        <button
                                            type="button"
                                            aria-label="重新检测设备"
                                            title="刷新"
                                            onClick={refreshAll}
                                            className="inline-flex size-[34px] cursor-pointer items-center justify-center rounded-lg border border-zinc-950/[0.1] bg-white text-zinc-600 transition hover:bg-zinc-100 hover:text-zinc-950 dark:border-white/[0.1] dark:bg-[#1c1c22] dark:text-zinc-300 dark:hover:bg-white/[0.1]"
                                        >
                                            <RefreshCw className="size-3.5" strokeWidth={1.6} />
                                        </button>
                                    </div>
                                </div>
                            ) : null}
                        </section>
                    ) : null}

                    {/* ==================== 视图 2：AI 工具接入 ==================== */}
                    {activeView === "ai" ? (
                        <section aria-label="AI 工具接入">
                            <header className="mb-7">
                                <h1 className="m-0 text-xl font-semibold tracking-tight text-zinc-950 dark:text-zinc-100">
                                    AI 工具接入
                                </h1>
                                <p className="mt-1 mb-0 text-[13px] text-zinc-500 dark:text-zinc-400">
                                    免令牌复用本机已绑定账号，让常用 AI 工具直接读写你的在线画布、素材库与模型。
                                </p>
                            </header>

                            <div className="divide-y divide-zinc-950/[0.08] border-t border-zinc-950/[0.08] dark:divide-white/[0.08] dark:border-white/[0.08]">
                                {AGENT_INTEGRATION_GUIDES.map((guide) => (
                                    <div
                                        key={guide.id}
                                        className="flex items-center justify-between gap-4 px-1 py-4"
                                    >
                                        <div className="flex min-w-0 items-center gap-3.5">
                                            <div
                                                className="flex size-9 shrink-0 items-center justify-center rounded-[9px] border border-zinc-950/[0.08] bg-[#f8f8f9] text-[12.5px] font-semibold text-zinc-800 dark:border-white/[0.08] dark:bg-[#141418] dark:text-zinc-200"
                                                aria-hidden="true"
                                            >
                                                {guide.shortBadge}
                                            </div>
                                            <div className="min-w-0">
                                                <div className="text-[13.5px] font-semibold text-zinc-950 dark:text-zinc-100">
                                                    {guide.name}
                                                </div>
                                                <div className="mt-0.5 text-[12.5px] text-zinc-500 dark:text-zinc-400">
                                                    {guide.tagline}
                                                </div>
                                            </div>
                                        </div>
                                        <button
                                            type="button"
                                            onClick={() => setActiveAgentGuide(guide)}
                                            aria-label={`配置 ${guide.name}`}
                                            className="inline-flex h-[30px] shrink-0 cursor-pointer items-center rounded-lg border border-zinc-950/[0.1] bg-white px-3 text-xs font-medium text-zinc-800 transition hover:border-zinc-950/20 hover:bg-zinc-100 dark:border-white/[0.12] dark:bg-[#141418] dark:text-zinc-200 dark:hover:bg-white/[0.08]"
                                        >
                                            配置
                                        </button>
                                    </div>
                                ))}
                            </div>
                        </section>
                    ) : null}

                    {/* ==================== 视图 3：运行记录 ==================== */}
                    {activeView === "jobs" ? (
                        <section aria-label="运行记录">
                            <header className="mb-7 flex flex-wrap items-start justify-between gap-4">
                                <div>
                                    <h1 className="m-0 text-xl font-semibold tracking-tight text-zinc-950 dark:text-zinc-100">
                                        运行记录
                                    </h1>
                                    <p className="mt-1 mb-0 text-[13px] text-zinc-500 dark:text-zinc-400">
                                        查看画布派发到本机电脑的渲染、导出与检测任务。
                                    </p>
                                </div>
                                <button
                                    type="button"
                                    onClick={refreshAll}
                                    className="inline-flex h-[30px] cursor-pointer items-center gap-1.5 rounded-lg border border-zinc-950/[0.1] bg-white px-3 text-xs font-medium text-zinc-700 transition hover:bg-zinc-100 hover:text-zinc-950 dark:border-white/[0.12] dark:bg-[#141418] dark:text-zinc-300 dark:hover:bg-white/[0.08] dark:hover:text-zinc-100"
                                >
                                    <RefreshCw className="size-3" strokeWidth={1.6} />
                                    <span>刷新</span>
                                </button>
                            </header>

                            {jobs.length > 0 ? (
                                <BridgeJobsTable
                                    jobs={jobs}
                                    onRefresh={refreshAll}
                                    onInspectJob={setInspectJob}
                                />
                            ) : !jobsQuery.isLoading ? (
                                <div className="mt-4 rounded-2xl border border-dashed border-zinc-950/15 bg-[#f8f8f9] px-8 py-12 text-center dark:border-white/15 dark:bg-[#141418]">
                                    <h2 className="m-0 mb-1.5 text-[15.5px] font-semibold text-zinc-950 dark:text-zinc-100">
                                        暂无运行记录
                                    </h2>
                                    <p className="mx-auto m-0 max-w-[380px] text-[13px] leading-6 text-zinc-500 dark:text-zinc-400">
                                        当你在画布中触发本机 ComfyUI 出图、导出剪映草稿或执行媒体质检时，进度会实时显示在这里。
                                    </p>
                                </div>
                            ) : null}
                        </section>
                    ) : null}
                </div>
            </main>

            {/* 右侧滑抽屉组 */}
            <BridgeConnectDrawer
                open={connectDrawerOpen}
                onClose={() => setConnectDrawerOpen(false)}
                origin={origin}
                release={releaseQuery.data}
                onOpenSkillPreview={() => setSkillPreviewOpen(true)}
            />
            <BridgeAgentConfigDrawer
                guide={activeAgentGuide}
                onClose={() => setActiveAgentGuide(null)}
                origin={origin}
            />
            <BridgeSecurityDrawer
                open={securityDrawerOpen}
                onClose={() => setSecurityDrawerOpen(false)}
            />

            {/* SKILL.md 在线预览弹窗 */}
            <Modal
                open={skillPreviewOpen}
                onCancel={() => setSkillPreviewOpen(false)}
                width={720}
                centered
                destroyOnHidden
                title="在线预览 SKILL.md"
                footer={
                    <div className="flex justify-end gap-2">
                        <Button icon={<Copy className="size-3.5" />} onClick={handleCopySkill}>
                            复制全文
                        </Button>
                        <Button
                            type="primary"
                            icon={<Download className="size-3.5" />}
                            onClick={() => void handleDownloadSkill()}
                        >
                            下载 Skill 包 (.zip)
                        </Button>
                    </div>
                }
            >
                <pre className="max-h-[460px] overflow-auto rounded-xl border border-zinc-200 bg-zinc-50 p-3.5 font-mono text-xs leading-relaxed text-zinc-800 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200">
                    {skillBundleQuery.isLoading ? (
                        <span className="inline-flex items-center gap-2 text-zinc-500">
                            <Spin size="small" />
                            <span>正在加载服务端权威 SKILL.md…</span>
                        </span>
                    ) : skillBundleQuery.isError ? (
                        "加载服务端 SKILL.md 失败，请稍后重试。"
                    ) : (
                        skillMarkdown
                    )}
                </pre>
            </Modal>

            <BridgeDeviceDetailModal device={inspectDevice} onClose={() => setInspectDevice(null)} />
            <BridgeJobDetailModal job={inspectJob} onClose={() => setInspectJob(null)} />
        </div>
    );
}
