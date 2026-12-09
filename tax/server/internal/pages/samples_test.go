package pages

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"
)

// The sample documents follow the Ferrante household of the SerieX Tax design: a joint 2026 return
// from Portland, Oregon, planned on Nov 1, 2026.

var sampleTime = time.Date(2026, 11, 1, 9, 30, 0, 0, time.FixedZone("PDT", -7*3600))

const notTaxAdvice = "SerieX Tax helps you prepare and check your own federal return. It is not tax advice. " +
	"Amounts follow the IRS publications listed in the sources, checked Nov 1, 2026."

// commas formats whole dollars with thousands separators.
func commas(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		return "-" + s
	}
	return s
}

// money formats cents as "$1,234.56", and a loss in parentheses: "(1,234.56)".
func money(cents int64) string {
	if cents < 0 {
		return fmt.Sprintf("(%s.%02d)", commas(-cents/100), -cents%100)
	}
	return fmt.Sprintf("$%s.%02d", commas(cents/100), cents%100)
}

// readMeFirst is page 1 of "Your copy" (design 9.5).
func readMeFirst(marks bool) *Document {
	o := Options{
		Title:       "Ferrante household 2026 return - your copy",
		Subject:     "Read me first: how to sign, attach and mail the 2026 return",
		Keywords:    "SerieX Tax, 2026, Form 1040",
		Created:     sampleTime,
		HeaderLeft:  "Ferrante household · 2026 return",
		HeaderRight: "Your copy · draft of Nov 1, 2026",
		FooterNote:  notTaxAdvice,
	}
	if marks {
		o.Stamp = "DRAFT — NOT FOR FILING"
		o.MarginNote = "Your copy · don’t mail"
	}
	d := New(o)
	d.Heading(1, "Read me first")
	d.Callout(Owe, "This page is not an IRS form: don’t mail it.",
		T("It tells you how to sign, attach and mail your 2026 return. Keep it with your copy."))
	d.Numbered(
		Item{B("Check every page."), T(" You are responsible for the return you file.")},
		Item{B("Sign and date Form 1040, page 2, in ink."), T(" Both of you sign.")},
		Item{B("Attach to the front of page 1:"), T(" Copy B of the W-2s from Brightline Logistics and Lakeview " +
			"School District, and the 1099-R page of the Meridian statement (federal tax was withheld from it).")},
		Item{B("Keep the pages in this order:"), T(" Form 1040, Schedule 1, Schedule B, Schedule D, Schedule 8812, " +
			"Form 8889.")},
		Item{B("Mail them"), T(" to the address for Oregon in “Where Do You File?” of the 2026 Form 1040 instructions:\n" +
			"Department of the Treasury\nInternal Revenue Service\nOgden, UT 84201-0002\n"),
			T("Address from the 2025 instructions, page 125; check it again when the 2026 instructions are published. " +
				"The address differs when a payment is enclosed.")},
		Item{B("File by Apr 15, 2027."), T(" Your refund of $1,668 comes by direct deposit to the account ending 1234.")},
	)
	d.Paragraph(T("SerieX doesn’t file electronically: to file online, copy these numbers into a filing service. " +
		"Your state return is separate."))
	d.Heading(3, "In this file")
	d.Bullets(Items(
		"Page 1: this page.",
		"Pages 2 to 11: the forms you mail, in the same order, each marked “Your copy · don’t mail”.",
		"Pages 12 and 13: the filled IRS worksheets.",
		"Page 14: the summary of every amount, with where it came from.",
	)...)
	d.Heading(3, "Your 2026 return at a glance")
	d.KeyValues(KeyValues{ValueAlign: Right, Leaders: true, Rows: []KeyValue{
		{Key: "Total tax (Form 1040, line 24a)", Value: "$30,932"},
		{Key: "Paid during the year (line 33)", Value: "$32,600"},
		{Key: "Refund (line 34)", Value: "$1,668", Bold: true, Line: true},
	}})
	return d
}

// sale is one lot of a brokerage statement.
type sale struct {
	desc, acquired, sold string
	proceeds, cost       int64 // cents
	long                 bool
}

