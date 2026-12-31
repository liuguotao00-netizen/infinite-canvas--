import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "antd";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { createZip, readZip } from "@/shared/lib/zip";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { CanvasBridgeConnectorPill } from "./index";
import { AGENT_INTEGRATION_GUIDES } from "./lib/cli-docs-data";
import {
    buildBridgeSkillZipEntries,
    downloadBridgeSkillZip,
    extractBridgeSkillMarkdown,
} from "./lib/skill-zip";
import type {
    BridgeDevice,
    BridgeJob,
    BridgePairingPreview,
    BridgeReleaseManifest,
    BridgeSkillBundlePayload,
} from "./lib/types";
import BridgeAuthorizePage, { isSafeLoopbackRedirectUrl } from "./workspace/authorize-page";
import BridgePage from "./workspace/page";

const apiClientMocks = vi.hoisted(() => ({
    apiGet: vi.fn(),
}));

const fileSaverMocks = vi.hoisted(() => ({
    saveAs: vi.fn(),
}));

const bridgeApiMocks = vi.hoisted(() => ({
    getBridgeLatestRelease: vi.fn(),
    listBridgeDevices: vi.fn(),
    updateBridgeDevice: vi.fn(),
    revokeBridgeDevice: vi.fn(),
    listBridgeJobs: vi.fn(),
    createBridgeJob: vi.fn(),
    cancelBridgeJob: vi.fn(),
    reconcileBridgeJob: vi.fn(),
    previewBridgePairing: vi.fn(),
    decideBridgePairing: vi.fn(),
}));

vi.mock("@/shared/api/client", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/shared/api/client")>();
    return {
        ...actual,
        apiGet: (...args: unknown[]) => apiClientMocks.apiGet(...args),
    };
});
vi.mock("file-saver", () => fileSaverMocks);
vi.mock("./services/bridge-api", () => bridgeApiMocks);

function renderWithProviders(ui: ReactNode, initialEntries = ["/bridge"]) {
    const queryClient = new QueryClient({
        defaultOptions: {
            queries: { retry: false },
        },
    });
    return render(
        <QueryClientProvider client={queryClient}>
            <App>
                <MemoryRouter initialEntries={initialEntries}>{ui}</MemoryRouter>
            </App>
        </QueryClientProvider>,
    );
}

function makeOnlineDevice(overrides?: Partial<BridgeDevice>): BridgeDevice {
    return {
        id: "dev-1",
        name: "Mac Studio",
        platform: "darwin",
        arch: "arm64",
        clientVersion: "2.1.0",
        protocolVersion: "1",
        keyThumbprint: "SHA256:abcdef1234567890abcdef1234567890",
        status: "active",
        connectionState: "online",
        paused: false,
        capabilityRevision: 1,
        grantRevision: 1,
        capabilities: {
            protocol: "1",
            grantRevision: 1,
            manifestDigest: "sha256:manifest",
            probe: {
                os: "darwin",
                arch: "arm64",
                gpuName: "Apple M2 Ultra",
                detectedTools: {
                    ffmpeg: "7.0",
                    comfyui: "loopback-online",
                },
                jianyingDraftsDetected: true,
            },
            trustProfile: {
                grantRevision: 1,
                mcpServers: [
                    {
                        serverId: "srv-blender",
                        mode: "allowlist",
                        allowedTools: ["render_scene"],
                    },
                ],
            },
            mcpServers: [
                {
                    serverId: "srv-blender",
                    alias: "blender",
                    revision: 1,
                    status: "ready",
                    tools: [{ name: "render_scene", whitelisted: true }],
                },
            ],
            observedAt: "2026-12-31T00:00:00Z",
        },
        createdAt: "2026-12-31T00:00:00Z",
        updatedAt: "2026-12-31T00:00:00Z",
        ...overrides,
    };
}

