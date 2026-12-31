import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { open as openDialog } from "@tauri-apps/plugin-dialog";
import {
    disable as disableAutostart,
    enable as enableAutostart,
    isEnabled as isAutostartEnabled,
} from "@tauri-apps/plugin-autostart";

import { bridgeIpc } from "../lib/ipc";
import { FAILED_PHASES, PENDING_PHASES, RUNNING_PHASES } from "../lib/labels";
import type {
    AdapterConfig,
    AdapterDetect,
    AgentSetupStatus,
    AttemptRow,
    CloudOverview,
    CloudTestResult,
    DoctorReport,
    ElevationDecision,
    LogEntry,
    McpConfig,
    StatusPayload,
    TaskCounts,
} from "../lib/types";

const DEFAULT_ADAPTERS: AdapterConfig = {
    comfyui: { endpoint: "http://127.0.0.1:8188", paused: false },
    jianying: { paused: false },
    rag: { folders: [], paused: false },
};

/** 桌面控制台核心状态轮询（2000ms）与跨视图动作编排 Hook。 */
export function useBridgeConsole() {
    const [status, setStatus] = useState<StatusPayload>({});
    const [showPairForm, setShowPairForm] = useState(false);
    const [serverOrigin, setServerOrigin] = useState("https://");
    const [pairHint, setPairHint] = useState<{ url: string; fingerprint?: string } | null>(null);
    const [sidecarError, setSidecarError] = useState<string | null>(null);
    const initialConfigLoadedRef = useRef(false);

    const [mcpConfig, setMcpConfig] = useState<McpConfig>({ servers: [] });
    const [attempts, setAttempts] = useState<AttemptRow[]>([]);
    const [selectedAttemptId, setSelectedAttemptId] = useState<string>("");
    const [logs, setLogs] = useState<LogEntry[]>([]);

    const [doctor, setDoctor] = useState<DoctorReport | null>(null);
    const [doctorLoading, setDoctorLoading] = useState(false);
    const [cloudOverview, setCloudOverview] = useState<CloudOverview | null>(null);
    const [cloudLoading, setCloudLoading] = useState(false);

    const [agentSetup, setAgentSetup] = useState<AgentSetupStatus | null>(null);
    const [agentBusy, setAgentBusy] = useState<string | null>(null);
    const [cloudTestResult, setCloudTestResult] = useState<CloudTestResult | null>(null);

    const [adapters, setAdapters] = useState<AdapterConfig>(DEFAULT_ADAPTERS);
    const [adapterDetect, setAdapterDetect] = useState<AdapterDetect | null>(null);
    const [autostart, setAutostart] = useState(false);

    const [toast, setToast] = useState<string | null>(null);
    const toastTimer = useRef<number | null>(null);
    const prevConnRef = useRef<string>("");
    const autoDoctorDoneRef = useRef(false);

    const showToast = useCallback((msg: string) => {
        setToast(msg);
        if (toastTimer.current) window.clearTimeout(toastTimer.current);
        toastTimer.current = window.setTimeout(() => setToast(null), 2600);
    }, []);

    useEffect(() => {
        return () => {
            if (toastTimer.current) window.clearTimeout(toastTimer.current);
        };
    }, []);

    const copyText = useCallback(
        (text: string, okMsg: string) => {
            void navigator.clipboard
                ?.writeText(text)
                .then(() => showToast(okMsg))
                .catch(() => showToast("复制失败，请手动选中复制"));
        },
        [showToast],
    );

    const runDoctorSilently = useCallback(
        async (withToast = false) => {
            setDoctorLoading(true);
            try {
                const res = await bridgeIpc.doctor();
                if (res) setDoctor(res);
                const det = await bridgeIpc.detectAdapters();
                if (det) setAdapterDetect(det);
                if (withToast) showToast("已完成本机环境自检");
            } catch (err) {
                if (withToast) showToast(`自检失败：${String(err)}`);
            } finally {
                setDoctorLoading(false);
            }
        },
        [showToast],
    );

    const loadCloudOverview = useCallback(
        async (force = false, withToast = false) => {
            setCloudLoading(true);
            try {
                const res = await bridgeIpc.cloudOverview(force);
                if (res) setCloudOverview(res);
                if (withToast) {
                    showToast(res?.connected ? "已刷新云端算力与画布" : "当前未连接云端工作台");
                }
            } catch (err) {
                if (withToast) showToast(`刷新云端数据失败：${String(err)}`);
            } finally {
                setCloudLoading(false);
            }
        },
        [showToast],
    );

    const loadAgentSetup = useCallback(async () => {
        try {
            const res = await bridgeIpc.agentSetupStatus();
            if (res) setAgentSetup(res);
        } catch {
            // Sidecar 尚未就绪时静默忽略，待下一拍重试。
        }
    }, []);

    const refresh = useCallback(async () => {
        try {
            const st = await bridgeIpc.status();
            setSidecarError(null);
            setStatus(st);
            const nextState = st.connection?.state || "unpaired";
            if (st.binding?.serverOrigin) {
                setServerOrigin((cur) => (cur === "https://" ? st.binding!.serverOrigin : cur));
            }
            if (nextState === "connected" && prevConnRef.current !== "connected") {
                setPairHint(null);
                setShowPairForm(false);
                void loadCloudOverview(true, false);
            }
            prevConnRef.current = nextState;

            const att = await bridgeIpc.attempts();
            const rows = att?.attempts ?? [];
            setAttempts(rows);
            setSelectedAttemptId((cur) =>
                cur && rows.some((r) => r.AttemptID === cur) ? cur : rows[0]?.AttemptID || "",
            );

            try {
                const logRes = await bridgeIpc.logs();
                if (Array.isArray(logRes?.logs)) setLogs(logRes.logs);
            } catch {
                // 兼容启动初期日志接口未就绪。
            }
        } catch (err) {
            const msg = String(err || "").trim();
            if (msg && !msg.includes("仍在启动")) {
                setSidecarError(msg);
            }
        }
    }, [loadCloudOverview]);

    const loadLocalConfig = useCallback(async () => {
        try {
            const m = await bridgeIpc.getMcp();
            setMcpConfig({ servers: m?.servers ?? [] });
            const ad = await bridgeIpc.getAdapters();
            if (ad) {
                setAdapters({
                    comfyui: {
                        endpoint: ad.comfyui?.endpoint || "http://127.0.0.1:8188",
                        paused: Boolean(ad.comfyui?.paused),
                    },
                    jianying: {
                        draftsDir: ad.jianying?.draftsDir || "",
                        paused: Boolean(ad.jianying?.paused),
                    },
                    rag: {
                        folders: Array.isArray(ad.rag?.folders) ? ad.rag.folders : [],
                        paused: Boolean(ad.rag?.paused),
                    },
                });
            }
            initialConfigLoadedRef.current = true;
            const det = await bridgeIpc.detectAdapters();
            if (det) setAdapterDetect(det);
            if (!autoDoctorDoneRef.current) {
                autoDoctorDoneRef.current = true;
                void runDoctorSilently(false);
                void loadCloudOverview(false, false);
                void loadAgentSetup();
            }
        } catch {
            // Sidecar 启动预热阶段静默重试。
        }
    }, [runDoctorSilently, loadCloudOverview, loadAgentSetup]);

    useEffect(() => {
        void refresh();
        void loadLocalConfig();
        void isAutostartEnabled()
            .then(setAutostart)
            .catch(() => undefined);
        const timer = window.setInterval(() => {
            void refresh();
            if (!initialConfigLoadedRef.current) void loadLocalConfig();
        }, 2000);
        return () => window.clearInterval(timer);
    }, [refresh, loadLocalConfig]);

    const handlePair = useCallback(async () => {
        const trimmed = serverOrigin.trim();
        if (!trimmed || trimmed === "https://") {
            showToast("请先输入完整的没烦恼创作站点地址");
            return;
        }
        try {
            const res = await bridgeIpc.pairStart(trimmed);
            setPairHint({ url: res.authorizeUrl || "", fingerprint: res.keyThumbprint || "" });
            showToast("已打开浏览器授权页，请点击「允许授权」自动完成连接");
        } catch (err) {
            showToast(`授权发起失败：${String(err)}`);
        }
    }, [serverOrigin, showToast]);

    const handleUnpair = useCallback(async () => {
        try {
            await bridgeIpc.unpair();
            setPairHint(null);
            setShowPairForm(true);
            setCloudOverview(null);
            showToast("已解除账号绑定");
            await refresh();
        } catch (err) {
            showToast(`解绑失败：${String(err)}`);
        }
    }, [refresh, showToast]);

    const pickDirectory = useCallback(async (title: string): Promise<string | null> => {
        const picked = await openDialog({ directory: true, multiple: false, title });
        return typeof picked === "string" ? picked : null;
    }, []);

    const saveMcpConfig = useCallback(
        async (next: McpConfig, toastText: string) => {
            try {
                await bridgeIpc.saveMcp(next);
                setMcpConfig(next);
                showToast(toastText);
                return true;
            } catch (err) {
                showToast(`保存工具配置失败：${String(err)}`);
                return false;
            }
        },
        [showToast],
    );

    const resolveElevation = useCallback(
        async (attemptId: string, decision: ElevationDecision) => {
            try {
                await bridgeIpc.resolveElevation(attemptId, decision);
                showToast(
                    decision === "deny"
                        ? "已拒绝该请求"
                        : decision === "allow_and_trust"
                          ? "已放行并加入信任范围"
                          : "已仅本次放行",
                );
                await refresh();
                await loadLocalConfig();
            } catch (err) {
                showToast(`提交确认决策失败：${String(err)}`);
            }
        },
        [loadLocalConfig, refresh, showToast],
    );

    const cancelAttempt = useCallback(
        async (attemptId: string) => {
            try {
                await bridgeIpc.cancelLocal(attemptId);
                showToast("已发送紧急停止指令");
                await refresh();
            } catch (err) {
                showToast(`停止任务失败：${String(err)}`);
            }
        },
        [refresh, showToast],
    );

    const toggleAutostart = useCallback(
        async (next: boolean) => {
            try {
                if (next) await enableAutostart();
                else await disableAutostart();
                setAutostart(next);
                showToast(next ? "已开启开机自启" : "已关闭开机自启");
            } catch (err) {
                showToast(`设置失败：${String(err)}`);
            }
        },
        [showToast],
    );

    const saveAdapters = useCallback(
        async (next: AdapterConfig, msg: string) => {
            try {
                await bridgeIpc.saveAdapters(next);
                setAdapters(next);
                const det = await bridgeIpc.detectAdapters();
                if (det) setAdapterDetect(det);
                showToast(msg);
            } catch (err) {
                showToast(`保存本机能力配置失败：${String(err)}`);
            }
        },
        [showToast],
    );

    const installCli = useCallback(async () => {
        setAgentBusy("cli");
        try {
            const res = await bridgeIpc.installCli();
            if (res?.error) throw new Error(res.error);
            await loadAgentSetup();
            showToast(
                res?.cli?.needsShellPathHint
                    ? "已安装 CLI 与短命令 mfn，请按提示将目录加入 PATH"
                    : "已安装 mfn-bridge 与短命令 mfn 到 PATH",
            );
        } catch (err) {
            showToast(`安装 CLI 失败：${String(err)}`);
        } finally {
            setAgentBusy(null);
        }
    }, [loadAgentSetup, showToast]);

    const installSkill = useCallback(
        async (target: string, label: string) => {
            setAgentBusy(`skill:${target}`);
            try {
                const res = await bridgeIpc.installSkill(target);
                if (res?.error) throw new Error(res.error);
                await loadAgentSetup();
                showToast(`已为 ${label} 安装/更新完整 Skill Pack`);
            } catch (err) {
                showToast(`安装 Skill 失败：${String(err)}`);
            } finally {
                setAgentBusy(null);
            }
        },
        [loadAgentSetup, showToast],
    );

    const installAgentMcp = useCallback(
        async (target: string, label: string) => {
            setAgentBusy(`mcp:${target}`);
            try {
                const res = await bridgeIpc.installMcp(target);
                if (res?.error) throw new Error(res.error);
                await loadAgentSetup();
                showToast(`已为 ${label} 幂等写入 mfncanvas stdio MCP 配置`);
            } catch (err) {
                showToast(`配置 MCP 失败：${String(err)}`);
            } finally {
                setAgentBusy(null);
            }
        },
        [loadAgentSetup, showToast],
    );

    const testCloudApi = useCallback(async () => {
        setAgentBusy("test-cloud");
        try {
            const res = await bridgeIpc.testCloud();
            setCloudTestResult(res);
            showToast(
                res.ok
                    ? `云端 Device API 连通正常（${res.latencyMs ?? 0} ms）`
                    : `连通测试失败：${res.error || "未知错误"}`,
            );
            if (res.ok) void loadCloudOverview(true, false);
        } catch (err) {
            setCloudTestResult({ ok: false, error: String(err) });
            showToast(`连通测试失败：${String(err)}`);
        } finally {
            setAgentBusy(null);
        }
    }, [loadCloudOverview, showToast]);

    const openCloudUrl = useCallback(
        async (url: string) => {
            try {
                await bridgeIpc.openUrl(url);
            } catch (err) {
                showToast(`打开浏览器失败：${String(err)}`);
            }
        },
        [showToast],
    );

    const elevations = status.elevations ?? [];

    const counts: TaskCounts = useMemo(() => {
        let running = 0;
        let pending = elevations.length;
        let succeeded = 0;
        let failed = 0;
        for (const a of attempts) {
            if (RUNNING_PHASES.has(a.ExecutionPhase)) running++;
            else if (
                a.ExecutionPhase !== "awaiting_local_elevation" &&
                PENDING_PHASES.has(a.ExecutionPhase)
            ) {
                pending++;
            } else if (a.ExecutionPhase === "succeeded") succeeded++;
            else if (FAILED_PHASES.has(a.ExecutionPhase)) failed++;
        }
        return { running, pending, succeeded, failed, total: attempts.length };
    }, [attempts, elevations.length]);

    const enabledMcpCount = useMemo(
        () => mcpConfig.servers.filter((s) => s.enabled).length,
        [mcpConfig.servers],
    );

    return {
        status,
        elevations,
        showPairForm,
        setShowPairForm,
        serverOrigin,
        setServerOrigin,
        pairHint,
        sidecarError,
        mcpConfig,
        attempts,
        selectedAttemptId,
        setSelectedAttemptId,
        logs,
        doctor,
        doctorLoading,
        cloudOverview,
        cloudLoading,
        agentSetup,
        agentBusy,
        cloudTestResult,
        adapters,
        setAdapters,
        adapterDetect,
        autostart,
        toast,
        counts,
        enabledMcpCount,
        showToast,
        copyText,
        refresh,
        runDoctorSilently,
        loadCloudOverview,
        loadAgentSetup,
        handlePair,
        handleUnpair,
        pickDirectory,
        saveMcpConfig,
        resolveElevation,
        cancelAttempt,
        toggleAutostart,
        saveAdapters,
        installCli,
        installSkill,
        installAgentMcp,
        testCloudApi,
        openCloudUrl,
    };
}
