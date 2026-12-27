package effectiveinput

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type effectiveInputCase struct {
	Name               string      `json:"name"`
	Prompt             string      `json:"prompt"`
	Candidates         []Candidate `json:"candidates"`
	Spec               *Spec       `json:"spec"`
	FirstFrameNodeID   string      `json:"firstFrameNodeId"`
	LastFrameNodeID    string      `json:"lastFrameNodeId"`
	VideoReferenceMode string      `json:"videoReferenceMode"`
	Expected           struct {
		References []struct {
			BindingID  string `json:"bindingId"`
			NodeID     string `json:"nodeId"`
			Role       string `json:"role"`
			Kind       string `json:"kind"`
			Order      int    `json:"order"`
			Resolution string `json:"resolution"`
			Origin     string `json:"origin"`
		} `json:"references"`
		FirstFrameNodeID string   `json:"firstFrameNodeId"`
		LastFrameNodeID  string   `json:"lastFrameNodeId"`
		Counts           Counts   `json:"counts"`
		Issues           []string `json:"issues"`
	} `json:"expected"`
}

func TestEffectiveInputCrossEndCases(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "effective_input_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []effectiveInputCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("缺少跨端有效输入样例")
	}
	for _, item := range cases {
		result := Resolve(Request{
			Prompt: item.Prompt, Candidates: item.Candidates, Spec: item.Spec,
			FirstFrameNodeID: item.FirstFrameNodeID, LastFrameNodeID: item.LastFrameNodeID, VideoReferenceMode: item.VideoReferenceMode,
		})
		if len(result.References) != len(item.Expected.References) {
			t.Fatalf("%s: references=%d，期望 %d: %+v", item.Name, len(result.References), len(item.Expected.References), result.References)
		}
		for index, want := range item.Expected.References {
			got := result.References[index]
			if got.NodeID != want.NodeID || got.Role != want.Role || got.Kind != want.Kind || got.Order != want.Order || got.Resolution != want.Resolution || got.Origin != want.Origin {
				t.Errorf("%s: reference[%d]=%+v，期望 %+v", item.Name, index, got, want)
			}
			if want.BindingID != "" && got.BindingID != want.BindingID {
				t.Errorf("%s: bindingId=%s，期望 %s", item.Name, got.BindingID, want.BindingID)
			}
		}
		firstID, lastID := "", ""
		if result.FirstFrame != nil {
			firstID = result.FirstFrame.NodeID
		}
		if result.LastFrame != nil {
			lastID = result.LastFrame.NodeID
		}
		if firstID != item.Expected.FirstFrameNodeID || lastID != item.Expected.LastFrameNodeID {
			t.Errorf("%s: first/last=%q/%q，期望 %q/%q", item.Name, firstID, lastID, item.Expected.FirstFrameNodeID, item.Expected.LastFrameNodeID)
		}
		if !reflect.DeepEqual(result.Counts, item.Expected.Counts) {
			t.Errorf("%s: counts=%+v，期望 %+v", item.Name, result.Counts, item.Expected.Counts)
		}
		codes := make([]string, 0, len(result.Issues))
		for _, issue := range result.Issues {
			codes = append(codes, issue.Code)
		}
		wantIssues := item.Expected.Issues
		if wantIssues == nil {
			wantIssues = []string{}
		}
		if !reflect.DeepEqual(codes, wantIssues) {
			t.Errorf("%s: issues=%v，期望 %v", item.Name, codes, wantIssues)
		}
	}
}
