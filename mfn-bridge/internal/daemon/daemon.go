// Package daemon 编排无头守护进程（mfn start）与桌面端 Sidecar（mfn desktop-serve）生命周期。
package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"sync"

	"mfncanvas/bridge/internal/cloudapi"
	"mfncanvas/bridge/internal/gate"
	"mfncanvas/bridge/internal/identity"
	"mfncanvas/bridge/internal/ipc"
	"mfncanvas/bridge/internal/ledger"
	"mfncanvas/bridge/internal/protocol"
	"mfncanvas/bridge/internal/transport"
)

type Options struct {
	DesktopMode   bool
	ClientVersion string
}

// Run 启动单实例守护进程，托管本地 SQLite WAL 账本、两阶段安全门、WSS 反向通道与可选的桌面端 IPC 服务。
func Run(ctx context.Context, store *identity.Store, opts Options) error {
	lock, err := ledger.AcquireSingletonLock(store.Dir())
	if err != nil {
		return err
	}
	defer lock.Release()

	l, err := ledger.Open(store.Dir())
	if err != nil {
		return err
	}
	defer l.Close()

	bootID, _ := protocol.GenerateOpaqueToken("boot_", 8)
	daemonID, _ := protocol.GenerateOpaqueToken("dmn_", 8)
	ks := ""
	serverOrigin := ""
	if b, err := store.LoadBinding(); err == nil && b != nil {
		ks = store.KeystoreStatus(b.ServerOrigin)
		serverOrigin = b.ServerOrigin
	}
	g := gate.New(store.Dir(), l, bootID, daemonID, ks, nil)
	defer g.Shutdown()
	g.SetServerOrigin(serverOrigin)
	client := transport.NewClient(store, l, g, bootID, daemonID)
	g.SetSender(client.SendMessage)

	if opts.DesktopMode {
		secret, err := protocol.GenerateOpaqueToken("ipc_", 24)
		if err != nil {
			return err
		}
		var pairMu sync.Mutex
		var cancelPrevPair context.CancelFunc
		ipcSrv := ipc.NewServer(store, l, g, client, secret, func(origin string) (map[string]any, error) {
			pairMu.Lock()
			if cancelPrevPair != nil {
				cancelPrevPair()
			}
			pairCtx, pairCancel := context.WithCancel(ctx)
			cancelPrevPair = pairCancel
			pairMu.Unlock()

			var (
				loopback      *cloudapi.LoopbackCallbackServer
				callbackURL   string
				callbackState string
			)
			if cb, cbErr := cloudapi.StartLoopbackCallback(pairCtx); cbErr == nil {
				loopback = cb
				callbackURL = cb.CallbackURL()
				callbackState = cb.State()
			}
			sess, err := cloudapi.InitiatePairing(pairCtx, store, origin, "", opts.ClientVersion, callbackURL, callbackState)
			if err != nil {
				if loopback != nil {
					loopback.Close()
				}
				pairCancel()
				return nil, err
			}
			if openErr := ipc.OpenSystemBrowser(sess.AuthorizeURL); openErr != nil {
				if loopback != nil {
					loopback.Close()
				}
				pairCancel()
				return nil, openErr
			}
			go func() {
				defer pairCancel()
				if loopback != nil {
					defer loopback.Close()
				}
				_ = cloudapi.CompletePairing(pairCtx, store, sess, loopback)
			}()
			return map[string]any{
				"authorizeUrl":  sess.AuthorizeURL,
				"keyThumbprint": sess.KeyThumbprint,
			}, nil
		})
		hs, err := ipcSrv.Listen(ctx, store.Dir())
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(hs)
		// 跨端冻结契约：desktop-serve 启动后必须在 stdout 首行打印 MFN_BRIDGE_IPC=<handshake JSON>。
		fmt.Println("MFN_BRIDGE_IPC=" + string(raw))
		_ = os.Stdout.Sync()
	} else {
		slog.Info("mfn-bridge daemon started", "version", opts.ClientVersion, "home", store.Dir())
	}

	client.Run(ctx)
	return nil
}
