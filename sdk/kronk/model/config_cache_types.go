package model

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// GGMLType represents a ggml data type for the KV cache. Its zero value is auto.
type GGMLType struct {
	value string
}

var ggmlTypes = make(map[string]GGMLType)

var (
	// GGMLTypeAuto uses the native default.
	GGMLTypeAuto = newGGMLType("auto")
	// GGMLTypeF32 uses 32-bit floating point.
	GGMLTypeF32 = newGGMLType("f32")
	// GGMLTypeF16 uses 16-bit floating point.
	GGMLTypeF16 = newGGMLType("f16")
	// GGMLTypeF8E4M3 uses 8-bit floating point with four exponent and three
	// mantissa bits. Model and backend support is required; this is not Q8_0.
	GGMLTypeF8E4M3 = newGGMLType("f8_e4m3")
	// GGMLTypeQ4_0 uses 4-bit quantization (type 0).
	GGMLTypeQ4_0 = newGGMLType("q4_0")
	// GGMLTypeQ4_1 uses 4-bit quantization (type 1).
	GGMLTypeQ4_1 = newGGMLType("q4_1")
	// GGMLTypeQ5_0 uses 5-bit quantization (type 0).
	GGMLTypeQ5_0 = newGGMLType("q5_0")
	// GGMLTypeQ5_1 uses 5-bit quantization (type 1).
	GGMLTypeQ5_1 = newGGMLType("q5_1")
	// GGMLTypeQ8_0 uses 8-bit quantization.
	GGMLTypeQ8_0 = newGGMLType("q8_0")
	// GGMLTypeBF16 uses brain floating point 16-bit.
	GGMLTypeBF16 = newGGMLType("bf16")
)

func newGGMLType(value string) GGMLType {
	t := GGMLType{value: value}
	if value == "auto" {
		t = GGMLType{}
	}
	ggmlTypes[value] = t
	return t
}

// String returns the canonical cache type name.
func (gt GGMLType) String() string {
	if gt.IsZero() {
		return "auto"
	}
	return gt.value
}

// Equal provides support for comparison and testing.
func (gt GGMLType) Equal(other GGMLType) bool { return gt.value == other.value }

// IsZero reports whether the cache type is unset.
func (gt GGMLType) IsZero() bool { return gt.value == "" }

// MarshalText provides support for logging and serialization.
func (gt GGMLType) MarshalText() ([]byte, error) { return []byte(gt.String()), nil }

// UnmarshalText parses a known cache type.
func (gt *GGMLType) UnmarshalText(data []byte) error {
	parsed, err := ParseGGMLType(string(data))
	if err != nil {
		return err
	}
	*gt = parsed
	return nil
}

// MarshalJSON implements json.Marshaler.
func (gt GGMLType) MarshalJSON() ([]byte, error) { return json.Marshal(gt.String()) }

// UnmarshalJSON implements json.Unmarshaler.
func (gt *GGMLType) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	return gt.UnmarshalText([]byte(value))
}

// MarshalYAML implements yaml.Marshaler.
func (gt GGMLType) MarshalYAML() (any, error) { return gt.String(), nil }

// UnmarshalYAML implements yaml.Unmarshaler.
func (gt *GGMLType) UnmarshalYAML(unmarshal func(any) error) error {
	var value string
	if err := unmarshal(&value); err != nil {
		return err
	}
	return gt.UnmarshalText([]byte(value))
}

// ParseGGMLType parses a cache type name or a supported alias.
func ParseGGMLType(value string) (GGMLType, error) {
	name := strings.ToLower(strings.TrimSpace(value))
	switch name {
	case "":
		name = "auto"
	case "fp32":
		name = "f32"
	case "fp16":
		name = "f16"
	case "fp8":
		name = "f8_e4m3"
	case "q4":
		name = "q4_0"
	case "q5":
		name = "q5_0"
	case "f8", "q8":
		name = "q8_0"
	case "bfloat16":
		name = "bf16"
	}
	t, exists := ggmlTypes[name]
	if !exists {
		return GGMLTypeAuto, fmt.Errorf("unknown ggml type: %s", value)
	}
	return t, nil
}

// MustParseGGMLType parses a cache type and panics for an unknown name.
func MustParseGGMLType(value string) GGMLType {
	t, err := ParseGGMLType(value)
	if err != nil {
		panic(err)
	}
	return t
}

