// Command formtool helps add a new IRS form revision to SerieX Tax, for example when the IRS
// releases the 2026 final forms that replace the drafts. From the tax/server folder:
//
//  1. Save the new blank PDF as internal/forms/irs/<revision>/<form>.pdf (revision "2026" for a
//     2026 final form, "2026dft" for a draft).
//  2. Write a starter field map next to it. Keys of the older revision are carried over where a
//     field clearly matches (same name and place, or the same tooltip); every other key is a
//     suggestion that starts with "?":
//     go run ./cmd/formtool starter -form f1040 -revision 2026 -from f1040/2026dft \
//     -o internal/forms/irs/2026/f1040.tsv internal/forms/irs/2026/f1040.pdf
//  3. Make a check copy, look at every page, and fix the keys in the map, removing every "?":
//     go run ./cmd/formtool keys -map internal/forms/irs/2026/f1040.tsv -o f1040-keys.pdf internal/forms/irs/2026/f1040.pdf
//  4. Check the map against its PDF, then run the forms package tests (go test ./internal/forms/):
//     go run ./cmd/formtool check -map internal/forms/irs/2026/f1040.tsv internal/forms/irs/2026/f1040.pdf
//
// Commands:
//
//	fields [-json] FILE.pdf     list every field of a PDF form with its tooltip
//	starter [options] FILE.pdf  write a starter field map (see formtool starter -h)
//	keys -map MAP -o OUT FILE   write a copy of FILE where every box shows its own key
//	check -map MAP FILE.pdf     list every difference between a field map and its PDF
//	catalog [-year 2026]        list the embedded revisions, or the ones a tax year uses
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"seriextax/internal/forms"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "fields":
		err = fieldsCmd(args)
	case "starter":
		err = starterCmd(args)
	case "keys":
		err = keysCmd(args)
	case "check":
		err = checkCmd(args)
	case "catalog":
		err = catalogCmd(args)
	case "-h", "-help", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "formtool: unknown command %q\n", cmd)
		usage()
		os.Exit(2)
	}
	if err != nil {
		var p problems
		if !errors.As(err, &p) {
			fmt.Fprintln(os.Stderr, "formtool:", err)
		}
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `Usage: formtool <command> [options]

  fields [-json] FILE.pdf     list every field of a PDF form with its tooltip
  starter [options] FILE.pdf  write a starter field map for a new blank form
  keys -map MAP -o OUT FILE   write a copy of FILE where every box shows its own key
  check -map MAP FILE.pdf     list every difference between a field map and its PDF
  catalog [-year 2026]        list the embedded revisions, or the ones a tax year uses

Run "formtool <command> -h" for the options of a command.
`)
}

// problems is returned when a check found problems it has already printed.
type problems int

func (p problems) Error() string { return strconv.Itoa(int(p)) + " problems" }

func readPDF(fs *flag.FlagSet) ([]byte, string, error) {
	if fs.NArg() != 1 {
		return nil, "", errors.New("give exactly one PDF file")
	}
	name := fs.Arg(0)
	b, err := os.ReadFile(name)
	return b, name, err
}

