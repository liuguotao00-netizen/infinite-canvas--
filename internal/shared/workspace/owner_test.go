package workspace

import (
	"context"
	"testing"
)

func TestOwnerKeyRoundTrip(t *testing.T) {
	personal := Personal("user-1")
	if personal.String() != "user-1" {
		t.Fatalf("personal String() = %q", personal.String())
	}
	if parsed := Parse("user-1"); parsed.Kind != KindPersonal || parsed.UserID != "user-1" {
		t.Fatalf("Parse personal = %+v", parsed)
	}
	team := Team("team-9")
	if team.String() != "t:team-9" {
		t.Fatalf("team String() = %q", team.String())
	}
	if parsed := Parse("t:team-9"); parsed.Kind != KindTeam || parsed.TeamID != "team-9" {
		t.Fatalf("Parse team = %+v", parsed)
	}
}

func TestResolveReturnsPersonalForCurrentPhase(t *testing.T) {
	ctx := WithUserID(context.Background(), "user-42")
	key := Resolve(ctx)
	if key.Kind != KindPersonal || key.UserID != "user-42" || key.String() != "user-42" {
		t.Fatalf("Resolve = %+v", key)
	}
	if !Resolve(context.Background()).IsZero() {
		t.Fatal("Resolve without user must be zero")
	}
}
