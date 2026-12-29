import { describe, expect, it } from "vitest";

import { CanvasNodeType, type CanvasGroupAccentColor, type CanvasNodeData } from "@/shared/types/canvas";
import {
    CANVAS_GROUP_ACCENT_ORDER,
    CANVAS_GROUP_ACCENT_STYLES,
    CANVAS_GROUP_FOLDER_STYLE_ORDER,
    GROUP_COLLAPSED_HEIGHT,
    GROUP_PADDING,
    changeGroupFolderStyleNodes,
    extractGroupFolderCoverNodes,
    getCanvasHiddenNodeIds,
    getGroupChildCount,
    getHiddenNodeIdsByCollapsedGroups,
    isNodeInsideAnyGroup,
    moveGroupWithChildren,
    resolveCanvasGroupAccentPalette,
    toggleGroupCollapsedNodes,
} from "./canvas-group";

function makeGroup(id: string, x: number, y: number, width = 600, height = 420, metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Group,
        title: `组 ${id}`,
        position: { x, y },
        width,
        height,
        metadata,
    };
}

function makeChild(id: string, groupId: string | undefined, x: number, y: number, width = 200, height = 140, locked = false): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: `节点 ${id}`,
        position: { x, y },
        width,
        height,
        metadata: {
            ...(groupId ? { groupId } : {}),
            ...(locked ? { locked: true } : {}),
        },
    };
}

