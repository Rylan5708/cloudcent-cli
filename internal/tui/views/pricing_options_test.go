//go:build tui

package views

import (
	"strings"
	"testing"

	"github.com/OverloadBlitz/cloudcent-cli/internal/api"
)

func testOptions() *PricingOptions {
	meta := &api.MetadataResponse{ProviderRegions: map[string][]string{
		"aws": {"us-east-1", "eu-west-1"},
		"gcp": {"us-central1"},
	}}
	products := &api.ProductsResponse{Categories: []api.ProductCategory{
		{Name: "Compute", Products: []api.ProductInfo{{Name: "Compute Instance", Providers: []string{"aws", "gcp"}}}},
		{Name: "Storage", Products: []api.ProductInfo{{Name: "Object Storage", Providers: []string{"aws"}}}},
	}}
	return NewPricingOptions(meta, products)
}

func TestPricingOptionsOfferEachProviderOfAProductInOneGroup(t *testing.T) {
	o := testOptions()
	if got := strings.Join(o.Products, "|"); got != "aws Compute Instance|gcp Compute Instance|aws Object Storage" {
		t.Fatalf("products = %s", got)
	}
	if o.ProductGroups["aws Compute Instance"] != o.ProductGroups["gcp Compute Instance"] ||
		o.ProductGroups["aws Compute Instance"] == o.ProductGroups["aws Object Storage"] {
		t.Fatalf("groups = %v", o.ProductGroups)
	}
	if got := strings.Join(o.ProductRegions["gcp Compute Instance"], ","); got != "us-central1" {
		t.Fatalf("regions before facets = %s, want the provider's", got)
	}
	if got := strings.Join(o.Regions, ","); got != "eu-west-1,us-central1,us-east-1" {
		t.Fatalf("all regions = %s", got)
	}
}

func TestFacetsNarrowRegionsAndAddAttributes(t *testing.T) {
	v := NewPricingView(80, 24)
	v.Options = testOptions()
	v.CommandBuilder.ProductTags = []string{"aws Compute Instance", "gcp Compute Instance"}

	if got := v.FacetsNeeded(); len(got) != 1 || got[0] != "Compute Instance" {
		t.Fatalf("facets needed = %v, want the one product once", got)
	}
	if got := v.FacetsNeeded(); len(got) != 0 {
		t.Fatalf("facets requested twice: %v", got)
	}

	v.Options.AddFacets(&api.FacetsResponse{
		Product: "Compute Instance",
		Regions: []string{"us-east-1", "us-central1"},
		Attributes: []api.FacetAttribute{
			{Key: "os", Values: []api.FacetValue{{Value: "Linux"}, {Value: "Windows"}}},
			{Key: "instance_type"},
		},
	})
	if got := strings.Join(v.Options.ProductRegions["aws Compute Instance"], ","); got != "us-east-1" {
		t.Fatalf("aws regions = %s, want only those the product is sold in", got)
	}
	if got := strings.Join(v.Options.ProductAttrs["gcp Compute Instance"], ","); got != "os,instance_type" {
		t.Fatalf("attrs = %s", got)
	}
	if got := strings.Join(v.Options.AttributeValues["aws Compute Instance"]["os"], ","); got != "Linux,Windows" {
		t.Fatalf("os values = %s", got)
	}
	if v.Options.ProductAttrs["aws Object Storage"] != nil {
		t.Fatal("another product's facets changed")
	}

	v.Options.FacetsFailed("Compute Instance")
	if got := v.FacetsNeeded(); len(got) != 1 {
		t.Fatalf("a failed product should be requested again, got %v", got)
	}
}

func TestSearchParamsFromBuilderTags(t *testing.T) {
	v := NewPricingView(80, 24)
	v.Options = testOptions()
	b := &v.CommandBuilder
	b.ProductTags = []string{"aws Compute Instance", "gcp Compute Instance"}
	b.RegionTags = []string{"us-east-1"}
	b.AttributeTags = []string{"os=Linux", "vcpu=2"}
	b.PriceTags = []string{"<0.2"}

	p, err := v.SearchParams()
	if err != nil {
		t.Fatal(err)
	}
	if p.Product != "Compute Instance" || strings.Join(p.Providers, ",") != "aws,gcp" || strings.Join(p.Regions, ",") != "us-east-1" ||
		len(p.Attrs) != 2 || p.Attrs[0] != [2]string{"os", "Linux"} || p.MaxPrice == nil || *p.MaxPrice != 0.2 || p.MinPrice != nil {
		t.Fatalf("params = %+v", p)
	}

	b.ProductTags = []string{"aws Compute Instance", "aws Object Storage"}
	if _, err := v.SearchParams(); err == nil || !strings.Contains(err.Error(), "one product at a time") {
		t.Fatalf("two products: %v", err)
	}
	b.ProductTags = nil
	if _, err := v.SearchParams(); err == nil {
		t.Fatal("no product should be an error")
	}

	// A history entry from before products were unified still names a provider and a product.
	v.Options = nil
	b.ProductTags = []string{"AWS Block Storage"}
	b.PriceTags = nil
	if p, err := v.SearchParams(); err != nil || p.Product != "Block Storage" || strings.Join(p.Providers, ",") != "aws" {
		t.Fatalf("legacy tag: %+v, %v", p, err)
	}
}
