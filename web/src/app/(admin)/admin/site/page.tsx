import { redirect } from "next/navigation";

/** 站点公告、首页走马灯已并入公开配置页，此处保留菜单入口并跳转。 */
export default function AdminSitePage() {
    redirect("/admin/public?section=announcements");
}