package fon_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	fon "github.com/FastObjectNotation/FON.go"
)

const firstCanvasLine string = "canvasId=i:7,meta=o:{x=i:10},layer=s:\"ink\"\r\n"

const canvasSource string = firstCanvasLine +
	"canvasId=i:9,meta=o:{x=i:20},layer=s:\"guide\",enabled=b:0\r\n" +
	"canvasId=i:7,meta=o:{x=i:15},layer=s:\"ink\"\r\n" +
	"canvasId=i:8,meta=o:{x=i:30},layer=s:\"ink\",enabled=b:1"

func TestIndexedPathReadsAndSelectsWithoutWriting(t *testing.T) {
	var dir string = t.TempDir()
	var path string = filepath.Join(dir, "drawing.fon")
	mustNoErr(t, os.WriteFile(path, []byte(canvasSource), 0600))

	var indexed *fon.IndexedFile
	var err error
	indexed, err = fon.OpenIndexedFile(path, "canvasId")
	mustNoErr(t, err)
	defer indexed.Close()
	if indexed.Size() != 4 {
		t.Fatalf("Size() = %d, want 4", indexed.Size())
	}
	var record *fon.Collection
	record, err = indexed.Get(0)
	mustNoErr(t, err)
	defer record.Close()
	var missing *fon.Collection
	missing, err = indexed.Get(4)
	if missing != nil || err != nil {
		t.Fatalf("missing row returned (%v, %v), want (nil, nil)", missing, err)
	}
	var start, end uint64
	var found bool
	start, end, found, err = indexed.ByteRange(0)
	mustNoErr(t, err)
	if start != 0 || end != uint64(len(firstCanvasLine)) || !found {
		t.Fatalf("first record range = (%d, %d, %t), want (0, %d, true)", start, end, found, len(firstCanvasLine))
	}
	start, end, found, err = indexed.ByteRange(4)
	mustNoErr(t, err)
	if start != 0 || end != 0 || found {
		t.Fatalf("missing range = (%d, %d, %t), want (0, 0, false)", start, end, found)
	}

	var ids []uint64
	ids, err = indexed.Lookup("canvasId", int64(7))
	mustNoErr(t, err)
	if !slices.Equal(ids, []uint64{0, 2}) {
		t.Fatalf("canvasId 7 lookup = %v, want [0 2]", ids)
	}
	ids, err = indexed.Lookup("canvasId", uint8(19))
	mustNoErr(t, err)
	if ids == nil || len(ids) != 0 {
		t.Fatalf("unmatched scalar returned %v, want an empty slice", ids)
	}
	_, err = indexed.Lookup("layer", "guide")
	if !errors.Is(err, fon.ErrNotFound) {
		t.Fatalf("missing index returned %v, want ErrNotFound", err)
	}
	mustNoErr(t, indexed.CreateIndex("layer"))
	ids, err = indexed.Lookup("layer", "guide")
	mustNoErr(t, err)
	if !slices.Equal(ids, []uint64{1}) {
		t.Fatalf("layer lookup = %v, want [1]", ids)
	}
	mustNoErr(t, indexed.Execute("CREATE INDEX ON enabled"))
	ids, err = indexed.Lookup("enabled", true)
	mustNoErr(t, err)
	if !slices.Equal(ids, []uint64{3}) {
		t.Fatalf("enabled lookup = %v, want [3]", ids)
	}

	var query *fon.Select
	query, err = fon.ParseSelect(canvasQuery)
	mustNoErr(t, err)
	defer query.Close()
	var matched bool
	matched, err = query.Matches(record)
	expectValue(t, "index row predicate", matched, err, true)
	var rows []fon.Row
	rows, err = indexed.SelectCompiled(query, 2)
	mustNoErr(t, err)
	if len(rows) != 2 || rows[0].ID != 3 || rows[1].ID != 2 {
		t.Fatalf("unexpected indexed rows: %v", rows)
	}
	defer rows[0].Collection.Close()
	defer rows[1].Collection.Close()
	indexed.Close()
	var x int32
	x, err = rows[0].Collection.GetInt("meta.x")
	expectValue(t, "owned projection after index close", x, err, 30)
	x, err = record.GetInt("canvasId")
	expectValue(t, "owned record after index close", x, err, 7)

	var entries []os.DirEntry
	entries, err = os.ReadDir(dir)
	mustNoErr(t, err)
	if len(entries) != 1 || entries[0].Name() != "drawing.fon" {
		t.Fatalf("unexpected directory contents after indexed reads: %v", entries)
	}
	var saved []byte
	saved, err = os.ReadFile(path)
	mustNoErr(t, err)
	if !bytes.Equal(saved, []byte(canvasSource)) {
		t.Fatal("indexed operation changed the source file")
	}
}

