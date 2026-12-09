// Package bringin reads tax source amounts from the configured local SerieX
// servers. It never writes to them, follows redirects, sends credentials, or
// decodes a person's identity number into a saved model.
package bringin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"seriextax/internal/model"
)

const maxResponse = 16 << 20

type Client struct {
	base *url.URL
	http *http.Client
}

// New accepts only an explicitly configured loopback server. A source ref can
// name records, never a host, path, query, file or alternate destination.
func New(address string) (*Client, error) {
	u, err := url.Parse(address)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("Set the local SerieX server address in the app settings.")
	}
	host := strings.ToLower(u.Hostname())
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, errors.New("Bring in is available only from a SerieX server on this computer.")
	}
	// Avoid environment proxies and DNS resolution for localhost.
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	transport := &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		h, p, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(h, "localhost") {
			address = net.JoinHostPort("127.0.0.1", p)
		}
		return dialer.DialContext(ctx, network, address)
	}, DisableKeepAlives: true, ResponseHeaderTimeout: 2 * time.Second}
	return &Client{base: u, http: &http.Client{Transport: transport, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return errors.New("Redirects are not allowed when bringing in tax data.")
	}}}, nil
}

func (c *Client) get(ctx context.Context, path string, query url.Values, dst any) error {
	u := *c.base
	u.Path = path
	u.RawQuery = query.Encode()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	r.Header.Set("Accept", "application/json")
	res, err := c.http.Do(r)
	if err != nil {
		return errors.New("The SerieX server did not answer. Open it, then try again.")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return errors.New("This company requires permission in the source app. Open it there, or enter its tax amounts by hand.")
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("The SerieX server could not provide this source (status %d).", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil {
		return errors.New("The source could not be read. Try again.")
	}
	if len(data) > maxResponse {
		return errors.New("The source is too large to bring in.")
	}
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.UseNumber()
	if err = d.Decode(dst); err != nil {
		return errors.New("The source app returned an unreadable answer. Update SerieX, then try again.")
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("The source app returned an unreadable answer.")
	}
	return nil
}

type Company struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	PayrollSetUp bool   `json:"payrollSetUp"`
}

func (c *Client) Companies(ctx context.Context) ([]Company, error) {
	out := []Company{}
	err := c.get(ctx, "/api/companies", nil, &out)
	if err == nil && len(out) > 200 {
		err = errors.New("There are too many companies to list. Choose a source in the other app first.")
	}
	return out, err
}

// Identity fields intentionally do not exist in these input structs.
type PayrollW2 struct {
	EmployeeID    int64       `json:"employeeId"`
	EmployeeName  string      `json:"employeeName"`
	Year          int         `json:"year"`
	ControlNumber string      `json:"controlNumber"`
	Box1          json.Number `json:"box1"`
	Box2          json.Number `json:"box2"`
	Box3          json.Number `json:"box3"`
	Box4          json.Number `json:"box4"`
	Box5          json.Number `json:"box5"`
	Box6          json.Number `json:"box6"`
	Box7          json.Number `json:"box7"`
	Box8          json.Number `json:"box8"`
	Box10         json.Number `json:"box10"`
	Box11         json.Number `json:"box11"`
	Box12         []struct {
		Code   string      `json:"code"`
		Amount json.Number `json:"amount"`
	} `json:"box12"`
	Box14 []struct {
		Label  string      `json:"label"`
		Amount json.Number `json:"amount"`
	} `json:"box14"`
	Box14b         []string `json:"box14b"`
	Statutory      bool     `json:"statutory"`
	RetirementPlan bool     `json:"retirementPlan"`
	ThirdPartySick bool     `json:"thirdPartySick"`
	States         []struct {
		State   string      `json:"state"`
		StateID string      `json:"stateId"`
		Wages   json.Number `json:"wages"`
		Tax     json.Number `json:"tax"`
	} `json:"states"`
	Locals []struct {
		Name  string      `json:"name"`
		Wages json.Number `json:"wages"`
		Tax   json.Number `json:"tax"`
	} `json:"locals"`
}
type PayrollResult struct {
	Year    int `json:"year"`
	Company struct {
		Name string `json:"name"`
		EIN  string `json:"ein"`
	} `json:"company"`
	Employees []PayrollW2 `json:"employees"`
}

func (c *Client) Payroll(ctx context.Context, company string, year int) (*PayrollResult, error) {
	var result PayrollResult
	if err := c.get(ctx, "/api/c/"+url.PathEscape(company)+"/forms/w2", url.Values{"year": {strconv.Itoa(year)}}, &result); err != nil {
		return nil, err
	}
	if result.Year != year {
		return nil, errors.New("The source app returned a different tax year. Nothing was brought in.")
	}
	return &result, nil
}

func cents(n json.Number) (model.Cents, error) {
	if n == "" {
		return 0, nil
	}
	f, err := strconv.ParseFloat(string(n), 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) || math.Abs(f) > 1e12 {
		return 0, errors.New("A source amount is outside the supported range.")
	}
	return model.Cents(math.Round(f * 100)), nil
}

// Document copies the actual supported W-2 boxes, with dollars converted once
// to entry cents. It does not copy employee addresses or identifying numbers.
func (w PayrollW2) Document(company, ein, ref string) (*model.FormW2, error) {
	out := &model.FormW2{DocBase: model.DocBase{Status: "paper", Origin: "payroll", SourceRef: ref}, IssuerName: company, IssuerTIN: ein, ControlNumber: w.ControlNumber, StatutoryEmployee: w.Statutory, RetirementPlan: w.RetirementPlan, ThirdPartySickPay: w.ThirdPartySick, TipCodes: append([]string{}, w.Box14b...), Codes: []model.W2Code{}, Other: []model.W2Other{}, States: []model.W2State{}}
	nums := []json.Number{w.Box1, w.Box2, w.Box3, w.Box4, w.Box5, w.Box6, w.Box7, w.Box8, w.Box10, w.Box11}
	ptrs := []*model.Cents{&out.Wages, &out.FederalWithheld, &out.SocialSecurityWages, &out.SocialSecurityTax, &out.MedicareWages, &out.MedicareTax, &out.SocialSecurityTips, &out.AllocatedTips, &out.DependentCare, &out.NonqualifiedPlans}
	for i, n := range nums {
		v, err := cents(n)
		if err != nil {
			return nil, err
		}
		*ptrs[i] = v
	}
	for _, row := range w.Box12 {
		v, err := cents(row.Amount)
		if err != nil {
			return nil, err
		}
		out.Codes = append(out.Codes, model.W2Code{Code: row.Code, Amount: v})
	}
	for _, row := range w.Box14 {
		v, err := cents(row.Amount)
		if err != nil {
			return nil, err
		}
		out.Other = append(out.Other, model.W2Other{Label: row.Label, Amount: v})
	}
	if len(w.States) > 2 || len(w.Locals) > 2 {
		return nil, errors.New("This W-2 has more state or local rows than the tax form supports. Enter and review it by hand.")
	}
	for i := 0; i < max(len(w.States), len(w.Locals)); i++ {
		row := model.W2State{}
		if i < len(w.States) {
			s := w.States[i]
			row.State, row.EmployerStateID = s.State, s.StateID
			var err error
			row.StateWages, err = cents(s.Wages)
			if err != nil {
				return nil, err
			}
			row.StateTax, err = cents(s.Tax)
			if err != nil {
				return nil, err
			}
		}
		if i < len(w.Locals) {
			l := w.Locals[i]
			row.Locality = l.Name
			var err error
			row.LocalWages, err = cents(l.Wages)
			if err != nil {
				return nil, err
			}
			row.LocalTax, err = cents(l.Tax)
			if err != nil {
				return nil, err
			}
		}
		out.States = append(out.States, row)
	}
	return out, nil
}

type ProfitReport struct {
	Key         string            `json:"key"`
	CompanyName string            `json:"companyName"`
	Params      map[string]string `json:"params"`
	Rows        []struct {
		Kind  string                     `json:"kind"`
		Cells map[string]json.RawMessage `json:"cells"`
	} `json:"rows"`
}

func (c *Client) Profit(ctx context.Context, company string, year int) (model.Cents, error) {
	var report ProfitReport
	err := c.get(ctx, "/api/c/"+url.PathEscape(company)+"/reports/profit_loss", url.Values{"from": {fmt.Sprintf("%d-01-01", year)}, "to": {fmt.Sprintf("%d-12-31", year)}, "basis": {"cash"}, "columns": {"total"}}, &report)
	if err != nil {
		return 0, err
	}
	if report.Params["from"] != fmt.Sprintf("%d-01-01", year) || report.Params["to"] != fmt.Sprintf("%d-12-31", year) || report.Params["basis"] != "cash" {
		return 0, errors.New("The source report did not confirm the requested tax year and cash basis. Nothing was brought in.")
	}
	return report.Net()
}
func (r ProfitReport) Net() (model.Cents, error) {
	if r.Key != "profit_loss" {
		return 0, errors.New("The source app did not return a profit and loss report.")
	}
	var amount model.Cents
	found := false
	for _, row := range r.Rows {
		var label string
		_ = json.Unmarshal(row.Cells["label"], &label)
		if row.Kind != "grandtotal" || label != "Net Income" {
			continue
		}
		if found {
			return 0, errors.New("The source report has more than one net income total.")
		}
		var num json.Number
		if string(row.Cells["total"]) == "null" {
			return 0, errors.New("The source report is missing its net income amount.")
		}
		if err := json.Unmarshal(row.Cells["total"], &num); err != nil {
			return 0, errors.New("The source report is missing its net income amount.")
		}
		var err error
		amount, err = cents(num)
		if err != nil {
			return 0, err
		}
		found = true
	}
	if !found {
		return 0, errors.New("The source report is missing its net income total.")
	}
	return amount, nil
}
