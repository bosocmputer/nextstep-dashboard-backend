package report

import (
	"strconv"
	"strings"
)

const AdminPreviewRowLimit = 10

// BuildAdminPreviewQueryPlan keeps the report's ordering and limits the
// result of each approved statement before it crosses JavaWS.
func BuildAdminPreviewQueryPlan(key Key, period Period, projection ResultKind) (QueryPlan, error) {
	plan, err := BuildQueryPlanForProjection(key, period, projection)
	if err != nil {
		return QueryPlan{}, err
	}
	for index := range plan.Steps {
		query := &plan.Steps[index].Query
		sql := strings.TrimSpace(query.SQL)
		limit := AdminPreviewRowLimit
		// Approved plans put any final numeric LIMIT on its own line.
		if newline := strings.LastIndexByte(sql, '\n'); newline >= 0 {
			base, lastLine := sql[:newline], sql[newline+1:]
			if value, found := strings.CutPrefix(strings.ToLower(strings.TrimSpace(lastLine)), "limit "); found {
				if originalLimit, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
					sql, limit = base, min(originalLimit, limit)
				}
			}
		}
		query.SQL = sql + "\nLIMIT " + strconv.Itoa(limit)
	}
	return plan, nil
}
