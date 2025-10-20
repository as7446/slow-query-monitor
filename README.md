# Slow Query Monitor (MySQL local + Tencent Cloud MySQL, Redis-ready)

一个轻量的慢查询监控与告警工具，支持：
- 本地 MySQL 慢日志（tail 文件，inotify + 轮询回退）
- 腾讯云 MySQL（CDB/TDSQL-C）慢查询拉取（DescribeSlowLogData 轮询）
- 未来将支持 Redis SLOWLOG（已在架构上预留）

特性
- 模块化：Collector（数据源） / Notifier（告警） / Scheduler（调度）
- 阈值过滤、SQL 去重（归一化 + TTL）
- 企业微信机器人 Webhook 告警（可扩展钉钉/邮件）
- 纯环境变量配置，适合容器化与 Sidecar 部署

目录结构（关键）
- cmd/slow-query-monitor：入口
- internal/collectors
  - mysql_local：本地 MySQL 慢日志 Tail + 解析
  - tencent_mysql：腾讯云 MySQL 慢查询轮询采集
- internal/alerts：通知器（WeCom）
- internal/config：环境变量加载
- internal/dedup：去重器
- internal/scheduler：调度器

构建
- 本地构建：
  - go build ./cmd/slow-query-monitor
- Docker：
  - docker build -t slow-query-monitor:latest .

环境变量配置
通用
- PROVIDERS：启用的数据源，逗号分隔，可选：local-mysql,tencent-mysql（默认：local-mysql）
- WEBHOOK_URL：企业微信机器人 webhook，支持多个逗号分隔
- WEBHOOK_TIMEOUT_MS：Webhook 请求超时（默认 5000）
- WEBHOOK_RETRIES：失败重试次数（默认 3）
- WEBHOOK_BACKOFF_MS：指数退避基数（默认 500）
- KEEP_SQL_MAX_LEN：SQL 截断长度（默认 2000）
- DEDUP_WINDOW_SEC：相同 SQL 告警去重窗口（默认 300）
- SLOW_THRESHOLD：统一慢阈值（秒）。对 local-mysql 生效；tencent-mysql 有独立阈值（见下）。

Local MySQL（文件 tail）
- SLOW_LOG_PATH：慢日志路径（默认 /var/lib/mysql/slow.log）
- POLL_INTERVAL_MS：轮询间隔（inotify 失败回退时生效，默认 200）

Tencent MySQL（API 轮询）
- 认证与区域（两套前缀均可）：
  - TENCENT_SECRET_ID 或 TENCENTCLOUD_SECRET_ID
  - TENCENT_SECRET_KEY 或 TENCENTCLOUD_SECRET_KEY
  - TENCENT_REGION 或 TENCENTCLOUD_REGION（默认 na-ashburn）
- 拉取参数：
  - TENCENT_INSTANCE_IDS：实例 ID 列表，逗号分隔（如 cdb-xxxxx,cdb-yyyyy）
  - TENCENT_PULL_INTERVAL_SEC：拉取频率与窗口（默认 30）
  - TENCENT_SLOW_THRESHOLD_SEC：云侧慢阈值（默认 0.5）
  - TENCENT_CDB_ENDPOINT：可选自定义 endpoint（为空用 SDK 默认）

运行示例
仅本地 MySQL 慢日志
- PROVIDERS=local-mysql \
  SLOW_LOG_PATH=/var/lib/mysql/slow.log \
  SLOW_THRESHOLD=1.0 \
  POLL_INTERVAL_MS=200 \
  WEBHOOK_URL=https://qyapi.weixin.qq.com/robot/send?key=xxxx \
  DEDUP_WINDOW_SEC=300 \
  ./slow-query-monitor

仅腾讯云 MySQL 慢查询
- PROVIDERS=tencent-mysql \
  TENCENT_SECRET_ID=xxx \
  TENCENT_SECRET_KEY=yyy \
  TENCENT_REGION=ap-guangzhou \
  TENCENT_INSTANCE_IDS=cdb-xxxxx,cdb-yyyyy \
  TENCENT_PULL_INTERVAL_SEC=30 \
  TENCENT_SLOW_THRESHOLD_SEC=0.5 \
  WEBHOOK_URL=https://qyapi.weixin.qq.com/robot/send?key=xxxx \
  DEDUP_WINDOW_SEC=300 \
  ./slow-query-monitor

同时开启本地 + 腾讯云
- PROVIDERS=local-mysql,tencent-mysql \
  SLOW_LOG_PATH=/var/lib/mysql/slow.log \
  SLOW_THRESHOLD=1.0 \
  POLL_INTERVAL_MS=200 \
  TENCENT_SECRET_ID=xxx \
  TENCENT_SECRET_KEY=yyy \
  TENCENT_REGION=na-ashburn \
  TENCENT_INSTANCE_IDS=cdb-xxxxx \
  TENCENT_PULL_INTERVAL_SEC=30 \
  TENCENT_SLOW_THRESHOLD_SEC=0.5 \
  WEBHOOK_URL=https://qyapi.weixin.qq.com/robot/send?key=xxxx \
  DEDUP_WINDOW_SEC=300 \
  ./slow-query-monitor

Docker 运行
- 本地慢日志：需要将宿主机慢日志文件挂载到容器内相同路径
  - docker run --rm \
    -e PROVIDERS=local-mysql \
    -e SLOW_LOG_PATH=/var/lib/mysql/slow.log \
    -e SLOW_THRESHOLD=1.0 \
    -e POLL_INTERVAL_MS=200 \
    -e WEBHOOK_URL=https://qyapi.weixin.qq.com/robot/send?key=xxxx \
    -e DEDUP_WINDOW_SEC=300 \
    -v /var/lib/mysql/slow.log:/var/lib/mysql/slow.log:ro \
    slow-query-monitor:latest
- 腾讯云：无需挂载文件，只需配置凭据与实例 ID
  - docker run --rm \
    -e PROVIDERS=tencent-mysql \
    -e TENCENT_SECRET_ID=xxx \
    -e TENCENT_SECRET_KEY=yyy \
    -e TENCENT_REGION=na-ashburn \
    -e TENCENT_INSTANCE_IDS=cdb-xxxxx \
    -e TENCENT_PULL_INTERVAL_SEC=30 \
    -e TENCENT_SLOW_THRESHOLD_SEC=0.5 \
    -e WEBHOOK_URL=https://qyapi.weixin.qq.com/robot/send?key=xxxx \
    -e DEDUP_WINDOW_SEC=300 \
    slow-query-monitor:latest

输出示例（WeCom 文本）
- 慢查询告警
  时间: 2025-10-20 08:00:00
  耗时: 0.865s
  锁等待: 0.010s
  扫描行数: 12540
  返回行数: 2
  实例: cdb-xxxxx
  来源: tencent-mysql
  SQL: SELECT ...

实现说明
- local-mysql：以 "# Time:" 作为慢日志事件边界，解析 Query_time / Lock_time / Rows_sent / Rows_examined 等并组装 SlowEvent。
- tencent-mysql：DescribeSlowLogData 每次按 Interval 窗口拉取，结果经 gjson 解析为 SlowEvent。去重由应用侧 Deduper 完成。
- Notifier：企业微信机器人 webhook，支持重试与指数退避，SQL 超长截断。

Roadmap
- Redis SLOWLOG 采集器（go-redis v9），支持阈值与去重。
- 更多通知器：钉钉、邮件。

