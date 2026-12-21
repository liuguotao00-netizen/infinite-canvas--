package bootstrap

import (
	"gorm.io/gorm"

	authapp "mfncanvas/internal/modules/auth/application"
	authhandler "mfncanvas/internal/modules/auth/handler"
	billingsvc "mfncanvas/internal/modules/billing/service"
	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"
)

// newAuthApplication 按认证域依赖显式注入积分、用户组投影与注册赠送能力。
func newAuthApplication(store *gorm.DB, usersApp usersapp.Service) authapp.Service {
	return authapp.New(store, authapp.Deps{
		Credits: func(db *gorm.DB, userID string) (float64, error) {
			return billingsvc.AvailableCredits(db, userID)
		},
		UserGroup: func(db *gorm.DB, userID string) (authapp.PublicUserGroup, error) {
			user, ok, err := userssvc.GetUserByID(db, userID)
			if err != nil || !ok {
				return authapp.PublicUserGroup{}, err
			}
			group := usersApp.PublicUserGroupForUser(db, user)
			return authapp.PublicUserGroup{
				Code:             group.Code,
				Name:             group.Name,
				BadgeLabel:       group.BadgeLabel,
				BadgeStyle:       group.BadgeStyle,
				RatioBasisPoints: group.RatioBasisPoints,
				MembershipEndsAt: group.MembershipEndsAt,
			}, nil
		},
		EnsureSignupBonus: billingsvc.EnsureSignupBonus,
	})
}

func toAuthHandlerAuthSessionFromApp(v authapp.AuthSession) authhandler.AuthSession {
	return authhandler.AuthSession{
		Token:        v.Token,
		RefreshToken: v.RefreshToken,
		ExpiresIn:    v.ExpiresIn,
		User:         v.User,
	}
}
