package database

import (
	"context"
	"fmt"

	"github.com/bosocmputer/nextstep-dashboard-backend/internal/report"
	"github.com/bosocmputer/nextstep-dashboard-backend/internal/tenant"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func checkStockReportUnused(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) error {
	var used bool
	if err := tx.QueryRow(ctx, `
		select exists (
			select 1 from recipient_report_permissions p
			join tenant_memberships m on m.tenant_id = p.tenant_id and m.recipient_id = p.recipient_id
			where p.tenant_id = $1 and p.report_key = $2 and m.status <> 'REVOKED'
		) or exists (
			select 1 from notification_schedule_reports
			where tenant_id = $1 and report_key = $2
		)`, tenantID, report.StockBalanceNonnegative).Scan(&used); err != nil {
		return fmt.Errorf("check tenant stock report dependencies: %w", err)
	}
	if used {
		return &tenant.ValidationError{Field: "stockNonnegativeEnabled", Code: "REPORT_IN_USE", Message: "Remove this report from recipient permissions and LINE schedules before disabling it."}
	}
	return nil
}
