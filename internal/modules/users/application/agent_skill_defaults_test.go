package application

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	userssvc "mfncanvas/internal/modules/users/service"
)

// forbiddenDefaultSkillTokens 列出严禁出现在内置默认技能包中的外仓残留、不可执行脚本与不存在技能名。
var forbiddenDefaultSkillTokens = []string{
	"python",
	"scripts/",
	"claude",
	"github.com",
	"xianyu110",
	"ecommerce-video-skills",
	"ecommerce-image-skills",
	"cover-title-ab",
	"hook-3s-script",
	"image-to-video-shots",
	"selling-point-storyboard",
	"make_cards.py",
	"live_clip.py",
	"ecom-prompt-sop",
}

func TestDefaultAgentSkillPackagesAreValid(t *testing.T) {
	packages, err := readDefaultAgentSkillPackages()
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) < 6 {
		t.Fatalf("expected bundled default skills, got %d", len(packages))
	}
	roots := map[string]bool{}
	referencedPathPattern := regexp.MustCompile(`(?:references|scripts)/[A-Za-z0-9_.-]+`)
	for _, pkg := range packages {
		root := strings.Trim(pkg.Root, "/")
		roots[root] = true
		if strings.TrimSpace(pkg.Name) == "" || strings.TrimSpace(pkg.Content) == "" {
			t.Fatalf("skill %s missing name/content", pkg.Root)
		}
		if utf8.RuneCountInString(pkg.Content) > userssvc.MaxAgentSkillContentLength {
			t.Fatalf("skill %s content exceeds %d runes", pkg.Root, userssvc.MaxAgentSkillContentLength)
		}
		filePaths := map[string]bool{}
		for _, file := range pkg.Files {
			filePaths[file.Path] = true
			if utf8.RuneCountInString(file.Path) > userssvc.MaxAgentSkillPathLength {
				t.Fatalf("skill %s file path too long: %s", pkg.Root, file.Path)
			}
			if strings.HasPrefix(file.Path, "/") || strings.Contains(file.Path, "..") {
				t.Fatalf("skill %s file path escapes package: %s", pkg.Root, file.Path)
			}
			lowerPath := strings.ToLower(file.Path)
			if strings.HasSuffix(lowerPath, ".py") || lowerPath == "scripts" || strings.HasPrefix(lowerPath, "scripts/") {
				t.Fatalf("skill %s must not bundle executable python/scripts artifact: %s", pkg.Root, file.Path)
			}
		}
		// SKILL.md 中引用的 references 路径必须随包内置，避免出现断链。
		for _, ref := range referencedPathPattern.FindAllString(pkg.Content, -1) {
			if !filePaths[ref] {
				t.Fatalf("skill %s references missing file %s", pkg.Root, ref)
			}
		}
		if strings.Contains(pkg.Content, "调用任何图片模型前先询问用户") {
			t.Fatalf("skill %s contains unrelated instruction", pkg.Root)
		}
	}
	for _, required := range []string{
		"skills/commerce-product-image",
		"skills/commerce-selling-storyboard",
		"skills/commerce-three-second-hook",
		"skills/commerce-product-shots",
		"skills/commerce-unboxing-review",
		"skills/commerce-live-clips",
	} {
		if !roots[required] {
			t.Fatalf("missing default commerce skill %s", required)
		}
	}
	// commerce-product-image 必须保留“调用图片生成前必须取得用户明确同意”的授权约束，
	// 且 references 说明同步；不得引用未内置技能 ecom-prompt-sop。
	var productImage *defaultAgentSkillPackage
	for i := range packages {
		if strings.Trim(packages[i].Root, "/") == "skills/commerce-product-image" {
			productImage = &packages[i]
			break
		}
	}
	if productImage == nil {
		t.Fatal("commerce-product-image skill missing")
	}
	const consentPhrase = "调用图片生成前必须取得用户明确同意"
	if !strings.Contains(productImage.Content, consentPhrase) {
		t.Fatal("commerce-product-image SKILL.md missing explicit generation consent constraint")
	}
	if strings.Contains(productImage.Content, "ecom-prompt-sop") {
		t.Fatal("commerce-product-image SKILL.md references missing skill ecom-prompt-sop")
	}
	for _, path := range []string{"references/tool-adaptation.md", "references/platform-rules.md"} {
		found := false
		for _, file := range productImage.Files {
			if file.Path != path {
				continue
			}
			found = true
			if !strings.Contains(file.Content, consentPhrase) {
				t.Fatalf("%s missing explicit generation consent constraint", path)
			}
		}
		if !found {
			t.Fatalf("commerce-product-image missing bundled file %s", path)
		}
	}
}

