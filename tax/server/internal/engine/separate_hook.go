package engine

import (
	"context"
	"sync"
)

// SeparateTaxFunc supplies the least-cost legal pair of separate returns
// from the filing-strategy comparison, including dependent assignments and
// the rule that both spouses must itemize when one does.
type SeparateTaxFunc func(context.Context, *Run) (taxpayer, spouse int64, err error)

var separateTax struct {
	sync.RWMutex
	fn SeparateTaxFunc
}

func RegisterSeparateTax(fn SeparateTaxFunc) {
	separateTax.Lock()
	defer separateTax.Unlock()
	separateTax.fn = fn
}

func separateTaxHook() SeparateTaxFunc {
	separateTax.RLock()
	defer separateTax.RUnlock()
	return separateTax.fn
}
