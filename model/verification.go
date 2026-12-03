package model

// VerificationScene 短信验证码使用场景。不同场景的验证码互不通用。
type VerificationScene string

const (
	SceneLogin    VerificationScene = "login"
	SceneRegister VerificationScene = "register"
	SceneReset    VerificationScene = "reset"
	SceneBind     VerificationScene = "bind"
)

// ValidVerificationScene 判断场景是否受支持。
func ValidVerificationScene(scene VerificationScene) bool {
	switch scene {
	case SceneLogin, SceneRegister, SceneReset, SceneBind:
		return true
	default:
		return false
	}
}

// SmsTemplateKey 返回场景对应的模板配置键。
func SmsTemplateKey(scene VerificationScene) string {
	return string(scene)
}
