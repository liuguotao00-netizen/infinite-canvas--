package verifications

// VerificationScene 短信验证码使用场景。不同场景的验证码互不通用。
type VerificationScene string

const (
	SceneLogin    VerificationScene = "login"
	SceneRegister VerificationScene = "register"
	SceneReset    VerificationScene = "reset"
	SceneBind     VerificationScene = "bind"
)
