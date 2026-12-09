// Package assistant exposes household planning through the same signed local MCP transport as Books.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"sync"

	"github.com/CapitalFee/SerieX/mcp/seriexmcp"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"seriextax/internal/apperr"
	"seriextax/internal/appinfo"
	"seriextax/internal/engine"
	"seriextax/internal/httpx"
	"seriextax/internal/model"
	"seriextax/internal/planning"
	"seriextax/internal/recommendations"
	"seriextax/internal/store"
	"seriextax/internal/strategies"
	"seriextax/internal/strategytools"
	"seriextax/internal/techniques"
)

type sharing struct {
	mu    sync.RWMutex
	modes map[string]string // session-only and outside household backups
	mgr   *store.Manager
	eng   *engine.Engine
}

type yearInput struct {
	Household string `json:"household" jsonschema:"ID returned by tax_list_households"`
	Year      int    `json:"year" jsonschema:"An existing tax year of the shared household"`
}
type move struct {
	Type   string         `json:"type" jsonschema:"Strategy type returned by tax_list_strategies"`
	Params map[string]any `json:"params" jsonschema:"Start with catalog defaults. The comparison returns controls with parameter IDs and units"`
}
type proposal struct {
	yearInput
	Strategies []move `json:"strategies" jsonschema:"Ordered scenarios to evaluate with the household calculator"`
}
type savedProposal struct {
	proposal
	Name string `json:"name" jsonschema:"Name shown in the household plan list"`
}
type listed struct {
	ID     string           `json:"id"`
	Name   string           `json:"name"`
	Years  []store.YearKind `json:"years"`
	Access string           `json:"access"`
}

