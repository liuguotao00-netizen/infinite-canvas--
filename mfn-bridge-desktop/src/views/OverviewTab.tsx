import {
    Activity, AlertTriangle, ArrowRight, CheckCircle2, Clapperboard, Clock, Coins, Copy, Cpu,
    ExternalLink, Film, FolderOpen, FolderPlus, HardDrive, KeyRound, Layers, Loader2, Monitor,
    Play, RefreshCw, Sparkles, Stethoscope, Trash2, Unlink, User,
} from "lucide-react";

import { CommandIcon, EmptyBox, Switch } from "../components/Primitives";
import {
    accountDisplay, commandMeta, connMeta, formatFriendlyTime, formatShortFingerprint,
    formatShortId, formatToolName, formatToolVersion, keystoreDisplayLabel, osDisplayLabel,
    phaseMeta, RUNNING_PHASES,
} from "../lib/labels";
import type {
    AdapterConfig, AdapterDetect, AttemptRow, CloudOverview, DoctorReport, StatusPayload,
    Tab, TaskCounts, TaskFilter, TaskSubView,
} from "../lib/types";

export type OverviewTabProps = {
    status: StatusPayload;
    showPairForm: boolean;
    onTogglePairForm: () => void;
    serverOrigin: string;
    onChangeServerOrigin: (value: string) => void;
    pairHint: { url: string; fingerprint?: string } | null;
    onPair: () => Promise<void>;
    onUnpair: () => Promise<void>;
    counts: TaskCounts;
    cloudOverview: CloudOverview | null;
    cloudLoading: boolean;
    onRefreshCloud: (force?: boolean, withToast?: boolean) => Promise<void>;
    onOpenUrl: (url: string) => Promise<void>;
    onCopy: (text: string, okMsg: string) => void;
    attempts: AttemptRow[];
    onSelectAttempt: (attemptId: string) => void;
    onJumpToTasks: (filter: TaskFilter, sub?: TaskSubView) => void;
    onNavigateTab: (tab: Tab) => void;
    adapters: AdapterConfig;
    adapterDetect: AdapterDetect | null;
    onChangeAdapters: (next: AdapterConfig) => void;
    onSaveAdapters: (next: AdapterConfig, msg: string) => Promise<void>;
    onPickDirectory: (title: string) => Promise<string | null>;
    doctor: DoctorReport | null;
    autostart: boolean;
    onToggleAutostart: (next: boolean) => Promise<void>;
};

