# Records in Go

## A single record

```go
package main

import (
	"fmt"

	fon "github.com/FastObjectNotation/FON.go"
)

func main() {
	c := fon.NewCollection()
	defer c.Close()

	c.AddInt("id", 42)
	c.AddString("name", "Test Item")
	c.AddDouble("price", 99.99)

	data, _ := c.SerializeToBytes()
	fmt.Println(string(data))
	// id=i:42,name=s:"Test Item",price=d:99.99

	parsed, _ := fon.DeserializeCollectionFromBytes(data)
	defer parsed.Close()

	id, _ := parsed.GetInt("id")
	name, _ := parsed.GetString("name")
	fmt.Printf("id=%d name=%s\n", id, name)
}
```

## Many records

```go
dump := fon.NewDump()
defer dump.Close()

for i := 0; i < 1000; i++ {
	row := fon.NewCollection()
	row.AddInt("id", int32(i))
	row.AddString("text", fmt.Sprintf("row %d", i))
	dump.Add(uint64(i), row)
	// dump now owns row; do not close it
}

serialized, _ := dump.SerializeToBytes(0) // 0 = use all cores

dump2, _ := fon.DeserializeDumpFromBytes(serialized, 0)
defer dump2.Close()

record, _ := dump2.Get(0)
// record is a view owned by dump2; do not close it
text, _ := record.GetString("text")
fmt.Println(text) // row 0
```

## Nested objects and arrays of objects

```go
address := fon.NewCollection()
address.AddString("city", "NY")
address.AddInt("zip", 10001)

user := fon.NewCollection()
defer user.Close()

user.AddInt("id", 42)
user.AddString("name", "Bob")
user.AddCollection("addr", address) // address is moved into user; do not close it

items := make([]*fon.Collection, 0, 2)
for i := int32(1); i <= 2; i++ {
	item := fon.NewCollection()
	item.AddInt("id", i)
	item.AddInt("qty", 5-i)
	items = append(items, item)
}
user.AddCollectionArray("items", items) // every item is moved into user

addr, _ := user.GetCollection("addr") // nested view; do not close it
city, _ := addr.GetString("city")
fmt.Println(city) // NY

views, _ := user.GetCollectionArray("items")
qty, _ := views[1].GetInt("qty")
fmt.Println(qty) // 3
```

## Editing records

Fields are added with `Add<Kind>`, which fails if the key exists, and written
with `Set<Kind>`, which inserts or replaces. Records of a dump follow the same
rules with `Add`, `Set` and `Replace` (which requires the id to exist).

```go
c := fon.NewCollection()
defer c.Close()

c.AddInt("count", 1)
c.SetInt("count", 2)
c.SetString("name", "Ada")

if err := c.AddInt("count", 3); errors.Is(err, fon.ErrAlreadyExists) {
	fmt.Println("count already exists")
}

removed, _ := c.Remove("name")
fmt.Println(removed) // true

d := fon.NewDump()
defer d.Close()

row := fon.NewCollection()
row.AddInt("v", 1)
d.Add(10, row) // d owns row now

replacement := fon.NewCollection()
replacement.AddInt("v", 2)
d.Replace(10, replacement) // fails with ErrNotFound if id 10 is absent

rec, _ := d.Get(10)
rec.SetInt("v", 3) // a record view stays valid after its own edits

gone, _ := d.Remove(10)
fmt.Println(gone) // true
count, _ := d.RemoveMany([]uint64{10, 11})
fmt.Println(count) // 0: id 10 is already gone and id 11 was never added
```

Ids are stable while the dump is in memory. Serializing writes one line per
record in ascending id order, and deserializing numbers the lines from 0. A dump
with ids 5 and 9 is saved as two lines and loads back with ids 0 and 1.

A key that contains `=`, `"`, `{`, `}`, `[`, `]`, CR or LF is rejected with a
`*FonError` whose `Code` is `ResultInvalidArgument`. A value passed with such a
key stays owned by the caller.

## Binary data and parse options

```go
c := fon.NewCollection()
defer c.Close()

c.AddRaw("blob", []byte{0x86, 0x4f, 0xd2, 0x6f})

serialized, _ := c.SerializeToString()
fmt.Println(serialized) // blob=r:"Hello"

data, _ := c.GetRaw("blob")
fmt.Println(data) // [134 79 210 111]

fon.SetMaxDepth(128)   // nesting limit used when parsing; default 64, at most 128
fon.SetRawUnpack(true) // decode raw blobs while parsing; default off
```

Raw values are written as Z85 text, five ASCII characters per four bytes (a
length that is not a multiple of four is padded and marked with one extra
digit), and `GetRaw` always returns the decoded bytes. Both parse settings apply to the
whole process. Dump serialization and deserialization take a `maxThreads`
argument: 0 or less uses all cores, and a positive value caps the threads used
by that call.

## Memory and lifetime

**Owned values.** `NewCollection`, `Clone` and `DeserializeCollectionFromBytes`
return owned collections. So do `IndexedFile.Get` and each collection from
`Dump.Select` and `IndexedFile.Select`, including their compiled variants.
`NewDump`, `DeserializeDumpFromBytes` and
`DeserializeDumpFromFile` return owned dumps. Owned values hold native memory,
so call `Close` when you are done with them. The garbage collector releases an
unreachable owned value as well, but when that happens is not defined. Call
`Close` on a parsed `Select` and an `IndexedFile` when finished. Each selected
collection remains usable after its source and query are closed.

**Views.** `Dump.Get` and `Dump.Range` return record views. `GetCollection` and
`GetCollectionArray` return nested views. A view never owns memory: do not close
it, and do not insert it into another container. Call `Clone` on a view to get
an owned copy. A view keeps its owner (the dump, or the owned root collection)
reachable for as long as the view is in use.

**Moving values into containers.** Passing an owned collection to
`AddCollection`, `SetCollection`, `AddCollectionArray`, `SetCollectionArray`,
`Dump.Add`, `Dump.Set` or `Dump.Replace` moves it into the container. On success
the moved value is unusable and reports `ErrClosed`, so do not close it. On
error the caller keeps ownership and the value stays usable. A view cannot be
inserted (call `Clone` first), a collection cannot be inserted into itself or
into its own nested view, and the same collection cannot appear twice in one
array.

**Stale views.** A record view stays valid through edits to its own record and
through edits to other records. After its record is removed or replaced, it
returns an error matching `ErrStaleView`. A nested view becomes stale when any
field of its record changes, or, for a nested view of an owned root collection,
when that root is changed. Editing through a nested view keeps that view valid
and makes the other nested views of the same parent stale. When an access reports `ErrStaleView`, get a
new view from the parent.

**Closing.** Closing a dump, or an owned root collection, makes its views report
`ErrClosed`. `Close` does nothing on a view or on a value that was moved into a
container.

**Goroutines.** Use a `Dump`, `IndexedFile` or collection tree from one goroutine
at a time. Close a parsed query only after all uses of it have completed.

**Errors.** Failures are reported as `error` values that work with `errors.Is`:
an absent key or id matches `ErrNotFound`, a wrong type matches
`ErrTypeMismatch`, adding an existing key or id matches `ErrAlreadyExists`, a
stale view matches `ErrStaleView`, and use after close or move matches
`ErrClosed`. Other failures (parse, write, file, invalid argument) are
`*FonError` values with a `Code` and a `Message`.
