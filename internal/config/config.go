package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Providers      []string
	SlowLogPath    string
	PollInterval   time.Duration
	SlowThreshold  float64
	KeepSQLMaxLen  int
	DedupWindow    time.Duration
	WebhookURLs    []string
	WebhookTimeout time.Duration
	WebhookRetries int
	WebhookBackoff time.Duration

	// Tencent Cloud MySQL
	TencentSecretID      string
	TencentSecretKey     string
	TencentRegion        string
	TencentEndpoint      string
	TencentInstanceIDs   []string
	TencentPullInterval  time.Duration
	TencentSlowThreshold float64
}

func getEnv(k, def string) string { if v := os.Getenv(k); v != "" { return v }; return def }
func mustParseFloat(k string, def float64) float64 { if v := os.Getenv(k); v != "" { if f, err := strconv.ParseFloat(v, 64); err==nil { return f } }; return def }
func mustParseInt(k string, def int) int { if v := os.Getenv(k); v != "" { if i, err := strconv.Atoi(v); err==nil { return i } }; return def }
func mustParseDurMs(k string, defMs int) time.Duration { if v := os.Getenv(k); v != "" { if i, err := strconv.Atoi(v); err==nil { return time.Duration(i)*time.Millisecond } }; return time.Duration(defMs)*time.Millisecond }
func mustParseDurSec(k string, defSec int) time.Duration { if v := os.Getenv(k); v != "" { if i, err := strconv.Atoi(v); err==nil { return time.Duration(i)*time.Second } }; return time.Duration(defSec)*time.Second }

func Load() Config {
	webhooks := []string{}
	if w := os.Getenv("WEBHOOK_URL"); w != "" {
		for _, u := range strings.Split(w, ",") {
			if trim := strings.TrimSpace(u); trim != "" { webhooks = append(webhooks, trim) }
		}
	}
	providers := []string{}
	if p := os.Getenv("PROVIDERS"); p != "" {
		for _, s := range strings.Split(p, ",") {
			if trim := strings.TrimSpace(s); trim != "" { providers = append(providers, trim) }
		}
	}
	if len(providers) == 0 { providers = []string{"local-mysql"} }

	// tencent envs (allow both TENCENT_* and TENCENTCLOUD_*)
	secretID := getFirstNonEmpty(os.Getenv("TENCENT_SECRET_ID"), os.Getenv("TENCENTCLOUD_SECRET_ID"))
	secretKey := getFirstNonEmpty(os.Getenv("TENCENT_SECRET_KEY"), os.Getenv("TENCENTCLOUD_SECRET_KEY"))
	region := getFirstNonEmpty(os.Getenv("TENCENT_REGION"), os.Getenv("TENCENTCLOUD_REGION"))
	endpoint := getEnv("TENCENT_CDB_ENDPOINT", "")
	instanceIDs := []string{}
	if ids := os.Getenv("TENCENT_INSTANCE_IDS"); ids != "" {
		for _, s := range strings.Split(ids, ",") {
			if trim := strings.TrimSpace(s); trim != "" { instanceIDs = append(instanceIDs, trim) }
		}
	}

	return Config{
		Providers:      providers,
		SlowLogPath:    getEnv("SLOW_LOG_PATH", "/var/lib/mysql/slow.log"),
		PollInterval:   mustParseDurMs("POLL_INTERVAL_MS", 200),
		SlowThreshold:  mustParseFloat("SLOW_THRESHOLD", 1.0),
		KeepSQLMaxLen:  mustParseInt("KEEP_SQL_MAX_LEN", 2000),
		DedupWindow:    mustParseDurSec("DEDUP_WINDOW_SEC", 300),
		WebhookURLs:    webhooks,
		WebhookTimeout: mustParseDurMs("WEBHOOK_TIMEOUT_MS", 5000),
		WebhookRetries: mustParseInt("WEBHOOK_RETRIES", 3),
		WebhookBackoff: mustParseDurMs("WEBHOOK_BACKOFF_MS", 500),
		TencentSecretID:      secretID,
		TencentSecretKey:     secretKey,
		TencentRegion:        region,
		TencentEndpoint:      endpoint,
		TencentInstanceIDs:   instanceIDs,
		TencentPullInterval:  mustParseDurSec("TENCENT_PULL_INTERVAL_SEC", 60),
		TencentSlowThreshold: mustParseFloat("TENCENT_SLOW_THRESHOLD_SEC", 1.0),
	}
}

func getFirstNonEmpty(vals ...string) string {
	for _, v := range vals { if strings.TrimSpace(v) != "" { return v } }
	return ""
}
