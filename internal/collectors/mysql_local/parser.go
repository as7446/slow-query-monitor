package mysql_local

import (
	"regexp"
	"strconv"
	"strings"

	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/model"
)

var queryRe = regexp.MustCompile(`# Query_time:\s*([0-9.]+)\s+Lock_time:\s*([0-9.]+)\s+Rows_sent:\s*(\d+)\s+Rows_examined:\s*(\d+)`)

func parseEvent(lines []string) *model.SlowEvent {
	raw := strings.Join(lines, "")
	m := queryRe.FindStringSubmatch(raw)
	if len(m) < 5 {
		return nil
	}
	qt, _ := strconv.ParseFloat(m[1], 64)
	lt, _ := strconv.ParseFloat(m[2], 64)
	rs, _ := strconv.Atoi(m[3])
	re, _ := strconv.Atoi(m[4])

	execAt := ""
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "# Time:") {
			execAt = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "# Time:"))
			break
		}
	}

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
	sql := strings.TrimSpace(strings.Join(sqlLines, " "))
	return &model.SlowEvent{
		QueryTime:    qt,
		LockTime:     lt,
		RowsSent:     rs,
		RowsExamined: re,
		SQL:          sql,
		Raw:          raw,
		ExecAt:       execAt,
		Source:       "local-mysql",
	}
}
