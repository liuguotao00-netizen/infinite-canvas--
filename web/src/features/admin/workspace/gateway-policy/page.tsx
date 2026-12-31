import { Flex, Segmented } from "antd";
import { useSearchParams } from "react-router";

import { ChannelMonitorCard } from "./channel-monitor-card";
import { GenerationSafetyCard } from "./generation-safety-card";
import { RoutePolicyCard } from "./route-policy-card";

type GatewayPolicyTab = "route" | "monitor" | "safety";

const TAB_OPTIONS: Array<{ value: GatewayPolicyTab; label: string }> = [
    { value: "route", label: "路由亲和与容错熔断" },
    { value: "monitor", label: "自动巡检与余额监控" },
    { value: "safety", label: "参考图压缩与内容审核" },
];

/** 模型与渠道 -> 调度与安全策略页：使用分段器在路由熔断、自动巡检/余额监控（channels 域）与前置安全压缩（settings/generation 域）间切换。 */
export default function AdminGatewayPolicyPage() {
    const [searchParams, setSearchParams] = useSearchParams();
    const rawTab = searchParams.get("tab");
    const tab: GatewayPolicyTab = rawTab === "safety" ? "safety" : rawTab === "monitor" ? "monitor" : "route";

    const handleTabChange = (next: GatewayPolicyTab) => {
        const params = new URLSearchParams(searchParams);
        if (next === "route") {
            params.delete("tab");
        } else {
            params.set("tab", next);
        }
        setSearchParams(params, { replace: true });
    };

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16} className="w-full">
                <div>
                    <Segmented<GatewayPolicyTab>
                        options={TAB_OPTIONS}
                        value={tab}
                        onChange={handleTabChange}
                    />
                </div>
                {tab === "route" ? (
                    <RoutePolicyCard />
                ) : tab === "monitor" ? (
                    <ChannelMonitorCard />
                ) : (
                    <GenerationSafetyCard />
                )}
            </Flex>
        </main>
    );
}
