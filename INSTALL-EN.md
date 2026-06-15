# Installation on a clean Ubuntu 24.04 (amd64)

Instructions for both variants of the tool (`python/` and `go/`). The tools
themselves are trivial — the bulk of the weight is in the runtime dependency
**MemProcFS** (`vmm.so` + `leechcore.so`), which both versions load dynamically.

For building from source (the Go binary, the native libraries) see
[BUILD-EN.md](BUILD-EN.md); for a general overview see [README-EN.md](README-EN.md).

Native library dependencies (per `ldd`):

| Library | Depends on |
|---------|-----------|
| `leechcore.so` | `libusb-1.0`, `libudev1`, `libcap2`, `libc` |
| `vmm.so`       | `leechcore.so`, `libm`, `libusb-1.0`, `libudev1`, `libcap2`, `libc` |
| go binary      | `libc` only (libdl is already in glibc); `vmm.so` is picked up at runtime |

> amd64 only — `vmm.so`/`leechcore.so` are built for x86_64.
> They must come from a **patched** 5.17 build (official releases block the
> lsass dump again).

---

## 1. System packages

```bash
sudo apt update

# Runtime for the MemProcFS native libraries — needed for BOTH tools
# (libudev1 and libcap2 are already in the base Ubuntu):
sudo apt install -y libusb-1.0-0 git

# Only for the Go variant (cgo build):
sudo apt install -y golang-go build-essential
```

Python 3.12 is already installed on Ubuntu 24.04 — for the Python tool nothing
needs to be installed (there are no pip dependencies, see
`python/requirements.txt`).

---

## 2. MemProcFS native libraries

### Option A — copy a ready-made `files/` (fast, recommended)

From a working host, transfer the `files/` directory of the patched build into,
for example, `/opt/memprocfs`:

```bash
sudo mkdir -p /opt/memprocfs
rsync -a user@old-host:/opt/memprocfs/memprocfs-5.17/build/MemProcFS/files/ /opt/memprocfs/
```

The minimum needed: `vmm.so`, `leechcore.so`, `info.db`, `Symbols/` (plugins and
the python wrapper are not needed — the minidump module is built into `vmm.so`).
The tools load `leechcore.so` first and globally, so the baked-in rpath in
`vmm.so` does not matter.

### Option B — build from source with the patch

See [BUILD-EN.md](BUILD-EN.md), the "MemProcFS native libraries" section.

---

## 3. MemProcFS directory

```bash
export MPF_DIR=/opt/memprocfs        # so you don't have to repeat --mpf-dir/-mpf-dir
```

---

## 4. Python variant

No build needed:

```bash
python3 python/pidmem-from-ramdump.py --mpf-dir /opt/memprocfs \
    /path/to/image.raw lsass.exe out.dmp
# the MemProcFS directory is required: the --mpf-dir flag or the MPF_DIR variable
```

---

## 5. Go variant

```bash
cd go
go build -trimpath -ldflags "-s -w" -o pidmem-from-ramdump ./cmd/pidmem-from-ramdump
./pidmem-from-ramdump -mpf-dir /opt/memprocfs /path/to/image.raw lsass.exe out.dmp
# -mpf-dir is required (or MPF_DIR)
```

If you don't want to install Go on the target host — build the binary once
anywhere and just copy it: at runtime it only needs `libc` and the same
`vmm.so`/`leechcore.so` (the `libusb-1.0-0` package).

---

## 6. Verification

```bash
./go/pidmem-from-ramdump                   # prints usage
python3 python/pidmem-from-ramdump.py ...  # OK: PID <n> -> out.dmp (<N> bytes)
xxd -l4 out.dmp                            # should be 'MDMP'
```

Tests on a new host (the native `vmm.so` and an image are not needed — the
boundary is mocked):

```bash
cd python && python3 -m unittest
cd go && go test ./...
# optional live end-to-end (skips itself without the variables):
MPF_TEST_IMAGE=/path/to/image.raw MPF_TEST_PID=lsass.exe \
    MPF_DIR=/opt/memprocfs python3 -m unittest test_pidmem_from_ramdump.TestLiveEndToEnd
```

---

## Fine points

- `MPF_DIR` is more convenient than specifying `--mpf-dir`/`-mpf-dir` every time.
- The `libpdbcrust.so / Partial offline fallback symbols` warning is normal and
  does not affect minidump extraction.
- If the module code in the resulting dump is zeroed out (typical for dumps taken
  from physical RAM), it can be repaired with the minidump-fixing tools from
  <https://github.com/hvprvtr/lsass-from-ram-fix> before running pypykatz.

---

*(Russian version: [INSTALL.md](INSTALL.md).)*
