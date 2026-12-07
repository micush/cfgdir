package backup

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// A database archive is a file the platform makes that only the platform can restore (an Infoblox grid backup).  It is kept beside the
// device's versions, in its own folder, and is opaque: nothing here reads it.  When encryption at rest is on it is sealed in chunks.

// Archive is one stored archive.
type Archive struct {
	ID    string `json:"id"`
	At    int64  `json:"at"`
	Ext   string `json:"ext"`   // ".tar.gz" or ".zip"
	Bytes int64  `json:"bytes"` // on disk (a little more than the archive when it is sealed)
}

// archiveExts are the kinds of file an archive is: an Infoblox grid backup is a gzip file, a Technitium one a zip.
var archiveExts = []string{".tar.gz", ".zip"}

func cutArchiveExt(file string) (id, ext string, ok bool) {
	for _, e := range archiveExts {
		if id, ok := strings.CutSuffix(file, e); ok {
			return id, e, true
		}
	}
	return "", "", false
}

// archivePath is the file of an archive that exists, whichever kind it is.
func (st *Store) archivePath(name, id string) (string, string, error) {
	d, err := st.archiveDir(name)
	if err != nil {
		return "", "", err
	}
	if !ValidID(id) {
		return "", "", fmt.Errorf("%q is not an archive", id)
	}
	for _, e := range archiveExts {
		if _, err := os.Stat(filepath.Join(d, id+e)); err == nil {
			return filepath.Join(d, id+e), e, nil
		}
	}
	return "", "", os.ErrNotExist
}

func (st *Store) archiveDir(name string) (string, error) {
	d, err := st.devDir(name)
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "archive"), nil
}

// Archives lists a device's archives, oldest first.
func (st *Store) Archives(name string) []Archive {
	d, err := st.archiveDir(name)
	if err != nil {
		return nil
	}
	es, _ := os.ReadDir(d)
	var out []Archive
	for _, e := range es {
		id, ext, ok := cutArchiveExt(e.Name())
		if !ok || !ValidID(id) || e.IsDir() {
			continue
		}
		a := Archive{ID: id, At: IDTime(id), Ext: ext}
		if fi, err := e.Info(); err == nil {
			a.Bytes = fi.Size()
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// AddArchive stores what src delivers as the archive taken at now.  It is written under a temporary name and renamed when whole, so a
// cut download leaves nothing that looks like an archive.  It returns how many bytes src gave.
func (st *Store) AddArchive(name string, src io.Reader, now time.Time, ext string) (Archive, int64, error) {
	d, err := st.archiveDir(name)
	if err != nil {
		return Archive{}, 0, err
	}
	if err := os.MkdirAll(d, 0o755); err != nil {
		return Archive{}, 0, err
	}
	id := IDOf(now)
	final := filepath.Join(d, id+ext)
	tmp, err := os.CreateTemp(d, ".tmp-*")
	if err != nil {
		return Archive{}, 0, err
	}
	defer os.Remove(tmp.Name()) // a no-op once it is renamed
	cw := &countWriter{w: bufio.NewWriterSize(tmp, 1<<20)}
	cr := &countReader{r: src}
	if st.Enc {
		err = st.S.SealStream(cw, cr, name+"/archive/"+id)
	} else {
		_, err = io.Copy(cw, cr)
	}
	if err == nil {
		err = cw.w.(*bufio.Writer).Flush()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && cr.n == 0 {
		err = errors.New("the archive is empty")
	}
	if err != nil {
		return Archive{}, 0, err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return Archive{}, 0, err
	}
	if err := os.Rename(tmp.Name(), final); err != nil {
		return Archive{}, 0, err
	}
	return Archive{ID: id, At: now.Unix(), Ext: ext, Bytes: cw.n}, cr.n, nil
}

// OpenArchive opens one for reading, opened (not sealed) whichever way it was stored.
func (st *Store) OpenArchive(name, id string) (io.ReadCloser, error) {
	p, _, err := st.archivePath(name, id)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	head := make([]byte, len(streamMagic))
	n, _ := io.ReadFull(f, head)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	if !IsSealedStream(head[:n]) {
		return f, nil
	}
	r, err := st.S.OpenStream(f, name+"/archive/"+id)
	if err != nil {
		f.Close()
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{r, f}, nil
}

// PruneArchives keeps the newest keep archives of a device.
func (st *Store) PruneArchives(name string, keep int) int {
	if keep < 1 {
		return 0
	}
	as := st.Archives(name)
	d, err := st.archiveDir(name)
	if err != nil || len(as) <= keep {
		return 0
	}
	n := 0
	for _, a := range as[:len(as)-keep] {
		if os.Remove(filepath.Join(d, a.ID+a.Ext)) == nil {
			n++
		}
	}
	return n
}

// ArchiveDue says whether a device's newest archive is older than the interval.
func (st *Store) ArchiveDue(name string, every time.Duration, now time.Time) bool {
	as := st.Archives(name)
	return len(as) == 0 || now.Sub(time.Unix(as[len(as)-1].At, 0)) >= every
}

// ConvertArchives seals or unseals the stored archives to match Enc, like ConvertConfigs.
func (st *Store) ConvertArchives() (int, error) {
	n := 0
	var first error
	for _, dev := range st.Devices() {
		d, _ := st.archiveDir(dev)
		for _, a := range st.Archives(dev) {
			p := filepath.Join(d, a.ID+a.Ext)
			head := make([]byte, len(streamMagic))
			f, err := os.Open(p)
			if err != nil {
				continue
			}
			k, _ := io.ReadFull(f, head)
			f.Close()
			sealed := IsSealedStream(head[:k])
			if sealed == st.Enc && (!sealed || st.openFirst(dev, a.ID, p)) {
				continue // as it should be, and a sealed one is under the first key
			}
			err = st.convertArchive(dev, a.ID, p)
			if err != nil {
				if first == nil {
					first = fmt.Errorf("%s archive %s: %w", dev, a.ID, err)
				}
				continue
			}
			n++
		}
	}
	return n, first
}

// openFirst says whether a sealed archive opens with the first key, so that it needs no sealing again.  It reads only the first chunk.
func (st *Store) openFirst(dev, id, p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	_, err = NewSealerKeys(st.S.keys[0]).OpenStream(f, dev+"/archive/"+id)
	return err == nil
}

func (st *Store) convertArchive(dev, id, p string) error {
	src, err := st.OpenArchive(dev, id) // opens whichever way it is
	if err != nil {
		return err
	}
	defer src.Close()
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	w := bufio.NewWriterSize(tmp, 1<<20)
	if st.Enc {
		err = st.S.SealStream(w, src, dev+"/archive/"+id)
	} else {
		_, err = io.Copy(w, src)
	}
	if err == nil {
		err = w.Flush()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	_ = os.Chmod(tmp.Name(), 0o644)
	return os.Rename(tmp.Name(), p)
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	c.n += int64(n)
	return n, err
}

type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n += int64(n)
	return n, err
}
