import { afterEach, describe, expect, test, vi } from "vitest";

import {
    buildAgentDebugExport,
    downloadAgentDebugExport,
} from "@/features/canvas/lib/canvas-agent-debug-export";
import {
    CanvasNodeType,
    type CanvasAgentConfig,
    type CanvasAssistantMessage,
    type CanvasAssistantSession,
    type CanvasNodeData,
} from "@/shared/types/canvas";

afterEach(() => {
    vi.restoreAllMocks();
});

describe("canvas-agent-debug-export", () => {
    test("递归脱敏敏感键名、Bearer/API Key/JWT、data URL、带签名查询参数 URL 及嵌套 JSON 串", () => {
        const circular: Record<string, unknown> = { label: "loop" };
        circular.self = circular;

        const message: CanvasAssistantMessage = {
            id: "msg-1",
            role: "assistant",
            runId: "run-123",
            status: "error",
            text: [
                "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1MSJ9.abcDEF123456",
                "apiKey sk-test1234567890abcdef",
                "preview data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAUA",
                "url https://alice:s3cr3t@cdn.example.com/assets/pic.png?X-Amz-Signature=deadbeef&token=xyz#frag",
            ].join("\n"),
            references: [
                {
                    id: "n-img",
                    type: CanvasNodeType.Image,
                    label: "图片1",
                    title: "私密原图",
                    mimeType: "image/png",
                    dataUrl: "data:image/png;base64,SUPER_SECRET_PIXELS",
                    storageKey: "resource:img-1",
                },
            ],
            toolEvents: [
                {
                    id: "call-1",
                    name: "generate_image",
                    status: "failed",
                    code: "upstream_failed",
                    reason: JSON.stringify({
                        authorization: "Bearer secret_inner_token",
                        nestedUrl: "https://api.example.com/v1/run?api_key=hidden",
                        apiKey: "sk-nested1234567890",
                        ok: false,
                    }),
                    arguments: {
                        prompt: "画一张图",
                        access_token: "tok-999",
                        extra: circular,
                    },
                },
            ],
        };

        const session: CanvasAssistantSession = {
            id: "sess-1",
            provider: "api",
            uiSchema: 3,
            title: "测试会话",
            createdAt: "2026-01-01T00:00:00.000Z",
            updatedAt: "2026-01-01T00:05:00.000Z",
            runId: "run-123",
            lastEventSeq: 7,
            messages: [message],
        };

        const nodes: CanvasNodeData[] = [
            {
                id: "n-img",
                type: CanvasNodeType.Image,
                title: "图片节点",
                position: { x: 10, y: 20 },
                width: 320,
                height: 240,
                metadata: {
                    status: "success",
                    content: "data:image/png;base64,RAW_NODE_IMAGE_SHOULD_NOT_APPEAR",
                },
            },
        ];

        const agentConfig = {
            mode: "api",
            maxCredits: 200,
            imageQuality: "2K",
            imageSize: "16:9",
            vquality: "1080p",
            videoSize: "16:9",
            secretToken: "must-be-redacted",
        } as unknown as CanvasAgentConfig;

        const payload = buildAgentDebugExport({
            canvasId: "canvas-abc",
            isDraftProject: false,
            mode: "api",
            isRunning: false,
            cameraFollowEnabled: false,
            agentConfig,
            activeSession: session,
            displayedMessages: [message],
            sessions: [session],
            nodes,
            selectedNodeIds: new Set(["n-img"]),
        });

        const serialized = JSON.stringify(payload);
        expect(payload.schemaVersion).toBe(1);
        expect(serialized).not.toContain("eyJhbGciOiJIUzI1NiJ9");
        expect(serialized).not.toContain("sk-test1234567890abcdef");
        expect(serialized).not.toContain("sk-nested1234567890");
        expect(serialized).not.toContain("SUPER_SECRET_PIXELS");
        expect(serialized).not.toContain("RAW_NODE_IMAGE_SHOULD_NOT_APPEAR");
        expect(serialized).not.toContain("X-Amz-Signature");
        expect(serialized).not.toContain("deadbeef");
        expect(serialized).not.toContain("alice:s3cr3t");
        expect(serialized).not.toContain("must-be-redacted");
        expect(serialized).not.toContain("tok-999");
        expect(serialized).not.toContain("secret_inner_token");

        expect(serialized).toContain("[redacted-data-url]");
        expect(serialized).toContain("Bearer [redacted]");
        expect(serialized).toContain("[redacted-key]");
        expect(serialized).toContain("https://cdn.example.com/assets/pic.png[redacted-auth]?[redacted]#[redacted]");
        expect(serialized).toContain("[circular]");
        expect(serialized).toContain('"cameraFollowEnabled":false');
        expect(serialized).toContain('"hasDataUrl":true');
    });

    test("超长文本自动截断并标注省略长度", () => {
        const longText = "a".repeat(9500);
        const message: CanvasAssistantMessage = {
            id: "msg-long",
            role: "user",
            text: longText,
        };
        const payload = buildAgentDebugExport({
            canvasId: "c1",
            mode: "api",
            isRunning: false,
            cameraFollowEnabled: true,
            agentConfig: {
                mode: "api",
                imageQuality: "2K",
                imageSize: "16:9",
                vquality: "1080p",
                videoSize: "16:9",
            },
            activeSession: {
                id: "s1",
                provider: "api",
                uiSchema: 3,
                title: "长文本",
                createdAt: "2026-01-01T00:00:00Z",
                updatedAt: "2026-01-01T00:00:00Z",
                messages: [message],
            },
            displayedMessages: [message],
            sessions: [],
            nodes: [],
            selectedNodeIds: new Set(),
        });

        const exportedText = ((payload.activeSession as { messages: Array<{ text: string }> }).messages[0]!).text;
        expect(exportedText).toContain("[truncated 1500 chars]");
        expect(exportedText.length).toBeLessThan(8100);
    });

    test("downloadAgentDebugExport 创建下载链接、清理特殊文件名字符并释放 ObjectURL", () => {
        const createObjectURL = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:diag-url");
        const revokeObjectURL = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined);
        const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);

        const filename = downloadAgentDebugExport({ schemaVersion: 1 }, "proj/../01?x=1");
        expect(filename).toMatch(/^agent-diagnostics-proj01x1-.*\.json$/);
        expect(createObjectURL).toHaveBeenCalledTimes(1);
        expect(clickSpy).toHaveBeenCalledTimes(1);
        expect(revokeObjectURL).toHaveBeenCalledWith("blob:diag-url");
    });
});
