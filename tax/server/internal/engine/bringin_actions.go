package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"seriextax/internal/apperr"
	"seriextax/internal/bringin"
	"seriextax/internal/model"
	"seriextax/internal/store"
)

type importRef struct {
	app, company, employee string
	year                   int
}

func parseImportRef(ref string, year int) (importRef, error) {
	p := strings.Split(ref, ":")
	var out importRef
	if len(p) == 4 && p[0] == "payroll" {
		id, err := strconv.ParseInt(p[2], 10, 64)
		if err != nil || id <= 0 {
			return out, apperr.Validation("ref", "Choose a W-2 from SerieX Payroll.")
		}
		out = importRef{app: p[0], company: p[1], employee: p[2]}
	} else if len(p) == 3 && p[0] == "books" {
		out = importRef{app: p[0], company: p[1]}
	} else {
		return out, apperr.Validation("ref", "Choose a source from SerieX Payroll or SerieX Books.")
	}
	y, err := strconv.Atoi(p[len(p)-1])
	if err != nil || y != year || !store.ValidID(out.company) {
		return out, apperr.Validation("ref", "Choose a source for this tax year from the list.")
	}
	out.year = y
	return out, nil
}
func sourceClient(address, name string) (*bringin.Client, error) {
	if address == "" {
		return nil, apperr.Conflict("%s isn't running. Open it, then try again.", name)
	}
	c, err := bringin.New(address)
	if err != nil {
		return nil, apperr.Conflict("%s: %s", name, err)
	}
	return c, nil
}
func importMoney(c model.Cents) string {
	sign := ""
	n := int64(c)
	if n < 0 {
		sign = "−"
		n = -n
	}
	return fmt.Sprintf("%s%d.%02d", sign, n/100, n%100)
}

// BringInSources reads both local apps in parallel, within one short deadline.
// A stopped or protected app is a normal state, never a 501 or an empty success.
func (e *Engine) BringInSources(ctx context.Context, h *store.Household, year int) (*BringInSources, error) {
	data, err := e.load(ctx, h, year, e.today())
	if err != nil {
		return nil, err
	}
	out := &BringInSources{Year: year, Payroll: BringInApp{App: "payroll", Name: "SerieX Payroll", Choices: []BringInChoice{}}, Books: BringInApp{App: "books", Name: "SerieX Books", Choices: []BringInChoice{}}}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	load := func(app *BringInApp, address string) {
		defer wg.Done()
		client, err := sourceClient(address, app.Name)
		if err != nil {
			app.Message = err.Error()
			return
		}
		companies, err := client.Companies(ctx)
		if err != nil {
			app.Message = fmt.Sprintf("%s: %s", app.Name, err)
			return
		}
		app.Reachable = true
		for _, company := range companies {
			if !store.ValidID(company.ID) {
				continue
			}
			if ctx.Err() != nil {
				app.Message = "The list took too long to read. Some sources are missing; try again."
				break
			}
			if app.App == "payroll" {
				if !company.PayrollSetUp {
					continue
				}
				result, err := client.Payroll(ctx, company.ID, year)
				if err != nil {
					app.Message = fmt.Sprintf("Some companies could not be read. %s", err)
					continue
				}
				for _, w := range result.Employees {
					ref := fmt.Sprintf("payroll:%s:%d:%d", company.ID, w.EmployeeID, year)
					body, err := w.Document(result.Company.Name, result.Company.EIN, ref)
					if err != nil {
						app.Message = err.Error()
						continue
					}
					choice := BringInChoice{Company: company.ID, CompanyName: company.Name, Employee: strconv.FormatInt(w.EmployeeID, 10), Name: w.EmployeeName, Ref: ref, Amount: int64(body.Wages), Words: fmt.Sprintf("W-2 box 1 %s · box 2 %s", importMoney(body.Wages), importMoney(body.FederalWithheld))}
					for _, d := range data.Documents {
						if b, ok := d.Data.(*model.FormW2); ok && b.SourceRef == ref {
							choice.Linked = d.ID
							break
						}
					}
					app.Choices = append(app.Choices, choice)
				}
			} else {
				amount, err := client.Profit(ctx, company.ID, year)
				if err != nil {
					app.Message = fmt.Sprintf("Some companies could not be read. %s", err)
					continue
				}
				ref := fmt.Sprintf("books:%s:%d", company.ID, year)
				choice := BringInChoice{Company: company.ID, CompanyName: company.Name, Name: company.Name, Ref: ref, Amount: int64(amount), Words: fmt.Sprintf("Cash-basis net profit %s · income and expenses already included", importMoney(amount))}
				for _, b := range data.Sections.Business.Businesses {
					if b.SourceRef == ref {
						choice.LinkedBusiness = b.ID
						break
					}
				}
				app.Choices = append(app.Choices, choice)
			}
		}
	}
	wg.Add(2)
	go load(&out.Payroll, e.opts.PayrollURL)
	go load(&out.Books, e.opts.BooksURL)
	wg.Wait()
	return out, nil
}

