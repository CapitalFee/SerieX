package calc

import (
	"fmt"
	"strings"
	"time"
)

// Form 8283, Noncash Charitable Contributions, Section A: needed when the
// return itemizes and the gifts of property deducted are over $500. Each
// gift is a row (four per copy of the form, more copies as needed): the
// donee, the description, the dates, how the item was acquired, its cost,
// its fair market value and how the value was found. Items over $5,000, or
// similar items (NoncashGift.Group) that add up to over $5,000 (other than
// publicly traded securities and vehicles the charity sold), need Section
// B and a qualified appraisal, which are not filled; a note says so. The deduction itself is figured on Schedule A from
// Itemized.Charity; the rows describe it.
func init() { register(SlotAfterReturn, "f8283", form8283) }

func form8283(r *ret) error {
	if _, err := r.payForms(); err != nil {
		return err
	}
	gifts := r.in.PaymentForms.NoncashGifts
	ch := r.in.Itemized.Charity
	property := dollars(ch.Noncash50.Cents + ch.CapGain50.Cents + ch.Noncash30.Cents + ch.CapGain20.Cents)
	var described int64
	for _, g := range gifts {
		described += g.Value.Cents
	}
	if property <= 500 && dollars(described) <= 500 {
		return nil
	}
	// This module fills Form 8283, so the core's note that it doesn't is
	// dropped.
	notes := r.notes[:0]
	for _, n := range r.notes {
		if n.Form == "f8283" && n.Kind == NoteReview {
			continue
		}
		notes = append(notes, n)
	}
	r.notes = notes
	if !r.itemizing {
		return nil // gifts of property count only when itemizing
	}
	if dollars(described) != property {
		r.note(NoteReview, "f8283", "", fmt.Sprintf("The gifts of property described for Form 8283 total %s, but Schedule A counts %s of them. Check the gifts in Details.", payMoney(dollars(described)), payMoney(property)))
	}
	if len(gifts) == 0 {
		r.note(NoteReview, "f8283", "", fmt.Sprintf("Your gifts of property total %s, so Form 8283 is needed: describe each item in Details.", payMoney(property)))
	}
	// Similar items count together for the $5,000 test, across every
	// charity (Instructions for Form 8283, Similar Items of Property).
	groups, names := map[string]int64{}, map[string]string{}
	for _, g := range gifts {
		if k := giftGroup(g); k != "" {
			groups[k] += g.Value.Cents
			if names[k] == "" {
				names[k] = strings.TrimSpace(g.Group)
			}
		}
	}
	var sectionA []NoncashGift
	for _, g := range gifts {
		value, group := g.Value.Cents, giftGroup(g)
		if group != "" {
			value = groups[group]
		}
		if dollars(value) > 5000 && !g.PubliclyTraded && !(g.Vehicle && g.SoldByCharity) {
			msg := fmt.Sprintf("%q is worth over $5,000: it needs Form 8283 Section B and a qualified appraisal, which SerieX doesn't fill. Get the appraisal and complete Section B by hand.", g.Description)
			if value != g.Value.Cents {
				msg = fmt.Sprintf("The gifts of %s add up to %s, over $5,000: together they need Form 8283 Section B and a qualified appraisal, which SerieX doesn't fill. Get the appraisal and complete Section B by hand.", names[group], payMoney(dollars(value)))
			}
			r.note(NoteUnsupported, "f8283", "", msg)
			continue
		}
		sectionA = append(sectionA, g)
	}
	ref := "Form 8283 (Rev. December 2025), Section A, line 1"
	if r.year > 2026 {
		ref = fmt.Sprintf("Form 8283 (Rev. December 2025), used for %d planning, Section A, line 1", r.year)
	}
	copies := (len(sectionA) + 3) / 4
	if copies == 0 {
		copies = 1
	}
	for c := 0; c < copies; c++ {
		f := r.formCopy("f8283", c, "")
		r.attach(f)
		for i := 0; i < 4 && 4*c+i < len(sectionA); i++ {
			g := sectionA[4*c+i]
			row := fmt.Sprintf("1.row%c.", 'A'+i)
			donee := g.Donee
			if g.DoneeAddress != "" {
				donee += ", " + g.DoneeAddress
			}
			r.text(f, row+"a", donee)
			r.check(f, row+"b.vehicle", g.Vehicle)
			if g.Vehicle {
				r.text(f, row+"b.vin", strings.ToUpper(strings.TrimSpace(g.VIN)))
			}
			r.text(f, row+"c", g.Description)
			r.text(f, row+"d", usDate(g.Date))
			r.text(f, row+"e", acquiredText(g.Acquired))
			r.text(f, row+"f", g.HowAcquired)
			if g.Cost.Cents != 0 {
				r.put(f, row+"g", dollars(g.Cost.Cents), ex("Donor's cost or adjusted basis", "What the item cost you, or its adjusted basis.", ref+", column (g)", in(g.Description, g.Cost)))
			}
			r.put(f, row+"h", dollars(g.Value.Cents), ex("Fair market value", "What the item was worth on the day it was given: the amount deducted.", ref+", column (h)", in(g.Description, g.Value)))
			r.text(f, row+"i", g.Method)
		}
	}
	return nil
}

// giftGroup is the key of a gift's group of similar items; publicly traded
// securities and vehicles the charity sold stay in Section A at any value.
func giftGroup(g NoncashGift) string {
	if g.PubliclyTraded || (g.Vehicle && g.SoldByCharity) {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(g.Group))
}

// acquiredText writes the date an item was acquired as the form asks,
// month and year ("03/2019"), or "Various".
func acquiredText(s string) string {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "various") {
		return "Various"
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t.Format("01/2006")
	}
	if t, err := time.Parse("2006-01", s); err == nil {
		return t.Format("01/2006")
	}
	return s
}
