package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"seriextax/internal/apperr"
	"seriextax/internal/engine"
	"seriextax/internal/httpx"
	"seriextax/internal/identity"
	"seriextax/internal/printing"
)

// Print and file, owned by track B9 printing (CONTRACT-2.md section 6; the
// work is done by internal/printing). The planning report's handler body
// belongs to track B9b.
//
// Identity numbers arrive only in the body of POST /print/save and go only on
// the pages of the PDF it answers: they are never logged, never written into
// the household file, and never repeated in an error.

// printers holds the printer of each engine: one per store, made from its
// data folder on first use.
var printers struct {
	sync.Mutex
	m map[*engine.Engine]*printing.Printer
}

// printer returns the printer of the routes' engine.
func (r *engineRoutes) printer() (*printing.Printer, error) {
	printers.Lock()
	defer printers.Unlock()
	if p := printers.m[r.e]; p != nil {
		return p, nil
	}
	ids, err := identity.For(r.mgr.Dir())
	if err != nil {
		return nil, err
	}
	p := printing.New(r.e, ids)
	if printers.m == nil {
		printers.m = map[*engine.Engine]*printing.Printer{}
	}
	printers.m[r.e] = p
	return p, nil
}

// planQuery reads ?plan= (0 when absent).
func planQuery(c *httpx.Ctx) (int64, error) {
	s := c.Q("plan")
	if s == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.Validation("plan", "%q is not a valid plan number.", s)
	}
	return id, nil
}

// GET /api/h/{hid}/y/{year}/print/package?what=&plan= -> PrintPackage
func (r *engineRoutes) printPackage(c *httpx.Ctx) error {
	plan, err := planQuery(c)
	if err != nil {
		return err
	}
	p, err := r.printer()
	if err != nil {
		return err
	}
	pk, err := p.Package(c.Context(), c.H, c.Year, c.Q("what"), plan)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(pk)
}

// POST /api/h/{hid}/y/{year}/print/save SaveRequest -> application/pdf
func (r *engineRoutes) printSave(c *httpx.Ctx) error {
	var req engine.SaveRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	p, err := r.printer()
	if err != nil {
		return err
	}
	f, err := p.Save(c.Context(), c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return writeFile(c.W, f, false)
}

// POST /api/h/{hid}/y/{year}/print/preview SaveRequest -> application/pdf
func (r *engineRoutes) printPreview(c *httpx.Ctx) error {
	var req engine.SaveRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	p, err := r.printer()
	if err != nil {
		return err
	}
	f, err := p.Preview(c.Context(), c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return writeFile(c.W, f, true)
}

// GET /api/h/{hid}/y/{year}/print/copies -> [SavedCopy]
func (r *engineRoutes) printCopies(c *httpx.Ctx) error {
	p, err := r.printer()
	if err != nil {
		return err
	}
	cs, err := p.Copies(c.Context(), c.H, c.Year)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(cs)
}

// POST /api/h/{hid}/y/{year}/print/filed FiledRequest -> Year
func (r *engineRoutes) markFiled(c *httpx.Ctx) error {
	var req engine.FiledRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	p, err := r.printer()
	if err != nil {
		return err
	}
	y, err := p.MarkFiled(c.Context(), c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(y)
}

// POST /api/h/{hid}/y/{year}/print/reopen ReopenRequest -> Year
func (r *engineRoutes) reopenYear(c *httpx.Ctx) error {
	var req engine.ReopenRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	p, err := r.printer()
	if err != nil {
		return err
	}
	y, err := p.Reopen(c.Context(), c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return c.JSON(y)
}

// POST /api/h/{hid}/y/{year}/print/report ReportRequest -> application/pdf
func (r *engineRoutes) planningReport(c *httpx.Ctx) error {
	var req engine.ReportRequest
	if err := c.Decode(&req); err != nil {
		return err
	}
	p, err := r.printer()
	if err != nil {
		return err
	}
	f, err := p.Report(c.Context(), c.H, c.Year, req)
	if err != nil {
		return engineError(err)
	}
	return writeFile(c.W, f, false)
}

// GET /api/h/{hid}/identity -> RememberedIdentity
func (r *engineRoutes) rememberedIdentity(c *httpx.Ctx) error {
	p, err := r.printer()
	if err != nil {
		return err
	}
	v, err := p.Remembered(c.Context(), c.H)
	if err != nil {
		return err
	}
	return c.JSON(v)
}

// DELETE /api/h/{hid}/identity -> 204
func (r *engineRoutes) forgetIdentity(c *httpx.Ctx) error {
	p, err := r.printer()
	if err != nil {
		return err
	}
	if err := p.Forget(c.H); err != nil {
		return err
	}
	return c.NoContent()
}

// writeFile answers with a PDF: a download named as final-ux 9.3 says, or
// shown in place (inline) for the preview's page pictures. X-SerieX-Pages
// gives its pages; X-SerieX-Identity is "1" when it prints identity numbers,
// so the saved message can say to keep it somewhere safe.
func writeFile(w http.ResponseWriter, f *printing.File, inline bool) error {
	h := w.Header()
	h.Set("Content-Type", "application/pdf")
	h.Set("Content-Length", strconv.Itoa(len(f.PDF)))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-SerieX-Pages", strconv.Itoa(f.Pages))
	h.Set("Access-Control-Expose-Headers", "Content-Disposition, X-SerieX-Pages, X-SerieX-Identity")
	if f.Identity {
		h.Set("X-SerieX-Identity", "1")
	}
	kind := "attachment"
	if inline {
		kind = "inline"
	}
	h.Set("Content-Disposition", pdfDisposition(kind, f.Name))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(f.PDF) // headers are sent; a disconnected reader needs no second answer
	return nil
}

// pdfDisposition names the file for every browser: a plain ASCII name, and
// the full name in UTF-8 (RFC 6266 and RFC 5987); kind is "attachment" for a
// download or "inline" for the preview.
func pdfDisposition(kind, name string) string {
	var ascii strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20 || r == 0x7f || r == '"' || r == '\\':
		case r < 0x80:
			ascii.WriteRune(r)
		default:
			ascii.WriteRune('_')
		}
	}
	return kind + `; filename="` + ascii.String() + `"; filename*=UTF-8''` + extValue(name)
}

// extValue percent-encodes a value for filename* (RFC 5987): everything but
// the attr-chars.
func extValue(s string) string {
	const attr = "!#$&+-.^_`|~"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', strings.IndexByte(attr, c) >= 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// refuseFiled refuses a change to a tax year that is marked as filed: the
// year is read-only until it is reopened in Print and file (final-ux 3.8).
// Plans, finding decisions and the planning details stay open. The write
// handlers of content.go call it first (see the printing track's report for
// the exact lines); section is the section written, "" for a document.
func refuseFiled(c *httpx.Ctx, section string) error {
	return printing.RefuseFiled(c.Context(), c.H, c.Year, section)
}