func editableImportYear(ctx context.Context, h *store.Household, year int) error {
	y, err := h.Year(ctx, year)
	if err != nil {
		return err
	}
	if y.Kind == "prior" {
		return apperr.Conflict("Last year's key numbers cannot hold documents. Add the full return first.")
	}
	sec, err := h.Section(ctx, year, model.SectionPrint)
	if err != nil {
		return err
	}
	var p model.Print
	if err := decodeInto(sec.Data, &p, "print choices"); err != nil {
		return err
	}
	if p.Filed != nil {
		return apperr.Conflict("Reopen this filed year before changing what was brought in.")
	}
	_, review, err := preparerReview(ctx, h, year)
	if err != nil {
		return err
	}
	if review.SignOff != nil {
		return apperr.Conflict("This return is signed off. Unlock it for changes before refreshing linked amounts.")
	}
	return nil
}

// BringIn saves the selected source. Repeating it cannot add a duplicate.
// Refresh always asks before replacing changed amounts, including hand edits.
func (e *Engine) BringIn(ctx context.Context, h *store.Household, year int, req BringInRequest, force bool) (*BringInResult, error) {
	e.bringInMu.Lock()
	defer e.bringInMu.Unlock()
	ref, err := parseImportRef(req.Ref, year)
	if err != nil {
		return nil, err
	}
	if req.Document < 0 || (ref.app == "books" && req.Document != 0) {
		return nil, apperr.Validation("document", "Choose a W-2 only when bringing in from SerieX Payroll.")
	}
	if ref.app == "payroll" && req.Business != "" {
		return nil, apperr.Validation("business", "Choose a business only when bringing in from SerieX Books.")
	}
	if err := editableImportYear(ctx, h, year); err != nil {
		return nil, err
	}
	if ref.app == "payroll" {
		return e.importPayroll(ctx, h, year, req, ref, false, force)
	}
	return e.importBusiness(ctx, h, year, req, ref, false, force)
}

func (e *Engine) RefreshBringIn(ctx context.Context, h *store.Household, year int, req RefreshRequest, force bool) (*BringInResult, error) {
	e.bringInMu.Lock()
	defer e.bringInMu.Unlock()
	if req.Document < 0 {
		return nil, apperr.Validation("document", "Choose a linked W-2 to refresh.")
	}
	if (req.Document > 0) == (req.Business != "") {
		return nil, apperr.Validation("document", "Choose one linked document or business to refresh.")
	}
	if err := editableImportYear(ctx, h, year); err != nil {
		return nil, err
	}
	if req.Document > 0 {
		d, err := h.Document(ctx, year, req.Document)
		if err != nil {
			return nil, err
		}
		if d.Kind != "w2" {
			return nil, apperr.Validation("document", "Only a W-2 linked to SerieX Payroll can be refreshed here.")
		}
		var w model.FormW2
		if err := decodeInto(d.Data, &w, "W-2"); err != nil {
			return nil, err
		}
		ref, err := parseImportRef(w.SourceRef, year)
		if err != nil || ref.app != "payroll" {
			return nil, apperr.Validation("document", "This W-2 is not linked to SerieX Payroll.")
		}
		return e.importPayroll(ctx, h, year, BringInRequest{Ref: w.SourceRef, Person: d.Owner, Document: d.ID}, ref, true, force)
	}
	sec, err := h.Section(ctx, year, model.SectionBusiness)
	if err != nil {
		return nil, err
	}
	var data model.Business
	if err := decodeInto(sec.Data, &data, "businesses"); err != nil {
		return nil, err
	}
	for _, b := range data.Businesses {
		if b.ID == req.Business {
			ref, err := parseImportRef(b.SourceRef, year)
			if err != nil || ref.app != "books" {
				return nil, apperr.Validation("business", "This business is not linked to SerieX Books.")
			}
			return e.importBusiness(ctx, h, year, BringInRequest{Ref: b.SourceRef, Person: b.Owner, Business: b.ID}, ref, true, force)
		}
	}
	return nil, apperr.NotFound("This business is no longer in the household.")
}

