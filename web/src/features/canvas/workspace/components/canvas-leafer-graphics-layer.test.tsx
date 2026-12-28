// @vitest-environment jsdom
import { act, render } from "@testing-library/react";
import { useRef } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";

const leaferMocks = vi.hoisted(() => {
    const paths: Array<{ set: ReturnType<typeof vi.fn>; remove: ReturnType<typeof vi.fn>; attrs: Record<string, unknown> }> = [];
    const groups: Array<{ children: unknown[]; add: ReturnType<typeof vi.fn>; set: ReturnType<typeof vi.fn>; attrs: Record<string, unknown> }> = [];
    const rects: Array<{ set: ReturnType<typeof vi.fn>; attrs: Record<string, unknown> }> = [];
    const texts: Array<{ set: ReturnType<typeof vi.fn>; attrs: Record<string, unknown> }> = [];
    const leafers: Array<{ resize: ReturnType<typeof vi.fn>; destroy: ReturnType<typeof vi.fn>; add: ReturnType<typeof vi.fn> }> = [];

    class MockLeafer {
        resize = vi.fn();
        destroy = vi.fn();
        add = vi.fn();
        forceRender = vi.fn();
        constructor() {
            leafers.push(this);
        }
    }

    class MockGroup {
        children: unknown[] = [];
        attrs: Record<string, unknown> = {};
        add = vi.fn((child: unknown) => {
            this.children.push(child);
        });
        set = vi.fn((next: Record<string, unknown>) => {
            Object.assign(this.attrs, next);
        });
        constructor(init?: Record<string, unknown>) {
            if (init) Object.assign(this.attrs, init);
            groups.push(this);
        }
    }

    class MockPath {
        attrs: Record<string, unknown> = {};
        visible = true;
        opacity = 1;
        parent = null;
        set = vi.fn((next: Record<string, unknown>) => {
            Object.assign(this.attrs, next);
            if (typeof next.visible === "boolean") this.visible = next.visible;
        });
        remove = vi.fn();
        constructor(init?: Record<string, unknown>) {
            if (init) Object.assign(this.attrs, init);
            paths.push(this);
        }
    }

    class MockRect {
        attrs: Record<string, unknown> = {};
        visible = false;
        set = vi.fn((next: Record<string, unknown>) => {
            Object.assign(this.attrs, next);
            if (typeof next.visible === "boolean") this.visible = next.visible;
        });
        constructor(init?: Record<string, unknown>) {
            if (init) Object.assign(this.attrs, init);
            if (typeof init?.visible === "boolean") this.visible = init.visible;
            rects.push(this);
        }
    }

    class MockText {
        attrs: Record<string, unknown> = {};
        visible = true;
        set = vi.fn((next: Record<string, unknown>) => {
            Object.assign(this.attrs, next);
            if (typeof next.visible === "boolean") this.visible = next.visible;
        });
        constructor(init?: Record<string, unknown>) {
            if (init) Object.assign(this.attrs, init);
            texts.push(this);
        }
    }

    return { paths, groups, rects, texts, leafers, MockLeafer, MockGroup, MockPath, MockRect, MockText };
});

vi.mock("leafer-ui", () => ({
    Leafer: leaferMocks.MockLeafer,
    Group: leaferMocks.MockGroup,
    Path: leaferMocks.MockPath,
    Rect: leaferMocks.MockRect,
    Text: leaferMocks.MockText,
}));

import { CanvasLeaferGraphicsLayer } from "./canvas-leafer-graphics-layer";
import { buildCanvasConnectionPathD, type CanvasConnectionStyle } from "@/features/canvas/lib/canvas-connection-geometry";
import { applyCanvasAlignmentGuides, applyCanvasNodeDragPreview } from "@/features/canvas/viewport/live";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type ViewportTransform } from "@/shared/types/canvas";

function makeNode(id: string, x: number, y: number): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Text,
        title: id,
        position: { x, y },
        width: 240,
        height: 160,
        metadata: { content: "" },
    };
}

