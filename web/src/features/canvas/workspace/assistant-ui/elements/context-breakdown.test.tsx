import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";

import { ContextBreakdown } from "./context-breakdown";

afterEach(() => cleanup());

const segments = [
    { label: "系统提示词", tint: "bg-violet-500/70" },
    { label: "技能", tint: "bg-sky-500/70" },
    { label: "工具定义", tint: "bg-emerald-500/70" },
    { label: "对话与工具结果", tint: "bg-amber-500/70" },
    { label: "画布与引用素材", tint: "bg-blue-500/70" },
    { label: "长期记忆与偏好", tint: "bg-pink-500/70" },
    { label: "其他", tint: "bg-muted-foreground/45" },
].map((item, index) => ({
    ...item,
    tokens: (index + 1) * 100,
}));

test("七类同屏展示、读屏 meter 与剩余预算", () => {
    const { container } = render(<ContextBreakdown segments={segments} tokens={2800} limit={106496} note="总量为模型上报，分类为估算" />);
    expect(screen.getAllByRole("meter")).toHaveLength(7);
    for (const segment of segments) {
        expect(screen.getByText(segment.label)).toBeTruthy();
    }
    expect(screen.getByRole("meter", { name: `${segments[0]!.label}占输入预算比例` }).getAttribute("aria-valuetext")).toBe("100 / 106,496");
    expect(container.textContent).toContain("2,800 / 106,496");
    expect(container.textContent).toContain("103,696");
    expect(container.textContent).toContain("总量为模型上报，分类为估算");
});

test("无预算只展示数值，真实零显示 0，无明细显示分类暂不可用", () => {
    const noLimit = render(<ContextBreakdown segments={segments} tokens={500} />);
    expect(noLimit.container.textContent).toContain("500");
    expect(screen.queryAllByRole("meter")).toHaveLength(0);

    cleanup();
    const zero = render(<ContextBreakdown segments={[]} tokens={0} limit={1000} />);
    expect(zero.container.textContent).toContain("0 / 1,000");
    expect(screen.queryAllByRole("meter")).toHaveLength(0);

    cleanup();
    const noBreakdown = render(<ContextBreakdown segments={[]} tokens={800} limit={1000} statusText="分类暂不可用" />);
    expect(noBreakdown.container.textContent).toContain("分类暂不可用");
    const fallbackMeter = screen.getByRole("meter", { name: "总上下文占输入预算比例" });
    expect(fallbackMeter.getAttribute("aria-valuenow")).toBe("80");
    expect(fallbackMeter.getAttribute("style")).toContain("width: 80%");

    cleanup();
    const highPressureNoBreakdown = render(<ContextBreakdown segments={[]} tokens={960} limit={1000} statusText="分类暂不可用" />);
    expect(highPressureNoBreakdown.container.textContent).toContain("分类暂不可用");
    expect(screen.getByRole("meter", { name: "总上下文占输入预算比例" }).className).toContain("bg-amber-500/75");

    cleanup();
    const empty = render(<ContextBreakdown segments={[]} statusText="暂未获取用量" />);
    expect(empty.container.textContent).toContain("暂未获取用量");
});

test("超预算显示超出量，剩余最低为零且图形比例封顶", () => {
    const { container } = render(<ContextBreakdown segments={[{ label: "对话与工具结果", tokens: 1200, tint: "bg-amber-500/70" }]} tokens={1200} limit={1000} />);
    expect(container.textContent).toContain("1,200 / 1,000");
    expect(container.textContent).toContain("已超出输入预算 200");
    expect(container.textContent).toContain("0");
    const meter = screen.getByRole("meter", { name: /对话与工具结果/ });
    expect(meter.getAttribute("aria-valuenow")).toBe("100");
    expect(meter.getAttribute("style")).toContain("width: 100%");
});
