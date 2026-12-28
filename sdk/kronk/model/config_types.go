package model

import (
	"encoding/json"
	"fmt"
	"strings"

	internalspec "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// ActivationType selects the requested precision of intermediate activations.
// Its zero value is unset.
type ActivationType struct{ value string }

var activationTypes = make(map[string]ActivationType)

var (
	// ActivationTypeBF16 requests BF16 where supported, with F32 fallback.
	ActivationTypeBF16 = newActivationType("bf16")
	// ActivationTypeF32 keeps activations in full precision.
	ActivationTypeF32 = newActivationType("f32")
)

func newActivationType(value string) ActivationType {
	at := ActivationType{value: value}
	activationTypes[value] = at
	return at
}

// String returns the precision name.
func (at ActivationType) String() string { return at.value }

// Equal reports whether both precisions are the same.
func (at ActivationType) Equal(other ActivationType) bool { return at == other }

// IsZero reports whether the precision is unset.
func (at ActivationType) IsZero() bool { return at.value == "" }

// MarshalText returns the configuration spelling.
func (at ActivationType) MarshalText() ([]byte, error) { return []byte(at.value), nil }

// UnmarshalText accepts only activation precisions supported by llama.cpp.
func (at *ActivationType) UnmarshalText(data []byte) error {
	parsed, err := ParseActivationType(string(data))
	if err != nil {
		return err
	}
	*at = parsed
	return nil
}

// ParseActivationType validates an activation precision.
func ParseActivationType(value string) (ActivationType, error) {
	at, ok := activationTypes[value]
	if !ok {
		return ActivationType{}, fmt.Errorf("activation-type: got %q, want bf16 or f32", value)
	}
	return at, nil
}

// MustParseActivationType parses a precision and panics for an unknown name.
func MustParseActivationType(value string) ActivationType {
	at, err := ParseActivationType(value)
	if err != nil {
		panic(err)
	}
	return at
}

// LazyMode controls on-demand tensor reading. Its zero value is auto.
type LazyMode struct {
	value string
}

var lazyModes = make(map[string]LazyMode)

var (
	// LazyModeAuto enables lazy reading for eligible tensors larger than 4 GiB
	// when all selected devices support mmap.
	LazyModeAuto = newLazyMode("auto")
	// LazyModeOff reads eligible tensors up front like ordinary weights.
	LazyModeOff = newLazyMode("off")
	// LazyModeOn requests lazy reading regardless of eligible tensor size.
	LazyModeOn = newLazyMode("on")
)

func newLazyMode(value string) LazyMode {
	m := LazyMode{value: value}
	lazyModes[value] = m
	return m
}

// String returns the canonical lazy mode name.
func (lm LazyMode) String() string {
	if lm.IsZero() {
		return "auto"
	}
	return lm.value
}

// Equal provides support for comparison and testing.
func (lm LazyMode) Equal(other LazyMode) bool { return lm.String() == other.String() }

// IsZero reports whether the mode is unset.
func (lm LazyMode) IsZero() bool { return lm.value == "" }

// MarshalText provides support for logging and serialization.
func (lm LazyMode) MarshalText() ([]byte, error) { return []byte(lm.String()), nil }

// UnmarshalText parses a known lazy mode.
func (lm *LazyMode) UnmarshalText(data []byte) error {
	parsed, err := ParseLazyMode(string(data))
	if err != nil {
		return err
	}
	*lm = parsed
	return nil
}

// MarshalJSON implements json.Marshaler.
func (lm LazyMode) MarshalJSON() ([]byte, error) { return json.Marshal(lm.String()) }

// UnmarshalJSON implements json.Unmarshaler.
func (lm *LazyMode) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	return lm.UnmarshalText([]byte(value))
}

// MarshalYAML implements yaml.Marshaler.
func (lm LazyMode) MarshalYAML() (any, error) { return lm.String(), nil }

// UnmarshalYAML implements yaml.Unmarshaler.
func (lm *LazyMode) UnmarshalYAML(unmarshal func(any) error) error {
	var value string
	if err := unmarshal(&value); err != nil {
		return err
	}
	return lm.UnmarshalText([]byte(value))
}

