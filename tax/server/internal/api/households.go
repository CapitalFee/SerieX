package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"seriextax/internal/apperr"
	"seriextax/internal/appinfo"
	"seriextax/internal/httpx"
	"seriextax/internal/identity"
	"seriextax/internal/store"
)

// files serves the household file routes (/api/households...).
type files struct {
	mgr *store.Manager
}

// summary opens household id and describes it.
func (f *files) summary(r *http.Request, id string) (store.Summary, error) {
	h, err := f.mgr.Open(id)
	if err != nil {
		return store.Summary{}, httpx.OpenError(err)
	}
	s, err := h.Summary(r.Context())
	if errors.Is(err, fs.ErrNotExist) {
		return store.Summary{}, httpx.OpenError(err)
	}
	return s, err
}

// existing checks that household id is in the data folder.
func (f *files) existing(id string) error {
	if !f.mgr.Exists(id) {
		return httpx.OpenError(fs.ErrNotExist)
	}
	return nil
}

func (f *files) list(w http.ResponseWriter, r *http.Request) error {
	list, err := f.mgr.List(r.Context())
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, list)
}

// checkYearKind checks a tax year for a new household or a new year of a
// household: one SerieX Tax supports, and a return or last year's numbers
// ("prior") only for a year whose forms the IRS has published (a later year
// can only be planned). An empty kind becomes the usual one for the year.
func checkYearKind(year int, kind *string, kindField string) error {
	if year == 0 {
		return apperr.Validation("year", "Choose the tax year (%s).", yearList())
	}
	if !appinfo.Supported(year) {
		return apperr.Validation("year", "SerieX Tax works with the tax years %s, not %d.", yearList(), year)
	}
	*kind = strings.TrimSpace(*kind)
	if *kind == "" {
		*kind = store.KindReturn
		if appinfo.PlanningOnly(year) {
			*kind = store.KindPlanning
		}
	}
	if err := store.CheckYear(year, *kind, kindField); err != nil {
		return err
	}
	if *kind != store.KindPlanning && appinfo.PlanningOnly(year) {
		return apperr.Validation(kindField, "%d can only be planned for now: the IRS has not published the %d forms and amounts yet.", year, year)
	}
	return nil
}

// yearList is "2025, 2026 or 2027".
func yearList() string {
	ys := appinfo.TaxYears()
	parts := make([]string, len(ys))
	for i, y := range ys {
		parts[i] = fmt.Sprint(y)
	}
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " or " + parts[len(parts)-1]
}

func (f *files) create(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name     string `json:"name"`
		Year     int    `json:"year"`
		YearKind string `json:"yearKind"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if _, err := store.CleanName("name", req.Name); err != nil {
		return err
	}
	if err := checkYearKind(req.Year, &req.YearKind, "yearKind"); err != nil {
		return err
	}
	id, err := f.mgr.Create(r.Context(), req.Name, req.Year, req.YearKind)
	if err != nil {
		return err
	}
	s, err := f.summary(r, id)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusCreated, s)
}

func (f *files) get(w http.ResponseWriter, r *http.Request) error {
	s, err := f.summary(r, r.PathValue("hid"))
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, s)
}

func (f *files) rename(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name *string `json:"name"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.Name == nil {
		return apperr.Validation("name", "Enter the household name.")
	}
	id := r.PathValue("hid")
	h, err := f.mgr.Open(id)
	if err != nil {
		return httpx.OpenError(err)
	}
	if err := h.Rename(r.Context(), *req.Name); err != nil {
		return err
	}
	s, err := f.summary(r, id)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, s)
}

func (f *files) delete(w http.ResponseWriter, r *http.Request) error {
	if err := f.mgr.Delete(r.PathValue("hid")); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return httpx.OpenError(err)
		}
		return err
	}
	ids, err := identity.For(f.mgr.Dir())
	if err != nil {
		return err
	}
	if err := ids.Delete(r.PathValue("hid")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (f *files) copy(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if strings.TrimSpace(req.Name) == "" {
		return apperr.Validation("name", "Enter a name for the copy.")
	}
	id, err := f.mgr.Copy(context.WithoutCancel(r.Context()), r.PathValue("hid"), req.Name)
	if err != nil {
		return err
	}
	s, err := f.summary(r, id)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusCreated, s)
}

// contentDisposition names a download, with a plain ASCII fallback for
// names that have other characters.
func contentDisposition(filename string) string {
	ascii := strings.Map(func(r rune) rune {
		switch {
		case r == '"' || r == '\\' || r == '/' || r < 0x20 || r == 0x7f:
			return '_'
		case r > 0x7e:
			return '_'
		}
		return r
	}, filename)
	v := `attachment; filename="` + ascii + `"`
	if ascii != filename {
		v += `; filename*=UTF-8''` + url.PathEscape(filename)
	}
	return v
}

func (f *files) download(w http.ResponseWriter, r *http.Request) error {
	file, name, done, err := f.mgr.DownloadCopy(r.Context(), r.PathValue("hid"))
	if err != nil {
		return err
	}
	defer done()
	st, err := file.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", contentDisposition(fmt.Sprintf("%s %s%s", name, store.Today(), store.Ext)))
	w.Header().Set("Content-Length", fmt.Sprint(st.Size()))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	// headers are sent: a failure from here on can only cut the download short
	io.Copy(w, file)
	return nil
}

