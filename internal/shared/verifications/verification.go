package verifications

// VerificationScene 短信验证码使用场景。不同场景的验证码互不通用。
type VerificationScene string

const (
	SceneLogin    VerificationScene = "login"
	SceneRegister VerificationScene = "register"
	SceneReset    VerificationScene = "reset"
	SceneBind     VerificationScene = "bind"
	// SceneRebindOld/SceneDeleteAccount 是仅限已登录用户向自己已绑定手机发送的专用场景，
	// 与找回密码（SceneReset）验证码互不通用，禁止跨场景复用。
	SceneRebindOld     VerificationScene = "rebind_old"
	SceneDeleteAccount VerificationScene = "delete_account"
)

// BoundUserOnly 表示该场景只允许走已登录用户的「发送到已绑定手机」入口，公开发送/验码换票入口必须拒绝。
func (scene VerificationScene) BoundUserOnly() bool {
	return scene == SceneRebindOld || scene == SceneDeleteAccount
}

// TemplateScene 返回短信模板所属场景：专用场景复用找回密码模板，避免为每个场景增加模板配置项。
func (scene VerificationScene) TemplateScene() VerificationScene {
	if scene.BoundUserOnly() {
		return SceneReset
	}
	return scene
}
