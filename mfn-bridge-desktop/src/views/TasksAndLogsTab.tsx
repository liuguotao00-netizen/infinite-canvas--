import { useEffect, useMemo, useRef, useState } from "react";
import { Activity, AlertTriangle, Copy, Pause, Play, Search, Square } from "lucide-react";

import { CommandIcon, EmptyBox } from "../components/Primitives";
import {
    commandMeta, FAILED_PHASES, formatClockTime, formatDuration, formatFriendlyTime,
    formatResultEntry, formatShortId, logLevelLabel, logSourceLabel, PENDING_PHASES,
    phaseMeta, reasonLabel, RUNNING_PHASES, tryParseObject,
} from "../lib/labels";
import type {
    AttemptRow, ElevationDecision, ElevationItem, LogEntry, LogFilter,
    TaskCounts, TaskFilter, TaskSubView,
} from "../lib/types";

export type TasksAndLogsTabProps = {
    attempts: AttemptRow[];
    logs: LogEntry[];
    elevations: ElevationItem[];
    counts: TaskCounts;
    taskSubView: TaskSubView;
    onChangeSubView: (sub: TaskSubView) => void;
    taskFilter: TaskFilter;
    onChangeFilter: (filter: TaskFilter) => void;
    selectedAttemptId: string;
    onSelectAttempt: (attemptId: string) => void;
    onCopy: (text: string, okMsg: string) => void;
    onCancelAttempt: (attemptId: string) => Promise<void>;
    onResolveElevation: (attemptId: string, decision: ElevationDecision) => Promise<void>;
};

