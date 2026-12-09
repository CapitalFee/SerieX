// Package identity is the opt-in "Remember these on this computer" store for
// a household's identity numbers: each person's Social Security number or
// individual taxpayer identification number (ITIN), the bank account a refund
// goes to, identity protection PINs, and the numbers of people outside the
// household that some forms print (a former spouse, alimony recipients, a
// mortgage payee, care providers).
//
// Household files never hold these numbers: they are typed when a final copy
// is printed (the Save final copy dialog). When the user asks to remember
// them, they are kept here, outside the household file and its backups:
//
//   - <data>/identity.key: the key, 32 random bytes, made on the first Put;
//   - <data>/identity/<household id>.json: one record per household,
//     encrypted with AES-256-GCM under that key, with a fresh nonce on every
//     write and the household id as associated data, so a record copied to
//     another household's name can't be opened.
//
// The folder is private to the user (0700) and so is every file (0600).
//
// Anything missing or damaged (no key, a replaced key, a changed or cut-short
// record) reads as "not remembered" (ErrNotRemembered), and the user types
// the numbers again. Values never appear in errors, and this package logs
// nothing.
//
// A household that is deleted is forgotten here too: the household delete route
// calls Forget(dataDir, hid). A copy of a household or a backup restored as a
// new household gets a new id, so it starts with nothing remembered. An older
// copy of a household's record file put back by hand still opens, with the
// numbers saved then.
//
// The server keeps one Store per data folder: For returns it.
package identity

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

const (
	keyName   = "identity.key"
	recordDir = "identity"
	keySize   = 32 // AES-256
	nonceSize = 12 // the standard GCM nonce
	tagSize   = 16 // the GCM authentication tag

	// fileFormat and fileVersion mark a record file. A newer SerieX Tax may
	// write a higher version, which this one reads as not remembered.
	fileFormat  = "SerieX Tax identity numbers"
	fileVersion = 1

	// maxRecordFile is far above any real record (a few hundred bytes per
	// person); a bigger file is not read.
	maxRecordFile = 256 << 10

	dirPerm  fs.FileMode = 0o700
	filePerm fs.FileMode = 0o600
)

// ErrNotRemembered is matched (errors.Is) by every "not remembered" answer of
// Get and Masked: nothing usable is remembered for the household, and the
// user types the numbers again. The error is a *NotRemembered saying why.
var ErrNotRemembered = errors.New("identity numbers are not remembered on this computer")

// ErrBadHousehold is returned for a household id that the household store
// could not have made (it would not be safe as a file name).
var ErrBadHousehold = errors.New("not a household id")

// Why nothing usable is remembered (NotRemembered.Reason).
const (
	ReasonNone     = "nothing remembered"      // no record for this household
	ReasonNoKey    = "key missing"             // a record exists, but the key file is gone
	ReasonBadKey   = "key damaged"             // the key file can't be read or isn't 32 bytes
	ReasonOtherKey = "made with another key"   // the key was replaced after the record was saved
	ReasonDamaged  = "record damaged"          // the record was changed, cut short, or made for another household
	ReasonNewer    = "made by a newer version" // a newer SerieX Tax saved the record
)

// NotRemembered is the error of Get and Masked when nothing usable is
// remembered for a household. Reason says why; it never holds a value.
type NotRemembered struct {
	Reason string
}

func (e *NotRemembered) Error() string {
	return ErrNotRemembered.Error() + " (" + e.Reason + ")"
}

func (e *NotRemembered) Is(target error) bool { return target == ErrNotRemembered }

// Unreadable reports whether numbers were remembered but can't be used any
// more, so a screen can say why the boxes are empty.
func (e *NotRemembered) Unreadable() bool { return e.Reason != ReasonNone }

func notRemembered(reason string) error { return &NotRemembered{Reason: reason} }

// Store keeps the remembered identity numbers of the households in one data
// folder; make one with New. Its methods are safe to call at the same time.
// The server uses one Store per data folder. A second one on the same folder
// (another process, say) works too: every file is replaced in one step, the
// key is made at most once, and a temporary file is removed only when it is
// too old to belong to a save in progress. One gap is left, when a damaged
// key is replaced (see keyForWrite).
type Store struct {
	dir string     // the data folder
	mu  sync.Mutex // one operation at a time
	now func() time.Time

	// keyWait is how long a key file another process is still writing gets
	// to become whole (see settledKey).
	keyWait time.Duration
}

