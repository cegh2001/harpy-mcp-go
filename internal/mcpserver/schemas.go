package mcpserver

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
)

var (
	ValidRegions = []string{"all", "la-guaira", "caracas"}
	ValidTiers   = []string{"all", "basic", "standard", "premium_imported"}
	ValidCategories = []string{
		"all",
		"grains_flours",
		"legumes",
		"oils_fats",
		"dairy_eggs",
		"proteins",
		"pantry",
		"personal_care",
		"household_cleaning",
	}
)

type ShoppingItemInput struct {
	QueryOrSlug string   `json:"queryOrSlug" jsonschema:"Free-text Spanish product name (e.g. 'harina PAN', 'aceite', 'arroz') OR canonical slug directly."`
	Quantity    *float64 `json:"quantity,omitempty" jsonschema:"Quantity in product base units (kg, l, or unit)."`
}

type FindBestPlacesInput struct {
	Items           []ShoppingItemInput `json:"items" jsonschema:"One or more items the user wants to price and buy."`
	Region          string              `json:"region,omitempty" jsonschema:"Geographic region filter. Map 'Maiquetía', 'Catia La Mar', 'Vargas', or 'La Guaira' to 'la-guaira'; 'Caracas' or 'Distrito Capital' to 'caracas'; otherwise 'all'."`
	Tier            string              `json:"tier,omitempty" jsonschema:"Product quality/price tier filter: 'basic' (economy/local budget), 'standard' (mainstream national brands), 'premium_imported' (imported/gourmet), or 'all' (includes untagged SKUs)."`
	ExcludeOutliers *bool               `json:"excludeOutliers,omitempty" jsonschema:"Exclude statistical MAD price outliers when recommending stores."`
	OnlyInStock     *bool               `json:"onlyInStock,omitempty" jsonschema:"Consider only in-stock retailer offers."`
}

type SearchProductsInput struct {
	Query       string `json:"q,omitempty" jsonschema:"Optional substring filter by product name or slug."`
	Category    string `json:"category,omitempty" jsonschema:"Canonical Venezuelan basic-basket category filter."`
	Region      string `json:"region,omitempty" jsonschema:"Geographic region filter. Map 'Maiquetía', 'Catia La Mar', 'Vargas', or 'La Guaira' to 'la-guaira'; 'Caracas' or 'Distrito Capital' to 'caracas'; otherwise 'all'."`
	Tier        string `json:"tier,omitempty" jsonschema:"Product quality/price tier filter: 'basic' (economy/local budget), 'standard' (mainstream national brands), 'premium_imported' (imported/gourmet), or 'all' (includes untagged SKUs)."`
	OnlyInStock *bool  `json:"onlyInStock,omitempty" jsonschema:"When true, exclude products with zero in-stock offers."`
}

type CompareProductPricesInput struct {
	Slug        string `json:"slug" jsonschema:"Exact canonical product slug (e.g. 'harina-maiz-precocida', 'arroz-blanco', 'atun-lata'). If unknown, a 404 returns valid slug suggestions."`
	Region      string `json:"region,omitempty" jsonschema:"Geographic region filter. Map 'Maiquetía', 'Catia La Mar', 'Vargas', or 'La Guaira' to 'la-guaira'; 'Caracas' or 'Distrito Capital' to 'caracas'; otherwise 'all'."`
	Tier        string `json:"tier,omitempty" jsonschema:"Product quality/price tier filter: 'basic' (economy/local budget), 'standard' (mainstream national brands), 'premium_imported' (imported/gourmet), or 'all' (includes untagged SKUs)."`
	OnlyInStock *bool  `json:"onlyInStock,omitempty" jsonschema:"When true, show only in-stock retailer offers."`
}

type GetMarketOverviewInput struct {
	Region string `json:"region,omitempty" jsonschema:"Geographic region filter. Map 'Maiquetía', 'Catia La Mar', 'Vargas', or 'La Guaira' to 'la-guaira'; 'Caracas' or 'Distrito Capital' to 'caracas'; otherwise 'all'."`
}

