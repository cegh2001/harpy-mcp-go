package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cegh2001/harpy-mcp-go/internal/harpy"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func setupTestSession(t *testing.T) (*mcp.ClientSession, func()) {
	t.Helper()

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/catalog":
			_, _ = w.Write([]byte(`{"total":2,"items":[{"slug":"harina-maiz-precocida","name":"Harina de Maíz Precocida"},{"slug":"arroz-blanco","name":"Arroz Blanco"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/basket":
			_, _ = w.Write([]byte(`{"region":"` + r.URL.Query().Get("region") + `","basket":{"coveredProductsCount":41}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/products/harina-pan":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"PRODUCT_SLUG_NOT_FOUND","receivedSlug":"harina-pan","suggestions":[{"slug":"harina-maiz-precocida","name":"Harina de Maíz Precocida","score":90}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/products/arroz-blanco":
			_, _ = w.Write([]byte(`{"product":{"slug":"arroz-blanco"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/shopping/best-places":
			var body struct {
				Items  []struct{ QueryOrSlug string `json:"queryOrSlug"` } `json:"items"`
				Region string                                             `json:"region"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if len(body.Items) == 1 && body.Items[0].QueryOrSlug == "playstation-5" {
				_, _ = w.Write([]byte(`{"region":"` + body.Region + `","resolvedItems":[],"unmatchedItems":[{"queryOrSlug":"playstation-5","suggestions":[]}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"region":"` + body.Region + `","resolvedItems":[{"canonicalSlug":"harina-maiz-precocida"}],"unmatchedItems":[],"splitPlan":{"totalUsdBcv":5.06}}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))

	srv, err := NewServer(harpy.NewClient(api.URL))
	if err != nil {
		api.Close()
		t.Fatalf("NewServer failed: %v", err)
	}

	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		api.Close()
		t.Fatalf("server connect failed: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		api.Close()
		t.Fatalf("client connect failed: %v", err)
	}

	return cs, func() {
		_ = cs.Close()
		api.Close()
	}
}

func TestParityCapabilitiesAndFlows(t *testing.T) {
	cs, cleanup := setupTestSession(t)
	defer cleanup()
	ctx := context.Background()

	toolsRes, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if len(toolsRes.Tools) != 4 {
		t.Fatalf("expected 4 tools, got %d", len(toolsRes.Tools))
	}

	var compareTool *mcp.Tool
	for _, tool := range toolsRes.Tools {
		if tool.Name == "compare_product_prices" {
			compareTool = tool
		}
		rawSchema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("marshal schema for %s: %v", tool.Name, err)
		}
		if strings.Contains(string(rawSchema), `"null"`) {
			t.Fatalf("expected portable single-type schema without null arrays for %s, got: %s", tool.Name, string(rawSchema))
		}
	}
	if compareTool == nil || !strings.Contains(compareTool.Description, "Do NOT use") {
		t.Fatalf("expected compare_product_prices negative routing rule, got: %#v", compareTool)
	}

	resList, err := cs.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("ListResources failed: %v", err)
	}
	if len(resList.Resources) != 4 {
		t.Fatalf("expected 4 static resources, got %d", len(resList.Resources))
	}

	tplList, err := cs.ListResourceTemplates(ctx, nil)
	if err != nil {
		t.Fatalf("ListResourceTemplates failed: %v", err)
	}
	if len(tplList.ResourceTemplates) != 2 {
		t.Fatalf("expected 2 resource templates, got %d", len(tplList.ResourceTemplates))
	}

	readBasket, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "harpy://basket/la-guaira"})
	if err != nil || !strings.Contains(readBasket.Contents[0].Text, `"la-guaira"`) {
		t.Fatalf("ReadResource basket failed: err=%v, res=%#v", err, readBasket)
	}

	compRes, err := cs.Complete(ctx, &mcp.CompleteParams{
		Ref:      &mcp.CompleteReference{Type: "ref/resource", URI: "harpy://basket/{region}"},
		Argument: mcp.CompleteParamsArgument{Name: "region", Value: "la"},
	})
	if err != nil || len(compRes.Completion.Values) != 1 || compRes.Completion.Values[0] != "la-guaira" {
		t.Fatalf("expected completion ['la-guaira'], got %#v (err=%v)", compRes, err)
	}

	call404, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "compare_product_prices",
		Arguments: map[string]any{"slug": "harina-pan"},
	})
	if err != nil || !call404.IsError {
		t.Fatalf("expected IsError=true for missing slug, got err=%v res=%#v", err, call404)
	}

	callUnknownList, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "find_best_places_to_buy",
		Arguments: map[string]any{
			"items": []map[string]any{{"queryOrSlug": "playstation-5"}},
		},
	})
	if err != nil || !callUnknownList.IsError {
		t.Fatalf("expected IsError=true for NO_MATCHING_PRODUCTS, got err=%v res=%#v", err, callUnknownList)
	}

	callBest, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "find_best_places_to_buy",
		Arguments: map[string]any{
			"items":  []map[string]any{{"queryOrSlug": "harina PAN", "quantity": 2}},
			"region": "la-guaira",
		},
	})
	if err != nil || callBest.IsError {
		t.Fatalf("expected success for harina PAN, got err=%v res=%#v", err, callBest)
	}

	// Verify JSON Schema enum enforcement rejects invalid region
	badRegion, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_market_overview",
		Arguments: map[string]any{"region": "vargas"},
	})
	if err == nil && !badRegion.IsError {
		t.Fatalf("expected schema rejection for invalid region 'vargas'")
	}
}
