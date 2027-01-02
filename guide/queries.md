# Queries and indexed reads in Go

## Querying and editing a dump

Use `Select` for owned projections and `SelectIDs` when only record IDs are
needed. Both return results in query order. A projected path such as `meta.score`
is stored under the literal key `meta.score`. Missing projected fields are omitted.
`SELECT *` preserves the full record structure.

```go
func highestScores(dump *fon.Dump) ([]uint64, error) {
	return dump.SelectIDs(
		"SELECT * WHERE groupId IN (7, 8) AND score BETWEEN 10 AND 30 ORDER BY score DESC LIMIT 5",
		0,
	)
}


func incrementScores(dump *fon.Dump) (int64, error) {
	return dump.Execute("UPDATE SET score = score + 10 WHERE groupId = 7", 0)
}
```

`SELECT` supports `WHERE`, `ORDER BY` with `ASC` or `DESC`, and `LIMIT`. The
default order is increasing record ID. Predicates support comparisons, `IN`,
inclusive `BETWEEN`, `EXISTS(path)`, parentheses, `AND` and `OR`. Use
`ParseSelect` to reuse a query with `SelectCompiled`, `SelectIDsCompiled` or
`Matches`. `Matches` evaluates only the `WHERE` predicate on a single collection.
For query and edit methods, a positive `maxThreads` caps the worker count.
Zero or a negative value uses all cores.

`Execute` accepts `UPDATE SET ... WHERE ...` and `DELETE WHERE ...`, each with
optional `LIMIT`. Updates assign existing top-level scalars and preserve their
types. A failed assignment, such as integer overflow, aborts the entire edit.
`Execute` returns the affected record count. Call `SerializeToFile` to save.

## Indexed reads

`OpenIndexedFile` scans a file to build a table of record offsets and any
requested scalar field indexes. For an in-memory source, `OpenIndexedBytes`
makes its own copy of the bytes. The indexes stay in memory. File access is
read-only, and the application chooses when and which records to read.

```go
func printGroupScores(path string) error {
	var records *fon.IndexedFile
	var err error
	records, err = fon.OpenIndexedFile(path, "groupId")
	if err != nil {
		return err
	}
	defer records.Close()

	var rows []fon.Row
	rows, err = records.Select("SELECT score WHERE groupId = 37 ORDER BY score DESC LIMIT 10", 0)
	if err != nil {
		return err
	}
	var row fon.Row
	for _, row = range rows {
		defer row.Collection.Close()
	}
	for _, row = range rows {
		var score float32
		score, err = row.Collection.GetFloat("score")
		if err != nil {
			return err
		}
		fmt.Println(row.ID, score)
	}
	return nil
}
```

- `Get(id)` loads one owned record and returns `nil, nil` when the ID is absent.
  `ByteRange(id)` returns source offsets with an exclusive end.
- `Lookup(field, value)` returns IDs directly. An unavailable index reports
  `ErrNotFound`. An indexed value with zero matches yields an empty slice.
- Equality and `IN` predicates can use top-level field indexes to narrow the
  records read by `Select`. Unindexed predicates may scan the entire source.
  Result rows are owned by the caller. A full parse validates every value.
- Pass known field names when opening for one scan. `CreateIndex(field)` and
  `Execute("CREATE INDEX ON field")` add an index on demand.
- Keep the file unchanged while attached. `Detach` releases the source and
  keeps `Size`, `ByteRange` and `Lookup` available. `RebindFile` or `RebindBytes`
  checks the length and reads the source to verify its checksum before reusing
  the table. Open a new index after a source changes.

## Deferred fields

Use `LazyFile` to open a document while leaving selected values on disk.
Opening scans all bytes once and keeps an in-memory directory of top-level
fields. A byte-array source is copied in full. Use a file path for bounded
input buffering. No index or cache files are created.

```go
func updateScore() error {
    var threshold int64 = 1_048_576
    policy := &fon.LazyFields{Types: "r", Fields: []string{"history"}, Limit: &threshold}
    file, err := fon.OpenLazyFile("records.fon", policy)
    if err != nil {
        return err
    }
    defer file.Close()
    var small int64 = 65_536
    if _, err := file.Preload(&fon.LazyFields{Limit: &small}, 0); err != nil {
        return err
    }
    payload, err := file.Load(0, "payload")
    if err != nil {
        return err
    }
    payload.Close()
    if err := file.Unload(0, "payload"); err != nil {
        return err
    }
    changes, err := fon.DeserializeCollectionFromBytes([]byte("score=i:42"))
    if err != nil {
        return err
    }
    defer changes.Close()
    if err := file.Update(0, changes); err != nil {
        return err
    }
    return file.SaveNew("updated.fon")
}
```

A nil opening policy defers RAW. An explicit policy uses exactly the supplied
types. A nil preload policy selects every remaining field. Schedule background
calls in a goroutine. Calls on the same file run one at a time.

The opening policy defers RAW by default. A matching type letter, a named
field or a size above the limit defers that field. Use an empty type string
to select by name or size alone. Arrays and nested objects load as a unit.
Sizes count encoded bytes, including quotes and brackets.

Preloading selects remaining fields by type or name, then applies the
inclusive size limit to each value. Omit both filters to select all types.
Call it again without a size limit to finish loading. Earlier successful
batches remain available if a later batch fails.

Use `Fields` to inspect original offsets, sizes, types and current load
and edit flags. `Get` returns a snapshot of loaded fields. Loading one field
returns a separate one-field snapshot. `Update` replaces existing top-level
fields. Edited fields cannot be unloaded.

Keep the source unchanged. Range reads check file metadata and the selected
bytes. `Verify` checks the full source checksum. A checksum detects changes
since opening. It cannot validate a payload that was already malformed.
Decoding errors may surface only on load. Reopen after a checkout or merge.

Use `SaveNew` to stream the complete document to a new path. Unchanged bytes
are copied directly, including deferred values. Existing paths are refused.
Serializing the full document into memory allocates the complete output.
