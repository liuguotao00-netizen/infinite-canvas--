package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("用法: migrate <up|down|status> [-target=<version>] [--allow-destructive]")
	}
	command := strings.ToLower(strings.TrimSpace(args[0]))
	switch command {
	case "up", "down", "status":
	default:
		return fmt.Errorf("未知命令 %q（可用: up|down|status）", command)
	}
	fs := flag.NewFlagSet("migrate "+command, flag.ContinueOnError)
	target := fs.Int64("target", -1, "目标版本号（up 默认最新；down 默认回滚 1 版；status 不支持）")
	allowDestructive := fs.Bool("allow-destructive", false, "允许破坏性回滚（首版 down 或 -target=0 清空全部）")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("存在多余参数: %s", strings.Join(fs.Args(), " "))
	}
	targetSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "target" {
			targetSet = true
		}
	})
	switch command {
	case "up":
		if targetSet && *target <= 0 {
			return errors.New("up -target 必须 >= 1")
		}
	case "down":
		if targetSet && *target < 0 {
			return errors.New("down -target 不能为负数")
		}
	case "status":
		if targetSet || *allowDestructive {
			return errors.New("status 不支持 -target 或 --allow-destructive 参数")
		}
	}
	if err := config.Load(); err != nil {
		return err
	}
	cfg := config.Cfg
	db, err := database.Open(cfg.StorageDriver, cfg.DatabaseDSN)
	if err != nil {
		return err
	}
	defer database.Close(db)
	// 迁移入口使用进程根上下文并响应中断信号；短操作由各仓储自行约束超时。
	ctx, stop := signal.NotifyContext(kernel.RootContext(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch command {
	case "up":
		if targetSet {
			return database.UpTo(ctx, db, *target)
		}
		return database.Up(ctx, db)
	case "down":
		current, err := database.CurrentVersion(ctx, db)
		if err != nil {
			return err
		}
		if !targetSet {
			if current <= 0 {
				return errors.New("数据库尚未应用任何迁移，无需回滚")
			}
			if current == 1 && !destructiveAllowed(*allowDestructive) {
				return destructiveDownError("首版 down 会删除全部表")
			}
			return database.Down(ctx, db)
		}
		if *target >= current {
			return fmt.Errorf("down -target=%d 必须小于当前版本 %d", *target, current)
		}
		isDestructive := *target == 0
		if isDestructive && !destructiveAllowed(*allowDestructive) {
			return destructiveDownError("down -target=0 会清空全部表")
		}
		return database.DownTo(ctx, db, *target)
	case "status":
		items, err := database.Status(ctx, db)
		if err != nil {
			return err
		}
		current, err := database.CurrentVersion(ctx, db)
		if err != nil {
			return err
		}
		latest, _ := database.LatestVersion()
		fmt.Printf("current=%d latest=%d\n", current, latest)
		for _, item := range items {
			applied := "-"
			if !item.AppliedAt.IsZero() {
				applied = item.AppliedAt.Format("2006-01-02 15:04:05")
			}
			fmt.Printf("%-8s %05d %-24s %s\n", item.State, item.Version, item.Source, applied)
		}
		return nil
	default:
		return fmt.Errorf("未知命令 %q（可用: up|down|status）", command)
	}
}

func destructiveAllowed(flagValue bool) bool {
	if flagValue {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("MIGRATE_ALLOW_DESTRUCTIVE"))) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func destructiveDownError(reason string) error {
	return fmt.Errorf("%s；如确认清空请显式传入 --allow-destructive 或设置 MIGRATE_ALLOW_DESTRUCTIVE=1", reason)
}
