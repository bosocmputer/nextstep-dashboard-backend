package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/bosocmputer/nextstep-dashboard-backend/internal/report"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type AdminReportStore interface {
	Enqueue(context.Context, report.EnqueueInput, time.Time) (report.Run, error)
	Get(context.Context, uuid.UUID, time.Time) (report.Run, error)
	ListRows(context.Context, uuid.UUID, int, int, time.Time) (report.RowsPage, error)
}

type adminReportRequest struct {
	Projection report.ResultKind `json:"projection"`
	DateFrom   *string           `json:"dateFrom"`
	DateTo     *string           `json:"dateTo"`
}

func registerAdminTenantReportRoutes(router chi.Router, auth AdminAuthenticator, tenants TenantAPI, store AdminReportStore) {
	const reportPath = "/api/v1/admin/tenants/{tenantId}/reports/{reportKey}"
	for _, action := range []string{"query-plan", "runs"} {
		router.Post(reportPath+"/"+action, func(response http.ResponseWriter, request *http.Request) {
			admin, ok := operationalAdmin(response, request, auth, true)
			if !ok {
				return
			}
			id, ok := parseTenantID(response, request)
			if !ok {
				return
			}
			definition, ok := report.DefinitionFor(report.Key(chi.URLParam(request, "reportKey")))
			if !ok {
				writeProblem(response, request, http.StatusNotFound, "REPORT_NOT_FOUND", "Report was not found.", false)
				return
			}
			item, err := tenants.Get(request.Context(), id)
			if handleTenantError(response, request, err, "Unable to get tenant.") {
				return
			}
			var input adminReportRequest
			if decodeJSON(response, request, &input) != nil || (input.Projection != report.ResultSummary && input.Projection != report.ResultDetail) {
				writeProblem(response, request, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "Report query input is invalid.", false)
				return
			}
			location, err := time.LoadLocation(item.Timezone)
			if err != nil {
				writeProblem(response, request, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "Tenant timezone is invalid.", false)
				return
			}
			now := time.Now().UTC()
			period, err := resolveAdminReportPeriod(definition.ParameterKind, input, location, now)
			if err != nil {
				writeProblem(response, request, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "Report date range is invalid.", false)
				return
			}
			response.Header().Set("Cache-Control", "no-store")
			if action == "runs" {
				run, err := store.Enqueue(request.Context(), report.EnqueueInput{
					TenantID: id, ReportKey: definition.Key, Source: report.SourceAdmin,
					IdempotencyKey: request.Header.Get("Idempotency-Key"), Period: period, ResultKind: input.Projection,
					AdminActorHash: admin.TokenHash, AdminRequestID: requestID(request),
				}, now)
				if !handleViewerReportError(response, request, err) {
					writeJSON(response, http.StatusAccepted, reportRunResponse(run))
				}
				return
			}
			plan, err := report.BuildAdminPreviewQueryPlan(definition.Key, period, input.Projection)
			if handleViewerReportError(response, request, err) {
				return
			}
			type step struct {
				Name string `json:"name"`
				SQL  string `json:"sql"`
			}
			steps := make([]step, 0, len(plan.Steps))
			for _, planned := range plan.Steps {
				sql, err := report.RenderSQL(planned.Query)
				if handleViewerReportError(response, request, err) {
					return
				}
				steps = append(steps, step{Name: planned.Name, SQL: sql})
			}
			writeJSON(response, http.StatusOK, map[string]any{"period": period, "steps": steps})
		})
	}
	router.Get(reportPath+"/runs/{runId}", func(response http.ResponseWriter, request *http.Request) {
		if _, ok := operationalAdmin(response, request, auth, false); !ok {
			return
		}
		id, ok := parseTenantID(response, request)
		if !ok {
			return
		}
		runID, err := uuid.Parse(chi.URLParam(request, "runId"))
		if err != nil {
			handleViewerReportError(response, request, report.ErrRunNotFound)
			return
		}
		now := time.Now().UTC()
		run, err := store.Get(request.Context(), runID, now)
		if handleViewerReportError(response, request, err) {
			return
		}
		if run.TenantID != id || run.Source != report.SourceAdmin || run.ReportKey != report.Key(chi.URLParam(request, "reportKey")) {
			handleViewerReportError(response, request, report.ErrRunNotFound)
			return
		}
		response.Header().Set("Cache-Control", "no-store")
		result := map[string]any{"run": reportRunResponse(run)}
		if run.ResultKind == report.ResultDetail && run.Status == report.StatusSucceeded {
			page, err := store.ListRows(request.Context(), run.ID, 0, report.AdminPreviewRowLimit, now)
			if handleViewerReportError(response, request, err) {
				return
			}
			for _, row := range page.Rows {
				delete(row, "bill_lines")
			}
			result["rows"] = page.Rows
		}
		writeJSON(response, http.StatusOK, result)
	})
}

func resolveAdminReportPeriod(kind report.ParameterKind, input adminReportRequest, location *time.Location, now time.Time) (report.Period, error) {
	switch kind {
	case report.CurrentOnly:
		return report.ResolvePeriod(report.AsOfRun, location, now, nil, nil)
	case report.AsOfDate:
		return report.ResolvePeriod(report.Custom, location, now, input.DateTo, input.DateTo)
	default:
		return report.ResolvePeriod(report.Custom, location, now, input.DateFrom, input.DateTo)
	}
}
