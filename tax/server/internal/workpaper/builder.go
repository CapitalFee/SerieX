package workpaper

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"seriextax/internal/calc"
	"seriextax/internal/model"
)

// builder maps one year. The mappers append calculator items to the ledger,
// each tagged with whose it is; assembling the ledger gives the return's input
// and, for a married couple, the two separate returns.
type builder struct {
	d     YearData
	year  int
	today time.Time
	res   *Result
	l     *ledger
	cat   *model.YearCatalog

	status  string // the filing status used
	married bool   // a spouse is on file and the status is joint or separate
	rough   bool   // rough numbers (dialog D2) are in use
	docs    []*docRef
	// questioned maps a Src to the open question it waits on.
	questioned map[string]string
	// sepNotes are notes for the separate returns.
	sepNotes []Note
	// statutory are statutory employees' W-2s, filed with a Schedule C.
	statutory []statW2
	issueIDs  map[string]bool
	// priorWork is last year's workpaper when last year's return is in the
	// file (its separate split gives a separate filer's share of last
	// year's joint tax).
	priorWork *Result
}

// docRef is a document with its decoded body.
type docRef struct {
	Document
	body   any
	base   *model.DocBase
	issuer string
	form   string // printed form name, "Form W-2"
}

func (r *docRef) status() string {
	if r.base == nil || r.base.Status == "" {
		return model.StatusPaper
	}
	return r.base.Status
}

func (r *docRef) estimate() bool { return r.status() == model.StatusEstimate }

// counts reports whether the document's amounts count (paper or estimate).
func (r *docRef) counts() bool {
	s := r.status()
	return s == model.StatusPaper || s == model.StatusEstimate
}

func newBuilder(d YearData) (*builder, error) {
	today := time.Now()
	if d.Today != "" {
		t, err := time.Parse(time.DateOnly, d.Today)
		if err != nil {
			return nil, fmt.Errorf("workpaper: today %q is not a date (YYYY-MM-DD)", d.Today)
		}
		today = t
	}
	b := &builder{
		d: d, year: d.Year, today: today,
		res: &Result{
			Year: d.Year, Sources: map[string]Source{}, Boxes: []BoxDestination{},
			Status: Status{Estimates: []StatusItem{}, Expected: []StatusItem{}, Questions: []StatusItem{}},
			Issues: []Issue{}, Notes: []Note{}, Matches: map[int64]int64{},
		},
		l:          newLedger(),
		cat:        model.Catalog().ForYear(d.Year),
		questioned: map[string]string{},
		issueIDs:   map[string]bool{},
	}
	b.res.ledger = b.l
	for i := range d.Documents {
		r, err := normalize(d.Documents[i])
		if err != nil {
			return nil, err
		}
		if k := kindInfo(b.cat, r.Kind); k != nil {
			r.form = k.Form
		}
		b.docs = append(b.docs, r)
	}
	// Documents in the order of the list (sort, then id), so the boxes, the
	// Schedule B rows and the Form 8949 rows keep that order.
	sort.SliceStable(b.docs, func(i, j int) bool {
		if b.docs[i].Sort != b.docs[j].Sort {
			return b.docs[i].Sort < b.docs[j].Sort
		}
		return b.docs[i].ID < b.docs[j].ID
	})
	return b, nil
}

func (b *builder) run() error {
	b.lastYear()
	b.people()
	for _, doc := range b.docs {
		if err := b.document(doc); err != nil {
			return err
		}
	}
	b.details()
	if err := b.whatIf(); err != nil {
		return err
	}
	b.matchLastYear()
	b.finish()
	return nil
}

// ---------------------------------------------------------------------------
// Destinations

// dest is where an amount is meant to go.
type dest struct {
	form   string
	line   string
	family string
	why    string // set when the amount reaches no line
	// sign is what the amount adds to the line: 1 adds it, -1 takes it away
	// (a cost, an amount repaid), 0 when the line is figured from it rather
	// than added up from it (a limited deduction, a credit).
	sign int64
}

// to sends an amount to a line that adds it.
func to(form, line, family string) dest { return dest{form: form, line: line, family: family, sign: 1} }

// minus sends an amount to a line that subtracts it.
func minus(form, line, family string) dest {
	return dest{form: form, line: line, family: family, sign: -1}
}

