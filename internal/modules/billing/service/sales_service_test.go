package service

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/billingrules"
)

type fakeSalesSettings struct {
	flags     billingdto.PaymentSalesFlags
	memberLog *[]bool
	storeLog  *[]bool
}

func (f fakeSalesSettings) ReadPaymentSales() (billingdto.PaymentSalesFlags, error) {
	return f.flags, nil
}
func (f fakeSalesSettings) SaveMembershipSales(enabled bool) (billingdto.MembershipSalesSetting, error) {
	if f.memberLog != nil {
		*f.memberLog = append(*f.memberLog, enabled)
	}
	return billingdto.MembershipSalesSetting{SalesEnabled: enabled}, nil
}
func (f fakeSalesSettings) SaveStorageSales(enabled bool) (billingdto.StorageSalesSetting, error) {
	if f.storeLog != nil {
		*f.storeLog = append(*f.storeLog, enabled)
	}
	return billingdto.StorageSalesSetting{SalesEnabled: enabled}, nil
}

type fakeAccountDirectory struct {
	user   billingdto.UserIdentity
	exists bool
}

func (f fakeAccountDirectory) UserByID(userID string) (billingdto.UserIdentity, bool, error) {
	return f.user, f.user.ID != "", nil
}
func (f fakeAccountDirectory) UserGroupExists(code string) (bool, error) { return f.exists, nil }

type fakeMembershipPayment struct {
	periods []billingdto.MembershipPeriod
	group   string
	ends    string
	err     error
}

func (f fakeMembershipPayment) ListMembershipPeriods(userID string, limit int) ([]billingdto.MembershipPeriod, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.periods, nil
}
func (f fakeMembershipPayment) EffectiveMembershipGroup(userID string, at time.Time) (string, string, bool, error) {
	if f.err != nil {
		return "", "", false, f.err
	}
	return f.group, f.ends, f.group != "", nil
}

func TestMembershipStatusComposesGroupsAndCards(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	svc := NewMembershipService(store, MembershipDeps{
		Settings: fakeSalesSettings{flags: billingdto.PaymentSalesFlags{MembershipEnabled: true}},
		Users:    fakeAccountDirectory{user: billingdto.UserIdentity{ID: "u1", UserGroup: "default"}},
		Payment:  fakeMembershipPayment{periods: []billingdto.MembershipPeriod{{ID: "p1", GroupCode: "vip"}}, group: "vip", ends: "2027-01-01T00:00:00Z"},
		Now:      func() time.Time { return now },
	})
	view, err := svc.GetMembershipStatus(usersdto.Actor{ID: "u1", Role: "user"})
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !view.SalesEnabled || view.StorageSalesEnabled {
		t.Fatalf("flags = %#v", view)
	}
	if view.BaseGroup != "default" || view.EffectiveGroup != "vip" || view.EndsAt != "2027-01-01T00:00:00Z" {
		t.Fatalf("group = %#v", view)
	}
	if len(view.Periods) != 1 || len(view.AllCards) != 4 || len(view.Cards) != 0 {
		t.Fatalf("periods/cards = %#v", view)
	}
}

func TestMembershipStatusFailsClosedWhenPaymentMembershipReadFails(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	svc := NewMembershipService(store, MembershipDeps{
		Settings: fakeSalesSettings{flags: billingdto.PaymentSalesFlags{MembershipEnabled: true}},
		Users:    fakeAccountDirectory{user: billingdto.UserIdentity{ID: "u1", UserGroup: "default"}},
		Payment:  fakeMembershipPayment{err: errors.New("payment membership read failed")},
		Now:      func() time.Time { return now },
	})
	if _, err := svc.GetMembershipStatus(usersdto.Actor{ID: "u1", Role: "user"}); err == nil || !strings.Contains(err.Error(), "payment membership read failed") {
		t.Fatalf("membership status must fail closed instead of falling back to base group, got %v", err)
	}
}

