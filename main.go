package main

import (
	"bufio"
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

var (
	// 匹配慢查询头部Query_time / Lock_time / Rows_sent / Rows_examined
	queryRe = regexp.MustCompile(`# Query_time:\s*([0-9.]+)\s+Lock_time:\s*([0-9.]+)\s+Rows_sent:\s*(\d+)\s+Rows_examined:\s*(\d+)`)
)

type Config struct {
	SlowLogPath    string
	SlowThreshold  float64
	PollInterval   time.Duration
	WebhookURLs    []string
	WebhookTimeout time.Duration
	WebhookRetries int
	WebhookBackoff time.Duration
	KeepSQLMaxLen  int
	DedupWindow    time.Duration
}

func getEnv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
func mustParseEnvFloat(name string, def float64) float64 {
	if v := os.Getenv(name); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}
func mustParseEnvInt(name string, def int) int {
	if v := os.Getenv(name); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return def
}
func mustParseEnvDurationMs(name string, defMs int) time.Duration {
	if v := os.Getenv(name); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return time.Duration(i) * time.Millisecond
		}
	}
	return time.Duration(defMs) * time.Millisecond
}
func mustParseEnvDurationSec(name string, defSec int) time.Duration {
	if v := os.Getenv(name); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return time.Duration(i) * time.Second
		}
	}
	return time.Duration(defSec) * time.Second
}

func loadConfig() Config {
	webhooks := []string{}
	if w := os.Getenv("WEBHOOK_URL"); w != "" {
		for _, u := range strings.Split(w, ",") {
			trim := strings.TrimSpace(u)
			if trim != "" {
				webhooks = append(webhooks, trim)
			}
		}
	}
	return Config{
		SlowLogPath:    getEnv("SLOW_LOG_PATH", "/var/lib/mysql/slow.log"),
		SlowThreshold:  mustParseEnvFloat("SLOW_THRESHOLD", 1.0),
		PollInterval:   mustParseEnvDurationMs("POLL_INTERVAL_MS", 200),
		WebhookURLs:    webhooks,
		WebhookTimeout: mustParseEnvDurationMs("WEBHOOK_TIMEOUT_MS", 5000),
		WebhookRetries: mustParseEnvInt("WEBHOOK_RETRIES", 3),
		WebhookBackoff: mustParseEnvDurationMs("WEBHOOK_BACKOFF_MS", 500),
		KeepSQLMaxLen:  mustParseEnvInt("KEEP_SQL_MAX_LEN", 2000),
		DedupWindow:    mustParseEnvDurationSec("DEDUP_WINDOW_SEC", 300),
	}
}

type SlowEvent struct {
	QueryTime    float64 `json:"query_time"`
	LockTime     float64 `json:"lock_time"`
	RowsSent     int     `json:"rows_sent"`
	RowsExamined int     `json:"rows_examined"`
	SQL          string  `json:"sql"`
	Raw          string  `json:"raw"`
	ExecAt       string  `json:"exec_at"`
}
type Deduper struct {
	mu    sync.Mutex
	cache map[string]time.Time
	ttl   time.Duration
}

func NewDeduper(ttl time.Duration) *Deduper {
	return &Deduper{
		cache: make(map[string]time.Time),
		ttl:   ttl,
	}
}

// Seen: 归一化 SQL 后哈希，判断是否在 ttl 内已告警过
func (d *Deduper) Seen(sql string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	key := hash(normalizeSQL(sql))
	now := time.Now()
	if t, ok := d.cache[key]; ok {
		if now.Sub(t) < d.ttl {
			return true
		}
	}
	d.cache[key] = now
	return false
}

// Cleanup: 定时清理过期条目，避免内存增长
func (d *Deduper) Cleanup() {
	if d.ttl <= 0 {
		return
	}
	ticker := time.NewTicker(d.ttl)
	defer ticker.Stop()
	for range ticker.C {
		d.mu.Lock()
		now := time.Now()
		for k, t := range d.cache {
			if now.Sub(t) >= d.ttl {
				delete(d.cache, k)
			}
		}
		d.mu.Unlock()
	}
}