// ParseLazyMode parses a lazy mode name.
func ParseLazyMode(value string) (LazyMode, error) {
	name := strings.ToLower(strings.TrimSpace(value))
	if name == "" {
		name = "auto"
	}
	m, exists := lazyModes[name]
	if !exists {
		return LazyModeAuto, fmt.Errorf("parse-lazy-mode: unknown lazy mode: %s (valid: auto, off, on)", value)
	}
	return m, nil
}

// MustParseLazyMode parses a mode and panics for an unknown name.
func MustParseLazyMode(value string) LazyMode {
	m, err := ParseLazyMode(value)
	if err != nil {
		panic(err)
	}
	return m
}

// ToYZMAType converts to the native lazy mode.
func (lm LazyMode) ToYZMAType() llama.LazyMode {
	switch lm {
	case LazyModeOff:
		return llama.LazyModeOff
	case LazyModeOn:
		return llama.LazyModeOn
	default:
		return llama.LazyModeAuto
	}
}

// DerefLazyMode returns the mode, defaulting to auto when nil.
func DerefLazyMode(p *LazyMode) LazyMode {
	if p == nil {
		return LazyModeAuto
	}
	return *p
}

// =============================================================================

// LoadMode controls model weight loading. Its zero value is auto.
type LoadMode struct {
	value string
}

var loadModes = make(map[string]LoadMode)

var (
	// LoadModeAuto uses mmap when every selected device supports it.
	LoadModeAuto = newLoadMode("auto")
	// LoadModeMMap forces memory mapped weights.
	LoadModeMMap = newLoadMode("mmap")
	// LoadModeNone loads without mmap, mlock, or direct I/O.
	LoadModeNone = newLoadMode("none")
	// LoadModeMLock requests resident pages without forcing mmap.
	LoadModeMLock = newLoadMode("mlock")
	// LoadModeDirectIO bypasses the page cache where supported.
	LoadModeDirectIO = newLoadMode("direct-io")
	// LoadModeMMapMLock combines mmap and resident pages.
	LoadModeMMapMLock = newLoadMode("mmap+mlock")
)

func newLoadMode(value string) LoadMode {
	m := LoadMode{value: value}
	loadModes[value] = m
	return m
}

// String returns the canonical load mode name.
func (lm LoadMode) String() string {
	if lm.IsZero() {
		return "auto"
	}
	return lm.value
}

// Equal provides support for comparison and testing.
func (lm LoadMode) Equal(other LoadMode) bool { return lm.String() == other.String() }

// IsZero reports whether the mode is unset.
func (lm LoadMode) IsZero() bool { return lm.value == "" }

// MarshalText provides support for logging and serialization.
func (lm LoadMode) MarshalText() ([]byte, error) { return []byte(lm.String()), nil }

// UnmarshalText parses a known load mode.
func (lm *LoadMode) UnmarshalText(data []byte) error {
	parsed, err := ParseLoadMode(string(data))
	if err != nil {
		return err
	}
	*lm = parsed
	return nil
}

// MarshalJSON implements json.Marshaler.
func (lm LoadMode) MarshalJSON() ([]byte, error) { return json.Marshal(lm.String()) }

// UnmarshalJSON implements json.Unmarshaler.
func (lm *LoadMode) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	return lm.UnmarshalText([]byte(value))
}

// MarshalYAML implements yaml.Marshaler.
func (lm LoadMode) MarshalYAML() (any, error) { return lm.String(), nil }

// UnmarshalYAML implements yaml.Unmarshaler.
func (lm *LoadMode) UnmarshalYAML(unmarshal func(any) error) error {
	var value string
	if err := unmarshal(&value); err != nil {
		return err
	}
	return lm.UnmarshalText([]byte(value))
}

// ParseLoadMode parses a load mode name or direct-I/O alias.
func ParseLoadMode(value string) (LoadMode, error) {
	name := strings.ToLower(strings.TrimSpace(value))
	switch name {
	case "":
		name = "auto"
	case "directio", "dio":
		name = "direct-io"
	}
	m, exists := loadModes[name]
	if !exists {
		return LoadModeAuto, fmt.Errorf("parse-load-mode: unknown load mode: %s (valid: auto, mmap, none, mlock, mmap+mlock, direct-io)", value)
	}
	return m, nil
}

// MustParseLoadMode parses a mode and panics for an unknown name.
func MustParseLoadMode(value string) LoadMode {
	m, err := ParseLoadMode(value)
	if err != nil {
		panic(err)
	}
	return m
}

