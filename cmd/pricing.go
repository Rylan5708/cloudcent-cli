package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/OverloadBlitz/cloudcent-cli/internal/api"
	"github.com/spf13/cobra"
)

var pricingCmd = &cobra.Command{
	Use:   "pricing",
	Short: "Search cloud pricing",
	Long: `Search one product's prices across providers and regions.

Products are unified names ("Compute Instance", "Object Storage"): list them with
'cloudcent pricing products'. Attribute keys are unified too (instance_type, vcpu,
memory, os): list a product's keys and values with 'cloudcent pricing facets <product>'.`,
	Example: `  cloudcent pricing -p "Compute Instance" --provider aws -r us-east-1 -a instance_type=t3.micro
  cloudcent pricing -p "Compute Instance" -a vcpu=2 -a memory=8 --price "<0.2" --sort on_demand
  cloudcent pricing products
  cloudcent pricing facets "Compute Instance"`,
	Args: cobra.NoArgs,
	RunE: runPricing,
}

var pricingProductsCmd = &cobra.Command{
	Use:   "products",
	Short: "List the products pricing can search, by category",
	Args:  cobra.NoArgs,
	RunE:  runPricingProducts,
}

var pricingFacetsCmd = &cobra.Command{
	Use:   "facets <product>",
	Short: "List a product's providers, regions and filterable attributes",
	Args:  cobra.ExactArgs(1),
	RunE:  runPricingFacets,
}

var (
	pricingProduct   string
	pricingProviders []string
	pricingRegions   []string
	pricingAttrs     []string
	pricingPrices    []string
	pricingSort      string
	pricingDesc      bool
	pricingLimit     int
	pricingOffset    int
	pricingOutput    string
)

func init() {
	f := pricingCmd.Flags()
	f.StringVarP(&pricingProduct, "product", "p", "", "Product, e.g. \"Compute Instance\" (see 'cloudcent pricing products')")
	f.StringArrayVar(&pricingProviders, "provider", nil, "Provider: aws, azure, gcp, oci (repeatable)")
	f.StringArrayVarP(&pricingRegions, "regions", "r", nil, "Region, e.g. us-east-1 (repeatable)")
	f.StringArrayVarP(&pricingAttrs, "attrs", "a", nil, "Attribute filter key=value, e.g. instance_type=t3.micro (repeatable; values of one key match any)")
	f.StringArrayVar(&pricingPrices, "price", nil, "Price filter, e.g. \"<0.1\" or \">=0.02\" (repeatable)")
	f.StringVar(&pricingSort, "sort", "", "Sort by provider, region, min_price, max_price, a price column (on_demand, spot, reserved_1yr, ...) or attr.<key>")
	f.BoolVar(&pricingDesc, "desc", false, "Sort descending")
	f.IntVarP(&pricingLimit, "limit", "l", 20, fmt.Sprintf("Results per page (at most %d)", api.MaxSearchLimit))
	f.IntVar(&pricingOffset, "offset", 0, "Results to skip, for the next page")
	f.StringVarP(&pricingOutput, "output", "o", "table", "Output format: table or json")
	pricingProductsCmd.Flags().StringVarP(&pricingOutput, "output", "o", "table", "Output format: table or json")
	pricingFacetsCmd.Flags().StringVarP(&pricingOutput, "output", "o", "table", "Output format: table or json")
	pricingCmd.AddCommand(pricingProductsCmd, pricingFacetsCmd)
}