export function TasksAndLogsTab({
    attempts, logs, elevations, counts, taskSubView, onChangeSubView, taskFilter, onChangeFilter,
    selectedAttemptId, onSelectAttempt, onCopy, onCancelAttempt, onResolveElevation,
}: TasksAndLogsTabProps) {
    const [taskSearch, setTaskSearch] = useState("");
    const [logFilter, setLogFilter] = useState<LogFilter>("all");
    const [logFollow, setLogFollow] = useState(true);
    const logEndRef = useRef<HTMLDivElement | null>(null);

    useEffect(() => {
        if (taskSubView === "logs" && logFollow) {
            logEndRef.current?.scrollIntoView({ behavior: "smooth" });
        }
    }, [logs.length, taskSubView, logFollow]);

    const filteredAttempts = useMemo(() => {
        const q = taskSearch.trim().toLowerCase();
        return attempts.filter((a) => {
            if (taskFilter === "running" && !RUNNING_PHASES.has(a.ExecutionPhase)) return false;
            if (taskFilter === "pending" && !PENDING_PHASES.has(a.ExecutionPhase)) return false;
            if (taskFilter === "succeeded" && a.ExecutionPhase !== "succeeded") return false;
            if (taskFilter === "failed" && !FAILED_PHASES.has(a.ExecutionPhase)) return false;
            if (!q) return true;
            const cmd = commandMeta(a.Command);
            return (
                cmd.title.toLowerCase().includes(q) ||
                a.Command.toLowerCase().includes(q) ||
                a.JobID.toLowerCase().includes(q) ||
                (a.ErrorMessage || "").toLowerCase().includes(q) ||
                (a.OutputTail || "").toLowerCase().includes(q)
            );
        });
    }, [attempts, taskFilter, taskSearch]);

    const groupedAttempts = useMemo(() => {
        const groups: Array<{ key: string; label: string; tone: string; items: AttemptRow[] }> = [
            { key: "elev", label: "等待你确认", tone: "warn", items: [] },
            { key: "run", label: "正在执行", tone: "info", items: [] },
            { key: "queue", label: "准备与排队中", tone: "", items: [] },
            { key: "hist", label: "已完成与历史", tone: "", items: [] },
        ];
        for (const a of filteredAttempts) {
            if (a.ExecutionPhase === "awaiting_local_elevation") groups[0].items.push(a);
            else if (RUNNING_PHASES.has(a.ExecutionPhase)) groups[1].items.push(a);
            else if (PENDING_PHASES.has(a.ExecutionPhase)) groups[2].items.push(a);
            else groups[3].items.push(a);
        }
        return groups.filter((g) => g.items.length > 0);
    }, [filteredAttempts]);

    const selectedAttempt = useMemo(
        () => filteredAttempts.find((a) => a.AttemptID === selectedAttemptId) || filteredAttempts[0] || null,
        [filteredAttempts, selectedAttemptId],
    );

    const filteredLogs = useMemo(() => {
        const q = taskSearch.trim().toLowerCase();
        return logs.filter((entry) => {
            if (logFilter !== "all" && entry.level !== logFilter) return false;
            if (!q) return true;
            return (
                entry.message.toLowerCase().includes(q) ||
                (entry.jobId || "").toLowerCase().includes(q) ||
                (entry.command || "").toLowerCase().includes(q)
            );
        });
    }, [logs, logFilter, taskSearch]);

    return (
        <div className="tasks-shell">
            <div className="tasks-toolbar">
                <div className="pill-group" role="tablist" aria-label="视图切换">
                    <button type="button" role="tab" aria-selected={taskSubView === "jobs"} className={`pill-btn ${taskSubView === "jobs" ? "active" : ""}`} onClick={() => onChangeSubView("jobs")}>
                        任务列表 ({counts.total})
                    </button>
                    <button type="button" role="tab" aria-selected={taskSubView === "logs"} className={`pill-btn ${taskSubView === "logs" ? "active" : ""}`} onClick={() => onChangeSubView("logs")}>
                        实时运行日志 ({logs.length})
                    </button>
                </div>

                <div className="search-wrap">
                    <Search size={13} className="search-icon" />
                    <input className="input search-input" value={taskSearch} onChange={(e) => setTaskSearch(e.target.value)} placeholder="搜索任务、编号或日志关键词…" />
                </div>
            </div>

            {taskSubView === "jobs" ? (
                <>
                    <div className="filter-row">
                        {(
                            [
                                ["all", `全部 (${counts.total})`],
                                ["running", `正在执行 (${counts.running})`],
                                ["pending", `待确认与排队 (${counts.pending})`],
                                ["succeeded", `已完成 (${counts.succeeded})`],
                                ["failed", `失败/取消 (${counts.failed})`],
                            ] as Array<[TaskFilter, string]>
                        ).map(([k, label]) => (
                            <button key={k} type="button" className={`filter-pill ${taskFilter === k ? "active" : ""}`} onClick={() => onChangeFilter(k)}>
                                {label}
                            </button>
                        ))}
                    </div>

                    {filteredAttempts.length === 0 ? (
                        <section className="card">
                            <EmptyBox
                                icon={<Activity size={20} />}
                                title="没有匹配的任务"
                                description={counts.total === 0 ? "绑定账号并在没烦恼创作网页端发起环境探测或本地任务后，这里会实时展示进度和输出日志。" : "试试切换上方筛选条件或清空搜索关键词。"}
                            />
                        </section>
                    ) : (
                        <div className="split-pane">
                            <div className="split-list">
                                {groupedAttempts.map((group) => (
                                    <div key={group.key} className="task-group">
                                        <div className={`task-group-head ${group.tone}`}>
                                            <span>{group.label}</span>
                                            <span>{group.items.length}</span>
                                        </div>
                                        {group.items.map((a) => {
                                            const cmd = commandMeta(a.Command);
                                            const phase = phaseMeta(a.ExecutionPhase);
                                            const active = selectedAttempt?.AttemptID === a.AttemptID;
                                            const isRun = RUNNING_PHASES.has(a.ExecutionPhase);
                                            return (
                                                <button key={a.AttemptID} type="button" className={`task-item ${active ? "active" : ""}`} onClick={() => onSelectAttempt(a.AttemptID)}>
                                                    <span className="row-icon sm"><CommandIcon kind={cmd.kind} size={14} /></span>
                                                    <div className="task-item-body">
                                                        <div className="task-item-top">
                                                            <span className="task-item-title">{cmd.title}</span>
                                                            <span className={`tag ${phase.tone}`}>{phase.label}</span>
                                                        </div>
                                                        <div className="task-item-meta">
                                                            <span>{formatFriendlyTime(a.UpdatedAt)}</span>
                                                            <span>·</span>
                                                            <span className="mono">{formatShortId(a.JobID)}</span>
                                                        </div>
                                                        {isRun && (a.ProgressPct ?? 0) > 0 ? (
                                                            <div className="mini-progress">
                                                                <div className="mini-progress-fill" style={{ width: `${a.ProgressPct}%` }} />
                                                            </div>
                                                        ) : null}
                                                    </div>
                                                </button>
                                            );
                                        })}
                                    </div>
                                ))}
                            </div>

                            {selectedAttempt ? (
                                <TaskInspector
                                    attempt={selectedAttempt}
                                    onCopy={onCopy}
                                    onCancel={onCancelAttempt}
                                    onResolve={onResolveElevation}
                                    hasElevation={elevations.some((e) => e.attemptId === selectedAttempt.AttemptID)}
                                />
                            ) : null}
                        </div>
                    )}
                </>
            ) : (
                <section className="card log-card">
                    <div className="log-toolbar">
                        <div className="row" style={{ gap: 6 }}>
                            {([["all", "全部"], ["info", "信息"], ["warn", "警告"], ["error", "错误"]] as Array<[LogFilter, string]>).map(([k, label]) => (
                                <button key={k} type="button" className={`filter-pill ${logFilter === k ? "active" : ""}`} onClick={() => setLogFilter(k)}>
                                    {label}
                                </button>
                            ))}
                        </div>
                        <div className="row" style={{ gap: 6, flexWrap: "nowrap" }}>
                            <button type="button" className="btn sm" onClick={() => setLogFollow((v) => !v)}>
                                {logFollow ? <Pause size={12} /> : <Play size={12} />}
                                <span>{logFollow ? "跟随最新" : "已暂停滚动"}</span>
                            </button>
                            <button
                                type="button"
                                className="btn sm"
                                onClick={() =>
                                    onCopy(
                                        filteredLogs.map((l) => `[${formatClockTime(l.timestamp)}] [${logLevelLabel(l.level)}] [${logSourceLabel(l.source)}] ${l.jobId ? `(${formatShortId(l.jobId)}) ` : ""}${l.message}`).join("\n"),
                                        "已复制运行日志",
                                    )
                                }
                            >
                                <Copy size={12} />
                                <span>复制日志</span>
                            </button>
                        </div>
                    </div>
                    <div className="log-stream">
                        {filteredLogs.length === 0 ? (
                            <div className="log-empty">暂无运行日志（连接状态、任务进度、越界确认与错误会实时滚动显示在此处）。</div>
                        ) : (
                            filteredLogs.map((entry) => (
                                <div key={entry.id} className={`log-line is-${entry.level}`}>
                                    <span className="log-time">{formatClockTime(entry.timestamp)}</span>
                                    <span className={`log-badge is-${entry.level}`}>{logLevelLabel(entry.level)}</span>
                                    <span className="log-src">{logSourceLabel(entry.source)}</span>
                                    <span className="log-msg">
                                        {entry.jobId ? <span className="log-job">{formatShortId(entry.jobId)}</span> : null}
                                        {entry.command ? <span className="log-cmd">{commandMeta(entry.command).title} · </span> : null}
                                        {entry.message}
                                    </span>
                                </div>
                            ))
                        )}
                        <div ref={logEndRef} />
                    </div>
                </section>
            )}
        </div>
    );
}

