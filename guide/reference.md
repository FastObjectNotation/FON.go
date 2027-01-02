# FON reference for Go

## Format

Each line is one record: a comma-separated list of `key=type:value` pairs. A
`.fon` file is a sequence of records, indexed by line number (0-based), so an
empty line is an empty record.

Parsing is strict: malformed text is an error, never a guess. An integer with
trailing characters, a bool other than `0` or `1`, a missing, doubled or
trailing comma, a repeated key and an unknown escape are all rejected, and an
error in a dump names the line (`line 12: ...`).

```
name=s:"John",age=i:30,balance=d:1234.56
scores=i:[95,87,92],tags=s:["admin","user"]
user=o:{id=i:42,name=s:"Bob",addr=o:{city=s:"NY",zip=i:10001}}
items=o:[{id=i:1,qty=i:5},{id=i:2,qty=i:3}]
blob=r:"Hello"
```

### Type codes

| Code | Go type      | Example                       |
|------|--------------|-------------------------------|
| `e`  | `uint8`      | `count=e:255`                 |
| `t`  | `int16`      | `year=t:2024`                 |
| `i`  | `int32`      | `id=i:42`                     |
| `u`  | `uint32`     | `flags=u:12345`               |
| `l`  | `int64`      | `ts=l:1700000000`             |
| `g`  | `uint64`     | `big=g:18446744073709551615`  |
| `f`  | `float32`    | `ratio=f:3.14`                |
| `d`  | `float64`    | `pi=d:3.141592653589793`      |
| `s`  | `string`     | `name=s:"Hello"`              |
| `b`  | `bool`       | `active=b:1`                  |
| `r`  | `[]byte` (Z85) | `data=r:"Hello"`            |
| `o`  | `*Collection` | `user=o:{id=i:1}`            |

Every primitive and string type also has an array form (`scores=i:[1,2,3]`),
and `o` supports both nested objects (`{...}`) and arrays of objects
(`[{...},{...}]`). Bool is written as `0` or `1`; floats may be `nan`, `inf`
and `-inf`.

