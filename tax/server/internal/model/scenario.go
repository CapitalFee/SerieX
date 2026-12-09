package model

import "encoding/json"

// Scenario is a plan: an ordered stack of strategies on top of the year's
// return. Plans never change the return itself. The strategy catalog comes
// in a later phase, so each strategy keeps its settings as a raw JSON object
// next to its type id.
type Scenario struct {
	Strategies []Strategy `json:"strategies"`
	Notes      string     `json:"notes"`
}

// Strategy is one way to change the tax, in stack order. ID is chosen by the
// client and unique within the scenario; Type names the strategy.
type Strategy struct {
	ID      string          `json:"id"`
	Type    string          `json:"type"`
	Enabled bool            `json:"enabled"`
	Params  json.RawMessage `json:"params"` // a JSON object, or null
}
