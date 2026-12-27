// @vitest-environment jsdom
import { render } from "@testing-library/react";
import { useRef } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";

const leaferMocks = vi.hoisted(() => {
    const paths: Array<{ set: ReturnType<typeof vi.fn>; remove: ReturnType<typeof vi.fn>; attrs: Record<string, unknown> }> = [];
    const groups: Array<{ children: unknown[]; add: ReturnType<typeof vi.fn>; set: ReturnType<typeof vi.fn> }> = [];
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
        add = vi.fn((child: unknown) => {
            this.children.push(child);
        });
        set = vi.fn();
        constructor() {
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
        });
        remove = vi.fn();
        constructor() {
            paths.push(this);
        }
    }

    class MockRect {
        visible = false;
        set = vi.fn();
    }

    return { paths, groups, leafers, MockLeafer, MockGroup, MockPath, MockRect };
});

vi.mock("leafer-ui", () => ({
    Leafer: leaferMocks.MockLeafer,
    Group: leaferMocks.MockGroup,
    Path: leaferMocks.MockPath,
    Rect: leaferMocks.MockRect,
}));

import { CanvasLeaferGraphicsLayer } from "./canvas-leafer-graphics-layer";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";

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
        // underlay + overlay 各创建一个 Leafer，且 underlay connections Group 已添加连线 Path
        expect(leaferMocks.leafers).toHaveLength(2);
        expect(leaferMocks.leafers[0]?.resize).toHaveBeenCalled();
        const connectionPaths = leaferMocks.paths.filter((item) => typeof item.attrs.path === "string" && item.attrs.path.length > 0);
        expect(connectionPaths).toHaveLength(1);
        expect(connectionPaths[0]?.attrs.stroke).toBe(theme.node.muted);
        unmount();
    });
});