// New returns the store of data folder dir. Nothing is created until the
// first Put; temporary files that a crash left behind are removed
// (removeStaleTemps).
func New(dir string) (*Store, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	s := &Store{dir: abs, now: time.Now, keyWait: 2 * time.Second}
	s.removeStaleTemps()
	return s, nil
}

// stores holds the Store of each data folder the process uses (For).
var stores = struct {
	sync.Mutex
	m map[string]*Store
}{m: map[string]*Store{}}

// For returns the Store of data folder dir, the same one every time the
// process asks for that folder.
func For(dir string) (*Store, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	stores.Lock()
	defer stores.Unlock()
	if s := stores.m[abs]; s != nil {
		return s, nil
	}
	s, err := New(abs)
	if err != nil {
		return nil, err
	}
	stores.m[abs] = s
	return s, nil
}

// Forget forgets the numbers remembered for household hid in data folder
// dataDir. The household delete route calls it once the household file is
// deleted (final-ux 10); forgetting a household with nothing remembered is
// not an error.
func Forget(dataDir, hid string) error {
	s, err := For(dataDir)
	if err != nil {
		return err
	}
	return s.Delete(hid)
}

func (s *Store) keyPath() string { return filepath.Join(s.dir, keyName) }

func (s *Store) recordPath(hid string) string {
	return filepath.Join(s.dir, recordDir, hid+".json")
}

// Put remembers rec for household hid, replacing what was remembered. It
// checks every value first and refuses the record with a *FieldError naming
// the first wrong one. Blank numbers and PINs are left out; a record with
// nothing left in it forgets the household (Delete).
func (s *Store) Put(hid string, rec Record) error {
	if !reHousehold.MatchString(hid) {
		return ErrBadHousehold
	}
	now := s.now()
	c, err := rec.clean(now.Year())
	if err != nil {
		return err
	}
	if c.Empty() {
		return s.Delete(hid)
	}
	c.SavedAt = now.UTC().Truncate(time.Second)
	plain, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("identity: encoding the record: %w", err)
	}
	defer clear(plain)

	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := s.keyForWrite()
	if err != nil {
		return err
	}
	defer clear(key)
	file, err := seal(hid, key, plain)
	if err != nil {
		return err
	}
	dir := filepath.Join(s.dir, recordDir)
	if err := makePrivateDir(dir); err != nil {
		return fmt.Errorf("identity: making the folder for remembered numbers: %w", err)
	}
	if err := writeAtomic(s.recordPath(hid), file); err != nil {
		return fmt.Errorf("identity: saving the remembered numbers: %w", err)
	}
	s.removeStaleTemps()
	return nil
}

// Get returns the numbers remembered for household hid. When nothing usable is
// remembered (no record, no key, a damaged record...) the error is a
// *NotRemembered, which matches ErrNotRemembered. Identity protection PINs of
// past years are left out.
func (s *Store) Get(hid string) (*Record, error) {
	if !reHousehold.MatchString(hid) {
		return nil, ErrBadHousehold
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := readSmall(s.recordPath(hid), maxRecordFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, notRemembered(ReasonNone)
	}
	if err != nil {
		return nil, notRemembered(ReasonDamaged)
	}
	key, _, err := s.settledKey()
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, notRemembered(ReasonNoKey)
	case err != nil:
		return nil, notRemembered(ReasonBadKey)
	}
	defer clear(key)
	rec, reason := open(hid, key, file)
	if reason != "" {
		return nil, notRemembered(reason)
	}
	rec.dropOldPINs(s.now().Year())
	if rec.Empty() {
		return nil, notRemembered(ReasonNone)
	}
	return rec, nil
}

// Masked returns what the screens may show of the numbers remembered for
// household hid: the last 4 digits at most (Record.Masked). It answers "not
// remembered" as Get does.
func (s *Store) Masked(hid string) (*MaskedRecord, error) {
	rec, err := s.Get(hid)
	if err != nil {
		return nil, err
	}
	return rec.Masked(), nil
}