// ToYZMAType converts to the native load mode.
func (lm LoadMode) ToYZMAType() llama.LoadMode {
	switch lm {
	case LoadModeMMap:
		return llama.LoadModeMmap
	case LoadModeNone:
		return llama.LoadModeNone
	case LoadModeMLock:
		return llama.LoadModeMlock
	case LoadModeMMapMLock:
		return llama.LoadModeMmapMlock
	case LoadModeDirectIO:
		return llama.LoadModeDirectIO
	default:
		return llama.LoadModeAuto
	}
}

// DerefLoadMode returns the mode, defaulting to auto when nil.
func DerefLoadMode(p *LoadMode) LoadMode {
	if p == nil {
		return LoadModeAuto
	}
	return *p
}

// =============================================================================

// SplitMode controls splitting across GPUs. Its zero value is none.
type SplitMode struct {
	value string
}

var splitModes = make(map[string]SplitMode)

var (
	// SplitModeNone uses a single GPU.
	SplitModeNone = newSplitMode("none")
	// SplitModeLayer splits layers and KV across GPUs.
	SplitModeLayer = newSplitMode("layer")
	// SplitModeRow uses legacy row-split parallelism.
	SplitModeRow = newSplitMode("row")
	// SplitModeTensor uses tensor parallelism.
	SplitModeTensor = newSplitMode("tensor")
)

func newSplitMode(value string) SplitMode {
	m := SplitMode{value: value}
	splitModes[value] = m
	return m
}

// String returns the canonical split mode name.
func (sm SplitMode) String() string {
	if sm.IsZero() {
		return "none"
	}
	return sm.value
}

// Equal provides support for comparison and testing.
func (sm SplitMode) Equal(other SplitMode) bool { return sm.String() == other.String() }

// IsZero reports whether the mode is unset.
func (sm SplitMode) IsZero() bool { return sm.value == "" }

// MarshalText provides support for logging and serialization.
func (sm SplitMode) MarshalText() ([]byte, error) { return []byte(sm.String()), nil }

// UnmarshalText parses a known split mode.
func (sm *SplitMode) UnmarshalText(data []byte) error {
	parsed, err := ParseSplitMode(string(data))
	if err != nil {
		return err
	}
	*sm = parsed
	return nil
}

// MarshalJSON implements json.Marshaler.
func (sm SplitMode) MarshalJSON() ([]byte, error) { return json.Marshal(sm.String()) }

// UnmarshalJSON implements json.Unmarshaler.
func (sm *SplitMode) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	return sm.UnmarshalText([]byte(value))
}

// MarshalYAML implements yaml.Marshaler.
func (sm SplitMode) MarshalYAML() (any, error) { return sm.String(), nil }

// UnmarshalYAML implements yaml.Unmarshaler.
func (sm *SplitMode) UnmarshalYAML(unmarshal func(any) error) error {
	var value string
	if err := unmarshal(&value); err != nil {
		return err
	}
	return sm.UnmarshalText([]byte(value))
}

// ParseSplitMode parses a split mode name or a supported alias.
func ParseSplitMode(value string) (SplitMode, error) {
	name := strings.ToLower(strings.TrimSpace(value))
	switch name {
	case "single", "0", "":
		name = "none"
	case "1":
		name = "layer"
	case "2":
		name = "row"
	case "tensor-parallel", "expert-parallel", "3":
		name = "tensor"
	}
	m, exists := splitModes[name]
	if !exists {
		return SplitModeNone, fmt.Errorf("parse-split-mode: unknown split mode: %s (valid: none, layer, row, tensor)", value)
	}
	return m, nil
}

// MustParseSplitMode parses a mode and panics for an unknown name.
func MustParseSplitMode(value string) SplitMode {
	m, err := ParseSplitMode(value)
	if err != nil {
		panic(err)
	}
	return m
}

// ToYZMAType converts to the native split mode.
func (sm SplitMode) ToYZMAType() llama.SplitMode {
	switch sm {
	case SplitModeLayer:
		return llama.SplitModeLayer
	case SplitModeRow:
		return llama.SplitModeRow
	case SplitModeTensor:
		return llama.SplitModeTensor
	default:
		return llama.SplitModeNone
	}
}

