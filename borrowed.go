package volume

import (
	"io"
	"os"
)

// Borrowed is a [Device] on loan: the holder may read, write and sync it, and
// has NO Close. The lender (the vault, the pool, whoever opened it) owns the
// lifetime and decides when the device is released, so a library that serves
// the device (a file server, an image viewer) can never close it from under
// its owner.
//
// A typical lender is an unlocked encrypted container: it decrypts on the
// fly, decrypted bytes never leave the lender's process, and the stop order is
// unmount, server stop, filesystem close, then the lender commits and wipes.
// That order only holds if the borrower cannot short-circuit it, which is why
// Close is absent from the method set rather than documented as "do not call".
//
// Ownership contract:
//
//   - The borrower MUST NOT close, wipe or otherwise release the device, and
//     MUST NOT type-assert it to [io.Closer] to do so. Adapters in this package
//     return a type whose method set has no Close.
//   - The lender MUST keep the device usable until every borrower has stopped
//     (all in-flight calls returned). After the lender releases it, calls
//     return an error; they must not panic and must not touch freed memory.
//   - Sync may be expensive (a journal write plus several fsyncs for an
//     encrypted container, a network round trip for a remote store).
//     Borrowers should call it when a durability promise to their own client
//     requires it (a flush the client asked for), not after every write.
//     Sync returning nil means every write that returned before the call is
//     durable.
//   - Size is the current size in bytes; an error means it could not be read
//     and is not a size of zero. The borrower reads it once and passes it on
//     (for example to a filesystem's OpenReader(r, size)) unless the device
//     is known to resize.
//
// Concurrency follows the standard library contract: "Clients of ReadAt can
// execute parallel ReadAt calls on the same input source" and "Clients of
// WriteAt can execute parallel WriteAt calls on the same destination if the
// ranges do not overlap" (https://pkg.go.dev/io#ReaderAt,
// https://pkg.go.dev/io#WriterAt). Implementations must be safe for those
// parallel calls. Overlapping writes, or a read overlapping a write, are
// ordered by the borrower, not the device. Sync and Size may be called
// concurrently with ReadAt and WriteAt. As in package io, ReadAt and WriteAt
// must not retain p.
type Borrowed interface {
	io.ReaderAt // ReadAt(p []byte, off int64) (n int, err error)
	io.WriterAt // WriteAt(p []byte, off int64) (n int, err error)

	// Size reports the device's current size in bytes.
	Size() (int64, error)

	// Sync durably commits writes made so far. It may be expensive.
	Sync() error
}

// Every [Device] has the Borrowed method set; the converse is false.
var _ Borrowed = Device(nil)

type lent struct{ d Borrowed }

func (l lent) ReadAt(p []byte, off int64) (int, error)  { return l.d.ReadAt(p, off) }
func (l lent) WriteAt(p []byte, off int64) (int, error) { return l.d.WriteAt(p, off) }
func (l lent) Size() (int64, error)                     { return l.d.Size() }
func (l lent) Sync() error                              { return l.d.Sync() }

// Lend returns d as a [Borrowed]: same bytes, no way to close it. The returned
// value is a distinct type, so a type assertion to [io.Closer] fails. The
// caller keeps d and remains responsible for closing it.
func Lend(d Borrowed) Borrowed { return lent{d} }

// file adapts an *os.File without exposing Close.
type file struct{ f *os.File }

func (b file) ReadAt(p []byte, off int64) (int, error)  { return b.f.ReadAt(p, off) }
func (b file) WriteAt(p []byte, off int64) (int, error) { return b.f.WriteAt(p, off) }
func (b file) Sync() error                              { return b.f.Sync() }
func (b file) Size() (int64, error) {
	st, err := b.f.Stat()
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

// File lends an open *os.File as a [Borrowed], for tests and for servers that
// are handed a path. The caller keeps f and closes it. A file opened
// read-only makes WriteAt fail with the OS error; it is not a read-only
// device. Block devices report size 0 through Stat; use a device-aware
// Borrowed for those.
func File(f *os.File) Borrowed { return file{f} }
