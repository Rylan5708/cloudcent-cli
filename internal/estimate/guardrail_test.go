package estimate

import (
	"strings"
	"testing"

	"github.com/OverloadBlitz/cloudcent-cli/internal/pulumi/resources"
	"github.com/shopspring/decimal"
)

func unpricedResults() []resources.EstimateResult {
	return []resources.EstimateResult{
		{ResourceName: "web", EffectiveRate: decimal.RequireFromString("0.0104")},
		{ResourceName: "queue", StatusMsg: StatusUnsupported},
		{ResourceName: "fn", SubLabel: "Requests", StatusMsg: StatusUnsupported},
		{ResourceName: "role", StatusMsg: StatusFree},
	}
}

func TestComputeTotalsCountsUnpricedButNotFreeResources(t *testing.T) {
	totals := ComputeTotals(unpricedResults())
	if totals.Unpriced != 2 {
		t.Fatalf("unpriced = %d, want 2", totals.Unpriced)
	}
	if got := strings.Join(totals.UnpricedNames, ","); got != "queue,fn/Requests" {
		t.Fatalf("unpriced names = %q", got)
	}
	if totals.MonthlyTotal != "7.592" {
		t.Fatalf("monthly total = %s, want 7.592 (0.0104 × 730)", totals.MonthlyTotal)
	}
}

func TestGuardrailPassesWithUnpricedResourcesUnlessAskedToFail(t *testing.T) {
	totals := ComputeTotals(unpricedResults())
	budget := 100.0

	res := EvaluateGuardrail(totals, GuardrailConfig{Budget: &budget})
	if !res.Passed || res.Unpriced != 2 {
		t.Fatalf("without FailOnUnpriced: passed=%v unpriced=%d, want true and 2", res.Passed, res.Unpriced)
	}

	res = EvaluateGuardrail(totals, GuardrailConfig{Budget: &budget, FailOnUnpriced: true})
	if res.Passed || len(res.Breaches) != 1 || !strings.Contains(res.Breaches[0], "2 resource(s) could not be priced") ||
		!strings.Contains(res.Breaches[0], "queue, fn/Requests") {
		t.Fatalf("with FailOnUnpriced: passed=%v breaches=%v", res.Passed, res.Breaches)
	}
}

func TestFailOnUnpricedAloneEnablesTheGuardrail(t *testing.T) {
	if !(GuardrailConfig{FailOnUnpriced: true}).Enabled() {
		t.Fatal("FailOnUnpriced should enable the guardrail, so a breach drives exit code 2")
	}
	res := EvaluateGuardrail(ComputeTotals(nil), GuardrailConfig{FailOnUnpriced: true})
	if !res.Passed {
		t.Fatalf("nothing unpriced should pass: %v", res.Breaches)
	}
}

func TestSummarizeNamesCapsTheList(t *testing.T) {
	got := summarizeNames([]string{"a", "b", "c", "d"}, 2)
	if got != "a, b, ...and 2 more" {
		t.Fatalf("got %q", got)
	}
}
