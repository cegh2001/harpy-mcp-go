package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/cegh2001/harpy-mcp-go/internal/harpy"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func boolPtr(v bool) *bool {
	return &v
}

func prettyJSON(raw []byte) string {
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return string(raw)
	}
	return buf.String()
}

func jsonResourceResult(uri string, raw []byte) *mcp.ReadResourceResult {
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{
			{
				URI:      uri,
				MIMEType: "application/json",
				Text:     prettyJSON(raw),
			},
		},
	}
}

func jsonToolSuccess(raw []byte) (*mcp.CallToolResult, any, error) {
	var structured any
	if err := json.Unmarshal(raw, &structured); err != nil {
		structured = map[string]any{"raw": string(raw)}
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: prettyJSON(raw)},
		},
		StructuredContent: structured,
	}, nil, nil
}

func jsonToolError(raw []byte) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{
			&mcp.TextContent{Text: prettyJSON(raw)},
		},
	}, nil, nil
}

func jsonToolErrorObj(payload any) (*mcp.CallToolResult, any, error) {
	raw, _ := json.MarshalIndent(payload, "", "  ")
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{
			&mcp.TextContent{Text: string(raw)},
		},
	}, nil, nil
}

func NewServer(client *harpy.Client) (*mcp.Server, error) {
	findSchema, err := BuildFindBestPlacesSchema()
	if err != nil {
		return nil, err
	}
	searchSchema, err := BuildSearchProductsSchema()
	if err != nil {
		return nil, err
	}
	compareSchema, err := BuildCompareProductPricesSchema()
	if err != nil {
		return nil, err
	}
	overviewSchema, err := BuildGetMarketOverviewSchema()
	if err != nil {
		return nil, err
	}

	server := mcp.NewServer(
		&mcp.Implementation{
			Name:        "harpy-mcp-go",
			Title:       "Harpy Radar MCP Server (Go)",
			Version:     "0.1.0",
			Description: "Read-only MCP server exposing Venezuelan basic-basket prices, BCV/parallel FX rates, anomaly digests, and shopping optimization from Harpy Radar.",
		},
		&mcp.ServerOptions{
			CompletionHandler: buildCompletionHandler(client),
		},
	)

	registerStaticResources(server, client)
	registerResourceTemplates(server, client)
	registerTools(server, client, findSchema, searchSchema, compareSchema, overviewSchema)
	registerPrompts(server)

	return server, nil
}

func buildCompletionHandler(client *harpy.Client) func(context.Context, *mcp.CompleteRequest) (*mcp.CompleteResult, error) {
	return func(ctx context.Context, req *mcp.CompleteRequest) (*mcp.CompleteResult, error) {
		if req == nil || req.Params == nil || req.Params.Ref == nil {
			return &mcp.CompleteResult{Completion: mcp.CompletionResultDetails{Values: []string{}}}, nil
		}
		prefix := strings.ToLower(strings.TrimSpace(req.Params.Argument.Value))
		argName := req.Params.Argument.Name

		if argName == "region" {
			matches := make([]string, 0, len(ValidRegions))
			for _, region := range ValidRegions {
				if strings.HasPrefix(strings.ToLower(region), prefix) {
					matches = append(matches, region)
				}
			}
			return &mcp.CompleteResult{
				Completion: mcp.CompletionResultDetails{
					Values: matches,
					Total:  len(matches),
				},
			}, nil
		}

		if argName == "slug" && req.Params.Ref.Type == "ref/resource" {
			res, err := client.Get(ctx, "/api/catalog")
			if err != nil || !res.OK {
				return &mcp.CompleteResult{Completion: mcp.CompletionResultDetails{Values: []string{}}}, nil
			}
			var catalog struct {
				Items []struct {
					Slug string `json:"slug"`
				} `json:"items"`
			}
			if err := json.Unmarshal(res.RawBody, &catalog); err != nil {
				return &mcp.CompleteResult{Completion: mcp.CompletionResultDetails{Values: []string{}}}, nil
			}
			matches := make([]string, 0, 50)
			for _, item := range catalog.Items {
				if strings.HasPrefix(strings.ToLower(item.Slug), prefix) {
					matches = append(matches, item.Slug)
					if len(matches) >= 50 {
						break
					}
				}
			}
			return &mcp.CompleteResult{
				Completion: mcp.CompletionResultDetails{
					Values: matches,
					Total:  len(matches),
				},
			}, nil
		}

		return &mcp.CompleteResult{Completion: mcp.CompletionResultDetails{Values: []string{}}}, nil
	}
}

