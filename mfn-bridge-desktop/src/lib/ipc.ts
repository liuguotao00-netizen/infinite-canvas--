import { invoke } from "@tauri-apps/api/core";
import type {
    AdapterConfig,
    AdapterDetect,
    AgentSetupStatus,
    AttemptRow,
    CliPathStatus,
    CloudOverview,
    CloudTestResult,
    DoctorReport,
    ElevationDecision,
    LogEntry,
    McpConfig,
    McpServer,
    PairStartResult,
    StatusPayload,
} from "./types";

/** 唯一 Tauri IPC 调用封装层，精确对应 src-tauri/src/commands.rs 的 20 个命令。 */
export const bridgeIpc = {
    status: () => invoke<StatusPayload>("bridge_status"),

    pairStart: (serverOrigin: string) =>
        invoke<PairStartResult>("bridge_pair_start", { serverOrigin }),

    unpair: () => invoke<{ ok?: boolean }>("bridge_unpair"),

    getMcp: () => invoke<{ servers?: McpServer[] }>("bridge_get_mcp"),

    saveMcp: (config: McpConfig) =>
        invoke<{ ok?: boolean; servers?: McpServer[] }>("bridge_save_mcp", { config }),

    attempts: () => invoke<{ attempts?: AttemptRow[] }>("bridge_attempts"),

    logs: () => invoke<{ logs?: LogEntry[] }>("bridge_logs"),

    resolveElevation: (attemptId: string, decision: ElevationDecision) =>
        invoke<{ ok?: boolean }>("bridge_resolve_elevation", { attemptId, decision }),

    cancelLocal: (attemptId: string) =>
        invoke<{ ok?: boolean }>("bridge_cancel_local", { attemptId }),

    getAdapters: () => invoke<AdapterConfig>("bridge_get_adapters"),

    saveAdapters: (config: AdapterConfig) =>
        invoke<{ ok?: boolean; config?: AdapterConfig }>("bridge_save_adapters", { config }),

    detectAdapters: () => invoke<AdapterDetect>("bridge_detect_adapters"),

    doctor: () => invoke<DoctorReport>("bridge_doctor"),

    cloudOverview: (force = false) =>
        invoke<CloudOverview>("bridge_cloud_overview", { force }),

    agentSetupStatus: () => invoke<AgentSetupStatus>("bridge_agent_setup_status"),

    installCli: () =>
        invoke<{ ok?: boolean; error?: string; cli?: CliPathStatus }>("bridge_install_cli"),

    installSkill: (target: string) =>
        invoke<{ ok?: boolean; error?: string }>("bridge_install_skill", { target }),

    installMcp: (target: string) =>
        invoke<{ ok?: boolean; error?: string; configPath?: string }>("bridge_install_mcp", { target }),

    testCloud: () => invoke<CloudTestResult>("bridge_test_cloud"),

    openUrl: (url: string) => invoke<{ ok?: boolean }>("bridge_open_url", { url }),
};