var funds = []string{
	"Total stock market index fund",
	"International stock index fund, dividends reinvested",
	"Short-term Treasury fund",
	"Vanguard Total Bond Market Index Fund Admiral Shares, automatic dividend reinvestment lot",
	"Apple Inc. common stock",
	"Emerging markets fund",
	"Real estate index fund",
	"Clean energy exchange-traded fund",
}

// sales makes n deterministic sale lots.
func sales(n int) []sale {
	r := rand.New(rand.NewPCG(2026, 11))
	var out []sale
	for i := range n {
		bought := time.Date(2019+r.IntN(7), time.Month(1+r.IntN(12)), 1+r.IntN(28), 0, 0, 0, 0, time.UTC)
		sold := time.Date(2026, time.Month(1+r.IntN(10)), 1+r.IntN(28), 0, 0, 0, 0, time.UTC)
		if !bought.Before(sold) {
			bought = sold.AddDate(0, -3, 0)
		}
		cost := int64(50_000 + r.IntN(1_500_000))
		proceeds := cost * int64(700+r.IntN(600)) / 1000
		out = append(out, sale{
			desc:     funds[i%len(funds)],
			acquired: bought.Format("01/02/2006"),
			sold:     sold.Format("01/02/2006"),
			proceeds: proceeds, cost: cost,
			long: sold.Sub(bought) > 365*24*time.Hour,
		})
	}
	return out
}

// salesStatement is a supporting statement listing every sale: a table over three pages.
func salesStatement(lots []sale) *Document {
	d := New(Options{
		Title:       "Ferrante household 2026 - statement of sales",
		Subject:     "Sales of investments in 2026, from the Meridian 1099-B",
		Created:     sampleTime,
		HeaderLeft:  "Harold and Maria Ferrante · 2026 Form 1040",
		HeaderRight: "Statement 1 · Form 8949 sales",
		FooterNote:  notTaxAdvice,
	})
	d.Heading(2, "Statement 1: sales of investments in 2026")
	d.Paragraph(T("Every sale on the Meridian Brokerage 1099-B, with the cost the broker reported. Form 8949 and " +
		"Schedule D carry the totals."))
	t := Table{
		Caption: "Sales reported on Form 1099-B",
		Columns: []Column{
			{Header: "Investment", Flex: 1},
			{Header: "Bought", Width: 56},
			{Header: "Sold", Width: 56},
			{Header: "Proceeds", Width: 70, Align: Right},
			{Header: "Cost", Width: 70, Align: Right},
			{Header: "Gain or (loss)", Width: 72, Align: Right},
			{Header: "Term", Width: 34, Align: Center},
		},
	}
	var proceeds, cost int64
	for _, s := range lots {
		term := "Short"
		if s.long {
			term = "Long"
		}
		t.Rows = append(t.Rows, R(s.desc, s.acquired, s.sold, money(s.proceeds), money(s.cost),
			money(s.proceeds-s.cost), term))
		proceeds += s.proceeds
		cost += s.cost
	}
	t.Total = []string{fmt.Sprintf("Total of %d sales", len(lots)), "", "", money(proceeds), money(cost),
		money(proceeds - cost), ""}
	d.Table(t)
	d.Small(T("Source: Meridian Brokerage, 2026 Form 1099-B, received Feb 12, 2027. Amounts are in dollars and cents, " +
		"as the broker reported them."))
	return d
}

// todo is the dated check list of the planning report (design 9.7, page 1).
var todo = []CheckItem{
	{Lead: "Before Nov 6:", Text: "Ask Brightline payroll to add $3,625 to each of Harold’s last 4 paychecks " +
		"(401(k), before tax). 5 days left."},
	{Lead: "By Dec 31:", Text: "Sell investments with about $11,922 of losses. Don’t buy the same funds back " +
		"within 30 days before or after the sale, in any account. 60 days left."},
	{Lead: "Jan 15, 2027:", Text: "No estimated payment needed."},
	{Lead: "Early February:", Text: "Replace Harold’s estimate with his real W-2."},
	{Lead: "By Apr 15, 2027:", Text: "Put $3,750 into the health savings account, then file the 2026 return. " +
		"165 days left."},
	{Lead: "Done Oct 28:", Text: "Answered the questions about Maria’s IRA payout.", Done: true},
}