// SplitModeFromYZMA converts a supported native split mode, defaulting to none.
func SplitModeFromYZMA(mode llama.SplitMode) SplitMode {
	switch mode {
	case llama.SplitModeLayer:
		return SplitModeLayer
	case llama.SplitModeRow:
		return SplitModeRow
	case llama.SplitModeTensor:
		return SplitModeTensor
	default:
		return SplitModeNone
	}
}

// DefaultSplitMode returns the native layer-split default. The GPU count is
// retained for API compatibility.
func DefaultSplitMode(_ int) SplitMode { return SplitModeLayer }

// =============================================================================

// RopeScalingType controls RoPE scaling. Its zero value is none.
type RopeScalingType struct {
	value string
}

var ropeScalingTypes = make(map[string]RopeScalingType)

var (
	// RopeScalingNone leaves native scaling defaults unchanged.
	RopeScalingNone = newRopeScalingType("none")
	// RopeScalingLinear uses linear interpolation scaling.
	RopeScalingLinear = newRopeScalingType("linear")
	// RopeScalingYaRN uses YaRN scaling.
	RopeScalingYaRN = newRopeScalingType("yarn")
)

func newRopeScalingType(value string) RopeScalingType {
	t := RopeScalingType{value: value}
	if value == "none" {
		t = RopeScalingType{}
	}
	ropeScalingTypes[value] = t
	return t
}

// String returns the canonical scaling name.
func (rst RopeScalingType) String() string {
	if rst.IsZero() {
		return "none"
	}
	return rst.value
}

// Equal provides support for comparison and testing.
func (rst RopeScalingType) Equal(other RopeScalingType) bool { return rst.value == other.value }

// IsZero reports whether the scaling mode is unset.
func (rst RopeScalingType) IsZero() bool { return rst.value == "" }

// MarshalText provides support for logging and serialization.
func (rst RopeScalingType) MarshalText() ([]byte, error) { return []byte(rst.String()), nil }

// UnmarshalText parses a known scaling mode.
func (rst *RopeScalingType) UnmarshalText(data []byte) error {
	parsed, err := ParseRopeScalingType(string(data))
	if err != nil {
		return err
	}
	*rst = parsed
	return nil
}

// MarshalJSON implements json.Marshaler.
func (rst RopeScalingType) MarshalJSON() ([]byte, error) { return json.Marshal(rst.String()) }

// UnmarshalJSON implements json.Unmarshaler.
func (rst *RopeScalingType) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	return rst.UnmarshalText([]byte(value))
}

// MarshalYAML implements yaml.Marshaler.
func (rst RopeScalingType) MarshalYAML() (any, error) { return rst.String(), nil }

// UnmarshalYAML implements yaml.Unmarshaler.
func (rst *RopeScalingType) UnmarshalYAML(unmarshal func(any) error) error {
	var value string
	if err := unmarshal(&value); err != nil {
		return err
	}
	return rst.UnmarshalText([]byte(value))
}

// ParseRopeScalingType parses a scaling name or numeric alias.
func ParseRopeScalingType(value string) (RopeScalingType, error) {
	name := strings.ToLower(strings.TrimSpace(value))
	switch name {
	case "0", "":
		name = "none"
	case "1":
		name = "linear"
	case "2":
		name = "yarn"
	}
	t, exists := ropeScalingTypes[name]
	if !exists {
		return RopeScalingNone, fmt.Errorf("parse-rope-scaling-type: unknown type: %s (valid: none, linear, yarn)", value)
	}
	return t, nil
}

// MustParseRopeScalingType parses a mode and panics for an unknown name.
func MustParseRopeScalingType(value string) RopeScalingType {
	t, err := ParseRopeScalingType(value)
	if err != nil {
		panic(err)
	}
	return t
}

// ToYZMAType converts to the native scaling mode.
func (rst RopeScalingType) ToYZMAType() llama.RopeScalingType {
	switch rst {
	case RopeScalingLinear:
		return llama.RopeScalingTypeLinear
	case RopeScalingYaRN:
		return llama.RopeScalingTypeYARN
	default:
		return llama.RopeScalingTypeNone
	}
}

// =============================================================================

// Set of known decision protocols.
var decisionProtocols = make(map[string]DecisionProtocol)

