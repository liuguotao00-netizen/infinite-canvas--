import { Flex, Tooltip } from "antd";
import { CircleHelp } from "lucide-react";

/** 网关策略表单共用的带悬浮说明标签组件。 */
export function GatewayFieldLabel({ title, tip }: { title: string; tip: string }) {
    return (
        <Flex align="center" gap={6}>
            <span>{title}</span>
            <Tooltip title={tip}>
                <CircleHelp size={14} className="cursor-help font-normal text-zinc-400" aria-label={`${title}说明`} />
            </Tooltip>
        </Flex>
    );
}