func checklistDoc() *Document {
	d := New(Options{Title: "Ferrante household - what to do and when", Created: sampleTime,
		HeaderLeft: "Ferrante household · 2026 tax plan", HeaderRight: "Max savings", FooterNote: notTaxAdvice})
	d.Heading(2, "What to do and when")
	d.Paragraph(T("From your chosen plan, Max savings. Days left are counted from Nov 1, 2026."))
	d.Checklist(todo...)
	return d
}

// incomeChart is "Where your income sits" (design 8.4) on a taxable income scale.
func incomeChart() BarChart {
	return BarChart{
		Title: "Where your income sits · 2026 · joint return",
		Bars: []Bar{
			{Label: "10%  $0 to $24,800", Start: 0, Value: 24_800, Track: 24_800, Text: "full"},
			{Label: "12%  $24,800 to $100,800", Start: 24_800, Value: 100_800, Track: 100_800, Text: "full"},
			{Label: "22%  $100,800 to $211,400", Start: 100_800, Value: 187_222, Track: 211_400,
				Text: "you are here", Tone: Plan},
			{Label: "24%  $211,400 to $403,550", Start: 211_400, Track: 403_550,
				Text: "starts $24,178 above your regular income"},
		},
		Markers: []Marker{
			{Value: 98_900, Label: "0% on gains ends: $98,900"},
			{Value: 187_222, Label: "Regular income $187,222"},
			{Value: 207_350, Label: "Taxable income $207,350"},
		},
		Ticks: []Tick{{0, "$0"}, {100_000, "$100,000"}, {200_000, "$200,000"}, {300_000, "$300,000"},
			{400_000, "$400,000"}},
		Max: 420_000,
		Note: "Regular taxable income of $187,222 fills the brackets; $20,128 of dividends and gains sits on top " +
			"at 15%. Dividends and gains pay 0% only up to $98,900 of taxable income, so yours pay 15%.",
	}
}

func savingsChart() BarChart {
	return BarChart{
		Title: "How each step saves",
		Bars: []Bar{
			{Label: "Put more into Harold’s 401(k)", Value: 3_190, Text: "$3,190", Tone: Plan},
			{Label: "Sell investments that lost value", Value: 1_998, Text: "$1,998", Tone: Plan},
			{Label: "Fill up the health savings account", Value: 825, Text: "$825", Tone: Plan},
		},
		Note: "Each step’s saving is measured on top of the steps above it, so they add up to $6,013.",
	}
}

func chartDoc() *Document {
	d := New(Options{Title: "Ferrante household - charts", Created: sampleTime,
		HeaderLeft: "Ferrante household · 2026 tax plan", HeaderRight: "Max savings", FooterNote: notTaxAdvice})
	d.Heading(2, "Where your income sits")
	d.BarChart(incomeChart())
	d.BarChart(savingsChart())
	return d
}