// ToYZMAType converts to the native cache type; auto is the native -1 sentinel.
func (gt GGMLType) ToYZMAType() llama.GGMLType {
	switch gt {
	case GGMLTypeF32:
		return llama.GGMLTypeF32
	case GGMLTypeF16:
		return llama.GGMLTypeF16
	case GGMLTypeF8E4M3:
		return llama.GGMLTypeF8_E4M3
	case GGMLTypeQ4_0:
		return llama.GGMLTypeQ4_0
	case GGMLTypeQ4_1:
		return llama.GGMLTypeQ4_1
	case GGMLTypeQ5_0:
		return llama.GGMLTypeQ5_0
	case GGMLTypeQ5_1:
		return llama.GGMLTypeQ5_1
	case GGMLTypeQ8_0:
		return llama.GGMLTypeQ8_0
	case GGMLTypeBF16:
		return llama.GGMLTypeBF16
	default:
		return llama.GGMLType(-1)
	}
}

// ToVRAMType returns the cache type ID used by Kronk's memory estimators.
// Unlike native GGML IDs, 0 means auto and 50 means F32.
func (gt GGMLType) ToVRAMType() int32 {
	switch gt {
	case GGMLTypeAuto:
		return 0
	case GGMLTypeF32:
		return 50
	default:
		return int32(gt.ToYZMAType())
	}
}

// GGMLTypeFromYZMA converts a supported native cache type, defaulting to auto.
func GGMLTypeFromYZMA(t llama.GGMLType) GGMLType {
	switch t {
	case llama.GGMLTypeF32:
		return GGMLTypeF32
	case llama.GGMLTypeF16:
		return GGMLTypeF16
	case llama.GGMLTypeF8_E4M3:
		return GGMLTypeF8E4M3
	case llama.GGMLTypeQ4_0:
		return GGMLTypeQ4_0
	case llama.GGMLTypeQ4_1:
		return GGMLTypeQ4_1
	case llama.GGMLTypeQ5_0:
		return GGMLTypeQ5_0
	case llama.GGMLTypeQ5_1:
		return GGMLTypeQ5_1
	case llama.GGMLTypeQ8_0:
		return GGMLTypeQ8_0
	case llama.GGMLTypeBF16:
		return GGMLTypeBF16
	default:
		return GGMLTypeAuto
	}
}

// =============================================================================

// FlashAttentionType controls Flash Attention. Its zero value is enabled.
type FlashAttentionType struct {
	value string
}

var flashAttentionTypes = make(map[string]FlashAttentionType)

var (
	// FlashAttentionEnabled forces Flash Attention on.
	FlashAttentionEnabled = newFlashAttentionType("enabled")
	// FlashAttentionDisabled forces Flash Attention off.
	FlashAttentionDisabled = newFlashAttentionType("disabled")
	// FlashAttentionAuto lets llama.cpp decide.
	FlashAttentionAuto = newFlashAttentionType("auto")
)

func newFlashAttentionType(value string) FlashAttentionType {
	t := FlashAttentionType{value: value}
	flashAttentionTypes[value] = t
	return t
}

// String returns the canonical Flash Attention name.
func (fat FlashAttentionType) String() string {
	if fat.IsZero() {
		return "enabled"
	}
	return fat.value
}

// Equal provides support for comparison and testing.
func (fat FlashAttentionType) Equal(other FlashAttentionType) bool {
	return fat.String() == other.String()
}

// IsZero reports whether the mode is unset.
func (fat FlashAttentionType) IsZero() bool { return fat.value == "" }

// MarshalText provides support for logging and serialization.
func (fat FlashAttentionType) MarshalText() ([]byte, error) { return []byte(fat.String()), nil }

// UnmarshalText parses a known Flash Attention mode.
func (fat *FlashAttentionType) UnmarshalText(data []byte) error {
	parsed, err := ParseFlashAttentionType(string(data))
	if err != nil {
		return err
	}
	*fat = parsed
	return nil
}

// MarshalJSON implements json.Marshaler.
func (fat FlashAttentionType) MarshalJSON() ([]byte, error) { return json.Marshal(fat.String()) }

// UnmarshalJSON implements json.Unmarshaler.
func (fat *FlashAttentionType) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	return fat.UnmarshalText([]byte(value))
}

// MarshalYAML implements yaml.Marshaler.
func (fat FlashAttentionType) MarshalYAML() (any, error) { return fat.String(), nil }