func stringSliceToAny(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func applyEnumAndDefault(prop *jsonschema.Schema, values []string, def string) {
	if prop == nil {
		return
	}
	prop.Enum = stringSliceToAny(values)
	if def != "" {
		raw, _ := json.Marshal(def)
		prop.Default = raw
	}
}

func applyBoolDefault(prop *jsonschema.Schema, def bool) {
	if prop == nil {
		return
	}
	raw, _ := json.Marshal(def)
	prop.Default = raw
}

func collapseNullableTypes(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	if len(s.Types) > 0 {
		nonNull := make([]string, 0, len(s.Types))
		for _, t := range s.Types {
			if t != "null" {
				nonNull = append(nonNull, t)
			}
		}
		if len(nonNull) == 1 {
			s.Type = nonNull[0]
			s.Types = nil
		}
	}
	for _, prop := range s.Properties {
		collapseNullableTypes(prop)
	}
	collapseNullableTypes(s.Items)
	for _, item := range s.ItemsArray {
		collapseNullableTypes(item)
	}
	for _, sub := range s.AnyOf {
		collapseNullableTypes(sub)
	}
	for _, sub := range s.OneOf {
		collapseNullableTypes(sub)
	}
	for _, sub := range s.AllOf {
		collapseNullableTypes(sub)
	}
}

func buildInputSchema[T any](patch func(*jsonschema.Schema)) (*jsonschema.Schema, error) {
	s, err := jsonschema.For[T](nil)
	if err != nil {
		return nil, fmt.Errorf("infer jsonschema: %w", err)
	}
	collapseNullableTypes(s)
	if patch != nil {
		patch(s)
	}
	return s, nil
}

func BuildFindBestPlacesSchema() (*jsonschema.Schema, error) {
	return buildInputSchema[FindBestPlacesInput](func(s *jsonschema.Schema) {
		minItems := 1
		maxItems := 25
		if itemsProp := s.Properties["items"]; itemsProp != nil {
			itemsProp.MinItems = &minItems
			itemsProp.MaxItems = &maxItems
			if itemsProp.Items != nil {
				if qProp := itemsProp.Items.Properties["quantity"]; qProp != nil {
					applyBoolDefault(qProp, false)
					qProp.Default = json.RawMessage(`1`)
					zero := 0.0
					maxQ := 100.0
					qProp.ExclusiveMinimum = &zero
					qProp.Maximum = &maxQ
				}
			}
		}
		applyEnumAndDefault(s.Properties["region"], ValidRegions, "all")
		applyEnumAndDefault(s.Properties["tier"], ValidTiers, "all")
		applyBoolDefault(s.Properties["excludeOutliers"], true)
		applyBoolDefault(s.Properties["onlyInStock"], true)
	})
}

func BuildSearchProductsSchema() (*jsonschema.Schema, error) {
	return buildInputSchema[SearchProductsInput](func(s *jsonschema.Schema) {
		applyEnumAndDefault(s.Properties["category"], ValidCategories, "all")
		applyEnumAndDefault(s.Properties["region"], ValidRegions, "all")
		applyEnumAndDefault(s.Properties["tier"], ValidTiers, "all")
		applyBoolDefault(s.Properties["onlyInStock"], false)
	})
}

func BuildCompareProductPricesSchema() (*jsonschema.Schema, error) {
	return buildInputSchema[CompareProductPricesInput](func(s *jsonschema.Schema) {
		minLen := 1
		if slugProp := s.Properties["slug"]; slugProp != nil {
			slugProp.MinLength = &minLen
		}
		applyEnumAndDefault(s.Properties["region"], ValidRegions, "all")
		applyEnumAndDefault(s.Properties["tier"], ValidTiers, "all")
		applyBoolDefault(s.Properties["onlyInStock"], false)
	})
}

func BuildGetMarketOverviewSchema() (*jsonschema.Schema, error) {
	return buildInputSchema[GetMarketOverviewInput](func(s *jsonschema.Schema) {
		applyEnumAndDefault(s.Properties["region"], ValidRegions, "all")
	})
}

func defaultString(val, fallback string) string {
	if val == "" {
		return fallback
	}
	return val
}

func defaultBool(val *bool, fallback bool) bool {
	if val == nil {
		return fallback
	}
	return *val
}

func defaultFloat(val *float64, fallback float64) float64 {
	if val == nil {
		return fallback
	}
	return *val
}

func isAllowedEnum(val string, allowed []string) bool {
	return slices.Contains(allowed, val)
}
