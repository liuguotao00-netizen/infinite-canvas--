import { redirect } from "@/lib/rr-compat/navigation";

export default function StoragePackagesRedirect() {
    redirect("/admin/payments?tab=storage");
}