describe("features/bridge 核心能力", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        useUserStore.setState({
            user: {
                id: "u-1",
                username: "creator",
                nickname: "创作者",
                role: "user",
            } as never,
        });
        useConfigStore.setState({
            publicSettings: {
                features: {
                    localBridgeEnabled: true,
                },
            } as never,
        });
        const releaseManifest: BridgeReleaseManifest = {
            version: "2.1.0",
            baseUrl: "https://studio.mfncanvas.example/bridge/releases",
            installScript: "https://studio.mfncanvas.example/bridge/install.sh",
            windowsScript: "https://studio.mfncanvas.example/bridge/install.ps1",
            checksumsUrl: "https://studio.mfncanvas.example/bridge/releases/SHA256SUMS",
            downloadReady: true,
            artifacts: [
                {
                    platform: "darwin",
                    arch: "arm64",
                    label: "macOS Apple 芯片",
                    format: "dmg",
                    filename: "Mfn-Bridge-arm64.dmg",
                    url: "https://studio.mfncanvas.example/bridge/releases/Mfn-Bridge-arm64.dmg",
                    sizeLabel: "18 MB",
                },
            ],
        };
        bridgeApiMocks.getBridgeLatestRelease.mockResolvedValue(releaseManifest);
        bridgeApiMocks.listBridgeDevices.mockResolvedValue({ devices: [] });
        bridgeApiMocks.listBridgeJobs.mockResolvedValue({ jobs: [] });
    });

    test("从后端权威端点拉取 skill-bundle.json 动态打包 ZIP，且 6 大 AI 工具接入均为免令牌本地模式", async () => {
        const origin = "https://studio.mfncanvas.example";
        const serverBundle: BridgeSkillBundlePayload = {
            name: "mfn-bridge",
            version: "2.1.0",
            serverOrigin: origin,
            files: [
                { path: "SKILL.md", content: `# mfn-bridge (${origin})\nmfn tool propose\nmfn_whoami\n` },
                { path: "references/cli-reference.md", content: "mfn canvas disconnect\n" },
                {
                    path: "references/canvas-12-nodes-playbook.md",
                    content: "colorgrade media-conversion note character product\n",
                },
            ],
        };
        apiClientMocks.apiGet.mockResolvedValueOnce(serverBundle);

        expect(extractBridgeSkillMarkdown(serverBundle)).toContain(origin);

        const entries = buildBridgeSkillZipEntries(serverBundle);
        expect(entries.map((item) => item.name)).toEqual([
            "mfn-bridge/SKILL.md",
            "mfn-bridge/references/cli-reference.md",
            "mfn-bridge/references/canvas-12-nodes-playbook.md",
            "mfn-bridge/.version",
        ]);

        await downloadBridgeSkillZip();
        expect(apiClientMocks.apiGet).toHaveBeenCalledWith(
            "/api/bridge/download/skill-bundle.json",
            undefined,
            undefined,
        );
        expect(fileSaverMocks.saveAs).toHaveBeenCalledTimes(1);

        const blob = await createZip(entries);
        const unpacked = await readZip(blob);
        expect(unpacked.size).toBe(4);

        expect(AGENT_INTEGRATION_GUIDES.map((g) => g.id)).toEqual([
            "claude",
            "cursor",
            "codex",
            "antigravity",
            "windsurf",
            "openclaw",
        ]);
        for (const guide of AGENT_INTEGRATION_GUIDES) {
            const quick = guide.quickInstallCode(origin);
            const manual = guide.manualConfigCode(origin);
            expect(quick).toContain(`mfn skill install --target ${guide.id}`);
            expect(quick).not.toContain("/api/mcp");
            expect(manual).not.toContain("/api/mcp");
        }
    });

    test("独立 OAuth 授权页 BridgeAuthorizePage：无 token 拒显输入框、带 token 校验指纹批准、严格校验纯 IP Loopback 回调", async () => {
        expect(isSafeLoopbackRedirectUrl("http://127.0.0.1:43210/callback?code=mfac_1&state=st_1")).toBe(true);
        expect(isSafeLoopbackRedirectUrl("http://[::1]:43210/callback?code=mfac_1&state=st_1")).toBe(true);
        expect(isSafeLoopbackRedirectUrl("http://localhost:43210/callback?code=mfac_1")).toBe(false);
        expect(isSafeLoopbackRedirectUrl("https://evil.example.com/callback")).toBe(false);
        expect(isSafeLoopbackRedirectUrl("javascript:alert(1)")).toBe(false);

        // 1. 缺少 token 时展示无效提示，零输入框、零 API 请求
        const invalidView = renderWithProviders(<BridgeAuthorizePage />, ["/bridge/authorize"]);
        expect(screen.getByText("授权链接无效或缺少凭证")).toBeTruthy();
        expect(screen.queryByRole("textbox")).toBeNull();
        expect(bridgeApiMocks.previewBridgePairing).not.toHaveBeenCalled();
        invalidView.unmount();

        // 2. 带合法高熵 token 自动拉取预览、展示防钓鱼指纹并批准授权
        const validToken = "mfaz_0123456789abcdef0123456789abcdef";
        const previewData: BridgePairingPreview = {
            deviceName: "创作者的 MacBook Pro",
            platform: "darwin",
            arch: "arm64",
            clientVersion: "2.1.0",
            keyThumbprint: "SHA256:11223344556677889900AABBCCDDEEFF",
            serverInstance: "mfncanvas-prod",
            status: "pending",
            hasCallback: false,
            expiresAt: "2030-01-01T00:00:00Z",
        };
        bridgeApiMocks.previewBridgePairing.mockResolvedValueOnce(previewData);
        bridgeApiMocks.decideBridgePairing.mockResolvedValueOnce({
            ...previewData,
            status: "approved",
        });

        renderWithProviders(<BridgeAuthorizePage />, [`/bridge/authorize?token=${validToken}`]);

        await waitFor(() => {
            expect(bridgeApiMocks.previewBridgePairing).toHaveBeenCalledWith(validToken, expect.anything());
        });
        expect(await screen.findByText("创作者的 MacBook Pro")).toBeTruthy();

        fireEvent.click(screen.getByText(/安全校验信息（防钓鱼）/));
        expect(await screen.findByText(previewData.keyThumbprint)).toBeTruthy();

        fireEvent.click(screen.getByRole("button", { name: /允许授权/ }));
        await waitFor(() => {
            expect(bridgeApiMocks.decideBridgePairing).toHaveBeenCalledWith({
                token: validToken,
                decision: "approve",
            });
        });
        expect(await screen.findByText("设备授权已完成")).toBeTruthy();
    });

    test("CanvasBridgeConnectorPill 严格遵循 localBridgeEnabled 开关并实时反映在线设备数", async () => {
        useConfigStore.setState({
            publicSettings: {
                features: { localBridgeEnabled: false },
            } as never,
        });

        const { unmount } = renderWithProviders(<CanvasBridgeConnectorPill />);
        expect(screen.queryByRole("link")).toBeNull();
        expect(bridgeApiMocks.listBridgeDevices).not.toHaveBeenCalled();
        unmount();

        useConfigStore.setState({
            publicSettings: {
                features: { localBridgeEnabled: true },
            } as never,
        });
        bridgeApiMocks.listBridgeDevices.mockResolvedValueOnce({ devices: [] });
        const second = renderWithProviders(<CanvasBridgeConnectorPill />);
        expect(await screen.findByRole("link", { name: "接入电脑" })).toBeTruthy();
        second.unmount();

        bridgeApiMocks.listBridgeDevices.mockResolvedValueOnce({
            devices: [
                makeOnlineDevice({ id: "dev-online", connectionState: "online" }),
                makeOnlineDevice({ id: "dev-offline", connectionState: "offline" }),
            ],
        });
        renderWithProviders(<CanvasBridgeConnectorPill />);
        expect(await screen.findByRole("link", { name: "本机 · 1" })).toBeTruthy();
    });

    test("BridgePage 关闭态极简提示零请求；开启态左轻导航 + 右单焦点 + 抽屉配置（零云端令牌、零代码墙）", async () => {
        useConfigStore.setState({
            publicSettings: {
                features: { localBridgeEnabled: false },
            } as never,
        });
        const disabledView = renderWithProviders(<BridgePage />);
        expect(screen.getByText("本地连接暂未开放")).toBeTruthy();
        expect(screen.getByText("返回无限画布")).toBeTruthy();
        expect(bridgeApiMocks.listBridgeDevices).not.toHaveBeenCalled();
        expect(bridgeApiMocks.listBridgeJobs).not.toHaveBeenCalled();
        expect(bridgeApiMocks.getBridgeLatestRelease).not.toHaveBeenCalled();
        disabledView.unmount();

        // 开启态：有设备场景
        useConfigStore.setState({
            publicSettings: {
                features: { localBridgeEnabled: true },
            } as never,
        });
        bridgeApiMocks.listBridgeDevices.mockResolvedValue({
            devices: [makeOnlineDevice({ name: "主力工作站 Mac Studio" })],
        });

        renderWithProviders(<BridgePage />);
        expect(await screen.findByText("主力工作站 Mac Studio")).toBeTruthy();
        expect(screen.getByText("Apple M2 Ultra")).toBeTruthy();
        expect(screen.getByText("ComfyUI")).toBeTruthy();
        expect(screen.getByText("剪映")).toBeTruthy();
        expect(screen.getByText("FFmpeg")).toBeTruthy();
        expect(screen.getByText("MCP 1")).toBeTruthy();

        // 点击「连接新电脑」滑出安装抽屉
        fireEvent.click(screen.getByRole("button", { name: "连接新电脑" }));
        expect(await screen.findByText(/浏览器一键授权（或终端快速接入）/)).toBeTruthy();
        expect(screen.getByText(/mfn login --server/)).toBeTruthy();

        // 切换到「AI 工具接入」视图：主屏仅 6 行极简列表，无代码墙
        fireEvent.click(screen.getByRole("button", { name: /AI 工具接入/ }));
        expect(await screen.findByText("Claude Code")).toBeTruthy();
        expect(screen.getByText("Cursor")).toBeTruthy();
        expect(screen.getByText("Codex CLI")).toBeTruthy();
        expect(screen.getByText("Antigravity")).toBeTruthy();
        expect(screen.getByText("Windsurf")).toBeTruthy();
        expect(screen.getByText("OpenClaw")).toBeTruthy();
        expect(screen.queryByText(/mfn mcp-config --install claude/)).toBeNull();

        // 点击 Claude Code「配置」滑出右侧抽屉，展示免令牌 2 步接入
        fireEvent.click(screen.getByRole("button", { name: "配置 Claude Code" }));
        expect(await screen.findByText("接入 Claude Code")).toBeTruthy();
        expect(screen.getByText(/mfn skill install --target claude/)).toBeTruthy();
        expect(screen.getByText(/mfn mcp-config --install claude/)).toBeTruthy();
        expect(screen.queryByText(/\/api\/mcp/)).toBeNull();

        // 点击底部「安全边界与说明」滑出安全抽屉
        fireEvent.click(screen.getByRole("button", { name: "安全边界与说明" }));
        expect(await screen.findByText("云端无法执行远程命令行")).toBeTruthy();
    });

    test("任务列表仅在 outcome_unknown 且非终态时展示「人工核对」按钮，任务详情产物固定走同源下载路由", async () => {
        const makeJob = (overrides: Partial<BridgeJob>): BridgeJob => ({
            id: "job-1",
            userId: "u-1",
            operationId: "op-1",
            deviceId: "dev-1",
            deviceName: "Mac Studio",
            command: "comfyui.run_workflow",
            summary: "渲染任务",
            timeoutSec: 300,
            executionPhase: "running",
            reconcileState: "observed",
            cancelIntent: "not_requested",
            effectState: "possible",
            outputTruncated: false,
            createdAt: "2026-12-31T00:00:00Z",
            updatedAt: "2026-12-31T00:00:00Z",
            ...overrides,
        });

        bridgeApiMocks.listBridgeJobs.mockResolvedValue({
            jobs: [
                makeJob({
                    id: "job-reconcilable",
                    summary: "待核对运行中任务",
                    executionPhase: "running",
                    reconcileState: "outcome_unknown",
                    outputArtifacts: [
                        {
                            artifactId: "art/01",
                            filename: "shot01.mp4",
                            sizeBytes: 2048,
                            downloadUrl: "javascript:alert(1)",
                        },
                    ],
                }),
                makeJob({
                    id: "job-unknown-terminal",
                    summary: "已失败终态任务",
                    executionPhase: "failed",
                    reconcileState: "outcome_unknown",
                }),
                makeJob({
                    id: "job-reconciling",
                    summary: "后台自动对账中任务",
                    executionPhase: "running",
                    reconcileState: "reconciling",
                }),
            ],
        });

        renderWithProviders(<BridgePage />);
        fireEvent.click(screen.getByRole("button", { name: /运行记录/ }));

        const activeRowCell = await screen.findByText("待核对运行中任务");
        const terminalRowCell = screen.getByText("已失败终态任务");
        const reconcilingRowCell = screen.getByText("后台自动对账中任务");

        const activeRow = activeRowCell.closest("tr")!;
        const terminalRow = terminalRowCell.closest("tr")!;
        const reconcilingRow = reconcilingRowCell.closest("tr")!;

        expect(activeRow.textContent).toContain("人工核对");
        expect(terminalRow.textContent).not.toContain("人工核对");
        expect(reconcilingRow.textContent).not.toContain("人工核对");
        expect(screen.getAllByRole("button", { name: "人工核对" })).toHaveLength(1);

        const detailButtons = screen.getAllByRole("button", { name: /详\s*情/ });
        fireEvent.click(detailButtons[0]!);
        const artifactLink = (await screen.findByText("shot01.mp4")).closest("a")!;
        expect(artifactLink.getAttribute("href")).toBe("/api/bridge/artifacts/art%2F01/download");
    });
});
