import { useEffect, useState } from "react";
import {
    Activity, AlertTriangle, Bot, CheckCircle2, ChevronDown, ChevronRight, Code2, Copy, Download,
    Loader2, Plug, RefreshCw, Sparkles, Terminal, Trash2, Wrench,
} from "lucide-react";

import { EmptyBox, Switch } from "../components/Primitives";
import { resolveMfnAliasPath, transportLabel } from "../lib/labels";
import type {
    AgentSetupStatus, AgentStatusItem, CloudTestResult, McpConfig, McpServer, McpTransport,
} from "../lib/types";

const FALLBACK_AGENTS: AgentStatusItem[] = [
    { id: "claude", name: "Claude Code", detected: false, skillDir: "~/.claude/skills/mfn-bridge", skillInstalled: false, mcpSupported: true, mcpConfigured: false },
    { id: "codex", name: "Codex CLI", detected: false, skillDir: "~/.agents/skills/mfn-bridge", skillInstalled: false, mcpSupported: true, mcpConfigured: false },
    { id: "cursor", name: "Cursor", detected: false, skillDir: "~/.cursor/skills/mfn-bridge", skillInstalled: false, mcpSupported: true, mcpConfigured: false },
    { id: "antigravity", name: "Antigravity", detected: false, skillDir: "~/.gemini/antigravity/skills/mfn-bridge", skillInstalled: false, mcpSupported: true, mcpConfigured: false },
    { id: "windsurf", name: "Windsurf", detected: false, skillDir: "~/.codeium/windsurf/skills/mfn-bridge", skillInstalled: false, mcpSupported: true, mcpConfigured: false },
    { id: "openclaw", name: "OpenClaw", detected: false, skillDir: "~/.openclaw/skills/mfn-bridge", skillInstalled: false, mcpSupported: false, mcpConfigured: false },
];

export type AgentAndMcpTabProps = {
    agentSetup: AgentSetupStatus | null;
    agentBusy: string | null;
    cloudTestResult: CloudTestResult | null;
    mcpConfig: McpConfig;
    onLoadAgentSetup: () => Promise<void>;
    onInstallCli: () => Promise<void>;
    onInstallSkill: (target: string, label: string) => Promise<void>;
    onInstallAgentMcp: (target: string, label: string) => Promise<void>;
    onTestCloudApi: () => Promise<void>;
    onSaveMcpConfig: (next: McpConfig, toastText: string) => Promise<boolean>;
    onCopy: (text: string, okMsg: string) => void;
    onToast: (msg: string) => void;
};