var (
	// DecisionProtocolOpenJEV identifies the OpenJEV letter-readout protocol.
	DecisionProtocolOpenJEV = newDecisionProtocol("openjev")

	// DecisionProtocolJevStyle identifies the macjev-render-v1 protocol.
	DecisionProtocolJevStyle = newDecisionProtocol("jev-style")

	// DecisionProtocolLaya identifies the Laya and Julia marker-embedding protocol.
	DecisionProtocolLaya = newDecisionProtocol("laya")

	// DecisionProtocolLev identifies the Lev label-readout protocol.
	DecisionProtocolLev = newDecisionProtocol("lev")

	// DecisionProtocolKev identifies the Kev pointer-head protocol.
	DecisionProtocolKev = newDecisionProtocol("kev")

	// DecisionProtocolNimble identifies the Nimble label-readout protocol.
	DecisionProtocolNimble = newDecisionProtocol("nimble")

	// DecisionProtocolClef identifies the Clef joint-head protocol.
	DecisionProtocolClef = newDecisionProtocol("clef")

	// DecisionProtocolClefOmni identifies the Cloudflare Clef-omni joint-head protocol.
	DecisionProtocolClefOmni = newDecisionProtocol("cloudflare-clef-omni")

	// DecisionProtocolPplxDecider identifies the Perplexity label-readout protocol.
	DecisionProtocolPplxDecider = newDecisionProtocol("pplx-decider")

	// DecisionProtocolGraniteSwitch identifies the Granite Switch label-readout protocol.
	DecisionProtocolGraniteSwitch = newDecisionProtocol("granite-switch")

	// DecisionProtocolH2OLightning identifies the H2O Lightning label-readout protocol.
	DecisionProtocolH2OLightning = newDecisionProtocol("h2o-lightning")

	// DecisionProtocolNvidiaNemotronDecision identifies NVIDIA's masked decision protocol.
	DecisionProtocolNvidiaNemotronDecision = newDecisionProtocol("nvidia-nemotron-decision")

	// DecisionProtocolLfm2D1 identifies the LFM2 grouped-label protocol.
	DecisionProtocolLfm2D1 = newDecisionProtocol("lfm2-d1")

	// DecisionProtocolLfm2D1Omni identifies the LFM2 whole-prompt embedding-readout protocol.
	DecisionProtocolLfm2D1Omni = newDecisionProtocol("lfm2-d1-omni")

	// DecisionProtocolLfm3D1 identifies the LFM3 whole-prompt grouped-label protocol.
	DecisionProtocolLfm3D1 = newDecisionProtocol("lfm3-d1")

	// DecisionProtocolLfm3D1Omni identifies the LFM3 multimodal grouped-label protocol.
	DecisionProtocolLfm3D1Omni = newDecisionProtocol("lfm3-d1-omni")

	// DecisionProtocolVllmDecision2 identifies the single-question decision-head protocol.
	DecisionProtocolVllmDecision2 = newDecisionProtocol("vllm-decision2")

	// DecisionProtocolVllmD3 identifies the non-causal whole-prompt label protocol.
	DecisionProtocolVllmD3 = newDecisionProtocol("vllm-d3")
)

// DecisionProtocol identifies the prompt and readout protocol used by a
// decision model.
type DecisionProtocol struct {
	value string
}

func newDecisionProtocol(value string) DecisionProtocol {
	protocol := DecisionProtocol{value: value}
	decisionProtocols[value] = protocol
	return protocol
}

// String returns the name of the decision protocol.
func (dp DecisionProtocol) String() string {
	return dp.value
}

// Equal provides support for the go-cmp package and testing.
func (dp DecisionProtocol) Equal(dp2 DecisionProtocol) bool {
	return dp.value == dp2.value
}

// IsZero reports whether the decision protocol is unset.
func (dp DecisionProtocol) IsZero() bool {
	return dp.value == ""
}

// MarshalText provides support for logging and serialization.
func (dp DecisionProtocol) MarshalText() ([]byte, error) {
	return []byte(dp.value), nil
}

// UnmarshalText parses serialized text into a known DecisionProtocol.
func (dp *DecisionProtocol) UnmarshalText(data []byte) error {
	protocol, err := ParseDecisionProtocol(string(data))
	if err != nil {
		return err
	}

	*dp = protocol
	return nil
}

// ParseDecisionProtocol parses value and returns the corresponding
// DecisionProtocol when it exists.
func ParseDecisionProtocol(value string) (DecisionProtocol, error) {
	if value == "" {
		return DecisionProtocol{}, nil
	}

	protocol, exists := decisionProtocols[value]
	if !exists {
		return DecisionProtocol{}, fmt.Errorf("invalid decision protocol %q", value)
	}

	return protocol, nil
}

