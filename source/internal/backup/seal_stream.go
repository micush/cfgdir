package backup

import (
	"bytes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// A large file (a database archive) is sealed in chunks, so that neither sealing nor opening needs it in memory.  The layout is the
// magic, 8 random bytes, then chunks: a 4-byte length, and the AES-GCM ciphertext of up to streamChunk bytes.  The nonce of a chunk is
// the 8 random bytes and its number; the additional data are the file's name and a byte that is 1 for the last chunk, so a chunk cannot
// be moved, dropped or repeated and a file cannot be cut short without being noticed.
var streamMagic = []byte("CFGDIRS1\n")

const streamChunk = 1 << 20

// IsSealedStream says whether b starts a stream-sealed file.
func IsSealedStream(b []byte) bool { return bytes.HasPrefix(b, streamMagic) }

func chunkNonce(prefix []byte, n uint32) []byte {
	nonce := make([]byte, 12)
	copy(nonce, prefix)
	binary.BigEndian.PutUint32(nonce[8:], n)
	return nonce
}

func chunkAAD(aad string, last bool) []byte {
	b := append([]byte(aad), 0)
	if last {
		return append(b, 1)
	}
	return append(b, 0)
}

// SealStream reads src to the end and writes it to dst sealed under the first key.
func (s *Sealer) SealStream(dst io.Writer, src io.Reader, aad string) error {
	g, err := gcmOf(s.keys[0])
	if err != nil {
		return err
	}
	prefix := make([]byte, 8)
	if _, err := rand.Read(prefix); err != nil {
		return err
	}
	if _, err := dst.Write(append(append([]byte{}, streamMagic...), prefix...)); err != nil {
		return err
	}
	buf := make([]byte, streamChunk)
	for n := uint32(0); ; n++ {
		m, rerr := io.ReadFull(src, buf)
		last := rerr == io.EOF || rerr == io.ErrUnexpectedEOF
		if rerr != nil && !last {
			return rerr
		}
		ct := g.Seal(nil, chunkNonce(prefix, n), buf[:m], chunkAAD(aad, last))
		var l [4]byte
		binary.BigEndian.PutUint32(l[:], uint32(len(ct)))
		if _, err := dst.Write(append(l[:], ct...)); err != nil {
			return err
		}
		if last {
			return nil
		}
	}
}

type streamReader struct {
	src    io.Reader
	g      cipher.AEAD
	aad    string
	prefix []byte
	n      uint32
	cur    []byte
	done   bool
	first  []byte // the first chunk, read to find the key
}

// OpenStream returns a reader of the plain content of a stream-sealed file.  The key is found from the first chunk; a later chunk that
// does not open, or a file that ends before its last chunk, is an error of the reader.
func (s *Sealer) OpenStream(src io.Reader, aad string) (io.Reader, error) {
	head := make([]byte, len(streamMagic)+8)
	if _, err := io.ReadFull(src, head); err != nil || !IsSealedStream(head) {
		return nil, errors.New("not a sealed file")
	}
	prefix := head[len(streamMagic):]
	first, err := readChunk(src)
	if err != nil {
		return nil, err
	}
	for _, k := range s.keys {
		g, err := gcmOf(k)
		if err != nil {
			return nil, err
		}
		r := &streamReader{src: src, g: g, aad: aad, prefix: prefix, first: first}
		if err := r.next(); err == nil {
			return r, nil
		}
	}
	return nil, errors.New("cannot be opened: the passphrase or cluster secret is not the one it was sealed with, or the file is damaged")
}

func readChunk(src io.Reader) ([]byte, error) {
	var l [4]byte
	if _, err := io.ReadFull(src, l[:]); err != nil {
		return nil, fmt.Errorf("the sealed file ends early: %w", err)
	}
	n := binary.BigEndian.Uint32(l[:])
	if n < 16 || n > streamChunk+16 {
		return nil, errors.New("the sealed file is damaged")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(src, b); err != nil {
		return nil, fmt.Errorf("the sealed file ends early: %w", err)
	}
	return b, nil
}

// next opens the next chunk (the held first one the first time).
func (r *streamReader) next() error {
	ct := r.first
	r.first = nil
	if ct == nil {
		var err error
		if ct, err = readChunk(r.src); err != nil {
			return err
		}
	}
	nonce := chunkNonce(r.prefix, r.n)
	p, err := r.g.Open(nil, nonce, ct, chunkAAD(r.aad, false))
	if err != nil {
		if p, err = r.g.Open(nil, nonce, ct, chunkAAD(r.aad, true)); err != nil {
			return errors.New("a chunk does not open")
		}
		r.done = true
	}
	r.cur = p
	r.n++
	return nil
}

func (r *streamReader) Read(p []byte) (int, error) {
	for len(r.cur) == 0 {
		if r.done {
			return 0, io.EOF
		}
		if err := r.next(); err != nil {
			return 0, err
		}
	}
	n := copy(p, r.cur)
	r.cur = r.cur[n:]
	return n, nil
}