// via sends an amount to a line that is figured from it (a limit or a
// worksheet stands between), so it adds nothing the line can be checked with.
func via(form, line, family string) dest { return dest{form: form, line: line, family: family} }

func nowhere(why string) dest { return dest{family: FamilyOther, why: why} }

// adds is what an amount adds to its destination line.
func (d dest) adds(cents int64, src string) int64 {
	if d.form == "" || d.line == "" || d.why != "" || src == "" {
		return 0
	}
	return d.sign * cents
}

// pick returns the 2025 or the 2026 line key (2027 uses the 2026 layout).
func (b *builder) pick(k2025, k2026 string) string {
	if b.year >= 2026 {
		return k2026
	}
	return k2025
}

var formNames = map[string]string{
	"f1040": "Form 1040", "f1040s1": "Schedule 1", "f1040s1a": "Schedule 1-A", "f1040s2": "Schedule 2",
	"f1040s3": "Schedule 3", "f1040sa": "Schedule A", "f1040sb": "Schedule B", "f1040sc": "Schedule C",
	"f1040sd": "Schedule D", "f1040sse": "Schedule SE", "f8949": "Form 8949", "f1040s8": "Schedule 8812",
	"f8995": "Form 8995", "f8995a": "Form 8995-A", "f8889": "Form 8889", "f6251": "Form 6251", "f8960": "Form 8960",
	"f8959": "Form 8959", "f2441": "Form 2441", "f8863": "Form 8863", "f8880": "Form 8880", "f8606": "Form 8606",
	"f5329": "Form 5329", "f2210": "Form 2210", "f8283": "Form 8283", "f1040v": "Form 1040-V", "f1040es": "Form 1040-ES",
	"f4868": "Form 4868",
}

// FormName is the printed name of a form id ("f1040sa" is "Schedule A").
func FormName(id string) string {
	if n, ok := formNames[id]; ok {
		return n
	}
	return id
}

// pathText is the destination as the screens show it.
func pathText(form, line string) string {
	switch {
	case form == "":
		return ""
	case form == "f1040":
		return "→ " + line
	case form == "f1040sd" || form == "f8949":
		return "→ 7a through Schedule D"
	case form == "f1040s1" || form == "f1040s2" || form == "f1040s3":
		if line == "" {
			return "→ " + FormName(form)
		}
		return "→ " + FormName(form) + " line " + line
	case line == "":
		return "→ " + FormName(form)
	}
	return "→ " + FormName(form) + " " + line
}

// ---------------------------------------------------------------------------
// Sources and boxes

func docSrc(id int64, field string) string { return "doc:" + strconv.FormatInt(id, 10) + ":" + field }

func sectionSrc(section, field string) string { return "section:" + section + ":" + field }

// box registers one document box with an amount and returns it as a
// calculator amount (zero, with no source, when the box is empty).
func (b *builder) box(doc *docRef, field, boxNo string, cents model.Cents, d dest) calc.Amount {
	if cents == 0 {
		return calc.Amount{}
	}
	src := docSrc(doc.ID, field)
	b.addBox(doc, field, boxNo, b.label(doc, field), cents, src, d)
	return calc.Amount{Cents: int64(cents), Src: src}
}

// boxLabeled is box with a label of its own (box 12 codes, rows without a
// printed label).
func (b *builder) boxLabeled(doc *docRef, field, boxNo, label string, cents model.Cents, d dest) calc.Amount {
	if cents == 0 {
		return calc.Amount{}
	}
	src := docSrc(doc.ID, field)
	b.addBox(doc, field, boxNo, label, cents, src, d)
	return calc.Amount{Cents: int64(cents), Src: src}
}

// detail records a box with an amount that does not reach the calculator,
// with the reason.
func (b *builder) detail(doc *docRef, field, boxNo string, cents model.Cents, why string) {
	if cents == 0 {
		return
	}
	b.addBox(doc, field, boxNo, b.label(doc, field), cents, "", nowhere(why))
}