func TestAdminSaveMembershipSalesRequiresAdminAndAudits(t *testing.T) {
	store := testdb.OpenTestDB(t)
	var calls []bool
	svc := NewMembershipService(store, MembershipDeps{Settings: fakeSalesSettings{memberLog: &calls}})
	if _, err := svc.AdminSaveMembershipSales(usersdto.Actor{ID: "u1", Role: "user"}, true); err == nil {
		t.Fatal("non-admin must be rejected")
	}
	setting, err := svc.AdminSaveMembershipSales(usersdto.Actor{ID: "admin", Role: "admin"}, true)
	if err != nil {
		t.Fatalf("save sales: %v", err)
	}
	if !setting.SalesEnabled || len(calls) != 1 || !calls[0] {
		t.Fatalf("setting=%#v calls=%v", setting, calls)
	}
}

func TestAdminSaveMembershipCardValidatesGroupAndPersists(t *testing.T) {
	store := testdb.OpenTestDB(t)
	missing := NewMembershipService(store, MembershipDeps{Users: fakeAccountDirectory{exists: false}})
	_, err := missing.AdminSaveMembershipCard(usersdto.Actor{ID: "admin", Role: "admin"}, "month", billingdto.MembershipCard{MembershipGroup: "vip", AmountFen: 100})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonMembershipGroupMissing || appErr.Status != kernel.CodeInvalidArgument {
		t.Fatalf("missing group err = %v", err)
	}
	svc := NewMembershipService(store, MembershipDeps{Users: fakeAccountDirectory{exists: true}})
	card, err := svc.AdminSaveMembershipCard(usersdto.Actor{ID: "admin", Role: "admin"}, "month", billingdto.MembershipCard{
		MembershipGroup: "vip", AmountFen: 990, Currency: "cny", CreditsMicrocredits: 500_000, Enabled: true,
	})
	if err != nil {
		t.Fatalf("save card: %v", err)
	}
	if card.Term != "month" || card.DurationDays != 30 || card.Currency != "CNY" || card.AmountFen != 990 || card.Name != "月卡" {
		t.Fatalf("card = %#v", card)
	}
	item, err := billingrepository.NewStore(store).GetTopupProduct("membership-month")
	if err != nil || item == nil || item.Kind != billingdto.TopupProductKindMembership || item.MembershipGroup != "vip" {
		t.Fatalf("stored product = %#v err=%v", item, err)
	}
	flags := fakeSalesSettings{flags: billingdto.PaymentSalesFlags{MembershipEnabled: true}}
	status := NewMembershipService(store, MembershipDeps{Settings: flags})
	got, err := status.GetMembershipCard("month")
	if err != nil || got.AmountFen != 990 {
		t.Fatalf("get card = %#v err=%v", got, err)
	}
	disabled := NewMembershipService(store, MembershipDeps{Settings: fakeSalesSettings{}})
	if _, err := disabled.GetMembershipCard("month"); err == nil || !strings.Contains(err.Error(), "关闭") {
		t.Fatalf("disabled sales err = %v", err)
	}
}

