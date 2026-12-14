package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// MaxSearchLimit is the most rows /pricing/search returns in one call; the server caps larger requests.
const MaxSearchLimit = 100

// PriceColumns are the search results' normalized price columns, in display order.
var PriceColumns = []string{"on_demand", "spot", "reserved_1yr", "reserved_3yr", "savings_plan_1yr", "savings_plan_3yr"}

// SearchParams filters GET /pricing/search. Product is a unified product name ("Compute Instance")
// from GET /pricing/products; attribute keys are unified keys from GET /pricing/facets.
type SearchParams struct {
	Product   string
	Providers []string
	Regions   []string
	// Attrs are key/value pairs; values given for the same key match any of them.
	Attrs    [][2]string
	MinPrice *float64
	MaxPrice *float64
	Sort     string // provider, region, min_price, max_price, a price column, or attr.<key>
	Desc     bool
	Limit    int
	Offset   int
}

func (p SearchParams) query() url.Values {
	q := url.Values{}
	if p.Product != "" {
		q.Set("product", p.Product)
	}
	if len(p.Providers) > 0 {
		q.Set("provider", strings.Join(p.Providers, ","))
	}
	if len(p.Regions) > 0 {
		q.Set("region", strings.Join(p.Regions, ","))
	}
	for _, kv := range p.Attrs {
		q.Add("attr."+kv[0], kv[1])
	}
	if p.MinPrice != nil {
		q.Set("min_price", strconv.FormatFloat(*p.MinPrice, 'f', -1, 64))
	}
	if p.MaxPrice != nil {
		q.Set("max_price", strconv.FormatFloat(*p.MaxPrice, 'f', -1, 64))
	}
	if p.Sort != "" {
		q.Set("sort", p.Sort)
		if p.Desc {
			q.Set("order", "desc")
		}
	}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	if p.Offset > 0 {
		q.Set("offset", strconv.Itoa(p.Offset))
	}
	return q
}

// PriceCard is one rate card of a search result, normalized by the API (model, term, payment, unit).
type PriceCard struct {
	Model           string   `json:"model"`
	Term            string   `json:"term,omitempty"`
	Payment         string   `json:"payment,omitempty"`
	OfferingClass   string   `json:"offering_class,omitempty"`
	License         string   `json:"license,omitempty"`
	Unit            string   `json:"unit,omitempty"`
	Rate            *float64 `json:"rate,omitempty"`
	Upfront         *float64 `json:"upfront,omitempty"`
	EffectiveHourly *float64 `json:"effective_hourly,omitempty"`
}

// SearchResult is one price row: the raw provider prices plus the API's normalized columns.
type SearchResult struct {
	PricingItem
	OnDemand       *float64    `json:"on_demand"`
	Spot           *float64    `json:"spot"`
	Reserved1yr    *float64    `json:"reserved_1yr"`
	Reserved3yr    *float64    `json:"reserved_3yr"`
	SavingsPlan1yr *float64    `json:"savings_plan_1yr"`
	SavingsPlan3yr *float64    `json:"savings_plan_3yr"`
	Unit           *string     `json:"unit"`
	PriceCards     []PriceCard `json:"priceCards,omitempty"`
}

// Column returns the named price column (see PriceColumns), or nil when the row has no such price.
func (r SearchResult) Column(name string) *float64 {
	switch name {
	case "on_demand":
		return r.OnDemand
	case "spot":
		return r.Spot
	case "reserved_1yr":
		return r.Reserved1yr
	case "reserved_3yr":
		return r.Reserved3yr
	case "savings_plan_1yr":
		return r.SavingsPlan1yr
	case "savings_plan_3yr":
		return r.SavingsPlan3yr
	}
	return nil
}

// ProviderSummary counts the matches of one provider across every page.
type ProviderSummary struct {
	Provider string   `json:"provider"`
	Count    int64    `json:"count"`
	MinPrice *float64 `json:"minPrice"`
	MaxPrice *float64 `json:"maxPrice"`
}

// SearchResponse is one page of GET /pricing/search.
type SearchResponse struct {
	Results   []SearchResult    `json:"results"`
	Total     int64             `json:"total"`
	Providers []ProviderSummary `json:"providers"`
	Limit     int               `json:"limit"`
	Offset    int               `json:"offset"`
}

// AsPricingResponse keeps only the fields the TUI and its history cache use.
func (r *SearchResponse) AsPricingResponse() *PricingAPIResponse {
	out := &PricingAPIResponse{Data: make([]PricingItem, 0, len(r.Results)), Total: r.Total}
	for _, res := range r.Results {
		out.Data = append(out.Data, res.PricingItem)
	}
	return out
}

// ProductInfo is one product of GET /pricing/products.
type ProductInfo struct {
	Name      string   `json:"name"`
	Providers []string `json:"providers"`
	Aliases   []string `json:"aliases"`
}

