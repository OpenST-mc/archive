package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func testApp(t *testing.T) app {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	a := app{root}
	if _, err := a.toolPath(); err != nil {
		t.Fatal(err)
	}
	return a
}

func golden(t *testing.T) (original, stored []byte, hash string) {
	t.Helper()
	data, err := os.ReadFile("../../test/fixtures/litematic-golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Original, Stored []byte
		StoredSha256     string
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	return fixture.Original, fixture.Stored, fixture.StoredSha256
}

func TestFrozenStorageCompatibility(t *testing.T) {
	a := testApp(t)
	original, stored, hash := golden(t)
	restored, err := a.decode(stored)
	if err != nil || !bytes.Equal(restored, original) {
		t.Fatalf("decode: %v", err)
	}
	encoded, err := a.encode(original)
	if err != nil || digest(encoded) != hash || !bytes.Equal(encoded, stored) {
		t.Fatalf("encode compatibility: %v", err)
	}
	for _, input := range [][]byte{original, stored} {
		encoded, err := a.encode(input)
		if err != nil || !bytes.Equal(encoded, stored) {
			t.Fatalf("clean idempotence: %v", err)
		}
		restored, err := a.decode(input)
		if err != nil || !bytes.Equal(restored, original) {
			t.Fatalf("smudge idempotence: %v", err)
		}
	}
}

func TestZipPassthrough(t *testing.T) {
	a := testApp(t)
	zip := []byte("PK\x03\x04world-archive")
	for _, operation := range []func([]byte) ([]byte, error){a.encode, a.decode} {
		data, err := operation(zip)
		if err != nil || !bytes.Equal(data, zip) {
			t.Fatalf("ZIP passthrough: %v", err)
		}
	}
}

func TestCorruptStorage(t *testing.T) {
	a := testApp(t)
	_, stored, _ := golden(t)
	tests := map[string][]byte{"truncated": stored[:headerSize], "unknown": []byte("unknown")}
	for _, kind := range []string{"length", "digest", "pcf"} {
		data := bytes.Clone(stored)
		switch kind {
		case "length":
			binary.BigEndian.PutUint64(data[8:16], 1)
		case "digest":
			data[16] ^= 1
		case "pcf":
			clear(data[headerSize:])
		}
		tests[kind] = data
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := a.decode(data); err == nil {
				t.Fatal("accepted corrupt input")
			}
		})
	}
}

func TestRejectUnrelatedInput(t *testing.T) {
	a := testApp(t)
	var compressed bytes.Buffer
	w := gzip.NewWriter(&compressed)
	_, _ = w.Write([]byte("not NBT"))
	_ = w.Close()
	for _, data := range [][]byte{[]byte("not a schematic"), compressed.Bytes()} {
		if _, err := a.encode(data); err == nil {
			t.Fatal("accepted unrelated input")
		}
	}
}
