package store

import "testing"

func TestExtensions(t *testing.T) {
	if err := CheckExtensions(); err != nil {
		t.Fatal(err)
	}
}