export function AgentAndMcpTab({
    agentSetup, agentBusy, cloudTestResult, mcpConfig, onLoadAgentSetup, onInstallCli,
    onInstallSkill, onInstallAgentMcp, onTestCloudApi, onSaveMcpConfig, onCopy, onToast,
}: AgentAndMcpTabProps) {
    const [externalMcpOpen, setExternalMcpOpen] = useState(false);
    const [mcpRawMode, setMcpRawMode] = useState(false);
    const [mcpText, setMcpText] = useState(() => JSON.stringify(mcpConfig, null, 2));
    const [srvAlias, setSrvAlias] = useState("");
    const [srvTransport, setSrvTransport] = useState<McpTransport>("stdio");
    const [srvTarget, setSrvTarget] = useState("");
    const [srvArgs, setSrvArgs] = useState("");

    useEffect(() => {
        if (!mcpRawMode) setMcpText(JSON.stringify(mcpConfig, null, 2));
    }, [mcpConfig, mcpRawMode]);

    const mfnAliasPath = resolveMfnAliasPath(agentSetup?.cli);
    const agents = agentSetup?.agents && agentSetup.agents.length > 0 ? agentSetup.agents : FALLBACK_AGENTS;

    const handleAddMcpServer = async () => {
        const alias = srvAlias.trim();
        const target = srvTarget.trim();
        if (!alias || !target) {
            onToast("请填写服务别名与启动命令/地址");
            return;
        }
        if (mcpConfig.servers.some((s) => s.alias === alias)) {
            onToast(`别名「${alias}」已存在，请换一个名称`);
            return;
        }
        const srv: McpServer = {
            serverId: `srv_${alias}`,
            alias,
            transport: srvTransport,
            command: srvTransport === "stdio" ? target : undefined,
            args: srvTransport === "stdio" && srvArgs.trim() ? srvArgs.trim().split(/\s+/) : undefined,
            url: srvTransport !== "stdio" ? target : undefined,
            revision: 1,
            enabled: true,
        };
        const ok = await onSaveMcpConfig({ servers: [...mcpConfig.servers, srv] }, `已添加本地 MCP 服务「${alias}」`);
        if (ok) {
            setSrvAlias("");
            setSrvTarget("");
            setSrvArgs("");
        }
    };

    const handleSaveMcpRaw = async () => {
        try {
            const parsed = JSON.parse(mcpText) as McpConfig;
            if (!parsed || !Array.isArray(parsed.servers)) {
                throw new Error('顶层必须包含 "servers" 数组');
            }
            await onSaveMcpConfig(parsed, "本地 MCP 配置已保存并同步");
        } catch (err) {
            onToast(`JSON 格式无效：${String(err)}`);
        }
    };

    return (
        <>
            {/* 1. mfn-bridge / 短命令 mfn 一键安装到 PATH 与云端延迟实测 */}
            <section className="card">
                <div className="card-head">
                    <div>
                        <h2 className="card-title"><Terminal size={15} /><span>没烦恼命令行工具（mfn-bridge / 短命令 mfn）</span></h2>
                        <p className="card-sub">安装到系统 PATH 后，终端与 AI Agent 可直接通过 `mfn` 查询算力余额、编排 13 类画布节点与调用平台单源工具。</p>
                    </div>
                    <div className="row" style={{ flexWrap: "nowrap" }}>
                        <button type="button" className="btn sm" disabled={agentBusy === "test-cloud"} onClick={() => void onTestCloudApi()}>
                            {agentBusy === "test-cloud" ? <Loader2 size={13} className="spin" /> : <Activity size={13} />}
                            <span>云端延迟实测</span>
                        </button>
                        <button type="button" className="btn primary sm" disabled={agentBusy === "cli"} onClick={() => void onInstallCli()}>
                            {agentBusy === "cli" ? <Loader2 size={13} className="spin" /> : <Download size={13} />}
                            <span>一键安装到 PATH</span>
                        </button>
                    </div>
                </div>

                <div className="list">
                    <div className="list-row">
                        <div className="list-row-main">
                            <span className="row-icon sm"><Terminal size={14} /></span>
                            <div className="row-text">
                                <div className="row-title">
                                    <span>mfn-bridge &amp; 短命令 mfn</span>
                                    <span className={`tag ${agentSetup?.cli?.bridgeInPath ? "ok" : ""}`}>
                                        {agentSetup?.cli?.bridgeInPath ? "mfn-bridge 已就绪" : "未在 PATH 中"}
                                    </span>
                                    <span className={`tag ${mfnAliasPath ? "ok" : ""}`}>
                                        {mfnAliasPath ? "mfn 已就绪" : "mfn 未就绪"}
                                    </span>
                                </div>
                                <span className="row-path">
                                    {agentSetup?.cli?.bridgeInPath || agentSetup?.cli?.executablePath || "点击右上角「一键安装到 PATH」自动创建软链接"}
                                </span>
                            </div>
                        </div>
                        <button type="button" className="btn ghost sm" onClick={() => onCopy("mfn account whoami && mfn canvas list", "已复制常用 mfn 速查命令")}>
                            <Copy size={12} />
                            <span>复制速查命令</span>
                        </button>
                    </div>
                </div>

                {agentSetup?.cli?.needsShellPathHint && agentSetup.cli.pathHintCommand ? (
                    <div className="soft-banner warn">
                        <AlertTriangle size={14} />
                        <span>请将安装目录加入 Shell PATH：<code className="mono">{agentSetup.cli.pathHintCommand}</code></span>
                        <button type="button" className="btn sm" onClick={() => onCopy(agentSetup.cli!.pathHintCommand!, "已复制 PATH 配置命令")}>
                            <Copy size={11} />
                            <span>复制</span>
                        </button>
                    </div>
                ) : null}

                {cloudTestResult ? (
                    <div className={`soft-banner ${cloudTestResult.ok ? "ok" : "danger"}`}>
                        {cloudTestResult.ok ? <CheckCircle2 size={14} /> : <AlertTriangle size={14} />}
                        <span>
                            {cloudTestResult.ok
                                ? `云端 Device API 校验通过（实测延迟 ${cloudTestResult.latencyMs ?? 0} ms），mfn CLI 与 mfncanvas MCP 凭证有效。`
                                : `云端 API 连通失败：${cloudTestResult.error || "请先完成没烦恼创作账号绑定"}`}
                        </span>
                    </div>
                ) : null}
            </section>

            {/* 2. 本机 6 大 AI Agent 一键安装 Skill 与幂等合并 MCP（服务名 mfncanvas） */}
            <section className="card">
                <div className="card-head">
                    <div>
                        <h2 className="card-title">
                            <Bot size={15} />
                            <span>本机 6 大 AI 客户端一键武装（Skill Pack v{agentSetup?.bundleVersion || "1.0.0"} + MCP `mfncanvas`）</span>
                        </h2>
                        <p className="card-sub">自动识别 Claude Code、Codex CLI、Cursor、Antigravity、Windsurf 与 OpenClaw；一键写入多文件技能包并幂等合并精简 `mfncanvas` MCP，不覆盖你原有的其他配置。</p>
                    </div>
                    <div className="row" style={{ flexWrap: "nowrap" }}>
                        <button type="button" className="btn sm" onClick={() => void onLoadAgentSetup()}>
                            <RefreshCw size={13} />
                            <span>重新扫描</span>
                        </button>
                        <button type="button" className="btn primary sm" disabled={agentBusy === "skill:all"} onClick={() => void onInstallSkill("all", "全部 Agent")}>
                            {agentBusy === "skill:all" ? <Loader2 size={13} className="spin" /> : <Sparkles size={13} />}
                            <span>全部安装 Skill</span>
                        </button>
                    </div>
                </div>

                <div className="list">
                    {agents.map((ag) => (
                        <div key={ag.id} className="list-row">
                            <div className="list-row-main">
                                <span className="row-icon sm"><Bot size={14} /></span>
                                <div className="row-text">
                                    <div className="row-title">
                                        <span>{ag.name}</span>
                                        <span className={`tag ${ag.detected ? "ok" : ""}`}>{ag.detected ? "已检测到" : "未检测到目录"}</span>
                                        <span className={`tag ${ag.skillInstalled ? "info" : ""}`}>{ag.skillInstalled ? `Skill v${ag.skillVersion || "已装"}` : "未装 Skill"}</span>
                                        {ag.mcpSupported ? (
                                            <span className={`tag ${ag.mcpConfigured ? "ok" : ""}`}>{ag.mcpConfigured ? "MCP mfncanvas 已接入" : "MCP 未配置"}</span>
                                        ) : null}
                                    </div>
                                    <span className="row-path">{ag.skillDir}</span>
                                </div>
                            </div>
                            <div className="row" style={{ gap: 6, flexWrap: "nowrap" }}>
                                <button type="button" className="btn sm" disabled={agentBusy === `skill:${ag.id}`} onClick={() => void onInstallSkill(ag.id, ag.name)}>
                                    {agentBusy === `skill:${ag.id}` ? <Loader2 size={12} className="spin" /> : <Download size={12} />}
                                    <span>{ag.skillInstalled ? "更新 Skill" : "安装 Skill"}</span>
                                </button>
                                {ag.mcpSupported ? (
                                    <button type="button" className="btn sm" disabled={agentBusy === `mcp:${ag.id}`} onClick={() => void onInstallAgentMcp(ag.id, ag.name)}>
                                        {agentBusy === `mcp:${ag.id}` ? <Loader2 size={12} className="spin" /> : <Plug size={12} />}
                                        <span>{ag.mcpConfigured ? "重配 MCP" : "配置 MCP"}</span>
                                    </button>
                                ) : null}
                            </div>
                        </div>
                    ))}
                </div>
            </section>

            {/* 3. 折叠区：外部本地第三方 MCP Server（高级） */}
            <section className="card">
                <div className="card-head" style={{ marginBottom: externalMcpOpen ? undefined : 0 }}>
                    <button
                        type="button"
                        className="link-btn"
                        style={{ gap: 8, color: "inherit", textAlign: "left" }}
                        onClick={() => setExternalMcpOpen((v) => !v)}
                        aria-expanded={externalMcpOpen}
                    >
                        {externalMcpOpen ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
                        <Wrench size={15} />
                        <span className="card-title" style={{ margin: 0 }}>
                            外部本地 MCP 工具服务（高级）
                        </span>
                        <span className="tag">{mcpConfig.servers.length} 个服务</span>
                    </button>
                    {externalMcpOpen ? (
                        <button type="button" className="btn sm" onClick={() => setMcpRawMode((v) => !v)}>
                            <Code2 size={13} />
                            <span>{mcpRawMode ? "可视化列表" : "编辑 JSON"}</span>
                        </button>
                    ) : null}
                </div>

                {externalMcpOpen ? (
                    mcpRawMode ? (
                        <>
                            <textarea className="textarea mono" value={mcpText} onChange={(e) => setMcpText(e.target.value)} />
                            <div className="row" style={{ justifyContent: "flex-end" }}>
                                <button type="button" className="btn primary" onClick={() => void handleSaveMcpRaw()}>
                                    保存并同步工具清单
                                </button>
                            </div>
                        </>
                    ) : (
                        <>
                            <p className="card-sub" style={{ marginBottom: 12 }}>
                                配置仅保存在本机；接入 Blender、Playwright 或自建 MCP Server 后，没烦恼创作云端 Agent 可在受控白名单内安全调用。
                            </p>
                            {mcpConfig.servers.length === 0 ? (
                                <EmptyBox
                                    icon={<Wrench size={20} />}
                                    title="尚未配置外部本地 MCP 服务"
                                    description="如需让云端 Agent 调用本机第三方 MCP 工具，可在下方添加。"
                                />
                            ) : (
                                <div className="list">
                                    {mcpConfig.servers.map((srv, idx) => (
                                        <div key={`${srv.alias}-${idx}`} className="list-row">
                                            <div className="list-row-main">
                                                <span className="row-icon sm"><Wrench size={14} /></span>
                                                <div className="row-text">
                                                    <div className="row-title">
                                                        <span>{srv.alias}</span>
                                                        <span className="tag">{transportLabel(srv.transport)}</span>
                                                        <span className="tag">第 {srv.revision} 版</span>
                                                    </div>
                                                    <span className="row-path">
                                                        {srv.transport === "stdio" ? `${srv.command || ""} ${(srv.args ?? []).join(" ")}`.trim() : srv.url}
                                                    </span>
                                                </div>
                                            </div>
                                            <div className="row" style={{ flexWrap: "nowrap" }}>
                                                <Switch
                                                    checked={srv.enabled}
                                                    ariaLabel={`启用或停用工具服务 ${srv.alias}`}
                                                    onChange={(next) => {
                                                        const servers = mcpConfig.servers.map((s, i) => (i === idx ? { ...s, enabled: next } : s));
                                                        void onSaveMcpConfig({ servers }, next ? `已启用「${srv.alias}」` : `已停用「${srv.alias}」`);
                                                    }}
                                                />
                                                <button
                                                    type="button"
                                                    className="btn ghost icon-only"
                                                    aria-label={`删除 ${srv.alias}`}
                                                    onClick={() => void onSaveMcpConfig({ servers: mcpConfig.servers.filter((_, i) => i !== idx) }, `已删除「${srv.alias}」`)}
                                                >
                                                    <Trash2 size={14} color="var(--danger)" />
                                                </button>
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            )}

                            <div className="add-bar">
                                <div className="add-bar-row">
                                    <input className="input" style={{ width: 140 }} value={srvAlias} onChange={(e) => setSrvAlias(e.target.value)} placeholder="别名如 blender" />
                                    <div className="pill-group" role="group" aria-label="传输协议">
                                        {(["stdio", "streamable_http", "sse"] as const).map((t) => (
                                            <button key={t} type="button" className={`pill-btn ${srvTransport === t ? "active" : ""}`} onClick={() => setSrvTransport(t)}>
                                                {transportLabel(t)}
                                            </button>
                                        ))}
                                    </div>
                                </div>
                                <div className="add-bar-row">
                                    <input className="input mono grow" value={srvTarget} onChange={(e) => setSrvTarget(e.target.value)} placeholder={srvTransport === "stdio" ? "命令如 node" : "http://127.0.0.1:8080/mcp"} />
                                    {srvTransport === "stdio" ? <input className="input mono grow" value={srvArgs} onChange={(e) => setSrvArgs(e.target.value)} placeholder="参数如 /path/index.js" /> : null}
                                    <button type="button" className="btn primary" onClick={() => void handleAddMcpServer()}>
                                        添加服务
                                    </button>
                                </div>
                            </div>
                        </>
                    )
                ) : null}
            </section>
        </>
    );
}