export function OverviewTab({
    status, showPairForm, onTogglePairForm, serverOrigin, onChangeServerOrigin, pairHint,
    onPair, onUnpair, counts, cloudOverview, cloudLoading, onRefreshCloud, onOpenUrl, onCopy,
    attempts, onSelectAttempt, onJumpToTasks, onNavigateTab, adapters, adapterDetect,
    onChangeAdapters, onSaveAdapters, onPickDirectory, doctor, autostart, onToggleAutostart,
}: OverviewTabProps) {
    const connState = status.connection?.state || "unpaired";
    const meta = connMeta(connState);
    const acct = accountDisplay(status.binding);

    const creditBalance =
        cloudOverview?.wallet?.balanceCredits ??
        cloudOverview?.wallet?.credits ??
        cloudOverview?.wallet?.balance;

    const creditDisplay =
        cloudOverview?.wallet?.creditsEnabled === false
            ? "不限"
            : typeof creditBalance === "number"
              ? creditBalance.toFixed(1)
              : cloudOverview?.connected
                ? "0.0"
                : "—";

    const comfyReady = Boolean(adapterDetect?.comfyuiOnline) && !adapters.comfyui.paused;
    const jianyingReady = Boolean(adapterDetect?.jianyingDraftsDir || adapters.jianying.draftsDir) && !adapters.jianying.paused;
    const ffmpegReady = Boolean(adapterDetect?.ffmpegAvailable || doctor?.detectedTools?.ffmpeg);
    const ragFolders = adapters.rag.folders ?? [];
    const ragReady = ragFolders.length > 0 && !adapters.rag.paused;

    const handlePickJianyingDir = async () => {
        const dir = await onPickDirectory("选择剪映草稿目录（com.lveditor.draft）");
        if (!dir) return;
        const next: AdapterConfig = {
            ...adapters,
            jianying: { ...adapters.jianying, draftsDir: dir, paused: false },
        };
        await onSaveAdapters(next, "已更新剪映草稿目录");
    };

    const handleAddRagFolder = async () => {
        const dir = await onPickDirectory("添加本地参考文件夹（仅留本机，绝不上传路径）");
        if (!dir) return;
        if (ragFolders.includes(dir)) return;
        const next: AdapterConfig = {
            ...adapters,
            rag: { ...adapters.rag, folders: [...ragFolders, dir], paused: false },
        };
        await onSaveAdapters(next, "已添加本地参考文件夹");
    };

    const handleRemoveRagFolder = async (folder: string) => {
        const next: AdapterConfig = {
            ...adapters,
            rag: { ...adapters.rag, folders: ragFolders.filter((f) => f !== folder) },
        };
        await onSaveAdapters(next, "已移除本地参考文件夹");
    };

    return (
        <>
            {/* 1. 账号配对绑定 Hero 卡 */}
            <section className="hero-card">
                <div className="hero-top">
                    <div className="hero-id">
                        <div className="hero-avatar">
                            {acct.initial ? acct.initial : <User size={20} strokeWidth={1.75} />}
                            <span className={`hero-pin ${meta.tone}`} />
                        </div>
                        <div className="min-w-0">
                            <div className="hero-name-row">
                                <span className="hero-name">{acct.title}</span>
                                <span className={`status-inline ${meta.tone}`}>
                                    <span className={`status-dot-inline ${meta.tone}`} />
                                    {meta.label}
                                </span>
                                {status.binding?.deviceName ? <span className="tag">{status.binding.deviceName}</span> : null}
                            </div>
                            <div className="hero-meta-row">
                                {status.binding ? (
                                    <>
                                        <span>{status.binding.serverOrigin}</span>
                                        {status.binding.username ? <span>@{status.binding.username}</span> : null}
                                        {status.binding.userEmail ? <span>{status.binding.userEmail}</span> : null}
                                        {status.connection?.connectedAt ? <span>已连 {formatFriendlyTime(status.connection.connectedAt)}</span> : null}
                                        <button type="button" className="row-id-btn" title={`复制设备编号：${status.binding.deviceId}`} onClick={() => onCopy(status.binding!.deviceId, "已复制设备编号")}>
                                            <span>{formatShortId(status.binding.deviceId)}</span>
                                            <Copy size={10} />
                                        </button>
                                        <button type="button" className="row-id-btn" title={`复制 Ed25519 安全指纹：${status.binding.keyThumbprint}`} onClick={() => onCopy(status.binding!.keyThumbprint, "已复制设备 Ed25519 安全指纹")}>
                                            <span>{formatShortFingerprint(status.binding.keyThumbprint)}</span>
                                        </button>
                                    </>
                                ) : (
                                    <span>输入没烦恼创作地址，完成浏览器确认即可把这台电脑安全接入你的账号。</span>
                                )}
                            </div>
                        </div>
                    </div>
                    <div className="row" style={{ flexWrap: "nowrap" }}>
                        {status.binding ? (
                            <>
                                <button type="button" className="btn sm" onClick={onTogglePairForm}>
                                    <KeyRound size={13} />
                                    <span>{showPairForm ? "收起" : "更换绑定"}</span>
                                </button>
                                <button type="button" className="btn danger sm" onClick={() => void onUnpair()}>
                                    <Unlink size={13} />
                                    <span>解绑</span>
                                </button>
                            </>
                        ) : null}
                    </div>
                </div>

                {status.connection?.lastError ? (
                    <div className="soft-banner warn">
                        <AlertTriangle size={14} />
                        <span>连接提示：{status.connection.lastError}</span>
                    </div>
                ) : null}

                {!status.binding || showPairForm || connState === "revoked" ? (
                    <div className="pair-bar">
                        <input className="input mono grow" value={serverOrigin} onChange={(e) => onChangeServerOrigin(e.target.value)} placeholder="https://your-mfncanvas-domain" />
                        <button type="button" className="btn primary" onClick={() => void onPair()}>
                            <KeyRound size={14} />
                            <span>{status.binding ? "发起新绑定" : "绑定没烦恼账号"}</span>
                        </button>
                    </div>
                ) : null}

                {pairHint && connState !== "connected" ? (
                    <div className="pair-hint-box">
                        <div className="min-w-0">
                            <span className="control-hint">
                                已打开浏览器授权页，请点击「允许授权」，授权后将自动回传并上线。
                            </span>
                            {pairHint.fingerprint ? (
                                <span className="tag" style={{ marginLeft: 8 }} title={pairHint.fingerprint}>
                                    {formatShortFingerprint(pairHint.fingerprint)}
                                </span>
                            ) : null}
                        </div>
                        <div className="row" style={{ gap: 6, flexWrap: "nowrap" }}>
                            {pairHint.url ? (
                                <button type="button" className="btn sm" onClick={() => void onOpenUrl(pairHint.url)}>
                                    <ExternalLink size={12} />
                                    <span>重新打开</span>
                                </button>
                            ) : null}
                            <button type="button" className="btn sm" onClick={() => onCopy(pairHint.url, "已复制浏览器授权链接")}>
                                <Copy size={12} />
                                <span>复制链接</span>
                            </button>
                        </div>
                    </div>
                ) : null}
            </section>

            {/* 2. 4 卡 KPI */}
            <section className="kpi-grid">
                <button type="button" className="kpi-card" onClick={() => onJumpToTasks("running")}>
                    <div className="kpi-head">
                        <span className="kpi-label">正在执行</span>
                        {counts.running > 0 ? <Loader2 size={13} className="spin kpi-ico-muted" /> : <Play size={13} className="kpi-ico-muted" />}
                    </div>
                    <div className="kpi-val">{counts.running}</div>
                </button>
                <button type="button" className={`kpi-card ${counts.pending > 0 ? "is-warn" : ""}`} onClick={() => onJumpToTasks("pending")}>
                    <div className="kpi-head">
                        <span className="kpi-label">待确认 / 队列</span>
                        <Clock size={13} className="kpi-ico-muted" />
                    </div>
                    <div className="kpi-val">{counts.pending}</div>
                </button>
                <button type="button" className="kpi-card" onClick={() => onJumpToTasks("succeeded")}>
                    <div className="kpi-head">
                        <span className="kpi-label">近期已完成</span>
                        <CheckCircle2 size={13} className="kpi-ico-muted" />
                    </div>
                    <div className="kpi-val">{counts.succeeded}</div>
                </button>
                <button type="button" className="kpi-card" onClick={() => void onRefreshCloud(true, true)}>
                    <div className="kpi-head">
                        <span className="kpi-label">账号算力余额</span>
                        <Coins size={13} className="kpi-ico-muted" />
                    </div>
                    <div className="kpi-val">{creditDisplay}</div>
                </button>
            </section>

            {/* 3. 自动探测能力就绪开关卡（ComfyUI 8188 / 剪映 / FFmpeg / 本地参考文件夹） */}
            <section className="card">
                <div className="card-head">
                    <div>
                        <h2 className="card-title"><Sparkles size={15} /><span>本机自动探测能力（探测即就绪）</span></h2>
                        <p className="card-sub">无需繁琐配置：检测到本机服务或目录即可直接响应云端任务；关闭右侧开关可随时临时暂停对应能力。</p>
                    </div>
                    <Switch checked={autostart} onChange={(v) => void onToggleAutostart(v)} label="开机自启" />
                </div>

                <div className="list">
                    {/* ComfyUI 8188 */}
                    <div className="list-row" style={{ flexDirection: "column", alignItems: "stretch", gap: 10 }}>
                        <div className="row" style={{ justifyContent: "space-between", flexWrap: "nowrap" }}>
                            <div className="list-row-main">
                                <span className="row-icon sm"><Sparkles size={14} /></span>
                                <div className="row-text">
                                    <div className="row-title">
                                        <span>ComfyUI 本地算力</span>
                                        <span className={`tag ${adapters.comfyui.paused ? "warn" : comfyReady ? "ok" : ""}`}>
                                            {adapters.comfyui.paused ? "已暂停" : comfyReady ? "已就绪 (在线)" : "未检测到运行"}
                                        </span>
                                    </div>
                                    <span className="row-path">默认探测 127.0.0.1:8188，内置单任务串行防爆显存</span>
                                </div>
                            </div>
                            <Switch
                                checked={!adapters.comfyui.paused}
                                ariaLabel="启用或暂停 ComfyUI 本地算力"
                                onChange={(active) =>
                                    void onSaveAdapters(
                                        { ...adapters, comfyui: { ...adapters.comfyui, paused: !active } },
                                        active ? "已恢复 ComfyUI 本地算力" : "已暂停 ComfyUI 本地算力",
                                    )
                                }
                            />
                        </div>
                        <div className="row" style={{ gap: 8 }}>
                            <input
                                className="input mono grow"
                                value={adapters.comfyui.endpoint || ""}
                                onChange={(e) => onChangeAdapters({ ...adapters, comfyui: { ...adapters.comfyui, endpoint: e.target.value } })}
                                placeholder="http://127.0.0.1:8188"
                            />
                            <button
                                type="button"
                                className="btn sm"
                                onClick={() =>
                                    void onSaveAdapters(
                                        {
                                            ...adapters,
                                            comfyui: {
                                                ...adapters.comfyui,
                                                endpoint: (adapters.comfyui.endpoint || "").trim() || "http://127.0.0.1:8188",
                                            },
                                        },
                                        "已保存 ComfyUI 本机地址并重新探测",
                                    )
                                }
                            >
                                保存地址
                            </button>
                        </div>
                    </div>

                    {/* 剪映草稿箱 */}
                    <div className="list-row">
                        <div className="list-row-main">
                            <span className="row-icon sm"><Clapperboard size={14} /></span>
                            <div className="row-text">
                                <div className="row-title">
                                    <span>剪映草稿箱</span>
                                    <span className={`tag ${adapters.jianying.paused ? "warn" : jianyingReady ? "ok" : ""}`}>
                                        {adapters.jianying.paused
                                            ? "已暂停"
                                            : jianyingReady
                                              ? `已就绪 (${adapterDetect?.jianyingDraftsCount ?? 0} 个草稿)`
                                              : "未检测到草稿目录"}
                                    </span>
                                </div>
                                <span className="row-path">
                                    {adapters.jianying.draftsDir || adapterDetect?.jianyingDraftsDir || "自动探测系统剪映 / CapCut 草稿箱目录"}
                                </span>
                            </div>
                        </div>
                        <div className="row" style={{ gap: 8, flexWrap: "nowrap" }}>
                            <button type="button" className="btn sm" onClick={() => void handlePickJianyingDir()}>
                                <FolderOpen size={12} />
                                <span>指定目录</span>
                            </button>
                            <Switch
                                checked={!adapters.jianying.paused}
                                ariaLabel="启用或暂停剪映草稿箱"
                                onChange={(active) =>
                                    void onSaveAdapters(
                                        { ...adapters, jianying: { ...adapters.jianying, paused: !active } },
                                        active ? "已恢复剪映草稿箱能力" : "已暂停剪映草稿箱能力",
                                    )
                                }
                            />
                        </div>
                    </div>

                    {/* FFmpeg 媒体质检 */}
                    <div className="list-row">
                        <div className="list-row-main">
                            <span className="row-icon sm"><Film size={14} /></span>
                            <div className="row-text">
                                <div className="row-title">
                                    <span>FFmpeg 媒体分析</span>
                                    <span className={`tag ${ffmpegReady ? "ok" : ""}`}>
                                        {ffmpegReady ? "已就绪" : "未检测到"}
                                    </span>
                                </div>
                                <span className="row-path">
                                    {doctor?.detectedTools?.ffmpeg
                                        ? `已自动识别 ${formatToolVersion(doctor.detectedTools.ffmpeg)}，支持分辨率/帧率/音轨本地质检`
                                        : "安装 ffmpeg 到 PATH 后自动就绪，无需配置"}
                                </span>
                            </div>
                        </div>
                    </div>

                    {/* 本地参考文件夹 (RAG) */}
                    <div className="list-row" style={{ flexDirection: "column", alignItems: "stretch", gap: 10 }}>
                        <div className="row" style={{ justifyContent: "space-between", flexWrap: "nowrap" }}>
                            <div className="list-row-main">
                                <span className="row-icon sm"><FolderOpen size={14} /></span>
                                <div className="row-text">
                                    <div className="row-title">
                                        <span>本地参考文件夹</span>
                                        <span className={`tag ${adapters.rag.paused ? "warn" : ragReady ? "ok" : ""}`}>
                                            {adapters.rag.paused ? "已暂停" : ragReady ? `已就绪 (${ragFolders.length} 个目录)` : "未添加目录"}
                                        </span>
                                    </div>
                                    <span className="row-path">零依赖检索本机 .md / .txt / .json / .srt 设定与剧本，目录路径仅留本机</span>
                                </div>
                            </div>
                            <div className="row" style={{ gap: 8, flexWrap: "nowrap" }}>
                                <button type="button" className="btn sm" onClick={() => void handleAddRagFolder()}>
                                    <FolderPlus size={12} />
                                    <span>添加文件夹</span>
                                </button>
                                <Switch
                                    checked={!adapters.rag.paused}
                                    ariaLabel="启用或暂停本地参考文件夹"
                                    onChange={(active) =>
                                        void onSaveAdapters(
                                            { ...adapters, rag: { ...adapters.rag, paused: !active } },
                                            active ? "已恢复本地参考文件夹检索" : "已暂停本地参考文件夹检索",
                                        )
                                    }
                                />
                            </div>
                        </div>
                        {ragFolders.length > 0 ? (
                            <div className="compact-list">
                                {ragFolders.map((folder) => (
                                    <div key={folder} className="service-row">
                                        <span className="row-icon sm"><FolderOpen size={13} /></span>
                                        <span className="row-path grow" title={folder}>{folder}</span>
                                        <button
                                            type="button"
                                            className="btn ghost icon-only"
                                            aria-label={`移除目录 ${folder}`}
                                            onClick={() => void handleRemoveRagFolder(folder)}
                                        >
                                            <Trash2 size={13} color="var(--danger)" />
                                        </button>
                                    </div>
                                ))}
                            </div>
                        ) : null}
                    </div>
                </div>
            </section>

            {/* 4. 双栏 Bento：云端最近画布 + 实时任务动态 */}
            <div className="bento-grid">
                <section className="card">
                    <div className="card-head">
                        <h2 className="card-title">
                            <Layers size={15} />
                            <span>云端最近画布</span>
                            {typeof cloudOverview?.canvasTotal === "number" ? <span className="tag">{cloudOverview.canvasTotal}</span> : null}
                        </h2>
                        <div className="row" style={{ gap: 10, flexWrap: "nowrap" }}>
                            <button type="button" className="link-btn" onClick={() => onNavigateTab("mcp")}>
                                <span>AI 接入</span>
                                <ArrowRight size={13} />
                            </button>
                            <button type="button" className="link-btn" onClick={() => void onRefreshCloud(true, true)}>
                                <RefreshCw size={12} className={cloudLoading ? "spin" : ""} />
                            </button>
                        </div>
                    </div>
                    {!status.binding || !cloudOverview?.canvases || cloudOverview.canvases.length === 0 ? (
                        <EmptyBox
                            icon={<Layers size={18} />}
                            title={status.binding ? "暂无云端画布" : "绑定后显示云端画布"}
                            description="可使用 `mfn canvas create --title 新画布` 或在没烦恼创作网页端创建。"
                        />
                    ) : (
                        <div className="compact-list">
                            {cloudOverview.canvases.slice(0, 5).map((cv) => {
                                const isDefault = cloudOverview.context?.defaultCanvasId === cv.id;
                                const origin = status.binding!.serverOrigin.replace(/\/$/, "");
                                return (
                                    <div key={cv.id} className="service-row">
                                        <span className="row-icon sm"><Layers size={14} /></span>
                                        <div className="compact-row-body">
                                            <div className="compact-row-top">
                                                <div className="row" style={{ gap: 6, minWidth: 0 }}>
                                                    <span className="compact-row-title">{cv.title || cv.id}</span>
                                                    {isDefault ? <span className="tag info">默认</span> : null}
                                                </div>
                                                <span className="tag">{cv.nodeCount ?? 0} 节点</span>
                                            </div>
                                            <div className="compact-row-sub">
                                                <span>{formatShortId(cv.id)}</span>
                                                {cv.updatedAt ? <span> · {formatFriendlyTime(cv.updatedAt)}</span> : null}
                                            </div>
                                        </div>
                                        <div className="row" style={{ gap: 4, flexWrap: "nowrap" }}>
                                            <button type="button" className="btn ghost sm" title="复制 mfn canvas use 命令" onClick={() => onCopy(`mfn canvas use ${cv.id}`, `已复制命令：mfn canvas use ${cv.id}`)}>
                                                <Copy size={11} />
                                                <span>CLI</span>
                                            </button>
                                            <button type="button" className="btn ghost icon-only" title="在浏览器中打开画布" onClick={() => void onOpenUrl(`${origin}/canvas/${cv.id}`)}>
                                                <ExternalLink size={12} />
                                            </button>
                                        </div>
                                    </div>
                                );
                            })}
                        </div>
                    )}
                </section>

                <section className="card">
                    <div className="card-head">
                        <h2 className="card-title"><Activity size={15} /><span>实时任务动态</span></h2>
                        <button type="button" className="link-btn" onClick={() => onJumpToTasks("all")}>
                            <span>查看全部</span>
                            <ArrowRight size={13} />
                        </button>
                    </div>
                    {attempts.length === 0 ? (
                        <EmptyBox icon={<Activity size={18} />} title="暂无任务动态" description="在没烦恼创作发起剪映草稿、ComfyUI 或本地检索任务后会实时显示在此处。" />
                    ) : (
                        <div className="compact-list">
                            {attempts.slice(0, 5).map((a) => {
                                const cmd = commandMeta(a.Command);
                                const phase = phaseMeta(a.ExecutionPhase);
                                const isRun = RUNNING_PHASES.has(a.ExecutionPhase);
                                return (
                                    <button key={a.AttemptID} type="button" className="compact-row" onClick={() => { onSelectAttempt(a.AttemptID); onJumpToTasks("all", "jobs"); }}>
                                        <span className="row-icon sm"><CommandIcon kind={cmd.kind} size={14} /></span>
                                        <div className="compact-row-body">
                                            <div className="compact-row-top">
                                                <span className="compact-row-title">{cmd.title}</span>
                                                <span className={`tag ${phase.tone}`}>{phase.label}</span>
                                            </div>
                                            <div className="compact-row-sub">
                                                <span>{formatFriendlyTime(a.UpdatedAt) || cmd.subtitle}</span>
                                                {isRun && a.ProgressPct ? <span> · {a.ProgressPct}%</span> : null}
                                            </div>
                                        </div>
                                    </button>
                                );
                            })}
                        </div>
                    )}
                </section>
            </div>

            {/* 5. 本机硬件概要 */}
            <section className="card">
                <div className="card-head">
                    <div>
                        <h2 className="card-title"><Stethoscope size={15} /><span>本机硬件与已安装工具</span></h2>
                        <p className="card-sub">启动时自动检测；仅上报粗粒度硬件与软件版本号，绝不上传物理路径或密钥。</p>
                    </div>
                </div>
                {doctor ? (
                    <>
                        <div className="hw-grid">
                            <div className="hw-card">
                                <span className="row-icon sm"><Monitor size={14} /></span>
                                <div className="min-w-0">
                                    <div className="info-k">系统与处理器</div>
                                    <div className="info-v">{osDisplayLabel(doctor.os, doctor.arch)}</div>
                                    <div className="control-hint">{doctor.numCpu ?? 0} 核 · {keystoreDisplayLabel(doctor.keystoreStatus)}</div>
                                </div>
                            </div>
                            <div className="hw-card">
                                <span className="row-icon sm"><Cpu size={14} /></span>
                                <div className="min-w-0">
                                    <div className="info-k">GPU 与算力</div>
                                    <div className="info-v">{doctor.gpuName || "集成显卡 / CPU"}</div>
                                    <div className="control-hint">{doctor.gpuVramMb ? `显存 ${Math.round(doctor.gpuVramMb / 1024)} GB` : "适合轻量化任务与编排"}</div>
                                </div>
                            </div>
                            <div className="hw-card">
                                <span className="row-icon sm"><HardDrive size={14} /></span>
                                <div className="min-w-0">
                                    <div className="info-k">内存与可用空间</div>
                                    <div className="info-v">
                                        {doctor.memoryMb ? `${Math.round(doctor.memoryMb / 1024)} GB 内存` : "—"}
                                        {doctor.freeDiskMb ? ` · ${Math.round(doctor.freeDiskMb / 1024)} GB 可用` : ""}
                                    </div>
                                    <div className="control-hint">{doctor.jianyingDraftsDetected ? `剪映草稿箱 ${doctor.jianyingDraftsCount ?? 0} 个草稿` : "暂未识别剪映草稿箱"}</div>
                                </div>
                            </div>
                        </div>
                        <div className="chip-grid">
                            {Object.entries(doctor.detectedTools ?? {}).map(([name, ver]) => (
                                <span key={name} className="tool-chip" title={ver}>
                                    <span className="tool-chip-name">{formatToolName(name)}</span>
                                    <span className="tool-chip-ver">{formatToolVersion(ver)}</span>
                                </span>
                            ))}
                        </div>
                    </>
                ) : (
                    <div className="soft-banner">正在自动探测本机硬件与已安装工具…</div>
                )}
            </section>
        </>
    );
}
