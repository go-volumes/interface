# interface

[![Go Reference](https://pkg.go.dev/badge/github.com/go-volumes/interface.svg)](https://pkg.go.dev/github.com/go-volumes/interface)
[![License: BSD-3-Clause](https://img.shields.io/badge/license-BSD--3--Clause-blue)](LICENSE)
[![CI](https://github.com/go-volumes/interface/actions/workflows/ci.yml/badge.svg)](https://github.com/go-volumes/interface/actions/workflows/ci.yml)

The shared **block-device contract** for the go-volumes family — Go package
`volume`. A fixed-size, random-access store that higher layers read and write
through, **decoupling where the bytes live** (a pooled file volume, an S3-backed
chunk store, an NBD export, a qcow2/raw image) **from the format layered on top**
(ext4, xfs, squashfs, an OCI image, …).

Zero dependencies — standard library only (`io`). `CGO_ENABLED=0`.

## The contract

```go
// Device is a fixed-size, random-access block device.
// Writes MAY be buffered; Sync durably commits them.
type Device interface {
	io.ReaderAt           // ReadAt(p []byte, off int64) (int, error)
	io.WriterAt           // WriteAt(p []byte, off int64) (int, error)
	Size() (int64, error)
	Sync() error
	io.Closer
}
```

`Device` is deliberately the **intersection of what a real backing already
offers**: [`go-volumes/pool`](https://github.com/go-volumes/pool)'s `*Volume`
satisfies it **verbatim**.

- **`ReadOnly`** — the read-only subset (a read-only file, a squashfs/iso9660
  blob, a read-only NBD export, an OCI image). Any `Device` also satisfies it.

### Borrowed: a device on loan

```go
// Borrowed may be read, written and synced by its holder, never closed:
// the lender owns the lifetime.
type Borrowed interface {
	io.ReaderAt
	io.WriterAt
	Size() (int64, error)
	Sync() error
}
```

A library that serves a volume another component owns (an unlocked encrypted
container whose plaintext must stay in its process, a pooled volume) takes a
`Borrowed`, so it cannot close the device and the owner stays the authority
over the stop order (unmount, server stop, filesystem close, then the owner
commits and releases). Every `Device` already has this method set;
`volume.Lend(d)` returns it as a type without `Close`, and `volume.File(f)`
lends an `*os.File`. Concurrency follows
[`io.ReaderAt`](https://pkg.go.dev/io#ReaderAt) and
[`io.WriterAt`](https://pkg.go.dev/io#WriterAt): parallel `ReadAt`, and
parallel `WriteAt` on non-overlapping ranges. `Sync` may be expensive; call it
when a client asked for durability.

### Optional capabilities

A consumer type-asserts for these and degrades gracefully when a device does not
implement one:

| Interface | Capability |
|---|---|
| `Truncater` | resize in place — `Truncate(size int64)` |
| `Named` | carries a stable identifier — `Name()` |
| `ReadOnlyReporter` | reports whether it rejects writes — `ReadOnly()` |
| `Discarder` | release (TRIM/unmap) a byte range so a thin/sparse backing reclaims space |

## Where it sits

```
 format     ext4 · xfs · squashfs · OCI image      (go-filesystems)
            ─────────── Device / ReadOnly ───────────   ← this contract
 backing    pool *Volume · s3 *Store · oci image · NBD · raw/qcow2
```

`go-volumes/pool`'s `*Volume` **is** a `Device`; the `s3` and `oci` repos are
pluggable **backings** that decide where a pool's bytes actually live. A
[`go-filesystems`](https://github.com/go-filesystems) driver writes its on-disk
image through a `Device`, never caring which backing is underneath.

BSD-3-Clause.