function TaskInspector({
    attempt, onCopy, onCancel, onResolve, hasElevation,
}: {
    attempt: AttemptRow;
    onCopy: (text: string, msg: string) => void;
    onCancel: (attemptId: string) => Promise<void>;
    onResolve: (attemptId: string, decision: ElevationDecision) => Promise<void>;
    hasElevation: boolean;
}) {
    const cmd = commandMeta(attempt.Command);
    const phase = phaseMeta(attempt.ExecutionPhase);
    const isRunning = RUNNING_PHASES.has(attempt.ExecutionPhase);
    const duration = formatDuration(attempt.StartedAt, attempt.FinishedAt);
    const argsObj = tryParseObject(attempt.ArgumentsJSON);
    const resultObj = tryParseObject(attempt.ResultJSON);

    return (
        <aside className="inspector-card" aria-label="任务详情与执行日志">
            <div className="inspector-head">
                <div className="row" style={{ gap: 11, minWidth: 0, flexWrap: "nowrap" }}>
                    <span className="row-icon"><CommandIcon kind={cmd.kind} size={16} /></span>
                    <div className="min-w-0">
                        <div className="row" style={{ gap: 6 }}>
                            <h3 className="inspector-title">{cmd.title}</h3>
                            <span className={`tag ${phase.tone}`}>{phase.label}</span>
                        </div>
                        <div className="inspector-sub">{cmd.subtitle}</div>
                    </div>
                </div>
                {isRunning ? (
                    <button type="button" className="btn danger sm" onClick={() => void onCancel(attempt.AttemptID)}>
                        <Square size={12} />
                        <span>紧急停止</span>
                    </button>
                ) : null}
            </div>

            {hasElevation && attempt.ExecutionPhase === "awaiting_local_elevation" ? (
                <div className="soft-banner warn" style={{ flexDirection: "column", alignItems: "flex-start", gap: 8 }}>
                    <span>等待你确认：{attempt.ElevationDetail || reasonLabel(attempt.ElevationReason || "")}</span>
                    <div className="row">
                        <button type="button" className="btn primary sm" onClick={() => void onResolve(attempt.AttemptID, "allow_once")}>仅本次允许</button>
                        <button type="button" className="btn sm" onClick={() => void onResolve(attempt.AttemptID, "allow_and_trust")}>允许并加入信任范围</button>
                        <button type="button" className="btn danger sm" onClick={() => void onResolve(attempt.AttemptID, "deny")}>拒绝</button>
                    </div>
                </div>
            ) : null}

            <div className="insp-rows">
                <div className="insp-row">
                    <span className="insp-row-k">任务编号</span>
                    <button type="button" className="row-id-btn" onClick={() => onCopy(attempt.JobID, "已复制任务编号")}>
                        <span>{formatShortId(attempt.JobID)}</span>
                        <Copy size={10} />
                    </button>
                </div>
                <div className="insp-row">
                    <span className="insp-row-k">更新时间</span>
                    <span className="insp-row-v">{formatFriendlyTime(attempt.UpdatedAt) || "—"}</span>
                </div>
                <div className="insp-row">
                    <span className="insp-row-k">耗时 / 上限</span>
                    <span className="insp-row-v">{duration ? duration : attempt.TimeoutSec ? `上限 ${attempt.TimeoutSec}s` : "—"}</span>
                </div>
                <div className="insp-row">
                    <span className="insp-row-k">云端回执</span>
                    <span className={`tag ${attempt.Acked ? "ok" : ""}`}>{attempt.Acked ? "已同步送达" : isRunning ? "执行中" : "待核对回传"}</span>
                </div>
            </div>

            {isRunning && (attempt.ProgressPct ?? 0) > 0 ? (
                <div className="insp-section">
                    <div className="row" style={{ justifyContent: "space-between" }}>
                        <span className="insp-label">{attempt.ProgressMessage || "正在处理…"}</span>
                        <span className="control-hint mono">{attempt.ProgressPct}%</span>
                    </div>
                    <div className="mini-progress lg">
                        <div className="mini-progress-fill" style={{ width: `${attempt.ProgressPct}%` }} />
                    </div>
                </div>
            ) : null}

            {attempt.ErrorMessage ? (
                <div className="soft-banner danger">
                    <AlertTriangle size={14} />
                    <span>{attempt.ErrorMessage}</span>
                </div>
            ) : null}

            {attempt.OutputTail ? (
                <div className="insp-section">
                    <div className="row" style={{ justifyContent: "space-between" }}>
                        <span className="insp-label">执行输出尾部</span>
                        <button type="button" className="btn ghost sm" onClick={() => onCopy(attempt.OutputTail || "", "已复制输出日志")}>
                            <Copy size={11} />
                            <span>复制</span>
                        </button>
                    </div>
                    <pre className="console-box">{attempt.OutputTail}</pre>
                    {attempt.Truncated ? <span className="control-hint">输出较长，此处仅显示尾部控制台内容。</span> : null}
                </div>
            ) : null}

            {resultObj ? (
                <div className="insp-section">
                    <div className="row" style={{ justifyContent: "space-between" }}>
                        <span className="insp-label">执行结果摘要</span>
                        <button type="button" className="btn ghost sm" onClick={() => onCopy(JSON.stringify(resultObj, null, 2), "已复制结果 JSON")}>
                            <Copy size={11} />
                            <span>复制 JSON</span>
                        </button>
                    </div>
                    <div className="insp-rows">
                        {Object.entries(resultObj).map(([k, v]) => {
                            const formatted = formatResultEntry(k, v, resultObj);
                            if (!formatted) return null;
                            return (
                                <div key={k} className="insp-row">
                                    <span className="insp-row-k">{formatted.label}</span>
                                    <span className="insp-row-v">{formatted.text}</span>
                                </div>
                            );
                        })}
                    </div>
                </div>
            ) : null}

            {argsObj ? (
                <div className="insp-section">
                    <span className="insp-label">任务参数</span>
                    <pre className="pre">{JSON.stringify(argsObj, null, 2)}</pre>
                </div>
            ) : null}
        </aside>
    );
}
