package fon_test

import (
	"errors"
	"math"
	"slices"
	"testing"

	fon "github.com/FastObjectNotation/FON.go"
)

const canvasQuery string = "SELECT meta.x WHERE canvasId IN (7, 8) AND meta.x BETWEEN 10 AND 30 " +
	"ORDER BY meta.x DESC LIMIT 2"

func TestDumpSelectAndSelectIDs(t *testing.T) {
	var dump *fon.Dump = fon.NewDump()
	defer dump.Close()

	type sourceRow struct {
		id   uint64
		text string
	}
	var input []sourceRow = []sourceRow{
		{1, "canvasId=i:7,meta=o:{x=i:10}"},
		{2, "canvasId=i:9,meta=o:{x=i:20}"},
		{3, "canvasId=i:7,meta=o:{x=i:15}"},
		{math.MaxUint64, "canvasId=i:8,meta=o:{x=i:30}"},
	}
	for _, entry := range input {
		var record *fon.Collection
		var err error
		record, err = fon.DeserializeCollectionFromBytes([]byte(entry.text))
		mustNoErr(t, err)
		mustNoErr(t, dump.Add(entry.id, record))
	}

	var query *fon.Select
	var err error
	query, err = fon.ParseSelect(canvasQuery)
	mustNoErr(t, err)
	defer query.Close()

	var ids []uint64
	ids, err = dump.SelectIDsCompiled(query, 2)
	mustNoErr(t, err)
	var expectedIDs []uint64 = []uint64{math.MaxUint64, 3}
	if !slices.Equal(ids, expectedIDs) {
		t.Fatalf("compiled selection IDs = %v, want %v", ids, expectedIDs)
	}
	ids, err = dump.SelectIDs(canvasQuery, 0)
	mustNoErr(t, err)
	if !slices.Equal(ids, expectedIDs) {
		t.Fatalf("SQL selection IDs = %v, want %v", ids, expectedIDs)
	}

	var record *fon.Collection
	record, err = dump.Get(1)
	mustNoErr(t, err)
	var matches bool
	matches, err = query.Matches(record)
	expectValue(t, "predicate ignores LIMIT", matches, err, true)

	var rows []fon.Row
	rows, err = dump.Select(canvasQuery, 0)
	mustNoErr(t, err)
	if len(rows) != 2 || rows[0].ID != math.MaxUint64 || rows[1].ID != 3 {
		t.Fatalf("unexpected selected rows: %v", rows)
	}
	defer rows[0].Collection.Close()
	defer rows[1].Collection.Close()
	dump.Close()
	var x int32
	x, err = rows[0].Collection.GetInt("meta.x")
	expectValue(t, "owned projected path after dump close", x, err, 30)
	if rows[0].Collection.Has("canvasId") || rows[0].Collection.Has("meta") {
		t.Fatal("projection includes unrequested keys")
	}
	_, err = query.Matches(record)
	if !errors.Is(err, fon.ErrClosed) {
		t.Fatalf("Matches on closed record view = %v, want ErrClosed", err)
	}
}

func TestDumpExecuteIsAtomicAndInvalidatesViews(t *testing.T) {
	var dump *fon.Dump
	var err error
	var source []byte = []byte("group=i:7,n=i:10,meta=o:{x=i:1}\ngroup=i:7,n=e:255\ngroup=i:9,meta=o:{x=i:3}\n")
	dump, err = fon.DeserializeDumpFromBytes(source, 0)
	mustNoErr(t, err)
	defer dump.Close()

	var record, nested, otherRecord, otherNested *fon.Collection
	record, err = dump.Get(0)
	mustNoErr(t, err)
	nested, err = record.GetCollection("meta")
	mustNoErr(t, err)
	otherRecord, err = dump.Get(2)
	mustNoErr(t, err)
	otherNested, err = otherRecord.GetCollection("meta")
	mustNoErr(t, err)

	var affected int64
	affected, err = dump.Execute("UPDATE SET n = n + 1 WHERE group = 7", 2)
	expectCode(t, err, fon.ResultInvalidArgument)
	if affected != 0 {
		t.Fatalf("failed update affected %d rows, want 0", affected)
	}
	var value int32
	value, err = record.GetInt("n")
	expectValue(t, "failed update preserves earlier record", value, err, 10)
	value, err = nested.GetInt("x")
	expectValue(t, "failed update preserves nested view", value, err, 1)

	affected, err = dump.Execute("UPDATE SET n = n + 5 WHERE group = 7 LIMIT 1", 0)
	expectValue(t, "affected by UPDATE", affected, err, 1)
	value, err = record.GetInt("n")
	expectValue(t, "existing record view sees update", value, err, 15)
	_, err = nested.GetInt("x")
	if !errors.Is(err, fon.ErrStaleView) {
		t.Fatalf("updated nested view = %v, want ErrStaleView", err)
	}
	var query *fon.Select
	query, err = fon.ParseSelect("SELECT x WHERE x = 1")
	mustNoErr(t, err)
	defer query.Close()
	_, err = query.Matches(nested)
	if !errors.Is(err, fon.ErrStaleView) {
		t.Fatalf("Matches on stale nested view = %v, want ErrStaleView", err)
	}
	value, err = otherNested.GetInt("x")
	expectValue(t, "unaffected nested view", value, err, 3)

	affected, err = dump.Execute("DELETE WHERE group = 7", 1)
	expectValue(t, "affected by DELETE", affected, err, 2)
	_, err = record.GetInt("n")
	if !errors.Is(err, fon.ErrStaleView) {
		t.Fatalf("deleted record view = %v, want ErrStaleView", err)
	}
	value, err = otherNested.GetInt("x")
	expectValue(t, "nested view of retained record", value, err, 3)
}

func TestSelectRejectsMalformedSQLAndClosedQuery(t *testing.T) {
	var query *fon.Select
	var err error
	query, err = fon.ParseSelect("SELECT WHERE )")
	if err == nil || query != nil {
		t.Fatalf("malformed query returned (%v, %v)", query, err)
	}
	query, err = fon.ParseSelect("SELECT *")
	mustNoErr(t, err)
	query.Close()
	query.Close()

	var dump *fon.Dump = fon.NewDump()
	defer dump.Close()
	_, err = dump.SelectCompiled(query, 1)
	if !errors.Is(err, fon.ErrClosed) {
		t.Fatalf("SelectCompiled on closed query = %v, want ErrClosed", err)
	}
}