// buildSearchParams turns the pricing flags into a search.
func buildSearchParams() (api.SearchParams, error) {
	p := api.SearchParams{
		Product:   strings.TrimSpace(pricingProduct),
		Providers: pricingProviders,
		Regions:   pricingRegions,
		Sort:      pricingSort,
		Desc:      pricingDesc,
		Limit:     pricingLimit,
		Offset:    pricingOffset,
	}
	if p.Product == "" {
		return p, fmt.Errorf("--product is required, e.g. -p \"Compute Instance\" (see 'cloudcent pricing products')")
	}
	if p.Limit < 1 || p.Limit > api.MaxSearchLimit {
		return p, fmt.Errorf("--limit must be between 1 and %d", api.MaxSearchLimit)
	}
	for _, a := range pricingAttrs {
		k, v, ok := strings.Cut(a, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || k == "" || v == "" {
			return p, fmt.Errorf("invalid attribute filter %q: expected key=value", a)
		}
		// Keys go as typed: a wrong one ("instanceType") is a 400 with a hint, not a silent empty result.
		p.Attrs = append(p.Attrs, [2]string{k, v})
	}
	var err error
	if p.MinPrice, p.MaxPrice, err = api.ParsePriceFilters(pricingPrices); err != nil {
		return p, err
	}
	return p, nil
}

func runPricing(cmd *cobra.Command, args []string) error {
	params, err := buildSearchParams()
	if err != nil {
		return err
	}
	resp, err := api.New().SearchPricing(params)
	if err != nil {
		return err
	}
	if pricingOutput == "json" {
		return printJSON(resp)
	}
	if len(resp.Results) == 0 {
		if resp.Total > 0 {
			fmt.Printf("No results past offset %d (%d in all).\n", params.Offset, resp.Total)
		} else {
			fmt.Println("No results found. Check the product with 'cloudcent pricing products' and attribute values with 'cloudcent pricing facets'.")
		}
		return nil
	}

	// The API resolves a former name ("App Service") to the product's current one.
	product := params.Product
	if p := resp.Results[0].Product; p != "" {
		product = p
	}
	fmt.Printf("%s: results %d–%d of %d", product, resp.Offset+1, resp.Offset+len(resp.Results), resp.Total)
	if len(resp.Providers) > 1 {
		parts := make([]string, 0, len(resp.Providers))
		for _, s := range resp.Providers {
			parts = append(parts, fmt.Sprintf("%s %d", s.Provider, s.Count))
		}
		fmt.Printf(" (%s)", strings.Join(parts, ", "))
	}
	fmt.Print("\n\n")

	for _, r := range resp.Results {
		fmt.Printf("  %s | %s\n", r.Provider, r.Region)
		if specs := formatSpecs(r.Attributes); specs != "" {
			fmt.Printf("    %s\n", specs)
		}
		unit := ""
		if r.Unit != nil && *r.Unit != "" {
			unit = "/" + *r.Unit
		}
		var cols []string
		for _, c := range api.PriceColumns {
			if v := r.Column(c); v != nil {
				cols = append(cols, fmt.Sprintf("%s $%s%s", priceColumnLabel(c), formatPrice(*v), unit))
			}
		}
		if len(cols) > 0 {
			fmt.Printf("    %s\n", strings.Join(cols, " · "))
		} else if r.MinPrice != nil {
			fmt.Printf("    $%s – $%s\n", r.MinPrice.String(), maxPriceString(r))
		}
		fmt.Println()
	}
	if next := resp.Offset + len(resp.Results); int64(next) < resp.Total {
		fmt.Printf("Next page: --offset %d\n", next)
	}
	return nil
}

func maxPriceString(r api.SearchResult) string {
	if r.MaxPrice == nil {
		return "?"
	}
	return r.MaxPrice.String()
}

// specsSkipped are attributes every row of a product shares or that only exist to match on.
var specsSkipped = map[string]bool{"product_name": true}

// formatSpecs renders a row's attributes as key=value, sorted, leaving out internal keys.
func formatSpecs(attrs map[string]*api.AttrValue) string {
	keys := make([]string, 0, len(attrs))
	for k, v := range attrs {
		if v == nil || specsSkipped[k] || strings.HasSuffix(k, "_key") {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		s := attrs[k].String()
		if s == "" || s == "null" {
			continue
		}
		parts = append(parts, k+"="+strings.TrimSuffix(s, ".0"))
	}
	return strings.Join(parts, ", ")
}

func priceColumnLabel(c string) string {
	switch c {
	case "on_demand":
		return "On-demand"
	case "spot":
		return "Spot"
	case "reserved_1yr":
		return "Reserved 1yr"
	case "reserved_3yr":
		return "Reserved 3yr"
	case "savings_plan_1yr":
		return "Savings Plan 1yr"
	case "savings_plan_3yr":
		return "Savings Plan 3yr"
	}
	return c
}

func formatPrice(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func runPricingProducts(cmd *cobra.Command, args []string) error {
	resp, err := api.New().FetchProducts()
	if err != nil {
		return err
	}
	if pricingOutput == "json" {
		return printJSON(resp)
	}
	if len(resp.Categories) == 0 {
		for _, name := range resp.Data {
			fmt.Println(name)
		}
		return nil
	}
	for _, c := range resp.Categories {
		fmt.Println(c.Name)
		for _, p := range c.Products {
			line := fmt.Sprintf("  %-28s %s", p.Name, strings.Join(p.Providers, ", "))
			if len(p.Aliases) > 0 {
				line += fmt.Sprintf("  (formerly %s)", strings.Join(p.Aliases, ", "))
			}
			fmt.Println(line)
		}
	}
	return nil
}

// facetValuesShown caps how many values a facet lists in table output.
const facetValuesShown = 8

func runPricingFacets(cmd *cobra.Command, args []string) error {
	resp, err := api.New().FetchFacets(args[0])
	if err != nil {
		return err
	}
	if pricingOutput == "json" {
		return printJSON(resp)
	}
	fmt.Printf("%s\n", resp.Product)
	fmt.Printf("  Providers: %s\n", strings.Join(resp.Providers, ", "))
	fmt.Printf("  Regions:   %d (filter with -r)\n", len(resp.Regions))
	if len(resp.PriceColumns) > 0 {
		fmt.Printf("  Prices:    %s (sort with --sort)\n", strings.Join(resp.PriceColumns, ", "))
	}
	fmt.Println("\nAttributes (filter with -a key=value):")
	for _, a := range resp.Attributes {
		kind := a.Type
		if a.Unit != "" {
			kind += ", " + a.Unit
		}
		line := fmt.Sprintf("  %-22s %-18s %3.0f%% filled", a.Key, kind, a.FillRate*100)
		if len(a.Values) > 0 {
			vals := make([]string, 0, facetValuesShown)
			for i, v := range a.Values {
				if i == facetValuesShown {
					vals = append(vals, fmt.Sprintf("…%d more", len(a.Values)-facetValuesShown))
					break
				}
				vals = append(vals, v.Value)
			}
			line += "  " + strings.Join(vals, ", ")
		} else {
			line += "  (too many values to list)"
		}
		fmt.Println(line)
	}
	return nil
}
