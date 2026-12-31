// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const fetchKnowledgeStylePresetsMock = vi.fn();
const addPresetsMock = vi.fn();

vi.mock("@/shared/api/knowledge", () => ({
    fetchKnowledgeStylePresets: () => fetchKnowledgeStylePresetsMock(),
}));

vi.mock("@/shared/stores/use-knowledge-store", () => ({
    useKnowledgeStore: (selector: (state: { addPresets: typeof addPresetsMock }) => unknown) =>
        selector({ addPresets: addPresetsMock }),
}));

vi.mock("@/shared/stores/use-theme-store", () => ({
    useThemeStore: (selector: (state: { theme: "light" }) => unknown) => selector({ theme: "light" }),
}));

import type { KnowledgeStylePreset } from "@/shared/types/knowledge";
import {
    buildEcommerceBriefPrompt,
    parseStylePaletteHexes,
} from "@/features/canvas/lib/ecommerce-brief-compiler";
import { CanvasEcommerceBriefPopover } from "./canvas-ecommerce-brief-popover";

const SAMPLE_STYLES: KnowledgeStylePreset[] = [
    {
        key: "quiet-healing",
        group: "静谧治愈",
        label: "安静治愈",
        palette: ["雾白 #F4F1EC", "燕麦 #D9CBB4", "鼠尾草绿 #A3B18A"],
        summary: "晨光窗边亚麻柔光。",
        entryId: "e-1",
    },
    {
        key: "electro-cyber",
        group: "电音燃动",
        label: "电音赛博",
        palette: ["午夜黑 #0B0B12", "霓虹紫 #8B5CF6", "电光青 #22D3EE"],
        summary: "暗场反光与霓虹轮廓光。",
        entryId: "e-2",
    },
    {
        key: "no-hex-style",
        group: "都市质感",
        label: "无色值降级测试",
        palette: ["暖白", "雾灰"],
        summary: "测试无 HEX 色板安全降级。",
        entryId: "e-3",
    },
];