func (e *Engine) importPayroll(ctx context.Context, h *store.Household, year int, req BringInRequest, ref importRef, refresh, force bool) (*BringInResult, error) {
	if req.Person != "taxpayer" && req.Person != "spouse" {
		return nil, apperr.Validation("person", "Choose whose W-2 this is: you or your spouse.")
	}
	peopleSec, err := h.Section(ctx, 0, model.SectionPeople)
	if err != nil {
		return nil, err
	}
	var people model.People
	if err := decodeInto(peopleSec.Data, &people, "people"); err != nil {
		return nil, err
	}
	if req.Person == "spouse" && people.Spouse == nil {
		return nil, apperr.Validation("person", "Add your spouse under People and dependents first.")
	}
	docs, err := h.Documents(ctx, year)
	if err != nil {
		return nil, err
	}
	var current *store.Document
	for _, d := range docs {
		if d.ID == req.Document {
			copy := d
			current = &copy
		}
		if d.Kind == "w2" {
			var w model.FormW2
			if json.Unmarshal(d.Data, &w) == nil && w.SourceRef == req.Ref && d.ID != req.Document {
				return nil, apperr.Conflict("This W-2 is already linked. Choose Refresh on the linked W-2 instead of adding it again.")
			}
		}
	}
	if req.Document > 0 && current == nil {
		return nil, apperr.NotFound("This W-2 is no longer in the household.")
	}
	if current != nil && current.Kind != "w2" {
		return nil, apperr.Validation("document", "Choose a W-2 estimate or expected W-2 to replace.")
	}
	client, err := sourceClient(e.opts.PayrollURL, "SerieX Payroll")
	if err != nil {
		return nil, err
	}
	source, err := client.Payroll(ctx, ref.company, year)
	if err != nil {
		return nil, apperr.Conflict("SerieX Payroll: %s", err)
	}
	for _, w := range source.Employees {
		if strconv.FormatInt(w.EmployeeID, 10) != ref.employee {
			continue
		}
		body, err := w.Document(source.Company.Name, source.Company.EIN, req.Ref)
		if err != nil {
			return nil, apperr.Conflict("%s", err)
		}
		return e.saveImportedPayroll(ctx, h, year, req, body, w.EmployeeName, current, refresh, force)
	}
	return nil, apperr.Conflict("That employee's W-2 is no longer available in SerieX Payroll for %d.", year)
}

func (e *Engine) saveImportedPayroll(ctx context.Context, h *store.Household, year int, req BringInRequest, body *model.FormW2, employee string, current *store.Document, refresh, force bool) (*BringInResult, error) {
	changed := []string{}
	if current != nil {
		var old model.FormW2
		if err := decodeInto(current.Data, &old, "W-2"); err != nil {
			return nil, err
		}
		if !refresh && old.Status != "estimate" && old.Status != "expected" {
			return nil, apperr.Conflict("Only an estimate or expected W-2 can be replaced. Refresh its link or add a separate W-2.")
		}
		if current.Owner != req.Person {
			return nil, apperr.Validation("person", "The selected W-2 belongs to another person. Choose the matching person or a different W-2.")
		}
		body.Note, body.UnreportedTips, body.QualifiedTips, body.QualifiedOvertime = old.Note, old.UnreportedTips, old.QualifiedTips, old.QualifiedOvertime
		changed = w2Changes(&old, body)
		if refresh && len(changed) > 0 && !force {
			return nil, apperr.Confirm("Refresh this W-2 from SerieX Payroll? This replaces the linked boxes, including any changes you made here.\n\n%s", strings.Join(changed, "\n"))
		}
	}
	raw, err := json.Marshal(withLists(body))
	if err != nil {
		return nil, err
	}
	var saved store.Document
	if current == nil {
		saved, err = h.AddDocument(ctx, year, "w2", "W-2 "+body.IssuerName, req.Person, raw)
	} else if len(changed) == 0 && refresh {
		saved = *current
	} else {
		saved, err = h.UpdateDocument(ctx, year, current.ID, current.Rev, nil, nil, nil, raw)
	}
	if err != nil {
		return nil, err
	}
	yr, err := e.Year(ctx, h, year, nil)
	if err != nil {
		return nil, err
	}
	words := fmt.Sprintf("Brought in %s's W-2 from SerieX Payroll (%s).", employee, body.IssuerName)
	if refresh {
		words = "Refreshed the linked W-2 from SerieX Payroll."
		if len(changed) == 0 {
			words = "The linked W-2 already matches SerieX Payroll."
		}
	}
	return &BringInResult{Document: saved.ID, Words: words, Changed: changed, Box: yr.Box()}, nil
}

