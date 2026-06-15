# Building

The project has two implementations. The tools themselves are trivial — the bulk
of the weight is in the runtime dependency **MemProcFS** (`vmm.so` +
`leechcore.so`), which both versions load dynamically and which **is not involved
in the build**.

> amd64 only: `vmm.so`/`leechcore.so` are built for x86_64.

For installing the system packages and the native libraries, see
[INSTALL-EN.md](INSTALL-EN.md).

---

## Python variant

No build is **required** — it is a script on the pure standard library
(`ctypes`, `argparse`, `os`, `sys`). There are no third-party pip packages
(see `python/requirements.txt`). Python 3.8+ is enough:

```bash
python3 python/pidmem-from-ramdump.py --mpf-dir DIR <image> <pid|name.exe> <out.dmp>
```

---

## Go variant

The binary is built via cgo (a system C compiler is needed: `build-essential`).
The native `vmm.so`/`leechcore.so` are **not needed** for the build — they are
loaded at runtime via `dlopen`; at link time only `-ldl` is required (it ships
with glibc).

```bash
cd go
go build -trimpath -ldflags "-s -w" -o pidmem-from-ramdump ./cmd/pidmem-from-ramdump
```

- `-trimpath` — strips absolute paths from the binary.
- `-ldflags "-s -w"` — drops the symbol tables and DWARF, reducing the size.

Run:

```bash
./pidmem-from-ramdump -mpf-dir DIR <image> <pid|name.exe> <out.dmp>
```

### Build once — run anywhere

You can build the binary on any host with Go and simply copy it to the target:
at runtime it only needs `libc` and the same `vmm.so`/`leechcore.so` (the system
package `libusb-1.0-0`). Installing Go on the target host is not required.

Module: `pidmem-from-ramdump`, requires **Go 1.22+** (see `go/go.mod`).

---

## MemProcFS native libraries (optional, from source)

If you don't have a ready-made `files/` directory, the libraries can be built
from source. Clone LeechCore + MemProcFS **5.17**, apply the patch that removes
the lsass dump block (official releases brought it back), and build:

```bash
sudo apt install -y build-essential libusb-1.0-0-dev pkg-config
cd <MemProcFS_source_root>          # the directory containing the vmm/ subfolder
patch -p1 < /path/to/remove-lsass-backdoor-5.17.patch
cd vmm && make                      # artifacts appear in ../files/
```

The minimum needed: `vmm.so`, `leechcore.so`, `info.db`, `Symbols/`.

---

## Tests

```bash
cd python && python3 -m unittest        # unit and "angry" tests (Bugayenko style)
cd go && go test ./...
```

The native `vmm.so` and a real image are **not needed** — the native boundary is
mocked.

Optional live end-to-end test (skips itself when the variables are unset):

```bash
MPF_TEST_IMAGE=/path/to/image.raw MPF_TEST_PID=lsass.exe \
    MPF_DIR=/opt/memprocfs \
    python3 -m unittest test_pidmem_from_ramdump.TestLiveEndToEnd -v
```

The "angry" tests cover edge cases: `argv[0]` as an option, a path with
backslashes only, an empty/negative/non-numeric PID, a resolver returning 0 or
raising an exception, an empty dump (nothing is written), reader/writer errors,
a zero/negative chunk, a "lazy" short reader (the dump must not be truncated).

---

*(Russian version: [BUILD.md](BUILD.md).)*