// amountSummary is the summary of every amount with its sources (design 9.3, "Your copy").
func amountSummary() *Document {
	d := New(Options{Title: "Ferrante household 2026 - every amount and its source", Created: sampleTime,
		HeaderLeft: "Ferrante household · 2026 return", HeaderRight: "Your copy", FooterNote: notTaxAdvice,
		MarginNote: "Your copy · don’t mail"})
	d.Heading(2, "Every amount on your return, and where it came from")
	d.Small(T("Forms use whole dollars. SerieX adds the cents first and rounds only the total, as the IRS " +
		"instructions allow."))
	rows := [][4]string{
		{"1a", "Wages", "214,880", "Harold · Brightline Logistics W-2 box 1 ($152,000, an estimate from his Oct 23 pay stub) + Maria · Lakeview School District W-2 box 1 ($62,880)"},
		{"1z", "Total wages", "214,880", "Line 1a; lines 1b to 1h are empty"},
		{"2a", "Tax-exempt interest", "0", "No 1099-INT box 8"},
		{"2b", "Taxable interest", "2,950", "Meridian 1099-INT box 1 ($2,143.88) + box 3 ($806.12)"},
		{"3a", "Qualified dividends", "11,206", "Meridian 1099-DIV box 1b"},
		{"3b", "Ordinary dividends", "12,848", "Meridian 1099-DIV box 1a"},
		{"4a", "IRA distributions", "8,000", "Meridian 1099-R box 1 (Maria)"},
		{"4b", "IRA, taxable part", "8,000", "Meridian 1099-R box 2a is not determined; you answered that Maria never put after-tax money into an IRA, so all of it is taxable"},
		{"7a", "Capital gain or (loss)", "8,922", "Schedule D line 16"},
		{"8", "Additional income", "0", "Schedule 1 line 10"},
		{"9", "Total income", "247,600", "Lines 1z + 2b + 3b + 4b + 5b + 6b + 7a + 8"},
		{"10", "Adjustments to income", "6,350", "Schedule 1 line 26: health savings account $5,050 (Form 8889) + educator expenses $300 + ..."},
		{"11a", "Adjusted gross income", "241,250", "Line 9 minus line 10"},
		{"12e", "Standard deduction", "32,200", "Married filing jointly, 2026 (Revenue Procedure 2025-32)"},
		{"12f", "Cash gifts to charity", "1,700", "Details: gifts to charity, cash only"},
		{"14", "Total deductions", "33,900", "Lines 12e + 12f + 13a + 13b"},
		{"15", "Taxable income", "207,350", "Line 11b minus line 14"},
		{"16", "Tax", "33,632", "Qualified Dividends and Capital Gain Tax Worksheet: regular rates on $187,222 = $30,612.84; 15% on $20,128 = $3,019.20"},
		{"19", "Child tax credit and credit for other dependents", "2,700", "Schedule 8812: $2,200 for Sofia + $500 for Leo"},
		{"22", "Tax after credits", "30,932", "Line 18 minus line 21"},
		{"24a", "Total tax", "30,932", "Line 22 + line 23; Schedule 2 is empty"},
		{"25a", "Federal tax withheld, W-2s", "31,800", "Brightline W-2 box 2 ($24,300) + Lakeview W-2 box 2 ($7,500)"},
		{"25b", "Federal tax withheld, 1099s", "800", "Meridian 1099-R box 4"},
		{"25d", "Total withheld", "32,600", "Lines 25a + 25b + 25c"},
		{"33", "Total payments", "32,600", "Line 25d; no estimated payments"},
		{"34", "Refund", "1,668", "Line 33 minus line 24c"},
		{"35a", "Refunded to you", "1,668", "Direct deposit to the account ending 1234"},
	}
	t := Table{Caption: "Form 1040", Columns: []Column{
		{Header: "Line", Width: 34},
		{Header: "What it is", Flex: 2},
		{Header: "Amount", Width: 60, Align: Right},
		{Header: "Where it came from", Flex: 3.2},
	}}
	for _, r := range rows {
		t.Rows = append(t.Rows, R(r[0], r[1], r[2], r[3]))
	}
	d.Table(t)
	d.Table(Table{Caption: "Schedule B, Part I: interest", Columns: t.Columns, Rows: []Row{
		R("1", "Meridian Brokerage", "2,143", "1099-INT box 1"),
		R("1", "U.S. savings bonds and Treasury (Meridian)", "806", "1099-INT box 3"),
		R("2", "Total interest", "2,950", "Line 1 total, rounded once"),
	}})
	return d
}

