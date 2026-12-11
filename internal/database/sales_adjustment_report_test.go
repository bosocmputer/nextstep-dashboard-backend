package database

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/bosocmputer/nextstep-dashboard-backend/internal/report"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSalesAdjustmentSQLTotalsAndBillDetails(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `
create temp table ic_trans (
  trans_flag int, doc_date date, doc_time text, doc_no text, branch_code text, cust_code text,
  discount_word text, total_value numeric, total_discount numeric, total_amount numeric,
  last_status int, is_doc_copy int, doc_ref text, is_pos int
);
create temp table ar_customer (code text, name_1 text);
create temp table ic_trans_detail (
  trans_flag int, doc_date date, doc_no text, line_number int, item_code text, item_name text,
  qty numeric, unit_code text, sum_amount_exclude_vat numeric, sum_of_cost numeric, last_status int, item_type int
);
insert into ar_customer values ('C','Customer');
insert into ic_trans values
  (44,'2026-12-10','02:00','VALID','B','C','5%',260,13,247,0,0,'',0),
  (44,'2026-12-11','02:00','CUTOFF','B','C','5%',100,5,95,0,0,'',0),
  (44,'2026-12-10','12:00','CANCEL','B','C','5%',100,5,95,1,0,'',0),
  (44,'2026-12-10','12:00','COPY','B','C','5%',100,5,95,0,1,'',0);
insert into ic_trans_detail values
  (44,'2026-12-10','VALID',1,'A','Item A',2,'EA',70,100,0,0),
  (44,'2026-12-10','VALID',2,'B','Item B',1,'EA',130,90,0,0),
  (44,'2026-12-11','CUTOFF',1,'A','Item A',2,'EA',70,100,0,0),
  (44,'2026-12-10','CANCEL',1,'A','Item A',2,'EA',70,100,0,0),
  (44,'2026-12-10','COPY',1,'A','Item A',2,'EA',70,100,0,0);
`)
	if err != nil {
		t.Fatal(err)
	}
	period := report.Period{Preset: report.BusinessDay, DateFrom: "2026-12-10", DateTo: "2026-12-11",
		WindowStart: "2026-12-10T02:00:00+07:00", WindowEnd: "2026-12-11T02:00:00+07:00"}
	for _, tc := range []struct {
		key       report.Key
		amount    string
		total     int
		showsLoss bool
	}{
		{report.SalesBillDiscount, "bill_discount_amount", 13, false},
		{report.SalesItemLoss, "loss_amount", 30, true},
	} {
		t.Run(string(tc.key), func(t *testing.T) {
			render := func(projection report.ResultKind) string {
				t.Helper()
				plan, err := report.BuildQueryPlanForProjection(tc.key, period, projection)
				if err != nil {
					t.Fatal(err)
				}
				query, err := report.RenderSQL(plan.Steps[0].Query)
				if err != nil {
					t.Fatal(err)
				}
				return query
			}
			var docNo, customer string
			var billJSON []byte
			if err := tx.QueryRow(ctx, "select doc_no, cust_name, bill_lines from ("+render(report.ResultDetail)+") detail").
				Scan(&docNo, &customer, &billJSON); err != nil {
				t.Fatal(err)
			}
			var bill []struct{ Loss bool }
			if err := json.Unmarshal(billJSON, &bill); err != nil || len(bill) != 2 || bill[0].Loss != tc.showsLoss || bill[1].Loss || docNo != "VALID" || customer != "Customer" {
				t.Fatalf("bill = %s, %s, %s: %v", docNo, customer, billJSON, err)
			}
			var total, documents int
			err := tx.QueryRow(ctx, "select max(_metric_"+tc.amount+")::int, max(_metric_document_count)::int from ("+render(report.ResultSummary)+") summary").
				Scan(&total, &documents)
			if err != nil || total != tc.total || documents != 1 {
				t.Fatalf("total = %d, documents = %d: %v", total, documents, err)
			}
		})
	}
}

func TestAdminReportStoreAuditsAndBoundsRuns(t *testing.T) {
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
	id := uuid.New()
	now := time.Now().UTC()
	if _, err := pool.Exec(ctx, `insert into tenants (id, slug, name, timezone, status, access_ends_at)
		values ($1, $1::uuid::text, 'Admin Report Test', 'Asia/Bangkok', 'ACTIVE', $2)`, id, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	store := NewReportStore(pool)
	input := report.EnqueueInput{TenantID: id, ReportKey: report.SalesItemLoss, Source: report.SourceAdmin,
		IdempotencyKey: "report-audit-test", AdminActorHash: []byte("test-actor"), AdminRequestID: "admin-test",
		ResultKind: report.ResultDetail, Period: report.Period{Preset: report.Custom, DateFrom: "2026-12-10", DateTo: "2026-12-10"}}
	run, err := store.Enqueue(ctx, input, now)
	if err != nil || run.Source != report.SourceAdmin {
		t.Fatalf("admin enqueue = %s: %v", run.Source, err)
	}
	replay, err := store.Enqueue(ctx, input, now)
	if err != nil || replay.ID != run.ID {
		t.Fatalf("admin replay = %v: %v", replay.ID, err)
	}
	input.IdempotencyKey += "-second"
	if _, err := store.Enqueue(ctx, input, now); !errors.Is(err, report.ErrRunConcurrencyLimit) {
		t.Fatalf("second active admin run = %v", err)
	}
	var auditCount int
	if err := pool.QueryRow(ctx, `select count(*) from audit_logs
		where tenant_id = $1 and action = 'ADMIN_REPORT_RUN_CREATED' and resource_id = $2`,
		id, run.ID.String()).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("admin report audit count = %d: %v", auditCount, err)
	}
}
