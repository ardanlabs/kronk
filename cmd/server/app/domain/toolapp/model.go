package toolapp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	buckypool "github.com/ardanlabs/kronk/sdk/bucky/pool"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
	malinapool "github.com/ardanlabs/kronk/sdk/malina/pool"
	"github.com/ardanlabs/kronk/sdk/pool"
	"github.com/ardanlabs/kronk/sdk/tools/libs"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

// IndexResponse reports the file checks from an index rebuild.
type IndexResponse models.IndexSummary

// Encode implements the encoder interface.
func (app IndexResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

// VersionResponse returns information about the installed libraries.
type VersionResponse struct {
	Status       string `json:"status"`
	Arch         string `json:"arch,omitempty"`
	OS           string `json:"os,omitempty"`
	Processor    string `json:"processor,omitempty"`
	Latest       string `json:"latest,omitempty"`
	Current      string `json:"current,omitempty"`
	AllowUpgrade bool   `json:"allow_upgrade"`
}

// Encode implements the encoder interface.
func (app VersionResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toAppVersionTag(status string, vt libs.VersionTag, allowUpgrade bool) VersionResponse {
	return VersionResponse{
		Status:       status,
		Arch:         vt.Arch,
		OS:           vt.OS,
		Processor:    vt.Processor,
		Latest:       vt.Latest,
		Current:      vt.Version,
		AllowUpgrade: allowUpgrade,
	}
}

func toAppVersion(status string, vt libs.VersionTag, allowUpgrade bool) string {
	vi := toAppVersionTag(status, vt, allowUpgrade)

	d, err := json.Marshal(vi)
	if err != nil {
		return fmt.Sprintf("data: {\"Status\":%q}\n\n", err.Error())
	}

	return fmt.Sprintf("data: %s\n\n", string(d))
}

// =============================================================================

// ListModelDetail provides information about a model.
type ListModelDetail struct {
	ID                   string          `json:"id"`
	Object               string          `json:"object"`
	Created              int64           `json:"created"`
	OwnedBy              string          `json:"owned_by"`
	ModelFamily          string          `json:"model_family"`
	TokenizerFingerprint string          `json:"tokenizer_fingerprint,omitempty"`
	Size                 int64           `json:"size"`
	Modified             time.Time       `json:"modified"`
	Validated            bool            `json:"validated"`
	HasProjection        bool            `json:"has_projection"`
	Sampling             *SamplingConfig `json:"sampling,omitempty"`
	DraftModelID         string          `json:"draft_model_id,omitempty"`
	Error                string          `json:"error,omitempty"`
}

// ListModelInfoResponse contains the list of models loaded in the system.
type ListModelInfoResponse struct {
	Object string            `json:"object"`
	Data   []ListModelDetail `json:"data"`
}

// Encode implements the encoder interface.
func (app ListModelInfoResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toListModelsInfo(modelFiles []models.File, modelConfigs map[string]models.ModelConfig, configErrors map[string]string) ListModelInfoResponse {
	list := ListModelInfoResponse{
		Object: "list",
	}

	for _, mf := range modelFiles {
		detail := ListModelDetail{
			ID:                   mf.ID,
			Object:               "model",
			Created:              mf.Modified.UnixMilli(),
			OwnedBy:              mf.OwnedBy,
			ModelFamily:          mf.ModelFamily,
			TokenizerFingerprint: mf.TokenizerFingerprint,
			Size:                 mf.Size,
			Modified:             mf.Modified,
			Validated:            mf.Validated,
			HasProjection:        mf.HasProjection,
			Error:                configErrors[mf.ID],
		}

		if rmc, ok := modelConfigs[mf.ID]; ok {
			detail.Sampling = new(toAppSamplingConfig(rmc.Sampling))
			if rmc.DraftModel != nil && rmc.DraftModel.ModelID != "" {
				detail.DraftModelID = rmc.DraftModel.ModelID
			}
		}

		list.Data = append(list.Data, detail)
	}

	slices.SortFunc(list.Data, func(a, b ListModelDetail) int {
		return strings.Compare(strings.ToLower(a.ID), strings.ToLower(b.ID))
	})

	return list
}

// =============================================================================

// OpenAIModel is a single entry in the OpenAI-compatible /v1/models list.
type OpenAIModel struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

// Encode implements the encoder interface.
func (app OpenAIModel) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

// OpenAIModelsResponse is the OpenAI-compatible response for GET /v1/models.
// Apps like OpenWebUI call this endpoint to discover available models.
type OpenAIModelsResponse struct {
	Object string        `json:"object"`
	Data   []OpenAIModel `json:"data"`
}

// Encode implements the encoder interface.
func (app OpenAIModelsResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toOpenAIModels(modelFiles []models.File) OpenAIModelsResponse {
	resp := OpenAIModelsResponse{
		Object: "list",
		Data:   make([]OpenAIModel, 0, len(modelFiles)),
	}

	for _, mf := range modelFiles {
		model := toOpenAIModel(mf)
		if !strings.Contains(model.ID, "/") {
			model.ID = model.OwnedBy + "/" + model.ID
		}
		resp.Data = append(resp.Data, model)
	}

	slices.SortFunc(resp.Data, func(a, b OpenAIModel) int {
		return strings.Compare(strings.ToLower(a.ID), strings.ToLower(b.ID))
	})

	return resp
}

func toOpenAIModel(mf models.File) OpenAIModel {
	ownedBy := mf.OwnedBy
	if ownedBy == "" {
		ownedBy = "kronk"
	}

	return OpenAIModel{
		ID:      mf.ID,
		Object:  "model",
		Created: mf.Modified.Unix(),
		OwnedBy: ownedBy,
	}
}

// =============================================================================

// ModelInfoResponse returns information about a model.
type ModelInfoResponse struct {
	ID            string            `json:"id"`
	Object        string            `json:"object"`
	Created       int64             `json:"created"`
	OwnedBy       string            `json:"owned_by"`
	Desc          string            `json:"desc"`
	Size          int64             `json:"size"`
	FileType      int64             `json:"file_type"`
	Quantization  string            `json:"quantization"`
	HasProjection bool              `json:"has_projection"`
	Template      string            `json:"template"`
	Metadata      map[string]string `json:"metadata"`
	ModelConfig   *ModelConfig      `json:"model_config,omitempty"`
	Vram          *VRAMResponse     `json:"vram,omitempty"`
	Summary       *ModelSummary     `json:"summary,omitempty"`
}

// ModelSummary contains shared model facts and optional resolved load settings.
type ModelSummary struct {
	ModelType          string                      `json:"model_type"`
	SequenceProcessing string                      `json:"sequence_processing"`
	Parameters         string                      `json:"parameters"`
	Quantization       string                      `json:"quantization"`
	Capabilities       *models.CatalogCapabilities `json:"capabilities,omitempty"`
	MTPSource          models.MTPSource            `json:"mtp_source,omitzero"`
	Speculation        model.SpeculationMode       `json:"speculation,omitzero"`
	ClassicDraft       string                      `json:"classic_draft,omitempty"`
	ContextWindow      *int                        `json:"context_window"`
	RopeScaling        model.RopeScalingType       `json:"rope_scaling,omitzero"`
	YarnOrigCtx        *int                        `json:"yarn_orig_ctx"`
	Sampling           map[string]float64          `json:"sampling,omitempty"`
}

func toModelSummary(mi models.ModelInfo, rmc *models.ModelConfig) ModelSummary {
	profile := arch.ResolveForModel(mi.Metadata, mi.ID)
	summary := ModelSummary{
		ModelType:          "Unknown",
		SequenceProcessing: profile.SequenceProcessing,
		Parameters:         models.ParametersLabel(mi.Metadata),
		Quantization:       mi.Quantization,
		MTPSource:          models.MTPSourceFor(mi.Metadata, mi.HasMTP),
	}
	if profile.Architecture != "" {
		summary.ModelType = profile.ParameterActivation()
		caps := models.CapabilitiesForModel(mi.Metadata, mi.HasProjection, mi.ID)
		caps.MTP = !summary.MTPSource.IsZero()
		caps = caps.WithDraft(models.DraftMethod{})
		summary.Capabilities = &caps
	}
	if rmc == nil {
		return summary
	}

	summary.ContextWindow = rmc.PtrContextWindow
	summary.Speculation = rmc.ToKronkConfig().SpeculationMode()
	summary.RopeScaling = rmc.RopeScaling
	summary.YarnOrigCtx = rmc.PtrYarnOrigCtx
	if rmc.DraftModel != nil {
		summary.ClassicDraft = rmc.DraftModel.ModelID
	}
	sampling := rmc.Sampling.WithMetadataDefaults(mi.Metadata)
	summary.Sampling = map[string]float64{
		"temperature":    float64(sampling.Temperature),
		"top_k":          float64(sampling.TopK),
		"top_p":          float64(sampling.TopP),
		"min_p":          float64(sampling.MinP),
		"repeat_penalty": float64(sampling.RepeatPenalty),
		"repeat_last_n":  float64(sampling.RepeatLastN),
	}
	return summary
}

// Encode implements the encoder interface.
func (app ModelInfoResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toModelInfo(fi models.FileInfo, mi models.ModelInfo, rmc models.ModelConfig, vramResp *VRAMResponse) ModelInfoResponse {
	metadata := make(map[string]string, len(mi.Metadata))
	for k, v := range mi.Metadata {
		metadata[k] = formatMetadataValue(k, v)
	}

	nSeqMax := 1
	if rmc.PtrNSeqMax != nil {
		nSeqMax = max(*rmc.PtrNSeqMax, 1)
	}

	queueDepth := model.DefaultQueueDepth
	if rmc.PtrQueueDepth != nil && *rmc.PtrQueueDepth != 0 {
		queueDepth = *rmc.PtrQueueDepth
	}

	admissionCapacity := nSeqMax * queueDepth
	if mi.IsEmbedModel || mi.IsRerankModel {
		queueDepth = 1
		admissionCapacity = nSeqMax
	}

	kronkConfig := rmc.ToKronkConfig()

	mir := ModelInfoResponse{
		ID:            fi.ID,
		Object:        fi.Object,
		Created:       fi.Created,
		OwnedBy:       fi.OwnedBy,
		Desc:          mi.Desc,
		Size:          fi.Size,
		FileType:      mi.FileType,
		Quantization:  mi.Quantization,
		HasProjection: mi.HasProjection,
		Template:      rmc.Template,
		Metadata:      metadata,
		ModelConfig: &ModelConfig{
			PtrContextWindow:                   rmc.PtrContextWindow,
			PtrPrefillBatchSize:                rmc.PtrPrefillBatchSize,
			PtrPrefillBatchSizeWhileGenerating: rmc.PtrPrefillBatchSizeWhileGenerating,
			PtrPhysicalBatchSize:               rmc.PtrPhysicalBatchSize,
			PtrImageBatchTokenCapacity:         rmc.PtrImageBatchTokenCapacity,
			PtrImageTokenBudget:                rmc.PtrImageTokenBudget,
			PtrNThreads:                        rmc.PtrNThreads,
			PtrNThreadsBatch:                   rmc.PtrNThreadsBatch,
			ActivationType:                     kronkConfig.ActivationType(),
			CacheTypeK:                         rmc.CacheTypeK,
			CacheTypeV:                         rmc.CacheTypeV,
			KVCacheMode:                        kronkConfig.KVCacheMode(),
			KVCacheOffload:                     kronkConfig.KVCacheOffload(),
			LoadMode:                           model.DerefLoadMode(rmc.PtrLoadMode),
			NUMA:                               rmc.NUMA,
			FlashAttention:                     model.DerefFlashAttention(rmc.FlashAttention),
			PtrNSeqMax:                         rmc.PtrNSeqMax,
			QueueDepth:                         queueDepth,
			AdmissionCapacity:                  admissionCapacity,
			PtrIMCSessionCapacity:              rmc.PtrIMCSessionCapacity,
			PtrOffloadKQV:                      rmc.PtrOffloadKQV,
			PtrOpOffload:                       rmc.PtrOpOffload,
			PtrProjOnCPU:                       rmc.PtrProjOnCPU,
			ProjDevice:                         rmc.ProjDevice,
			PtrNGpuLayers:                      rmc.PtrNGpuLayers,
			PtrSplitMode:                       rmc.PtrSplitMode,
			TensorSplit:                        rmc.TensorSplit,
			TensorBuftOverrides:                rmc.TensorBuftOverrides,
			PtrMainGPU:                         rmc.PtrMainGPU,
			Devices:                            rmc.Devices,
			MoE:                                toAppMoEConfig(rmc.MoE),
			PtrSWAFull:                         rmc.PtrSWAFull,
			PtrIncrementalCache:                rmc.PtrIncrementalCache,
			PtrIMCRAMCopy:                      rmc.PtrIMCRAMCopy,
			PtrCacheMinTokens:                  rmc.PtrCacheMinTokens,
			RopeScaling:                        rmc.RopeScaling,
			PtrRopeFreqBase:                    rmc.PtrRopeFreqBase,
			PtrRopeFreqScale:                   rmc.PtrRopeFreqScale,
			PtrYarnExtFactor:                   rmc.PtrYarnExtFactor,
			PtrYarnAttnFactor:                  rmc.PtrYarnAttnFactor,
			PtrYarnBetaFast:                    rmc.PtrYarnBetaFast,
			PtrYarnBetaSlow:                    rmc.PtrYarnBetaSlow,
			PtrYarnOrigCtx:                     rmc.PtrYarnOrigCtx,
			Sampling:                           toAppSamplingConfig(rmc.Sampling),
		},
		Vram: vramResp,
	}

	return mir
}

func formatMetadataValue(key string, value string) string {
	if len(value) < 2 || value[0] != '[' {
		return value
	}

	inner := value[1 : len(value)-1]
	elements := strings.Split(inner, " ")

	if len(elements) <= 6 {
		return value
	}

	if key == "tokenizer.chat_template" {
		return value
	}

	first := elements[:3]

	return fmt.Sprintf("[%s, ...]", strings.Join(first, ", "))
}

// =============================================================================

// ModelDetail provides details for the models in the cache.
//
// Backend distinguishes kronk (llama.cpp) entries from bucky
// (whisper) entries so the BUI can label rows and route Unload to the
// right pool.
type ModelDetail struct {
	ID            string    `json:"id"`
	Backend       string    `json:"backend"`
	OwnedBy       string    `json:"owned_by"`
	ModelFamily   string    `json:"model_family"`
	Size          int64     `json:"size"`
	VRAMTotal     int64     `json:"vram_total"`
	KVCache       int64     `json:"kv_cache"`
	Slots         int       `json:"slots"`
	ExpiresAt     time.Time `json:"expires_at"`
	ActiveStreams int       `json:"active_streams"`
	Status        string    `json:"status"`
}

// ModelDetailsResponse is a collection of model detail.
type ModelDetailsResponse []ModelDetail

// Encode implements the encoder interface.
func (app ModelDetailsResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toModelDetails(models []pool.ModelDetail) ModelDetailsResponse {
	details := make(ModelDetailsResponse, len(models))

	for i, model := range models {
		details[i] = ModelDetail{
			ID:            model.ID,
			Backend:       model.Backend,
			OwnedBy:       model.OwnedBy,
			ModelFamily:   model.ModelFamily,
			Size:          model.Size,
			VRAMTotal:     model.VRAMTotal,
			KVCache:       model.KVCache,
			Slots:         model.Slots,
			ExpiresAt:     model.ExpiresAt,
			ActiveStreams: model.ActiveStreams,
			Status:        model.Status,
		}
	}

	return details
}

// fromBuckyDetails converts bucky pool ModelDetail entries into the
// shared API response shape. Whisper has no separate KV-cache measurement;
// Slots reports the configured state count. OwnedBy is set to "ggml" because
// every bundled whisper file is the GGML/ggerganov-hosted conversion. ModelFamily
// surfaces the whisper architecture ("tiny", "base", "small", …) plus
// an .en suffix when the model is english-only.
func fromBuckyDetails(models []buckypool.ModelDetail) ModelDetailsResponse {
	details := make(ModelDetailsResponse, len(models))

	for i, m := range models {
		family := m.ModelType
		if family != "" && !m.Multilingual {
			family += ".en"
		}

		details[i] = ModelDetail{
			ID:            m.ID,
			Backend:       m.Backend,
			OwnedBy:       "ggml",
			ModelFamily:   family,
			Size:          m.Size,
			VRAMTotal:     m.VRAMTotal,
			Slots:         m.Slots,
			ExpiresAt:     m.ExpiresAt,
			ActiveStreams: m.ActiveStreams,
			Status:        m.Status,
		}
	}

	return details
}

// fromMalinaDetails converts Malina pool entries into the shared model status
// response shape.
func fromMalinaDetails(models []malinapool.ModelDetail) ModelDetailsResponse {
	details := make(ModelDetailsResponse, len(models))

	for i, m := range models {
		details[i] = ModelDetail{
			ID:            m.ID,
			Backend:       m.Backend,
			ModelFamily:   m.ModelFamily,
			Size:          m.Size,
			VRAMTotal:     m.VRAMTotal,
			Slots:         m.Slots,
			ExpiresAt:     m.ExpiresAt,
			ActiveStreams: m.ActiveGenerations,
			Status:        m.Status,
		}
	}

	return details
}

// =============================================================================

// UnloadResponse represents the output for a model unload operation.
type UnloadResponse struct {
	Status string `json:"status"`
	ID     string `json:"id"`
}

// Encode implements the encoder interface.
func (app UnloadResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

// UnloadRequest represents the input for unloading a model from the cache.
type UnloadRequest struct {
	ID string `json:"id"`
}

// Decode implements the decoder interface.
func (app *UnloadRequest) Decode(data []byte) error {
	return json.Unmarshal(data, app)
}

// Validate checks the request is valid.
func (app *UnloadRequest) Validate() error {
	if app.ID == "" {
		return fmt.Errorf("id is required")
	}
	return nil
}