// planningReport is the eight-section planning report (design 9.7).
func planningReport(stamp bool) *Document {
	o := Options{
		Title:       "Ferrante household 2026 tax plan - Max savings - PLAN",
		Subject:     "Planning report: what to do and when, and what it saves",
		Created:     sampleTime,
		HeaderLeft:  "Ferrante household · 2026 tax plan",
		HeaderRight: "Max savings ★ · Nov 1, 2026",
		FooterNote:  notTaxAdvice,
	}
	if stamp {
		o.Stamp = "PLAN · NOT FOR FILING · Max savings"
		o.StampColor = PlanPurple
	}
	d := New(o)
	d.Heading(1, "Your 2026 tax plan: Max savings")
	d.Small(T("Made Nov 1, 2026 from your return as it is today. Harold’s W-2 is still an estimate, so these " +
		"numbers are “so far”."))

	d.Heading(2, "1. At a glance")
	d.Tiles(
		Tile{Label: "Your 2026 tax", Value: "$24,919", Detail: "$6,013 less than your return ($30,932)", Tone: Plan},
		Tile{Label: "At filing", Value: "Refund $4,491", Detail: "$2,823 more than your return’s refund of $1,668",
			Tone: Refund},
		Tile{Label: "Cash needed", Value: "$3,750", Detail: "by Apr 15, 2027, for the health savings account",
			Tone: Owe},
	)
	d.Paragraph(B("Take-home pay: $11,310 less in 2026,"), T(" because $14,500 more of Harold’s pay goes into his "+
		"401(k) before tax. The refund grows less than the tax falls: Harold’s last 4 paychecks withhold about "+
		"$3,190 less, so that part reaches you in pay."))
	d.Heading(3, "What to do and when")
	d.Checklist(todo...)

	d.Heading(2, "2. Each step explained")
	steps := []struct {
		title, what, why string
		kv               []KeyValue
		watch            []string
		rule             string
	}{
		{
			title: "Put more into Harold’s 401(k) · saves $3,190",
			what:  "More of Harold’s pay goes into his workplace retirement plan before tax, through payroll.",
			why:   "Each extra dollar comes off his wages on line 1a, where it would be taxed at 22%.",
			kv: []KeyValue{
				{Key: "Extra before tax for 2026", Value: "$14,500"},
				{Key: "Room left", Value: "$14,500", Note: "$24,500 limit − $10,000 already put in"},
				{Key: "Each extra dollar saves", Value: "22 cents"},
				{Key: "Take-home pay", Value: "−$11,310", Note: "$2,828 from each of the last 4 paychecks; state tax not counted"},
				{Key: "Cash needed", Value: "none"},
			},
			watch: []string{
				"His $11,250 catch-up (ages 60 to 63) must go in as Roth money, because his 2025 Social Security " +
					"wages from Brightline ($158,400) were over $150,000. Roth money doesn’t lower 2026 tax.",
				"Money in the plan usually can’t come out before age 59½ without an extra 10% tax.",
			},
			rule: "Rules and sources: 2026 limits from IRS Notice 2025-67; catch-up rules from Internal Revenue Code " +
				"section 414(v). Checked Nov 1, 2026.",
		},
		{
			title: "Sell investments that lost value · saves $1,998",
			what:  "Sell the lots below before Dec 31 to take $11,922 of losses this year.",
			why:   "The losses cancel your $8,922 of gains and take $3,000 off other income; nothing carries to 2027.",
			kv: []KeyValue{
				{Key: "Losses taken", Value: "$11,922", Note: "of $18,400 available"},
				{Key: "Gains cancelled", Value: "$8,922"},
				{Key: "Off other income", Value: "$3,000", Note: "the yearly limit on a joint return"},
				{Key: "Cash needed", Value: "none"},
			},
			watch: []string{"The 30-day rule: buying the same or nearly the same investment 30 days before or after, " +
				"in any account (an IRA or your spouse’s too), cancels the loss."},
			rule: "Rules and sources: Publication 550 (2025), wash sales; Schedule D instructions (2025).",
		},
		{
			title: "Fill up the health savings account · saves $825",
			what:  "Put the $3,750 of room left into the health savings account directly, by Apr 15, 2027.",
			why:   "It is deducted on Schedule 1 line 13, even though you don’t itemize.",
			kv: []KeyValue{
				{Key: "Amount", Value: "$3,750", Note: "$8,750 family limit + $1,000 catch-up − $6,000 already in"},
				{Key: "Cash needed", Value: "$3,750", Note: "by Apr 15, 2027"},
			},
			watch: []string{"Through Maria’s payroll it would also save about $287 of Social Security and Medicare tax."},
			rule:  "Rules and sources: Revenue Procedure 2025-19 (2026 limits); Form 8889 instructions (2025).",
		},
	}
	for _, s := range steps {
		d.Heading(3, s.title)
		d.Paragraph(B("What: "), T(s.what), B(" Why it helps you: "), T(s.why))
		d.KeyValues(KeyValues{Rows: s.kv, ValueAlign: Right})
		d.Bullets(Items(s.watch...)...)
		d.Small(T(s.rule))
	}

	d.Heading(2, "3. Investments to sell")
	d.Small(T("Tax effect only. This isn’t advice about which investments to buy or sell."))
	d.Table(Table{
		Columns: []Column{
			{Header: "Investment", Flex: 1},
			{Header: "Bought", Width: 66},
			{Header: "Value now", Width: 66, Align: Right},
			{Header: "Cost", Width: 66, Align: Right},
			{Header: "Loss", Width: 66, Align: Right},
			{Header: "Term", Width: 40, Align: Center},
		},
		Rows: []Row{
			R("International stock index fund", "Mar 14, 2022", "$7,850.20", "$10,912.45", "(3,062.25)", "Long"),
			R("Emerging markets fund", "Jan 5, 2022", "$5,124.00", "$7,980.00", "(2,856.00)", "Long"),
			R("Clean energy exchange-traded fund", "Aug 2, 2021", "$1,710.95", "$4,140.10", "(2,429.15)", "Long"),
			R("Biotech fund", "Feb 20, 2026", "$3,402.60", "$5,201.35", "(1,798.75)", "Short"),
			R("Real estate index fund", "Jun 11, 2025", "$4,069.00", "$5,844.85", "(1,775.85)", "Long"),
		},
		Total: []string{"Total", "", "$22,156.75", "$34,078.75", "(11,922.00)", ""},
	})

	d.Heading(2, "4. Plans compared")
	d.Table(Table{
		Columns: []Column{
			{Header: "", Flex: 1.4},
			{Header: "Your return", Flex: 1, Align: Right},
			{Header: "Max savings ★", Flex: 1, Align: Right},
			{Header: "Suggested", Flex: 1, Align: Right},
			{Header: "Roth idea", Flex: 1, Align: Right},
		},
		Rows: []Row{
			R("At filing", "Refund $1,668", "Refund $4,491", "Refund $4,491", "Refund $91"),
			R("Your 2026 tax", "$30,932", "$24,919", "$24,052 (best)", "$29,319"),
			R("Take-home pay in 2026", "—", "−$11,310", "−$14,383", "−$11,310"),
			R("Cash needed", "—", "$3,750 by Apr 15", "$3,750 by Apr 15", "$3,750 by Apr 15"),
			R("1a  Wages", "214,880", "200,380", "196,440", "200,380"),
			R("4b  IRA, taxable part", "8,000", "8,000", "8,000", "28,000"),
			R("7a  Capital gain or (loss)", "8,922", "(3,000)", "(3,000)", "(3,000)"),
			R("11a  Adjusted gross income", "241,250", "211,078", "207,138", "231,078"),
			R("15  Taxable income", "207,350", "177,178", "173,238", "197,178"),
			R("24a  Total tax", "30,932", "24,919", "24,052", "29,319"),
			R("34  Refund", "1,668", "4,491", "4,491", "91"),
		},
	})
	d.Small(T("“Best” is the lowest total tax this year. A Roth conversion can pay off in later years, which this " +
		"table can’t show."))

	d.Heading(2, "5. This year and next")
	d.Table(Table{
		Columns: []Column{
			{Header: "", Flex: 1.6},
			{Header: "2026", Flex: 1, Align: Right},
			{Header: "2027 (est.)", Flex: 1, Align: Right},
			{Header: "Both years", Flex: 1, Align: Right},
		},
		Rows: []Row{
			R("Deduction used", "itemized $34,995", "standard $33,200", ""),
			R("Total tax without these moves", "$24,919", "$30,371", "$55,290"),
			R("Total tax with these moves", "$24,678", "$30,745", "$55,423"),
		},
		Total: []string{"Difference", "−$241", "+$374", "+$133"},
	})
	d.BarChart(BarChart{
		Title: "Deductions each year, with the moves",
		Bars: []Bar{
			{Label: "2026 itemized", Value: 34_995, Text: "$34,995 · used", Tone: Plan},
			{Label: "2026 standard + cash gifts", Value: 34_200, Text: "$34,200"},
			{Label: "2027 standard (est.)", Value: 33_200, Text: "$33,200 · used", Tone: Plan},
		},
		Note: "2027 assumes the same income, investments and gifts as 2026, and Harold’s 401(k) back at $10,000.",
	})

	d.Heading(2, "6. Where your income sits")
	d.BarChart(incomeChart())
	d.Heading(3, "Thresholds near you")
	d.KeyValues(KeyValues{ValueAlign: Right, Rows: []KeyValue{
		{Key: "3.8% tax on investment income", Value: "$8,750 away", Note: "starts at adjusted gross income over $250,000"},
		{Key: "0.9% extra Medicare tax", Value: "$21,120 away", Note: "after Medicare wages over $250,000"},
		{Key: "Roth IRA contributions shrink", Value: "$750 away", Note: "from $242,000 of income"},
		{Key: "Child tax credit shrinks", Value: "$158,750 away", Note: "over $400,000 of income"},
	}})

	d.Heading(2, "7. What this plan leaves out")
	d.Bullets(Items(
		"State taxes: Oregon tax is not figured. Lower federal income usually lowers state tax too.",
		"Medicare premiums two years later: income in 2026 sets 2028 premiums for anyone on Medicare by then.",
		"Investment risk: selling and buying back after 31 days means being out of the market for a month.",
		"Law changes after Nov 1, 2026.",
		"Items not covered in this version: rental income (Schedule E), farm income, foreign income and "+
			"the premium tax credit.",
		"Open findings: Harold’s W-2 is an estimate; one question about Maria’s IRA payout is still open.",
	)...)

	d.Heading(2, "8. Assumptions, estimates and sources")
	d.KeyValues(KeyValues{Rows: []KeyValue{
		{Key: "Filing status", Value: "Married filing jointly"},
		{Key: "Harold’s wages", Value: "Estimate from his Oct 23 pay stub, projected to Dec 31"},
		{Key: "2027 amounts", Value: "SerieX estimates (est.) until the IRS publishes them"},
		{Key: "Tax tables", Value: "2026 amounts are final"},
	}})
	d.Small(T("Sources: Revenue Procedure 2025-32 (2026 brackets, standard deduction); Notice 2025-67 (2026 " +
		"retirement limits); Revenue Procedure 2025-19 (2026 health savings account limits); 2026 draft Form 1040 " +
		"and 2025 Form 1040 instructions; https://www.irs.gov/pub/irs-drop/rp-25-32.pdf. All checked Nov 1, 2026."))
	d.Callout(Neutral, "Not tax advice", T(notTaxAdvice+" A report saved before the plan changes keeps its date’s "+
		"numbers."))
	return d
}

