package gguf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// llama.cpp asserts this limit (LLAMA_MAX_LAYERS) during model loading.
const maxLayers = 512

// LayerCountError reports a block_count above llama.cpp's layer limit.
type LayerCountError uint64

func (e LayerCountError) Error() string {
	return fmt.Sprintf("unsupported GGUF block_count %d: maximum is %d layers", e, maxLayers)
}

// ParseMetadata parses the GGUF header and key-value metadata from a byte
// slice (typically the first HeaderFetchSize bytes of a GGUF file). The
// caller is responsible for sourcing the bytes (local file, HTTP Range,
// catalog cache, etc).
//
// Values are stringified via fmt.Sprintf("%v", ...). Array-typed values
// surface as Go's default slice format ("[a b c]") which the
// ParseInt64OrArrayAvg helper understands.
func ParseMetadata(data []byte) (map[string]string, error) {
	metadata, _, err := ParseMetadataWithTokenTable(data)
	return metadata, err
}

// ParseMetadataWithTokenTable also returns the encoded tokenizer.ggml.tokens
// entry, or nil without a nonempty string array. The entry borrows data and
// preserves token boundaries that are lost in the stringified metadata.
func ParseMetadataWithTokenTable(data []byte) (map[string]string, []byte, error) {
	reader := bytes.NewReader(data)

	header, err := readHeader(reader)
	if err != nil {
		return nil, nil, fmt.Errorf("parse-metadata: %w", err)
	}

	// Do not size this map from the untrusted metadata count. Let it grow only
	// for entries that are actually present in the supplied bytes.
	metadata := make(map[string]string)
	var tokens []byte
	for i := uint64(0); i < header.MetadataKvCount; i++ {
		start := len(data) - reader.Len()
		key, value, err := readMetadataKV(reader)
		if err != nil {
			return nil, nil, fmt.Errorf("parse-metadata: read metadata entry %d: %w", i, err)
		}
		if key == "tokenizer.ggml.tokens" {
			tokens = nil
			// GGUF arrays have a single element type.
			if table, ok := value.([]any); ok && len(table) > 0 {
				if _, ok := table[0].(string); ok {
					tokens = data[start : len(data)-reader.Len()]
				}
			}
		}
		metadata[key] = fmt.Sprintf("%v", value)
	}

	return metadata, tokens, nil
}

// readHeader reads the fixed-size GGUF header and validates the magic.
func readHeader(r *bytes.Reader) (Header, error) {
	var header Header

	if err := binary.Read(r, binary.LittleEndian, &header.Magic); err != nil {
		return Header{}, fmt.Errorf("read-header: read magic: %w", err)
	}

	if header.Magic != Magic {
		return Header{}, fmt.Errorf("read-header: invalid GGUF magic number: got 0x%X", header.Magic)
	}

	if err := binary.Read(r, binary.LittleEndian, &header.Version); err != nil {
		return Header{}, fmt.Errorf("read-header: read version: %w", err)
	}

	if err := binary.Read(r, binary.LittleEndian, &header.TensorCount); err != nil {
		return Header{}, fmt.Errorf("read-header: read tensor count: %w", err)
	}

	if err := binary.Read(r, binary.LittleEndian, &header.MetadataKvCount); err != nil {
		return Header{}, fmt.Errorf("read-header: read metadata count: %w", err)
	}

	return header, nil
}

// readMetadataKV reads a single key/value metadata pair from a reader
// positioned at the start of the pair.
func readMetadataKV(r *bytes.Reader) (string, any, error) {
	var keyLen uint64
	if err := binary.Read(r, binary.LittleEndian, &keyLen); err != nil {
		return "", nil, err
	}

	if keyLen > 1*1024*1024 {
		return "", nil, fmt.Errorf("read-metadata-kv: key length too large: %d", keyLen)
	}

	keyBytes := make([]byte, keyLen)
	if _, err := io.ReadFull(r, keyBytes); err != nil {
		return "", nil, err
	}

	if bytes.IndexByte(keyBytes, 0) >= 0 {
		return "", nil, fmt.Errorf("read-metadata-kv: metadata key contains NUL byte")
	}

	key := string(keyBytes)

	var valueType uint32
	if err := binary.Read(r, binary.LittleEndian, &valueType); err != nil {
		return "", nil, err
	}

	value, err := readMetadataValue(r, valueType)
	if err != nil {
		return key, nil, err
	}

	// Profiles allocate per-layer tables before architecture validation.
	// Check every prefix, including fallback keys, before exposing metadata.
	if strings.HasSuffix(key, ".block_count") {
		count, err := strconv.ParseUint(fmt.Sprint(value), 10, 64)
		if err != nil {
			return key, nil, fmt.Errorf("invalid GGUF block_count: %w", err)
		}
		// Speech projectors can legitimately declare zero blocks.
		if count > maxLayers {
			return key, nil, LayerCountError(count)
		}
	}

	return key, value, nil
}

