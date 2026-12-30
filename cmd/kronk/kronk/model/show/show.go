// Package show provides the show command code.
package show

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/ardanlabs/kronk/cmd/kronk/client"
	"github.com/ardanlabs/kronk/cmd/kronk/kronk/metadatafmt"
	"github.com/ardanlabs/kronk/cmd/server/app/domain/toolapp"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func runWeb(args []string) error {
	modelID := args[0]

	base, err := client.DefaultURL("/v1/kronk/models")
	if err != nil {
		return fmt.Errorf("default-url: %w", err)
	}
	endpoint := fmt.Sprintf("%s/%s", base, url.PathEscape(modelID))

	fmt.Println("URL:", endpoint)

	cln := client.New(
		client.FmtLogger,
		client.WithBearer(os.Getenv("KRONK_TOKEN")),
	)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	var info toolapp.ModelInfoResponse
	if err := cln.Do(ctx, http.MethodGet, endpoint, nil, &info); err != nil {
		return fmt.Errorf("do: unable to get model information: %w", err)
	}

	printWeb(info)

	return nil
}

func runLocal(mdls *models.Models, mc map[string]models.ModelConfig, args []string) error {
	modelID := args[0]

	fi, err := mdls.FileInformation(modelID)
	if err != nil {
		return fmt.Errorf("unable to retrieve model file info: %w", err)
	}
	fi.ID = modelID

	mi, err := mdls.ModelInformation(modelID)
	if err != nil {
		return fmt.Errorf("unable to retrieve model info: %w", err)
	}

	rmc := mdls.AnalysisDefaults(modelID)
	if override, ok := mc[modelID]; ok {
		models.MergeModelConfig(&rmc, override)
	}

	printLocal(fi, mi, rmc)

	return nil
}

// =============================================================================

func printWeb(mi toolapp.ModelInfoResponse) {
	fmt.Println()
	fmt.Println("Model Details")
	fmt.Println("=============")
	fmt.Printf("ID:          %s\n", mi.ID)
	fmt.Printf("Object:      %s\n", mi.Object)
	fmt.Printf("Created:     %v\n", time.UnixMilli(mi.Created))
	fmt.Printf("OwnedBy:     %s\n", mi.OwnedBy)
	fmt.Printf("Desc:        %s\n", mi.Desc)
	fmt.Printf("Size:        %s\n", formatBytes(mi.Size))
	if mi.Quantization != "" {
		fmt.Printf("Quantization: %s\n", mi.Quantization)
	}
	fmt.Printf("HasProj:     %t\n", mi.HasProjection)
	fmt.Println()

	if mi.ModelConfig != nil {
		fmt.Println("Model Configuration")
		fmt.Println("-------------------")
		fmt.Printf("Context Window:    %s\n", formatIntPtr(mi.ModelConfig.PtrContextWindow))
		fmt.Printf("Prefill Batch:     %s\n", formatIntPtr(mi.ModelConfig.PtrPrefillBatchSize))
		fmt.Printf("Prefill While Generating: %s\n", formatIntPtr(mi.ModelConfig.PtrPrefillBatchSizeWhileGenerating))
		fmt.Printf("Physical Batch:    %s\n", formatIntPtr(mi.ModelConfig.PtrPhysicalBatchSize))
		fmt.Printf("Max Sequences:     %s\n", formatIntPtr(mi.ModelConfig.PtrNSeqMax))
		fmt.Printf("IMC Sessions:      %s\n", formatIntPtr(mi.ModelConfig.PtrIMCSessionCapacity))
		fmt.Printf("Activation Type:   %s\n", mi.ModelConfig.ActivationType)
		fmt.Printf("Cache Type K:      %s\n", mi.ModelConfig.CacheTypeK)
		fmt.Printf("Cache Type V:      %s\n", mi.ModelConfig.CacheTypeV)
		fmt.Printf("KV Cache Layout:   %s\n", mi.ModelConfig.KVCacheMode)
		printKVCacheOffload(mi.ModelConfig.KVCacheOffload)
		fmt.Printf("Incremental Cache:   %s\n", formatBoolPtr(mi.ModelConfig.PtrIncrementalCache))
		fmt.Printf("IMC RAM Copy:      %s\n", formatBoolPtr(mi.ModelConfig.PtrIMCRAMCopy))
		if mi.ModelConfig.RopeScaling.String() != "none" {
			fmt.Printf("RoPE Scaling:      %s\n", mi.ModelConfig.RopeScaling)
			fmt.Printf("YaRN Orig Ctx:     %v\n", formatIntPtr(mi.ModelConfig.PtrYarnOrigCtx))
			if mi.ModelConfig.PtrRopeFreqBase != nil {
				fmt.Printf("RoPE Freq Base:    %g\n", *mi.ModelConfig.PtrRopeFreqBase)
			}
			if mi.ModelConfig.PtrYarnExtFactor != nil {
				fmt.Printf("YaRN Ext Factor:   %g\n", *mi.ModelConfig.PtrYarnExtFactor)
			}
			if mi.ModelConfig.PtrYarnAttnFactor != nil {
				fmt.Printf("YaRN Attn Factor:  %g\n", *mi.ModelConfig.PtrYarnAttnFactor)
			}
		}
		fmt.Println()
	}

	fmt.Println("Metadata")
	fmt.Println("--------")
	for k, v := range mi.Metadata {
		fmt.Printf("  %s: %s\n", k, v)
	}
}

