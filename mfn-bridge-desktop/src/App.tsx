import { useMemo, useState } from "react";
import { Activity, AlertTriangle, Bot, CheckCircle2, ExternalLink, LayoutDashboard, RefreshCw, User } from "lucide-react";

import { ElevationBanner } from "./components/ElevationBanner";
import { BrandMark } from "./components/Primitives";
import { useBridgeConsole } from "./hooks/useBridgeConsole";
import { accountDisplay, connMeta, formatClockTime } from "./lib/labels";
import type { Tab, TaskFilter, TaskSubView } from "./lib/types";
import { AgentAndMcpTab } from "./views/AgentAndMcpTab";
import { OverviewTab } from "./views/OverviewTab";
import { TasksAndLogsTab } from "./views/TasksAndLogsTab";

const HEADER_MAP: Record<Tab, { title: string; desc: string }> = {
    overview: {
        title: "本机连接与能力",
        desc: "查看账号绑定与算力余额，自动探测 ComfyUI、剪映草稿箱、FFmpeg 与本地参考文件夹，探测即就绪、随时一键暂停。",
    },
    mcp: {
        title: "AI 工具一键接入",
        desc: "一键安装 mfn 短命令到 PATH，为本机 6 大 AI 客户端自动武装 Skill Pack 与 mfncanvas MCP。",
    },
    tasks: {
        title: "运行动态与日志",
        desc: "实时追踪正在执行、等待安全确认与历史任务的每一步输出、进度与云端回执。",
    },
};

