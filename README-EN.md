# pidmem-from-ramdump

Extract a **process minidump by PID** (or by name) from a memory image with a
single command, using the MemProcFS C-API (`vmm.so`) directly — **without FUSE
mounting** and **without building the `vmmpyc` Python binding**.

The project ships two independent implementations with identical behavior:

| Implementation | Directory | How it loads `vmm.so` |
|----------------|-----------|-----------------------|
| **Python** | `python/` | `ctypes` |
| **Go**     | `go/`     | `dlopen`/`dlsym` (cgo) at runtime |

On the same image, both versions produce a **byte-for-byte identical** minidump.

## Why this exists

The standard way to pull a process minidump out of a memory dump with MemProcFS
is a manual, multi-step chore: mount the image over FUSE, enter the mount point,
find the subfolder of the target PID, copy `minidump/minidump.dmp`, unmount.
This tool replaces all of that with a single command and requires no mounting.

## How it works

MemProcFS exposes a process minidump as a virtual file
`\pid\<pid>\minidump\minidump.dmp`. The tool:

1. loads the native `leechcore.so` and `vmm.so`;
2. initializes the VMM on the memory image (`VMMDLL_Initialize`);
3. brings up the plugins (`VMMDLL_InitializePlugins`) — the minidump is served
   by a plugin;
4. resolves the PID (a number directly, or a process name via
   `VMMDLL_PidGetFromName`);
5. reads the virtual file in 16 MB chunks (`VMMDLL_VfsReadU`) and writes it out.

## Usage

```bash
# Python
python3 python/pidmem-from-ramdump.py --mpf-dir DIR <image> <pid|name.exe> <out.dmp>

# Go (after building, see BUILD-EN.md)
./go/pidmem-from-ramdump -mpf-dir DIR <image> <pid|name.exe> <out.dmp>
```

- `<image>` — raw / crashdump / any other format supported by LeechCore.
- `<pid|name.exe>` — a numeric PID **or** a process name (e.g. `lsass.exe`).
- `<out.dmp>` — where to write the minidump.
- `--mpf-dir` / `-mpf-dir` — the directory with `vmm.so`/`leechcore.so`.
  **Required**: set via the flag or the `MPF_DIR` environment variable. There is
  no default path.

Example:

```bash
export MPF_DIR=/opt/memprocfs
python3 python/pidmem-from-ramdump.py winpmem-win11.raw lsass.exe out.dmp
# OK: PID 1016 -> out.dmp (84860928 bytes)
```

The result is an ordinary minidump (`MDMP` signature). If the module code in the
image is zeroed out (typical for dumps taken from physical RAM), it can be
repaired with the minidump-fixing tools from
<https://github.com/hvprvtr/lsass-from-ram-fix> before feeding it to pypykatz.

## Dependencies

- **Runtime:** the native `vmm.so` and `leechcore.so` from MemProcFS. This is the
  main dependency; the tools themselves are trivial. See [INSTALL-EN.md](INSTALL-EN.md)
  for details.
- **Python:** 3.8+, standard library only (no pip packages).
- **Go:** 1.22+ with cgo (a system C compiler is needed) — for building only.

> amd64 only: `vmm.so`/`leechcore.so` are built for x86_64.

## Architecture

In both implementations the native boundary (`vmm.so`) is hidden behind an
interface, and all application logic is pure and testable without the native
library and without a real dump:

- **Python** — a module with the functions `build_init_argv`,
  `minidump_vfs_path`, `resolve_pid`, `dump_minidump`; the native part is the
  `Vmm` class.
- **Go** — the `mpfdump` package (`BuildInitArgs`, `MinidumpVfsPath`,
  `ResolvePID`, `DumpMinidump`, the `VfsReader` interface); the native part lives
  in `cmd/pidmem-from-ramdump`.

## Three non-obvious points (important when modifying)

1. **`argv[0]` for `VMMDLL_Initialize` is an option, not the program name.**
   The library parses the entire argument array, including index zero (the
   memprocfs binary itself puts `-printf` there). If you put the program name
   there, initialization silently returns `NULL`.
2. **`VMMDLL_InitializePlugins` is required.** The minidump is served by a
   plugin; without initializing plugins the `minidump` directory simply does not
   exist.
3. **The VFS path uses backslashes** (`\pid\..\minidump\minidump.dmp`). The
   variant with `/` returns `0xC0000098 (FILE_INVALID)`.

## Tests

```bash
cd python && python3 -m unittest        # unit and "angry" tests
cd go && go test ./...                  # the same for Go
```

The native `vmm.so` and a real image are **not needed** for tests — the native
boundary is mocked. There is an optional live end-to-end test that skips itself
when the environment variables are unset. See [INSTALL-EN.md](INSTALL-EN.md) for
how to run it.

## Documentation

- [BUILD-EN.md](BUILD-EN.md) — building the Python and Go variants and the native
  libraries.
- [INSTALL-EN.md](INSTALL-EN.md) — installation on a clean Ubuntu 24.04,
  dependencies, verification.

*(Russian versions: [README.md](README.md), [BUILD.md](BUILD.md),
[INSTALL.md](INSTALL.md).)*
