package report

import (
	"strings"
	"testing"
)

func TestSalesAdjustmentsPlanAndBusinessWindow(t *testing.T) {
	period := Period{Preset: BusinessDay, DateFrom: "2026-12-10", DateTo: "2026-12-11",
		WindowStart: "2026-12-10T02:00:00+07:00", WindowEnd: "2026-12-11T02:00:00+07:00"}
	for key, predicate := range map[Key]string{
		"sales_bill_discount": "h.total_discount > 0",
		"sales_item_loss":     "d.sum_amount_exclude_vat < d.sum_of_cost",
	} {
		for _, projection := range []ResultKind{ResultSummary, ResultDetail} {
			plan, err := BuildQueryPlanForProjection(key, period, projection)
			if err != nil || len(plan.Steps) != 1 {
				t.Fatalf("%s %s: %v", key, projection, err)
			}
			query := plan.Steps[0].Query
			if !strings.Contains(query.SQL, predicate) || !strings.Contains(query.SQL, "< $4::timestamp") || len(query.Args) != 4 {
				t.Fatalf("%s %s does not use the approved predicate and business window", key, projection)
			}
			if strings.Contains(query.SQL, "bill_lines") != (projection == ResultDetail) {
				t.Fatalf("%s %s bill detail projection is incorrect", key, projection)
			}
		}
	}
}
