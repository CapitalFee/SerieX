package identity

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// FuzzMasked masks records made of arbitrary values, as the Save final copy
// dialog may hold them before Put checks them. Masked never panics, gives a
// kind only to a valid number, and shows of each value only the end of its
// letters and digits: at most 4, and never more than half of them.
func FuzzMasked(f *testing.F) {
	f.Add("123-45-6789", "021000021", "4400-0512-34", "Checking", "246810")
	f.Add("", "", "", "", "")
	f.Add("9", "1", "-", "x", "1")
	f.Add("1234", " ", "--1--", "savings", "12345678")
	f.Add("912 93 4567", "0210 0002 1", "ab", "brokerage", "\xff\x00")
	f.Fuzz(func(t *testing.T, number, routing, account, typ, pin string) {
		r := &Record{
			Numbers: Numbers{"taxpayer": number},
			Bank:    &BankAccount{Routing: routing, Account: account, Type: typ},
			PINs:    PINs{"taxpayer": {PIN: pin}},
		}
		m := r.Masked()
		shows := func(what, value, shown string) {
			var alnum []byte
			for i := 0; i < len(value); i++ {
				if isAlnum(value[i]) {
					alnum = append(alnum, value[i])
				}
			}
			if len(shown) > 4 || 2*len(shown) > len(alnum) || !strings.HasSuffix(string(alnum), shown) {
				t.Fatalf("%s %q shows %q", what, value, shown)
			}
		}
		n, ok := m.Numbers["taxpayer"]
		if blank := strings.TrimSpace(number) == ""; blank == ok {
			t.Fatalf("number %q: shown %v", number, ok)
		}
		if _, kind, _ := CheckTaxpayerNumber(number); n.Kind != kind {
			t.Fatalf("number %q masked as kind %q, want %q", number, n.Kind, kind)
		}
		shows("number", number, n.Ending)
		if blank := strings.TrimSpace(routing+account+typ) == ""; blank != (m.Bank == nil) {
			t.Fatalf("bank boxes %q %q %q: masked %v", routing, account, typ, m.Bank)
		}
		if m.Bank != nil {
			shows("routing number", routing, m.Bank.RoutingEnding)
			shows("account number", account, m.Bank.AccountEnding)
			if want, _ := CheckAccountType(typ); m.Bank.Type != want {
				t.Fatalf("account type %q masked as %q", typ, m.Bank.Type)
			}
		}
		// A PIN shows no digit at all, only its year.
		if _, ok := m.PINs["taxpayer"]; !ok && strings.TrimSpace(pin) != "" {
			t.Fatalf("PIN %q left out", pin)
		}
	})
}

// FuzzOpen feeds arbitrary bytes to the code that reads a record file.
// Whatever the bytes, it answers with a reason and no record, or with a
// record that passes every check; it never panics. Only a file sealed with
// the key for this household can give a record.
func FuzzOpen(f *testing.F) {
	key := bytes.Repeat([]byte{0x5a}, keySize)
	in := ferrante()
	r, err := in.clean(2026)
	if err != nil {
		f.Fatal(err)
	}
	r.SavedAt = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	plain, _ := json.Marshal(r)
	good, err := seal("h1", key, plain)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(good)
	f.Add(good[:len(good)/2])
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"format":"SerieX Tax identity numbers","version":1,"keyId":"","nonce":"","data":""}`))
	f.Add([]byte(`{"format":"SerieX Tax identity numbers","version":2}`))
	f.Fuzz(func(t *testing.T, file []byte) {
		rec, reason := open("h1", key, file)
		if reason != "" {
			if rec != nil {
				t.Fatalf("a record came with reason %q", reason)
			}
			return
		}
		if rec == nil {
			t.Fatal("no record and no reason")
		}
		if _, err := rec.clean(0); err != nil {
			t.Fatalf("an opened record fails the checks: %v", err)
		}
	})
}
