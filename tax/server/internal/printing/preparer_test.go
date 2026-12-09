package printing

import (
	"testing"

	"seriextax/internal/engine"
)

func TestPreparerFinalCopyRequiresSignOff(t *testing.T) {
	f := newFixture2025(t, mar1)
	f.put(2025, "review", `{"preparerMode":true}`)
	check := func(want bool) {
		t.Helper()
		pk, err := f.p.Package(f.ctx, f.h, 2025, "return", 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range pk.Checks {
			if c.ID == "signOff" {
				if c.OK != want {
					t.Fatalf("sign-off check %+v, want OK=%v", c, want)
				}
				return
			}
		}
		t.Fatal("final-copy package omitted the required preparer sign-off check")
	}
	check(false)
	if _, err := f.eng.SignOffReturn(f.ctx, f.h, 2025, engine.SignOffRequest{Name: "Dana Lee"}); err != nil {
		t.Fatal(err)
	}
	check(true)
	if err := f.eng.UndoSignOff(f.ctx, f.h, 2025); err != nil {
		t.Fatal(err)
	}
	check(false)
}