// ProductCategory groups products, in display order.
type ProductCategory struct {
	Name     string        `json:"name"`
	Products []ProductInfo `json:"products"`
}

// ProductsResponse is GET /pricing/products.
type ProductsResponse struct {
	Data       []string          `json:"data"`
	Categories []ProductCategory `json:"categories"`
}

// FacetValue is one value of an attribute and how many rows carry it.
type FacetValue struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

// FacetAttribute is one filterable attribute of a product. Values is empty when it has too many to list.
type FacetAttribute struct {
	Key      string       `json:"key"`
	Type     string       `json:"type,omitempty"`
	Unit     string       `json:"unit,omitempty"`
	FillRate float64      `json:"fill_rate"`
	Values   []FacetValue `json:"values"`
}

// FacetsResponse is GET /pricing/facets for one product.
type FacetsResponse struct {
	Product      string           `json:"product"`
	Providers    []string         `json:"providers"`
	Regions      []string         `json:"regions"`
	Attributes   []FacetAttribute `json:"attributes"`
	PriceColumns []string         `json:"price_columns"`
}

// SearchPricing calls GET /pricing/search.
func (c *Client) SearchPricing(p SearchParams) (*SearchResponse, error) {
	status, body, err := c.get(APIBaseURL + "/pricing/search?" + p.query().Encode())
	if err != nil {
		return nil, fmt.Errorf("failed to connect to pricing API: %w", err)
	}
	if status == http.StatusBadRequest {
		return nil, fmt.Errorf("pricing search rejected the filters: check attribute keys with 'cloudcent pricing facets \"%s\"' (keys are lowercase, e.g. instance_type) and sort names", p.Product)
	}
	if status >= 300 {
		return nil, statusError("pricing search failed", status, body)
	}
	var out SearchResponse
	if err := decode(body, &out, "pricing search"); err != nil {
		return nil, err
	}
	return &out, nil
}

// FetchProducts calls GET /pricing/products.
func (c *Client) FetchProducts() (*ProductsResponse, error) {
	status, body, err := c.get(APIBaseURL + "/pricing/products")
	if err != nil {
		return nil, fmt.Errorf("failed to connect to pricing API: %w", err)
	}
	if status >= 300 {
		return nil, statusError("listing products failed", status, body)
	}
	var out ProductsResponse
	if err := decode(body, &out, "products"); err != nil {
		return nil, err
	}
	return &out, nil
}

// FetchFacets calls GET /pricing/facets for one product (a name or a former name).
func (c *Client) FetchFacets(product string) (*FacetsResponse, error) {
	status, body, err := c.get(APIBaseURL + "/pricing/facets?" + url.Values{"product": {product}}.Encode())
	if err != nil {
		return nil, fmt.Errorf("failed to connect to pricing API: %w", err)
	}
	if status == http.StatusNotFound {
		return nil, fmt.Errorf("unknown product %q: see 'cloudcent pricing products'", product)
	}
	if status >= 300 {
		return nil, statusError("fetching facets failed", status, body)
	}
	var out FacetsResponse
	if err := decode(body, &out, "facets"); err != nil {
		return nil, err
	}
	return &out, nil
}

func decode(body []byte, v any, what string) error {
	if err := json.Unmarshal(body, v); err != nil {
		preview := string(body)
		if len(preview) > 500 {
			preview = preview[:500]
		}
		return fmt.Errorf("failed to parse %s response: %w (first 500 chars: %s)", what, err, preview)
	}
	return nil
}

// ParsePriceFilters turns filters like "<0.1" or ">=0.02" into the search's price bounds: a lower
// bound applies to a row's cheapest price, an upper bound to its dearest. Strict and inclusive
// operators both become inclusive bounds; repeated bounds keep the tightest.
func ParsePriceFilters(filters []string) (min, max *float64, err error) {
	for _, f := range filters {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		op := strings.TrimRight(f[:min2(2, len(f))], "0123456789.-+ ")
		if op != ">" && op != ">=" && op != "<" && op != "<=" {
			return nil, nil, fmt.Errorf("invalid price filter %q: use <, <=, > or >= and a number, e.g. \"<0.1\"", f)
		}
		v, perr := strconv.ParseFloat(strings.TrimSpace(f[len(op):]), 64)
		if perr != nil {
			return nil, nil, fmt.Errorf("invalid price filter %q: %q is not a number", f, strings.TrimSpace(f[len(op):]))
		}
		if strings.HasPrefix(op, ">") {
			if min == nil || v > *min {
				min = &v
			}
		} else if max == nil || v < *max {
			max = &v
		}
	}
	return min, max, nil
}

func min2(a, b int) int {
	if a < b {
		return a
	}
	return b
}
