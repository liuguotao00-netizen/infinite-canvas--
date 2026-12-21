package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"
	"strings"
	"testing"
)

func TestNormalizeChannelModelTagsRejectsInvalidColor(t *testing.T) {
	_, err := NormalizeChannelModelTags([]channelsdto.ChannelModelTag{{Text: "新", Color: "red"}})
	if err == nil {
		t.Fatal("expected error for invalid color")
	}
}

func TestNormalizeChannelModelTagsAcceptsValid(t *testing.T) {
	got, err := NormalizeChannelModelTags([]channelsdto.ChannelModelTag{{Text: "热门", Color: "gold"}})
	if err != nil || len(got) != 1 || got[0].Text != "热门" {
		t.Fatalf("unexpected: %#v %v", got, err)
	}
}

func TestNormalizeChannelModelTagsRejectsLongText(t *testing.T) {
	_, err := NormalizeChannelModelTags([]channelsdto.ChannelModelTag{{Text: strings.Repeat("字", 13), Color: "blue"}})
	if err == nil {
		t.Fatal("expected error for long text")
	}
}
