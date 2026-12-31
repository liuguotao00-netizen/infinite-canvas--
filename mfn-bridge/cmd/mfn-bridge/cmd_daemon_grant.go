package main

import (
	"context"
	"encoding/json"
	"fmt"

	"mfncanvas/bridge/internal/cloudapi"
	"mfncanvas/bridge/internal/comfyworker"
	"mfncanvas/bridge/internal/daemon"
	"mfncanvas/bridge/internal/ledger"
	"mfncanvas/bridge/internal/runners/mcphost"
	"mfncanvas/bridge/internal/runners/probe"
)

func runDaemon(ctx context.Context, desktopMode bool) error {
	store, err := openStore()
	if err != nil {
		return err
	}
	return daemon.Run(ctx, store, daemon.Options{
		DesktopMode:   desktopMode,
		ClientVersion: version,
	})
}

func runComfyWorker(ctx context.Context, args []string) error {
	return comfyworker.Run(ctx, args)
}

func runStatus(opts outputOpts) error {
	store, err := openStore()
	if err != nil {
		return err
	}
	b, err := store.LoadBinding()
	if err != nil {
		if opts.JSON {
			return printJSON(map[string]any{"paired": false})
		}
		fmt.Println("状态: 未绑定（请运行 mfn login --server <工作台域名>）")
		return nil
	}
	l, err := ledger.Open(store.Dir())
	if err != nil {
		return err
	}
	defer l.Close()
	grant, _ := l.LoadGrant()
	wc := cloudapi.LoadContext(store.Dir())
	if opts.JSON {
		return printJSON(map[string]any{
			"paired":          true,
			"serverOrigin":    b.ServerOrigin,
			"deviceId":        b.DeviceID,
			"deviceName":      b.DeviceName,
			"userId":          b.UserID,
			"username":        b.Username,
			"keyThumbprint":   b.KeyThumbprint,
			"keystoreStatus":  store.KeystoreStatus(b.ServerOrigin),
			"grantRevision":   grant.GrantRevision,
			"mcpServers":      len(grant.MCPServers),
			"defaultCanvasId": wc.DefaultCanvasID,
		})
	}
	fmt.Printf("服务域: %s\n设备ID: %s\n指纹: %s\n密钥库: %s\n信任版本: v%d\nMCP 白名单服务数: %d\n",
		b.ServerOrigin, b.DeviceID, b.KeyThumbprint, store.KeystoreStatus(b.ServerOrigin), grant.GrantRevision, len(grant.MCPServers))
	if wc.DefaultCanvasID != "" {
		fmt.Printf("默认画布: %s\n", wc.DefaultCanvasID)
	}
	return nil
}

func runDoctor(ctx context.Context, opts outputOpts) error {
	store, err := openStore()
	if err != nil {
		return err
	}
	ks := "none"
	if b, err := store.LoadBinding(); err == nil {
		ks = store.KeystoreStatus(b.ServerOrigin)
	}
	p := probe.DetectWithHome(ctx, store.Dir(), ks)
	cfg, cerr := mcphost.LoadConfig(store.Dir())
	if opts.JSON {
		res := map[string]any{
			"probe":           p,
			"localMcpServers": len(cfg.Servers),
		}
		if cerr != nil {
			res["mcpConfigWarning"] = cerr.Error()
		}
		return printJSON(res)
	}
	raw, _ := json.MarshalIndent(p, "", "  ")
	fmt.Println(string(raw))
	if cerr != nil {
		fmt.Printf("MCP 配置警告: %v\n", cerr)
	} else {
		fmt.Printf("本地 MCP 配置数: %d (%s)\n", len(cfg.Servers), mcphost.ConfigPath(store.Dir()))
	}
	return nil
}