func registerStaticResources(server *mcp.Server, client *harpy.Client) {
	staticRoutes := []struct {
		name        string
		uri         string
		title       string
		description string
		apiPath     string
	}{
		{
			name:        "catalog-items",
			uri:         "harpy://catalog/items",
			title:       "Canonical Basket Catalog (41 Items)",
			description: "All 41 canonical Venezuelan basic-basket products with slugs, categories, base units, monthly weights, and search terms.",
			apiPath:     "/api/catalog",
		},
		{
			name:        "rates-latest",
			uri:         "harpy://rates/latest",
			title:       "Latest BCV & Parallel Exchange Rates",
			description: "Latest official BCV USD/EUR exchange rate, parallel market rate, gap percentage, and 30-day history.",
			apiPath:     "/api/rates",
		},
		{
			name:        "anomalies-latest",
			uri:         "harpy://anomalies/latest",
			title:       "Daily Price Anomaly Digest & Flagged Items",
			description: "Latest daily AI anomaly digest explaining wide cross-retailer price spreads alongside flagged products and outlier counts.",
			apiPath:     "/api/anomalies",
		},
		{
			name:        "system-health",
			uri:         "harpy://system/health",
			title:       "System & Worker Connector Health",
			description: "Database connectivity and latest worker job heartbeats across FX sync, retailer scrapers, and anomaly arbitration.",
			apiPath:     "/api/health",
		},
	}

	for _, r := range staticRoutes {
		route := r
		server.AddResource(
			&mcp.Resource{
				Name:        route.name,
				URI:         route.uri,
				Title:       route.title,
				Description: route.description,
				MIMEType:    "application/json",
			},
			func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
				res, err := client.Get(ctx, route.apiPath)
				if err != nil {
					return nil, err
				}
				return jsonResourceResult(req.Params.URI, res.RawBody), nil
			},
		)
	}
}

func registerResourceTemplates(server *mcp.Server, client *harpy.Client) {
	server.AddResourceTemplate(
		&mcp.ResourceTemplate{
			Name:        "basket-by-region",
			URITemplate: "harpy://basket/{region}",
			Title:       "Monthly Basket Index by Region",
			Description: "Full 41-item basket index snapshot (raw, robust without outliers, median, average, OVF benchmark delta) filtered by region ('all', 'la-guaira', 'caracas').",
			MIMEType:    "application/json",
		},
		func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			rawRegion := strings.TrimPrefix(req.Params.URI, "harpy://basket/")
			if !isAllowedEnum(rawRegion, ValidRegions) {
				payload, _ := json.Marshal(map[string]any{
					"error":    "INVALID_REGION",
					"received": rawRegion,
					"allowed":  ValidRegions,
				})
				return jsonResourceResult(req.Params.URI, payload), nil
			}
			res, err := client.Get(ctx, "/api/basket?region="+url.QueryEscape(rawRegion))
			if err != nil {
				return nil, err
			}
			return jsonResourceResult(req.Params.URI, res.RawBody), nil
		},
	)

	server.AddResourceTemplate(
		&mcp.ResourceTemplate{
			Name:        "product-detail",
			URITemplate: "harpy://products/{slug}",
			Title:       "Canonical Product Price Comparison",
			Description: "Detailed cross-retailer price comparison, product tiers, outlier flags, alternative SKUs, and 30-day history for a canonical slug.",
			MIMEType:    "application/json",
		},
		func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			slug := strings.TrimPrefix(req.Params.URI, "harpy://products/")
			if slug == "" || strings.Contains(slug, "/") {
				return nil, mcp.ResourceNotFoundError(req.Params.URI)
			}
			res, err := client.Get(ctx, "/api/products/"+url.PathEscape(slug))
			if err != nil {
				return nil, err
			}
			return jsonResourceResult(req.Params.URI, res.RawBody), nil
		},
	)
}

