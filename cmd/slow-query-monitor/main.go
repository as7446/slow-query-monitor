package main

import (
	"context"
	"log"
	"os"

	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/alerts"
	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/collectors/mysql_local"
	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/config"
	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/dedup"
	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/scheduler"
)

func main() {
	cfg := config.Load()
	logger := log.New(os.Stdout, "", log.LstdFlags)
	logger.Printf("[INFO] 启动慢查询监控: providers=%v 阈值=%.2fs dedup=%s", cfg.Providers, cfg.SlowThreshold, cfg.DedupWindow)

	wecom := &alerts.WecomNotifier{
		WebhookURLs:    cfg.WebhookURLs,
		Timeout:       cfg.WebhookTimeout,
		Retries:       cfg.WebhookRetries,
		Backoff:       cfg.WebhookBackoff,
		KeepSQLMaxLen: cfg.KeepSQLMaxLen,
		Logger:        logger,
	}
	notifiers := []alerts.Notifier{wecom}

	collectors := []scheduler.CollectorStarter{}
	for _, p := range cfg.Providers {
		if p == "local-mysql" {
			collectors = append(collectors, &mysql_local.Collector{Path: cfg.SlowLogPath, Poll: cfg.PollInterval, Logger: logger, useInotify: true})
		}
	}

	var d *dedup.Deduper
	if cfg.DedupWindow > 0 {
		d = dedup.NewDeduper(cfg.DedupWindow)
	}

	s := scheduler.New(cfg, logger, d, notifiers, collectors)
	_ = s.Run(context.Background())
}