// correctedFigures is the page for a reopened filed year (design 9.6).
func correctedFigures() *Document {
	d := New(Options{Title: "Ferrante household 2026 - corrected figures", Created: sampleTime,
		HeaderLeft: "Ferrante household · 2026 return", HeaderRight: "Corrected figures · Apr 20, 2027",
		FooterNote: notTaxAdvice})
	d.Heading(1, "Corrected figures, not an IRS form")
	d.Paragraph(T("You filed on Apr 10, 2027. Maria’s W-2 was corrected afterwards (a W-2c from Lakeview School " +
		"District). These lines change:"))
	d.Table(Table{
		Columns: []Column{
			{Header: "Line", Width: 36},
			{Header: "What it is", Flex: 1},
			{Header: "As filed", Width: 70, Align: Right},
			{Header: "Corrected", Width: 70, Align: Right},
			{Header: "Change", Width: 70, Align: Right},
		},
		Rows: []Row{
			R("1a", "Wages", "214,880", "215,080", "+200"),
			R("11a", "Adjusted gross income", "241,250", "241,450", "+200"),
			R("15", "Taxable income", "207,350", "207,550", "+200"),
			R("16", "Tax", "33,632", "33,676", "+44"),
			R("25a", "Federal tax withheld, W-2s", "31,800", "31,888", "+88"),
			R("34", "Refund", "1,668", "1,712", "+44"),
		},
	})
	d.Callout(Owe, "SerieX can’t make Form 1040-X yet.", T("Use these figures with the IRS form or a tax "+
		"professional. The return you filed is kept as it was."))
	return d
}

