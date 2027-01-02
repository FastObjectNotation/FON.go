package fon

/*
#include "fon.h"
*/
import "C"

import (
	"runtime"
	"strings"
	"sync"
	"unsafe"
)


// LazyFields selects field names or FON type letters. Limit applies to the encoded token size.
// Open defers oversized values. Preload skips them. A nil limit disables the size test.
type LazyFields struct {
	Types  string
	Fields []string
	Limit  *int64
}


// LazyFile retains the source and serializes calls. Close owned snapshots independently.
// Do not copy a LazyFile after opening it.
type LazyFile struct {
	gate   sync.Mutex
	handle unsafe.Pointer
}


func OpenLazyFile(path string, policy *LazyFields) (*LazyFile, error) {
	data, length := stringArg(path)
	return openLazy(data, length, 1, policy)
}


func OpenLazyBytes(source []byte, policy *LazyFields) (*LazyFile, error) {
	data := (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(source)))
	return openLazy(data, C.int64_t(len(source)), 0, policy)
}


func (f *LazyFile) Close() {
	if !f.acquire() {
		return
	}
	defer f.gate.Unlock()
	C.fon_lazy_free(f.handle)
	f.handle = nil
	runtime.SetFinalizer(f, nil)
}


func (f *LazyFile) Size() int64 {
	if !f.acquire() {
		return 0
	}
	defer f.gate.Unlock()
	defer runtime.KeepAlive(f)
	return int64(C.fon_lazy_size(f.handle))
}


func (f *LazyFile) Get(id uint64) (*Collection, error) {
	return f.read(id, "", 0)
}


func (f *LazyFile) Load(id uint64, field string) (*Collection, error) {
	return f.read(id, field, 1)
}


func (f *LazyFile) Fields(id uint64) (*Collection, error) {
	return f.read(id, "", 2)
}


func (f *LazyFile) Unload(id uint64, field string) error {
	if !f.acquire() {
		return ErrClosed
	}
	defer f.gate.Unlock()
	defer runtime.KeepAlive(f)
	key, n := stringArg(field)
	var e C.FonError
	return nativeError(C.fon_lazy_unload(f.handle, C.uint64_t(id), key, n, &e), &e)
}


func (f *LazyFile) Update(id uint64, changes *Collection) error {
	if changes == nil || !f.acquire() {
		return ErrClosed
	}
	defer f.gate.Unlock()
	defer runtime.KeepAlive(f)
	defer runtime.KeepAlive(changes)
	patch, err := changes.resolve()
	if err != nil {
		return err
	}
	var e C.FonError
	return nativeError(C.fon_lazy_update(f.handle, C.uint64_t(id), patch, &e), &e)
}


func (f *LazyFile) Preload(policy *LazyFields, maxThreads int) (int64, error) {
	if !f.acquire() {
		return 0, ErrClosed
	}
	defer f.gate.Unlock()
	defer runtime.KeepAlive(f)
	text, limit, err := lazyRules(policy, "")
	if err != nil {
		return 0, err
	}
	rules, n := stringArg(text)
	var count C.int64_t
	var e C.FonError
	rc := C.fon_lazy_preload(f.handle, rules, n, limit, saturateInt32(maxThreads), &count, &e)
	return int64(count), nativeError(rc, &e)
}


func (f *LazyFile) Verify() error {
	if !f.acquire() {
		return ErrClosed
	}
	defer f.gate.Unlock()
	defer runtime.KeepAlive(f)
	var e C.FonError
	return nativeError(C.fon_lazy_verify(f.handle, &e), &e)
}


func (f *LazyFile) SaveNew(path string) error {
	if !f.acquire() {
		return ErrClosed
	}
	defer f.gate.Unlock()
	defer runtime.KeepAlive(f)
	name, n := stringArg(path)
	var e C.FonError
	return nativeError(C.fon_lazy_save_new(f.handle, name, n, &e), &e)
}


func (f *LazyFile) SerializeToBytes() ([]byte, error) {
	if !f.acquire() {
		return nil, ErrClosed
	}
	defer f.gate.Unlock()
	defer runtime.KeepAlive(f)
	var out *C.uint8_t
	var length C.int64_t
	var e C.FonError
	rc := C.fon_lazy_serialize(f.handle, &out, &length, &e)
	if err := nativeError(rc, &e); err != nil {
		return nil, err
	}
	return takeBuffer(out, length), nil
}


func (f *LazyFile) read(id uint64, field string, mode C.int32_t) (*Collection, error) {
	if !f.acquire() {
		return nil, ErrClosed
	}
	defer f.gate.Unlock()
	defer runtime.KeepAlive(f)
	key, n := stringArg(field)
	var e C.FonError
	handle := C.fon_lazy_get(f.handle, C.uint64_t(id), key, n, mode, &e)
	if handle == nil {
		return nil, handleError(&e)
	}
	return newOwned(handle), nil
}


func (f *LazyFile) acquire() bool {
	if f == nil {
		return false
	}
	f.gate.Lock()
	if f.handle == nil {
		f.gate.Unlock()
		return false
	}
	return true
}


func openLazy(data *C.uint8_t, size C.int64_t, path C.int32_t, policy *LazyFields) (*LazyFile, error) {
	text, limit, err := lazyRules(policy, "r")
	if err != nil {
		return nil, err
	}
	rules, n := stringArg(text)
	var e C.FonError
	handle := C.fon_lazy_open(data, size, path, rules, n, limit, &e)
	if handle == nil {
		return nil, handleError(&e)
	}
	file := &LazyFile{handle: handle}
	runtime.SetFinalizer(file, (*LazyFile).Close)
	return file, nil
}


func lazyRules(policy *LazyFields, defaultTypes string) (string, C.int64_t, error) {
	if policy == nil {
		return defaultTypes, -1, nil
	}
	var limit C.int64_t = -1
	if policy.Limit != nil {
		limit = C.int64_t(*policy.Limit)
	}
	parts := append([]string{policy.Types}, policy.Fields...)
	for _, part := range parts {
		if strings.ContainsAny(part, "\r\n") {
			return "", 0, argumentError("line endings in field policy")
		}
	}
	return strings.Join(parts, "\n"), limit, nil
}
