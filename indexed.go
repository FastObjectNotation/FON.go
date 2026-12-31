package fon

/*
#include "fon.h"
*/
import "C"

import (
	"runtime"
	"strings"
	"unsafe"
)

// IndexedFile provides read-only access to records by ID and query. Its record
// offsets and optional field indexes live in memory. Call Close when done.
// Use the returned pointer from one goroutine at a time.
type IndexedFile struct {
	handle unsafe.Pointer
}

// OpenIndexedFile scans the file once to record offsets and index the requested
// top-level scalar fields. Keep the file unchanged while it is attached.
func OpenIndexedFile(path string, fields ...string) (*IndexedFile, error) {
	var source *C.uint8_t
	var size C.int64_t
	source, size = stringArg(path)
	return openIndexed(source, size, 1, fields)
}

// OpenIndexedBytes makes a native copy of the bytes, then indexes their record
// offsets and the requested top-level scalar fields.
func OpenIndexedBytes(data []byte, fields ...string) (*IndexedFile, error) {
	var source *C.uint8_t = (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(data)))
	return openIndexed(source, C.int64_t(len(data)), 0, fields)
}

// Close releases the index and its source. It is safe to call it more than once.
func (f *IndexedFile) Close() {
	if f == nil || f.handle == nil {
		return
	}
	C.fon_indexed_free(f.handle)
	f.handle = nil
	runtime.SetFinalizer(f, nil)
}

// Size returns the number of records, including while the source is detached.
// It returns 0 when closed.
func (f *IndexedFile) Size() int64 {
	if f == nil || f.handle == nil {
		return 0
	}
	var size int64 = int64(C.fon_indexed_size(f.handle))
	runtime.KeepAlive(f)
	return size
}

// Get reads and parses a single record. It returns nil and no error if the ID is
// absent. The returned collection is owned by the caller and must be closed.
func (f *IndexedFile) Get(id uint64) (*Collection, error) {
	if f == nil || f.handle == nil {
		return nil, ErrClosed
	}
	var nativeErr C.FonError
	var handle unsafe.Pointer = C.fon_indexed_get(f.handle, C.uint64_t(id), &nativeErr)
	runtime.KeepAlive(f)
	if nativeErr.code == C.FON_ERROR_NOT_FOUND {
		return nil, nil
	}
	if handle == nil {
		return nil, handleError(&nativeErr)
	}
	return newOwned(handle), nil
}

// ByteRange returns the record's start and exclusive end byte offsets. It
// reports found=false for an absent ID and works while the source is detached.
func (f *IndexedFile) ByteRange(id uint64) (start uint64, end uint64, found bool, err error) {
	if f == nil || f.handle == nil {
		return 0, 0, false, ErrClosed
	}
	var startOffset, endOffset C.uint64_t
	var nativeErr C.FonError
	var result C.int32_t = C.fon_indexed_range(f.handle, C.uint64_t(id), &startOffset, &endOffset, &nativeErr)
	runtime.KeepAlive(f)
	if result == C.FON_ERROR_NOT_FOUND {
		return 0, 0, false, nil
	}
	err = nativeError(result, &nativeErr)
	if err != nil {
		return 0, 0, false, err
	}
	return uint64(startOffset), uint64(endOffset), true, nil
}

// Lookup returns matching IDs in file order. A usable index with no matches
// returns an empty slice. An unavailable index or an unindexable value such as
// NaN returns ErrNotFound. Lookup works while the source is detached.
// Accepted scalar types are uint8, int16, int32, uint32, int64, uint64, float32,
// float64, bool and string. Go int and uint are treated as int64 and uint64.
func (f *IndexedFile) Lookup(field string, value any) ([]uint64, error) {
	if f == nil || f.handle == nil {
		return nil, ErrClosed
	}
	var probe *Collection = NewCollection()
	defer probe.Close()
	var err error = putLookupValue(probe, value)
	if err != nil {
		return nil, err
	}
	var name *C.uint8_t
	var size C.int64_t
	name, size = stringArg(field)
	var ids []uint64
	ids, err = sizedRead[uint64](func(
		buffer unsafe.Pointer,
		capacity C.int64_t,
		actual *C.int64_t,
		nativeErr *C.FonError,
	) C.int32_t {
		return C.fon_indexed_lookup(f.handle, name, size, probe.handle, (*C.uint64_t)(buffer), capacity, actual, nativeErr)
	})
	runtime.KeepAlive(f)
	return ids, err
}

// Select returns original IDs and owned projections in query order. Indexed
// predicates can limit reads to candidate records. maxThreads <= 0 uses all
// cores; a positive value caps the worker count.
func (f *IndexedFile) Select(sql string, maxThreads int) ([]Row, error) {
	if f == nil || f.handle == nil {
		return nil, ErrClosed
	}
	var query *Select
	var err error
	query, err = ParseSelect(sql)
	if err != nil {
		return nil, err
	}
	defer query.Close()
	return f.SelectCompiled(query, maxThreads)
}