func TestTopupProductPublicFilterAdminSaveAndDelete(t *testing.T) {
	store := testdb.OpenTestDB(t)
	if err := billingrepository.NewStore(store).SaveTopupProduct(&billingdto.TopupProduct{
		ID: "membership-month", Name: "月卡", Kind: billingdto.TopupProductKindMembership, Enabled: true, AmountFen: 100,
	}); err != nil {
		t.Fatal(err)
	}
	svc := NewTopupService(store, TopupDeps{Settings: fakeSalesSettings{}})
	items, err := svc.ListPublicTopupProducts(string(billingdto.TopupProductKindMembership))
	if err != nil || len(items) != 0 {
		t.Fatalf("closed membership list = %#v err=%v", items, err)
	}
	enabled := NewTopupService(store, TopupDeps{Settings: fakeSalesSettings{flags: billingdto.PaymentSalesFlags{MembershipEnabled: true}}})
	items, err = enabled.ListPublicTopupProducts(string(billingdto.TopupProductKindMembership))
	if err != nil || len(items) != 1 || items[0].SaleStrategy != billingdto.TopupSaleStrategyUnlimited {
		t.Fatalf("membership list = %#v err=%v", items, err)
	}
	if _, err := svc.AdminListTopupProducts(usersdto.Actor{ID: "u", Role: "user"}, ""); err == nil {
		t.Fatal("non-admin list must fail")
	}
	saved, err := svc.AdminSaveTopupProduct(usersdto.Actor{ID: "admin", Role: "admin"}, TopupProductRequest{
		Name: "100 算力", Kind: billingdto.TopupProductKindCredits, AmountFen: 1000, Currency: "cny",
		CreditsMicrocredits: 100_000_000, Enabled: true, SaleStrategy: billingdto.TopupSaleStrategyUnlimited,
	})
	if err != nil {
		t.Fatalf("save product: %v", err)
	}
	if saved.ID == "" || !strings.HasPrefix(saved.ID, "prod") || saved.Currency != "CNY" || !saved.CanPurchase {
		t.Fatalf("saved = %#v", saved)
	}
	if _, err := svc.AdminSaveTopupProduct(usersdto.Actor{ID: "admin", Role: "admin"}, TopupProductRequest{
		Name: "会员", Kind: billingdto.TopupProductKindMembership, AmountFen: 100,
	}); err == nil {
		t.Fatal("membership product must use card API")
	}
	if err := svc.AdminDeleteTopupProduct(usersdto.Actor{ID: "admin", Role: "admin"}, "membership-month"); err == nil {
		t.Fatal("membership card delete must be rejected")
	}
	if err := svc.AdminDeleteTopupProduct(usersdto.Actor{ID: "admin", Role: "admin"}, saved.ID); err != nil {
		t.Fatalf("delete product: %v", err)
	}
}

func TestBuildBillingQuoteContextAndQuantity(t *testing.T) {
	got := billingrules.BuildBillingQuoteContext(map[string]any{
		"size": "16:9", "vquality": "720P", "operation": "text_to_video",
		"videoSeconds": 8, "videoGenerateAudio": "true",
		"imageParameters": map[string]any{"quality": "high", "imageResolution": "2k"},
	})
	if got["size"] != "16:9" || got["vquality"] != "720p" || got["operation"] != "text_to_video" || got["videoSeconds"] != "8" || got["videoGenerateAudio"] != "true" {
		t.Fatalf("ctx = %#v", got)
	}
	if got["quality"] != "high" || got["imageResolution"] != "2k" {
		t.Fatalf("image ctx = %#v", got)
	}
	if _, ok := got["ratio"]; ok {
		t.Fatalf("ratio must not be mirrored from size, got %#v", got)
	}
	nested := billingrules.BuildBillingQuoteContext(map[string]any{
		"imageParameters": map[string]any{"size": "1024x1024", "quality": "high", "imageResolution": "2k"},
	})
	if nested["size"] != "1024x1024" || nested["quality"] != "high" || nested["imageResolution"] != "2k" {
		t.Fatalf("nested image ctx = %#v", nested)
	}
	alias := billingrules.BuildBillingQuoteContext(map[string]any{"mode": "image_to_video", "videoMode": "std"})
	if alias["operation"] != "" || len(alias) != 0 {
		t.Fatalf("alias ctx = %#v", alias)
	}
	if billingrules.RequestedBusinessQuantity("video", map[string]any{}, nil) != 0 {
		t.Fatal("video missing seconds must be 0")
	}
	if billingrules.RequestedBusinessQuantity("video", map[string]any{"videoSeconds": float64(5)}, nil) != 5 {
		t.Fatal("video seconds parse")
	}
	if billingrules.RequestedBusinessQuantity("audio", map[string]any{"audioSeconds": "3"}, nil) != 3 {
		t.Fatal("audio seconds parse")
	}
	if billingrules.RequestedBusinessQuantity("image", map[string]any{"count": 4}, nil) != 4 {
		t.Fatal("image count parse")
	}
}