func hash(s string) string {
	h := sha1.Sum([]byte(s))
	return fmt.Sprintf("%x", h)
}

// 归一化 SQL合并空白、trim
var wsRe = regexp.MustCompile(`\s+`)

func normalizeSQL(sql string) string {
	return strings.TrimSpace(wsRe.ReplaceAllString(sql, " "))
}

func sendWebhook(cfg Config, logger *log.Logger, event SlowEvent) {
	if len(cfg.WebhookURLs) == 0 {
		return
	}
	message := formatAlert(event)
	payload := map[string]interface{}{
		"msgtype": "text",
		"text":    map[string]string{"content": message},
	}
	body, _ := json.Marshal(payload)

	client := &http.Client{Timeout: cfg.WebhookTimeout}
	for _, url := range cfg.WebhookURLs {
		var err error
		for attempt := 0; attempt <= cfg.WebhookRetries; attempt++ {
			resp, e := client.Post(url, "application/json", bytes.NewReader(body))
			if e == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
				resp.Body.Close()
				logger.Printf("[INFO] webhook 发送成功: %s", url)
				err = nil
				break
			}
			if e != nil {
				err = e
			} else {
				err = fmt.Errorf("status %d", resp.StatusCode)
			}
			time.Sleep(cfg.WebhookBackoff * time.Duration(attempt+1))
		}
		if err != nil {
			logger.Printf("[ERROR] webhook 失败: %s, err=%v", url, err)
		}
	}
}
func formatAlert(event SlowEvent) string {
	return fmt.Sprintf(
		"MySQL 慢查询告警\n时间: %s\n耗时: %.3fs\n锁等待: %.3fs\n扫描行数: %d\n返回行数: %d\nSQL: %s",
		event.ExecAt, event.QueryTime, event.LockTime, event.RowsExamined, event.RowsSent, event.SQL)
}

// Tail 实现inotify + poll fallback
func tailWithInotify(path string, out chan<- string, logger *log.Logger, stop <-chan struct{}) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	// 定位到文件末尾
	file.Seek(0, io.SeekEnd)
	reader := bufio.NewReader(file)

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer watcher.Close()
	if err := watcher.Add(path); err != nil {
		return err
	}

	for {
		select {
		case <-stop:
			return nil
		case ev := <-watcher.Events:
			if ev.Op&fsnotify.Write == fsnotify.Write {
				for {
					line, err := reader.ReadString('\n')
					if err == io.EOF {
						break
					}
					if err != nil {
						return err
					}
					out <- line
				}
			}
		case err := <-watcher.Errors:
			logger.Printf("[ERROR] inotify 错误: %v", err)
		}
	}
}

func tailWithPoll(path string, poll time.Duration, out chan<- string, logger *log.Logger, stop <-chan struct{}) error {
	var file *os.File
	var err error
	open := func() error {
		if file != nil {
			file.Close()
		}
		file, err = os.Open(path)
		if err != nil {
			return err
		}
		_, err = file.Seek(0, io.SeekEnd)
		return err
	}
	if err = open(); err != nil {
		return err
	}
	reader := bufio.NewReader(file)

	for {
		select {
		case <-stop:
			return nil
		default:
		}
		line, err := reader.ReadString('\n')
		if err == io.EOF {
			time.Sleep(poll)
			continue
		}
		if err != nil {
			return err
		}
		out <- line
	}
}

