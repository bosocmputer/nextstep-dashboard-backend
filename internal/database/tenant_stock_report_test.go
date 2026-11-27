package database

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/bosocmputer/nextstep-dashboard-backend/internal/recipient"
	"github.com/bosocmputer/nextstep-dashboard-backend/internal/report"
	"github.com/bosocmputer/nextstep-dashboard-backend/internal/schedule"
	"github.com/bosocmputer/nextstep-dashboard-backend/internal/tenant"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestNonnegativeStockRequiresTenantOptInAndRecipientPermission(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	actor := []byte("test-admin")
	id, recipientID := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `
		insert into tenants (id, slug, name, timezone, status, access_ends_at)
		values ($1, $1::uuid::text, 'Test', 'Asia/Bangkok', 'ACTIVE', $2)
	`, id, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		insert into line_recipients (id, line_user_id_hash, line_user_id_ciphertext, line_user_id_nonce, display_name_ciphertext, display_name_nonce, encryption_key_id, status, verified_at)
		values ($1, uuid_send($1), decode('01', 'hex'), decode('02', 'hex'), decode('03', 'hex'), decode('04', 'hex'), 'test', 'ACTIVE', $2)
	`, recipientID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		insert into tenant_memberships (tenant_id, recipient_id, status) values ($1, $2, 'ACTIVE')
	`, id, recipientID); err != nil {
		t.Fatal(err)
	}
	tenants, recipients, schedules := NewTenantStore(pool), NewRecipientStore(pool), NewScheduleStore(pool)
	item, err := tenants.Get(ctx, id, now)
	if err != nil || item.StockNonnegativeEnabled {
		t.Fatalf("default opt-in = %v, error = %v", item.StockNonnegativeEnabled, err)
	}
	keys := []report.Key{report.StockBalanceNonnegative}
	input := schedule.Input{
		Name: "Opt-in test", DaysOfWeek: []int{1}, LocalTime: "09:00", Timezone: "Asia/Bangkok",
		PeriodPreset: report.Yesterday, ReportKeys: keys, RecipientIDs: []uuid.UUID{recipientID},
	}
	if _, err := recipients.ReplacePermissions(ctx, actor, "denied", id, recipientID, keys, 1, now); !errors.Is(err, recipient.ErrPermissionInvalid) {
		t.Fatalf("grant while disabled = %v", err)
	}
	var selectionError *schedule.ValidationError
	if _, err := schedules.Create(ctx, actor, "denied", "stock-opt-in-denied", id, input, now); !errors.As(err, &selectionError) || selectionError.Code != "REPORT_NOT_ENABLED" {
		t.Fatalf("schedule while disabled = %v", err)
	}
	enabled := true
	item, err = tenants.Update(ctx, actor, "enable", id, tenant.PatchInput{StockNonnegativeEnabled: &enabled, Version: item.Version}, now)
	if err != nil || !item.StockNonnegativeEnabled {
		t.Fatalf("enable = %v, error = %v", item.StockNonnegativeEnabled, err)
	}
	if _, err := schedules.Create(ctx, actor, "no-permission", "stock-opt-in-no-grant", id, input, now); err == nil {
		t.Fatal("schedule accepted without recipient permission")
	}
	granted, err := recipients.ReplacePermissions(ctx, actor, "grant", id, recipientID, keys, 1, now)
	if err != nil || len(granted.ReportKeys) != 1 || granted.ReportKeys[0] != keys[0] {
		t.Fatalf("grant after opt-in = %v, error = %v", granted.ReportKeys, err)
	}
	access := NewViewerStore(pool)
	allowed, err := access.CanAccessReport(ctx, recipientID, id, keys[0], now)
	if err != nil || !allowed {
		t.Fatalf("viewer permission = %v, error = %v", allowed, err)
	}
	created, err := schedules.Create(ctx, actor, "schedule", "stock-opt-in-schedule", id, input, now)
	if err != nil {
		t.Fatalf("schedule with opt-in and grant = %v", err)
	}
	enabled = false
	var usedError *tenant.ValidationError
	if _, err := tenants.Update(ctx, actor, "disable", id, tenant.PatchInput{StockNonnegativeEnabled: &enabled, Version: item.Version}, now); !errors.As(err, &usedError) || usedError.Code != "REPORT_IN_USE" {
		t.Fatalf("disable while used = %v", err)
	}
	allKeys := report.Keys()
	if _, err := recipients.ReplacePermissions(ctx, actor, "grant-all", id, recipientID, allKeys, granted.PermissionsVersion, now); err != nil {
		t.Fatal(err)
	}
	input.ReportKeys = allKeys
	fullSchedule, err := schedules.Update(ctx, actor, "all-reports", id, created.ID, input, created.Version, now)
	if err != nil || !slices.Equal(fullSchedule.ReportKeys, allKeys) {
		t.Fatalf("schedule should keep all reports in order, got %v: %v", fullSchedule.ReportKeys, err)
	}
	if _, err := pool.Exec(ctx, `
		insert into tenant_sml_connections (
			tenant_id, endpoint_url, database_name, username_ciphertext, username_nonce,
			password_ciphertext, password_nonce, encryption_key_id, readiness_status, last_tested_at
		) values ($1, 'http://10.0.0.8/service', 'test', decode('01','hex'), decode('02','hex'), decode('03','hex'), decode('04','hex'), 'test', 'READY', $2)`, id, now); err != nil {
		t.Fatal(err)
	}
	execution, err := schedules.MaterializeTest(ctx, actor, "materialize-eleven", "materialize-eleven-001", id, fullSchedule.ID, now)
	if err != nil || len(execution.ReportRunIDs) != len(allKeys) {
		t.Fatalf("LINE occurrence should materialize %d ordered reports, got %d: %v", len(allKeys), len(execution.ReportRunIDs), err)
	}
	var lastKey report.Key
	if err := pool.QueryRow(ctx, `select report_key from notification_run_reports where notification_run_id = $1 and position = $2`,
		execution.ID, len(allKeys)).Scan(&lastKey); err != nil || lastKey != allKeys[len(allKeys)-1] {
		t.Fatalf("last LINE report = %q, error = %v", lastKey, err)
	}
	inputs := make([]report.EnqueueInput, 0, len(allKeys))
	for _, key := range allKeys {
		inputs = append(inputs, report.EnqueueInput{
			TenantID: id, ReportKey: key, Source: report.SourceDashboard, RequestedByRecipient: &recipientID,
			Period: report.Period{Preset: report.Custom, DateFrom: "2026-07-10", DateTo: "2026-07-10"},
		})
	}
	reports := NewReportStore(pool)
	for _, generated := range []bool{false, true} {
		refresh, err := reports.ConfigureGenerationCache(generated).CreateDashboardRefresh(
			ctx, recipientID, id, "refresh-"+uuid.NewString(), inputs, now,
		)
		if err != nil || len(refresh.Runs) != len(allKeys) {
			t.Fatalf("overview refresh with generation=%v: runs=%d, error=%v", generated, len(refresh.Runs), err)
		}
	}

}

