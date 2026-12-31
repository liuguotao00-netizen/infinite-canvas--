package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"

	"mfncanvas/bridge/internal/cloudapi"
	"mfncanvas/bridge/internal/ipc"
)

func runLogin(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	server := fs.String("server", "", "没烦恼工作台域名（也可通过 MFN_SERVER 环境变量设置）")
	name := fs.String("name", "", "设备显示名称")
	noOpen := fs.Bool("no-browser", false, "不自动打开浏览器（无头服务器）")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	origin := cloudapi.ResolveServerOrigin(*server)
	if origin == "" {
		return badArgs("请指定 --server <工作台域名> 或设置 MFN_SERVER 环境变量")
	}
	store, err := openStore()
	if err != nil {
		return err
	}
	var (
		loopback      *cloudapi.LoopbackCallbackServer
		callbackURL   string
		callbackState string
	)
	if !*noOpen {
		if cb, cbErr := cloudapi.StartLoopbackCallback(ctx); cbErr == nil {
			loopback = cb
			defer loopback.Close()
			callbackURL = cb.CallbackURL()
			callbackState = cb.State()
		}
	}
	sess, err := cloudapi.InitiatePairing(ctx, store, origin, *name, version, callbackURL, callbackState)
	if err != nil {
		return err
	}
	if !opts.Quiet {
		if *noOpen {
			fmt.Printf("设备指纹: %s\n请在任意已登录没烦恼工作台的浏览器中打开以下链接并点击「允许授权」:\n  %s\n\n等待网页授权中…\n",
				sess.KeyThumbprint, sess.AuthorizeURL)
		} else {
			fmt.Printf("设备指纹: %s\n正在打开浏览器授权确认页（如未自动弹出请手动访问）:\n  %s\n\n等待浏览器确认中…\n",
				sess.KeyThumbprint, sess.AuthorizeURL)
		}
	}
	if !*noOpen {
		if openErr := ipc.OpenSystemBrowser(sess.AuthorizeURL); openErr != nil {
			return openErr
		}
	}
	if err := cloudapi.CompletePairing(ctx, store, sess, loopback); err != nil {
		return err
	}
	if opts.JSON {
		b, _ := store.LoadBinding()
		return printJSON(map[string]any{"ok": true, "binding": b})
	}
	if !opts.Quiet {
		fmt.Println("绑定成功！可运行 `mfn whoami` 验证账号，或 `mfn start` 启动后台守护进程。")
	}
	return nil
}

func runAccount(ctx context.Context, args []string, opts outputOpts) error {
	if len(args) == 0 {
		return badArgs("用法: mfn account <whoami|balance>")
	}
	switch args[0] {
	case "whoami":
		return runWhoAmI(ctx, opts)
	case "balance":
		return runBalance(ctx, opts)
	default:
		return badArgs("未知 account 子命令: %s（可选：whoami | balance）", args[0])
	}
}

func runWhoAmI(ctx context.Context, opts outputOpts) error {
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, "/whoami", nil)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var res struct {
		UserID          string `json:"userId"`
		Username        string `json:"username"`
		UserDisplayName string `json:"userDisplayName"`
		UserEmail       string `json:"userEmail"`
		Role            string `json:"role"`
		DeviceID        string `json:"deviceId"`
		DeviceName      string `json:"deviceName"`
		GrantRevision   int64  `json:"grantRevision"`
		Wallet          *struct {
			BalanceCredits float64 `json:"balanceCredits"`
			FrozenCredits  float64 `json:"frozenCredits"`
			CreditsEnabled bool    `json:"creditsEnabled"`
		} `json:"wallet"`
	}
	_ = json.Unmarshal(raw, &res)
	if opts.Quiet {
		fmt.Println(res.UserID)
		return nil
	}
	b, _ := client.Binding()
	display := res.UserDisplayName
	if display == "" {
		display = res.Username
	}
	fmt.Printf("账号: %s (@%s)\n", display, res.Username)
	if res.UserEmail != "" {
		fmt.Printf("邮箱: %s\n", res.UserEmail)
	}
	fmt.Printf("角色: %s\n", res.Role)
	fmt.Printf("用户 ID: %s\n", res.UserID)
	if b != nil {
		fmt.Printf("站点: %s\n", b.ServerOrigin)
	}
	fmt.Printf("设备: %s (%s)\n", res.DeviceName, res.DeviceID)
	if res.Wallet != nil {
		if res.Wallet.CreditsEnabled {
			fmt.Printf("算力余额: %.2f（冻结 %.2f）\n", res.Wallet.BalanceCredits, res.Wallet.FrozenCredits)
		} else {
			fmt.Println("算力余额: 计费未开启")
		}
	}
	return nil
}