// MustParseDecisionProtocol parses value and returns the corresponding
// DecisionProtocol. It panics when value does not identify a known protocol.
func MustParseDecisionProtocol(value string) DecisionProtocol {
	protocol, err := ParseDecisionProtocol(value)
	if err != nil {
		panic(err)
	}

	return protocol
}

// =============================================================================

// Set of known MoE modes.
var moeModes = make(map[string]MoEMode)

var (
	// MoEModeAuto uses catalog defaults.
	MoEModeAuto = newMoEMode("auto")

	// MoEModeExpertsCPU places all routed expert tensors on CPU.
	// Recommended for VRAM-constrained setups.
	MoEModeExpertsCPU = newMoEMode("experts_cpu")

	// MoEModeExpertsGPU keeps all expert tensors on GPU.
	// Requires sufficient VRAM for the full model.
	MoEModeExpertsGPU = newMoEMode("experts_gpu")

	// MoEModeKeepTopN keeps routed experts on GPU for the top N layers.
	// All other expert layers go to CPU.
	MoEModeKeepTopN = newMoEMode("keep_top_n")

	// MoEModeCustom defers to TensorBuftOverrides for expert placement.
	MoEModeCustom = newMoEMode("custom")
)

// MoEMode controls expert placement strategy for Mixture of Experts models.
type MoEMode struct {
	value string
}

func newMoEMode(value string) MoEMode {
	mode := MoEMode{value: value}
	moeModes[value] = mode
	return mode
}

// String returns the name of the MoE mode.
func (mm MoEMode) String() string {
	return mm.value
}

// Equal provides support for the go-cmp package and testing.
func (mm MoEMode) Equal(mm2 MoEMode) bool {
	return mm.value == mm2.value
}

// IsZero reports whether the MoE mode is unset.
func (mm MoEMode) IsZero() bool {
	return mm.value == ""
}

// MarshalText provides support for logging and serialization.
func (mm MoEMode) MarshalText() ([]byte, error) {
	return []byte(mm.value), nil
}

// UnmarshalText parses serialized text into a known MoEMode.
func (mm *MoEMode) UnmarshalText(data []byte) error {
	mode, err := ParseMoEMode(string(data))
	if err != nil {
		return err
	}

	*mm = mode
	return nil
}

// ParseMoEMode parses value and returns the corresponding MoEMode when it
// exists.
func ParseMoEMode(value string) (MoEMode, error) {
	mode, exists := moeModes[value]
	if !exists {
		return MoEMode{}, fmt.Errorf("invalid MoE mode %q", value)
	}

	return mode, nil
}

// MustParseMoEMode parses value and returns the corresponding MoEMode. It
// panics when value does not identify a known MoE mode.
func MustParseMoEMode(value string) MoEMode {
	mode, err := ParseMoEMode(value)
	if err != nil {
		panic(err)
	}

	return mode
}

// =============================================================================

// SpeculationMode selects the speculative-decoding implementation for a model.
type SpeculationMode = internalspec.Mode

var (
	// SpeculationAuto prefers a configured classic drafter, then companion or
	// embedded MTP, then a compatible DFlash2 or DSpark companion.
	SpeculationAuto = internalspec.ModeAuto
	// SpeculationDisabled runs target-only generation.
	SpeculationDisabled = internalspec.ModeDisabled
	// SpeculationClassic requires a separate draft model.
	SpeculationClassic = internalspec.ModeClassic
	// SpeculationMTP requires a companion or embedded MTP implementation.
	SpeculationMTP = internalspec.ModeMTP
	// SpeculationDFlash2 requires a compatible DFlash2 companion implementation.
	SpeculationDFlash2 = internalspec.ModeDFlash2
	// SpeculationDSpark requires a compatible DSpark companion implementation.
	SpeculationDSpark = internalspec.ModeDSpark
)

// ParseSpeculationMode parses a known speculation mode or an unset value.
func ParseSpeculationMode(value string) (SpeculationMode, error) {
	return internalspec.ParseMode(value)
}

// MustParseSpeculationMode parses a mode and panics for an unknown name.
func MustParseSpeculationMode(value string) SpeculationMode {
	return internalspec.MustParseMode(value)
}
