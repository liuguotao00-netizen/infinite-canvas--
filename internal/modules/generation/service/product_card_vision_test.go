package service

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/anchorcard"
)

func TestValidateAnalyzeProductCardRequest(t *testing.T) {
	if _, _, _, err := ValidateAnalyzeProductCardRequest(generationdto.AnalyzeProductCardRequest{}); err == nil {
		t.Fatal("expected error for empty imageStorageKeys")
	}
	if _, _, _, err := ValidateAnalyzeProductCardRequest(generationdto.AnalyzeProductCardRequest{
		ImageStorageKeys: []string{"https://evil.example.com/a.jpg"},
	}); err == nil {
		t.Fatal("expected error for non-resource external URL")
	}
	if _, _, _, err := ValidateAnalyzeProductCardRequest(generationdto.AnalyzeProductCardRequest{
		ImageStorageKeys: []string{"resource:r1", "resource:r2", "resource:r3", "resource:r4", "resource:r5", "resource:r6"},
	}); err == nil {
		t.Fatal("expected error when >5 images provided")
	}
	ids, hint, model, err := ValidateAnalyzeProductCardRequest(generationdto.AnalyzeProductCardRequest{
		ImageStorageKeys: []string{"resource:img_a", "resource:img_b", "resource:img_a"},
		ProductHint:      " 无线降噪耳机 ",
		Model:            " gemini-2.5-pro ",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(ids, []string{"img_a", "img_b"}) || hint != "无线降噪耳机" || model != "gemini-2.5-pro" {
		t.Fatalf("unexpected parsed args: ids=%v hint=%q model=%q", ids, hint, model)
	}
}

func TestParseAnalyzeProductCardOutput(t *testing.T) {
	raw := "以下是商品分析结果：\n```json\n" + `{
  "name": "  哑光陶瓷保温杯  ",
  "visualAnchor": "奶油白磨砂圆柱杯身，金色旋盖，正面印有极简几何标",
  "verifiedSpecs": ["附带防滑杯底垫", "旋拧式密封盖"],
  "sellingPoints": ["1. 磨砂防滑手感", "   ", "- 旋盖密封便携", "磨砂防滑手感"],
  "avoidClaims": ["禁止虚构保温时长小时数", "禁止使用全网第一等违禁极限词"],
  "warnings": ["请核对实际容量（ml）与内胆材质等级"]
}` + "\n```\n请人工确认。"

	parsed, err := ParseAnalyzeProductCardOutput(raw, "vision-pro")
	if err != nil {
		t.Fatalf("parse analyze output: %v", err)
	}
	if parsed.Name != "哑光陶瓷保温杯" || parsed.Model != "vision-pro" {
		t.Fatalf("unexpected parsed core fields: %+v", parsed)
	}
	if !reflect.DeepEqual(parsed.SellingPoints, []string{"磨砂防滑手感", "旋盖密封便携"}) {
		t.Fatalf("unexpected sellingPoints: %v", parsed.SellingPoints)
	}
	if !strings.Contains(parsed.VerifiedSpecs, "防滑杯底垫") || !strings.Contains(parsed.AvoidClaims, "保温时长") {
		t.Fatalf("unexpected flex text fields: specs=%q avoid=%q", parsed.VerifiedSpecs, parsed.AvoidClaims)
	}
	if len(parsed.Warnings) != 1 {
		t.Fatalf("unexpected warnings: %v", parsed.Warnings)
	}

	minimal, err := ParseAnalyzeProductCardOutput(`{"name":"纯棉T恤","visualAnchor":"纯白圆领短袖"}`, "")
	if err != nil || len(minimal.Warnings) != 1 {
		t.Fatalf("expected default warning notice, got %+v err=%v", minimal, err)
	}

	_, err = ParseAnalyzeProductCardOutput("抱歉我无法识别这张图片", "vision-pro")
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr == nil || appErr.Reason != kernel.ReasonBadGateway {
		t.Fatalf("expected BadGateway error, got %v", err)
	}

	longName := strings.Repeat("高", 150)
	truncated, err := ParseAnalyzeProductCardOutput(`{"name":"`+longName+`","visualAnchor":"金属机身"}`, "vision-pro")
	if err != nil {
		t.Fatalf("parse long name: %v", err)
	}
	if len([]rune(truncated.Name)) != anchorcard.MaxNameRunes {
		t.Fatalf("expected name truncated to %d runes, got len=%d", anchorcard.MaxNameRunes, len([]rune(truncated.Name)))
	}
}
