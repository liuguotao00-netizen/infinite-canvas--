package service

import (
	"mfncanvas/model"
	"mfncanvas/service/captcha"
)

// CreateCaptcha 生成图形验证码。
func CreateCaptcha(scene model.VerificationScene) (id string, image string, expiresIn int, err error) {
	return captcha.Create(scene)
}

func verifyCaptcha(scene model.VerificationScene, id string, code string) bool {
	return captcha.Verify(id, scene, code)
}