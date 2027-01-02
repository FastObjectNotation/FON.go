# FON for Go

[![CI](https://github.com/FastObjectNotation/FON.go/actions/workflows/ci.yml/badge.svg)](https://github.com/FastObjectNotation/FON.go/actions/workflows/ci.yml)

Fast Object Notation (FON) is a text format for typed records. Each line is one record, and each
field uses `key=type:value`. A file can contain different kinds of records.

```text
id=i:42,name=s:"Ada",active=b:1
id=i:43,name=s:"Lin",active=b:0
```

Here `i` means a 32-bit integer, `s` a string, and `b` a boolean. FON also
supports other numeric types, nested records, arrays and binary data encoded
as Z85. Separate lines let Git merge edits to different records.

## Install

```sh
go get github.com/FastObjectNotation/FON.go@latest
```

The Go package uses cgo. Install a C compiler and download the native library
for your platform from [GitHub Releases](https://github.com/FastObjectNotation/FON.go/releases/latest).
Set `CGO_ENABLED=1` and `CGO_LDFLAGS="-L/path/to/lib -lfon_native"`.
See the [linker and runtime setup](https://github.com/FastObjectNotation/FON.go/blob/master/guide/reference.md#install).

## Read and write a record

```go
package main

import (
    "fmt"
    "log"

    fon "github.com/FastObjectNotation/FON.go"
)


func main() {
    var line []byte = []byte(`id=i:42,name=s:"Ada",active=b:1`)
    var record *fon.Collection
    var err error
    record, err = fon.DeserializeCollectionFromBytes(line)
    if err != nil {
        log.Fatal(err)
    }
    defer record.Close()
    if err = record.SetBool("active", false); err != nil {
        log.Fatal(err)
    }
    line, err = record.SerializeToBytes()
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(string(line))
}
```

Use `fon.DeserializeDumpFromFile(path, 0)` to load an editable dump.
Use `fon.OpenIndexedFile(path, "id")` for read-only access by ID or query.

Use `fon.OpenLazyFile(path, nil)` to leave RAW fields on disk after an initial scan.
[Deferred fields](https://github.com/FastObjectNotation/FON.go/blob/master/guide/queries.md#deferred-fields)
can also be selected by name or size. Load them on demand and save edits
without loading the remaining values into memory.

## Documentation

- [Reading, writing and editing records](https://github.com/FastObjectNotation/FON.go/blob/master/guide/records.md)
- [Queries and indexed reads](https://github.com/FastObjectNotation/FON.go/blob/master/guide/queries.md)
- [Format, API and build instructions](https://github.com/FastObjectNotation/FON.go/blob/master/guide/reference.md)
