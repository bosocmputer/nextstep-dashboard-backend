package notification

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/bosocmputer/nextstep-dashboard-backend/internal/auth"
	"github.com/bosocmputer/nextstep-dashboard-backend/internal/line"
	"github.com/bosocmputer/nextstep-dashboard-backend/internal/report"
	"github.com/bosocmputer/nextstep-dashboard-backend/internal/schedule"
	"github.com/google/uuid"
)

var (
	ErrNoExecutionReady   = errors.New("no notification execution is ready")
	ErrExecutionLeaseLost = errors.New("notification execution lease was lost")
)

type ReportResult struct {
	RunID      uuid.UUID
	Key        report.Key
	Period     report.Period
	Metrics    map[string]string
	Dashboard  *report.Dashboard
	FinishedAt time.Time
}

type Target struct {
	RecipientID uuid.UUID
	ReportKeys  []report.Key
}

type Work struct {
	ID                     uuid.UUID
	TenantID               uuid.UUID
	ScheduleID             uuid.UUID
	MaterializationVersion int16
	OrderStatus            string
	TenantName             string
	Timezone               string
	SchedulePeriodPreset   report.Preset
	ScheduledFor           time.Time
	Pending                bool
	Partial                bool
	Reports                []ReportResult
	Targets                []Target
}

type PreparedDelivery struct {
	ID            uuid.UUID
	RecipientID   uuid.UUID
	RetryKey      uuid.UUID
	ReferenceHash []byte
	Payload       json.RawMessage
	ReportKeys    []report.Key
}

type Store interface {
	Claim(context.Context, string, time.Duration, time.Time) (Work, error)
	Defer(context.Context, uuid.UUID, string, time.Time, time.Time) error
	Fail(context.Context, uuid.UUID, string, string, time.Time) error
	Publish(context.Context, uuid.UUID, string, []PreparedDelivery, bool, time.Time) error
}

type Renderer func(line.FlexInput) (json.RawMessage, error)

type Worker struct {
	store         Store
	render        Renderer
	tokens        *auth.SessionManager
	entropy       io.Reader
	publicBaseURL *url.URL
	workerID      string
	now           func() time.Time
}

func NewWorker(store Store, render Renderer, tokens *auth.SessionManager, entropy io.Reader, publicBaseURL *url.URL, workerID string, now func() time.Time) *Worker {
	if entropy == nil {
		entropy = rand.Reader
	}
	return &Worker{store: store, render: render, tokens: tokens, entropy: entropy, publicBaseURL: publicBaseURL, workerID: workerID, now: now}
}

