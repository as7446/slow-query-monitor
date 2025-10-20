package tencent_mysql

import (
	"context"
	"log"
	"time"

	cdb "github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/cdb
	"github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common"
	"github.com/tencentcloud/tencentcloud-sdk-go/tencentcloud/common/profile"
	"github.com/tidwall/gjson"

	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/model"
)

type Collector struct {
	SecretID    string
	SecretKey   string
	Region      string
	Endpoint    string
	InstanceIDs []string
	Interval    time.Duration
	Threshold   float64
	Logger      *log.Logger

	client *cdb.Client
	stopCh chan struct{}
}

func (c *Collector) initClient() error {
	cred := common.NewCredential(c.SecretID, c.SecretKey)
	cpf := profile.NewClientProfile()
	if c.Endpoint != "" {
		cpf.HttpProfile.Endpoint = c.Endpoint
	}
	cli, err := cdb.NewClient(cred, c.Region, cpf)
	if err != nil {
		return err
	}
	c.client = cli
	return nil
}

func (c *Collector) Start(ctx context.Context, out chan<- model.SlowEvent) error {
	if c.client == nil {
		if err := c.initClient(); err != nil {
			return err
		}
	}
	c.stopCh = make(chan struct{})
	ticker := time.NewTicker(c.Interval)
	go func() {
		defer ticker.Stop()
		// 初始立即跑一轮
		c.pullOnce(ctx, out)
		for {
			select {
			case <-c.stopCh:
				close(out)
				return
			case <-ticker.C:
				c.pullOnce(ctx, out)
			}
		}
	}()
	return nil
}

func (c *Collector) Stop() error {
	if c.stopCh != nil {
		close(c.stopCh)
	}
	return nil
}

func (c *Collector) pullOnce(ctx context.Context, out chan<- model.SlowEvent) {
	end := time.Now().Unix()
	start := end - int64(c.Interval.Seconds())
	if start <= 0 {
		start = end - 60
	}
	for _, ins := range c.InstanceIDs {
		req := cdb.NewDescribeSlowLogDataRequest()
		req.InstanceId = common.StringPtr(ins)
		st := uint64(start)
		et := uint64(end)
		req.StartTime = &st
		req.EndTime = &et
		resp, err := c.client.DescribeSlowLogData(req)
		if err != nil {
			if c.Logger != nil {
				c.Logger.Printf("[ERROR] Tencent DescribeSlowLogData failed: %v", err)
			}
			continue
		}
		json := resp.ToJsonString()
		// 尝试两种列表字段
		arr := gjson.Get(json, "Response.Items")
		if !arr.Exists() {
			arr = gjson.Get(json, "Response.Data")
		}
		if !arr.Exists() {
			if c.Logger != nil {
				c.Logger.Printf("[WARN] no slowlog items for %s", ins)
			}
			continue
		}
		arr.ForEach(func(_, v gjson.Result) bool {
			qt := v.Get("QueryTime").Float()
			if qt == 0 {
				qt = v.Get("Query_time").Float()
			}
			if qt < c.Threshold {
				return true
			}
			lt := v.Get("LockTime").Float()
			if lt == 0 {
				lt = v.Get("Lock_time").Float()
			}
			re := int(v.Get("RowsExamined").Int())
			if re == 0 {
				re = int(v.Get("Rows_examined").Int())
			}
			rs := int(v.Get("RowsSent").Int())
			if rs == 0 {
				rs = int(v.Get("Rows_sent").Int())
			}
			sql := v.Get("SqlText").String()
			if sql == "" {
				sql = v.Get("Sql").String()
			}
			execAt := v.Get("ExecuteTime").String()
			if execAt == "" {
				execAt = v.Get("Ts").String()
			}
			user := v.Get("User").String()
			if user == "" {
				user = v.Get("UserHost").String()
			}
			db := v.Get("Db").String()
			clientIP := v.Get("Host").String()
			e := model.SlowEvent{
				QueryTime:    qt,
				LockTime:     lt,
				RowsSent:     rs,
				RowsExamined: re,
				SQL:          sql,
				Raw:          v.Raw,
				ExecAt:       execAt,
				Source:       "tencent-mysql",
				InstanceID:   ins,
				DBName:       db,
				User:         user,
				ClientIP:     clientIP,
			}
			select {
			case out <- e:
			case <-ctx.Done():
				return false
			}
			return true
		})
	}
}