func (b *builder) addBox(doc *docRef, field, boxNo, label string, cents model.Cents, src string, d dest) {
	if cents == 0 {
		return
	}
	fam := d.family
	if fam == "" {
		fam = FamilyOther
	}
	if src != "" {
		b.res.Sources[src] = Source{
			Src: src, DocumentID: doc.ID, Kind: doc.Kind, Field: field, Box: boxNo, Label: label,
			Document: docName(doc), Form: doc.form, Issuer: doc.issuer, Owner: doc.Owner, Cents: int64(cents),
			Family: fam, Estimate: doc.estimate(),
		}
	}
	b.res.Boxes = append(b.res.Boxes, BoxDestination{
		DocumentID: doc.ID, Field: field, Box: boxNo, Label: label, Cents: int64(cents), Src: src,
		Form: d.form, Line: d.line, Path: pathText(d.form, d.line), Adds: d.adds(int64(cents), src), Why: d.why,
		Owner: doc.Owner, Family: fam, Used: d.why == "" && d.form != "", sign: d.sign, kept: int64(cents),
	})
}

// docName is a document's name in a trace: "W-2 · Brightline Logistics".
func docName(doc *docRef) string {
	if doc.issuer == "" || doc.issuer == doc.Label {
		return doc.Label
	}
	return capFirst(formShort(doc)) + " · " + doc.issuer
}

// section registers a Details entry, lists it with where it goes (d, when
// given), and returns it as a calculator amount.
func (b *builder) section(section, topic, field, label, owner string, cents model.Cents, family string, d ...dest) calc.Amount {
	if cents == 0 {
		return calc.Amount{}
	}
	src := sectionSrc(section, field)
	b.res.Sources[src] = Source{Src: src, Kind: "section", Section: section, Topic: topic, Field: field, Label: label,
		Document: topicTitle(topic), Owner: owner, Cents: int64(cents), Family: family}
	var dst dest
	if len(d) > 0 {
		dst = d[0]
	}
	b.answerBox(section, topic, field, label, owner, int64(cents), src, family, dst)
	return calc.Amount{Cents: int64(cents), Src: src}
}

// answerBox lists an amount answered in Details (or typed in Last year in 8
// numbers) with where it goes.
func (b *builder) answerBox(section, topic, field, label, owner string, cents int64, src, family string, d dest) {
	if family == "" {
		family = FamilyOther
	}
	b.res.Boxes = append(b.res.Boxes, BoxDestination{
		Field: field, Label: label, Cents: cents, Src: src, Form: d.form, Line: d.line, Path: pathText(d.form, d.line),
		Adds: d.adds(cents, src), Why: d.why, Owner: owner, Family: family, Used: d.why == "" && d.form != "",
		Section: section, Topic: topic, sign: d.sign, kept: cents,
	})
}

// derived registers an amount worked out from other sources (a share of a
// joint document, an assumed taxable amount) under its own Src.
func (b *builder) derived(src string, s Source, cents int64) calc.Amount {
	if cents == 0 {
		return calc.Amount{}
	}
	s.Src, s.Cents = src, cents
	b.res.Sources[src] = s
	return calc.Amount{Cents: cents, Src: src}
}

var topicTitles = map[string]string{
	TopicPeople: "People and filing status", TopicQuestions: "Questions on the form", TopicLastYear: "Last year in 8 numbers",
	TopicSelfEmployment: "Self-employment", TopicTipsOvertime: "Tips and overtime not on a W-2", TopicOtherIncome: "Other income",
	TopicEstimates: "Estimated payments", TopicCharity: "Gifts to charity", TopicRetirement: "Retirement and health",
	TopicEducator: "Educator costs", TopicMedical: "Medical costs", TopicStateLocal: "State and local taxes not on a form",
	TopicMortgage: "Mortgage interest not on a 1098", TopicCarLoan: "Car loan interest", TopicChildCare: "Child care",
	TopicEducation: "Education", TopicPlanning: "Planning details", TopicChoices: "Choices on the return",
	TopicJointItems: "Joint items",
}

func topicTitle(t string) string { return topicTitles[t] }

