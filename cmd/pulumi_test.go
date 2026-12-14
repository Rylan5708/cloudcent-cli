package cmd

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// captureStdout runs fn and returns what it wrote to os.Stdout.
func captureStdout(t *testing.T, fn func()) []byte {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = orig }()
	fn()
	w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A project with no resources must still write a JSON document: the GitHub Action reads it as
// the base branch's baseline and for its totals.
func TestNoResourcesStillWritesJSONUsableAsABaseline(t *testing.T) {
	var runErr error
	out := captureStdout(t, func() { runErr = finishPulumiEstimate(pulumiEstimateCmd, nil, true) })
	if runErr != nil {
		t.Fatalf("finish: %v", runErr)
	}

	var doc struct {
		Resources []json.RawMessage `json:"resources"`
		Totals    struct {
			MonthlyTotal string `json:"monthly_total"`
			Unpriced     *int   `json:"unpriced"`
		} `json:"totals"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if doc.Resources == nil || len(doc.Resources) != 0 || doc.Totals.MonthlyTotal != "0" ||
		doc.Totals.Unpriced == nil || *doc.Totals.Unpriced != 0 {
		t.Fatalf("unexpected document: %s", out)
	}

	path := filepath.Join(t.TempDir(), "base.json")
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
	if v, err := readBaselineMonthlyTotal(path); err != nil || v != 0 {
		t.Fatalf("baseline = %v, %v; want 0, nil", v, err)
	}
}
