package bootstrap

import (
	"gorm.io/gorm"

	authapp "mfncanvas/internal/modules/auth/application"
	billingsvc "mfncanvas/internal/modules/billing/service"
	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"
)

// newAuthApplication 按认证域依赖显式注入积分、用户组投影、注册赠送与账号生命周期 Agent 能力。
func newAuthApplication(store *gorm.DB, usersApp usersapp.Service, hooks agentAccountHooks) authapp.Service {
	return authapp.New(store, authapp.Deps{
		Credits: func(db *gorm.DB, userID string) (float64, error) {
			return billingsvc.AvailableCredits(db, userID)
		},
		UserGroup: func(db *gorm.DB, userID string) (authapp.PublicUserGroup, error) {
			user, ok, err := userssvc.GetUserByID(db, userID)
			if err != nil || !ok {
				return authapp.PublicUserGroup{}, err
			}
			group, err := usersApp.PublicUserGroupForUser(db, user)
			if err != nil {
				return authapp.PublicUserGroup{}, err
			}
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
		SuspendUserRunsTx: hooks.SuspendUserRunsTx,
		PurgeUserDataTx:   hooks.PurgeUserDataTx,
		StopUserRuns:      hooks.StopUserRuns,
	})
}
