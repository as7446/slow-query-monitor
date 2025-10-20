package scheduler

import (
	"context"
	"log"
	"sync"

	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/alerts"
	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/config"
	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/dedup"
	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/model"
)

type CollectorStarter interface {
	Start(ctx context.Context, out chan<- model.SlowEvent) error
	Stop() error
}

type Scheduler struct {
	Collectors []CollectorStarter
	Notifiers  []alerts.Notifier
	Deduper    *dedup.Deduper
	Cfg        config.Config
	Logger     *log.Logger
}

func New(cfg config.Config, logger *log.Logger, d *dedup.Deduper, notifiers []alerts.Notifier, collectors []CollectorStarter) *Scheduler {
	return &Scheduler{Cfg: cfg, Logger: logger, Deduper: d, Notifiers: notifiers, Collectors: collectors}
}

func (s *Scheduler) Run(ctx context.Context) error {
	if s.Deduper != nil { go s.Deduper.Cleanup() }
	var wg sync.WaitGroup
	for _, c := range s.Collectors {
		wg.Add(1)
		out := make(chan model.SlowEvent, 1024)
		go func(c CollectorStarter, out <-chan model.SlowEvent) {
			defer wg.Done()
			for ev := range out {
				if ev.QueryTime < s.Cfg.SlowThreshold { continue }
				if s.Deduper != nil && s.Deduper.Seen(ev.SQL) { if s.Logger != nil { s.Logger.Printf("[INFO] 跳过重复慢查询: %.3fs", ev.QueryTime) }; continue }
				for _, n := range s.Notifiers { _ = n.Notify(ctx, ev) }
			}
		}(c, out)
		_ = c.Start(ctx, out)
	}
	wg.Wait()
	return nil
}