func Register(rt *httpx.Router, mgr *store.Manager, eng *engine.Engine, local bool) {
	s := &sharing{mgr: mgr, eng: eng, modes: make(map[string]string)}
	var key *seriexmcp.KeyFile
	if local {
		var err error
		key, err = seriexmcp.OpenKeyFile(filepath.Join(mgr.Dir(), seriexmcp.KeyFileName))
		if err != nil {
			log.Printf("Tax assistant connection unavailable: %v", err)
		}
	}
	helper := ""
	if exe, err := os.Executable(); err == nil {
		helper = filepath.Join(filepath.Dir(exe), "seriex-mcp")
		if runtime.GOOS == "windows" {
			helper += ".exe"
		}
	}
	root, _ := filepath.Abs(filepath.Dir(mgr.Dir()))
	rt.H("GET", "/assistant-access", func(c *httpx.Ctx) error {
		if key == nil || !seriexmcp.FromThisComputer(c.R) {
			return c.JSON(map[string]any{"available": false, "mode": "off"})
		}
		s.mu.RLock()
		defer s.mu.RUnlock()
		mode := s.modes[c.HouseholdID]
		if mode == "" {
			mode = "off"
		}
		return c.JSON(map[string]any{"mode": mode, "available": key != nil, "command": helper, "args": []string{"--tax", "--data", root}})
	})
	rt.H("PUT", "/assistant-access", func(c *httpx.Ctx) error {
		if key == nil || !seriexmcp.FromThisComputer(c.R) {
			return apperr.BadRequest("Open Tax on this computer to share a household.")
		}
		var req struct {
			Mode string `json:"mode"`
		}
		if err := c.Decode(&req); err != nil {
			return err
		}
		if !slices.Contains([]string{"off", "read", "plans", "worksheets"}, req.Mode) {
			return apperr.BadRequest("Choose a sharing level listed in Tax.")
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if req.Mode == "off" {
			delete(s.modes, c.HouseholdID)
		} else {
			s.modes[c.HouseholdID] = req.Mode
		}
		return c.JSON(map[string]string{"mode": req.Mode})
	})
	if key == nil {
		return
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "seriex-tax", Title: "SerieX Tax", Version: appinfo.Version}, &mcp.ServerOptions{Instructions: "Work only with households shared in SerieX Tax. Get the strategy catalog before modeling a change. Distinguish estimates from filed amounts. Save a plan or worksheet only when requested. Amounts in the return summary are whole US dollars. No tool edits a filing or accesses print-time identity details."})
	tool(server, "tax_technique_guide", "Search the federal planning guide for rules, worked examples, records, related strategy types and primary sources. Uses no household data.", true, func(ctx context.Context, i struct {
		Query string `json:"query,omitempty"`
	}) (any, error) {
		return techniques.Search(i.Query), nil
	})
	tool(server, "tax_strategy_tools", "List strategy worksheet generators, inputs, required fields, row schemas and primary sources.", true, func(ctx context.Context, _ struct{}) (any, error) { return strategytools.Catalog, nil })
	tool(server, "tax_generate_worksheet", "Generate a workpaper from supplied facts for a shared household year. Use tax_strategy_tools for the schema. This previews the result without saving a document or changing the return.", true, func(ctx context.Context, i struct {
		yearInput
		Tool  string              `json:"tool"`
		Input strategytools.Input `json:"input"`
	}) (any, error) {
		return s.withYear(ctx, i.yearInput, "read", func(_ *store.Household) (any, error) { return strategytools.Generate(i.Tool, i.Year, i.Input) })
	})
	tool(server, "tax_save_worksheet", "Generate a new named worksheet and save it under Plan > Strategy tools. Requires permission to save worksheets. Supply a new stable identifier and reuse it when retrying. Existing worksheets cannot be overwritten.", false, func(ctx context.Context, i struct {
		yearInput
		ID     string              `json:"id" jsonschema:"Unique identifier for this new worksheet, such as a UUID. Keep it unchanged when retrying."`
		Name   string              `json:"name" jsonschema:"Worksheet name displayed in Tax"`
		Origin string              `json:"origin,omitempty" jsonschema:"Title of the related strategy or guide topic"`
		Tool   string              `json:"tool" jsonschema:"ID from tax_strategy_tools"`
		Input  strategytools.Input `json:"input"`
	}) (any, error) {
		return s.withYear(ctx, i.yearInput, "worksheets", func(h *store.Household) (any, error) {
			w, err := h.SaveWorksheet(ctx, i.Year, store.Worksheet{ID: i.ID, Name: i.Name, Tool: i.Tool, Origin: i.Origin, Input: i.Input, Generate: true})
			if err != nil {
				return nil, err
			}
			return map[string]any{"id": w.ID, "name": w.Name, "year": i.Year, "title": w.Report.Title}, nil
		})
	})
	tool(server, "tax_list_households", "List households shared during this Tax session, their years and access level.", true, func(ctx context.Context, _ struct{}) (any, error) {
		s.mu.RLock()
		defer s.mu.RUnlock()
		out := []listed{}
		if len(s.modes) == 0 {
			return out, nil
		}
		all, err := mgr.List(ctx)
		if err != nil {
			return nil, err
		}
		for _, h := range all {
			if mode := s.modes[h.ID]; mode != "" {
				out = append(out, listed{h.ID, h.Name, h.Years, mode})
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
		return out, nil
	})
	tool(server, "tax_return_summary", "Read the calculated federal totals and filing status for one shared household year.", true, func(ctx context.Context, i yearInput) (any, error) {
		return s.withYear(ctx, i, "read", func(h *store.Household) (any, error) {
			r, err := eng.Year(ctx, h, i.Year, nil)
			if err != nil {
				return nil, err
			}
			return r.Box(), nil
		})
	})
	tool(server, "tax_recommendations", "Read this shared year's personalized recommendations with the recorded facts, optional follow-up questions, related worksheets and source guidance. These are planning leads, subject to the stated conditions.", true, func(ctx context.Context, i yearInput) (any, error) {
		return s.withYear(ctx, i, "read", func(h *store.Household) (any, error) {
			return recommendations.ForYear(ctx, eng, h, i.Year)
		})
	})
	tool(server, "tax_list_strategies", "List available and ineligible strategies, reasons and default parameters for a shared household year.", true, func(ctx context.Context, i yearInput) (any, error) {
		return s.withYear(ctx, i, "read", func(h *store.Household) (any, error) { return strategies.Catalog(ctx, eng, h, i.Year) })
	})
	tool(server, "tax_list_plans", "List saved plan IDs and names for a shared tax year.", true, func(ctx context.Context, i yearInput) (any, error) {
		return s.withYear(ctx, i, "read", func(h *store.Household) (any, error) {
			plans, err := h.Scenarios(ctx, i.Year)
			if err != nil {
				return nil, err
			}
			out := make([]map[string]any, 0, len(plans))
			for _, p := range plans {
				out = append(out, map[string]any{"id": p.ID, "name": p.Name})
			}
			return out, nil
		})
	})
	tool(server, "tax_review_saved_plan", "Calculate a saved plan and show its strategy cards, assumptions and change from the base return.", true, func(ctx context.Context, i struct {
		yearInput
		PlanID int64 `json:"planId" jsonschema:"Positive ID from tax_list_plans"`
	}) (any, error) {
		return s.withYear(ctx, i.yearInput, "read", func(h *store.Household) (any, error) {
			if i.PlanID < 1 {
				return nil, errors.New("Choose a saved plan ID.")
			}
			return strategies.Evaluate(ctx, eng, h, i.Year, engine.PlanRequest{Scenario: i.PlanID})
		})
	})
	tool(server, "tax_find_plans", "Search for plans using the same household constraints and federal calculator as Find best plan. Cash, paycheck and gift limits are whole dollars. Omitted limits use the household defaults.", true, func(ctx context.Context, i struct {
		yearInput
		Goal    string   `json:"goal,omitempty" jsonschema:"tax or twoYears or keepPaychecks"`
		Cash    *int64   `json:"cash,omitempty" jsonschema:"Cash available by the deadlines"`
		Keep    *int64   `json:"keepPerPaycheck,omitempty" jsonschema:"Minimum take-home pay per paycheck"`
		Gifts   *int64   `json:"plannedGifts,omitempty" jsonschema:"Annual charitable gifts already planned"`
		Loss    *bool    `json:"sellAtLoss,omitempty" jsonschema:"Whether the household is willing to sell losing investments"`
		Gain    *bool    `json:"sellAtGain,omitempty" jsonschema:"Whether the household is willing to realize investment gains"`
		Exclude []string `json:"leaveAlone,omitempty" jsonschema:"Groups the search should leave alone"`
	}) (any, error) {
		return s.withYear(ctx, i.yearInput, "read", func(h *store.Household) (any, error) {
			raw, err := json.Marshal(i)
			if err != nil {
				return nil, err
			}
			req, err := planning.ReadRequest(raw)
			if err != nil {
				return nil, err
			}
			return planning.Optimize(ctx, eng, h, i.Year, req, planning.RunOptions{})
		})
	})
	tool(server, "tax_compare_plan", "Compare proposed strategies to the base return without saving anything. The result includes controls, limits and projected savings.", true, func(ctx context.Context, i proposal) (any, error) {
		return s.withYear(ctx, i.yearInput, "read", func(h *store.Household) (any, error) {
			plan, err := i.body()
			if err != nil {
				return nil, err
			}
			return strategies.Evaluate(ctx, eng, h, i.Year, engine.PlanRequest{Plan: plan})
		})
	})
	tool(server, "tax_save_plan", "Create a new named planning scenario. Requires permission to save plans. The filing figures stay separate.", false, func(ctx context.Context, i savedProposal) (any, error) {
		return s.withYear(ctx, i.yearInput, "plans", func(h *store.Household) (any, error) {
			plan, err := i.body()
			if err != nil {
				return nil, err
			}
			if _, err = strategies.Evaluate(ctx, eng, h, i.Year, engine.PlanRequest{Plan: plan}); err != nil {
				return nil, err
			}
			data, err := json.Marshal(plan)
			if err != nil {
				return nil, err
			}
			saved, err := h.AddScenario(ctx, i.Year, i.Name, data)
			if err != nil {
				return nil, err
			}
			return map[string]any{"id": saved.ID, "name": saved.Name}, nil
		})
	})
	rt.Mux.Handle("/mcp", seriexmcp.Handler(seriexmcp.HTTPOptions{Server: server, Key: key}))
}

func (s *sharing) withYear(ctx context.Context, i yearInput, required string, fn func(*store.Household) (any, error)) (any, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	mode := s.modes[i.Household]
	if mode != required && mode != "worksheets" && !(mode == "plans" && required == "read") {
		return nil, errors.New("Open this household in Tax and choose the required AI assistant sharing level.")
	}
	h, err := s.mgr.Open(i.Household)
	if err != nil {
		return nil, err
	}
	if _, err = h.Year(ctx, i.Year); err != nil {
		return nil, err
	}
	return fn(h)
}
func (i proposal) body() (*model.Scenario, error) {
	if len(i.Strategies) > 30 {
		return nil, errors.New("Use at most 30 strategies in one request.")
	}
	p := &model.Scenario{Strategies: []model.Strategy{}}
	for n, m := range i.Strategies {
		params, err := json.Marshal(m.Params)
		if err != nil {
			return nil, err
		}
		p.Strategies = append(p.Strategies, model.Strategy{ID: fmt.Sprintf("move%d", n+1), Type: m.Type, Enabled: true, Params: params})
	}
	return p, nil
}
func tool[T any](srv *mcp.Server, name, description string, read bool, fn func(context.Context, T) (any, error)) {
	no := false
	mcp.AddTool(srv, &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: read, DestructiveHint: &no, OpenWorldHint: &no}}, func(ctx context.Context, _ *mcp.CallToolRequest, i T) (*mcp.CallToolResult, any, error) {
		v, err := fn(ctx, i)
		if err != nil {
			return nil, nil, err
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
	})
}
