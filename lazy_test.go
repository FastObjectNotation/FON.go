package fon

import "testing"


func TestLazyFields(t *testing.T) {
	const source = "id=i:1,p=r:\"00000\",n=i:03\r\n"
	file, err := OpenLazyBytes([]byte(source), &LazyFields{Types: "r", Fields: []string{"n"}})
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	row, err := file.Get(0)
	if err != nil {
		t.Fatal(err)
	}
	defer row.Close()
	text, err := row.SerializeToString()
	if err != nil || text != "id=i:1" {
		t.Fatal(text, err)
	}
	var limit int64 = 2
	count, err := file.Preload(&LazyFields{Limit: &limit}, 2)
	if err != nil || count != 1 {
		t.Fatal(count, err)
	}
	payload, err := file.Load(0, "p")
	if err != nil {
		t.Fatal(err)
	}
	payload.Close()
	if err := file.Unload(0, "p"); err != nil {
		t.Fatal(err)
	}
	patch, err := DeserializeCollectionFromBytes([]byte("id=i:2"))
	if err != nil {
		t.Fatal(err)
	}
	defer patch.Close()
	if err := file.Update(0, patch); err != nil {
		t.Fatal(err)
	}
	out, err := file.SerializeToBytes()
	if err != nil || string(out) != "id=i:2,p=r:\"00000\",n=i:03\r\n" {
		t.Fatal(string(out), err)
	}
}