func readMap(path string) (*forms.Revision, error) {
	if path == "" {
		return nil, errors.New("-map is required")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r, err := forms.ParseMap(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return r, nil
}

func fieldsCmd(args []string) error {
	fs := flag.NewFlagSet("fields", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "print JSON instead of a table")
	fs.Parse(args)
	pdf, _, err := readPDF(fs)
	if err != nil {
		return err
	}
	fields, err := forms.ListFields(context.Background(), pdf)
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(fields)
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "PAGE\tTYPE\tNAME\tRECT\tMAX\tFLAGS\tTOOLTIP")
	for _, f := range fields {
		var flags []string
		if f.Comb {
			flags = append(flags, "comb")
		}
		if f.Multiline {
			flags = append(flags, "multiline")
		}
		if f.ReadOnly {
			flags = append(flags, "read-only")
		}
		if f.Align == 1 {
			flags = append(flags, "center")
		} else if f.Align == 2 {
			flags = append(flags, "right")
		}
		if f.On != "" {
			flags = append(flags, "on="+f.On)
		}
		if f.CombMargin > 0 {
			flags = append(flags, fmt.Sprintf("margin=%g", f.CombMargin))
		}
		maxLen := ""
		if f.MaxLen > 0 {
			maxLen = strconv.Itoa(f.MaxLen)
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%g %g %g %g\t%s\t%s\t%s\n", f.Page, f.Type, f.Name, f.Rect[0], f.Rect[1], f.Rect[2], f.Rect[3],
			maxLen, strings.Join(flags, ","), f.Tooltip)
	}
	return w.Flush()
}

func starterCmd(args []string) error {
	fs := flag.NewFlagSet("starter", flag.ExitOnError)
	form := fs.String("form", "", "form id, the IRS file stem (f1040, f1040sd, f8949...); required")
	revision := fs.String("revision", "", `revision folder: "2026" for a final 2026 form, "2026dft" for a draft; required`)
	status := fs.String("status", "", `"final" or "draft" (default: draft when the revision ends in "dft")`)
	year := fs.Int("year", 0, "tax year the form edition is for (default: the first 4 digits of -revision)")
	years := fs.String("years", "", "tax years the revision is used for, separated by spaces (default: -year)")
	cover := fs.Int("cover", -1, "number of IRS cover sheet pages before the form (default: 1 for drafts, else 0)")
	title := fs.String("title", "", "form title (default: the form's own title from forms.Known)")
	source := fs.String("source", "", "address the PDF was published at")
	created := fs.String("created", "", `"Created" date printed in the form footer, e.g. 12/1/26`)
	from := fs.String("from", "", "embedded revision to carry keys over from, as form/revision (e.g. f1040/2026dft)")
	fromMap := fs.String("from-map", "", "field map file to carry keys over from (instead of -from)")
	fromPDF := fs.String("from-pdf", "", "the blank PDF of -from-map, for comparing tooltips")
	out := fs.String("o", "", "write the map to this file (default: standard output)")
	fs.Parse(args)
	pdf, _, err := readPDF(fs)
	if err != nil {
		return err
	}
	if *form == "" || *revision == "" {
		return errors.New("-form and -revision are required")
	}
	hdr := forms.Revision{Form: *form, Revision: *revision, Status: *status, TaxYear: *year, Title: *title, Source: *source, Created: *created, CoverPages: *cover}
	if hdr.Status == "" {
		hdr.Status = forms.StatusFinal
		if strings.HasSuffix(*revision, "dft") {
			hdr.Status = forms.StatusDraft
		}
	}
	if hdr.TaxYear == 0 {
		if len(*revision) < 4 {
			return errors.New("give -year")
		}
		if hdr.TaxYear, err = strconv.Atoi((*revision)[:4]); err != nil {
			return errors.New("give -year")
		}
	}
	for _, y := range strings.Fields(*years) {
		n, err := strconv.Atoi(y)
		if err != nil {
			return fmt.Errorf("-years: %v", err)
		}
		hdr.Years = append(hdr.Years, n)
	}
	if hdr.CoverPages < 0 {
		hdr.CoverPages = 0
		if hdr.Status == forms.StatusDraft {
			hdr.CoverPages = 1
		}
	}
	if hdr.Title == "" {
		info, ok := forms.Info(*form)
		if !ok {
			return fmt.Errorf("unknown form %q: add it to forms.knownForms first, or give -title", *form)
		}
		hdr.Title = info.Title
	}
	var old *forms.Revision
	var oldPDF []byte
	switch {
	case *from != "" && *fromMap != "":
		return errors.New("give -from or -from-map, not both")
	case *from != "":
		revs, err := forms.Revisions()
		if err != nil {
			return err
		}
		for _, r := range revs {
			if r.ID() == *from {
				old, oldPDF = r, r.PDF()
			}
		}
		if old == nil {
			return fmt.Errorf("no embedded revision %s (formtool catalog lists them)", *from)
		}
	case *fromMap != "":
		if old, err = readMap(*fromMap); err != nil {
			return err
		}
		if *fromPDF != "" {
			if oldPDF, err = os.ReadFile(*fromPDF); err != nil {
				return err
			}
		}
	}
	r, rep, err := forms.StarterMap(context.Background(), pdf, hdr, old, oldPDF)
	if err != nil {
		return err
	}
	var w io.Writer = os.Stdout
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	if err := r.WriteMap(w); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "%d fields: %d keys carried over, %d carried over to check, %d new suggestions, %d push buttons left empty\n",
		len(r.Fields), rep.Carried, rep.Review, rep.New, rep.Ignored)
	for _, m := range rep.Messages {
		fmt.Fprintln(os.Stderr, "  "+m)
	}
	if len(rep.Dropped) > 0 {
		fmt.Fprintf(os.Stderr, "keys of the older map with no field in the new form: %s\n", strings.Join(rep.Dropped, " "))
	}
	if n := len(r.Unreviewed()); n > 0 {
		fmt.Fprintf(os.Stderr, "%d keys start with \"?\": check them (formtool keys) and edit the map before it can be used\n", n)
	}
	return nil
}