// Delete forgets the numbers of household hid. Call it when the household is
// deleted, and when the user unticks "Remember these on this computer".
// Forgetting a household that has nothing remembered is not an error.
func (s *Store) Delete(hid string) error {
	if !reHousehold.MatchString(hid) {
		return ErrBadHousehold
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	path := s.recordPath(hid)
	err := os.Remove(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("identity: forgetting the remembered numbers: %w", err)
	}
	if err == nil {
		syncDir(filepath.Dir(path))
	}
	s.removeStaleTemps()
	return nil
}

// staleTemp is the age at which a temporary file can't belong to a save in
// progress any more (a save takes moments): a crash left it behind.
const staleTemp = time.Hour

// removeStaleTemps removes the temporary files of saves that a crash cut
// short: records being saved (encrypted) and keys being made. Only files
// older than staleTemp go; a younger one may belong to a save that another
// process is making right now.
func (s *Store) removeStaleTemps() {
	removeOld(s.dir, "."+keyName+".tmp-*")
	removeOld(filepath.Join(s.dir, recordDir), ".*.json.tmp-*")
}

// removeOld removes the plain files in dir whose names match pattern
// (filepath.Match) and that are older than staleTemp. The folder is listed
// rather than globbed, so that its own path is never read as a pattern.
func removeOld(dir, pattern string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if ok, _ := filepath.Match(pattern, e.Name()); !ok || !e.Type().IsRegular() {
			continue
		}
		if st, err := e.Info(); err == nil && time.Since(st.ModTime()) > staleTemp {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// ---------------------------------------------------------------------------
// Encryption

// sealedFile is a record file on disk: the record as JSON, encrypted.
// KeyID names the key it was encrypted with without revealing anything about
// it, so a record made with a replaced key is told apart from a damaged one.
type sealedFile struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	KeyID   string `json:"keyId"`
	Nonce   string `json:"nonce"` // base64
	Data    string `json:"data"`  // base64: the encrypted record followed by its tag
}

// b64 decodes strictly, so that every changed character is noticed.
var b64 = base64.StdEncoding.Strict()

// associatedData binds a record to its household: the household id is
// authenticated with the record, so the record opens only under that id.
func associatedData(hid string) []byte {
	return []byte(fileFormat + " v1\n" + hid)
}

// keyIDSize is the length of a key id in bytes (16 hexadecimal digits).
const keyIDSize = 8

func keyID(key []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(fileFormat + " key id"))
	return hex.EncodeToString(m.Sum(nil)[:keyIDSize])
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// seal encrypts the record JSON plain for household hid and returns the file.
func seal(hid string, key, plain []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, fmt.Errorf("identity: preparing the encryption: %w", err)
	}
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("identity: making a nonce: %w", err)
	}
	data := gcm.Seal(nil, nonce, plain, associatedData(hid))
	return json.Marshal(sealedFile{
		Format:  fileFormat,
		Version: fileVersion,
		KeyID:   keyID(key),
		Nonce:   b64.EncodeToString(nonce),
		Data:    b64.EncodeToString(data),
	})
}

