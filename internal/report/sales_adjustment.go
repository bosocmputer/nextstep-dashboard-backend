package report

import "fmt"

const eligibleSaleHeader = `
  h.trans_flag = 44
  and h.last_status = 0
  and h.is_doc_copy <> 1
  and (coalesce(h.doc_ref, '') = '' or h.is_pos = 0)
  and h.doc_date between $1::date and $2::date`

const salesBillDiscountSQL = `
select h.doc_date, h.doc_time, h.doc_no, h.branch_code, h.cust_code, c.name_1 as cust_name,
  h.discount_word, h.total_value, h.total_discount as bill_discount_amount, h.total_amount as bill_total_amount
from ic_trans h
left join ar_customer c on c.code = h.cust_code
where ` + eligibleSaleHeader + ` and h.total_discount > 0
order by bill_discount_amount desc, h.doc_date, h.doc_no, h.doc_time
`

const salesItemLossSQL = `
select h.doc_date, h.doc_time, h.doc_no, h.branch_code, h.cust_code, c.name_1 as cust_name,
  d.line_number, d.item_code, d.item_name, d.qty, d.unit_code,
  d.sum_amount_exclude_vat as sales_amount_ex_vat, d.sum_of_cost as cost_amount,
  d.sum_of_cost - d.sum_amount_exclude_vat as loss_amount
from ic_trans_detail d
join ic_trans h on h.trans_flag = d.trans_flag and h.doc_date = d.doc_date and h.doc_no = d.doc_no
left join ar_customer c on c.code = h.cust_code
where ` + eligibleSaleHeader + `
  and d.doc_date between $1::date and $2::date
  and d.last_status = 0 and d.qty <> 0 and d.item_type in (0, 6)
  and d.sum_amount_exclude_vat < d.sum_of_cost
order by loss_amount desc, h.doc_date, h.doc_no, d.line_number
`

// The document lines come from the same SQL snapshot as the selected report rows.
// Group matching bill keys before fetching lines so profit and break-even items
// can be displayed in the document without entering the report totals.
func salesAdjustmentDetailSQL(base, orderBy string, showLoss bool) string {
	loss := "false"
	if showLoss {
		loss = "coalesce(l.qty <> 0 and l.item_type in (0, 6) and l.sum_amount_exclude_vat < l.sum_of_cost, false)"
	}
	return fmt.Sprintf(`
with report_rows as (%s),
bill_keys as (select distinct doc_date, doc_no from report_rows),
bill_details as (
  select k.doc_date, k.doc_no,
    jsonb_agg(jsonb_build_object('lineNumber', l.line_number, 'itemCode', l.item_code,
      'itemName', l.item_name, 'quantity', l.qty::text, 'unitCode', l.unit_code,
      'amount', l.sum_amount_exclude_vat::text, 'loss', %s) order by l.line_number) as bill_lines
  from bill_keys k
  join ic_trans_detail l on l.trans_flag = 44 and l.last_status = 0
    and l.doc_date = k.doc_date and l.doc_no = k.doc_no
  group by k.doc_date, k.doc_no
)
select r.*, coalesce(b.bill_lines, '[]'::jsonb)::text as bill_lines
from report_rows r
left join bill_details b using (doc_date, doc_no)
order by %s`, trimFinalOrderBy(base), loss, orderBy)
}

func salesAdjustmentSummarySQL(base, amount string, period Period) string {
	bucket := summaryBucketExpression(period, "doc_date")
	return fmt.Sprintf(`
with source_rows as (%s),
metrics as (
  select count(*) as _metric_row_count, count(distinct (doc_date, doc_no)) as _metric_document_count,
    coalesce(sum(%s), 0) as _metric_%s
  from source_rows
),
trend as (
  select %s as doc_date, sum(%s) as %s
  from source_rows group by 1
)
select trend.*, metrics.*, (trend.doc_date is null)::text as _summary_metric_row
from metrics left join trend on true
order by trend.doc_date`, trimFinalOrderBy(base), amount, amount, bucket, amount, amount)
}
