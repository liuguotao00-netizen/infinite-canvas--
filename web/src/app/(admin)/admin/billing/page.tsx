import { redirect } from "@/lib/rr-compat/navigation";

type Props = { searchParams: Promise<{ tab?: string }> };

const tabMap: Record<string, string> = {
    settings: "providers",
    plugins: "providers",
    providers: "providers",
    credits: "credits",
    storage: "storage",
    membership: "membership",
    orders: "orders",
    reconciliation: "reconciliation",
};

export default async function AdminBillingRedirect({ searchParams }: Props) {
    const params = await searchParams;
    const tab = params.tab && tabMap[params.tab] ? tabMap[params.tab] : "providers";
    redirect(`/admin/payments?tab=${tab}`);
}