package viewer

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/bosocmputer/nextstep-dashboard-backend/internal/report"
)

var reportDecimalPattern = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$`)
var reportDatePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

type rowColumnKind string

const (
	rowColumnText       rowColumnKind = "TEXT"
	rowColumnIdentifier rowColumnKind = "IDENTIFIER"
	rowColumnDate       rowColumnKind = "DATE"
	rowColumnNumber     rowColumnKind = "NUMBER"
)

var reportRowFilterColumns = map[report.Key]map[string]rowColumnKind{
	report.SalesGoodsServices: rowColumns(
		[]string{"cust_name", "item_name", "unit_code", "discount"},
		[]string{"doc_no", "cust_code", "item_code", "branch_code", "wh_code", "shelf_code"},
		[]string{"doc_date"}, []string{"qty", "sum_amount", "total_amount", "price"}),
	report.SalesBillDiscount: rowColumns([]string{"cust_name", "discount_word"}, []string{"doc_no", "cust_code", "branch_code"}, []string{"doc_date"}, []string{"bill_discount_amount", "bill_total_amount"}),
	report.SalesItemLoss:     rowColumns([]string{"cust_name", "item_name"}, []string{"doc_no", "cust_code", "branch_code", "item_code"}, []string{"doc_date"}, []string{"qty", "sales_amount_ex_vat", "cost_amount", "loss_amount"}),
	report.PurchaseGoodsPayables: rowColumns(
		[]string{"cust_name", "item_name", "unit_code", "discount"},
		[]string{"doc_no", "cust_code", "item_code", "branch_code", "wh_code", "shelf_code"},
		[]string{"doc_date"}, []string{"qty", "sum_amount", "total_amount", "price"}),
	report.GrossProfitByProduct:    rowColumns([]string{"name_1", "unit_name"}, []string{"code"}, nil, []string{"qty_sale", "amount_sale", "cost_sale", "qty_sale_return", "amount_sale_return", "cost_sale_return"}),
	report.GrossProfitByARCustomer: rowColumns([]string{"ar_detail"}, []string{"ar_code"}, nil, []string{"qty_sale", "amount_sale", "cost_sale", "qty_sale_return", "amount_sale_return", "cost_sale_return"}),
	report.StockBalance:            rowColumns([]string{"ic_name", "ic_unit_code"}, []string{"ic_code"}, nil, []string{"balance_qty", "balance_amount", "average_cost_end", "average_cost", "qty_in", "amount_in", "qty_out", "amount_out", "average_cost_in", "average_cost_out"}),
	report.StockBalanceNonnegative: rowColumns([]string{"ic_name", "ic_unit_code"}, []string{"ic_code"}, nil, []string{"balance_qty", "balance_amount", "average_cost_end", "average_cost", "qty_in", "amount_in", "qty_out", "amount_out", "average_cost_in", "average_cost_out"}),
	report.StockReorder:            rowColumns([]string{"ic_name", "ic_unit_code"}, []string{"ic_code"}, nil, []string{"balance_qty", "purchase_point", "purchase_balance_qty"}),
	report.ARCustomerMovement:      rowColumns([]string{"cust_name"}, []string{"doc_no", "cust_code", "tax_doc_no", "doc_ref"}, []string{"doc_date"}, []string{"amount", "credit_day"}),
	report.ARDebtReceipt:           rowColumns([]string{"cust_name"}, []string{"doc_no", "cust_code"}, []string{"doc_date", "billing_date"}, []string{"total_net_value", "cash_amount", "transfer_amount"}),
	report.CashBankReceipts:        rowColumns([]string{"ap_ar_name", "trans_flag_label"}, []string{"doc_no", "ap_ar_code", "trans_flag_code"}, []string{"doc_date"}, []string{"total_amount", "cash_amount", "transfer_amount", "card_amount", "chq_amount", "coupon_amount"}),
	report.CashBankPayments:        rowColumns([]string{"ap_ar_name", "trans_flag_label"}, []string{"doc_no", "ap_ar_code", "trans_flag_code"}, []string{"doc_date"}, []string{"total_amount", "cash_amount", "transfer_amount", "card_amount", "chq_amount", "petty_cash_amount"}),
}

var reportRowGlobalSearchColumns = map[report.Key][]string{
	report.SalesGoodsServices:      {"doc_no", "cust_code", "cust_name", "item_code", "item_name"},
	report.SalesBillDiscount:       {"doc_no", "cust_code", "cust_name", "branch_code"},
	report.SalesItemLoss:           {"doc_no", "cust_code", "cust_name", "item_code", "item_name"},
	report.PurchaseGoodsPayables:   {"doc_no", "cust_code", "cust_name", "item_code", "item_name"},
	report.GrossProfitByProduct:    {"code", "name_1", "unit_name"},
	report.GrossProfitByARCustomer: {"ar_code", "ar_detail"},
	report.StockBalance:            {"ic_code", "ic_name", "ic_unit_code"},
	report.StockBalanceNonnegative: {"ic_code", "ic_name", "ic_unit_code"},
	report.StockReorder:            {"ic_code", "ic_name", "ic_unit_code"},
	report.ARCustomerMovement:      {"doc_no", "cust_code", "cust_name", "tax_doc_no", "doc_ref"},
	report.ARDebtReceipt:           {"doc_no", "cust_code", "cust_name"},
	report.CashBankReceipts:        {"doc_no", "ap_ar_code", "ap_ar_name", "trans_flag_label"},
	report.CashBankPayments:        {"doc_no", "ap_ar_code", "ap_ar_name", "trans_flag_label"},
}

func reportRowCapabilities(reportKey report.Key) []ReportRowFilterCapability {
	columns := reportRowFilterColumns[reportKey]
	global := make(map[string]struct{}, len(reportRowGlobalSearchColumns[reportKey]))
	for _, key := range reportRowGlobalSearchColumns[reportKey] {
		global[key] = struct{}{}
	}
	keys := make([]string, 0, len(columns))
	for key := range columns {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]ReportRowFilterCapability, 0, len(keys))
	for _, key := range keys {
		kind := columns[key]
		operators := []report.RowFilterOperator{report.RowFilterContains, report.RowFilterEquals}
		if kind == rowColumnDate || kind == rowColumnNumber {
			operators = []report.RowFilterOperator{report.RowFilterEquals, report.RowFilterGTE, report.RowFilterLTE}
		}
		if kind == rowColumnDate {
			operators = append(operators, report.RowFilterBetween)
		}
		_, searchable := global[key]
		result = append(result, ReportRowFilterCapability{ColumnKey: key, DataType: string(kind), Operators: operators, GlobalSearchable: searchable})
	}
	return result
}

func rowColumns(text, identifiers, dates, numbers []string) map[string]rowColumnKind {
	result := make(map[string]rowColumnKind, len(text)+len(identifiers)+len(dates)+len(numbers))
	for _, key := range text {
		result[key] = rowColumnText
	}
	for _, key := range identifiers {
		result[key] = rowColumnIdentifier
	}
	for _, key := range dates {
		result[key] = rowColumnDate
	}
	for _, key := range numbers {
		result[key] = rowColumnNumber
	}
	return result
}

func validateReportRowFilters(reportKey report.Key, filters []report.RowFilter) error {
	columns, ok := reportRowFilterColumns[reportKey]
	if !ok {
		return ErrReportInputInvalid
	}
	seen := make(map[string]struct{}, len(filters))
	for index := range filters {
		filter := &filters[index]
		filter.ColumnKey = strings.TrimSpace(filter.ColumnKey)
		filter.Value = strings.TrimSpace(filter.Value)
		filter.ValueTo = strings.TrimSpace(filter.ValueTo)
		kind, exists := columns[filter.ColumnKey]
		if !exists || filter.Value == "" || utf8.RuneCountInString(filter.Value) > 160 || utf8.RuneCountInString(filter.ValueTo) > 160 {
			return ErrReportInputInvalid
		}
		if _, duplicate := seen[filter.ColumnKey]; duplicate {
			return ErrReportInputInvalid
		}
		seen[filter.ColumnKey] = struct{}{}
		filter.ValueType = string(kind)
		switch kind {
		case rowColumnText:
			if filter.Operator != report.RowFilterContains && filter.Operator != report.RowFilterEquals {
				return ErrReportInputInvalid
			}
		case rowColumnIdentifier:
			if filter.Operator != report.RowFilterContains && filter.Operator != report.RowFilterEquals {
				return ErrReportInputInvalid
			}
		case rowColumnDate:
			if filter.Operator != report.RowFilterEquals && filter.Operator != report.RowFilterGTE && filter.Operator != report.RowFilterLTE && filter.Operator != report.RowFilterBetween {
				return ErrReportInputInvalid
			}
			if !reportDatePattern.MatchString(filter.Value) {
				return ErrReportInputInvalid
			}
			if filter.Operator == report.RowFilterBetween {
				if !reportDatePattern.MatchString(filter.ValueTo) || filter.ValueTo < filter.Value {
					return ErrReportInputInvalid
				}
			} else if filter.ValueTo != "" {
				return ErrReportInputInvalid
			}
		case rowColumnNumber:
			if filter.Operator != report.RowFilterEquals && filter.Operator != report.RowFilterGTE && filter.Operator != report.RowFilterLTE {
				return ErrReportInputInvalid
			}
			if !reportDecimalPattern.MatchString(filter.Value) {
				return ErrReportInputInvalid
			}
		}
	}
	return nil
}