func w2Changes(a, b *model.FormW2) []string {
	out := []string{}
	av, bv := reflect.ValueOf(*a), reflect.ValueOf(*b)
	typ := av.Type()
	for i := 0; i < av.NumField(); i++ {
		field := typ.Field(i)
		if field.Type != reflect.TypeFor[model.Cents]() {
			continue
		}
		if av.Field(i).Int() != bv.Field(i).Int() {
			key := field.Tag.Get("json")
			out = append(out, fmt.Sprintf("Box %s: %s → %s", strings.TrimPrefix(key, "box"), importMoney(model.Cents(av.Field(i).Int())), importMoney(model.Cents(bv.Field(i).Int()))))
		}
	}
	if a.IssuerName != b.IssuerName {
		out = append(out, "Employer name changed.")
	}
	if a.IssuerTIN != b.IssuerTIN {
		out = append(out, "Employer identification number changed.")
	}
	if a.ControlNumber != b.ControlNumber {
		out = append(out, "Control number changed.")
	}
	if !reflect.DeepEqual(a.Codes, b.Codes) {
		out = append(out, "Box 12 codes or amounts changed.")
	}
	if !reflect.DeepEqual(a.Other, b.Other) {
		out = append(out, "Box 14 entries changed.")
	}
	if !reflect.DeepEqual(a.TipCodes, b.TipCodes) {
		out = append(out, "Tipped occupation codes changed.")
	}
	if !reflect.DeepEqual(a.States, b.States) {
		out = append(out, "State or local wages or withholding changed.")
	}
	if a.StatutoryEmployee != b.StatutoryEmployee || a.RetirementPlan != b.RetirementPlan || a.ThirdPartySickPay != b.ThirdPartySickPay {
		out = append(out, "Box 13 check boxes changed.")
	}
	return out
}

func (e *Engine) importBusiness(ctx context.Context, h *store.Household, year int, req BringInRequest, ref importRef, refresh, force bool) (*BringInResult, error) {
	sec, err := h.Section(ctx, year, model.SectionBusiness)
	if err != nil {
		return nil, err
	}
	var data model.Business
	if err := decodeInto(sec.Data, &data, "businesses"); err != nil {
		return nil, err
	}
	index := -1
	for i, b := range data.Businesses {
		if b.ID == req.Business {
			index = i
		}
		if b.SourceRef == req.Ref && b.ID != req.Business {
			return nil, apperr.Conflict("This company's profit is already linked. Refresh that business instead of bringing it in again.")
		}
	}
	if req.Business != "" && index < 0 {
		return nil, apperr.NotFound("This business is no longer in the household.")
	}
	if index >= 0 && data.Businesses[index].AccountingMethod != "" && data.Businesses[index].AccountingMethod != "cash" {
		return nil, apperr.Validation("business", "Bring in uses the cash-basis report. Enter an accrual-basis business by hand.")
	}
	client, err := sourceClient(e.opts.BooksURL, "SerieX Books")
	if err != nil {
		return nil, err
	}
	companies, err := client.Companies(ctx)
	if err != nil {
		return nil, apperr.Conflict("SerieX Books: %s", err)
	}
	name := ""
	for _, co := range companies {
		if co.ID == ref.company {
			name = co.Name
			break
		}
	}
	if name == "" {
		return nil, apperr.Conflict("This company is no longer available in SerieX Books.")
	}
	amount, err := client.Profit(ctx, ref.company, year)
	if err != nil {
		return nil, apperr.Conflict("SerieX Books: %s", err)
	}
	return e.saveImportedBusiness(ctx, h, year, req, sec, &data, index, name, amount, refresh, force)
}

