//go:build tui

package tui

import (
	"bytes"
	"compress/gzip"
	"os"
	"strings"
	"testing"

	"github.com/OverloadBlitz/cloudcent-cli/internal/api"
	"github.com/OverloadBlitz/cloudcent-cli/internal/config"
	tea "github.com/charmbracelet/bubbletea"
)

func writeMetadata(t *testing.T, doc string) {
	t.Helper()
	path, err := config.MetadataGzPath()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write([]byte(doc))
	zw.Close()
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func press(t *testing.T, m tea.Model, keys ...tea.KeyMsg) (tea.Model, []tea.Cmd) {
	t.Helper()
	var cmds []tea.Cmd
	for _, k := range keys {
		var cmd tea.Cmd
		m, cmd = m.Update(k)
		cmds = append(cmds, cmd)
	}
	return m, cmds
}

func typed(s string) []tea.KeyMsg {
	keys := make([]tea.KeyMsg, 0, len(s))
	for _, r := range s {
		keys = append(keys, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return keys
}

// A product picked in the builder asks for its facets, and Enter turns the tags into one search.
func TestPickingAProductLoadsItsFacetsAndBuildsTheSearch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	writeMetadata(t, `{"provider_regions":{"aws":["us-east-1","eu-west-1"],"gcp":["us-central1"]}}`)
	// Commands are returned, never run, so nothing reaches the network.
	app, err := NewApp("test")
	if err != nil {
		t.Fatal(err)
	}
	if app.viewMode != ViewModePricing || app.meta == nil || app.startupCmd == nil {
		t.Fatalf("NewApp should load the metadata and start the product fetch: mode=%v meta=%v", app.viewMode, app.meta)
	}

	var m tea.Model = *app
	m, _ = m.Update(productsResultMsg{resp: &api.ProductsResponse{Categories: []api.ProductCategory{
		{Name: "Compute", Products: []api.ProductInfo{{Name: "Compute Instance", Providers: []string{"aws", "gcp"}}}},
	}}})

	keys := append(typed("aws comp"), tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeySpace})
	m, cmds := press(t, m, keys...)
	a := m.(App)
	if got := strings.Join(a.pricingView.CommandBuilder.ProductTags, ","); got != "aws Compute Instance" {
		t.Fatalf("product tags = %q", got)
	}
	if cmds[len(cmds)-1] == nil || len(a.pricingView.FacetsNeeded()) != 0 {
		t.Fatal("picking the product should have requested its facets, once")
	}

	m, _ = m.Update(facetsResultMsg{product: "Compute Instance", resp: &api.FacetsResponse{
		Product: "Compute Instance", Regions: []string{"us-east-1"},
		Attributes: []api.FacetAttribute{{Key: "os", Values: []api.FacetValue{{Value: "Linux"}}}},
	}})
	a = m.(App)
	if got := strings.Join(a.pricingView.Options.ProductRegions["aws Compute Instance"], ","); got != "us-east-1" {
		t.Fatalf("regions after facets = %q", got)
	}

	// Region field: pick us-east-1.
	m, _ = press(t, m, tea.KeyMsg{Type: tea.KeyUp}, tea.KeyMsg{Type: tea.KeyRight})
	m, _ = press(t, m, typed("us-east")...)
	m, _ = press(t, m, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeySpace}, tea.KeyMsg{Type: tea.KeyUp})
	a = m.(App)
	if got := strings.Join(a.pricingView.CommandBuilder.RegionTags, ","); got != "us-east-1" {
		t.Fatalf("region tags = %q (suggestions %v)", got, a.pricingView.SuggestionsCache)
	}

	p, err := a.pricingView.SearchParams()
	if err != nil {
		t.Fatal(err)
	}
	if p.Product != "Compute Instance" || strings.Join(p.Providers, ",") != "aws" || strings.Join(p.Regions, ",") != "us-east-1" {
		t.Fatalf("search = %+v", p)
	}

	m, _ = press(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	a = m.(App)
	if !a.pricingView.Loading || a.pricingView.ErrorMessage != "" {
		t.Fatalf("enter should start the search: loading=%v error=%q", a.pricingView.Loading, a.pricingView.ErrorMessage)
	}
}
