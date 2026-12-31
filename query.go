package fon

/*
#include "fon.h"
*/
import "C"

import (
	"runtime"
	"unsafe"
)

// Select is a parsed SELECT query that can be reused with Dump and IndexedFile.
// Use the pointer returned by ParseSelect and call Close when finished.
type Select struct {
	handle unsafe.Pointer
}

// Row pairs an original record ID with an owned query projection. The caller
// must close Collection when done with it. It can outlive the source and query.
type Row struct {
	ID         uint64
	Collection *Collection
}

// ParseSelect parses a SELECT query for use with multiple records or sources.
func ParseSelect(sql string) (*Select, error) {
	var text *C.uint8_t
	var size C.int64_t
	text, size = stringArg(sql)
	var nativeErr C.FonError
	var handle unsafe.Pointer = C.fon_select_parse(text, size, &nativeErr)
	if handle == nil {
		return nil, handleError(&nativeErr)
	}
	var query *Select = &Select{handle: handle}
	runtime.SetFinalizer(query, (*Select).Close)
	return query, nil
}

// Close releases the parsed query. It is safe to call it more than once.
func (query *Select) Close() {
	if query == nil || query.handle == nil {
		return
	}
	C.fon_select_free(query.handle)
	query.handle = nil
	runtime.SetFinalizer(query, nil)
}

// Matches evaluates only the WHERE condition of query against collection.
func (query *Select) Matches(collection *Collection) (bool, error) {
	if query == nil || query.handle == nil || collection == nil {
		return false, ErrClosed
	}
	var handle unsafe.Pointer
	var err error
	handle, err = collection.resolve()
	if err != nil {
		return false, err
	}
	var matched C.int32_t
	var nativeErr C.FonError
	var result C.int32_t = C.fon_select_matches(query.handle, handle, &matched, &nativeErr)
	runtime.KeepAlive(collection)
	runtime.KeepAlive(query)
	return matched != 0, nativeError(result, &nativeErr)
}

// Select returns the original IDs and owned projections in query order.
// maxThreads <= 0 uses all cores; a positive value caps the worker count.
func (d *Dump) Select(sql string, maxThreads int) ([]Row, error) {
	if d == nil || d.handle == nil {
		return nil, ErrClosed
	}
	var query *Select
	var err error
	query, err = ParseSelect(sql)
	if err != nil {
		return nil, err
	}
	defer query.Close()
	return d.SelectCompiled(query, maxThreads)
}

// SelectCompiled runs a reusable SELECT and returns owned projections in query order.
func (d *Dump) SelectCompiled(query *Select, maxThreads int) ([]Row, error) {
	var rows unsafe.Pointer
	var err error
	rows, err = d.selectRows(query, maxThreads, 0)
	if err != nil {
		return nil, err
	}
	return takeRows(rows)
}

// SelectIDs returns the original IDs in query order without copying record values.
func (d *Dump) SelectIDs(sql string, maxThreads int) ([]uint64, error) {
	if d == nil || d.handle == nil {
		return nil, ErrClosed
	}
	var query *Select
	var err error
	query, err = ParseSelect(sql)
	if err != nil {
		return nil, err
	}
	defer query.Close()
	return d.SelectIDsCompiled(query, maxThreads)
}

// SelectIDsCompiled runs a reusable SELECT without copying record values.
func (d *Dump) SelectIDsCompiled(query *Select, maxThreads int) ([]uint64, error) {
	var rows unsafe.Pointer
	var err error
	rows, err = d.selectRows(query, maxThreads, 1)
	if err != nil {
		return nil, err
	}
	defer C.fon_rows_free(rows)
	return readRowIDs(rows)
}

// Execute applies an UPDATE or DELETE atomically and returns the affected count.
// Call SerializeToFile separately to save changes. A successful update makes
// nested views of affected records stale. A delete makes their record views stale.
func (d *Dump) Execute(sql string, maxThreads int) (int64, error) {
	if d == nil || d.handle == nil {
		return 0, ErrClosed
	}
	var text *C.uint8_t
	var size C.int64_t
	text, size = stringArg(sql)
	var affected C.int64_t
	var nativeErr C.FonError
	var result C.int32_t = C.fon_dump_execute(d.handle, text, size, saturateInt32(maxThreads), &affected, &nativeErr)
	runtime.KeepAlive(d)
	var err error = nativeError(result, &nativeErr)
	if err != nil {
		return 0, err
	}
	if affected > 0 {
		d.version++
	}
	return int64(affected), nil
}

func (d *Dump) selectRows(query *Select, maxThreads int, idsOnly C.int32_t) (unsafe.Pointer, error) {
	if d == nil || d.handle == nil || query == nil || query.handle == nil {
		return nil, ErrClosed
	}
	var nativeErr C.FonError
	var rows unsafe.Pointer = C.fon_dump_select(d.handle, query.handle, saturateInt32(maxThreads), idsOnly, &nativeErr)
	runtime.KeepAlive(d)
	runtime.KeepAlive(query)
	if rows == nil {
		return nil, handleError(&nativeErr)
	}
	return rows, nil
}

func readRowIDs(rows unsafe.Pointer) ([]uint64, error) {
	return sizedRead[uint64](func(
		buffer unsafe.Pointer,
		capacity C.int64_t,
		actual *C.int64_t,
		nativeErr *C.FonError,
	) C.int32_t {
		return C.fon_rows_ids(rows, (*C.uint64_t)(buffer), capacity, actual, nativeErr)
	})
}

// takeRows transfers projected collections to Go and always releases rows.
func takeRows(rows unsafe.Pointer) ([]Row, error) {
	defer C.fon_rows_free(rows)
	var ids []uint64
	var err error
	ids, err = readRowIDs(rows)
	if err != nil {
		return nil, err
	}
	var selected []Row = make([]Row, len(ids))
	var position int
	var id uint64
	for position, id = range ids {
		var nativeErr C.FonError
		var collection unsafe.Pointer = C.fon_rows_take(rows, C.int64_t(position), &nativeErr)
		if collection == nil {
			var row Row
			for _, row = range selected[:position] {
				row.Collection.Close()
			}
			return nil, handleError(&nativeErr)
		}
		selected[position] = Row{ID: id, Collection: newOwned(collection)}
	}
	return selected, nil
}
