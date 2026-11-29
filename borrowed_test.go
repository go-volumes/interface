package volume_test

import (
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	volume "github.com/go-volumes/interface"
)

// thecaContainer mirrors the exported method set of go-theca/theca
// *Container at origin/main (theca.go:801,919,953,1079,1093). Size returns
// int64 only, so it does not satisfy Borrowed directly: PR 5 adds
// theca.Device, a five-line adapter. thecaDevice below is that shape.
type thecaContainer struct{ buf []byte }

func (c *thecaContainer) Size() int64                            { return int64(len(c.buf)) }
func (c *thecaContainer) ReadAt(p []byte, o int64) (int, error)  { return copy(p, c.buf[o:]), nil }
func (c *thecaContainer) WriteAt(p []byte, o int64) (int, error) { return copy(c.buf[o:], p), nil }
func (c *thecaContainer) Sync() error                            { return nil }
func (c *thecaContainer) Close() error                           { return nil }

type thecaDevice struct{ c *thecaContainer }

func (d thecaDevice) ReadAt(p []byte, o int64) (int, error)  { return d.c.ReadAt(p, o) }
func (d thecaDevice) WriteAt(p []byte, o int64) (int, error) { return d.c.WriteAt(p, o) }
func (d thecaDevice) Size() (int64, error)                   { return d.c.Size(), nil }
func (d thecaDevice) Sync() error                            { return d.c.Sync() }

var _ volume.Borrowed = thecaDevice{}

type memDev struct {
	thecaContainer
	closed bool
}

func (m *memDev) Size() (int64, error) { return m.thecaContainer.Size(), nil }
func (m *memDev) Close() error         { m.closed = true; return nil }

func TestLendHidesClose(t *testing.T) {
	d := &memDev{thecaContainer: thecaContainer{make([]byte, 8)}}
	var _ volume.Device = d
	b := volume.Lend(d)
	if _, ok := b.(io.Closer); ok {
		t.Fatal("Lend result exposes Close")
	}
	if _, err := b.WriteAt([]byte("abc"), 2); err != nil {
		t.Fatal(err)
	}
	p := make([]byte, 3)
	if _, err := b.ReadAt(p, 2); err != nil || string(p) != "abc" {
		t.Fatalf("got %q, %v", p, err)
	}
	if n, err := b.Size(); n != 8 || err != nil {
		t.Fatalf("size %d %v", n, err)
	}
	if err := b.Sync(); err != nil {
		t.Fatal(err)
	}
	if d.closed {
		t.Fatal("closed")
	}
}

func TestFile(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "img"))
	if err != nil {
		t.Fatal(err)
	}
	b := volume.File(f)
	if _, ok := b.(io.Closer); ok {
		t.Fatal("File result exposes Close")
	}
	if _, err := b.WriteAt([]byte("hello"), 3); err != nil {
		t.Fatal(err)
	}
	if err := b.Sync(); err != nil {
		t.Fatal(err)
	}
	if n, err := b.Size(); n != 8 || err != nil {
		t.Fatalf("size %d %v", n, err)
	}
	p := make([]byte, 5)
	if _, err := b.ReadAt(p, 3); err != nil || string(p) != "hello" {
		t.Fatalf("got %q, %v", p, err)
	}
	// Non-overlapping parallel writes, per the io.WriterAt contract.
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := b.WriteAt([]byte{byte(i)}, int64(16+i)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	// The caller still owns f.
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	// After the owner closes, borrowed calls return errors, never panic.
	if _, err := b.Size(); err == nil {
		t.Fatal("Size after owner Close: want error")
	}
	if err := b.Sync(); err == nil {
		t.Fatal("Sync after owner Close: want error")
	}
	if _, err := b.ReadAt(p, 0); err == nil {
		t.Fatal("ReadAt after owner Close: want error")
	}
	if _, err := b.WriteAt(p, 0); err == nil {
		t.Fatal("WriteAt after owner Close: want error")
	}
}
