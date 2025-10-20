package model

type SlowEvent struct {
	QueryTime    float64 `json:"query_time"`
	LockTime     float64 `json:"lock_time"`
	RowsSent     int     `json:"rows_sent"`
	RowsExamined int     `json:"rows_examined"`
	SQL          string  `json:"sql"`
	Raw          string  `json:"raw"`
	ExecAt       string  `json:"exec_at"`
	Source       string  `json:"source"`
	InstanceID   string  `json:"instance_id"`
	DBName       string  `json:"db_name"`
	User         string  `json:"user"`
	ClientIP     string  `json:"client_ip"`
}
