package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"

	"mfncanvas/bridge/internal/updater"
)

// runUpdate 检查 mfn-bridge 新版本，或在非 --check 模式下完成 SHA256SUMS 校验与原子原地自更新。
func runUpdate(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	checkOnly := fs.Bool("check", false, "仅检查版本差异，不下载或覆盖当前二进制")
	targetVer := fs.String("version", "", "显式指定目标版本号（默认自动探测发布源最新版本）")
	baseURL := fs.String("base-url", strings.TrimSpace(os.Getenv("MFN_BRIDGE_BASE_URL")), "自定义发布镜像源 URL")
	serverURL := fs.String("server", "", "从指定工作台站点读取期望版本号（默认复用已绑定站点）")
	force := fs.Bool("force", false, "即使当前已是相同或更高版本也强制重新下载替换")
	if err := parseCommandArgs(fs, args, 0); err != nil {
		return err
	}

	wantVer := strings.TrimPrefix(strings.TrimSpace(*targetVer), "v")
	origin := strings.TrimRight(strings.TrimSpace(*serverURL), "/")
	if origin == "" {
		if store, err := openStore(); err == nil {
			if binding, bErr := store.LoadBinding(); bErr == nil && binding != nil {
				origin = strings.TrimRight(strings.TrimSpace(binding.ServerOrigin), "/")
			}
		}
	}
	if wantVer == "" && origin != "" {
		if sv, err := updater.FetchServerSkillVersion(ctx, origin); err == nil {
			wantVer = strings.TrimPrefix(strings.TrimSpace(sv), "v")
		}
	}

	resolvedBase := strings.TrimRight(strings.TrimSpace(*baseURL), "/")
	if resolvedBase == "" {
		verForURL := wantVer
		if verForURL == "" {
			verForURL = version
		}
		resolvedBase = fmt.Sprintf("%s/v%s", updater.DefaultReleaseBaseURL, strings.TrimPrefix(verForURL, "v"))
	}

	// 纯检查模式：优先读取发布源 SHA256SUMS；若离线或未配置公开发布源，回退返回站点期望版本差异与升级提示。
	info, resolveErr := updater.ResolveRelease(ctx, resolvedBase, wantVer, runtime.GOOS, runtime.GOARCH)
	if resolveErr != nil {
		if *checkOnly && wantVer != "" {
			cmp := updater.CompareSemver(version, wantVer)
			payload := map[string]any{
				"currentVersion": version,
				"latestVersion":  wantVer,
				"updateNeeded":   cmp < 0,
				"baseUrl":        resolvedBase,
				"hint":           updater.SelfUpdateHint(resolvedBase, wantVer),
			}
			if opts.JSON {
				return printJSON(payload)
			}
			if opts.Quiet {
				fmt.Println(wantVer)
				return nil
			}
			if cmp < 0 {
				fmt.Printf("发现服务端期望版本 v%s（当前 v%s）\n%s\n", wantVer, version, updater.SelfUpdateHint(resolvedBase, wantVer))
			} else {
				fmt.Printf("当前已是最新版本 v%s（服务端期望 v%s）\n", version, wantVer)
			}
			return nil
		}
		return fmt.Errorf("检查更新失败: %w\n%s", resolveErr, updater.SelfUpdateHint(resolvedBase, wantVer))
	}

	cmp := updater.CompareSemver(version, info.Version)
	updateNeeded := cmp < 0

	if *checkOnly {
		payload := map[string]any{
			"currentVersion": version,
			"latestVersion":  info.Version,
			"updateNeeded":   updateNeeded,
			"filename":       info.Filename,
			"downloadUrl":    info.DownloadURL,
			"checksumsUrl":   info.ChecksumsURL,
		}
		if opts.JSON {
			return printJSON(payload)
		}
		if opts.Quiet {
			fmt.Println(info.Version)
			return nil
		}
		if updateNeeded {
			fmt.Printf("发现新版本: v%s -> v%s\n运行 `mfn update` 立即校验升级，或手动执行：\n%s\n", version, info.Version, updater.SelfUpdateHint(info.BaseURL, info.Version))
		} else {
			fmt.Printf("当前已是最新版本: v%s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		}
		return nil
	}

	if !updateNeeded && !*force {
		if opts.JSON {
			return printJSON(map[string]any{
				"updated":        false,
				"currentVersion": version,
				"latestVersion":  info.Version,
			})
		}
		if opts.Quiet {
			fmt.Println(version)
			return nil
		}
		fmt.Printf("当前已是最新版本: v%s（如需强制重装可加 --force）\n", version)
		return nil
	}

	if !opts.JSON && !opts.Quiet {
		fmt.Printf("正在下载并校验 %s ...\n", info.Filename)
	}
	if err := updater.ApplySelfUpdate(ctx, info); err != nil {
		return fmt.Errorf("自更新失败: %w\n%s", err, updater.SelfUpdateHint(info.BaseURL, info.Version))
	}

	if opts.JSON {
		return printJSON(map[string]any{
			"updated":         true,
			"previousVersion": version,
			"version":         info.Version,
			"filename":        info.Filename,
		})
	}
	if opts.Quiet {
		fmt.Println(info.Version)
		return nil
	}
	fmt.Printf("更新完成: v%s -> v%s\n", version, info.Version)
	return nil
}
