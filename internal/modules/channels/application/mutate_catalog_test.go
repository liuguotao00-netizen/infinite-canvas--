package application

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	"gorm.io/gorm"

	channelsmod "mfncanvas/internal/modules/channels"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
)

type auditCall struct{ actor, action, targetType, targetID string }

func TestMutateCatalogAuditsInTxAndInvalidatesOnlyOnSuccess(t *testing.T) {
	db := testdb.OpenTestDB(t)
	catalog := &channelsmod.Catalog[channelssvc.RouteSnapshot]{}
	var audits []auditCall
	auditErr := error(nil)
	svc := mustNewTestService(t, db, Deps{Catalog: catalog, AppendAudit: func(tx *gorm.DB, actorID, action, targetType, targetID, summary string, metadata map[string]any) error {
		audits = append(audits, auditCall{actorID, action, targetType, targetID})
		return auditErr
	}})
	loads := 0
	load := func() (*channelssvc.RouteSnapshot, error) { loads++; return &channelssvc.RouteSnapshot{}, nil }
	if _, err := catalog.Get(load); err != nil {
		t.Fatal(err)
	}
	write := func(tx *gorm.DB) error {
		return channelsrepository.NewStore(tx).UpsertModelChannel(channelsdto.ModelChannel{ID: "c-mut", Name: "n", APIFormat: channelssvc.ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true})
	}
	// 审计失败：整体回滚、缓存不失效。
	auditErr = errors.New("audit down")
	if err := svc.mutateCatalog(testAdmin(), "x.save", "x", "c-mut", "s", nil, write); err == nil {
		t.Fatal("审计失败应返回错误")
	}
	if _, found, _ := channelsrepository.NewStore(db).GetModelChannel("c-mut"); found {
		t.Fatal("审计失败时写入必须回滚")
	}
	if _, _ = catalog.Get(load); loads != 1 {
		t.Fatalf("失败不得失效缓存 loads=%d", loads)
	}
	// 成功：写入+审计+失效。
	auditErr = nil
	if err := svc.mutateCatalog(testAdmin(), "x.save", "x", "c-mut", "s", nil, write); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := channelsrepository.NewStore(db).GetModelChannel("c-mut"); !found {
		t.Fatal("成功后应已写入")
	}
	if _, _ = catalog.Get(load); loads != 2 {
		t.Fatalf("成功后应失效缓存重新加载 loads=%d", loads)
	}
	if last := audits[len(audits)-1]; last != (auditCall{"admin-1", "x.save", "x", "c-mut"}) {
		t.Fatalf("audit=%+v", last)
	}
}
