package bootstrap

import (
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
)

// TestQuoteAndGroupAccessFailClosedWhenMembershipSourceFails 验证真实装配链路上会员查询数据库故障不会降级为基础组/默认倍率。
func TestQuoteAndGroupAccessFailClosedWhenMembershipSourceFails(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersmodel.User{
		ID: "u-quote-membership-failure", Username: "quote-membership-failure", Role: usersdto.UserRoleUser,
		Status: usersdto.UserStatusActive, UserGroup: usersdto.DefaultUserGroupCode, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	// 正常读取成功，确保后续错误来自支付会员数据源故障。
	if _, err := env.pricing.GroupPricing(user.ID, billingdto.PriceCurrencyCredits, "m1"); err != nil {
		t.Fatalf("baseline group pricing: %v", err)
	}
	if err := store.Exec("DROP TABLE payment_orders").Error; err != nil {
		t.Fatalf("drop payment_orders: %v", err)
	}
	if _, err := env.pricing.GroupPricing(user.ID, billingdto.PriceCurrencyCredits, "m1"); err == nil {
		t.Fatal("group pricing must fail closed instead of using default group multiplier")
	}
	if _, err := env.users.GroupAccessForUser(store, user.ID); err == nil {
		t.Fatal("group access must fail closed instead of falling back to base group")
	}
}