func runBalance(ctx context.Context, opts outputOpts) error {
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, "/wallet/balance", nil)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var bal struct {
		BalanceCredits      float64 `json:"balanceCredits"`
		FrozenCredits       float64 `json:"frozenCredits"`
		BalanceMicrocredits int64   `json:"balanceMicrocredits"`
		FrozenMicrocredits  int64   `json:"frozenMicrocredits"`
		CreditsEnabled      bool    `json:"creditsEnabled"`
	}
	_ = json.Unmarshal(raw, &bal)
	if opts.Quiet {
		fmt.Printf("%.2f\n", bal.BalanceCredits)
		return nil
	}
	if !bal.CreditsEnabled {
		fmt.Println("当前站点未开启算力积分计费。")
		return nil
	}
	fmt.Printf("可用算力积分: %.2f\n冻结算力积分: %.2f\n", bal.BalanceCredits, bal.FrozenCredits)
	return nil
}

func runLogout(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("logout", flag.ContinueOnError)
	remote := fs.Bool("remote", false, "同时吊销云端设备授权")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	remoteRevoked := false
	if *remote {
		if _, err := client.DoRaw(ctx, http.MethodPost, "/unpair", nil); err == nil {
			remoteRevoked = true
		}
	}
	if err := store.ClearBinding(); err != nil {
		return err
	}
	if opts.JSON {
		return printJSON(map[string]any{"ok": true, "remoteRevoked": remoteRevoked})
	}
	if !opts.Quiet {
		if *remote {
			fmt.Printf("已清除本地凭证（云端吊销：%v）。\n", remoteRevoked)
		} else {
			fmt.Println("已清除本地绑定凭证。")
		}
	}
	return nil
}

func runContext(args []string, opts outputOpts) error {
	sub := "show"
	if len(args) > 0 {
		sub = args[0]
	}
	store, err := openStore()
	if err != nil {
		return err
	}
	switch sub {
	case "show":
		ctxData := cloudapi.LoadContext(store.Dir())
		effectiveCanvas := cloudapi.ResolveCanvasID(store.Dir(), "")
		if opts.JSON {
			return printJSON(map[string]any{
				"defaultCanvasId":       effectiveCanvas,
				"defaultConversationId": ctxData.DefaultConversationID,
				"stored":                ctxData,
			})
		}
		if opts.Quiet {
			fmt.Println(effectiveCanvas)
			return nil
		}
		if effectiveCanvas == "" {
			effectiveCanvas = "（未设置，可用 `mfn canvas use <canvasId>` 指定或设置 MFN_CANVAS_ID）"
		}
		fmt.Printf("默认画布: %s\n默认协作会话: %s\n", effectiveCanvas, ctxData.DefaultConversationID)
		return nil
	case "clear":
		if err := cloudapi.SaveContext(store.Dir(), cloudapi.WorkingContext{}); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(map[string]bool{"ok": true})
		}
		if !opts.Quiet {
			fmt.Println("已清空本地默认上下文。")
		}
		return nil
	default:
		return badArgs("用法: mfn context <show|clear>")
	}
}
