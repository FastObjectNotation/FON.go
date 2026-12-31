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
  reuses the table without rescanning. Rebind checks the length only, so use
  identical bytes including line endings. Open a new index after a source changes.