func TestNonnegativeStockSQLExcludesNegativeItemsBeforeTotals(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, statement := range []string{
		`create temp table ic_inventory (code text, name_1 text, unit_standard text, unit_standard_stand_value numeric, unit_standard_divide_value numeric, item_type integer)`,
		`create temp table ic_unit_use (ic_code text, code text, stand_value numeric, divide_value numeric)`,
		`create temp table ic_trans_detail (
			item_code text, doc_date_calc date, doc_time time, line_number integer, trans_flag integer, inquiry_type integer,
			qty numeric, sum_of_cost numeric, calc_flag integer, average_cost numeric, profit_lost_cost_amount numeric,
			stand_value numeric, divide_value numeric, last_status integer, item_type integer, is_doc_copy integer, doc_ref text, is_pos integer
		)`,
		`insert into ic_inventory values ('A','A','unit',1,1,0), ('B','B','unit',1,1,0), ('C','C','unit',1,1,0)`,
		`insert into ic_trans_detail values
			('A','2026-07-09','08:00',1,70,0,10,1000,1,100,0,1,1,0,0,0,'',0),
			('B','2026-07-09','08:00',2,70,0,2,500,1,250,0,1,1,0,0,0,'',0),
			('B','2026-07-10','08:00',3,56,0,3,700,-1,250,0,1,1,0,0,0,'',0),
			('C','2026-07-09','08:00',4,70,0,1,0,1,0,0,1,1,0,0,0,'',0)`,
	} {
		if _, err := tx.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	period := report.Period{Preset: report.AsOfRun, DateFrom: "2026-07-01", DateTo: "2026-07-10"}
	for _, tc := range []struct {
		key   report.Key
		count int
		total int
	}{
		{report.StockBalance, 3, 800},
		{report.StockBalanceNonnegative, 2, 1000},
	} {
		detail, err := report.BuildQueryPlan(tc.key, period)
		if err != nil {
			t.Fatal(err)
		}
		summary, err := report.BuildQueryPlanForProjection(tc.key, period, report.ResultSummary)
		if err != nil {
			t.Fatal(err)
		}
		chunk, err := report.BuildChunkQueryPlan(tc.key, period, report.ResultSummary, []string{"A", "B", "C"})
		if err != nil {
			t.Fatal(err)
		}
		for _, plan := range []struct {
			query   report.Query
			metrics string
		}{
			{detail.Steps[0].Query, "count(*)::int, coalesce(sum(balance_amount), 0)::int"},
			{summary.Steps[0].Query, "max(_metric_item_count)::int, max(_metric_balance_amount)::int"},
			{chunk.Steps[0].Query, "max(_metric_item_count)::int, max(_metric_balance_amount)::int"},
		} {
			sql, err := report.RenderSQL(plan.query)
			if err != nil {
				t.Fatal(err)
			}
			var count, total int
			if err := tx.QueryRow(ctx, "select "+plan.metrics+" from ("+sql+") as result").Scan(&count, &total); err != nil {
				t.Fatal(err)
			}
			if count != tc.count || total != tc.total {
				t.Errorf("%s count = %d, total = %d; want %d, %d", tc.key, count, total, tc.count, tc.total)
			}
		}
	}
}