// ---------------- 解析事件 ----------------
// 解析一组行一个事件 bloc 返回 SlowEvent
// 要求传入的 lines 为该事件完整行,通常以 "# Time:" 开头
func parseEvent(lines []string) *SlowEvent {
	raw := strings.Join(lines, "")
	// 取得 Query_time 等统计信息
	m := queryRe.FindStringSubmatch(raw)
	if len(m) < 5 {
		return nil
	}
	qt, _ := strconv.ParseFloat(m[1], 64)
	lt, _ := strconv.ParseFloat(m[2], 64)
	rs, _ := strconv.Atoi(m[3])
	re, _ := strconv.Atoi(m[4])

	// 尝试提取 ExecAt # Time: ...
	execAt := ""
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "# Time:") {
			// 取 "# Time: ... " 后面的部分
			execAt = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "# Time:"))
			break
		}
	}

	// 拼接SQL跳过以 # 开始的元信息行和 SET timestamp 行
	sqlLines := []string{}
	for _, l := range lines {
		trim := strings.TrimSpace(l)
		if trim == "" {
			continue
		}
		low := strings.ToLower(trim)
		if strings.HasPrefix(trim, "#") || strings.HasPrefix(low, "set timestamp=") {
			continue
		}
		sqlLines = append(sqlLines, trim)
	}
	sql := strings.Join(sqlLines, " ")
	sql = strings.TrimSpace(sql)
	if sql == "" {
		return &SlowEvent{
			QueryTime:    qt,
			LockTime:     lt,
			RowsSent:     rs,
			RowsExamined: re,
			SQL:          "",
			Raw:          raw,
			ExecAt:       execAt,
		}
	}
	return &SlowEvent{
		QueryTime:    qt,
		LockTime:     lt,
		RowsSent:     rs,
		RowsExamined: re,
		SQL:          sql,
		Raw:          raw,
		ExecAt:       execAt,
	}
}

// 处理函数
func handleEvent(ev *SlowEvent, cfg Config, logger *log.Logger, deduper *Deduper) {
	if ev == nil {
		return
	}
	if ev.QueryTime < cfg.SlowThreshold {
		return
	}
	// 截断过长 SQL
	if len(ev.SQL) > cfg.KeepSQLMaxLen {
		ev.SQL = ev.SQL[:cfg.KeepSQLMaxLen] + "...[truncated]"
	}
	// 去重判断
	if deduper != nil && deduper.Seen(ev.SQL) {
		logger.Printf("[INFO] 跳过重复慢查询: %.3fs %s", ev.QueryTime, normalizeSQL(ev.SQL))
		return
	}
	logger.Printf("[ALERT] 慢查询 %.3fs 扫描=%d sql=%s", ev.QueryTime, ev.RowsExamined, ev.SQL)
	// 发送 webhook
	go sendWebhook(cfg, logger, *ev)
}

// ---------------- main ----------------
func main() {
	cfg := loadConfig()
	logger := log.New(os.Stdout, "", log.LstdFlags)
	logger.Printf("[INFO] 启动 MySQL 慢查询监控: 文件=%s 阈值=%.2fs dedupWindow=%s",
		cfg.SlowLogPath, cfg.SlowThreshold, cfg.DedupWindow)

	linesCh := make(chan string, 2000)
	stop := make(chan struct{})
	defer close(stop)

	// 启动 tail,inotify 优先,失败 fallback poll
	go func() {
		if err := tailWithInotify(cfg.SlowLogPath, linesCh, logger, stop); err != nil {
			logger.Printf("[WARN] inotify 失败，切换到 poll 模式: %v", err)
			if err2 := tailWithPoll(cfg.SlowLogPath, cfg.PollInterval, linesCh, logger, stop); err2 != nil {
				logger.Fatalf("poll 模式也失败: %v", err2)
			}
		}
	}()

	// deduper
	var deduper *Deduper
	if cfg.DedupWindow > 0 {
		deduper = NewDeduper(cfg.DedupWindow)
		go deduper.Cleanup()
	}

	// buffer 用于收集一条事件的所有行
	buffer := []string{}

	// 读取行并以 "# Time:" 作为事件边界
	for l := range linesCh {
		trim := strings.TrimSpace(l)
		// 如果遇到新的事件起始 "# Time:"，则先提交之前的 buffer
		if strings.HasPrefix(trim, "# Time:") {
			if len(buffer) > 0 {
				ev := parseEvent(buffer)
				handleEvent(ev, cfg, logger, deduper)
				buffer = []string{} // 清空准备收集新事件
			}
		}
		buffer = append(buffer, l)
	}

	// 程序退出前，提交最后一个缓冲
	if len(buffer) > 0 {
		ev := parseEvent(buffer)
		handleEvent(ev, cfg, logger, deduper)
	}
}
