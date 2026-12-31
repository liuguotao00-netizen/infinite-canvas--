import { AlertTriangle } from "lucide-react";
import { commandMeta, formatClockTime, reasonLabel } from "../lib/labels";
import type { ElevationDecision, ElevationItem } from "../lib/types";

/** 全局置顶三态越界二次确认弹窗卡片（仅本次允许 / 允许并加入信任范围 / 拒绝）。 */
export function ElevationBanner({
    elevations,
    onResolve,
}: {
    elevations: ElevationItem[];
    onResolve: (attemptId: string, decision: ElevationDecision) => Promise<void>;
}) {
    if (elevations.length === 0) return null;

    return (
        <>
            {elevations.map((el) => {
                const cmd = commandMeta(el.command);
                return (
                    <section key={el.attemptId} className="elevation-card" aria-label="本机二次确认">
                        <div className="row" style={{ justifyContent: "space-between" }}>
                            <div className="row" style={{ gap: 8 }}>
                                <AlertTriangle size={16} color="var(--warn)" />
                                <strong>需要你确认操作：{el.summary || cmd.title}</strong>
                                <span className="tag warn">{reasonLabel(el.reason)}</span>
                            </div>
                            <span className="control-hint">截止 {formatClockTime(el.expiresAt)}</span>
                        </div>
                        <p className="card-sub" style={{ margin: 0 }}>
                            {el.detail}（本地文档写入与第三方 MCP 工具以当前系统用户权限运行，请确认后再放行。）
                        </p>
                        {el.argumentsJson && el.argumentsJson !== "{}" ? (
                            <pre className="pre">{el.argumentsJson}</pre>
                        ) : null}
                        <div className="row">
                            <button
                                type="button"
                                className="btn primary"
                                onClick={() => void onResolve(el.attemptId, "allow_once")}
                            >
                                仅本次允许
                            </button>
                            <button
                                type="button"
                                className="btn"
                                onClick={() => void onResolve(el.attemptId, "allow_and_trust")}
                            >
                                允许并加入信任范围
                            </button>
                            <button
                                type="button"
                                className="btn danger"
                                onClick={() => void onResolve(el.attemptId, "deny")}
                            >
                                拒绝
                            </button>
                        </div>
                    </section>
                );
            })}
        </>
    );
}