func registerTools(
	server *mcp.Server,
	client *harpy.Client,
	findSchema, searchSchema, compareSchema, overviewSchema any,
) {
	readOnlyAnnotations := &mcp.ToolAnnotations{
		ReadOnlyHint:  true,
		OpenWorldHint: boolPtr(false),
	}

	mcp.AddTool(server, &mcp.Tool{
		Name:        "find_best_places_to_buy",
		Description: "Finds the cheapest store(s) to buy one or more products, comparing the best single store vs. optimal split across chains. Accepts free-text product names (e.g. 'harina PAN', 'aceite') OR canonical slugs directly — call this IMMEDIATELY without calling search_products first. Map local cities to region (Maiquetía/Vargas -> 'la-guaira', Distrito Capital -> 'caracas'). Use for any 'where is it cheapest to buy X?' or shopping list question. Do NOT use for category browsing or price history.",
		InputSchema: findSchema,
		Annotations: readOnlyAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in FindBestPlacesInput) (*mcp.CallToolResult, any, error) {
		itemsPayload := make([]map[string]any, 0, len(in.Items))
		for _, item := range in.Items {
			itemsPayload = append(itemsPayload, map[string]any{
				"queryOrSlug": item.QueryOrSlug,
				"quantity":    defaultFloat(item.Quantity, 1),
			})
		}
		payload := map[string]any{
			"items":           itemsPayload,
			"region":          defaultString(in.Region, "all"),
			"tier":            defaultString(in.Tier, "all"),
			"excludeOutliers": defaultBool(in.ExcludeOutliers, true),
			"onlyInStock":     defaultBool(in.OnlyInStock, true),
		}
		res, err := client.PostJSON(ctx, "/api/shopping/best-places", payload)
		if err != nil {
			return jsonToolErrorObj(map[string]any{"error": err.Error()})
		}
		if !res.OK {
			return jsonToolError(res.RawBody)
		}
		var parsed struct {
			Region         string `json:"region"`
			ResolvedItems  []any  `json:"resolvedItems"`
			UnmatchedItems []any  `json:"unmatchedItems"`
		}
		if err := json.Unmarshal(res.RawBody, &parsed); err == nil &&
			len(parsed.ResolvedItems) == 0 && len(parsed.UnmatchedItems) > 0 {
			return jsonToolErrorObj(map[string]any{
				"error":              "NO_MATCHING_PRODUCTS",
				"region":             defaultString(parsed.Region, defaultString(in.Region, "all")),
				"unmatchedItems":     parsed.UnmatchedItems,
				"availableSlugsHint": "Read resource harpy://catalog/items for all 41 valid slugs.",
				"nextAction":         "Retry find_best_places_to_buy using a valid canonical slug or Spanish product name from suggestions.",
			})
		}
		return jsonToolSuccess(res.RawBody)
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "search_products",
		Description: "Browses and filters the 41-item canonical catalog by keyword, category, region, tier, or stock (compact payload). Use ONLY for exploratory discovery (e.g. 'what proteins are tracked?', 'list basic-tier grains'). Do NOT use to look up slugs before find_best_places_to_buy, and do NOT use for 'where should I buy X?' questions.",
		InputSchema: searchSchema,
		Annotations: readOnlyAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SearchProductsInput) (*mcp.CallToolResult, any, error) {
		qs := url.Values{}
		qs.Set("compact", "true")
		qs.Set("region", defaultString(in.Region, "all"))
		qs.Set("category", defaultString(in.Category, "all"))
		qs.Set("tier", defaultString(in.Tier, "all"))
		qs.Set("onlyInStock", fmt.Sprintf("%t", defaultBool(in.OnlyInStock, false)))
		if strings.TrimSpace(in.Query) != "" {
			qs.Set("q", strings.TrimSpace(in.Query))
		}
		res, err := client.Get(ctx, "/api/products?"+qs.Encode())
		if err != nil {
			return jsonToolErrorObj(map[string]any{"error": err.Error()})
		}
		if !res.OK {
			return jsonToolError(res.RawBody)
		}
		return jsonToolSuccess(res.RawBody)
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "compare_product_prices",
		Description: "Compares all supermarket offers, package sizes, product tiers, outlier flags, and 30-day history for one exact canonical product slug. Use ONLY when the user wants a detailed comparison of brands, presentations, or price history for a single specific item. Do NOT use to find where a shopping list is cheapest (use find_best_places_to_buy) and do NOT use for category browsing (use search_products). If the slug does not exist, returns isError: true with structured suggestions to retry automatically.",
		InputSchema: compareSchema,
		Annotations: readOnlyAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in CompareProductPricesInput) (*mcp.CallToolResult, any, error) {
		qs := url.Values{}
		qs.Set("region", defaultString(in.Region, "all"))
		qs.Set("tier", defaultString(in.Tier, "all"))
		qs.Set("onlyInStock", fmt.Sprintf("%t", defaultBool(in.OnlyInStock, false)))
		res, err := client.Get(ctx, "/api/products/"+url.PathEscape(in.Slug)+"?"+qs.Encode())
		if err != nil {
			return jsonToolErrorObj(map[string]any{"error": err.Error()})
		}
		if !res.OK {
			return jsonToolError(res.RawBody)
		}
		return jsonToolSuccess(res.RawBody)
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_market_overview",
		Description: "Returns a compact snapshot of BCV/parallel FX rates, exchange gap, robust monthly basket cost, top anomalous products, and today's AI anomaly digest. Use for macro market questions ('how is the basket today?', 'what is the BCV rate?', 'why is price dispersion high?'). Do NOT use to find where to buy individual items.",
		InputSchema: overviewSchema,
		Annotations: readOnlyAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in GetMarketOverviewInput) (*mcp.CallToolResult, any, error) {
		region := defaultString(in.Region, "all")
		res, err := client.Get(ctx, "/api/overview?region="+url.QueryEscape(region))
		if err != nil {
			return jsonToolErrorObj(map[string]any{"error": err.Error()})
		}
		if !res.OK {
			return jsonToolError(res.RawBody)
		}
		return jsonToolSuccess(res.RawBody)
	})
}

func registerPrompts(server *mcp.Server) {
	server.AddPrompt(
		&mcp.Prompt{
			Name:        "shopping-advisor",
			Description: "Guided shopping advisor prompt using Harpy Radar prices in a chosen Venezuelan region.",
			Arguments: []*mcp.PromptArgument{
				{Name: "items", Description: "Comma-separated shopping items", Required: true},
				{Name: "region", Description: "Target region ('all', 'la-guaira', or 'caracas')", Required: true},
			},
		},
		func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
			items := req.Params.Arguments["items"]
			region := req.Params.Arguments["region"]
			return &mcp.GetPromptResult{
				Messages: []*mcp.PromptMessage{
					{
						Role: mcp.Role("user"),
						Content: &mcp.TextContent{
							Text: fmt.Sprintf(
								`Encuentra las mejores cadenas para comprar (%s) en la región "%s" usando find_best_places_to_buy y explica el ahorro entre compra dividida vs. una sola tienda.`,
								items, region,
							),
						},
					},
				},
			}, nil
		},
	)
}
