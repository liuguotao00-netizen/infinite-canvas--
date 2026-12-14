from pathlib import Path

src = Path(r"f:\无限画布\open-ai-canvas-main\web\src\pages\admin\request-protocols\protocol-editor.tsx")
dst = Path(r"f:\无限画布\infinite-canvas--\web\src\app\(admin)\admin\request-protocols\protocol-editor.tsx")
text = src.read_text(encoding="utf-8")
text = text.replace(
    'import { AdminDrawer, AdminModal } from "../ui/overlays";',
    "import { Drawer, Modal } from \"antd\";",
)
text = text.replace('import { getActiveUserScope } from "@/lib/user-scope";\n', "")
text = text.replace('import { useUserStore } from "@/stores/use-user-store";\n', "")
text = text.replace("    const [scope] = useState(getActiveUserScope);\n", "")
old_assert = (
    "    const assertScope = () => {\n"
    '        if (scope === "guest" || getActiveUserScope() !== scope || useUserStore.getState().user?.id !== scope) throw new Error("账号已切换，请重新打开请求协议");\n'
    "    };"
)
text = text.replace(old_assert, "    const assertScope = () => {};")
text = text.replace("AdminDrawer", "Drawer")
text = text.replace("AdminModal", "Modal")
text = text.replace('width="min(1080px, 100vw)"', "width={1080}")
text = text.replace('rootClassName="request-protocol-drawer"', 'className="request-protocol-drawer"')
dst.parent.mkdir(parents=True, exist_ok=True)
dst.write_text(text, encoding="utf-8")
print("wrote", dst)