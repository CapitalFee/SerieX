package assistant

import (
	"context"
	"path/filepath"
	"testing"

	"seriextax/internal/store"
)

func TestSharingChecksEachHouseholdYearAndOperation(t *testing.T) {
	mgr, err := store.NewManager(filepath.Join(t.TempDir(), "tax"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mgr.CloseAll() })
	ctx := context.Background()
	id, err := mgr.Create(ctx, "Test household", 2026, store.KindReturn)
	if err != nil {
		t.Fatal(err)
	}
	s := sharing{mgr: mgr, modes: map[string]string{}}
	for _, tc := range []struct {
		mode, household string
		year            int
		write, allowed  bool
	}{
		{"", id, 2026, false, false},
		{"read", id, 2026, false, true},
		{"read", id, 2026, true, false},
		{"plans", id, 2026, true, true},
		{"plans", "other", 2026, false, false},
		{"plans", id, 2020, true, false},
		{"", id, 2026, true, false},
	} {
		s.modes[id] = tc.mode
		called := false
		_, err := s.withYear(ctx, yearInput{Household: tc.household, Year: tc.year}, tc.write, func(*store.Household) (any, error) { called = true; return nil, nil })
		if called != tc.allowed || (err == nil) != tc.allowed {
			t.Errorf("%+v: called=%t err=%v", tc, called, err)
		}
	}
}