// readMetadataValue reads a single metadata value from a reader given the
// value's type tag.
func readMetadataValue(r *bytes.Reader, valueType uint32) (any, error) {
	switch valueType {
	case MetadataValueTypeUInt8:
		var val uint8
		if err := binary.Read(r, binary.LittleEndian, &val); err != nil {
			return nil, err
		}
		return val, nil

	case MetadataValueTypeInt8:
		var val int8
		if err := binary.Read(r, binary.LittleEndian, &val); err != nil {
			return nil, err
		}
		return val, nil

	case MetadataValueTypeUInt16:
		var val uint16
		if err := binary.Read(r, binary.LittleEndian, &val); err != nil {
			return nil, err
		}
		return val, nil

	case MetadataValueTypeInt16:
		var val int16
		if err := binary.Read(r, binary.LittleEndian, &val); err != nil {
			return nil, err
		}
		return val, nil

	case MetadataValueTypeUInt32:
		var val uint32
		if err := binary.Read(r, binary.LittleEndian, &val); err != nil {
			return nil, err
		}
		return val, nil

	case MetadataValueTypeInt32:
		var val int32
		if err := binary.Read(r, binary.LittleEndian, &val); err != nil {
			return nil, err
		}
		return val, nil

	case MetadataValueTypeFloat32:
		var val float32
		if err := binary.Read(r, binary.LittleEndian, &val); err != nil {
			return nil, err
		}
		return val, nil

	case MetadataValueTypeBool:
		var val uint8
		if err := binary.Read(r, binary.LittleEndian, &val); err != nil {
			return nil, err
		}
		return val != 0, nil

	case MetadataValueTypeString:
		var strLen uint64
		if err := binary.Read(r, binary.LittleEndian, &strLen); err != nil {
			return nil, err
		}

		if strLen > 1*1024*1024 {
			return nil, fmt.Errorf("read-metadata-value: string length too large: %d", strLen)
		}

		strBytes := make([]byte, strLen)
		if _, err := io.ReadFull(r, strBytes); err != nil {
			return nil, err
		}
		return string(strBytes), nil

	case MetadataValueTypeArray:
		var arrayType uint32
		if err := binary.Read(r, binary.LittleEndian, &arrayType); err != nil {
			return nil, err
		}

		// Match llama.cpp and prevent nested arrays from allocating against
		// the same remaining bytes at every level.
		if arrayType == MetadataValueTypeArray {
			return nil, errors.New("read-metadata-value: nested arrays are not supported")
		}

		var arrayLen uint64
		if err := binary.Read(r, binary.LittleEndian, &arrayLen); err != nil {
			return nil, err
		}

		// Every supported array element consumes at least one byte. Reject a
		// count that cannot fit in the remaining input before using it as a
		// slice length.
		if arrayLen > uint64(r.Len()) {
			return nil, fmt.Errorf("read-metadata-value: array length %d exceeds remaining bytes %d", arrayLen, r.Len())
		}

		result := make([]any, arrayLen)
		for i := uint64(0); i < arrayLen; i++ {
			val, err := readMetadataValue(r, arrayType)
			if err != nil {
				return nil, err
			}
			result[i] = val
		}
		return result, nil

	case MetadataValueTypeUInt64:
		var val uint64
		if err := binary.Read(r, binary.LittleEndian, &val); err != nil {
			return nil, err
		}
		return val, nil

	case MetadataValueTypeInt64:
		var val int64
		if err := binary.Read(r, binary.LittleEndian, &val); err != nil {
			return nil, err
		}
		return val, nil

	case MetadataValueTypeFloat64:
		var val float64
		if err := binary.Read(r, binary.LittleEndian, &val); err != nil {
			return nil, err
		}
		return val, nil

	default:
		return nil, fmt.Errorf("read-metadata-value: unsupported metadata value type: %d", valueType)
	}
}
