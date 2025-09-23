# MySQL 慢查询监控工具

基于 Go 开发的轻量级 **MySQL 慢查询监控工具**。  
它通过实时监控 `slow.log` 文件，解析出慢查询 SQL，并根据配置的阈值、去重策略，输出日志或推送到 Webhook。

适用于 **Kubernetes StatefulSet Sidecar** 或 **独立容器** 部署。

---

## 功能特性

- 支持 **inotify** 文件监控（Linux） + **polling fallback** 双模式，可靠性更高
- 解析 MySQL `slow_query_log`，提取完整 SQL、耗时、扫描行数、用户、主机等信息
- 支持告警 **去重**（相同 SQL 短时间内不会重复推送）
- 输出目标可配置：`stdout` 日志 或 Webhook 推送
- 通过环境变量配置，方便容器化部署

---

## 环境变量配置

| 环境变量             | 默认值      | 说明 |
|------------------|-------------|------|
| `SLOW_LOG_PATH`  | `/var/log/mysql/slow.log` | MySQL 慢查询日志路径 |
| `SLOW_THRESHOLD` | `1.0`       | 阈值，单位秒，超过才触发告警 |
| `WEBHOOK_URL`    | *(空)*      | Webhook 地址（支持 HTTP POST），为空则仅输出日志 |
| `DEDUP_ENABLED`  | `true`      | 是否开启 SQL 去重 |
| `DEDUP_TTL`      | `60`        | 去重时间窗口，单位秒 |
| `POLL_INTERVAL`  | `2`         | fallback polling 的检查间隔，单位秒 |

---

## Docker 构建与运行

构建镜像：

```bash
docker build -t mysql-slowlog-monitor:latest .
```
运行容器：
```
docker run --rm \
  -e SLOW_LOG_PATH=/var/log/mysql/slow.log \
  -e SLOW_THRESHOLD=0.5 \
  -e WEBHOOK_URL=http://alertmanager:9093/webhook \
  -v /var/lib/mysql:/var/lib/mysql \
  -v /var/log/mysql:/var/log/mysql \
  mysql-slowlog-monitor:latest
```
Kubernetes Sidecar 部署示例
```yaml
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: mysql
spec:
  serviceName: mysql
  replicas: 1
  selector:
    matchLabels:
      app: mysql
  template:
    metadata:
      labels:
        app: mysql
    spec:
      containers:
      - name: mysql
        image: mysql:8.2
        ports:
        - containerPort: 3306
        volumeMounts:
        - name: mysql-data
          mountPath: /var/lib/mysql
        - name: mysql-logs
          mountPath: /var/log/mysql
        env:
        - name: MYSQL_ROOT_PASSWORD
          value: root123
        - name: MYSQL_SLOW_QUERY_LOG
          value: "ON"
        - name: MYSQL_SLOW_QUERY_LOG_FILE
          value: "/var/log/mysql/slow.log"
        - name: MYSQL_LONG_QUERY_TIME
          value: "0.5"
      - name: slowlog-monitor
        image: mysql-slowlog-monitor:latest
        env:
        - name: SLOW_LOG_PATH
          value: /var/log/mysql/slow.log
        - name: SLOW_THRESHOLD
          value: "0.5"
        - name: WEBHOOK_URL
          value: "http://alertmanager:9093/webhook"
        - name: DEDUP_ENABLED
          value: "true"
        volumeMounts:
        - name: mysql-logs
          mountPath: /var/log/mysql
      volumes:
      - name: mysql-data
        persistentVolumeClaim:
          claimName: mysql-pvc
      - name: mysql-logs
        emptyDir: {}
```
输出示例
```pgsql
2025/09/22 15:40:33 [INFO] 启动 MySQL 慢查询监控: 文件=/var/log/mysql/slow.log 阈值=0.50s dedup=true
2025/09/22 15:41:02 [ALERT] 慢查询 0.568s Rows_examined=254 User=test@10.20.16.100
SQL=SELECT id,task_name,task_type FROM t_merchant_scheduled_tasks WHERE deleted=0 AND (status IN (1,6) AND next_execute_time <= 1758525404);
```
适用场景
* Kubernetes + StatefulSet Sidecar 模式，监控 MySQL Pod 内的慢查询
* 物理机或 VM 环境，直接挂载 MySQL 慢查询日志文件
* 与 Prometheus Alertmanager 或 企业微信群机器人 集成，实时推送告警