func printLocal(fi models.FileInfo, mi models.ModelInfo, rmc models.ModelConfig) {
	fmt.Println()
	fmt.Println("Model Details")
	fmt.Println("=============")
	fmt.Printf("ID:          %s\n", fi.ID)
	fmt.Printf("Object:      %s\n", fi.Object)
	fmt.Printf("Created:     %v\n", time.UnixMilli(fi.Created))
	fmt.Printf("OwnedBy:     %s\n", fi.OwnedBy)
	fmt.Printf("Desc:        %s\n", mi.Desc)
	fmt.Printf("Size:        %s\n", formatBytes(int64(mi.Size)))
	if mi.Quantization != "" {
		fmt.Printf("Quantization: %s\n", mi.Quantization)
	}
	fmt.Printf("HasProj:     %t\n", mi.HasProjection)
	fmt.Printf("IsEmbed:     %t\n", mi.IsEmbedModel)
	fmt.Printf("IsRerank:    %t\n", mi.IsRerankModel)
	fmt.Println()

	fmt.Println("Model Configuration")
	fmt.Println("-------------------")
	fmt.Printf("Context Window:    %s\n", formatIntPtr(rmc.PtrContextWindow))
	fmt.Printf("Prefill Batch:     %s\n", formatIntPtr(rmc.PtrPrefillBatchSize))
	fmt.Printf("Prefill While Generating: %s\n", formatIntPtr(rmc.PtrPrefillBatchSizeWhileGenerating))
	fmt.Printf("Physical Batch:    %s\n", formatIntPtr(rmc.PtrPhysicalBatchSize))
	fmt.Printf("Max Sequences:     %s\n", formatIntPtr(rmc.PtrNSeqMax))
	fmt.Printf("IMC Sessions:      %s\n", formatIntPtr(rmc.PtrIMCSessionCapacity))
	fmt.Printf("Cache Type K:      %s\n", rmc.CacheTypeK)
	fmt.Printf("Cache Type V:      %s\n", rmc.CacheTypeV)
	cfg := rmc.ToKronkConfig()
	fmt.Printf("Activation Type:   %s\n", cfg.ActivationType())
	fmt.Printf("KV Cache Layout:   %s\n", cfg.KVCacheMode())
	printKVCacheOffload(cfg.KVCacheOffload())
	fmt.Printf("Incremental Cache:   %s\n", formatBoolPtr(rmc.PtrIncrementalCache))
	fmt.Printf("IMC RAM Copy:      %s\n", formatBoolPtr(rmc.PtrIMCRAMCopy))
	if rmc.RopeScaling.String() != "none" {
		fmt.Printf("RoPE Scaling:      %s\n", rmc.RopeScaling)
		fmt.Printf("YaRN Orig Ctx:     %v\n", formatIntPtr(rmc.PtrYarnOrigCtx))
		if rmc.PtrRopeFreqBase != nil {
			fmt.Printf("RoPE Freq Base:    %g\n", *rmc.PtrRopeFreqBase)
		}
		if rmc.PtrYarnExtFactor != nil {
			fmt.Printf("YaRN Ext Factor:   %g\n", *rmc.PtrYarnExtFactor)
		}
		if rmc.PtrYarnAttnFactor != nil {
			fmt.Printf("YaRN Attn Factor:  %g\n", *rmc.PtrYarnAttnFactor)
		}
	}
	fmt.Println()

	fmt.Println("Metadata")
	fmt.Println("--------")
	for k, v := range mi.Metadata {
		fmt.Printf("  %s: %s\n", k, metadatafmt.Value(v))
	}
}

// =============================================================================

func formatBytes(b int64) string {
	const (
		kb int64 = 1000
		mb       = kb * 1000
		gb       = mb * 1000
	)

	switch {
	case b >= gb:
		return fmt.Sprintf("%.2f GB", float64(b)/float64(gb))
	case b >= mb:
		return fmt.Sprintf("%.2f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.2f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d bytes", b)
	}
}

func printKVCacheOffload(offload model.KVCacheOffload) {
	fmt.Printf("KV Cache Offload:  %t\n", offload.Enabled)
	if offload.Enabled {
		fmt.Printf("KV Cache Directory: %s\n", cmp.Or(offload.Directory, "<Kronk base>/kv-cache-offload"))
	}
}

func formatIntPtr(p *int) string {
	if p == nil {
		return "auto"
	}
	return fmt.Sprintf("%d", *p)
}

func formatBoolPtr(p *bool) string {
	if p == nil {
		return "auto"
	}
	return fmt.Sprintf("%t", *p)
}
