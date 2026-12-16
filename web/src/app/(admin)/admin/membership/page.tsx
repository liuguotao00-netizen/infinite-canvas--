import { redirect } from "@/lib/rr-compat/navigation";

export default function MembershipRedirect() {
    redirect("/admin/payments?tab=membership");
}