func importedBusinessBody(old model.BusinessEntry, ref, name, owner string, amount model.Cents) model.BusinessEntry {
	b := old
	b.Name = name
	b.SourceRef = ref
	b.AccountingMethod = "cash"
	if b.Owner == "" {
		b.Owner = owner
	}
	if b.Owner == "" {
		b.Owner = "taxpayer"
	}
	if b.ID == "" {
		b.ID = "books-" + store.NewID()
	}
	// Net profit includes expenses: never subtract the same expenses again.
	b.GrossReceipts = 0
	b.Returns = 0
	b.OtherIncome = 0
	b.Inventory = nil
	b.Expenses = model.BusinessExpenses{}
	b.OtherExpenses = []model.ExpenseItem{}
	b.Vehicles = []model.Vehicle{}
	b.HomeOffice = nil
	if amount >= 0 {
		b.GrossReceipts = amount
	} else {
		b.OtherExpenses = append(b.OtherExpenses, model.ExpenseItem{Description: "Net loss brought in from SerieX Books", Amount: -amount})
	}
	return b
}

func (e *Engine) saveImportedBusiness(ctx context.Context, h *store.Household, year int, req BringInRequest, sec store.Section, data *model.Business, index int, name string, amount model.Cents, refresh, force bool) (*BringInResult, error) {
	old := model.BusinessEntry{}
	if index >= 0 {
		old = data.Businesses[index]
	}
	body := importedBusinessBody(old, req.Ref, name, req.Person, amount)
	if body.Owner != "taxpayer" && body.Owner != "spouse" {
		return nil, apperr.Validation("person", "Choose whose business this is: you or your spouse.")
	}
	if body.Owner == "spouse" {
		psec, err := h.Section(ctx, 0, model.SectionPeople)
		if err != nil {
			return nil, err
		}
		var p model.People
		if err := decodeInto(psec.Data, &p, "people"); err != nil {
			return nil, err
		}
		if p.Spouse == nil {
			return nil, apperr.Validation("person", "Add your spouse under People and dependents first.")
		}
	}
	// Prevent importing net profit into a business whose Forms1099 would then
	// count the same receipts a second time.
	if index >= 0 {
		docs, err := h.Documents(ctx, year)
		if err != nil {
			return nil, err
		}
		for _, d := range docs {
			if d.Kind == "1099nec" || d.Kind == "1099misc" || d.Kind == "1099k" {
				var link struct {
					BusinessID string `json:"businessId"`
				}
				_ = json.Unmarshal(d.Data, &link)
				if link.BusinessID == body.ID {
					return nil, apperr.Conflict("This business already includes income from Forms 1099. The Books net profit includes that income. Unlink those forms first to avoid counting it twice.")
				}
			}
		}
	}
	changed := []string{}
	same := index >= 0 && reflect.DeepEqual(old, body)
	if !same && index >= 0 {
		changed = append(changed, fmt.Sprintf("Cash-basis net profit from Books: %s.", importMoney(amount)), fmt.Sprintf("Gross receipts: %s → %s.", importMoney(old.GrossReceipts), importMoney(body.GrossReceipts)), "Imported net profit replaces this business's receipts and expenses, so they are not counted twice.")
		if !force {
			return nil, apperr.Confirm("%s this business from SerieX Books? Its entered receipts and expenses will be replaced by the company's net profit. Other business facts are kept.\n\n%s", map[bool]string{true: "Refresh", false: "Update"}[refresh], strings.Join(changed, "\n"))
		}
	}
	if !same {
		if index < 0 {
			data.Businesses = append(data.Businesses, body)
		} else {
			data.Businesses[index] = body
		}
		raw, err := json.Marshal(withLists(data))
		if err != nil {
			return nil, err
		}
		if _, err = h.PutSection(ctx, year, model.SectionBusiness, sec.Rev, raw); err != nil {
			return nil, err
		}
	}
	yr, err := e.Year(ctx, h, year, nil)
	if err != nil {
		return nil, err
	}
	words := fmt.Sprintf("Brought in cash-basis net profit from SerieX Books (%s). Review the business details before filing.", name)
	if refresh && same {
		words = "The linked business already matches SerieX Books."
	}
	return &BringInResult{Business: body.ID, Words: words, Changed: changed, Box: yr.Box()}, nil
}
