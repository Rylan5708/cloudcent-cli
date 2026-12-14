package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestSearchPricingSendsFiltersAsQueryAndParsesColumns(t *testing.T) {
	min, max := 0.01, 0.2
	client := newTestClient(t, func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Path != "/pricing/search" {
			t.Fatalf("unexpected request: %s %s", req.Method, req.URL)
		}
		expectNoCredentials(t, req)
		q := req.URL.Query()
		for key, want := range map[string]string{
			"product": "Compute Instance", "provider": "aws,gcp", "region": "us-east-1",
			"min_price": "0.01", "max_price": "0.2", "sort": "on_demand", "order": "desc", "limit": "20", "offset": "40",
		} {
			if got := q.Get(key); got != want {
				t.Fatalf("%s = %q, want %q (query %s)", key, got, want, req.URL.RawQuery)
			}
		}
		if got := q["attr.os"]; len(got) != 2 || got[0] != "Linux" || got[1] != "Windows" {
			t.Fatalf("attr.os = %v, want both values", got)
		}
		return response(http.StatusOK, `{"results":[{"provider":"aws","region":"us-east-1","product":"Compute Instance",
			"attributes":{"instance_type":"t3.micro","vcpu":2.0},"prices":[{"pricingModel":"Reserved","offeringClass":"convertible","rates":[{"price":"0.005"}]}],
			"minPrice":0.0027,"maxPrice":0.1,"on_demand":0.0104,"spot":null,"unit":"hour",
			"priceCards":[{"model":"on_demand","unit":"hour","rate":0.0104,"effective_hourly":0.0104}]}],
			"total":41,"providers":[{"provider":"aws","count":41,"minPrice":0.0027,"maxPrice":0.2}],"limit":20,"offset":40}`), nil
	})

	resp, err := client.SearchPricing(SearchParams{
		Product: "Compute Instance", Providers: []string{"aws", "gcp"}, Regions: []string{"us-east-1"},
		Attrs: [][2]string{{"os", "Linux"}, {"os", "Windows"}}, MinPrice: &min, MaxPrice: &max,
		Sort: "on_demand", Desc: true, Limit: 20, Offset: 40,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Total != 41 || len(resp.Results) != 1 || resp.Providers[0].Count != 41 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	r := resp.Results[0]
	if r.Column("on_demand") == nil || *r.Column("on_demand") != 0.0104 || r.Column("spot") != nil || *r.Unit != "hour" {
		t.Fatalf("price columns not parsed: %+v", r)
	}
	if r.Attributes["instance_type"].String() != "t3.micro" || len(r.PriceCards) != 1 {
		t.Fatalf("row not parsed: %+v", r)
	}
	legacy := resp.AsPricingResponse()
	if legacy.Total != 41 || len(legacy.Data) != 1 || *legacy.Data[0].Prices[0].OfferingClass != "convertible" {
		t.Fatalf("legacy view lost fields: %+v", legacy)
	}
}

func TestSearchPricingExplainsABadRequest(t *testing.T) {
	client := newTestClient(t, func(req *http.Request) (*http.Response, error) {
		return response(http.StatusBadRequest, ""), nil
	})
	_, err := client.SearchPricing(SearchParams{Product: "Compute Instance", Attrs: [][2]string{{"instanceType", "t3.micro"}}})
	if err == nil || !strings.Contains(err.Error(), "cloudcent pricing facets") {
		t.Fatalf("expected a hint at facets, got %v", err)
	}
}

func TestFetchFacetsNamesAnUnknownProduct(t *testing.T) {
	client := newTestClient(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/pricing/facets" || req.URL.Query().Get("product") != "Nope Thing" {
			t.Fatalf("unexpected request: %s", req.URL)
		}
		return response(http.StatusNotFound, ""), nil
	})
	_, err := client.FetchFacets("Nope Thing")
	if err == nil || !strings.Contains(err.Error(), `unknown product "Nope Thing"`) {
		t.Fatalf("got %v", err)
	}
}

func TestFetchProductsParsesCategories(t *testing.T) {
	client := newTestClient(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/pricing/products" {
			t.Fatalf("unexpected request: %s", req.URL)
		}
		return response(http.StatusOK, `{"data":["Compute Instance"],"categories":[{"name":"Compute","products":[{"name":"Compute Instance","providers":["aws","oci"],"aliases":[]}]}]}`), nil
	})
	resp, err := client.FetchProducts()
	if err != nil || len(resp.Categories) != 1 || resp.Categories[0].Products[0].Providers[1] != "oci" {
		t.Fatalf("got %+v, %v", resp, err)
	}
}

func TestParsePriceFiltersKeepsTheTightestBounds(t *testing.T) {
	min, max, err := ParsePriceFilters([]string{">0.01", ">=0.02", "<0.5", "<= 0.3", " "})
	if err != nil || min == nil || *min != 0.02 || max == nil || *max != 0.3 {
		t.Fatalf("got %v %v %v", min, max, err)
	}
	for _, bad := range []string{"0.1", "=0.1", "<abc", "~1"} {
		if _, _, err := ParsePriceFilters([]string{bad}); err == nil {
			t.Fatalf("%q should be rejected", bad)
		}
	}
}