// UnmarshalYAML implements yaml.Unmarshaler.
func (fat *FlashAttentionType) UnmarshalYAML(unmarshal func(any) error) error {
	var value string
	if err := unmarshal(&value); err != nil {
		return err
	}
	return fat.UnmarshalText([]byte(value))
}

// ParseFlashAttentionType parses a mode name or a supported boolean alias.
func ParseFlashAttentionType(value string) (FlashAttentionType, error) {
	name := strings.ToLower(strings.TrimSpace(value))
	switch name {
	case "on", "true", "1":
		name = "enabled"
	case "off", "false", "0":
		name = "disabled"
	case "":
		name = "auto"
	}
	t, exists := flashAttentionTypes[name]
	if !exists {
		return FlashAttentionType{}, fmt.Errorf("unknown flash attention type: %s", value)
	}
	return t, nil
}

// MustParseFlashAttentionType parses a mode and panics for an unknown name.
func MustParseFlashAttentionType(value string) FlashAttentionType {
	t, err := ParseFlashAttentionType(value)
	if err != nil {
		panic(err)
	}
	return t
}

func (fat FlashAttentionType) toYZMAType() llama.FlashAttentionType {
	switch fat {
	case FlashAttentionDisabled:
		return llama.FlashAttentionTypeDisabled
	case FlashAttentionAuto:
		return llama.FlashAttentionTypeAuto
	default:
		return llama.FlashAttentionTypeEnabled
	}
}

// DerefFlashAttention returns the mode, defaulting to auto when nil.
func DerefFlashAttention(p *FlashAttentionType) FlashAttentionType {
	if p == nil {
		return FlashAttentionAuto
	}
	return *p
}

// =============================================================================

// KVCacheMode controls whether slots use dedicated partitions or shared capacity.
// The zero value is unset; Config defaults a nil pointer to partitioned.
type KVCacheMode struct {
	value string
}

var kvCacheModes = make(map[string]KVCacheMode)

var (
	// KVCachePartitioned reserves a context-window-sized partition per slot.
	KVCachePartitioned = newKVCacheMode("partitioned")
	// KVCacheShared shares aggregate capacity while Kronk limits each request.
	KVCacheShared = newKVCacheMode("shared")
)

func newKVCacheMode(value string) KVCacheMode {
	m := KVCacheMode{value: value}
	kvCacheModes[value] = m
	return m
}

// String returns the cache layout name.
func (kcm KVCacheMode) String() string { return kcm.value }

// Equal provides support for comparison and testing.
func (kcm KVCacheMode) Equal(other KVCacheMode) bool { return kcm.value == other.value }

// IsZero reports whether the layout is unset.
func (kcm KVCacheMode) IsZero() bool { return kcm.value == "" }

// MarshalText provides support for logging and serialization.
func (kcm KVCacheMode) MarshalText() ([]byte, error) { return []byte(kcm.value), nil }

// UnmarshalText parses a known cache layout.
func (kcm *KVCacheMode) UnmarshalText(data []byte) error {
	parsed, err := ParseKVCacheMode(string(data))
	if err != nil {
		return err
	}
	*kcm = parsed
	return nil
}

// MarshalJSON implements json.Marshaler.
func (kcm KVCacheMode) MarshalJSON() ([]byte, error) { return json.Marshal(kcm.value) }

// UnmarshalJSON implements json.Unmarshaler.
func (kcm *KVCacheMode) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	return kcm.UnmarshalText([]byte(value))
}

// MarshalYAML implements yaml.Marshaler.
func (kcm KVCacheMode) MarshalYAML() (any, error) { return kcm.value, nil }

// UnmarshalYAML implements yaml.Unmarshaler.
func (kcm *KVCacheMode) UnmarshalYAML(unmarshal func(any) error) error {
	var value string
	if err := unmarshal(&value); err != nil {
		return err
	}
	return kcm.UnmarshalText([]byte(value))
}

// ParseKVCacheMode validates a cache layout name. Names are case sensitive.
func ParseKVCacheMode(value string) (KVCacheMode, error) {
	m, exists := kvCacheModes[value]
	if !exists {
		return KVCacheMode{}, fmt.Errorf("parse-kv-cache-mode: unknown mode %q (valid: partitioned, shared)", value)
	}
	return m, nil
}

// MustParseKVCacheMode parses a layout and panics for an unknown name.
func MustParseKVCacheMode(value string) KVCacheMode {
	m, err := ParseKVCacheMode(value)
	if err != nil {
		panic(err)
	}
	return m
}
