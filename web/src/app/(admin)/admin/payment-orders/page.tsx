import { redirect } from "@/lib/rr-compat/navigation";

export default function PaymentOrdersRedirect() {
    redirect("/admin/payments?tab=orders");
}