// label is the printed label of a document field for the year, from the catalog.
func (b *builder) label(doc *docRef, field string) string {
	k := kindInfo(b.cat, doc.Kind)
	if k == nil {
		return field
	}
	fields := k.Fields
	var found *model.Field
	for _, part := range strings.Split(field, ".") {
		if _, err := strconv.Atoi(part); err == nil {
			continue // a row index
		}
		found = nil
		for i := range fields {
			if fields[i].Key == part {
				found = &fields[i]
				break
			}
		}
		if found == nil {
			return field
		}
		fields = found.Fields
	}
	if found == nil {
		return field
	}
	return found.Label
}

// ---------------------------------------------------------------------------
// People and words

// firstName is a person's first name, or "you" / "your spouse".
func (b *builder) firstName(id string) string {
	switch id {
	case model.PersonTaxpayer:
		if n := strings.TrimSpace(b.d.People.Taxpayer.FirstName); n != "" {
			return n
		}
		return "you"
	case model.PersonSpouse:
		if b.d.People.Spouse != nil {
			if n := strings.TrimSpace(b.d.People.Spouse.FirstName); n != "" {
				return n
			}
		}
		return "your spouse"
	case model.OwnerJoint, "":
		return "both of you"
	}
	if dep := b.dependent(id); dep != nil {
		if n := strings.TrimSpace(dep.FirstName); n != "" {
			return n
		}
	}
	return "a dependent"
}

// possessive is "Harold's", "your" or "your spouse's".
func (b *builder) possessive(id string) string {
	n := b.firstName(id)
	switch n {
	case "you":
		return "your"
	case "both of you":
		return "your"
	}
	return n + "'s"
}

func (b *builder) dependent(id string) *model.Dependent {
	for i := range b.d.People.Dependents {
		if b.d.People.Dependents[i].ID == id {
			return &b.d.People.Dependents[i]
		}
	}
	return nil
}

func (b *builder) birthDate(id string) string {
	switch id {
	case model.PersonTaxpayer:
		return b.d.People.Taxpayer.BirthDate
	case model.PersonSpouse:
		if b.d.People.Spouse != nil {
			return b.d.People.Spouse.BirthDate
		}
		return ""
	}
	if dep := b.dependent(id); dep != nil {
		return dep.BirthDate
	}
	return ""
}

// ageAtYearEnd is the age reached by December 31 of the tax year (0 when the
// birth date is unknown).
func (b *builder) ageAtYearEnd(birth string) int {
	t, err := time.Parse(time.DateOnly, birth)
	if err != nil {
		return 0
	}
	return b.year - t.Year()
}

// whoOf says whose a document is, with the taxpayer's share of a joint one.
func whoOf(owner string, share float64) who {
	switch owner {
	case model.PersonSpouse:
		return who{owner: model.PersonSpouse}
	case model.OwnerJoint:
		return who{owner: model.OwnerJoint, bp: shareBP(share)}
	}
	return who{owner: model.PersonTaxpayer}
}

// shareBP turns a share in percent (0 meaning half each) into hundredths of
// a percent.
func shareBP(pct float64) int64 {
	if pct <= 0 || pct > 100 {
		return 5000
	}
	return int64(pct*100 + 0.5)
}

func (b *builder) docWho(doc *docRef) who {
	var share float64
	if doc.base != nil {
		share = doc.base.TaxpayerShare
	}
	return whoOf(doc.Owner, share)
}

// ---------------------------------------------------------------------------
// Status, issues and notes

func (b *builder) issue(code, id, person string, docID int64, field, topic, msg string, vals map[string]int64) {
	if b.issueIDs[id] {
		return
	}
	b.issueIDs[id] = true
	if vals == nil {
		vals = map[string]int64{}
	}
	b.res.Issues = append(b.res.Issues, Issue{ID: id, Code: code, Person: person, DocumentID: docID, Field: field,
		Topic: topic, Message: msg, Values: vals})
}

func (b *builder) note(topic, person, msg string) {
	for _, n := range b.res.Notes {
		if n.Message == msg {
			return
		}
	}
	b.res.Notes = append(b.res.Notes, Note{Topic: topic, Person: person, Message: msg})
}

// question records an open question and marks the amounts that wait on it.
func (b *builder) question(item StatusItem, srcs ...string) {
	b.res.Status.Questions = append(b.res.Status.Questions, item)
	for _, s := range srcs {
		if s == "" {
			continue
		}
		b.questioned[s] = item.ID
		if src, ok := b.res.Sources[s]; ok {
			src.Question = item.ID
			b.res.Sources[s] = src
		}
	}
}

