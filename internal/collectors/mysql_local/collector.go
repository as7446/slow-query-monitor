package mysql_local

import (
	"context"
	"log"
	"strings"
	"time"

	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/model"
)

type Collector struct {
	Path       string
	Poll       time.Duration
	Logger     *log.Logger
	UseInotify bool
	stopCh     chan struct{}
}

func (c *Collector) Start(ctx context.Context, out chan<- model.SlowEvent) error {
	c.stopCh = make(chan struct{})
	linesCh := make(chan string, 2000)
	go func() {
		var err error
		if c.UseInotify {
			err = (&InotifyTailer{Path: c.Path}).Run(c.stopCh, linesCh)
			if err != nil && c.Logger != nil {
				c.Logger.Printf("[WARN] inotify 失败，切换到 poll: %v", err)
			}
		}
		if !c.UseInotify || err != nil {
			_ = (&PollTailer{Path: c.Path, Interval: c.Poll}).Run(c.stopCh, linesCh)
		}
		close(linesCh)
	}()

	go func() {
		buffer := []string{}
		for l := range linesCh {
			trim := strings.TrimSpace(l)
			if strings.HasPrefix(trim, "# Time:") {
				if len(buffer) > 0 {
					if ev := parseEvent(buffer); ev != nil {
						out <- *ev
					}
					buffer = []string{}
				}
			}
			buffer = append(buffer, l)
		}
		if len(buffer) > 0 {
			if ev := parseEvent(buffer); ev != nil {
				out <- *ev
			}
		}
		close(out)
	}()
	return nil
}

func (c *Collector) Stop() error {
	if c.stopCh != nil {
		close(c.stopCh)
	}
	return nil
}
