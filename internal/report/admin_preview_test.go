package report

import (
	"regexp"
	"strings"
	"testing"
)

func TestAdminPreviewLimitsEveryApprovedStatement(t *testing.T) {
	finalLimit := regexp.MustCompile(`(?i)\nlimit [0-9]+$`)
	period := Period{Preset: Custom, DateFrom: "2026-12-01", DateTo: "2026-12-11"}
	for _, key := range Keys() {
		for _, kind := range []ResultKind{ResultSummary, ResultDetail} {
			preview, err := BuildAdminPreviewQueryPlan(key, period, kind)
			if err != nil || len(preview.Steps) == 0 {
				t.Fatalf("%s %s: %v", key, kind, err)
			}
			full, err := BuildQueryPlanForProjection(key, period, kind)
			if err != nil || len(preview.Steps) != len(full.Steps) {
				t.Fatalf("%s %s: plan differs: %v", key, kind, err)
			}
			for index, step := range preview.Steps {
				sql, err := RenderSQL(step.Query)
				if err != nil || !strings.HasSuffix(sql, "\nLIMIT 10") {
					t.Fatalf("%s %s %s does not render a 10-row preview: %v", key, kind, step.Name, err)
				}
				if strings.TrimSuffix(step.Query.SQL, "\nLIMIT 10") != finalLimit.ReplaceAllString(strings.TrimSpace(full.Steps[index].Query.SQL), "") {
					t.Fatalf("%s %s %s changed the original statement or ordering", key, kind, step.Name)
				}
			}
		}
	}
}
