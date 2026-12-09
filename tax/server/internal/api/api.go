// Package api serves the SerieX Tax JSON API of household files: the files
// themselves (list, create, rename, copy, delete, download, restore,
// backups) and what is inside them (household sections, tax years, year
// sections, documents and scenarios). The store keeps the bodies; the
// validator set on the store checks them.
//
//	GET    /api/households                              [HouseholdSummary], most recently changed first
//	POST   /api/households                              {name, year, yearKind?} -> 201 HouseholdSummary
//	GET    /api/households/{hid}                        HouseholdSummary
//	PATCH  /api/households/{hid}                        {name} -> HouseholdSummary
//	DELETE /api/households/{hid}                        204 (the file with its -wal/-shm; backups are kept)
//	POST   /api/households/{hid}/copy                   {name} -> 201 HouseholdSummary
//	GET    /api/households/{hid}/download               the .sxt file (a consistent copy)
//	POST   /api/households/restore?name=                the .sxt file as the body -> 201 HouseholdSummary
//	POST   /api/households/{hid}/backups                201 Backup (manual: kept until deleted)
//	GET    /api/households/{hid}/backups                [Backup], newest first (also after the household was deleted)
//	POST   /api/households/{hid}/backups/{bid}/restore  HouseholdSummary: the backup replaces the household
//	                                                    (a safety backup is made first); the older body
//	                                                    {"mode": "new", "name": "..."} does what restore-as-new does
//	POST   /api/households/{hid}/backups/close          202: the household was closed; an "on close" backup is
//	                                                    made in the background when it changed since its newest backup
//	GET    /api/backups                                 [HouseholdBackup]: every household's backups, also of deleted
//	                                                    households, newest first
//	POST   /api/backups/{hid}/{bid}/restore-as-new      {name?} -> 201 HouseholdSummary (the default way to restore)
//	GET    /api/catalog[?year=]                         CatalogData: every document kind and section, described for the
//	                                                    screens; with a year, YearCatalog: only that year's boxes and codes
//	GET    /api/h/{hid}/sections/{name}                 Section (household level, year 0)
//	PUT    /api/h/{hid}/sections/{name}                 {rev, data} -> Section
//	GET    /api/h/{hid}/years                           [Year]
//	POST   /api/h/{hid}/years                           {year, kind} -> 201 Year
//	PATCH  /api/h/{hid}/years/{year}                    {kind?, status?} -> Year
//	DELETE /api/h/{hid}/years/{year}                    204
//	GET    /api/h/{hid}/y/{year}                        YearBundle
//	GET    /api/h/{hid}/y/{year}/sections/{name}        Section
//	PUT    /api/h/{hid}/y/{year}/sections/{name}        {rev, data} -> Section
//	GET    /api/h/{hid}/y/{year}/documents              [Document] in sort order
//	POST   /api/h/{hid}/y/{year}/documents              {kind, label, owner, data} -> 201 Document
//	GET    /api/h/{hid}/y/{year}/documents/{did}        Document
//	PUT    /api/h/{hid}/y/{year}/documents/{did}        {rev, label?, owner?, sort?, data} -> Document
//	DELETE /api/h/{hid}/y/{year}/documents/{did}        204
//	GET    /api/h/{hid}/y/{year}/scenarios              [Scenario] in sort order
//	POST   /api/h/{hid}/y/{year}/scenarios              {name, data} -> 201 Scenario
//	GET    /api/h/{hid}/y/{year}/scenarios/{sid}        Scenario
//	PUT    /api/h/{hid}/y/{year}/scenarios/{sid}        {rev, name?, sort?, data} -> Scenario
//	DELETE /api/h/{hid}/y/{year}/scenarios/{sid}        204
//
// A save whose rev is not the stored one gets 409 {"code": "conflict",
// "field": "rev"}; a body the validator refuses gets 400 {"code": "invalid",
// "field": <path inside the body>}: an unknown section name has the field
// "name", an unknown document kind "kind", a document owner the kind does not
// allow "owner" (main.go sets internal/model's validator on the store). Backup
// reasons are "daily" and "on close" (automatic, the newest 14 kept), "manual"
// and "before restore".
package api

import (
	"seriextax/internal/httpx"
	"seriextax/internal/store"
)

// Register adds the household routes.
func Register(rt *httpx.Router, mgr *store.Manager) {
	registerStrategyTools(rt)
	f := &files{mgr: mgr}
	rt.Handle("GET", "/api/households", f.list)
	rt.Handle("POST", "/api/households", f.create)
	rt.Handle("GET", "/api/households/{hid}", f.get)
	rt.Handle("PATCH", "/api/households/{hid}", f.rename)
	rt.Handle("DELETE", "/api/households/{hid}", f.delete)
	rt.Handle("POST", "/api/households/{hid}/copy", f.copy)
	rt.Handle("GET", "/api/households/{hid}/download", f.download)
	rt.Upload("POST", "/api/households/restore", f.restore)
	rt.Handle("POST", "/api/households/{hid}/backups", f.backUp)
	rt.Handle("GET", "/api/households/{hid}/backups", f.backups)
	rt.Handle("POST", "/api/households/{hid}/backups/{bid}/restore", f.restoreBackup)
	rt.Handle("POST", "/api/households/{hid}/backups/close", f.closed)
	rt.Handle("GET", "/api/backups", f.allBackups)
	rt.Handle("POST", "/api/backups/{hid}/{bid}/restore-as-new", f.restoreAsNew)
	rt.Handle("GET", "/api/catalog", catalog)

	rt.H("GET", "/sections/{name}", getSection)
	rt.H("PUT", "/sections/{name}", putSection)
	rt.H("GET", "/years", listYears)
	rt.H("POST", "/years", addYear)
	rt.H("PATCH", "/years/{y}", updateYear)
	rt.H("DELETE", "/years/{y}", deleteYear)

	rt.Y("GET", "", getBundle)
	rt.Y("GET", "/sections/{name}", getSection)
	rt.Y("PUT", "/sections/{name}", putSection)
	rt.Y("GET", "/documents", listDocuments)
	rt.Y("POST", "/documents", addDocument)
	rt.Y("GET", "/documents/{did}", getDocument)
	rt.Y("PUT", "/documents/{did}", updateDocument)
	rt.Y("DELETE", "/documents/{did}", deleteDocument)
	rt.Y("GET", "/scenarios", listScenarios)
	rt.Y("POST", "/scenarios", addScenario)
	rt.Y("GET", "/scenarios/{sid}", getScenario)
	rt.Y("PUT", "/scenarios/{sid}", updateScenario)
	rt.Y("DELETE", "/scenarios/{sid}", deleteScenario)
	rt.Y("POST", "/history/restore", restoreHistory)
}
