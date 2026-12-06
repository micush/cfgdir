package files

import (
	"context"
	"io"
	"path"
	"sync/atomic"
)

// TreeTarget is a place in a synced folder: the folder and a path inside it.
type TreeTarget struct {
	F       *FdFolder `json:"-"` // nil: the list of folders (there is no root folder)
	Id, Rel string    `json:"-"`
}

func (t TreeTarget) Top() bool { return t.Rel == "" }

// CopyTree copies a file, or a folder and what is in it, from one place to another (which may be in another synced folder).
func CopyTree(src, dst TreeTarget, shallow bool) error {
	return CopyTreeN(context.Background(), src, dst, shallow, nil)
}

// TreeSize is how many bytes of files a tree holds.
func TreeSize(t TreeTarget) int64 {
	st, err := t.F.F.Stat(t.Rel)
	if err != nil {
		return 0
	}
	if !st.IsDir() {
		return st.Size()
	}
	var n int64
	kids, _ := t.F.F.ReadDir(t.Rel)
	for _, k := range kids {
		if k.IsDir() || k.Mode().IsRegular() {
			c := t
			c.Rel = path.Join(t.Rel, k.Name())
			n += TreeSize(c)
		}
	}
	return n
}

// CopyTreeN copies like CopyTree and counts the bytes of files copied into done (when it is not nil).
func CopyTreeN(ctx context.Context, src, dst TreeTarget, shallow bool, done *atomic.Int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	st, err := src.F.F.Stat(src.Rel)
	if err != nil {
		return err
	}
	if st.IsDir() {
		if err := dst.F.F.Mkdir(dst.Rel); err != nil {
			return err
		}
		if shallow {
			return nil
		}
		kids, err := src.F.F.ReadDir(src.Rel)
		if err != nil {
			return err
		}
		for _, k := range kids {
			if !k.IsDir() && !k.Mode().IsRegular() {
				continue
			}
			s2, d2 := src, dst
			s2.Rel, d2.Rel = path.Join(src.Rel, k.Name()), path.Join(dst.Rel, k.Name())
			if err := CopyTreeN(ctx, s2, d2, false, done); err != nil {
				return err
			}
		}
		return nil
	}
	fh, _, err := src.F.F.OpenRead(src.Rel)
	if err != nil {
		return err
	}
	defer fh.Close()
	var rd io.Reader = fdCtxReader{ctx, fh}
	if done != nil {
		rd = FdCountReader{rd, done}
	}
	_, err = dst.F.F.WriteFileHashed(dst.Rel, rd, st.Size())
	return err
}

// fdCtxReader stops reading when its context ends, so a copy that is cancelled stops at the next read.
type fdCtxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c fdCtxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