// standIn is the page printed in a draft for a form the IRS hasn't posted for the year (design 9.1).
func standIn() *Document {
	d := New(Options{Title: "Ferrante household 2027 plan - Schedule D figures", Created: sampleTime,
		HeaderLeft: "Ferrante household · 2027 planning copy", HeaderRight: "Stand-in page",
		FooterNote: notTaxAdvice, Stamp: "DRAFT — NOT FOR FILING"})
	d.Heading(1, "Not an IRS form: Schedule D figures for checking")
	d.Paragraph(T("The IRS hasn’t posted a 2027 Schedule D yet (checked Nov 1, 2026). These are the lines SerieX " +
		"figured, with the 2026 line numbers. A final copy waits for the real form."))
	d.Table(Table{
		Columns: []Column{{Header: "Line", Width: 36}, {Header: "What it is", Flex: 1},
			{Header: "Amount", Width: 80, Align: Right}},
		Rows: []Row{
			R("1a", "Short-term totals reported on 1099-B with basis reported, no adjustments", "(1,798)"),
			R("7", "Net short-term capital gain or (loss)", "(1,798)"),
			R("8a", "Long-term totals reported on 1099-B with basis reported, no adjustments", "(1,202)"),
			R("15", "Net long-term capital gain or (loss)", "(1,202)"),
			R("16", "Total", "(3,000)"),
			R("21", "Loss allowed this year", "(3,000)"),
		},
	})
	return d
}

