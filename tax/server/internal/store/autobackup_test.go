package store

// Tests of the automatic backups, the list of every household's backups and
// the restore of a backup while other windows keep saving. They use real
// household files and a backup clock the tests move from day to day.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// stamp is the time part of the id of a backup made at t.
func stamp(t time.Time) string { return t.UTC().Format(backupStamp) }

// backupHolds reports whether a backup file holds a document with this label.
func backupHolds(t *testing.T, path, label string) bool {
	t.Helper()
	return backupLabels(t, path)[label]
}

// backupLabels returns the labels of the documents inside a backup file.
func backupLabels(t *testing.T, path string) map[string]bool {
	t.Helper()
	db, err := openPlain(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT label FROM documents`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var l string
		rows.Scan(&l)
		out[l] = true
	}
	return out
}

func TestDailyBackups(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	clock := &testClock{t: time.Date(2026, 11, 2, 9, 0, 0, 0, time.Local)}
	m := newAutoManager(t, dir, clock)
	id, err := m.Create(ctx, "Daily household", 2026, KindReturn)
	if err != nil {
		t.Fatal(err)
	}
	h, _ := m.Open(id)
	m.waitBackground()
	if got := reasons(t, m, id); len(got) != 0 {
		t.Fatalf("creating a household made backups: %v", got)
	}

	// the first change of the day makes the daily backup, with that change in it
	if _, err := h.AddDocument(ctx, 2026, "w2", "First change", "taxpayer", nil); err != nil {
		t.Fatal(err)
	}
	m.waitBackground()
	list, _ := m.Backups(id)
	if len(list) != 1 || list[0].Reason != ReasonDaily || list[0].ID != stamp(time.Date(2026, 11, 2, 9, 0, 0, 0, time.Local))+"-daily" {
		t.Fatalf("after the first change: %+v", list)
	}
	if want := FormatTime(time.Date(2026, 11, 2, 9, 0, 0, 0, time.Local)); list[0].CreatedAt != want {
		t.Fatalf("created %s, want %s", list[0].CreatedAt, want)
	}
	if !backupHolds(t, m.backupPath(id, list[0].ID), "First change") {
		t.Fatal("the daily backup does not hold the change that started it")
	}
	wantPerm(t, m.backupPath(id, list[0].ID), 0o600)

	// more changes that day make no more daily backups
	clock.set(time.Date(2026, 11, 2, 15, 0, 0, 0, time.Local))
	for i := 0; i < 3; i++ {
		if _, err := h.AddDocument(ctx, 2026, "1099-int", fmt.Sprintf("Bank %d", i), "joint", nil); err != nil {
			t.Fatal(err)
		}
	}
	m.waitBackground()
	if got := reasons(t, m, id); len(got) != 1 {
		t.Fatalf("a second daily backup the same day: %v", got)
	}

	// the next day's first change
	clock.set(time.Date(2026, 11, 3, 8, 30, 0, 0, time.Local))
	if _, err := h.AddDocument(ctx, 2026, "1098", "Mortgage", "joint", nil); err != nil {
		t.Fatal(err)
	}
	m.waitBackground()
	list, _ = m.Backups(id)
	if len(list) != 2 || list[0].Reason != ReasonDaily || list[0].ID != stamp(time.Date(2026, 11, 3, 8, 30, 0, 0, time.Local))+"-daily" {
		t.Fatalf("next day: %+v", list)
	}
	// a day with only reads makes none
	clock.set(time.Date(2026, 11, 4, 10, 0, 0, 0, time.Local))
	if _, err := h.Bundle(ctx, 2026); err != nil {
		t.Fatal(err)
	}
	m.waitBackground()
	if got := reasons(t, m, id); len(got) != 2 {
		t.Fatalf("a day without changes made a backup: %v", got)
	}

	// after a restart the folder says whether today's backup exists
	m.Shutdown(time.Now().Add(10 * time.Second)) // nothing changed since the last backup: no "on close" backup
	m.CloseAll()
	if got := reasons(t, m, id); len(got) != 2 {
		t.Fatalf("stopping without changes made a backup: %v", got)
	}
	for restart := 0; restart < 2; restart++ {
		m2 := newAutoManager(t, dir, clock)
		h2, err := m2.Open(id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h2.AddDocument(ctx, 2026, "w2", fmt.Sprintf("After restart %d", restart), "spouse", nil); err != nil {
			t.Fatal(err)
		}
		m2.waitBackground()
		if got := reasons(t, m2, id); len(got) != 3 {
			t.Fatalf("restart %d: %v, want one daily backup for Nov 4", restart, got)
		}
		m2.SetAutoBackups(false) // no "on close" backup when this test manager stops
		m2.Shutdown(time.Now().Add(10 * time.Second))
		m2.CloseAll()
	}

	// a backup that fails is tried again on a later change, after a pause
	if !checkPerms {
		return
	}
	m3 := newAutoManager(t, dir, clock)
	h3, _ := m3.Open(id)
	clock.set(time.Date(2026, 11, 5, 9, 0, 0, 0, time.Local))
	os.Chmod(m3.BackupDir(id), 0o500)
	t.Cleanup(func() { os.Chmod(m3.BackupDir(id), 0o700) })
	if _, err := h3.AddDocument(ctx, 2026, "w2", "Disk trouble", "", nil); err != nil {
		t.Fatalf("a failing backup must not refuse the change: %v", err)
	}
	m3.waitBackground()
	os.Chmod(m3.BackupDir(id), 0o700)
	clock.set(time.Date(2026, 11, 5, 9, 5, 0, 0, time.Local))
	h3.AddDocument(ctx, 2026, "w2", "Still within the pause", "", nil)
	m3.waitBackground()
	if got := reasons(t, m3, id); len(got) != 3 {
		t.Fatalf("tried again at once: %v", got)
	}
	clock.set(time.Date(2026, 11, 5, 9, 20, 0, 0, time.Local))
	h3.AddDocument(ctx, 2026, "w2", "After the pause", "", nil)
	m3.waitBackground()
	list, _ = m3.Backups(id)
	if len(list) != 4 || list[0].ID != stamp(time.Date(2026, 11, 5, 9, 20, 0, 0, time.Local))+"-daily" {
		t.Fatalf("after the pause: %+v", list)
	}
	for _, n := range dataFiles(t, m3) {
		if strings.HasSuffix(n, ".tmp") {
			t.Fatalf("temporary file left: %s", n)
		}
	}
	entries, _ := os.ReadDir(m3.BackupDir(id))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") || strings.HasSuffix(e.Name(), "-wal") || strings.HasSuffix(e.Name(), "-shm") {
			t.Fatalf("left in the backup folder: %s", e.Name())
		}
	}
}

func TestOnCloseBackups(t *testing.T) {
	clock := &testClock{t: time.Date(2026, 11, 2, 9, 0, 0, 0, time.Local)}
	m := newAutoManager(t, filepath.Join(t.TempDir(), "data"), clock)
	id, err := m.Create(ctx, "Closing household", 2026, KindReturn)
	if err != nil {
		t.Fatal(err)
	}
	// a household never changed since it was made needs no backup when closed
	if err := m.HouseholdClosed(id); err != nil {
		t.Fatal(err)
	}
	m.waitBackground()
	if got := reasons(t, m, id); len(got) != 0 {
		t.Fatalf("closing an unchanged new household: %v", got)
	}
	h, _ := m.Open(id)
	if _, err := h.AddDocument(ctx, 2026, "w2", "Morning", "", nil); err != nil {
		t.Fatal(err)
	}
	m.waitBackground()
	// closed right after the daily backup: nothing changed since
	m.HouseholdClosed(id)
	m.waitBackground()
	if got := reasons(t, m, id); strings.Join(got, ",") != "daily" {
		t.Fatalf("closing without changes since the daily backup: %v", got)
	}
	if m.IsOpen(id) {
		t.Fatal("the automatic on-close backup left the household connection open")
	}
	// a change after the daily backup: closing backs it up, once
	clock.set(time.Date(2026, 11, 2, 11, 0, 0, 0, time.Local))
	h, err = m.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddDocument(ctx, 2026, "w2", "Late morning", "", nil); err != nil {
		t.Fatal(err)
	}
	m.waitBackground()
	m.HouseholdClosed(id)
	m.waitBackground()
	m.HouseholdClosed(id)
	m.waitBackground()
	list, _ := m.Backups(id)
	if len(list) != 2 || list[0].Reason != ReasonOnClose || !strings.HasSuffix(list[0].ID, "-on-close") {
		t.Fatalf("after closing: %+v", list)
	}
	if !backupHolds(t, m.backupPath(id, list[0].ID), "Late morning") {
		t.Fatal("the on close backup does not hold the latest change")
	}
	if m.IsOpen(id) {
		t.Fatal("the automatic on-close backup reopened the household connection")
	}
	wantErr(t, m.HouseholdClosed("missing"), 404, "not_found", "")
	wantErr(t, m.HouseholdClosed("../x"), 404, "not_found", "")

	// after a restore in place the restored data counts as changed
	clock.set(time.Date(2026, 11, 2, 12, 0, 0, 0, time.Local))
	if err := m.RestoreBackup(ctx, id, list[1].ID); err != nil {
		t.Fatal(err)
	}
	m.HouseholdClosed(id)
	m.waitBackground()
	if got := reasons(t, m, id); strings.Join(got, ",") != "on close,before restore,on close,daily" {
		t.Fatalf("after a restore and a close: %v", got)
	}
	newest, _ := m.Backups(id)
	if l := backupLabels(t, m.backupPath(id, newest[0].ID)); !l["Morning"] || l["Late morning"] {
		t.Fatalf("the backup after the restore holds %v", l)
	}

	// automatic backups off: nothing is made
	m.SetAutoBackups(false)
	h, _ = m.Open(id)
	h.AddDocument(ctx, 2026, "w2", "Afternoon", "", nil)
	m.HouseholdClosed(id)
	m.waitBackground()
	if got := reasons(t, m, id); len(got) != 4 {
		t.Fatalf("backups made while they were off: %v", got)
	}
}

func TestShutdownBacksUpChangedHouseholds(t *testing.T) {
	clock := &testClock{t: time.Date(2026, 11, 2, 9, 0, 0, 0, time.Local)}
	m := newAutoManager(t, filepath.Join(t.TempDir(), "data"), clock)
	mk := func(name string) (string, *Household) {
		id, err := m.Create(ctx, name, 2026, KindReturn)
		if err != nil {
			t.Fatal(err)
		}
		h, err := m.Open(id)
		if err != nil {
			t.Fatal(err)
		}
		return id, h
	}
	a, ha := mk("Changed after its backup")
	b, hb := mk("Unchanged since its backup")
	c, _ := mk("Never changed")
	for _, h := range []*Household{ha, hb} {
		if _, err := h.AddDocument(ctx, 2026, "w2", "Morning", "", nil); err != nil {
			t.Fatal(err)
		}
	}
	m.waitBackground()
	clock.set(time.Date(2026, 11, 2, 16, 0, 0, 0, time.Local))
	if _, err := ha.AddDocument(ctx, 2026, "w2", "Afternoon", "", nil); err != nil {
		t.Fatal(err)
	}
	m.waitBackground()

	start := time.Now()
	m.Shutdown(time.Now().Add(4 * time.Second))
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("stopping took %s", d)
	}
	if got := reasons(t, m, a); strings.Join(got, ",") != "on close,daily" {
		t.Fatalf("changed household: %v", got)
	}
	la, _ := m.Backups(a)
	if !backupHolds(t, m.backupPath(a, la[0].ID), "Afternoon") {
		t.Fatal("the backup made when stopping lacks the last change")
	}
	if got := reasons(t, m, b); strings.Join(got, ",") != "daily" {
		t.Fatalf("unchanged household: %v", got)
	}
	if got := reasons(t, m, c); len(got) != 0 {
		t.Fatalf("household never changed: %v", got)
	}
	// once stopping, changes start no more backups
	clock.set(time.Date(2026, 11, 3, 9, 0, 0, 0, time.Local))
	if _, err := hb.AddDocument(ctx, 2026, "w2", "Too late", "", nil); err != nil {
		t.Fatal(err)
	}
	m.waitBackground()
	if got := reasons(t, m, b); len(got) != 1 {
		t.Fatalf("a backup started while stopping: %v", got)
	}
}

// The backups made when the server stops are cut off at their deadline (the
// desktop app forces the server to end after 5 seconds): a copy in progress
// is interrupted and leaves nothing behind.
func TestShutdownStopsAtItsDeadline(t *testing.T) {
	clock := &testClock{t: time.Date(2026, 11, 2, 9, 0, 0, 0, time.Local)}
	m := newAutoManager(t, filepath.Join(t.TempDir(), "data"), clock)
	pad := json.RawMessage(`{"notes":"` + strings.Repeat("z", 900<<10) + `"}`)
	var ids []string
	for n := 0; n < 2; n++ {
		id, h := create(t, m, fmt.Sprintf("Large household %d", n), 2026, KindReturn)
		ids = append(ids, id)
		if _, err := h.AddDocument(ctx, 2026, "w2", "first", "", nil); err != nil {
			t.Fatal(err)
		}
		m.waitBackground() // a small daily backup; everything after it is a change
		for i := 0; i < 30; i++ {
			if _, err := h.AddDocument(ctx, 2026, "w2", fmt.Sprintf("big %d", i), "", pad); err != nil {
				t.Fatal(err)
			}
		}
	}
	start := time.Now()
	m.Shutdown(start.Add(10 * time.Millisecond))
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("stopping took %s with a 10 ms deadline", d)
	}
	made := 0
	for _, id := range ids {
		made += len(reasons(t, m, id)) - 1
		entries, _ := os.ReadDir(m.BackupDir(id))
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), Ext) {
				t.Fatalf("left in the backup folder: %s", e.Name())
			}
		}
		h, _ := m.Open(id)
		if docs, _ := h.Documents(ctx, 2026); len(docs) != 31 {
			t.Fatalf("%s has %d documents after the stop", id, len(docs))
		}
	}
	if made == len(ids) {
		t.Fatal("every backup finished within 10 ms: the deadline was not tested")
	}
}

func TestDeleteBacksUpFirst(t *testing.T) {
	clock := &testClock{t: time.Date(2026, 11, 2, 9, 0, 0, 0, time.Local)}
	m := newAutoManager(t, filepath.Join(t.TempDir(), "data"), clock)
	id, h := create(t, m, "Deleted household", 2026, KindReturn)
	if _, err := h.AddDocument(ctx, 2026, "w2", "Morning", "", nil); err != nil {
		t.Fatal(err)
	}
	m.waitBackground()
	clock.set(time.Date(2026, 11, 2, 10, 0, 0, 0, time.Local))
	if _, err := h.AddDocument(ctx, 2026, "w2", "Just before the delete", "", nil); err != nil {
		t.Fatal(err)
	}
	m.waitBackground()
	if err := m.Delete(id); err != nil {
		t.Fatal(err)
	}
	if m.Exists(id) {
		t.Fatal("not deleted")
	}
	list, _ := m.Backups(id)
	if len(list) != 2 || list[0].Reason != ReasonOnClose || !backupHolds(t, m.backupPath(id, list[0].ID), "Just before the delete") {
		t.Fatalf("backups of the deleted household: %+v", list)
	}
	// it can be restored exactly as it was
	nid, err := m.RestoreBackupAsNew(ctx, id, list[0].ID, "")
	if err != nil {
		t.Fatal(err)
	}
	nh, _ := m.Open(nid)
	if docs, _ := nh.Documents(ctx, 2026); len(docs) != 2 {
		t.Fatalf("restored %d documents, want 2", len(docs))
	}

	// a household never changed leaves no backup behind
	empty, _ := create(t, m, "Made by mistake", 2026, KindReturn)
	if err := m.Delete(empty); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.BackupDir(empty)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a backup folder for a household never changed: %v", err)
	}
	// a damaged household is deleted all the same
	broken, bh := create(t, m, "Damaged household", 2026, KindReturn)
	bh.AddDocument(ctx, 2026, "w2", "x", "", nil)
	m.waitBackground()
	m.CloseAll()
	removeSQLiteFiles(m.Path(broken))
	os.WriteFile(m.Path(broken), []byte("SQLite format 3\x00"+strings.Repeat("?", 4000)), 0o600)
	if err := m.Delete(broken); err != nil {
		t.Fatalf("delete of a damaged household: %v", err)
	}
	if m.Exists(broken) {
		t.Fatal("the damaged household is still there")
	}
}

func TestAllBackups(t *testing.T) {
	m := newManager(t)
	clock := &testClock{t: time.Date(2026, 10, 30, 18, 2, 0, 0, time.Local)}
	m.now = clock.now
	a, ha := create(t, m, "Ferrante household", 2026, KindReturn)
	fillSample(t, ha)
	b, hb := create(t, m, "Okafor household", 2025, KindReturn)
	fillSample2025(t, hb)
	mustBackUp := func(id, reason string, at time.Time) Backup {
		t.Helper()
		clock.set(at)
		bk, err := m.BackUp(ctx, id, reason)
		if err != nil {
			t.Fatal(err)
		}
		return bk
	}
	a1 := mustBackUp(a, ReasonManual, time.Date(2026, 10, 30, 18, 2, 0, 0, time.Local))
	b1 := mustBackUp(b, ReasonDaily, time.Date(2026, 10, 31, 9, 0, 0, 0, time.Local))
	a2 := mustBackUp(a, ReasonOnClose, time.Date(2026, 11, 1, 17, 30, 0, 0, time.Local))
	// the list shows a household's current name, and the deleted household
	// with the name stored in its newest backup
	if err := ha.Rename(ctx, "The Ferrantes"); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(b); err != nil {
		t.Fatal(err)
	}
	// left out: a folder that is not a household's, files that are not backups
	os.MkdirAll(filepath.Join(m.BackupRoot(), "Not An Id"), 0o700)
	os.WriteFile(filepath.Join(m.BackupDir(a), "notes.txt"), []byte("x"), 0o600)
	os.MkdirAll(m.BackupDir("emptyfolder"), 0o700)

	list, err := m.AllBackups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []HouseholdBackup{
		{HouseholdID: a, HouseholdName: "The Ferrantes", HouseholdExists: true, Backup: a2},
		{HouseholdID: b, HouseholdName: "Okafor household", HouseholdExists: false, Backup: b1},
		{HouseholdID: a, HouseholdName: "The Ferrantes", HouseholdExists: true, Backup: a1},
	}
	if fmt.Sprint(list) != fmt.Sprint(want) {
		t.Fatalf("all backups:\n%+v\nwant\n%+v", list, want)
	}
	raw, _ := json.Marshal(list[0])
	if got := string(raw); !strings.Contains(got, `"householdId":"`+a+`","householdName":"The Ferrantes","householdExists":true,"id":"`+a2.ID+`"`) || !strings.Contains(got, `"reason":"on close"`) {
		t.Fatalf("JSON %s", got)
	}
	// a household that cannot be read shows the name in its newest backup
	m.CloseAll()
	removeSQLiteFiles(m.Path(a))
	os.WriteFile(m.Path(a), []byte("not a household any more"+strings.Repeat(".", 100)), 0o600)
	list, _ = m.AllBackups(ctx)
	if len(list) != 3 || list[0].HouseholdName != "Ferrante household" || !list[0].HouseholdExists {
		t.Fatalf("damaged household: %+v", list[0])
	}
	// no backups at all
	empty := newManager(t)
	if l, err := empty.AllBackups(ctx); err != nil || l == nil || len(l) != 0 {
		t.Fatalf("empty data folder: %v %v", l, err)
	}
}

func fillSample2025(t *testing.T, h *Household) {
	t.Helper()
	if _, err := h.AddDocument(ctx, 2025, "w2", "Okafor Dental", "taxpayer", json.RawMessage(`{"box1":6200000}`)); err != nil {
		t.Fatal(err)
	}
}

// Saves sent while a backup replaces the household are either in the
// safety backup made first, or in the restored household after the swap,
// or refused: never confirmed and then lost.
func TestRestoreBackupLosesNoConfirmedSave(t *testing.T) {
	m := newManager(t)
	id, h := create(t, m, "Busy household", 2026, KindReturn)
	fillSample(t, h)
	// enough data that copying the file takes a moment
	big := json.RawMessage(`{"notes":"` + strings.Repeat("n", 200<<10) + `"}`)
	for i := 0; i < 20; i++ {
		if _, err := h.AddDocument(ctx, 2026, "w2", fmt.Sprintf("Filler %d", i), "", big); err != nil {
			t.Fatal(err)
		}
	}
	b, err := m.BackUp(ctx, id, ReasonManual)
	if err != nil {
		t.Fatal(err)
	}
	refused := 0
	for round := 0; round < 5; round++ {
		var mu sync.Mutex
		confirmed := []string{}
		stop := make(chan struct{})
		var wg sync.WaitGroup
		for w := 0; w < 4; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				for i := 0; ; i++ {
					select {
					case <-stop:
						return
					default:
					}
					hh, err := m.Open(id)
					if err != nil {
						time.Sleep(time.Millisecond) // being swapped
						continue
					}
					label := fmt.Sprintf("round %d window %d save %d", round, w, i)
					if _, err := hh.AddDocument(ctx, 2026, "1099-int", label, "", nil); err == nil {
						mu.Lock()
						confirmed = append(confirmed, label)
						mu.Unlock()
					} else {
						mu.Lock()
						refused++
						mu.Unlock()
					}
				}
			}(w)
		}
		time.Sleep(30 * time.Millisecond)
		if err := m.RestoreBackup(ctx, id, b.ID); err != nil {
			t.Fatal(err)
		}
		list, _ := m.Backups(id)
		safety := list[0]
		if safety.Reason != ReasonBeforeRestore {
			t.Fatalf("newest backup %+v", safety)
		}
		time.Sleep(30 * time.Millisecond)
		close(stop)
		wg.Wait()

		before := backupLabels(t, m.backupPath(id, safety.ID))
		hh, err := m.Open(id)
		if err != nil {
			t.Fatal(err)
		}
		docs, _ := hh.Documents(ctx, 2026)
		now := map[string]bool{}
		for _, d := range docs {
			now[d.Label] = true
		}
		lost := 0
		for _, l := range confirmed {
			if !before[l] && !now[l] {
				lost++
			}
		}
		if lost > 0 || len(confirmed) == 0 {
			t.Fatalf("round %d: %d of %d confirmed saves are in neither the household nor the safety backup", round, lost, len(confirmed))
		}
	}
	if refused == 0 {
		t.Log("no save happened to arrive during a swap in this run")
	}
}
