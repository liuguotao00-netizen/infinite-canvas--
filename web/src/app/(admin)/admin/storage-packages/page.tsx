import { redirect } from "next/navigation";

export default function StoragePackagesRedirect() {
    redirect("/admin/payments?tab=storage");
}