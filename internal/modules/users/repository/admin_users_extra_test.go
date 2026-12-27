package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"

	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/kernel"
)

func TestListUsersFilteredSearchesDisplayNameAndEscapesWildcards(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := kernel.Now()

	seed := []usersdto.User{
		{
			ID: "u-dn-1", Username: "alpha_login", DisplayName: "画布大师_100%",
			Phone: "13800001111", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive,
			UserGroup: usersdto.DefaultUserGroupCode, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "u-dn-2", Username: "beta_login", DisplayName: "画布大师X1000",
			Phone: "13800002222", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive,
			UserGroup: usersdto.DefaultUserGroupCode, CreatedAt: now, UpdatedAt: now,
		},
	}
	for _, u := range seed {
		if err := store.CreateUser(u); err != nil {
			t.Fatalf("create user %s: %v", u.ID, err)
		}
	}

	// 1. 按昵称子串可搜到（含通配符 _ 与 % 不产生通配失真）。
	items, total, err := store.ListUsersFiltered(kernel.Query{Keyword: "大师_100%", Page: 1, PageSize: 20}, "", "")
	if err != nil {
		t.Fatalf("ListUsersFiltered: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].ID != "u-dn-1" || items[0].DisplayName != "画布大师_100%" {
		t.Fatalf("expected only u-dn-1, got total=%d items=%+v", total, items)
	}

	// 2. UserIDsMatchingKeyword 同样支持按 display_name 联合搜索且转义通配符。
	ids, err := store.UserIDsMatchingKeyword("大师_100%", 10)
	if err != nil {
		t.Fatalf("UserIDsMatchingKeyword: %v", err)
	}
	if len(ids) != 1 || ids[0] != "u-dn-1" {
		t.Fatalf("expected [u-dn-1], got %v", ids)
	}
}
