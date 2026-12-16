import { redirect } from "@/lib/rr-compat/navigation";

export default function AdminSitePage() {
    redirect("/admin/public");
}