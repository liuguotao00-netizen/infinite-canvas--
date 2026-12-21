package application

import (
	userssvc "mfncanvas/internal/modules/users/service"

	usersdto "mfncanvas/internal/modules/users/dto"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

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
	pythonPackages := map[string]bool{}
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
			if strings.HasPrefix(file.Path, "scripts/") && strings.HasSuffix(strings.ToLower(file.Path), ".py") {
				pythonPackages[pkg.Root] = true
			}
			if utf8.RuneCountInString(file.Path) > userssvc.MaxAgentSkillPathLength {
				t.Fatalf("skill %s file path too long: %s", pkg.Root, file.Path)
			}
			if strings.HasPrefix(file.Path, "/") || strings.Contains(file.Path, "..") {
				t.Fatalf("skill %s file path escapes package: %s", pkg.Root, file.Path)
			}
			if file.Kind == usersdto.AgentSkillFileKindFile && strings.HasSuffix(strings.ToLower(file.Path), ".py") {
				if !strings.Contains(file.Content, "def ") {
					t.Fatalf("python script %s/%s appears invalid", pkg.Root, file.Path)
				}
			}
		}
		// SKILL.md 中引用的 references/scripts 路径必须随包内置，避免出现断链。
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
	for _, root := range []string{"skills/commerce-live-clips", "skills/commerce-unboxing-review"} {
		if !pythonPackages[root] {
			t.Fatalf("expected bundled python script in %s", root)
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