func (worker *Worker) ProcessOne(ctx context.Context) error {
	now := worker.now().UTC()
	work, err := worker.store.Claim(ctx, worker.workerID, time.Minute, now)
	if err != nil {
		return err
	}
	// A terminal report failure is authoritative even while sibling reports are
	// still queued. Deferring first would allow those siblings to keep querying
	// SML although this occurrence can no longer be delivered atomically.
	if work.Partial {
		return worker.store.Fail(ctx, work.ID, worker.workerID, "REPORT_SET_INCOMPLETE", now)
	}
	if work.Pending {
		return worker.store.Defer(ctx, work.ID, worker.workerID, now.Add(5*time.Second), now)
	}
	if len(work.Reports) == 0 {
		return worker.store.Fail(ctx, work.ID, worker.workerID, "ALL_REPORTS_FAILED", now)
	}
	if len(work.Targets) == 0 {
		return worker.store.Fail(ctx, work.ID, worker.workerID, "NO_ELIGIBLE_RECIPIENTS", now)
	}
	if !validReportContext(work) {
		return worker.store.Fail(ctx, work.ID, worker.workerID, "FLEX_REPORT_CONTEXT_INVALID", now)
	}
	prepared := make([]PreparedDelivery, 0, len(work.Targets))
	for _, target := range work.Targets {
		reports := permittedReports(work.Reports, target.ReportKeys)
		// Never turn an incomplete result set into a smaller card silently. The
		// database query applies the same invariant; this is the worker boundary.
		if len(reports) == 0 || len(reports) != len(target.ReportKeys) {
			continue
		}
		reference, referenceHash, err := worker.issueDeliveryReference()
		if err != nil {
			return worker.store.Fail(ctx, work.ID, worker.workerID, "DELIVERY_REFERENCE_FAILED", now)
		}
		overviewURL := *worker.publicBaseURL
		overviewURL.Path = "/app/tenant/" + work.TenantID.String()
		query := overviewURL.Query()
		query.Set("deliveryRef", reference)
		overviewURL.RawQuery = query.Encode()
		generatedAt := reports[0].FinishedAt
		flexReports := make([]line.FlexReport, 0, len(reports))
		for _, result := range reports {
			if result.FinishedAt.After(generatedAt) {
				generatedAt = result.FinishedAt
			}
			reportURL := *worker.publicBaseURL
			reportURL.Path = "/app/tenant/" + work.TenantID.String() + "/report/" + string(result.Key)
			reportQuery := reportURL.Query()
			reportQuery.Set("snapshotRunId", result.RunID.String())
			reportQuery.Set("deliveryRef", reference)
			reportURL.RawQuery = reportQuery.Encode()
			flexReports = append(flexReports, line.FlexReport{Key: result.Key, Metrics: result.Metrics, Dashboard: result.Dashboard, Period: result.Period, FinishedAt: result.FinishedAt, ActionURL: reportURL.String()})
		}
		payload, err := worker.render(line.FlexInput{
			TenantName: work.TenantName, Timezone: work.Timezone, Period: reports[0].Period, GeneratedAt: generatedAt,
			ActionURL: overviewURL.String(), Reports: flexReports,
		})
		if err != nil {
			return worker.store.Fail(ctx, work.ID, worker.workerID, "FLEX_RENDER_FAILED", now)
		}
		prepared = append(prepared, PreparedDelivery{
			ID: uuid.New(), RecipientID: target.RecipientID, RetryKey: uuid.New(), ReferenceHash: referenceHash, Payload: payload,
			ReportKeys: append([]report.Key(nil), target.ReportKeys...),
		})
	}
	if len(prepared) == 0 {
		return worker.store.Fail(ctx, work.ID, worker.workerID, "NO_ELIGIBLE_RECIPIENTS", now)
	}
	return worker.store.Publish(ctx, work.ID, worker.workerID, prepared, false, now)
}

func validReportContext(work Work) bool {
	reports := work.Reports
	if len(reports) == 0 {
		return false
	}
	period := reports[0].Period
	mixed := false
	for _, result := range reports {
		if result.RunID == uuid.Nil || result.FinishedAt.IsZero() {
			return false
		}
		mixed = mixed || result.Period != period
		if result.Dashboard != nil && (result.Dashboard.ReportKey != result.Key || result.Dashboard.Period != result.Period) {
			return false
		}
	}
	if !mixed {
		return true
	}
	if work.ScheduledFor.IsZero() || work.SchedulePeriodPreset == "" || work.Timezone != "Asia/Bangkok" {
		return false
	}
	location, err := time.LoadLocation(work.Timezone)
	if err != nil {
		return false
	}
	preset, cutoff := work.SchedulePeriodPreset, ""
	for _, result := range reports {
		if result.Period.Preset == report.BusinessDay {
			end, parseErr := time.Parse(time.RFC3339, result.Period.WindowEnd)
			if parseErr != nil {
				return false
			}
			preset, cutoff = report.BusinessDay, end.In(location).Format("15:04")
			break
		}
	}
	for _, result := range reports {
		definition, ok := report.DefinitionFor(result.Key)
		if !ok {
			return false
		}
		expected, err := schedule.ResolveEffectivePeriod(preset, definition.ParameterKind, location, work.ScheduledFor, cutoff)
		if err != nil || expected != result.Period {
			return false
		}
	}
	return true
}

func (worker *Worker) issueDeliveryReference() (string, []byte, error) {
	raw := make([]byte, 32)
	if _, err := io.ReadFull(worker.entropy, raw); err != nil {
		return "", nil, fmt.Errorf("generate delivery reference: %w", err)
	}
	reference := base64.RawURLEncoding.EncodeToString(raw)
	return reference, worker.tokens.HashToken("delivery-reference:" + reference), nil
}

func permittedReports(results []ReportResult, keys []report.Key) []ReportResult {
	allowed := make(map[report.Key]struct{}, len(keys))
	for _, key := range keys {
		allowed[key] = struct{}{}
	}
	filtered := make([]ReportResult, 0, len(results))
	for _, result := range results {
		if _, ok := allowed[result.Key]; ok {
			filtered = append(filtered, result)
		}
	}
	return filtered
}