describe("CanvasEcommerceBriefPopover（方案 E 极致原生流）", () => {
    beforeEach(() => {
        vi.clearAllMocks();
    });

    afterEach(cleanup);

    it("parseStylePaletteHexes 正确提取 3 个 HEX 色值并在缺色时安全降级", () => {
        expect(parseStylePaletteHexes(["雾白 #f4f1ec", "燕麦 #D9CBB4", "鼠尾草绿 #A3B18A"])).toEqual([
            "#F4F1EC",
            "#D9CBB4",
            "#A3B18A",
        ]);
        expect(parseStylePaletteHexes(["仅名称无色值"])).toEqual(["#94A3B8", "#CBD5E1", "#E2E8F0"]);
        expect(parseStylePaletteHexes(undefined)).toEqual(["#94A3B8", "#CBD5E1", "#E2E8F0"]);
    });

    it("打开时懒加载风格目录、支持顶部词槽下拉与三联叠球色票，发送详情长图企划自动切换 ecommerce_detail 并附带参考图", async () => {
        fetchKnowledgeStylePresetsMock.mockResolvedValue(SAMPLE_STYLES);
        const onSubmitBrief = vi.fn();

        render(
            <CanvasEcommerceBriefPopover
                projectId="proj-1"
                selectedImageReferences={[
                    {
                        id: "node-img-1",
                        nodeId: "node-img-1",
                        kind: "image",
                        label: "图1",
                        title: "防晒帽实拍",
                        previewUrl: "https://example.com/hat.png",
                        active: true,
                    },
                ]}
                onSubmitBrief={onSubmitBrief}
            />,
        );

        // 未打开时不触发接口请求
        expect(fetchKnowledgeStylePresetsMock).not.toHaveBeenCalled();

        // 打开浮层触发懒加载
        fireEvent.click(screen.getByRole("button", { name: "风格企划" }));
        expect(fetchKnowledgeStylePresetsMock).toHaveBeenCalledTimes(1);

        await waitFor(() => {
            expect(screen.getByRole("option", { name: "电音赛博" })).toBeTruthy();
        });

        // 已选参考图以紧凑叠放缩略图呈现
        expect(screen.getByAltText("防晒帽实拍")).toBeTruthy();

        // 验证三联叠球色票从 palette 正确解析
        const cyberOption = screen.getByRole("option", { name: "电音赛博" });
        const hexes = Array.from(cyberOption.querySelectorAll("[data-swatch-hex]")).map((el) =>
            el.getAttribute("data-swatch-hex"),
        );
        expect(hexes).toEqual(["#0B0B12", "#8B5CF6", "#22D3EE"]);

        // 按分组筛选
        fireEvent.click(screen.getByRole("tab", { name: "电音燃动" }));
        expect(screen.getByRole("option", { name: "电音赛博" })).toBeTruthy();
        expect(screen.queryByRole("option", { name: "安静治愈" })).toBeNull();

        // 顶部 3 枚词槽下拉选择：小红书 / 详情长图 / 6 张
        fireEvent.click(screen.getByRole("button", { name: "选择目标平台" }));
        fireEvent.click(within(screen.getByRole("listbox", { name: "选择目标平台" })).getByRole("option", { name: "小红书" }));

        fireEvent.click(screen.getByRole("button", { name: "选择出图类型" }));
        fireEvent.click(within(screen.getByRole("listbox", { name: "选择出图类型" })).getByRole("option", { name: "详情长图" }));

        fireEvent.click(screen.getByRole("button", { name: "选择生成张数" }));
        fireEvent.click(within(screen.getByRole("listbox", { name: "选择生成张数" })).getByRole("option", { name: "6 张" }));

        fireEvent.click(screen.getByRole("option", { name: "电音赛博" }));
        fireEvent.change(screen.getByLabelText("补充企划说明"), { target: { value: "冰丝防晒帽夏季上新" } });

        fireEvent.click(screen.getByRole("button", { name: "发送企划" }));

        expect(addPresetsMock).toHaveBeenCalledWith("proj-1", ["ecommerce_detail"]);
        expect(onSubmitBrief).toHaveBeenCalledTimes(1);
        const [prompt, refIds] = onSubmitBrief.mock.calls[0]!;
        expect(refIds).toEqual(["node-img-1"]);
        expect(prompt).toContain("小红书");
        expect(prompt).toContain("详情长图");
        expect(prompt).toContain("6 张");
        expect(prompt).toContain("电音赛博");
        expect(prompt).toContain("霓虹紫 #8B5CF6");
        expect(prompt).toContain("knowledge_search");
        expect(prompt).toContain("canvas_inspect_image");
        expect(prompt).toContain("交互表单");
        expect(prompt).toContain("审批");
        expect(prompt).toContain("冰丝防晒帽夏季上新");
    });

    it("接口失败时安全降级到 20 套兜底默认风格，支持回车直发并切换 ecommerce_main", async () => {
        fetchKnowledgeStylePresetsMock.mockRejectedValue(new Error("offline"));
        const onSubmitBrief = vi.fn();

        render(
            <CanvasEcommerceBriefPopover
                projectId="proj-2"
                selectedImageReferences={[]}
                onSubmitBrief={onSubmitBrief}
            />,
        );

        fireEvent.click(screen.getByRole("button", { name: "风格企划" }));

        await waitFor(() => {
            expect(fetchKnowledgeStylePresetsMock).toHaveBeenCalledTimes(1);
        });

        expect(screen.getByLabelText(/当前未选中参考图/)).toBeTruthy();
        expect(within(screen.getByRole("listbox", { name: "商业视觉风格色板" })).getAllByRole("option")).toHaveLength(20);

        fireEvent.click(screen.getByRole("button", { name: "选择出图类型" }));
        fireEvent.click(within(screen.getByRole("listbox", { name: "选择出图类型" })).getByRole("option", { name: "白底图" }));

        const noteInput = screen.getByLabelText("补充企划说明");
        fireEvent.keyDown(noteInput, { key: "Enter" });

        expect(addPresetsMock).toHaveBeenCalledWith("proj-2", ["ecommerce_main"]);
        expect(onSubmitBrief).toHaveBeenCalledTimes(1);
        const [prompt, refIds] = onSubmitBrief.mock.calls[0]!;
        expect(refIds).toEqual([]);
        expect(prompt).toContain("白底图");
        expect(prompt).toContain("暂未附带参考图");
    });

    it("buildEcommerceBriefPrompt 在默认审批模式下保持 4 步表单确认与审批把关约束", () => {
        const prompt = buildEcommerceBriefPrompt({
            platform: "京东",
            deliverableType: "主图",
            count: 3,
            style: SAMPLE_STYLES[0]!,
            selectedImages: [],
        });
        expect(prompt).toContain("1. 看图与查规范");
        expect(prompt).toContain("2. 锁定风格体系");
        expect(prompt).toContain("3. 交互表单确认真实卖点");
        expect(prompt).toContain("4. 审批后批量生成");
    });

    it("直通已绑定商品卡与角色卡结构化事实，并在 auto 权限模式下按卡片完备度自适应一气呵成流", async () => {
        fetchKnowledgeStylePresetsMock.mockResolvedValue(SAMPLE_STYLES);
        const onSubmitBrief = vi.fn();

        render(
            <CanvasEcommerceBriefPopover
                projectId="proj-auto"
                permissionMode="auto"
                selectedProductCards={[
                    {
                        nodeId: "prod-cup-1",
                        name: "磨砂保温杯",
                        activeImageCount: 3,
                        previewUrl: "https://example.com/cup-front.png",
                        visualAnchor: "雾霾蓝圆柱磨砂杯身，顶部亮银密封环",
                        verifiedSpecs: "316不锈钢内胆 · 450ml",
                        sellingPoints: ["6小时长效保温", "360度倒置防漏"],
                        avoidClaims: "禁止宣称医疗保健功效",
                    },
                ]}
                selectedCharacterCards={[
                    {
                        nodeId: "char-model-1",
                        name: "都市通勤女主林夏",
                        activeImageCount: 1,
                        role: "品牌模特",
                        outfitLabel: "米白风衣",
                        appearance: "齐肩黑发，清新自然",
                        consistencyLock: "保持清透通勤妆容一致",
                    },
                ]}
                selectedImageReferences={[]}
                onSubmitBrief={onSubmitBrief}
            />,
        );

        fireEvent.click(screen.getByRole("button", { name: "风格企划" }));
        await waitFor(() => {
            expect(screen.getByRole("option", { name: "安静治愈" })).toBeTruthy();
        });

        fireEvent.click(screen.getByRole("button", { name: "发送企划" }));
        expect(addPresetsMock).toHaveBeenCalledWith("proj-auto", ["ecommerce_main"]);
        expect(onSubmitBrief).toHaveBeenCalledTimes(1);
        const [autoCompletePrompt, refIds] = onSubmitBrief.mock.calls[0]!;
        expect(refIds).toEqual(["prod-cup-1", "char-model-1"]);
        expect(autoCompletePrompt).toContain("绑定商品卡：「磨砂保温杯」（节点 ID: prod-cup-1，已激活参考图 3 张）");
        expect(autoCompletePrompt).toContain("外观视觉锚点：雾霾蓝圆柱磨砂杯身，顶部亮银密封环");
        expect(autoCompletePrompt).toContain("已核对规格：316不锈钢内胆 · 450ml");
        expect(autoCompletePrompt).toContain("核心卖点：6小时长效保温；360度倒置防漏");
        expect(autoCompletePrompt).toContain("禁编造约束：禁止宣称医疗保健功效");
        expect(autoCompletePrompt).toContain("绑定模特/角色卡：「都市通勤女主林夏」（节点 ID: char-model-1，已激活参考图 1 张，当前造型：米白风衣）");
        expect(autoCompletePrompt).toContain("无需再弹重复的卖点询问表单打断流程");
        expect(autoCompletePrompt).toContain("generate_media_batch");
        expect(autoCompletePrompt).toContain("items");
        expect(autoCompletePrompt).toContain("groupTitle");
        expect(autoCompletePrompt).toContain("canvas_inspect_image");

        // auto 模式下但商品卡尚无卖点/规格时：仅 1 次 present_choices 确认后直通 generate_media_batch，不要求二次输入“开始生成”
        const autoDraftPrompt = buildEcommerceBriefPrompt({
            platform: "抖音",
            deliverableType: "主图 + 卖点套图",
            count: 4,
            style: SAMPLE_STYLES[0]!,
            selectedImages: [],
            selectedProductCards: [
                {
                    nodeId: "prod-draft",
                    name: "新品草稿",
                    activeImageCount: 0,
                    sellingPoints: [],
                },
            ],
            permissionMode: "auto",
        });
        expect(autoDraftPrompt).toContain("绑定商品卡：「新品草稿」（节点 ID: prod-draft，已激活参考图 0 张）");
        expect(autoDraftPrompt).toContain("present_choices");
        expect(autoDraftPrompt).toContain("generate_media_batch");
        expect(autoDraftPrompt).toContain("绝不再停下来要求我二次输入“开始生成”");
    });
});
