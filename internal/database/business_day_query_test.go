package database

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/bosocmputer/nextstep-dashboard-backend/internal/report"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestBusinessDaySalesUsesInclusiveStartAndExclusiveCutoff(t *testing.T) {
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
		`create temp table ar_customer (code text, name_1 text)`,
		`create temp table ic_trans (
			doc_date date, doc_no text, doc_time text, doc_ref_date date, doc_ref text, cust_code text, branch_code text,
			total_value numeric, total_discount numeric, total_except_vat numeric, vat_rate numeric, total_vat_value numeric,
			vat_type int, total_amount numeric, cashier_code text, last_status int default 0, trans_flag int default 44,
			is_pos int default 0, is_doc_copy int default 0
		)`,
		`insert into ic_trans (doc_no, doc_date, doc_time, total_amount) values
			('before', '2026-11-27', '01:59:59', 1000),
			('start', '2026-11-27', '02:00:00', 10),
			('evening', '2026-11-27', '20:00:00', 20),
			('after-midnight', '2026-11-28', '01:59:59', 30),
			('at-cutoff', '2026-11-28', '02:00:00', 1000),
			('after-cutoff', '2026-11-28', '02:15:00', 1000)`,
	} {
		if _, err := tx.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}

	loc, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		t.Fatal(err)
	}
	send := time.Date(2026, 11, 28, 2, 15, 0, 0, loc)
	period, err := report.ResolveBusinessDay("02:00", loc, send)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		projection report.ResultKind
		totalSQL   string
	}{
		{report.ResultDetail, "sum(total_amount)::int"},
		{report.ResultSummary, "max(_metric_total_amount)::int"},
	} {
		plan, err := report.BuildQueryPlanForProjection(report.SalesGoodsServices, period, test.projection)
		if err != nil {
			t.Fatal(err)
		}
		query, err := report.RenderSQL(plan.Steps[0].Query)
		if err != nil {
			t.Fatal(err)
		}
		var total int
		if err := tx.QueryRow(ctx, "select "+test.totalSQL+" from ("+query+") as sales").Scan(&total); err != nil {
			t.Fatal(err)
		}
		if total != 60 {
			t.Errorf("%s total = %d, want 60", test.projection, total)
		}
	}
}
