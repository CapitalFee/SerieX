package bringin

import (
	"encoding/json"
	"strings"
	"testing"

	"seriextax/internal/model"
)

func TestLocalAddressesOnly(t *testing.T) {
	for _, s := range []string{"http://127.0.0.1:18320", "http://localhost:18321/", "http://[::1]:18322"} {
		if _, err := New(s); err != nil {
			t.Errorf("local %s: %v", s, err)
		}
	}
	for _, s := range []string{"", "file:///tmp/company", "https://example.com", "http://localhost.evil.test:80", "http://user:secret@127.0.0.1", "http://127.0.0.1/api", "http://127.0.0.1?to=example.com", "http://192.168.1.12:8080"} {
		if _, err := New(s); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
}

// These are the fields of Payroll's real W2Result contract. The source's
// personal identity number must not survive conversion into a household body.
func TestPayrollBoxesAndIdentityExclusion(t *testing.T) {
	const source = `{"year":2026,"company":{"name":"Employer","ein":"12-3456789"},"employees":[{"employeeId":7,"employeeName":"Jane Doe","year":2026,"ssn":"912-34-6789","box1":12345.67,"box2":1000.12,"box3":13000.25,"box4":806.02,"box5":13000.25,"box6":188.50,"box7":100.01,"box8":0,"box10":200.00,"box11":0,"box12":[{"code":"D","amount":654.58}],"box14":[{"label":"Union dues","amount":13.15}],"statutory":false,"retirementPlan":true,"thirdPartySick":false,"box14b":["101"],"states":[{"state":"FL","stateId":"FL-123","wages":12345.67,"tax":10.01}],"locals":[{"name":"City","wages":2000,"tax":8.32}]}]}`
	var result PayrollResult
	if err := json.Unmarshal([]byte(source), &result); err != nil {
		t.Fatal(err)
	}
	doc, err := result.Employees[0].Document(result.Company.Name, result.Company.EIN, "payroll:company:7:2026")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Wages != 1234567 || doc.FederalWithheld != 100012 || doc.SocialSecurityWages != 1300025 || doc.MedicareTax != 18850 || doc.Codes[0].Amount != 65458 || doc.States[0].LocalTax != 832 || doc.States[0].StateTax != 1001 {
		t.Fatalf("wrong source boxes: %+v", doc)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "912-34-6789") || strings.Contains(string(raw), "ssn") || strings.Contains(string(raw), "912346789") {
		t.Fatal("personal number copied into household data")
	}
	if err := (model.Validator{}).Document(2026, "w2", raw); err != nil {
		t.Fatal(err)
	}
}

func TestCashReportUsesOnlyNetIncomeTotal(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want model.Cents
		bad  bool
	}{
		{`{"key":"profit_loss","rows":[{"kind":"subtotal","cells":{"label":"Total Expenses","total":1234}},{"kind":"grandtotal","cells":{"label":"Net Income","total":12345.67}}]}`, 1234567, false},
		{`{"key":"profit_loss","rows":[{"kind":"grandtotal","cells":{"label":"Net Income","total":-12.34}}]}`, -1234, false},
		{`{"key":"profit_loss","rows":[]}`, 0, true},
		{`{"key":"balance_sheet","rows":[{"kind":"grandtotal","cells":{"label":"Net Income","total":12}}]}`, 0, true},
		{`{"key":"profit_loss","rows":[{"kind":"grandtotal","cells":{"label":"Net Income","total":12}},{"kind":"grandtotal","cells":{"label":"Net Income","total":14}}]}`, 0, true},
	} {
		var report ProfitReport
		if err := json.Unmarshal([]byte(tc.raw), &report); err != nil {
			t.Fatal(err)
		}
		got, err := report.Net()
		if (err != nil) != tc.bad || got != tc.want {
			t.Errorf("net=%d,%v want %d bad=%v", got, err, tc.want, tc.bad)
		}
	}
}
