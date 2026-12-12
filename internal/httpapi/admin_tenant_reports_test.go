package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bosocmputer/nextstep-dashboard-backend/internal/auth"
	"github.com/bosocmputer/nextstep-dashboard-backend/internal/report"
	"github.com/bosocmputer/nextstep-dashboard-backend/internal/tenant"
	"github.com/google/uuid"
)

type testReportTenant struct{ fakeTenantAPI }

func (*testReportTenant) Get(_ context.Context, id uuid.UUID) (tenant.Tenant, error) {
	return tenant.Tenant{ID: id, Timezone: "Asia/Bangkok"}, nil
}

type testAdminReportStore struct {
	input report.EnqueueInput
	run   report.Run
}

func (store *testAdminReportStore) Enqueue(_ context.Context, input report.EnqueueInput, _ time.Time) (report.Run, error) {
	store.input = input
	return store.run, nil
}
func (store *testAdminReportStore) Get(context.Context, uuid.UUID, time.Time) (report.Run, error) {
	return store.run, nil
}
func (*testAdminReportStore) ListRows(context.Context, uuid.UUID, int, int, time.Time) (report.RowsPage, error) {
	return report.RowsPage{Rows: []map[string]string{}}, nil
}

func TestAdminTenantReportsOnlyExecuteApprovedPlans(t *testing.T) {
	id := uuid.New()
	store := &testAdminReportStore{run: report.Run{ID: uuid.New(), TenantID: id, Source: report.SourceAdmin, ReportKey: report.SalesItemLoss}}
	server := NewHandler(Dependencies{
		AdminAuth: &fakeAdminAuth{admin: auth.AuthenticatedAdmin{Username: "admin", TokenHash: []byte("actor")}},
		Tenants:   &testReportTenant{}, AdminReports: store,
	})
	path := "/api/v1/admin/tenants/" + id.String() + "/reports/sales_item_loss"
	body := `{"projection":"DETAIL","dateFrom":"2026-12-10","dateTo":"2026-12-10"}`
	request := func(method, path, body string, signedIn bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if signedIn {
			req.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "session"})
			req.Header.Set("X-CSRF-Token", "csrf")
			req.Header.Set("Idempotency-Key", "admin-run-test")
		}
		response := httptest.NewRecorder()
		server.ServeHTTP(response, req)
		return response
	}
	if response := request(http.MethodPost, path+"/query-plan", body, false); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous inspection: %d", response.Code)
	}
	if response := request(http.MethodPost, path+"/query-plan", body, true); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "bill_lines") || !strings.Contains(response.Body.String(), "LIMIT 10") {
		t.Fatalf("approved query plan: %d, %s", response.Code, response.Body)
	}
	if response := request(http.MethodPost, path+"/runs", `{"projection":"DETAIL","sql":"select 1"}`, true); response.Code != http.StatusUnprocessableEntity || store.input.TenantID != uuid.Nil {
		t.Fatalf("custom SQL accepted: %d", response.Code)
	}
	if response := request(http.MethodPost, path+"/runs", body, true); response.Code != http.StatusAccepted || store.input.TenantID != id || store.input.Source != report.SourceAdmin || store.input.ReportKey != report.SalesItemLoss {
		t.Fatalf("approved report run: %d, %s", response.Code, response.Body)
	}
	store.run.TenantID = uuid.New()
	if response := request(http.MethodGet, path+"/runs/"+store.run.ID.String(), "", true); response.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant run returned: %d", response.Code)
	}
}