Strings are double-quoted and may contain any character, including U+0000. The
escapes `\n \r \t \b \f \" \\` are used, and every other control character is
written as `\uXXXX` (for example `\u0000` or `\u001B`). Parsing decodes
`\uXXXX` as well. Keys are not escaped, so a key may not contain `=`, `"`, `{`,
`}`, `[`, `]`, CR or LF; see [Editing records](records.md#editing-records).

## Install

```
go get github.com/FastObjectNotation/FON.go@latest
```

Building an application that imports this package needs a C compiler: `gcc` or
mingw-w64 on Windows, Xcode command line tools or `clang` on macOS, `gcc` on
Linux. Set `CGO_ENABLED=1`; it is the default when a C compiler is found.

**Native library.** Pre-built `fon_native` libraries are attached to each
[GitHub Release](https://github.com/FastObjectNotation/FON.go/releases). The
package does not embed linker flags, so point `CGO_LDFLAGS` at the directory
that holds the library before building an application that imports this package:

```bash
export CGO_ENABLED=1
export CGO_LDFLAGS="-L/path/to/lib -lfon_native"
```

At run time, put the directory on `PATH` on Windows, so `fon_native.dll` is
found. On Linux and macOS, add `-Wl,-rpath,/path/to/lib` to `CGO_LDFLAGS` or set
`LD_LIBRARY_PATH` (Linux) or `DYLD_LIBRARY_PATH` (macOS).

## API

### Module functions

| Function | Description |
|----------|-------------|
| `NativeVersion() string` | Version of the native library, for example `0.7.0`. |
| `SetRawUnpack(enable bool)` | Decode raw blobs while parsing. Off by default. Applies to the whole process. |
| `SetMaxDepth(depth int)` | Nesting limit used when parsing. Default 64; values below 1 are clamped to 1. |
| `DeserializeCollectionFromBytes(data []byte) (*Collection, error)` | Parse one record into a new owned collection. |
| `DeserializeDumpFromBytes(data []byte, maxThreads int) (*Dump, error)` | Parse a multi-line buffer into a new owned dump. |
| `DeserializeDumpFromFile(path string, maxThreads int) (*Dump, error)` | Read a `.fon` file into a new owned dump. A missing file reports `ResultFileNotFound`. |
| `ParseSelect(sql string) (*Select, error)` | Parse a reusable SELECT query. |
| `OpenIndexedFile(path string, fields ...string) (*IndexedFile, error)` | Open a read-only indexed source from a file. |
| `OpenIndexedBytes(data []byte, fields ...string) (*IndexedFile, error)` | Open a read-only indexed source from copied bytes. |

### Collection

| Member | Description |
|--------|-------------|
| `NewCollection() *Collection` | New empty owned collection. |
| `Close()` | Release an owned collection. |
| `Clone() (*Collection, error)` | Owned deep copy of an owned collection or a view. |
| `Size() int64` | Number of keys. |
| `Keys() ([]string, error)` | Keys in insertion order. |
| `Kind(key string) (Kind, bool)` | Type and array flag of the value under `key`; the boolean is false if the key is absent. |
| `Has(key string) bool` | Whether `key` is present. |
| `Remove(key string) (bool, error)` | Delete `key`; reports whether it was present. |
| `Get(key string) (any, error)` | Read a value whose dynamic type matches the typed getter for its kind. |
| `SerializeToBytes() ([]byte, error)` | Serialize as one record without a trailing newline. |
| `SerializeToString() (string, error)` | Same as `SerializeToBytes`, returned as a string. |
| `AddCollection(key string, child *Collection) error` | Move `child` under `key`. |
| `SetCollection(key string, child *Collection) error` | Move `child` under `key`, replacing any value there. |
| `GetCollection(key string) (*Collection, error)` | Nested view of the collection under `key`. |
| `AddCollectionArray(key string, children []*Collection) error` | Move every child under `key` as an array. |
| `SetCollectionArray(key string, children []*Collection) error` | Same as `AddCollectionArray`, replacing any value there. |
| `GetCollectionArray(key string) ([]*Collection, error)` | Nested views of every element of the collection array under `key`. |

Typed values use `Add<Kind>` (fails if the key exists), `Set<Kind>` (inserts or
replaces) and `Get<Kind>` (fails with `ErrNotFound` or `ErrTypeMismatch`):

| Kind | Go type | Methods |
|------|---------|---------|
| Byte | `uint8` | `AddByte`, `SetByte`, `GetByte` |
| Short | `int16` | `AddShort`, `SetShort`, `GetShort` |
| Int | `int32` | `AddInt`, `SetInt`, `GetInt` |
| UInt | `uint32` | `AddUInt`, `SetUInt`, `GetUInt` |
| Long | `int64` | `AddLong`, `SetLong`, `GetLong` |
| ULong | `uint64` | `AddULong`, `SetULong`, `GetULong` |
| Float | `float32` | `AddFloat`, `SetFloat`, `GetFloat` |
| Double | `float64` | `AddDouble`, `SetDouble`, `GetDouble` |
| Bool | `bool` | `AddBool`, `SetBool`, `GetBool` |
| String | `string` | `AddString`, `SetString`, `GetString` |
| Raw | `[]byte` | `AddRaw`, `SetRaw`, `GetRaw` |
| ByteArray | `[]uint8` | `AddByteArray`, `SetByteArray`, `GetByteArray` |
| ShortArray | `[]int16` | `AddShortArray`, `SetShortArray`, `GetShortArray` |
| IntArray | `[]int32` | `AddIntArray`, `SetIntArray`, `GetIntArray` |
| UIntArray | `[]uint32` | `AddUIntArray`, `SetUIntArray`, `GetUIntArray` |
| LongArray | `[]int64` | `AddLongArray`, `SetLongArray`, `GetLongArray` |
| ULongArray | `[]uint64` | `AddULongArray`, `SetULongArray`, `GetULongArray` |
| FloatArray | `[]float32` | `AddFloatArray`, `SetFloatArray`, `GetFloatArray` |
| DoubleArray | `[]float64` | `AddDoubleArray`, `SetDoubleArray`, `GetDoubleArray` |
| BoolArray | `[]bool` | `AddBoolArray`, `SetBoolArray`, `GetBoolArray` |
| StringArray | `[]string` | `AddStringArray`, `SetStringArray`, `GetStringArray` |

`Kind` is a struct with the fields `Type` (`TypeByte`, `TypeShort`, `TypeInt`,
`TypeUInt`, `TypeLong`, `TypeULong`, `TypeFloat`, `TypeDouble`, `TypeBool`,
`TypeString`, `TypeRaw` or `TypeObject`) and `Array bool`.

### Dump

| Member | Description |
|--------|-------------|
| `NewDump() *Dump` | New empty owned dump. |
| `Close()` | Release the dump. |
| `Size() int64` | Number of records. |
| `Add(id uint64, collection *Collection) error` | Move `collection` in under `id`. Fails with `ErrAlreadyExists` if the id is present. |
| `Set(id uint64, collection *Collection) error` | Move `collection` in under `id`, replacing any record with that id. |
| `Replace(id uint64, collection *Collection) error` | Move `collection` in in place of an existing record. Fails with `ErrNotFound` if the id is absent. |
| `Remove(id uint64) (bool, error)` | Delete the record with `id`; reports whether it was present. |
| `RemoveMany(ids []uint64) (int, error)` | Delete every listed id that is present; returns how many were removed. Absent and duplicate ids are ignored. |
| `Has(id uint64) bool` | Whether a record with `id` is present. |
| `Ids() ([]uint64, error)` | Ids of all records in ascending order. |
| `Get(id uint64) (*Collection, error)` | Record view of the record with `id`. Fails with `ErrNotFound` if the id is absent. |
| `Range(fn func(id uint64, c *Collection) bool) error` | Call `fn` with a record view of each record in ascending id order, until `fn` returns false. |
| `Select(sql string, maxThreads int) ([]Row, error)` | Query original IDs and owned projections in query order. |
| `SelectCompiled(query *Select, maxThreads int) ([]Row, error)` | Run a reusable query and return owned projections. |
| `SelectIDs(sql string, maxThreads int) ([]uint64, error)` | Query original IDs without copying record values. |
| `SelectIDsCompiled(query *Select, maxThreads int) ([]uint64, error)` | Run a reusable query and return IDs only. |
| `Execute(sql string, maxThreads int) (int64, error)` | Apply an atomic UPDATE or DELETE and return the affected count. |
| `SerializeToBytes(maxThreads int) ([]byte, error)` | Serialize one record per line. |
| `SerializeToFile(path string, maxThreads int) error` | Write the dump to a `.fon` file. |

### Select and IndexedFile

A `Select` has `Matches(collection *Collection) (bool, error)` and `Close()`.
Each `Row` has an `ID uint64` and an owned `Collection *Collection`.

| IndexedFile member | Description |
|--------------------|-------------|
| `Close()` | Release the source and index. |
| `Size() int64` | Number of records. |
| `Get(id uint64) (*Collection, error)` | Read one owned record, or `nil` for an absent ID. |
| `ByteRange(id uint64) (start, end uint64, found bool, err error)` | Return the source byte range, with an exclusive end. |
| `Lookup(field string, value any) ([]uint64, error)` | Look up a scalar in an index and return IDs in file order. |
| `Select(sql string, maxThreads int) ([]Row, error)` | Query the source and return owned projections. |
| `SelectCompiled(query *Select, maxThreads int) ([]Row, error)` | Run a reusable query on the source. |
| `CreateIndex(field string) error` | Build an in-memory index for one top-level scalar field. |
| `Execute(sql string) error` | Run `CREATE INDEX ON field`. |
| `Detach() error` | Close the source and retain the indexes. |
| `RebindFile(path string) error` | Reuse a detached index with identical file data. |
| `RebindBytes(data []byte) error` | Reuse a detached index with identical bytes. |

### LazyFile

[Examples and load policies](queries.md#deferred-fields) cover staged loading
and editing. Opening scans the entire source once. Only selected top-level
values are deferred. Each array or nested object is a single value.

| Operation | Behavior |
| --- | --- |
| `fon.OpenLazyFile(path, nil)` | Defers RAW by default. Select by type, name or encoded size. |
| `Get(id)` | Returns an independent snapshot of loaded fields. |
| `Fields(id)` | Reports original byte ranges and types, plus loaded and dirty flags. |
| `Load(id, key)` | Reads one field on demand and returns a one-field snapshot. |
| `Unload(id, key)` | Releases a clean value. Existing snapshots remain valid. |
| `Preload(policy, maxThreads)` | Loads matching deferred fields up to a per-value size limit and returns the count. |
| `Update(id, changes)` | Replaces existing fields in memory. |
| `Verify()` | Checks all source bytes against the original checksum. |
| `SaveNew(path)` | Streams the complete document to a new path, preserving untouched bytes. |
| `SerializeToBytes()` | Materializes the complete output in memory. |

Set `Types` to an empty string to select only by field name or size.
`Limit` defers values strictly above the threshold, including quotes or
brackets in the byte count. The application chooses when to preload.
Keep the source unchanged. Rebinding a detached record index now checks the
length and checksum before reusing offsets.

Use `*LazyFields` for the opening and preload policies. `Limit` is a pointer
to an `int64`. A nil preload policy selects all remaining fields. Close each
returned collection. Inspect `FonError.Code` using the `Result` constants.

## Build and test

Requirements: Go 1.22 or later, `cargo` with a stable toolchain, and a C compiler.

Build the native library first:

```bash
cargo build --release --manifest-path native/Cargo.toml
```

On Linux and macOS, from the repository root:

```bash
CGO_ENABLED=1 \
CGO_LDFLAGS="-L$PWD/native/target/release -lfon_native -Wl,-rpath,$PWD/native/target/release" \
go test -count=1 ./...
```

On Windows, from PowerShell in the repository root:

```powershell
$env:CGO_ENABLED = "1"
$env:CGO_LDFLAGS = "-L$PWD\native\target\release -lfon_native"
$env:PATH = "$PWD\native\target\release;" + $env:PATH
go test -count=1 ./...
```