// money writes whole dollars the way the screens do: "$1,668"; a loss is
// "−$1,200".
func money(cents int64) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	d := (cents + 50) / 100
	s := strconv.FormatInt(d, 10)
	var out []byte
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	if neg {
		return "−$" + string(out)
	}
	return "$" + string(out)
}

// finish assembles the inputs and puts the lists in a stable order.
func (b *builder) finish() {
	b.res.Input = b.l.input(b.year, b.status, viewReturn, nil)
	b.res.Input.Year = b.year
	if len(b.d.Sections.Review.Overrides) > 0 {
		b.res.Input.Overrides = make(map[string]int64, len(b.d.Sections.Review.Overrides))
		for ref, typed := range b.d.Sections.Review.Overrides {
			b.res.Input.Overrides[ref] = int64(typed.Dollars)
		}
	}
	if b.married {
		sep := b.l.separate(b.year, nil)
		if len(b.l.deps) > 0 {
			b.sepNote("Every dependent is claimed on the taxpayer's separate return; only one of you can claim each dependent.")
		}
		sep.Notes = append(sep.Notes, b.sepNotes...)
		b.res.Separate = sep
	}
	b.registerSums()
	b.shareSources()
	sort.SliceStable(b.res.Issues, func(i, j int) bool { return b.res.Issues[i].ID < b.res.Issues[j].ID })
}

// registerSums describes every sum Src the return's input uses, with the
// parts and the amounts the return keeps (the same as ledger.sum).
func (b *builder) registerSums() {
	for name, parts := range b.l.sums {
		var srcs []string
		var total int64
		n := 0
		for _, p := range parts {
			keep, bp, sp := take(p.w, b.status, viewReturn)
			if !keep {
				continue
			}
			c := p.a.Cents
			if bp != 10000 {
				c = shareOf(c, bp, sp)
			}
			if c == 0 {
				continue
			}
			n++
			total += c
			if p.a.Src != "" {
				srcs = append(srcs, p.a.Src)
			}
		}
		if n < 2 {
			continue
		}
		src := "sum:" + name
		b.res.Sources[src] = Source{Src: src, Kind: "sum", Label: sumLabels[name], Cents: total, Family: sumFamily(name),
			Parts: srcs, Note: fmt.Sprintf("Added from %d amounts.", len(srcs))}
	}
}

// shareSources shows every amount as the return uses it. On a separate return
// a joint item counts with the taxpayer's share, so its source carries that
// share and its box adds only that share to the line; an item of the spouse
// belongs on the spouse's own return. On a return that is neither joint nor
// separate, the spouse's items are left out.
func (b *builder) shareSources() {
	if b.status == "mfj" {
		return // a joint return keeps every amount whole
	}
	wb := b.l.whoBySrc()
	// The parts of a sum belong to whoever the sum belongs to (sums nest once:
	// the boxes of a document inside a sum of the household).
	for pass := 0; pass < 2; pass++ {
		for src, s := range b.res.Sources {
			w, ok := wb[src]
			if !ok {
				continue
			}
			for _, p := range s.Parts {
				if _, has := wb[p]; !has {
					wb[p] = w
				}
			}
		}
	}
	for src, s := range b.res.Sources {
		w, ok := wb[src]
		if !ok {
			continue
		}
		keep, bp, sp := take(w, b.status, viewReturn)
		if !keep || bp == 10000 {
			continue
		}
		s.Note = joinSentences(s.Note, shareWords(bp, s.Cents))
		s.Cents = shareOf(s.Cents, bp, sp)
		b.res.Sources[src] = s
	}
	for i := range b.res.Boxes {
		bx := &b.res.Boxes[i]
		w, ok := wb[bx.Src]
		if bx.Src == "" || !ok {
			continue
		}
		keep, bp, sp := take(w, b.status, viewReturn)
		switch {
		case !keep:
			// It names no line, so no trace of this return lists it.
			bx.kept, bx.Adds, bx.Used = 0, 0, false
			bx.Form, bx.Line, bx.Path = "", "", ""
			bx.Why = b.leftOutWhy()
		case bp != 10000:
			bx.kept = shareOf(bx.Cents, bp, sp)
			bx.Adds = shareOf(bx.Adds, bp, sp)
		}
	}
}