// open decrypts a record file of household hid. It returns the record, or ""
// and a Reason when the file can't be used. Nothing in the file is trusted
// until the encryption has checked it, and nothing from it ends up in an
// error.
func open(hid string, key, file []byte) (*Record, string) {
	if len(key) != keySize {
		return nil, ReasonBadKey
	}
	var f sealedFile
	if json.Unmarshal(file, &f) != nil || f.Format != fileFormat {
		return nil, ReasonDamaged
	}
	if f.Version > fileVersion {
		return nil, ReasonNewer
	}
	// Only the exact bytes seal writes are read: a file changed anywhere,
	// even where JSON wouldn't care (the case of a name, a space), is damaged.
	if canon, err := json.Marshal(f); err != nil || !bytes.Equal(canon, file) || f.Version != fileVersion {
		return nil, ReasonDamaged
	}
	if id, err := hex.DecodeString(f.KeyID); err != nil || len(id) != keyIDSize {
		return nil, ReasonDamaged
	}
	if !hmac.Equal([]byte(f.KeyID), []byte(keyID(key))) {
		return nil, ReasonOtherKey
	}
	nonce, err := b64.DecodeString(f.Nonce)
	if err != nil || len(nonce) != nonceSize {
		return nil, ReasonDamaged
	}
	data, err := b64.DecodeString(f.Data)
	if err != nil || len(data) < tagSize {
		return nil, ReasonDamaged
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, ReasonBadKey
	}
	plain, err := gcm.Open(nil, nonce, data, associatedData(hid))
	if err != nil {
		return nil, ReasonDamaged
	}
	defer clear(plain)
	var saved Record
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.DisallowUnknownFields()
	if dec.Decode(&saved) != nil {
		return nil, ReasonDamaged
	}
	// Put saved it clean; check it again all the same. PINs of past years are
	// not refused here: Get leaves them out.
	rec, err := saved.clean(0)
	if err != nil {
		return nil, ReasonDamaged
	}
	rec.SavedAt = saved.SavedAt
	return rec, ""
}

// ---------------------------------------------------------------------------
// The key

// readKey reads the key file. The error matches fs.ErrNotExist when there is
// no key, and errBadKey when the file is not a plain file of 32 bytes (st
// then describes the file found). Any other error means the key can't be
// read (its permissions, say).
func (s *Store) readKey() (key []byte, st fs.FileInfo, err error) {
	st, err = os.Lstat(s.keyPath())
	if err != nil {
		return nil, nil, err
	}
	if !st.Mode().IsRegular() || st.Size() != keySize {
		return nil, st, errBadKey
	}
	f, err := os.Open(s.keyPath())
	if err != nil {
		return nil, st, err
	}
	defer f.Close()
	key, err = io.ReadAll(io.LimitReader(f, keySize+1))
	if err != nil {
		return nil, st, err
	}
	if len(key) != keySize {
		clear(key)
		return nil, st, errBadKey
	}
	tighten(s.keyPath(), filePerm)
	return key, st, nil
}

var (
	errBadKey    = errors.New("the key file is damaged")
	errKeyExists = errors.New("another process made the key file")
)

// link is os.Link. The tests make it fail as it does on a file system without
// hard links, to run the code for one.
var link = os.Link

// keyFresh: a key file changed this recently and still too short is one
// another process is writing (FAT keeps file times to 2 seconds only).
const keyFresh = 5 * time.Second

