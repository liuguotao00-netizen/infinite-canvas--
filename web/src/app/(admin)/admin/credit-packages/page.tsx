import { redirect } from "next/navigation";

export default function CreditPackagesRedirect() {
    redirect("/admin/payments?tab=credits");
}