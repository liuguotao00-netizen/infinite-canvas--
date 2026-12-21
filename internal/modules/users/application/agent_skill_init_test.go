package application

import (
	"testing"

	settingsservice "mfncanvas/internal/modules/settings/service"
	usersrepository "mfncanvas/internal/modules/users/repository"
	"mfncanvas/internal/platform/database"
)

func TestEnsureDefaultAgentSkillsMarksInitializedInSameTransaction(t *testing.T) {
	store := database.OpenTestDB(t)
	if err := EnsureDefaultAgentSkills(store); err != nil {
		t.Fatal(err)
	}
	initialized, err := settingsservice.Initialized(store, settingsservice.AgentSkillsInitialized)
	if err != nil || !initialized {
		t.Fatalf("initialized=%v err=%v", initialized, err)
	}
	items, err := usersrepository.NewStore(store).ListSystemAgentSkills()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatal("expected default system skills")
	}
	if err := usersrepository.NewStore(store).DeleteSystemAgentSkill(items[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := EnsureDefaultAgentSkills(store); err != nil {
		t.Fatal(err)
	}
	after, err := usersrepository.NewStore(store).ListSystemAgentSkills()
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(items)-1 {
		t.Fatalf("deleted default skill must not be rebuilt, before=%d after=%d", len(items), len(after))
	}
	for _, item := range after {
		if item.ID == items[0].ID {
			t.Fatal("deleted skill was rebuilt")
		}
	}
}
