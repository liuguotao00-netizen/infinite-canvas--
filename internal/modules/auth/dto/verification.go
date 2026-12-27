package dto

import verifications "mfncanvas/internal/shared/verifications"

// ValidVerificationScene 判断场景是否受支持。
func ValidVerificationScene(scene verifications.VerificationScene) bool {
	switch scene {
	case verifications.SceneLogin, verifications.SceneRegister, verifications.SceneReset, verifications.SceneBind,
		verifications.SceneRebindOld, verifications.SceneDeleteAccount:
		return true
	default:
		return false
	}
}