// SelectCompiled runs a reusable SELECT and returns owned projections in query order.
func (f *IndexedFile) SelectCompiled(query *Select, maxThreads int) ([]Row, error) {
	if f == nil || f.handle == nil || query == nil || query.handle == nil {
		return nil, ErrClosed
	}
	var nativeErr C.FonError
	var rows unsafe.Pointer = C.fon_indexed_select(f.handle, query.handle, saturateInt32(maxThreads), &nativeErr)
	runtime.KeepAlive(f)
	runtime.KeepAlive(query)
	if rows == nil {
		return nil, handleError(&nativeErr)
	}
	return takeRows(rows)
}

// CreateIndex scans the attached source to index a top-level scalar field.
func (f *IndexedFile) CreateIndex(field string) error {
	return f.execute(field, 1)
}

// Execute accepts CREATE INDEX ON field and adds an in-memory field index.
func (f *IndexedFile) Execute(sql string) error {
	return f.execute(sql, 0)
}

// Detach closes the source and retains the in-memory index. Size, ByteRange
// and Lookup remain available. To read records again, rebind identical data.
func (f *IndexedFile) Detach() error {
	if f == nil || f.handle == nil {
		return ErrClosed
	}
	var nativeErr C.FonError
	var result C.int32_t = C.fon_indexed_detach(f.handle, &nativeErr)
	runtime.KeepAlive(f)
	return nativeError(result, &nativeErr)
}

// RebindFile attaches file data to a detached index without rescanning. The
// caller must ensure the file has identical bytes, including line endings.
// RebindFile checks only the length.
func (f *IndexedFile) RebindFile(path string) error {
	var source *C.uint8_t
	var size C.int64_t
	source, size = stringArg(path)
	return f.rebind(source, size, 1)
}

// RebindBytes attaches a native copy of data to a detached index without
// rescanning. The caller must ensure identical bytes. Only length is checked.
func (f *IndexedFile) RebindBytes(data []byte) error {
	var source *C.uint8_t = (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(data)))
	return f.rebind(source, C.int64_t(len(data)), 0)
}

func (f *IndexedFile) execute(text string, isField C.int32_t) error {
	if f == nil || f.handle == nil {
		return ErrClosed
	}
	var command *C.uint8_t
	var size C.int64_t
	command, size = stringArg(text)
	var nativeErr C.FonError
	var result C.int32_t = C.fon_indexed_execute(f.handle, command, size, isField, &nativeErr)
	runtime.KeepAlive(f)
	return nativeError(result, &nativeErr)
}

func (f *IndexedFile) rebind(source *C.uint8_t, size C.int64_t, isPath C.int32_t) error {
	if f == nil || f.handle == nil {
		return ErrClosed
	}
	var nativeErr C.FonError
	var result C.int32_t = C.fon_indexed_rebind(f.handle, source, size, isPath, &nativeErr)
	runtime.KeepAlive(f)
	return nativeError(result, &nativeErr)
}

func openIndexed(source *C.uint8_t, size C.int64_t, isPath C.int32_t, fields []string) (*IndexedFile, error) {
	var field string
	for _, field = range fields {
		if field == "" || strings.ContainsAny(field, "\r\n") {
			return nil, argumentError("index fields must be nonempty and contain no line endings")
		}
	}
	var names *C.uint8_t
	var namesSize C.int64_t
	names, namesSize = stringArg(strings.Join(fields, "\n"))
	var nativeErr C.FonError
	var handle unsafe.Pointer = C.fon_indexed_open(source, size, isPath, names, namesSize, &nativeErr)
	if handle == nil {
		return nil, handleError(&nativeErr)
	}
	var indexed *IndexedFile = &IndexedFile{handle: handle}
	runtime.SetFinalizer(indexed, (*IndexedFile).Close)
	return indexed, nil
}

func putLookupValue(probe *Collection, scalar any) error {
	const key string = "value"
	switch value := scalar.(type) {
	case uint8:
		return probe.AddByte(key, value)
	case int16:
		return probe.AddShort(key, value)
	case int32:
		return probe.AddInt(key, value)
	case uint32:
		return probe.AddUInt(key, value)
	case int64:
		return probe.AddLong(key, value)
	case int:
		return probe.AddLong(key, int64(value))
	case uint64:
		return probe.AddULong(key, value)
	case uint:
		return probe.AddULong(key, uint64(value))
	case float32:
		return probe.AddFloat(key, value)
	case float64:
		return probe.AddDouble(key, value)
	case bool:
		return probe.AddBool(key, value)
	case string:
		return probe.AddString(key, value)
	default:
		return argumentError("lookup requires a FON scalar value")
	}
}
