package catalogimport

import (
	"bytes"
	"testing"
)

func TestPermille(t *testing.T) {
	tests := []struct {
		from, to int64
		want     int64
	}{
		{0, 0, 0},
		{0, 100, 1000},
		{1000, 1000, 0},
		{1000, 1250, 250},
		{1000, 750, -250},
	}
	for _, tt := range tests {
		if got := permille(tt.from, tt.to); got != tt.want {
			t.Errorf("permille(%d, %d) = %d, want %d", tt.from, tt.to, got, tt.want)
		}
	}
}

func TestReadImportBytesLimit(t *testing.T) {
	exact := make([]byte, maxImportBytes)
	got, err := readImportBytes(bytes.NewReader(exact), maxImportBytes)
	if err != nil {
		t.Fatalf("exact 32 MiB failed: %v", err)
	}
	if len(got) != maxImportBytes {
		t.Fatalf("len(got) = %d, want %d", len(got), maxImportBytes)
	}

	over := make([]byte, maxImportBytes+1)
	if _, err := readImportBytes(bytes.NewReader(over), maxImportBytes); err == nil {
		t.Fatal("32 MiB + 1 byte succeeded, want error")
	}
}
