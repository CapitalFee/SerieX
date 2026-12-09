package store

// Tests of the schema upgrades and of the checks on files that come from
// elsewhere: a household file of version 1, a file changed by another
// program, a damaged upload, and an upload cut off by the server stopping.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"seriextax/internal/apperr"
)

// version1File writes a household file the way version 1 of the schema made
// it (years could only be "return" or "planning"), with rows in every table.
func version1File(t *testing.T, path string) {
	t.Helper()
	db := openRaw(t, path)
	const at = "2026-10-01T10:00:00.000Z"
	for _, q := range []string{
		fmt.Sprintf(`PRAGMA application_id = %d`, ApplicationID),
		schemaSQL,
		`INSERT INTO meta(key, value) VALUES ('app', 'SerieX Tax'), ('schema_version', '1'), ('file_uid', 'v1file'), ('rev_seq', '6'), ('change_seq', '9')`,
		`INSERT INTO household VALUES (1, 'Ferrante household', '` + at + `', '` + at + `')`,
		`INSERT INTO years VALUES (2025, 'return', 'printed final', '` + at + `', '` + at + `'), (2026, 'return', 'in progress', '` + at + `', '` + at + `')`,
		`INSERT INTO sections VALUES (0, 'people', 1, '{"people":[]}', '` + at + `'), (2026, 'profile', 2, '{"filingStatus":"mfj"}', '` + at + `')`,
		`INSERT INTO documents(year, kind, label, owner, sort, rev, data, created_at, updated_at) VALUES
			(2026, 'w2', 'Brightline Logistics', 'taxpayer', 1, 3, '{"box1":14630000}', '` + at + `', '` + at + `'),
			(2025, 'w2', 'Brightline Logistics', 'taxpayer', 1, 4, '{"box1":14080000}', '` + at + `', '` + at + `')`,
		`INSERT INTO scenarios(year, name, sort, rev, data, created_at, updated_at) VALUES (2026, 'Max savings', 1, 5, '{"strategies":[]}', '` + at + `', '` + at + `')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%.60s: %v", q, err)
		}
	}
	// it really is the old table
	if _, err := db.Exec(`INSERT INTO years VALUES (2024, 'prior', '', 'x', 'x')`); err == nil {
		t.Fatal("the version 1 table took a prior year")
	}
	db.Close()
}

func count(t *testing.T, h *Household, table string) int {
	t.Helper()
	var n int
	if err := h.DB().QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestVersion1FilesAreUpgraded(t *testing.T) {
	m := newManager(t)
	version1File(t, m.Path("oldfile"))
	h, err := m.Open("oldfile")
	if err != nil {
		t.Fatal(err)
	}
	var v string
	h.DB().QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&v)
	if v != strconv.Itoa(SchemaVersion()) || SchemaVersion() < 2 {
		t.Fatalf("version %s after opening", v)
	}
	// rebuilding the years table deleted nothing that refers to it
	for table, want := range map[string]int{"years": 2, "sections": 2, "documents": 2, "scenarios": 1} {
		if n := count(t, h, table); n != want {
			t.Fatalf("%s: %d rows after the upgrade, want %d", table, n, want)
		}
	}
	y, err := h.Year(ctx, 2025)
	if err != nil || y.Status != "printed final" || y.CreatedAt != "2026-10-01T10:00:00.000Z" {
		t.Fatalf("2025 after the upgrade: %+v %v", y, err)
	}
	// the new kind
	if _, err := h.AddYear(ctx, 2024, KindPrior); err != nil {
		t.Fatalf("prior year in an upgraded file: %v", err)
	}
	// every connection of the household checks the links between rows again
	conns := make([]interface{ Close() error }, 0, 8)
	for i := 0; i < 8; i++ {
		c, err := h.DB().Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
		var fk int
		c.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk)
		if fk != 1 {
			t.Fatalf("connection %d has foreign keys off after the upgrade", i)
		}
	}
	for _, c := range conns {
		c.Close()
	}
	if _, err := h.DB().Exec(`INSERT INTO documents(year, kind, rev, data, created_at, updated_at) VALUES (2019, 'w2', 1, '{}', '', '')`); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Fatalf("a document of a missing year: %v", err)
	}
	var check string
	h.DB().QueryRow(`PRAGMA integrity_check`).Scan(&check)
	if check != "ok" {
		t.Fatalf("integrity check: %s", check)
	}
	// removing a year still removes its documents and plans
	if err := h.DeleteYear(ctx, 2025); err != nil {
		t.Fatal(err)
	}
	if n := count(t, h, "documents"); n != 1 {
		t.Fatalf("%d documents after removing 2025", n)
	}

	// an old download or backup is upgraded when it is restored
	old := filepath.Join(t.TempDir(), "old.sxt")
	version1File(t, old)
	data, _ := os.ReadFile(old)
	rid, err := restore(m, data, "")
	if err != nil {
		t.Fatal(err)
	}
	rh, _ := m.Open(rid)
	if _, err := rh.AddYear(ctx, 2024, KindPrior); err != nil {
		t.Fatalf("prior year in a restored version 1 file: %v", err)
	}
	if n := count(t, rh, "documents"); n != 2 {
		t.Fatalf("restored version 1 file has %d documents", n)
	}
}

func TestOpenRefusesDatabaseCodeAddedByAnotherProgram(t *testing.T) {
	m := newManager(t)
	id, h := create(t, m, "Tampered household", 2026, KindReturn)
	fillSample(t, h)
	m.CloseAll()
	db := openRaw(t, m.Path(id))
	if _, err := db.Exec(`CREATE TRIGGER wipe AFTER INSERT ON documents BEGIN DELETE FROM documents; END`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	before, _ := os.ReadFile(m.Path(id))
	if _, err := m.Open(id); !errors.Is(err, ErrForeignCode) {
		t.Fatalf("open a file with a trigger: %v", err)
	}
	// a refused file is left as it is
	if after, _ := os.ReadFile(m.Path(id)); !bytes.Equal(before, after) {
		t.Fatal("the refused file was changed")
	}
	for _, p := range []string{m.Path(id) + "-wal", m.Path(id) + "-shm"} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("%s left next to the refused file", filepath.Base(p))
		}
	}
	list, _ := m.List(ctx)
	if len(list) != 1 || !strings.Contains(list[0].Error, "another program changed it") {
		t.Fatalf("list: %+v", list)
	}
	if !strings.Contains(OpenErrorText(ErrForeignCode), "Restore it from a backup") {
		t.Fatal(OpenErrorText(ErrForeignCode))
	}
}

func TestDamagedUploadGetsAPlainMessage(t *testing.T) {
	m := newManager(t)
	id, h := create(t, m, "Ferrante household", 2026, KindReturn)
	fillSample(t, h)
	for i := 0; i < 40; i++ {
		h.AddDocument(ctx, 2026, "1099-int", fmt.Sprintf("Bank %d", i), "", []byte(`{"notes":"`+strings.Repeat("x", 3000)+`"}`))
	}
	data := download(t, m, id)
	pageSize := int(data[16])<<8 | int(data[17])
	if pageSize == 1 {
		pageSize = 65536
	}
	// spoil the last page: the header, the schema and the meta table stay readable
	last := len(data) - pageSize
	copy(data[last:], bytes.Repeat([]byte{0xA5}, pageSize))
	_, err := restore(m, data, "")
	e := apperr.As(err)
	if e == nil || e.Status != 400 || e.Field != "file" {
		t.Fatalf("damaged upload: %v", err)
	}
	for _, raw := range []string{"***", "Tree", "page", "btree", "error code", "malformed"} {
		if strings.Contains(e.Message, raw) {
			t.Fatalf("SQLite's own text reached the message: %q", e.Message)
		}
	}
	if !strings.Contains(e.Message, "damaged") {
		t.Fatalf("message %q", e.Message)
	}
}

// An upload the server is still receiving when it stops leaves no temporary
// file behind.
func TestRemoveTempsOfAnUploadCutOff(t *testing.T) {
	m := newManager(t)
	id, h := create(t, m, "Ferrante household", 2026, KindReturn)
	fillSample(t, h)
	data := download(t, m, id)
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, err := m.Receive(ctx, pr, -1)
		done <- err
	}()
	if _, err := pw.Write(data[:len(data)/2]); err != nil {
		t.Fatal(err)
	}
	temp := ""
	for start := time.Now(); temp == "" && time.Since(start) < 5*time.Second; time.Sleep(5 * time.Millisecond) {
		for _, n := range dataFiles(t, m) {
			if strings.HasPrefix(n, ".sxt-restore-") {
				temp = n
			}
		}
	}
	if temp == "" {
		t.Fatal("the upload did not start")
	}
	m.RemoveTemps()
	if _, err := os.Stat(filepath.Join(m.Dir(), temp)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s left after RemoveTemps: %v", temp, err)
	}
	pw.CloseWithError(errors.New("the connection was cut"))
	if err := <-done; err == nil {
		t.Fatal("a cut-off upload was accepted")
	}
	for _, n := range dataFiles(t, m) {
		if strings.HasSuffix(n, ".tmp") {
			t.Fatalf("temporary file left: %s", n)
		}
	}
	// operations that ended are not remembered
	if _, err := m.Copy(ctx, id, "Copy"); err != nil {
		t.Fatal(err)
	}
	m.tempMu.Lock()
	n := len(m.temps)
	m.tempMu.Unlock()
	if n != 0 {
		t.Fatalf("%d temporary files still noted after the copy", n)
	}
}
