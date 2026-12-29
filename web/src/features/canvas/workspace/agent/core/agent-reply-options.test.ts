import { describe, expect, test } from "vitest";

import { extractAgentReplyOptions } from "./agent-reply-options";

describe("extractAgentReplyOptions", () => {
    test("识别末尾编号选项并拆分标题与说明，过滤多余的回复提示行", () => {
        const md = [
            "接下来你想怎么继续？",
            "1. **保持白底主图**：只优化光影细节",
            "2. **切换户外场景**：加入草地与自然阳光",
            "3. **直接生成 9:16 竖版视频**：用于短视频投放",
            "回复数字即可。",
        ].join("\n");

        const result = extractAgentReplyOptions(md);
        expect(result).not.toBeNull();
        expect(result?.options).toHaveLength(3);
        expect(result?.options[0]).toEqual({
            marker: "1",
            title: "保持白底主图",
            detail: "只优化光影细节",
            text: "保持白底主图：只优化光影细节",
        });
        expect(result?.body).toBe("接下来你想怎么继续？");
    });

    test("支持 A/B/C 字母与同一行内联编号选项", () => {
        const inline = extractAgentReplyOptions("你可以任选一个方向：1. 电影写实；2. 赛博霓虹；3. 水彩插画");
        expect(inline?.options.map((o) => o.title)).toEqual(["电影写实", "赛博霓虹", "水彩插画"]);

        const letters = extractAgentReplyOptions("请选择风格：\nA. 极简留白\nB. 复古胶片");
        expect(letters?.options.map((o) => o.marker)).toEqual(["A", "B"]);
    });

    test("不把陈述性结果列表或代码块中的列表误判为选项", () => {
        const statement = [
            "我已完成以下调整：",
            "1. 创建了 4 张主图节点",
            "2. 补齐了参考图连线",
        ].join("\n");
        expect(extractAgentReplyOptions(statement)).toBeNull();

        const fenced = [
            "你可以参考下面的步骤：",
            "```md",
            "1. 先检查配置",
            "2. 再重启服务",
        ].join("\n");
        expect(extractAgentReplyOptions(fenced)).toBeNull();
    });
});
