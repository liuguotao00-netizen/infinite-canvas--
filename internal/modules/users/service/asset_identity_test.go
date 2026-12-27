package service

import "testing"

func TestAssetRegistrationIdentityNormalizesResourceAndSignedURLIdentity(t *testing.T) {
	cases := []struct {
		payload string
		want    string
	}{
		{payload: `{"kind":"image","data":{"storageKey":"resource:res-1"}}`, want: "resource:res-1"},
		{payload: `{"kind":"image","data":{"dataUrl":"/api/resources/abc123/file?v=1"}}`, want: "resource:abc123"},
		{payload: `{"kind":"video","data":{"url":"https://cdn.example.com/a.mp4?X-Amz-Signature=old&X-Amz-Expires=60&b=2&a=1"}}`, want: "https://cdn.example.com/a.mp4?a=1&b=2"},
		{payload: `{"kind":"video","data":{"url":"https://cdn.example.com/a.mp4?X-Amz-Signature=new&X-Amz-Expires=600&b=2&a=1"}}`, want: "https://cdn.example.com/a.mp4?a=1&b=2"},
		{payload: `{"kind":"text","data":{"content":"resource:res-1"}}`, want: ""},
		{payload: `{"kind":"image","data":{"dataUrl":"data:image/png;base64,AAAA"}}`, want: ""},
	}
	for _, testCase := range cases {
		identity, _, ok := AssetRegistrationIdentity(testCase.payload)
		if testCase.want == "" {
			if ok || identity != "" {
				t.Fatalf("payload %s should have no identity, got %q ok=%v", testCase.payload, identity, ok)
			}
			continue
		}
		if !ok || identity != testCase.want {
			t.Fatalf("payload %s identity=%q ok=%v want %q", testCase.payload, identity, ok, testCase.want)
		}
	}
}

func TestAssetRegistrationIdentityPrefersTaskOutputMetadata(t *testing.T) {
	metadataVariant := `{"kind":"image","data":{"storageKey":"resource:same"},"metadata":{"taskId":"task-1","outputIndex":2,"nodeId":"node-without-suffix"}}`
	idA, _, ok := AssetRegistrationIdentity(metadataVariant)
	if !ok || idA != "resource:same\x00task:task-1\x00out:2" {
		t.Fatalf("metadata identity = %q ok=%v", idA, ok)
	}
	receiptVariant := `{"kind":"image","data":{"storageKey":"resource:same"},"metadata":{"taskId":"task-1","deliveryReceipt":{"taskId":"task-1","outputIndex":2},"nodeId":"task-1-result-0"}}`
	idB, _, ok := AssetRegistrationIdentity(receiptVariant)
	if !ok || idB != idA {
		t.Fatalf("receipt identity = %q want %q", idB, idA)
	}
	layerVariant := `{"kind":"image","data":{"storageKey":"resource:same"},"metadata":{"taskId":"task-1","imageLayer":{"outputIndex":2},"nodeId":"task-1-result-9"}}`
	idLayer, _, ok := AssetRegistrationIdentity(layerVariant)
	if !ok || idLayer != idA {
		t.Fatalf("imageLayer identity = %q want %q", idLayer, idA)
	}
	otherOutput := `{"kind":"image","data":{"storageKey":"resource:same"},"metadata":{"taskId":"task-1","outputIndex":1,"nodeId":"task-1-result-2"}}`
	idD, _, ok := AssetRegistrationIdentity(otherOutput)
	if !ok || idD == idA {
		t.Fatalf("different output index must not share identity: %q vs %q", idD, idA)
	}
}

func TestAssetRegistrationIdentityIgnoresNodeIDSuffix(t *testing.T) {
	// 同任务同资源不同 nodeId（包括带旧 -result- 后缀的节点 ID）必须解析为同一输出 0 身份。
	payloadA := `{"kind":"image","data":{"storageKey":"resource:same"},"metadata":{"taskId":"task-1","nodeId":"company-result-0"}}`
	payloadB := `{"kind":"image","data":{"storageKey":"resource:same"},"metadata":{"taskId":"task-1","nodeId":"another-brand-result-7"}}`
	payloadC := `{"kind":"image","data":{"storageKey":"resource:same"},"metadata":{"taskId":"task-1","nodeId":"plain-node","outputIndex":0}}`
	idA, _, okA := AssetRegistrationIdentity(payloadA)
	idB, _, okB := AssetRegistrationIdentity(payloadB)
	idC, _, okC := AssetRegistrationIdentity(payloadC)
	if !okA || !okB || !okC || idA != idB || idB != idC || idA != "resource:same\x00task:task-1\x00out:0" {
		t.Fatalf("node id suffix must not split identity: A=%q(%v) B=%q(%v) C=%q(%v)", idA, okA, idB, okB, idC, okC)
	}
	// 不同输出（显式元数据或交付回执）仍必须区分，不能误合并。
	outputOne := `{"kind":"image","data":{"storageKey":"resource:same"},"metadata":{"taskId":"task-1","outputIndex":1,"nodeId":"plain-node"}}`
	outputTwo := `{"kind":"image","data":{"storageKey":"resource:same"},"metadata":{"taskId":"task-1","deliveryReceipt":{"taskId":"task-1","outputIndex":2},"nodeId":"plain-node-result-0"}}`
	idOne, _, okOne := AssetRegistrationIdentity(outputOne)
	idTwo, _, okTwo := AssetRegistrationIdentity(outputTwo)
	if !okOne || !okTwo || idOne == idA || idTwo == idA || idOne == idTwo {
		t.Fatalf("explicit different outputs must stay distinct: base=%q one=%q two=%q", idA, idOne, idTwo)
	}
}
