package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/model"
)

type WecomNotifier struct {
	WebhookURLs   []string
	Timeout       time.Duration
	Retries       int
	Backoff       time.Duration
	KeepSQLMaxLen int
	Logger        *log.Logger
}

func (w *WecomNotifier) formatAlert(event model.SlowEvent) string {
	return fmt.Sprintf(
		"慢查询告警\n时间: %s\n耗时: %.3fs\n锁等待: %.3fs\n扫描行数: %d\n返回行数: %d\n实例: %s\n来源: %s\nSQL: %s",
		event.ExecAt, event.QueryTime, event.LockTime, event.RowsExamined, event.RowsSent, event.InstanceID, event.Source, event.SQL,
	)
}

func (w *WecomNotifier) Notify(ctx context.Context, event model.SlowEvent) error {
	if len(w.WebhookURLs) == 0 {
		return nil
	}
	if w.KeepSQLMaxLen > 0 && len(event.SQL) > w.KeepSQLMaxLen {
		event.SQL = event.SQL[:w.KeepSQLMaxLen] + "...[truncated]"
	}
	message := w.formatAlert(event)
	payload := map[string]any{"msgtype": "text", "text": map[string]string{"content": message}}
	body, _ := json.Marshal(payload)
	client := &http.Client{Timeout: w.Timeout}
	for _, url := range w.WebhookURLs {
		var err error
		for attempt := 0; attempt <= w.Retries; attempt++ {
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			resp, e := client.Do(req)
			if e == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
				resp.Body.Close()
				if w.Logger != nil {
					w.Logger.Printf("[INFO] webhook 发送成功: %s", url)
				}
				err = nil
				break
			}
			if e != nil {
				err = e
			} else {
				err = fmt.Errorf("status %d", resp.StatusCode)
			}
			time.Sleep(w.Backoff * time.Duration(attempt+1))
		}
		if err != nil && w.Logger != nil {
			w.Logger.Printf("[ERROR] webhook 失败: %s, err=%v", url, err)
		}
	}
	return nil
}