func TestIndexedBytesDetachAndRebind(t *testing.T) {
	var source []byte = []byte(canvasSource)
	var indexed *fon.IndexedFile
	var err error
	indexed, err = fon.OpenIndexedBytes(source, "canvasId")
	mustNoErr(t, err)
	defer indexed.Close()
	clear(source)
	var rows []fon.Row
	rows, err = indexed.Select("SELECT canvasId WHERE canvasId = 9", 1)
	mustNoErr(t, err)
	if len(rows) != 1 || rows[0].ID != 1 {
		t.Fatalf("unexpected selection from copied bytes: %v", rows)
	}
	defer rows[0].Collection.Close()

	mustNoErr(t, indexed.Detach())
	if indexed.Size() != 4 {
		t.Fatalf("detached Size() = %d, want 4", indexed.Size())
	}
	var found bool
	_, _, found, err = indexed.ByteRange(2)
	expectValue(t, "detached range available", found, err, true)
	var ids []uint64
	ids, err = indexed.Lookup("canvasId", int32(7))
	mustNoErr(t, err)
	if !slices.Equal(ids, []uint64{0, 2}) {
		t.Fatalf("detached lookup = %v, want [0 2]", ids)
	}
	_, err = indexed.Get(0)
	if err == nil {
		t.Fatal("Get succeeded after detach")
	}
	if err = indexed.RebindBytes([]byte("x=i:1")); err == nil {
		t.Fatal("RebindBytes accepted a source of a different length")
	}

	var path string = filepath.Join(t.TempDir(), "same.fon")
	mustNoErr(t, os.WriteFile(path, []byte(canvasSource), 0600))
	mustNoErr(t, indexed.RebindFile(path))
	var record *fon.Collection
	record, err = indexed.Get(3)
	mustNoErr(t, err)
	defer record.Close()
	var id int32
	id, err = record.GetInt("canvasId")
	expectValue(t, "canvasId after rebind to file", id, err, 8)

	mustNoErr(t, indexed.Detach())
	mustNoErr(t, indexed.RebindBytes([]byte(canvasSource)))
	ids, err = indexed.Lookup("canvasId", int32(8))
	mustNoErr(t, err)
	if !slices.Equal(ids, []uint64{3}) {
		t.Fatalf("rebound lookup = %v, want [3]", ids)
	}
}

func TestIndexedValidationAndDeferredErrors(t *testing.T) {
	var err error
	for _, field := range []string{"", "canvasId\rlayer", "canvasId\nlayer"} {
		var bad *fon.IndexedFile
		bad, err = fon.OpenIndexedBytes([]byte(canvasSource), field)
		if bad != nil {
			bad.Close()
			t.Fatalf("open accepted invalid field %q", field)
		}
		expectCode(t, err, fon.ResultInvalidArgument)
	}

	var indexed *fon.IndexedFile
	indexed, err = fon.OpenIndexedBytes([]byte("canvasId=i:7\ncanvasId=i:9,broken=b:2\n"))
	mustNoErr(t, err)
	defer indexed.Close()
	var rows []fon.Row
	rows, err = indexed.Select("SELECT canvasId WHERE canvasId = 7", 1)
	mustNoErr(t, err)
	if len(rows) != 1 || rows[0].ID != 0 {
		t.Fatalf("unexpected selection from partially malformed source: %v", rows)
	}
	defer rows[0].Collection.Close()
	_, err = indexed.Get(1)
	expectCode(t, err, fon.ResultParseFailed)
	_, err = indexed.Lookup("canvasId", []uint8{7})
	expectCode(t, err, fon.ResultInvalidArgument)
	if err = indexed.Execute("DELETE WHERE canvasId = 7"); err == nil {
		t.Fatal("indexed Execute accepted DELETE")
	}
	indexed.Close()
	_, err = indexed.Get(0)
	if !errors.Is(err, fon.ErrClosed) {
		t.Fatalf("Get on closed index = %v, want ErrClosed", err)
	}
}
