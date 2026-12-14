import { redirect } from "next/navigation";

export default function PaymentOrdersRedirect() {
    redirect("/admin/payments?tab=orders");
}