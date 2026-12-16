import { redirect } from "@/lib/rr-compat/navigation";

export default function CreditPackagesRedirect() {
    redirect("/admin/payments?tab=credits");
}