describe("canvas-group 折叠、7 色语义背板与随组平移", () => {
    it("CANVAS_GROUP_ACCENT_STYLES 包含完整 7 色浅/深色语义配色", () => {
        const expectedColors: CanvasGroupAccentColor[] = ["blue", "green", "violet", "amber", "rose", "teal", "slate"];
        expect(CANVAS_GROUP_ACCENT_ORDER).toEqual(expectedColors);
        for (const color of expectedColors) {
            const style = CANVAS_GROUP_ACCENT_STYLES[color];
            expect(style).toBeDefined();
            expect(style.label.length).toBeGreaterThan(0);
            expect(style.dot).toMatch(/^#/);
            expect(resolveCanvasGroupAccentPalette(color, "light")).toEqual(style.light);
            expect(resolveCanvasGroupAccentPalette(color, "dark")).toEqual(style.dark);
        }
        expect(resolveCanvasGroupAccentPalette(undefined, "light")).toBeNull();
    });

    it("getHiddenNodeIdsByCollapsedGroups 仅返回已折叠分组的子节点 ID", () => {
        const g1 = makeGroup("g1", 0, 0, 600, GROUP_COLLAPSED_HEIGHT, { collapsed: true, expandedHeight: 400 });
        const g2 = makeGroup("g2", 800, 0, 600, 400, { collapsed: false });
        const c1 = makeChild("c1", "g1", 40, 60);
        const c2 = makeChild("c2", "g1", 280, 120);
        const c3 = makeChild("c3", "g2", 840, 60);
        const loose = makeChild("loose", undefined, 1600, 100);

        const hidden = getHiddenNodeIdsByCollapsedGroups([g1, g2, c1, c2, c3, loose]);
        expect([...hidden].sort()).toEqual(["c1", "c2"]);
        expect(hidden.has("g1")).toBe(false);
        expect(hidden.has("c3")).toBe(false);
        expect(hidden.has("loose")).toBe(false);
    });

    it("getGroupChildCount 准确统计分组内子节点数且不含组自身", () => {
        const g1 = makeGroup("g1", 0, 0);
        const c1 = makeChild("c1", "g1", 24, 48);
        const c2 = makeChild("c2", "g1", 260, 48);
        const c3 = makeChild("c3", "g1", 24, 220);
        const other = makeChild("other", "g2", 900, 48);

        expect(getGroupChildCount([g1, c1, c2, c3, other], "g1")).toBe(3);
        expect(getGroupChildCount([g1, c1, c2, c3, other], "g2")).toBe(1);
        expect(getGroupChildCount([g1, c1, c2, c3, other], "missing")).toBe(0);
    });

    it("toggleGroupCollapsedNodes 默认折叠为 184 视觉文件夹并保存 expandedHeight，切至 compact 收起为 56，展开精准恢复高度", () => {
        const g1 = makeGroup("g1", 100, 100, 640, 420);
        const c1 = makeChild("c1", "g1", 130, 160, 200, 140);
        const c2 = makeChild("c2", "g1", 360, 220, 200, 160);
        const initial = [g1, c1, c2];

        const collapsed = toggleGroupCollapsedNodes(initial, "g1");
        const collapsedGroup = collapsed.find((n) => n.id === "g1")!;
        expect(collapsedGroup.height).toBe(184);
        expect(GROUP_COLLAPSED_HEIGHT).toBe(56);
        expect(collapsedGroup.metadata?.collapsed).toBe(true);
        expect(collapsedGroup.metadata?.expandedHeight).toBe(420);
        // 绝不修改或删除任何子节点引用
        expect(collapsed.find((n) => n.id === "c1")).toBe(c1);
        expect(collapsed.find((n) => n.id === "c2")).toBe(c2);

        // 切换折叠态外观为 compact 时自动收起到 56px，切回 stacked 时恢复 184px
        const compactCollapsed = changeGroupFolderStyleNodes(collapsed, "g1", "compact");
        expect(compactCollapsed.find((n) => n.id === "g1")?.height).toBe(56);
        const stackedCollapsed = changeGroupFolderStyleNodes(compactCollapsed, "g1", "stacked");
        expect(stackedCollapsed.find((n) => n.id === "g1")?.height).toBe(184);
        expect(CANVAS_GROUP_FOLDER_STYLE_ORDER).toHaveLength(6);

        const expanded = toggleGroupCollapsedNodes(stackedCollapsed, "g1");
        const expandedGroup = expanded.find((n) => n.id === "g1")!;
        expect(expandedGroup.height).toBe(420);
        expect(expandedGroup.metadata?.collapsed).toBe(false);
        expect(expanded.find((n) => n.id === "c1")).toBe(c1);
        expect(expanded.find((n) => n.id === "c2")).toBe(c2);
    });

    it("extractGroupFolderCoverNodes 提取最多 4 张组内视觉媒体封面节点并跳过文本节点", () => {
        const textNode: CanvasNodeData = {
            id: "t1",
            type: CanvasNodeType.Text,
            title: "脚本文本",
            position: { x: 0, y: 0 },
            width: 200,
            height: 120,
            metadata: { content: "纯文本" },
        };
        const images = Array.from({ length: 5 }, (_, idx) => ({
            id: `img-${idx}`,
            type: CanvasNodeType.Image,
            title: `图 ${idx}`,
            position: { x: 0, y: 0 },
            width: 200,
            height: 200,
            metadata: { content: `https://cdn.example/${idx}.png` },
        }));
        const covers = extractGroupFolderCoverNodes([textNode, ...images]);
        expect(covers.map((item) => item.id)).toEqual(["img-0", "img-1", "img-2", "img-3"]);
    });

    it("toggleGroupCollapsedNodes 展开时若缺失 expandedHeight 则按子节点边界重算高度", () => {
        const g1 = makeGroup("g1", 100, 100, 640, GROUP_COLLAPSED_HEIGHT, { collapsed: true });
        const c1 = makeChild("c1", "g1", 130, 160, 200, 140);
        const c2 = makeChild("c2", "g1", 360, 280, 200, 180); // bottom = 460
        const expanded = toggleGroupCollapsedNodes([g1, c1, c2], "g1");
        const expandedGroup = expanded.find((n) => n.id === "g1")!;
        expect(expandedGroup.metadata?.collapsed).toBe(false);
        // 460 - 100 + GROUP_PADDING(24) = 384
        expect(expandedGroup.height).toBe(460 - 100 + GROUP_PADDING);
    });

    it("moveGroupWithChildren 拖动已折叠分组时隐藏子节点同步平移，展开后相对位置 100% 不偏移", () => {
        const g1 = makeGroup("g1", 100, 100, 640, 420);
        const c1 = makeChild("c1", "g1", 140, 180);
        const c2 = makeChild("c2", "g1", 400, 260);
        const outside = makeChild("outside", undefined, 900, 100);
        const rel1 = { dx: c1.position.x - g1.position.x, dy: c1.position.y - g1.position.y };
        const rel2 = { dx: c2.position.x - g1.position.x, dy: c2.position.y - g1.position.y };

        const collapsed = toggleGroupCollapsedNodes([g1, c1, c2, outside], "g1");
        const moved = moveGroupWithChildren(collapsed, "g1", 250, -40);
        const expanded = toggleGroupCollapsedNodes(moved, "g1");

        const finalG1 = expanded.find((n) => n.id === "g1")!;
        const finalC1 = expanded.find((n) => n.id === "c1")!;
        const finalC2 = expanded.find((n) => n.id === "c2")!;
        const finalOutside = expanded.find((n) => n.id === "outside")!;

        expect(finalG1.position).toEqual({ x: 350, y: 60 });
        expect(finalG1.height).toBe(420);
        expect(finalC1.position).toEqual({ x: finalG1.position.x + rel1.dx, y: finalG1.position.y + rel1.dy });
        expect(finalC2.position).toEqual({ x: finalG1.position.x + rel2.dx, y: finalG1.position.y + rel2.dy });
        expect(finalOutside.position).toEqual({ x: 900, y: 100 });
    });

    it("getCanvasHiddenNodeIds 单一权威合并折叠分组子节点与折叠批次子节点，且 isNodeInsideAnyGroup 识别折叠分组归属", () => {
        const collapsedGroup = makeGroup("g-collapsed", 0, 0, 600, GROUP_COLLAPSED_HEIGHT, { collapsed: true, expandedHeight: 400 });
        const expandedGroup = makeGroup("g-expanded", 800, 0, 600, 400, { collapsed: false });
        const groupChild = makeChild("gc-1", "g-collapsed", 40, 260); // 几何超出折叠高度 56，但仍归属折叠分组！
        const batchRootInCollapsedGroup: CanvasNodeData = {
            ...makeChild("br-in-group", "g-collapsed", 100, 280),
            metadata: { groupId: "g-collapsed", isBatchRoot: true, imageBatchExpanded: true },
        };
        const batchChildOfCollapsedGroupRoot: CanvasNodeData = {
            ...makeChild("bc-of-group-root", undefined, 320, 280),
            metadata: { batchRootId: "br-in-group" },
        };
        const standaloneBatchRoot: CanvasNodeData = {
            ...makeChild("br-standalone", undefined, 1600, 100),
            metadata: { isBatchRoot: true, imageBatchExpanded: false },
        };
        const standaloneBatchChild: CanvasNodeData = {
            ...makeChild("bc-standalone", undefined, 1800, 100),
            metadata: { batchRootId: "br-standalone" },
        };
        const expandedChild = makeChild("ec-1", "g-expanded", 840, 100);
        const loose = makeChild("loose", undefined, 2400, 100);

        const all = [
            collapsedGroup,
            expandedGroup,
            groupChild,
            batchRootInCollapsedGroup,
            batchChildOfCollapsedGroupRoot,
            standaloneBatchRoot,
            standaloneBatchChild,
            expandedChild,
            loose,
        ];

        const hidden = getCanvasHiddenNodeIds(all);
        expect([...hidden].sort()).toEqual(["bc-of-group-root", "bc-standalone", "br-in-group", "gc-1"]);

        // 正在收起动画中的独立批次子节点暂不隐藏，但折叠分组子节点仍隐藏
        const animatingHidden = getCanvasHiddenNodeIds(all, new Set(["br-standalone"]));
        expect(animatingHidden.has("bc-standalone")).toBe(false);
        expect(animatingHidden.has("gc-1")).toBe(true);

        // isNodeInsideAnyGroup 正确识别折叠分组内的隐藏子节点，防止自动整理将其甩飞
        expect(isNodeInsideAnyGroup(groupChild, all)).toBe(true);
        expect(isNodeInsideAnyGroup(expandedChild, all)).toBe(true);
        expect(isNodeInsideAnyGroup(loose, all)).toBe(false);
        expect(isNodeInsideAnyGroup(collapsedGroup, all)).toBe(false);
    });
});