// leftOutWhy says why a spouse's amount isn't on this return.
func (b *builder) leftOutWhy() string {
	if b.status == "mfs" {
		return fmt.Sprintf("It belongs on %s separate return.", b.possessive(model.PersonSpouse))
	}
	return fmt.Sprintf("It is %s, and this return isn't a joint or separate return, so it is left out.", b.possessive(model.PersonSpouse))
}

// shareWords says which part of a joint amount a separate return uses.
func shareWords(bp, whole int64) string {
	part := "Half"
	if bp != 5000 {
		part = strconv.FormatFloat(float64(bp)/100, 'f', -1, 64) + "%"
	}
	return fmt.Sprintf("%s of %s, the share on this separate return.", part, money(whole))
}

func joinSentences(a, b string) string {
	if a == "" {
		return b
	}
	return a + " " + b
}

var sumLabels = map[string]string{
	"income.householdWages": "Household employee wages not on a W-2", "income.tipsNotOnW2": "Tip income not on a W-2",
	"income.medicaidWaiver": "Medicaid waiver payments", "income.otherEarned": "Other earned income",
	"income.combatPay": "Nontaxable combat pay", "income.stateRefund": "Taxable state and local income tax refunds",
	"income.alimonyReceived": "Alimony received", "income.form1099KExcluded": "Form 1099-K amounts not taxed",
	"adjustments.line12":              "Business expenses of reservists, performing artists and fee-basis officials",
	"adjustments.movingArmedForces":   "Moving expenses for members of the Armed Forces",
	"adjustments.studentLoanInterest": "Student loan interest paid",
	"capitalGains.shortTermCarryover": "Short-term capital loss carryover", "capitalGains.longTermCarryover": "Long-term capital loss carryover",
	"itemized.medical": "Medical and dental expenses", "itemized.stateLocalIncomeTax": "State and local income taxes",
	"itemized.salesTax": "General sales taxes", "itemized.realEstateTax": "State and local real estate taxes",
	"itemized.personalPropertyTax": "Personal property taxes", "itemized.otherTaxes": "Other taxes",
	"itemized.pointsNotOn1098": "Points not on a Form 1098", "itemized.investmentInterest": "Investment interest",
	"itemized.casualty": "Casualty and theft losses from a declared disaster", "itemized.gamblingLosses": "Gambling losses",
	"charity.cash50": "Cash gifts to charity", "charity.noncash50": "Gifts of items", "charity.capGain50": "Gifts of stock held over a year",
	"charity.cash30": "Cash gifts to other charities", "charity.noncash30": "Gifts of items to other charities",
	"charity.capGain20": "Gifts of stock to other charities", "charity.carry30": "Gifts to other charities carried over",
	"charity.carryCapGain20": "Gifts of stock to other charities carried over",
	"charity.notForLine12f":  "Cash gifts to donor-advised funds", "charity.carryCash60": "Cash gifts carried over",
	"charity.carryNoncash50": "Gifts of items carried over", "charity.carryCapGain30": "Gifts of stock carried over",
	"payments.estimated": "Estimated tax payments", "payments.otherWithholding": "Federal income tax withheld on other forms",
	"payments.appliedToNextYear": "Refund applied to next year's estimated tax",
}

func sumFamily(name string) string {
	switch {
	case strings.HasPrefix(name, "payments.estimated"), strings.HasPrefix(name, "payments.otherWithholding"):
		return FamilyPaid
	case strings.HasPrefix(name, "income.householdWages"), strings.HasPrefix(name, "income.tipsNotOnW2"),
		strings.HasPrefix(name, "income.medicaidWaiver"), strings.HasPrefix(name, "income.otherEarned"):
		return FamilyWages
	case strings.HasPrefix(name, "capitalGains."):
		return FamilySales
	}
	return FamilyOther
}

// sepNote is a note on the separate returns.
func (b *builder) sepNote(msg string) {
	for _, n := range b.sepNotes {
		if n.Message == msg {
			return
		}
	}
	b.sepNotes = append(b.sepNotes, Note{Topic: TopicJointItems, Message: msg})
}