func keysCmd(args []string) error {
	fs := flag.NewFlagSet("keys", flag.ExitOnError)
	mapPath := fs.String("map", "", "field map file; required")
	out := fs.String("o", "", "output PDF; required")
	fs.Parse(args)
	pdf, _, err := readPDF(fs)
	if err != nil {
		return err
	}
	r, err := readMap(*mapPath)
	if err != nil {
		return err
	}
	if *out == "" {
		return errors.New("-o is required")
	}
	b, err := forms.KeyCopy(context.Background(), r, pdf)
	if err != nil {
		return err
	}
	return os.WriteFile(*out, b, 0o644)
}

func checkCmd(args []string) error {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	mapPath := fs.String("map", "", "field map file; required")
	fs.Parse(args)
	pdf, name, err := readPDF(fs)
	if err != nil {
		return err
	}
	r, err := readMap(*mapPath)
	if err != nil {
		return err
	}
	list, err := forms.CheckMap(context.Background(), r, pdf)
	if err != nil {
		return err
	}
	for _, p := range list {
		fmt.Println(p)
	}
	if len(list) > 0 {
		fmt.Fprintf(os.Stderr, "%s: %d problems\n", *mapPath, len(list))
		return problems(len(list))
	}
	fmt.Printf("%s matches %s: %d rows\n", *mapPath, name, len(r.Fields))
	return nil
}

func catalogCmd(args []string) error {
	fs := flag.NewFlagSet("catalog", flag.ExitOnError)
	year := fs.Int("year", 0, "show which revision each form uses for this tax year")
	fs.Parse(args)
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	defer w.Flush()
	if *year != 0 {
		entries, err := forms.ForYear(*year)
		if err != nil {
			return err
		}
		fmt.Fprintln(w, "FORM\tTITLE\tREVISION\tSTATUS")
		for _, e := range entries {
			if e.Missing != "" {
				fmt.Fprintf(w, "%s\t%s\t-\t%s\n", e.ID, e.Title, e.Missing)
				continue
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", e.ID, e.Title, e.Revision, e.Status)
		}
		return nil
	}
	revs, err := forms.Revisions()
	if err != nil {
		return err
	}
	fmt.Fprintln(w, "ID\tSTATUS\tYEARS\tPAGES\tFIELDS\tCREATED\tSOURCE")
	for _, r := range revs {
		years := make([]string, len(r.Years))
		for i, y := range r.Years {
			years[i] = strconv.Itoa(y)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\t%s\t%s\n", r.ID(), r.Status, strings.Join(years, " "), r.Pages, len(r.Fields), r.Created, r.Source)
	}
	return nil
}