export default function App() {
    const [tab, setTab] = useState<Tab>("overview");
    const [taskSubView, setTaskSubView] = useState<TaskSubView>("jobs");
    const [taskFilter, setTaskFilter] = useState<TaskFilter>("all");

    const c = useBridgeConsole();
    const connState = c.status.connection?.state || "unpaired";
    const meta = connMeta(connState);
    const acct = useMemo(() => accountDisplay(c.status.binding), [c.status.binding]);

    const jumpToTasks = (filter: TaskFilter, sub: TaskSubView = "jobs") => {
        setTaskFilter(filter);
        setTaskSubView(sub);
        setTab("tasks");
    };

    const busyRefresh = c.doctorLoading || c.cloudLoading;

    return (
        <div className="app-shell">
            <aside className="sidebar">
                <div className="sidebar-brand">
                    <BrandMark />
                    <div className="brand-copy">
                        <span className="brand-title">没烦恼 Bridge</span>
                        <span className="brand-sub">v2.1.0</span>
                    </div>
                </div>

                <div className="sidebar-section">
                    <div className="sidebar-group-label">工作台</div>
                    <nav className="sidebar-nav" aria-label="主导航">
                        <button type="button" className={`nav-item ${tab === "overview" ? "active" : ""}`} onClick={() => setTab("overview")}>
                            <LayoutDashboard size={15} />
                            <span>连接与能力</span>
                        </button>
                        <button
                            type="button"
                            className={`nav-item ${tab === "mcp" ? "active" : ""}`}
                            onClick={() => {
                                setTab("mcp");
                                void c.loadAgentSetup();
                            }}
                        >
                            <Bot size={15} />
                            <span>AI 工具接入</span>
                            {c.enabledMcpCount > 0 ? <span className="nav-count">{c.enabledMcpCount}</span> : null}
                        </button>
                        <button type="button" className={`nav-item ${tab === "tasks" ? "active" : ""}`} onClick={() => setTab("tasks")}>
                            <Activity size={15} />
                            <span>运行动态</span>
                            {c.elevations.length > 0 ? (
                                <span className="nav-badge warn">{c.elevations.length}</span>
                            ) : c.counts.running > 0 ? (
                                <span className="nav-badge info">{c.counts.running}</span>
                            ) : null}
                        </button>
                    </nav>
                </div>

                <div className="sidebar-spacer" />

                <div className="sidebar-account">
                    <div className="acct-mini-row">
                        <div className="acct-avatar-sm">
                            {acct.initial ? acct.initial : <User size={14} />}
                            <span className={`status-dot-pin ${meta.tone}`} />
                        </div>
                        <div className="acct-mini-text">
                            <span className="acct-mini-name" title={acct.title}>{acct.title}</span>
                            <span className="acct-mini-sub" title={acct.subtitle}>{acct.subtitle}</span>
                        </div>
                    </div>
                    <div className="sidebar-meta">
                        <span>
                            {connState === "connected" && c.status.connection?.lastHeartbeatAt
                                ? `心跳 ${formatClockTime(c.status.connection.lastHeartbeatAt).slice(0, 5)}`
                                : meta.label}
                        </span>
                        <div className="row" style={{ gap: 4, flexWrap: "nowrap" }}>
                            <button type="button" className="btn ghost icon-only" aria-label="刷新状态" onClick={() => void c.refresh()}>
                                <RefreshCw size={12} />
                            </button>
                        </div>
                    </div>
                </div>
            </aside>

            <div className="stage">
                <header className="stage-header">
                    <div>
                        <h1 className="stage-title">{HEADER_MAP[tab].title}</h1>
                        <p className="stage-desc">{HEADER_MAP[tab].desc}</p>
                    </div>
                    <div className="row" style={{ flexWrap: "nowrap" }}>
                        {tab === "overview" ? (
                            <>
                                {c.status.binding?.serverOrigin ? (
                                    <button type="button" className="btn" onClick={() => void c.openCloudUrl(c.status.binding!.serverOrigin)}>
                                        <ExternalLink size={13} />
                                        <span>打开网页工作台</span>
                                    </button>
                                ) : null}
                                <button
                                    type="button"
                                    className="btn"
                                    disabled={busyRefresh}
                                    onClick={() => {
                                        void c.runDoctorSilently(true);
                                        void c.loadCloudOverview(true, false);
                                    }}
                                >
                                    <RefreshCw size={13} className={busyRefresh ? "spin" : ""} />
                                    <span>{busyRefresh ? "探测中…" : "重新探测"}</span>
                                </button>
                            </>
                        ) : null}
                        {tab === "tasks" ? (
                            <button type="button" className="btn" onClick={() => void c.refresh()}>
                                <RefreshCw size={13} />
                                <span>刷新</span>
                            </button>
                        ) : null}
                    </div>
                </header>

                <main className={`stage-scroll ${tab === "tasks" ? "is-fixed" : ""}`}>
                    {c.sidecarError ? (
                        <div className="soft-banner danger" role="alert" style={{ marginBottom: 12 }}>
                            <AlertTriangle size={14} />
                            <span>后台核心异常：{c.sidecarError}</span>
                        </div>
                    ) : null}
                    <ElevationBanner elevations={c.elevations} onResolve={c.resolveElevation} />

                    {tab === "overview" ? (
                        <OverviewTab
                            status={c.status}
                            showPairForm={c.showPairForm}
                            onTogglePairForm={() => c.setShowPairForm((v) => !v)}
                            serverOrigin={c.serverOrigin}
                            onChangeServerOrigin={c.setServerOrigin}
                            pairHint={c.pairHint}
                            onPair={c.handlePair}
                            onUnpair={c.handleUnpair}
                            counts={c.counts}
                            cloudOverview={c.cloudOverview}
                            cloudLoading={c.cloudLoading}
                            onRefreshCloud={c.loadCloudOverview}
                            onOpenUrl={c.openCloudUrl}
                            onCopy={c.copyText}
                            attempts={c.attempts}
                            onSelectAttempt={c.setSelectedAttemptId}
                            onJumpToTasks={jumpToTasks}
                            onNavigateTab={setTab}
                            adapters={c.adapters}
                            adapterDetect={c.adapterDetect}
                            onChangeAdapters={c.setAdapters}
                            onSaveAdapters={c.saveAdapters}
                            onPickDirectory={c.pickDirectory}
                            doctor={c.doctor}
                            autostart={c.autostart}
                            onToggleAutostart={c.toggleAutostart}
                        />
                    ) : null}

                    {tab === "mcp" ? (
                        <AgentAndMcpTab
                            agentSetup={c.agentSetup}
                            agentBusy={c.agentBusy}
                            cloudTestResult={c.cloudTestResult}
                            mcpConfig={c.mcpConfig}
                            onLoadAgentSetup={c.loadAgentSetup}
                            onInstallCli={c.installCli}
                            onInstallSkill={c.installSkill}
                            onInstallAgentMcp={c.installAgentMcp}
                            onTestCloudApi={c.testCloudApi}
                            onSaveMcpConfig={c.saveMcpConfig}
                            onCopy={c.copyText}
                            onToast={c.showToast}
                        />
                    ) : null}

                    {tab === "tasks" ? (
                        <TasksAndLogsTab
                            attempts={c.attempts}
                            logs={c.logs}
                            elevations={c.elevations}
                            counts={c.counts}
                            taskSubView={taskSubView}
                            onChangeSubView={setTaskSubView}
                            taskFilter={taskFilter}
                            onChangeFilter={setTaskFilter}
                            selectedAttemptId={c.selectedAttemptId}
                            onSelectAttempt={c.setSelectedAttemptId}
                            onCopy={c.copyText}
                            onCancelAttempt={c.cancelAttempt}
                            onResolveElevation={c.resolveElevation}
                        />
                    ) : null}
                </main>
            </div>

            {c.toast ? (
                <div className="toast" role="status" aria-live="polite">
                    <CheckCircle2 size={14} />
                    <span>{c.toast}</span>
                </div>
            ) : null}
        </div>
    );
}