// TestAgentSkillDefaultsHaveNoForbiddenArtifacts 校验全仓内置技能不包含 .py 脚本、外仓链接与禁用词。
func TestAgentSkillDefaultsHaveNoForbiddenArtifacts(t *testing.T) {
	packages, err := readDefaultAgentSkillPackages()
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range packages {
		lowerContent := strings.ToLower(pkg.Content)
		for _, token := range forbiddenDefaultSkillTokens {
			if strings.Contains(lowerContent, token) {
				t.Fatalf("skill %s SKILL.md contains forbidden token %q", pkg.Root, token)
			}
		}
		for _, file := range pkg.Files {
			lowerPath := strings.ToLower(file.Path)
			if strings.HasSuffix(lowerPath, ".py") || lowerPath == "scripts" || strings.HasPrefix(lowerPath, "scripts/") {
				t.Fatalf("skill %s contains forbidden bundled script path %q", pkg.Root, file.Path)
			}
			lowerFile := strings.ToLower(file.Content)
			for _, token := range forbiddenDefaultSkillTokens {
				if strings.Contains(lowerFile, token) {
					t.Fatalf("skill %s file %s contains forbidden token %q", pkg.Root, file.Path, token)
				}
			}
		}
	}
}

// TestAgentSkillH3CapabilitiesSynced 校验 h3-* 内置技能已同步 list_models / analyze_video 能力并修正重复编号。
func TestAgentSkillH3CapabilitiesSynced(t *testing.T) {
	packages, err := readDefaultAgentSkillPackages()
	if err != nil {
		t.Fatal(err)
	}
	byRoot := map[string]defaultAgentSkillPackage{}
	for _, pkg := range packages {
		byRoot[strings.Trim(pkg.Root, "/")] = pkg
	}

	gameIntro, ok := byRoot["skills/h3-game-intro-generator"]
	if !ok {
		t.Fatal("missing skills/h3-game-intro-generator")
	}
	if !strings.Contains(gameIntro.Content, "list_models") {
		t.Fatal("h3-game-intro-generator must document list_models capability")
	}
	if strings.Contains(gameIntro.Content, "cannot select or switch models by itself") {
		t.Fatal("h3-game-intro-generator still contains outdated model-selection limitation")
	}

	productAd, ok := byRoot["skills/h3-product-ad-generator.md"]
	if !ok {
		t.Fatal("missing skills/h3-product-ad-generator.md")
	}
	if !strings.Contains(productAd.Content, "list_models") || !strings.Contains(productAd.Content, "analyze_video") {
		t.Fatal("h3-product-ad-generator.md must document list_models and analyze_video capabilities")
	}
	if strings.Contains(productAd.Content, "Agent 只能使用画布当前全局视频模型") {
		t.Fatal("h3-product-ad-generator.md still contains outdated model-selection limitation")
	}
	if strings.Contains(productAd.Content, "4. **每一步都有可见进度**") {
		t.Fatal("h3-product-ad-generator.md still contains duplicate numbered heading 4.")
	}
	if !strings.Contains(productAd.Content, "5. **每一步都有可见进度**") {
		t.Fatal("h3-product-ad-generator.md missing fixed heading 5.")
	}

	brandPromo, ok := byRoot["skills/h3-brand-promo-video-generator.md"]
	if !ok {
		t.Fatal("missing skills/h3-brand-promo-video-generator.md")
	}
	if !strings.Contains(brandPromo.Content, "list_models") || !strings.Contains(brandPromo.Content, "analyze_video") {
		t.Fatal("h3-brand-promo-video-generator.md must document list_models and analyze_video capabilities")
	}
	if strings.Contains(brandPromo.Content, "不要调用未提供的音乐生成、搜索、媒体分析") {
		t.Fatal("h3-brand-promo-video-generator.md still claims no media analysis tool exists")
	}
}
