import { redirect } from "next/navigation";

/** 逻辑模型管理已硬切为系统渠道模型；旧书签跳转到模型管理。 */
export default function AdminLogicalModelsRedirectPage() {
    redirect("/admin/models");
}