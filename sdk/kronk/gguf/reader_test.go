package gguf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestLayerCount(t *testing.T) {
	const key = "llama.block_count"
	for _, tt := range []struct {
		tag     uint32
		count   any
		wantErr bool
	}{
		{MetadataValueTypeUInt32, uint32(0), false},
		{MetadataValueTypeUInt32, uint32(512), false},
		{MetadataValueTypeUInt32, uint32(513), true},
		{MetadataValueTypeUInt64, uint64(1 << 62), true},
		{MetadataValueTypeUInt64, ^uint64(0), true},
	} {
		t.Run(fmt.Sprint(tt.count), func(t *testing.T) {
			var data bytes.Buffer
			for _, value := range []any{
				Header{Magic: Magic, Version: Version, MetadataKvCount: 1},
				uint64(len(key)), []byte(key), tt.tag, tt.count,
			} {
				if err := binary.Write(&data, binary.LittleEndian, value); err != nil {
					t.Fatalf("write metadata: %v", err)
				}
			}

			_, metadataErr := ParseMetadata(data.Bytes())
			_, _, tensorErr := ParseHeaderAndTensors(data.Bytes(), int64(data.Len()))
			for parser, err := range map[string]error{"ParseMetadata": metadataErr, "ParseHeaderAndTensors": tensorErr} {
				if !tt.wantErr {
					if err != nil {
						t.Errorf("%s: got %v, want nil", parser, err)
					}
					continue
				}
				if _, ok := errors.AsType[LayerCountError](err); !ok || !strings.Contains(err.Error(), fmt.Sprint(tt.count)) {
					t.Errorf("%s: got %v, want layer count error naming %v", parser, err, tt.count)
				}
			}
		})
	}
}

func TestParseMetadataRejectsTruncatedMetadata(t *testing.T) {
	var data bytes.Buffer
	header := Header{
		Magic:           Magic,
		Version:         Version,
		MetadataKvCount: 1,
	}
	if err := binary.Write(&data, binary.LittleEndian, header); err != nil {
		t.Fatalf("write header: %v", err)
	}

	metadata, err := ParseMetadata(data.Bytes())
	if err == nil || !strings.Contains(err.Error(), "read metadata entry 0") {
		t.Fatalf("ParseMetadata: got metadata %v and error %v, want truncated metadata error", metadata, err)
	}
	if _, _, err := ParseHeaderAndTensors(data.Bytes(), int64(data.Len())); err == nil {
		t.Fatal("ParseHeaderAndTensors: got nil, want truncated metadata error")
	}
}

func TestParseHeaderAndTensorsMetadataAllocations(t *testing.T) {
	// Both headers end before the first key. A larger count should not
	// allocate additional map storage for entries we never read.
	allocs := func(count uint64) float64 {
		var data bytes.Buffer
		header := Header{Magic: Magic, Version: Version, MetadataKvCount: count}
		if err := binary.Write(&data, binary.LittleEndian, header); err != nil {
			t.Fatalf("write header: %v", err)
		}
		return testing.AllocsPerRun(5, func() {
			if _, _, err := ParseHeaderAndTensors(data.Bytes(), int64(data.Len())); err == nil {
				t.Fatal("ParseHeaderAndTensors: got nil, want truncated metadata error")
			}
		})
	}

	baseline := allocs(1)
	if got := allocs(1 << 16); got > baseline+5 {
		t.Errorf("large metadata count: got %.0f allocations, want close to %.0f", got, baseline)
	}
}

func TestParsersRejectNestedArrays(t *testing.T) {
	var data bytes.Buffer
	for _, value := range []any{
		Header{Magic: Magic, Version: Version, MetadataKvCount: 1},
		uint64(1), []byte("x"), uint32(MetadataValueTypeArray),
		uint32(MetadataValueTypeArray), uint64(1),
		uint32(MetadataValueTypeUInt8), uint64(1), uint8(42),
	} {
		if err := binary.Write(&data, binary.LittleEndian, value); err != nil {
			t.Fatalf("write metadata: %v", err)
		}
	}

	if _, err := ParseMetadata(data.Bytes()); err == nil {
		t.Error("ParseMetadata: got nil, want nested array error")
	}
	if _, _, err := ParseHeaderAndTensors(data.Bytes(), int64(data.Len())); err == nil {
		t.Error("ParseHeaderAndTensors: got nil, want nested array error")
	}
}

func TestParseMetadataIdentifiers(t *testing.T) {
	for _, tt := range []struct {
		name, key, value string
		wantErr          bool
	}{
		{"valid key", "general.name", "model", false},
		{"NUL in key", "general.\x00name", "model", true},
		{"NUL in value", "general.name", "model\x00name", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var data bytes.Buffer
			// Zero tensors ensures metadata rejection cannot be hidden by a
			// subsequent tensor-table error.
			for _, value := range []any{
				Header{Magic: Magic, Version: Version, MetadataKvCount: 1},
				uint64(len(tt.key)), []byte(tt.key), uint32(MetadataValueTypeString),
				uint64(len(tt.value)), []byte(tt.value),
			} {
				if err := binary.Write(&data, binary.LittleEndian, value); err != nil {
					t.Fatalf("write metadata: %v", err)
				}
			}

			metadata, err := ParseMetadata(data.Bytes())
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseMetadata: got error %v, want error %t", err, tt.wantErr)
			}
			if !tt.wantErr && metadata[tt.key] != tt.value {
				t.Errorf("ParseMetadata value: got %q, want %q", metadata[tt.key], tt.value)
			}

			metadata, _, err = ParseHeaderAndTensors(data.Bytes(), int64(data.Len()))
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseHeaderAndTensors: got error %v, want error %t", err, tt.wantErr)
			}
			if !tt.wantErr && metadata[tt.key] != tt.value {
				t.Errorf("ParseHeaderAndTensors value: got %q, want %q", metadata[tt.key], tt.value)
			}
		})
	}
}