describe("CanvasLeaferGraphicsLayer", () => {
    beforeEach(() => {
        leaferMocks.paths.length = 0;
        leaferMocks.groups.length = 0;
        leaferMocks.rects.length = 0;
        leaferMocks.texts.length = 0;
        leaferMocks.leafers.length = 0;
    });

    test("首屏创建 underlay 并首次 resize 后立即重建已有项目的静态连线", () => {
        const from = makeNode("n1", 0, 0);
        const to = makeNode("n2", 420, 120);
        const connections: CanvasConnection[] = [{ id: "conn-1", fromNodeId: "n1", toNodeId: "n2" }];
        const nodeById = new Map<string, CanvasNodeData>([
            ["n1", from],
            ["n2", to],
        ]);
        const selectedNodeIds = new Set<string>();
        const viewport = { x: 0, y: 0, k: 1 };
        const theme = canvasThemes.light;

        function Harness() {
            const containerRef = useRef<HTMLDivElement | null>(null);
            return (
                <div ref={containerRef} style={{ width: 800, height: 600 }}>
                    <CanvasLeaferGraphicsLayer
                        containerRef={containerRef}
                        viewport={viewport}
                        theme={theme}
                        connections={connections}
                        nodeById={nodeById}
                        selectionBox={null}
                        selectedNodeIds={selectedNodeIds}
                    />
                </div>
            );
        }

        const { unmount } = render(<Harness />);
        expect(leaferMocks.leafers).toHaveLength(2);
        expect(leaferMocks.leafers[0]?.resize).toHaveBeenCalled();
        const connectionPaths = leaferMocks.paths.filter((item) => typeof item.attrs.path === "string" && item.attrs.path.length > 0);
        expect(connectionPaths).toHaveLength(1);
        expect(connectionPaths[0]?.attrs.stroke).toBe(theme.node.muted);
        unmount();
    });

    test("切换 connectionStyle 与 reconnectingConnectionId 时 Leafer 连线瞬间同步重绘且不产生双影", () => {
        const from = makeNode("n1", 0, 0);
        const to = makeNode("n2", 420, 120);
        const connections: CanvasConnection[] = [{ id: "conn-1", fromNodeId: "n1", toNodeId: "n2" }];
        const nodeById = new Map<string, CanvasNodeData>([
            ["n1", from],
            ["n2", to],
        ]);
        const selectedNodeIds = new Set<string>();
        const viewport = { x: 0, y: 0, k: 1 };
        const theme = canvasThemes.light;

        function Harness({
            connectionStyle,
            reconnectingConnectionId = null,
        }: {
            connectionStyle: CanvasConnectionStyle;
            reconnectingConnectionId?: string | null;
        }) {
            const containerRef = useRef<HTMLDivElement | null>(null);
            return (
                <div ref={containerRef} style={{ width: 800, height: 600 }}>
                    <CanvasLeaferGraphicsLayer
                        containerRef={containerRef}
                        viewport={viewport}
                        theme={theme}
                        connections={connections}
                        connectionStyle={connectionStyle}
                        reconnectingConnectionId={reconnectingConnectionId}
                        nodeById={nodeById}
                        selectionBox={null}
                        selectedNodeIds={selectedNodeIds}
                    />
                </div>
            );
        }

        const startX = from.position.x + from.width;
        const startY = from.position.y + from.height / 2;
        const endX = to.position.x;
        const endY = to.position.y + to.height / 2;

        const { rerender, unmount } = render(<Harness connectionStyle="bezier" />);
        const connectionPath = leaferMocks.paths.find((item) => typeof item.attrs.path === "string" && item.attrs.path.length > 0);
        expect(connectionPath?.attrs.path).toBe(buildCanvasConnectionPathD(startX, startY, endX, endY, "bezier"));
        expect(connectionPath?.attrs.visible).toBe(true);
        expect(connectionPath?.attrs.opacity).toBe(0.82);

        rerender(<Harness connectionStyle="step" />);
        expect(connectionPath?.attrs.path).toBe(buildCanvasConnectionPathD(startX, startY, endX, endY, "step"));

        rerender(<Harness connectionStyle="straight" />);
        expect(connectionPath?.attrs.path).toBe(buildCanvasConnectionPathD(startX, startY, endX, endY, "straight"));

        rerender(<Harness connectionStyle="straight" reconnectingConnectionId="conn-1" />);
        expect(connectionPath?.attrs.visible).toBe(false);
        expect(connectionPath?.attrs.opacity).toBe(0);

        rerender(<Harness connectionStyle="straight" reconnectingConnectionId={null} />);
        expect(connectionPath?.attrs.visible).toBe(true);
        expect(connectionPath?.attrs.opacity).toBe(0.82);
        unmount();
    });

    test("绘制洋红精准区间对齐线、端点小叉与恒定屏幕字号间距胶囊池（支持 1/scale 反缩放与对象池复用）", () => {
        const nodeById = new Map<string, CanvasNodeData>();
        const selectedNodeIds = new Set<string>();
        const theme = canvasThemes.light;
        let containerEl: HTMLDivElement | null = null;

        function Harness({ viewport }: { viewport: ViewportTransform }) {
            const containerRef = useRef<HTMLDivElement | null>(null);
            return (
                <div
                    ref={(el) => {
                        containerRef.current = el;
                        containerEl = el;
                    }}
                    style={{ width: 800, height: 600 }}
                >
                    <CanvasLeaferGraphicsLayer
                        containerRef={containerRef}
                        viewport={viewport}
                        theme={theme}
                        connections={[]}
                        nodeById={nodeById}
                        selectionBox={null}
                        selectedNodeIds={selectedNodeIds}
                    />
                </div>
            );
        }

        const { rerender, unmount } = render(<Harness viewport={{ x: 0, y: 0, k: 0.5 }} />);
        expect(containerEl).not.toBeNull();

        // 1. 推送 1 条精准区间对齐线（带 2 个接触锚点）与 2 个等距间隙
        act(() => {
            applyCanvasAlignmentGuides(containerEl, {
                lines: [
                    {
                        orientation: "vertical",
                        position: 200,
                        start: 100,
                        end: 360,
                        anchors: [
                            { x: 200, y: 100 },
                            { x: 200, y: 360 },
                        ],
                    },
                ],
                spacings: [
                    { orientation: "horizontal", start: 100, end: 140, cross: 50, gap: 40, bandStart: 0, bandEnd: 100 },
                    { orientation: "horizontal", start: 240, end: 280, cross: 50, gap: 40, bandStart: 0, bandEnd: 100 },
                ],
            });
        });

        // scale = 0.5 => invScale = 2, arm = 6, cap = 8
        const alignmentPath = leaferMocks.paths[0];
        const spacingPath = leaferMocks.paths[1];
        expect(alignmentPath?.attrs.visible).toBe(true);
        expect(alignmentPath?.attrs.stroke).toBe("#ec4899");
        expect(alignmentPath?.attrs.strokeWidth).toBe(2);
        expect(alignmentPath?.attrs.path).toContain("M 200 100 L 200 360");
        // 锚点 (200, 100) 的小叉斜线（arm = 3 / 0.5 = 6）
        expect(alignmentPath?.attrs.path).toContain("M 194 94 L 206 106");
        expect(alignmentPath?.attrs.path).toContain("M 194 106 L 206 94");

        expect(spacingPath?.attrs.visible).toBe(true);
        expect(spacingPath?.attrs.stroke).toBe("#ec4899");
        expect(spacingPath?.attrs.path).toContain("M 100 50 L 140 50");
        expect(spacingPath?.attrs.path).toContain("M 100 42 L 100 58"); // 工字端帽 cap = 4 / 0.5 = 8

        // 校验洋红胶囊池创建 2 个，且反缩放 scaleX/scaleY = 1 / 0.5 = 2，内部字号恒定 11px
        expect(leaferMocks.texts).toHaveLength(2);
        expect(leaferMocks.texts[0]?.attrs.text).toBe("40");
        expect(leaferMocks.texts[0]?.attrs.fontSize).toBe(11);
        expect(leaferMocks.texts[0]?.attrs.fontWeight).toBe("bold");
        expect(leaferMocks.texts[0]?.attrs.fill).toBe("#ffffff");

        const badgeGroups = leaferMocks.groups.filter((g) => g.children.some((c) => leaferMocks.texts.includes(c as never)));
        expect(badgeGroups).toHaveLength(2);
        expect(badgeGroups[0]?.attrs).toMatchObject({ visible: true, x: 120, y: 50, scaleX: 2, scaleY: 2 });
        expect(badgeGroups[1]?.attrs).toMatchObject({ visible: true, x: 260, y: 50, scaleX: 2, scaleY: 2 });

        // 2. 视口缩放到 scale = 2 时，syncViewport 自动把胶囊反缩放更新为 0.5、线宽更新为 0.5，且不新建池对象
        rerender(<Harness viewport={{ x: 0, y: 0, k: 2 }} />);
        expect(leaferMocks.texts).toHaveLength(2);
        expect(alignmentPath?.attrs.strokeWidth).toBe(0.5);
        expect(badgeGroups[0]?.attrs).toMatchObject({ visible: true, scaleX: 0.5, scaleY: 0.5 });

        // 3. 减少到 1 个间隙时复用池对象，第 2 个胶囊置为 visible: false，零重建
        act(() => {
            applyCanvasAlignmentGuides(containerEl, {
                lines: [],
                spacings: [{ orientation: "vertical", start: 100, end: 160, cross: 80, gap: 60 }],
            });
        });
        expect(leaferMocks.texts).toHaveLength(2);
        expect(leaferMocks.texts[0]?.attrs.text).toBe("60");
        expect(badgeGroups[0]?.attrs).toMatchObject({ visible: true, x: 80, y: 130, scaleX: 0.5, scaleY: 0.5 });
        expect(badgeGroups[1]?.attrs.visible).toBe(false);

        // 4. dragPreview === null 时兜底清空残留对齐覆盖层
        act(() => {
            applyCanvasNodeDragPreview(containerEl, null);
        });
        expect(alignmentPath?.attrs.visible).toBe(false);
        expect(spacingPath?.attrs.visible).toBe(false);
        expect(badgeGroups[0]?.attrs.visible).toBe(false);

        unmount();
    });
});