// settledKey is readKey, except that a key file another process is still
// writing gets up to keyWait to become whole. Only a file system without hard
// links shows a key half made (see createKey). A key damaged earlier is not
// waited for.
func (s *Store) settledKey() ([]byte, fs.FileInfo, error) {
	deadline := time.Now().Add(s.keyWait)
	for {
		key, st, err := s.readKey()
		if !errors.Is(err, errBadKey) || !beingWritten(st) || time.Now().After(deadline) {
			return key, st, err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// beingWritten reports whether st, a key file found damaged, may be one that
// another process is still writing: a plain file shorter than a key, changed
// within keyFresh of now. A file dated further ahead (the clock was set back
// since) is not waited for either, or every read would wait for it.
func beingWritten(st fs.FileInfo) bool {
	age := time.Since(st.ModTime())
	return st.Mode().IsRegular() && st.Size() < keySize && age <= keyFresh && age >= -keyFresh
}

// keyForWrite returns the key, making it when there is none and replacing it
// when it is damaged. Numbers saved with a damaged key can't be read anyway,
// so replacing it loses nothing and lets the user remember numbers again. A
// key file that exists but can't be read (its permissions, say) is left alone
// and the save fails.
//
// The damaged file is removed only if it is still the one found damaged, not
// a key another process made since. Checking and removing are two steps, so
// two processes replacing the same damaged key at the same moment can still,
// rarely, remove the new key one of them has just made. The numbers that one
// saves with it then read as "made with another key", and are typed again.
// Nothing is mixed up or shown.
func (s *Store) keyForWrite() ([]byte, error) {
	for range 3 {
		key, st, err := s.settledKey()
		switch {
		case err == nil:
			return key, nil
		case errors.Is(err, errBadKey):
			if cur, lerr := os.Lstat(s.keyPath()); lerr == nil && os.SameFile(cur, st) && cur.Size() == st.Size() {
				if err := os.Remove(s.keyPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return nil, fmt.Errorf("identity: replacing the damaged key file: %w", err)
				}
			}
		case !errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("identity: reading the key file: %w", err)
		}
		key, err = s.createKey()
		if !errors.Is(err, errKeyExists) {
			return key, err
		}
		// another process made the key in the meantime: use that one
	}
	return nil, errors.New("identity: the key file keeps changing; please try again")
}

// createKey makes the key file with 32 random bytes and returns the key, or
// errKeyExists when another process made one first. The file appears in one
// step, complete: it is written under a temporary name, then hard-linked to
// its real name, which fails when that name exists. On a file system without
// hard links (FAT, some network drives) the file is created exclusively and
// written right after; settledKey covers that moment for other processes.
func (s *Store) createKey() ([]byte, error) {
	if err := os.MkdirAll(s.dir, dirPerm); err != nil {
		return nil, fmt.Errorf("identity: making the data folder: %w", err)
	}
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("identity: making a key: %w", err)
	}
	tmp, err := writeTemp(s.dir, "."+keyName+".tmp-*", key)
	if err != nil {
		clear(key)
		return nil, fmt.Errorf("identity: saving the key file: %w", err)
	}
	err = link(tmp, s.keyPath())
	os.Remove(tmp)
	if err != nil && !errors.Is(err, fs.ErrExist) {
		err = writeExclusive(s.keyPath(), key)
	}
	if err != nil {
		clear(key)
		if errors.Is(err, fs.ErrExist) {
			return nil, errKeyExists
		}
		return nil, fmt.Errorf("identity: saving the key file: %w", err)
	}
	syncDir(s.dir)
	return key, nil
}

// ---------------------------------------------------------------------------
// Files

var (
	errNotRegular = errors.New("not a plain file")
	errTooBig     = errors.New("the file is too big")
)

// readSmall reads a plain file of at most limit bytes. A link, a folder or a
// bigger file is refused.
func readSmall(path string, limit int64) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errNotRegular
	}
	if st.Size() > limit {
		return nil, errTooBig
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		clear(b)
		return nil, errTooBig
	}
	return b, nil
}

// writeTemp writes data to a new private file in dir, named after pattern
// (os.CreateTemp), synced to disk, and returns its path.
func writeTemp(dir, pattern string, data []byte) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	name := f.Name()
	// CreateTemp makes the file 0600 less the umask; Chmod gives back owner
	// bits an unusual umask took away. It can only make the file 0600, never
	// more open, so a file system without permissions (FAT, some network
	// drives) refusing it is not an error.
	f.Chmod(filePerm)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(name)
		return "", err
	}
	return name, nil
}

// writeExclusive creates the file at path, failing when it exists, and
// writes data to it, synced to disk.
func writeExclusive(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// writeAtomic replaces the file at path with data: it writes a private
// temporary file in the same folder and renames it over path, so a reader
// sees the old file or the new one, never a mix.
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := writeTemp(dir, "."+filepath.Base(path)+".tmp-*", data)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	syncDir(dir)
	return nil
}

// makePrivateDir makes the folder (0700) or tightens one that exists. A link
// in its place is refused: the records go only into a real folder.
func makePrivateDir(dir string) error {
	if err := os.Mkdir(dir, dirPerm); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	st, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	tighten(dir, dirPerm)
	return nil
}

// tighten sets the permissions of a file or folder to perm when they differ
// (for example a folder made by hand as 0755). Links are left alone. Windows
// has no such bits.
func tighten(path string, perm fs.FileMode) {
	if runtime.GOOS == "windows" {
		return
	}
	if st, err := os.Lstat(path); err == nil && st.Mode()&fs.ModeSymlink == 0 && st.Mode().Perm() != perm {
		os.Chmod(path, perm)
	}
}

// syncDir makes a new or renamed file in dir last through a power cut. It is
// best effort: Windows can't open a folder to sync it.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}