// restore installs an uploaded household file as a new household. The file
// is the request body (Content-Type: application/octet-stream), or the
// "file" field of a multipart form (with an optional "name" field). ?name=
// replaces the household name stored in the file.
func (f *files) restore(w http.ResponseWriter, r *http.Request) error {
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return apperr.Validation("file", "Choose the household file to restore.")
	}
	r.Body = http.MaxBytesReader(w, r.Body, store.MaxUploadBytes+1<<20)
	name := r.URL.Query().Get("name")
	ctx := r.Context()
	var up *store.Upload
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch mt {
	case "application/json":
		return apperr.New(http.StatusUnsupportedMediaType, apperr.CodeValidation,
			"Send the household file itself as the request body (Content-Type: application/octet-stream).")
	case "multipart/form-data":
		mr, err := r.MultipartReader()
		if err != nil {
			return apperr.BadRequest("The upload could not be read. Try again.")
		}
		formName := ""
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				if up != nil {
					up.Discard()
				}
				return apperr.BadRequest("The upload could not be read. Try again.")
			}
			switch part.FormName() {
			case "file":
				if up != nil {
					up.Discard()
					part.Close()
					return apperr.Validation("file", "Send one household file at a time.")
				}
				if up, err = f.mgr.Receive(ctx, part, -1); err != nil {
					part.Close()
					return err
				}
			case "name":
				b, _ := io.ReadAll(io.LimitReader(part, 1024))
				formName = strings.TrimSpace(string(b))
			}
			part.Close()
		}
		if up == nil {
			return apperr.Validation("file", "Choose the household file to restore.")
		}
		if name == "" {
			name = formName
		}
	default:
		var err error
		if up, err = f.mgr.Receive(ctx, r.Body, r.ContentLength); err != nil {
			return err
		}
	}
	id, err := f.mgr.Install(ctx, up, name)
	if err != nil {
		return err
	}
	log.Printf("household restored from an uploaded file as %s", id)
	s, err := f.summary(r, id)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusCreated, s)
}

func (f *files) backUp(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("hid")
	if err := f.existing(id); err != nil {
		return err
	}
	// finish the backup even when the browser stops waiting
	b, err := f.mgr.BackUp(context.WithoutCancel(r.Context()), id, store.ReasonManual)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusCreated, b)
}

// backups lists the backups of a household, also of a deleted household
// whose backups are still in the backup folder.
func (f *files) backups(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("hid")
	if !f.mgr.Exists(id) && !f.mgr.HasBackups(id) {
		return httpx.OpenError(fs.ErrNotExist)
	}
	list, err := f.mgr.Backups(id)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, list)
}

// hasBody reports whether a request came with a body.
func hasBody(r *http.Request) bool {
	return r.ContentLength != 0 && r.Body != nil && r.Body != http.NoBody
}

// closed: the web client closed the household. An "on close" backup is made
// in the background when it changed since its newest backup.
func (f *files) closed(w http.ResponseWriter, r *http.Request) error {
	if err := f.mgr.HouseholdClosed(r.PathValue("hid")); err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

// allBackups lists every household's backups, also of deleted households.
func (f *files) allBackups(w http.ResponseWriter, r *http.Request) error {
	list, err := f.mgr.AllBackups(r.Context())
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusOK, list)
}

// restoreAsNew adds a backup as a new household, the default way to restore
// one: the household it was made from is not touched (it may even have been
// deleted). Optional body {"name": "..."}; without a name the new household
// is called "<name in the backup> <date of the backup>".
func (f *files) restoreAsNew(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name string `json:"name"`
	}
	if hasBody(r) {
		if err := httpx.DecodeJSON(r, &req); err != nil {
			return err
		}
	}
	return f.backupAsNew(w, r, req.Name)
}

func (f *files) backupAsNew(w http.ResponseWriter, r *http.Request, name string) error {
	id, bid := r.PathValue("hid"), r.PathValue("bid")
	if strings.TrimSpace(name) != "" {
		if _, err := store.CleanName("name", name); err != nil {
			return err
		}
	}
	// once started, finish the restore even when the browser stops waiting
	nid, err := f.mgr.RestoreBackupAsNew(context.WithoutCancel(r.Context()), id, bid, name)
	if err != nil {
		return err
	}
	log.Printf("backup %s of household %s restored as the new household %s", bid, id, nid)
	s, err := f.summary(r, nid)
	if err != nil {
		return err
	}
	return httpx.WriteJSON(w, http.StatusCreated, s)
}

// restoreBackup puts a backup in place of the household (no body, or
// {"mode": "replace"}): 200 with the household. The older body {"mode":
// "new", "name": "..."} does what restore-as-new does (201).
func (f *files) restoreBackup(w http.ResponseWriter, r *http.Request) error {
	id, bid := r.PathValue("hid"), r.PathValue("bid")
	var req struct {
		Mode string `json:"mode"`
		Name string `json:"name"`
	}
	if hasBody(r) {
		if err := httpx.DecodeJSON(r, &req); err != nil {
			return err
		}
	}
	switch req.Mode {
	case "", "replace":
		if err := f.existing(id); err != nil {
			return err
		}
		// once started, finish the restore even when the browser stops waiting
		if err := f.mgr.RestoreBackup(context.WithoutCancel(r.Context()), id, bid); err != nil {
			return err
		}
		log.Printf("household %s restored from its backup %s", id, bid)
		s, err := f.summary(r, id)
		if err != nil {
			return err
		}
		return httpx.WriteJSON(w, http.StatusOK, s)
	case "new":
		return f.backupAsNew(w, r, req.Name)
	}
	return apperr.Validation("mode", "Choose whether to restore the backup in place of the household (\"replace\") or as a new household (\"new\").")
}