// dependentsStatement lists dependents beyond the four Form 1040 has room for (design 9.1).
func dependentsStatement() *Document {
	d := New(Options{Title: "Ferrante household 2026 - dependents statement", Created: sampleTime,
		HeaderLeft: "Harold and Maria Ferrante", HeaderRight: "Statement 2 · Form 1040, Dependents",
		FooterNote: "Attach this statement behind the last schedule."})
	d.Heading(2, "Statement 2: Form 1040, Dependents (continued)")
	d.Paragraph(T("Form 1040 has room for four dependents. The others are:"))
	d.Table(Table{
		Columns: []Column{
			{Header: "First name", Flex: 1}, {Header: "Last name", Flex: 1},
			{Header: "Social Security number", Width: 120}, {Header: "Relationship", Flex: 1},
			{Header: "Child tax credit", Width: 64, Align: Center}, {Header: "Credit for other dependents", Width: 84, Align: Center},
		},
		Rows: []Row{
			R("Lucia", "Ferrante", "___-__-____", "Daughter", "x", ""),
			R("Marco", "Ferrante", "___-__-____", "Son", "x", ""),
			R("Rosa", "Bianchi", "___-__-____", "Mother", "", "x"),
		},
	})
	d.Small(T("Social Security numbers are written by hand on the printed copy."))
	return d
}

// joined is the plain text of every span, for comparing with extracted text.
func joined(items ...Item) string {
	var b strings.Builder
	for _, it := range items {
		for _, s := range it {
			b.WriteString(s.Text)
		}
		b.WriteString(" ")
	}
	return b.String()
}
