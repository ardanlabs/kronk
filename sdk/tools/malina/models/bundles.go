package models

import (
	"cmp"
	"fmt"
	"slices"
)

// Set of known curated bundle names.
var bundleNames = make(map[string]BundleName)

// The curated model bundles supported by Kronk's Malina SDK.
var (
	// BundleSD15 identifies the Stable Diffusion 1.5 bundle.
	BundleSD15 = newBundleName("sd-1.5")

	// BundleControlNetCannySD15 identifies the SD 1.5 Canny ControlNet bundle.
	BundleControlNetCannySD15 = newBundleName("controlnet-canny-sd1.5")

	// BundleControlNetUnionSDXL identifies the SDXL multi-task ControlNet Union bundle.
	BundleControlNetUnionSDXL = newBundleName("controlnet-union-sdxl")

	// BundleRealESRGANX4Anime identifies the Real-ESRGAN 4x anime upscaler bundle.
	BundleRealESRGANX4Anime = newBundleName("realesrgan-x4-anime")

	// BundleKandinskyImageSR20 identifies the Kandinsky ImageSR 2.0 bundle.
	BundleKandinskyImageSR20 = newBundleName("kandinsky-imagesr-2.0")

	// BundleKandinskyImageSR20INT8 identifies the quantized ImageSR 2.0 bundle.
	BundleKandinskyImageSR20INT8 = newBundleName("kandinsky-imagesr-2.0-int8")

	// BundleKandinskyImageSR20Flash identifies the ImageSR 2.0 Flash bundle.
	BundleKandinskyImageSR20Flash = newBundleName("kandinsky-imagesr-2.0-flash")

	// BundleADetailerFaceYOLOv8N identifies the YOLOv8n ADetailer face detector bundle.
	BundleADetailerFaceYOLOv8N = newBundleName("adetailer-face-yolov8n")

	// BundleAnimateDiffSD15 identifies the SD 1.5 AnimateDiff bundle.
	BundleAnimateDiffSD15 = newBundleName("animatediff-sd1.5")

	// BundleNucleusImage identifies the download-only Nucleus-Image bundle.
	BundleNucleusImage = newBundleName("nucleus-image")

	// BundleWan21T2V13B identifies the Wan2.1 1.3B text-to-video bundle.
	BundleWan21T2V13B = newBundleName("wan2.1-t2v-1.3b")

	// BundleFastWan22TI2V5B identifies the download-only FastWan2.2 TI2V bundle.
	BundleFastWan22TI2V5B = newBundleName("fastwan2.2-ti2v-5b")

	// BundleWan22S2V14B identifies the Wan2.2 S2V 14B bundle.
	BundleWan22S2V14B = newBundleName("wan2.2-s2v-14b")

	// BundleSDXLBase10 identifies the Stable Diffusion XL base 1.0 bundle.
	BundleSDXLBase10 = newBundleName("sdxl-base-1.0")

	// BundleLLaDAImageTurbo identifies the LLaDA-Image-Turbo bundle.
	BundleLLaDAImageTurbo = newBundleName("llada-image-turbo")

	// BundleZImageTurbo identifies the Z-Image-Turbo bundle.
	BundleZImageTurbo = newBundleName("z-image-turbo")

	// BundleMOSSImageSFT identifies the MOSS-Image SFT bundle.
	BundleMOSSImageSFT = newBundleName("moss-image-sft")

	// BundleMOSSImageEditHQ identifies the MOSS-Image Edit HQ bundle.
	BundleMOSSImageEditHQ = newBundleName("moss-image-edit-hq")

	// BundleMageFlowTurbo identifies the Mage-Flow text-to-image bundle.
	BundleMageFlowTurbo = newBundleName("mage-flow-turbo")

	// BundleMageFlowEditTurbo identifies the Mage-Flow reference editing bundle.
	BundleMageFlowEditTurbo = newBundleName("mage-flow-edit-turbo")

	// BundleMiniT2IB16 identifies the MiniT2I B/16 bundle.
	BundleMiniT2IB16 = newBundleName("minit2i-b-16")

	// BundleFlux2Klein4B identifies the distilled FLUX.2 Klein 4B bundle.
	BundleFlux2Klein4B = newBundleName("flux2-klein-4b")

	// BundleFlux2KleinBase4B identifies the undistilled FLUX.2 Klein Base 4B bundle.
	BundleFlux2KleinBase4B = newBundleName("flux2-klein-base-4b")

	// BundleZImageTurboControlNetUnion identifies the Z-Image-Turbo Union ControlNet bundle.
	BundleZImageTurboControlNetUnion = newBundleName("z-image-turbo-controlnet-union")
)

// BundleName identifies a curated model bundle.
type BundleName struct {
	value string
}

func newBundleName(value string) BundleName {
	name := BundleName{value: value}
	bundleNames[value] = name
	return name
}

// String returns the bundle name.
func (bn BundleName) String() string {
	return bn.value
}

// Equal provides support for the go-cmp package and testing.
func (bn BundleName) Equal(bn2 BundleName) bool {
	return bn.value == bn2.value
}

// IsZero reports whether the bundle name is unset.
func (bn BundleName) IsZero() bool {
	return bn.value == ""
}

// MarshalText provides support for logging and serialization.
func (bn BundleName) MarshalText() ([]byte, error) {
	return []byte(bn.value), nil
}

// UnmarshalText parses serialized text into a known BundleName.
func (bn *BundleName) UnmarshalText(data []byte) error {
	name, err := ParseBundleName(string(data))
	if err != nil {
		return err
	}

	*bn = name
	return nil
}

// ParseBundleName parses value and returns the corresponding BundleName when
// it exists.
func ParseBundleName(value string) (BundleName, error) {
	name, exists := bundleNames[value]
	if !exists {
		return BundleName{}, fmt.Errorf("invalid Malina bundle name %q", value)
	}

	return name, nil
}

// MustParseBundleName parses value and returns the corresponding BundleName.
// It panics when value does not identify a known bundle.
func MustParseBundleName(value string) BundleName {
	name, err := ParseBundleName(value)
	if err != nil {
		panic(err)
	}

	return name
}

// SupportedBundles returns the curated bundle names in stable sorted order.
func SupportedBundles() []BundleName {
	names := make([]BundleName, 0, len(bundleNames))
	for _, name := range bundleNames {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b BundleName) int {
		return cmp.Compare(a.value, b.value)
	})
	return names
}

// BundleFile describes one bundle file.
type BundleFile struct {
	Role     FileRole
	Filename string
	URL      string
	Size     string
}

// Bundle describes a curated model bundle.
type Bundle struct {
	Name             BundleName
	Description      string
	License          string
	Gated            bool
	BasicTextToImage bool
	Files            []BundleFile
}

// Validate reports whether a bundle has the metadata required by the
// downloader and contains no duplicate component roles.
func (b Bundle) Validate() error {
	if b.Name.IsZero() || b.License == "" || len(b.Files) == 0 {
		return fmt.Errorf("bundle %q: incomplete metadata", b.Name)
	}
	seen := make(map[FileRole]struct{}, len(b.Files))
	for _, file := range b.Files {
		if file.Role.IsZero() || file.Filename == "" || file.URL == "" {
			return fmt.Errorf("bundle %q: incomplete file metadata", b.Name)
		}
		if _, ok := seen[file.Role]; ok {
			return fmt.Errorf("bundle %q: duplicate role %q", b.Name, file.Role)
		}
		seen[file.Role] = struct{}{}
	}
	return nil
}

// Manifest records role-to-path mappings for a complete bundle.
type Manifest struct {
	Bundle  BundleName        `json:"bundle"`
	License string            `json:"license"`
	Gated   bool              `json:"gated"`
	Files   map[string]string `json:"files"`
}

// ManifestFilename is the completion marker filename.
const ManifestFilename = "manifest.json"

// Catalog returns the curated model bundles supported by Kronk's Malina SDK.
func Catalog() []Bundle {
	kleinVAE := BundleFile{Role: RoleVAE, Filename: "flux2-vae.safetensors", URL: "https://huggingface.co/Comfy-Org/Flux-2-Klein-4B/resolve/5b3abca5c0dc1ecd4eaf3340868d09063fc1c965/split_files/vae/flux2-vae.safetensors", Size: "336 MB"}
	kleinLLM := BundleFile{Role: RoleLLM, Filename: "Qwen3-4B-Q4_K_M.gguf", URL: "https://huggingface.co/unsloth/Qwen3-4B-GGUF/resolve/22c9fc8a8c7700b76a1789366280a6a5a1ad1120/Qwen3-4B-Q4_K_M.gguf", Size: "2.5 GB"}
	wanT5 := BundleFile{Role: RoleT5XXL, Filename: "umt5-xxl-encoder-Q4_K_M.gguf", URL: "https://huggingface.co/city96/umt5-xxl-encoder-gguf/resolve/b535255bee98c2b0a59ea7c0ae2dcd0c6657b3b7/umt5-xxl-encoder-Q4_K_M.gguf", Size: "3.7 GB"}
	kandinskyVAE := BundleFile{Role: RoleVAE, Filename: "kandinsky-imagesr-vae.safetensors", URL: "https://huggingface.co/kandinskylab/Kandinsky-ImageSR-2.0/resolve/8c24b59ae1c5a1e7f7f211cbc184e2a3aa6ebd50/vae/diffusion_pytorch_model.safetensors", Size: "168 MB"}
	mageLLM := BundleFile{Role: RoleLLM, Filename: "Qwen3-VL-4B-Instruct-Q4_K_M.gguf", URL: "https://huggingface.co/unsloth/Qwen3-VL-4B-Instruct-GGUF/resolve/00c00da0690c4b14b5539b02c4ea5d7c9102b35e/Qwen3-VL-4B-Instruct-Q4_K_M.gguf", Size: "2.5 GB"}
	mageVAE := BundleFile{Role: RoleVAE, Filename: "mage_flow_vae_bf16.safetensors", URL: "https://huggingface.co/Comfy-Org/Mage-Flow/resolve/6ff68fbf3c667325e961d551691b246791d5eec0/vae/mage_flow_vae_bf16.safetensors", Size: "345 MB"}

	return []Bundle{
		{
			Name:             BundleSD15,
			Description:      "Stable Diffusion v1.5 — classic baseline model, single safetensors file (~4.3 GB).",
			License:          "CreativeML Open RAIL-M",
			BasicTextToImage: true,
			Files: []BundleFile{
				{
					Role:     RoleModel,
					Filename: "v1-5-pruned-emaonly.safetensors",
					URL:      "https://huggingface.co/stable-diffusion-v1-5/stable-diffusion-v1-5/resolve/451f4fe16113bff5a5d2269ed5ad43b0592e9a14/v1-5-pruned-emaonly.safetensors",
					Size:     "4.3 GB",
				},
			},
		},
		{
			Name:        BundleControlNetCannySD15,
			Description: "Quantized SD 1.5 with fp16 Canny ControlNet conditioning. Two files (~2.3 GB total).",
			License:     "CreativeML Open RAIL-M / OpenRAIL",
			Files: []BundleFile{
				{
					Role:     RoleModel,
					Filename: "stable-diffusion-v1-5-pruned-emaonly-Q4_0.gguf",
					URL:      "https://huggingface.co/second-state/stable-diffusion-v1-5-GGUF/resolve/031b5f5df991f511b3f5fa8fed6d99048ababb69/stable-diffusion-v1-5-pruned-emaonly-Q4_0.gguf",
					Size:     "1.6 GB",
				},
				{
					Role:     RoleControlNet,
					Filename: "control_canny-fp16.safetensors",
					URL:      "https://huggingface.co/webui/ControlNet-modules-safetensors/resolve/5194dff6fe5e3d26310a12c527eae8bc02d3a482/control_canny-fp16.safetensors",
					Size:     "723 MB",
				},
			},
		},
		{
			Name:        BundleControlNetUnionSDXL,
			Description: "SDXL base with multi-task ControlNet Union. Set ImgGenParams.ControlType and supply a preprocessed control image. Two files (~9.5 GB total).",
			License:     "CreativeML Open RAIL++-M / Apache-2.0",
			Files: []BundleFile{
				{
					Role:     RoleModel,
					Filename: "sd_xl_base_1.0.safetensors",
					URL:      "https://huggingface.co/stabilityai/stable-diffusion-xl-base-1.0/resolve/462165984030d82259a11f4367a4eed129e94a7b/sd_xl_base_1.0.safetensors",
					Size:     "6.9 GB",
				},
				{
					Role:     RoleControlNet,
					Filename: "diffusion_pytorch_model.safetensors",
					URL:      "https://huggingface.co/xinsir/controlnet-union-sdxl-1.0/resolve/801a4a3fa3d4c936f4feea95b98607bc6726f80c/diffusion_pytorch_model.safetensors",
					Size:     "2.5 GB",
				},
			},
		},
		{
			Name:        BundleRealESRGANX4Anime,
			Description: "Real-ESRGAN 4x anime image upscaler (~18 MB).",
			License:     "BSD-3-Clause",
			Files: []BundleFile{
				{
					Role:     RoleUpscaler,
					Filename: "RealESRGAN_x4plus_anime_6B.pth",
					URL:      "https://github.com/xinntao/Real-ESRGAN/releases/download/v0.2.2.4/RealESRGAN_x4plus_anime_6B.pth",
					Size:     "18 MB",
				},
			},
		},
		{
			Name:        BundleKandinskyImageSR20,
			Description: "Kandinsky ImageSR 2.0 — 1x enhancement or 2x/4x super-resolution with UpscaleKandinskyImage. Transformer and FLUX VAE (~8.1 GB total).",
			License:     "MIT",
			Files: []BundleFile{
				{
					Role:     RoleDiffusion,
					Filename: "kandinsky-imagesr-transformer.safetensors",
					URL:      "https://huggingface.co/kandinskylab/Kandinsky-ImageSR-2.0/resolve/8c24b59ae1c5a1e7f7f211cbc184e2a3aa6ebd50/transformer/diffusion_pytorch_model.safetensors",
					Size:     "7.93 GB",
				},
				kandinskyVAE,
			},
		},
		{
			Name:        BundleKandinskyImageSR20INT8,
			Description: "Kandinsky ImageSR 2.0 4B INT8 — 1x enhancement or 2x/4x super-resolution with UpscaleKandinskyImage. Transformer and FLUX VAE (~4.17 GB total).",
			License:     "MIT",
			Files: []BundleFile{
				{Role: RoleDiffusion, Filename: "Kandinsky-ImageSR-2.0-INT8-ConvRot.safetensors", URL: "https://huggingface.co/kandinskylab/Kandinsky-ImageSR-2.0-INT8-ConvRot/resolve/5e70a96166b13154cad9f773d1fc3d66a27f3946/Kandinsky-ImageSR-2.0-INT8-ConvRot.safetensors", Size: "4.0 GB"},
				kandinskyVAE,
			},
		},
		{
			Name:        BundleKandinskyImageSR20Flash,
			Description: "Kandinsky ImageSR 2.0 Flash — 1x enhancement or 2x/4x super-resolution with UpscaleKandinskyFlashImage. INT8 transformer and FLUX VAE (~2.25 GB total).",
			License:     "MIT",
			Files: []BundleFile{
				{Role: RoleDiffusion, Filename: "Kandinsky-ImageSR-2.0-Flash-INT8-ConvRot.safetensors", URL: "https://huggingface.co/kandinskylab/Kandinsky-ImageSR-2.0-Flash-INT8-ConvRot/resolve/b20680de1a5f756a0fa0c4f25683c656460263e2/Kandinsky-ImageSR-2.0-Flash-INT8-ConvRot.safetensors", Size: "2.08 GB"},
				kandinskyVAE,
			},
		},
		{
			Name:        BundleADetailerFaceYOLOv8N,
			Description: "Quantized SD 1.5 with a converted YOLOv8n ADetailer face detector. Two files (~1.6 GB total).",
			License:     "CreativeML Open RAIL-M / AGPL-3.0",
			Files: []BundleFile{
				{
					Role:     RoleModel,
					Filename: "stable-diffusion-v1-5-pruned-emaonly-Q4_0.gguf",
					URL:      "https://huggingface.co/second-state/stable-diffusion-v1-5-GGUF/resolve/031b5f5df991f511b3f5fa8fed6d99048ababb69/stable-diffusion-v1-5-pruned-emaonly-Q4_0.gguf",
					Size:     "1.6 GB",
				},
				{
					Role:     RoleADetailer,
					Filename: "face_yolov8n.safetensors",
					URL:      "https://huggingface.co/exeterminal/adetailer-yolov8-safetensors/resolve/07ca0bd47f67955bf49e26c24d5aff8d161d81f2/face_yolov8n.safetensors",
					Size:     "6 MB",
				},
			},
		},
		{
			Name:        BundleAnimateDiffSD15,
			Description: "Quantized SD 1.5 with the fp16 AnimateDiff v3 motion module. Two files (~2.4 GB total).",
			License:     "CreativeML Open RAIL-M / Apache-2.0",
			Files: []BundleFile{
				{
					Role:     RoleModel,
					Filename: "stable-diffusion-v1-5-pruned-emaonly-Q4_0.gguf",
					URL:      "https://huggingface.co/second-state/stable-diffusion-v1-5-GGUF/resolve/031b5f5df991f511b3f5fa8fed6d99048ababb69/stable-diffusion-v1-5-pruned-emaonly-Q4_0.gguf",
					Size:     "1.6 GB",
				},
				{
					Role:     RoleMotionModule,
					Filename: "mm_sd15_v3.safetensors",
					URL:      "https://huggingface.co/conrevo/AnimateDiff-A1111/resolve/aa4a0ef5bd366a0ec898e7a64b6fc0f612e37444/motion_module/mm_sd15_v3.safetensors",
					Size:     "837 MB",
				},
			},
		},
		{
			Name:        BundleNucleusImage,
			Description: "Nucleus-Image sparse MoE with Q5_1 diffusion, Q4_K_M Qwen3-VL encoder and Qwen-Image VAE. Three files (~18 GB total).",
			License:     "Apache-2.0",
			Files: []BundleFile{
				{Role: RoleDiffusion, Filename: "Nucleus-Image-Q5_1.gguf", URL: "https://huggingface.co/stduhpf/Nucleus-Image-sdcpp/resolve/932ebda8391a1a6829407c34bd9637ea018e12f3/Nucleus-Image-Q5_1.gguf", Size: "12.7 GB"},
				{Role: RoleLLM, Filename: "Qwen3VL-8B-Instruct-Q4_K_M.gguf", URL: "https://huggingface.co/Qwen/Qwen3-VL-8B-Instruct-GGUF/resolve/f982a07559d4a2f6c8744d840bf6fccab30eea96/Qwen3VL-8B-Instruct-Q4_K_M.gguf", Size: "5.0 GB"},
				{Role: RoleVAE, Filename: "qwen_image_vae.safetensors", URL: "https://huggingface.co/Comfy-Org/Qwen-Image/resolve/1f12b17be14c89b026c51a91d67c32f84bb047bc/split_files/vae/qwen_image_vae.safetensors", Size: "254 MB"},
			},
		},
		{
			Name:        BundleWan21T2V13B,
			Description: "Wan2.1 1.3B text-to-video with Wan2.1 VAE and Q4_K_M UMT5 encoder. Three files (~6.75 GB total); start with 20 steps, CFG 6 and flow shift 3.",
			License:     "Apache-2.0",
			Files: []BundleFile{
				{Role: RoleDiffusion, Filename: "wan2.1_t2v_1.3B_fp16.safetensors", URL: "https://huggingface.co/Comfy-Org/Wan-2.1/resolve/ddc3310a3aea914622253a6ef0f14b114ef62f3d/split_files/diffusion_models/wan2.1_t2v_1.3B_fp16.safetensors", Size: "2.84 GB"},
				{Role: RoleVAE, Filename: "wan_2.1_vae.safetensors", URL: "https://huggingface.co/Comfy-Org/Wan-2.1/resolve/ddc3310a3aea914622253a6ef0f14b114ef62f3d/split_files/vae/wan_2.1_vae.safetensors", Size: "254 MB"},
				wanT5,
			},
		},
		{
			Name:        BundleFastWan22TI2V5B,
			Description: "FastWan2.2 TI2V 5B FullAttn with Wan2.2 VAE and Q4_K_M UMT5 encoder. Three files (~15.1 GB total); use the three-step preset.",
			License:     "Apache-2.0",
			Files: []BundleFile{
				{Role: RoleDiffusion, Filename: "fastwan2.2-ti2v-5b.safetensors", URL: "https://huggingface.co/FastVideo/FastWan2.2-TI2V-5B-FullAttn-Diffusers/resolve/3e187042a324f6f5fb68fd22110a78725253de8f/transformer/diffusion_pytorch_model.safetensors", Size: "10.0 GB"},
				{Role: RoleVAE, Filename: "wan2.2_vae.safetensors", URL: "https://huggingface.co/Comfy-Org/Wan-2.2/resolve/5df3a4a3ed0628002308022198249dbbbd045d09/split_files/vae/wan2.2_vae.safetensors", Size: "1.4 GB"},
				wanT5,
			},
		},
		{
			Name:        BundleWan22S2V14B,
			Description: "Wan2.2 S2V 14B with quantized diffusion and text encoder, VAE, and audio encoder. Four files (~18.4 GB total).",
			License:     "Apache-2.0",
			Files: []BundleFile{
				{
					Role:     RoleDiffusion,
					Filename: "Wan2.2-S2V-14B-Q4_K_M.gguf",
					URL:      "https://huggingface.co/QuantStack/Wan2.2-S2V-14B-GGUF/resolve/f3e3bb574e18741431bc6ba84892f06286c29328/Wan2.2-S2V-14B-Q4_K_M.gguf",
					Size:     "13.9 GB",
				},
				{
					Role:     RoleVAE,
					Filename: "wan_2.1_vae.safetensors",
					URL:      "https://huggingface.co/Comfy-Org/Wan_2.1_ComfyUI_Repackaged/resolve/123acf1cc74bccbb9bfff8ac1ee72edc08c2341d/split_files/vae/wan_2.1_vae.safetensors",
					Size:     "254 MB",
				},
				wanT5,
				{
					Role:     RoleAudioEncoder,
					Filename: "wav2vec2_large_english_fp16.safetensors",
					URL:      "https://huggingface.co/Comfy-Org/Wan_2.2_ComfyUI_Repackaged/resolve/ee6f4a40737a995bf5818954cfce6d59443b0f04/split_files/audio_encoders/wav2vec2_large_english_fp16.safetensors",
					Size:     "631 MB",
				},
			},
		},
		{
			Name:             BundleSDXLBase10,
			Description:      "Stable Diffusion XL base 1.0 — mainstream high-quality baseline, single safetensors file (~6.9 GB).",
			License:          "CreativeML Open RAIL++-M",
			BasicTextToImage: true,
			Files: []BundleFile{
				{
					Role:     RoleModel,
					Filename: "sd_xl_base_1.0.safetensors",
					URL:      "https://huggingface.co/stabilityai/stable-diffusion-xl-base-1.0/resolve/main/sd_xl_base_1.0.safetensors",
					Size:     "6.9 GB",
				},
			},
		},
		{
			Name:             BundleLLaDAImageTurbo,
			Description:      "LLaDA-Image-Turbo — 4-step text-to-image and image editing with quantized diffusion and text-encoder models. Five files (~20.2 GB total).",
			License:          "Apache-2.0",
			BasicTextToImage: true,
			Files: []BundleFile{
				{
					Role:     RoleDiffusion,
					Filename: "llada-image-turbo-q8_0.gguf",
					URL:      "https://huggingface.co/fszontagh/LLaDA-Image-Turbo-GGUF/resolve/73e2e2adecb76bcf1f89fc37a636912c551349a9/llada-image-turbo-q8_0.gguf",
					Size:     "7.0 GB",
				},
				{
					Role:     RoleLLM,
					Filename: "llada-image-turbo-text_encoder-q4_K.gguf",
					URL:      "https://huggingface.co/fszontagh/LLaDA-Image-Turbo-GGUF/resolve/73e2e2adecb76bcf1f89fc37a636912c551349a9/llada-image-turbo-text_encoder-q4_K.gguf",
					Size:     "9.7 GB",
				},
				{
					Role:     RoleEmbeddingsConn,
					Filename: "llada-image-turbo-connectors-edit.safetensors",
					URL:      "https://huggingface.co/fszontagh/LLaDA-Image-Turbo-GGUF/resolve/73e2e2adecb76bcf1f89fc37a636912c551349a9/llada-image-turbo-connectors-edit.safetensors",
					Size:     "3.3 GB",
				},
				{
					Role:     RoleVAE,
					Filename: "llada-image-vae.safetensors",
					URL:      "https://huggingface.co/inclusionAI/LLaDA-Image-Turbo/resolve/f4afc52d925bbac4e22a1c947111fc1f127e37e5/vae/diffusion_pytorch_model.safetensors",
					Size:     "168 MB",
				},
				{
					Role:     RoleTokenizer,
					Filename: "tokenizer.json",
					URL:      "https://huggingface.co/inclusionAI/LLaDA-Image-Turbo/resolve/f4afc52d925bbac4e22a1c947111fc1f127e37e5/tokenizer/tokenizer.json",
					Size:     "15 MB",
				},
			},
		},
		{
			Name:             BundleZImageTurbo,
			Description:      "Z-Image-Turbo — 8-step text-to-image at CFG 1 with Q4_K diffusion and Q4_K_M Qwen3-4B text encoder. Three files (~6.7 GB total).",
			License:          "Apache-2.0",
			BasicTextToImage: true,
			Files: []BundleFile{
				{
					Role:     RoleDiffusion,
					Filename: "z_image_turbo-Q4_K.gguf",
					URL:      "https://huggingface.co/leejet/Z-Image-Turbo-GGUF/resolve/c61c0e422dc8b541b7548cf33a4ef8302b0f8085/z_image_turbo-Q4_K.gguf",
					Size:     "3.9 GB",
				},
				{
					Role:     RoleLLM,
					Filename: "Qwen3-4B-Instruct-2507-Q4_K_M.gguf",
					URL:      "https://huggingface.co/unsloth/Qwen3-4B-Instruct-2507-GGUF/resolve/a06e946bb6b655725eafa393f4a9745d460374c9/Qwen3-4B-Instruct-2507-Q4_K_M.gguf",
					Size:     "2.5 GB",
				},
				{
					Role:     RoleVAE,
					Filename: "ae.safetensors",
					URL:      "https://huggingface.co/Comfy-Org/z_image_turbo/resolve/6fc90a3b1b653e935a0d175e260736de25b84df5/split_files/vae/ae.safetensors",
					Size:     "335 MB",
				},
			},
		},
		{
			Name:             BundleMOSSImageSFT,
			Description:      "MOSS-Image SFT — text-to-image with Q4_0 diffusion, Q4_K_M Qwen3.5-9B text encoder, FLUX.2 VAE, and tokenizer. Four files (~9.4 GB total).",
			License:          "Apache-2.0",
			BasicTextToImage: true,
			Files: []BundleFile{
				{
					Role:     RoleDiffusion,
					Filename: "MOSS-Image-SFT-Q4_0.gguf",
					URL:      "https://huggingface.co/leejet/MOSS-Image-SFT-GGUF/resolve/238daf423f0de65316207453591f275407aac9a7/MOSS-Image-SFT-Q4_0.gguf",
					Size:     "3.3 GB",
				},
				{
					Role:     RoleLLM,
					Filename: "Qwen3.5-9B-Q4_K_M.gguf",
					URL:      "https://huggingface.co/unsloth/Qwen3.5-9B-GGUF/resolve/3885219b6810b007914f3a7950a8d1b469d598a5/Qwen3.5-9B-Q4_K_M.gguf",
					Size:     "5.7 GB",
				},
				{
					Role:     RoleVAE,
					Filename: "flux2-vae.safetensors",
					URL:      "https://huggingface.co/Comfy-Org/MOSS-Image/resolve/530a4c94f92c35ef6818b1b035a983fe9dcf5f54/vae/flux2-vae.safetensors",
					Size:     "336 MB",
				},
				{
					Role:     RoleTokenizer,
					Filename: "tokenizer.json",
					URL:      "https://huggingface.co/OpenMOSS-Team/MOSS-Image-Base/resolve/85975793d8b3d432f1b6e27f352abaa4c2a4c0d3/tokenizer/tokenizer.json",
					Size:     "20 MB",
				},
			},
		},
		{
			Name:        BundleMOSSImageEditHQ,
			Description: "MOSS-Image Edit HQ — SFT image editing with the armV5 LoRA and Qwen3.5 vision projector. Six files (~10.8 GB total).",
			License:     "Apache-2.0",
			Files: []BundleFile{
				{
					Role:     RoleDiffusion,
					Filename: "MOSS-Image-SFT-Q4_0.gguf",
					URL:      "https://huggingface.co/leejet/MOSS-Image-SFT-GGUF/resolve/238daf423f0de65316207453591f275407aac9a7/MOSS-Image-SFT-Q4_0.gguf",
					Size:     "3.3 GB",
				},
				{
					Role:     RoleLLM,
					Filename: "Qwen3.5-9B-Q4_K_M.gguf",
					URL:      "https://huggingface.co/unsloth/Qwen3.5-9B-GGUF/resolve/3885219b6810b007914f3a7950a8d1b469d598a5/Qwen3.5-9B-Q4_K_M.gguf",
					Size:     "5.7 GB",
				},
				{
					Role:     RoleVAE,
					Filename: "flux2-vae.safetensors",
					URL:      "https://huggingface.co/Comfy-Org/MOSS-Image/resolve/530a4c94f92c35ef6818b1b035a983fe9dcf5f54/vae/flux2-vae.safetensors",
					Size:     "336 MB",
				},
				{
					Role:     RoleTokenizer,
					Filename: "tokenizer.json",
					URL:      "https://huggingface.co/OpenMOSS-Team/MOSS-Image-Base/resolve/85975793d8b3d432f1b6e27f352abaa4c2a4c0d3/tokenizer/tokenizer.json",
					Size:     "20 MB",
				},
				{
					Role:     RoleLLMVision,
					Filename: "mmproj-BF16.gguf",
					URL:      "https://huggingface.co/unsloth/Qwen3.5-9B-GGUF/resolve/3885219b6810b007914f3a7950a8d1b469d598a5/mmproj-BF16.gguf",
					Size:     "922 MB",
				},
				{
					Role:     RoleLora,
					Filename: "armV5-moss-edit-lora.safetensors",
					URL:      "https://huggingface.co/akhaliq/MOSS-Image-Edit-HQ/resolve/ee1493ba577437e70b88bc4499b85cc7aa4594ca/armV5-moss-edit-lora.safetensors",
					Size:     "496 MB",
				},
			},
		},
		{
			Name:        BundleZImageTurboControlNetUnion,
			Description: "Z-Image-Turbo with Union 2.1 ControlNet (2601) for supplied control maps. Four files (~13.4 GB total); disable VAE encode tiling.",
			License:     "Apache-2.0",
			Files: []BundleFile{
				{
					Role:     RoleDiffusion,
					Filename: "z_image_turbo-Q4_K.gguf",
					URL:      "https://huggingface.co/leejet/Z-Image-Turbo-GGUF/resolve/c61c0e422dc8b541b7548cf33a4ef8302b0f8085/z_image_turbo-Q4_K.gguf",
					Size:     "3.9 GB",
				},
				{
					Role:     RoleLLM,
					Filename: "Qwen3-4B-Instruct-2507-Q4_K_M.gguf",
					URL:      "https://huggingface.co/unsloth/Qwen3-4B-Instruct-2507-GGUF/resolve/a06e946bb6b655725eafa393f4a9745d460374c9/Qwen3-4B-Instruct-2507-Q4_K_M.gguf",
					Size:     "2.5 GB",
				},
				{
					Role:     RoleVAE,
					Filename: "ae.safetensors",
					URL:      "https://huggingface.co/Comfy-Org/z_image_turbo/resolve/6fc90a3b1b653e935a0d175e260736de25b84df5/split_files/vae/ae.safetensors",
					Size:     "335 MB",
				},
				{
					Role:     RoleControlNet,
					Filename: "Z-Image-Turbo-Fun-Controlnet-Union-2.1-2601-8steps.safetensors",
					URL:      "https://huggingface.co/alibaba-pai/Z-Image-Turbo-Fun-Controlnet-Union-2.1/resolve/5155fc56d17821007d6f62ac192c09e0f0e72016/Z-Image-Turbo-Fun-Controlnet-Union-2.1-2601-8steps.safetensors",
					Size:     "6.7 GB",
				},
			},
		},
		{
			Name:             BundleMageFlowTurbo,
			BasicTextToImage: true,
			Description:      "Mage-Flow Turbo with INT8 diffusion, Qwen3-VL 4B and Mage VAE. Four-step text-to-image (~7.0 GB total).",
			License:          "MIT / Apache-2.0",
			Files: []BundleFile{
				{Role: RoleDiffusion, Filename: "mage_flow_turbo_int8_convrot.safetensors", URL: "https://huggingface.co/Comfy-Org/Mage-Flow/resolve/6ff68fbf3c667325e961d551691b246791d5eec0/diffusion_models/mage_flow_turbo_int8_convrot.safetensors", Size: "4.2 GB"},
				mageLLM,
				mageVAE,
			},
		},
		{
			Name:        BundleMageFlowEditTurbo,
			Description: "Mage-Flow Edit Turbo with INT8 diffusion, Qwen3-VL 4B, vision projector and Mage VAE. Four-step reference-image editing (~7.8 GB total).",
			License:     "MIT / Apache-2.0",
			Files: []BundleFile{
				{Role: RoleDiffusion, Filename: "mage_flow_edit_turbo_int8_convrot.safetensors", URL: "https://huggingface.co/Comfy-Org/Mage-Flow/resolve/6ff68fbf3c667325e961d551691b246791d5eec0/diffusion_models/mage_flow_edit_turbo_int8_convrot.safetensors", Size: "4.2 GB"},
				mageLLM,
				{Role: RoleLLMVision, Filename: "mmproj-BF16.gguf", URL: "https://huggingface.co/unsloth/Qwen3-VL-4B-Instruct-GGUF/resolve/00c00da0690c4b14b5539b02c4ea5d7c9102b35e/mmproj-BF16.gguf", Size: "839 MB"},
				mageVAE,
			},
		},
		{
			Name:             BundleMiniT2IB16,
			BasicTextToImage: true,
			Description:      "MiniT2I B/16 text-to-image with FLAN-T5 Large. Two files (~4.2 GB total); no separate VAE.",
			License:          "MIT / Apache-2.0",
			Files: []BundleFile{
				{Role: RoleDiffusion, Filename: "minit2i-b-16.safetensors", URL: "https://huggingface.co/MiniT2I/MiniT2I/resolve/5b4da2870d1554992670d1005567e9d55b1b37bb/minit2i-b-16/transformer/diffusion_pytorch_model.safetensors", Size: "1.0 GB"},
				{Role: RoleT5XXL, Filename: "flan-t5-large.safetensors", URL: "https://huggingface.co/google/flan-t5-large/resolve/0613663d0d48ea86ba8cb3d7a44f0f65dc596a2a/model.safetensors", Size: "3.1 GB"},
			},
		},
		{
			Name:             BundleFlux2Klein4B,
			Description:      "FLUX.2 [klein] 4B — distilled generation and reference-image editing with Qwen3-4B and FLUX.2 VAE. Three files (~5.3 GB total); use 4 steps and CFG 1.",
			License:          "Apache-2.0",
			BasicTextToImage: true,
			Files: []BundleFile{
				{Role: RoleDiffusion, Filename: "flux-2-klein-4b-Q4_0.gguf", URL: "https://huggingface.co/leejet/FLUX.2-klein-4B-GGUF/resolve/3b1f5a9dc3abb32238b053aeb3d823c30afdacbd/flux-2-klein-4b-Q4_0.gguf", Size: "2.5 GB"},
				kleinVAE,
				kleinLLM,
			},
		},
		{
			Name:             BundleFlux2KleinBase4B,
			Description:      "FLUX.2 [klein] Base 4B — undistilled generation and reference-image editing with Qwen3-4B text encoder and FLUX.2 VAE. Three files (~5.3 GB total); start with 20 steps and CFG 4.",
			License:          "Apache-2.0",
			BasicTextToImage: true,
			Files: []BundleFile{
				{
					Role:     RoleDiffusion,
					Filename: "flux-2-klein-base-4b-Q4_0.gguf",
					URL:      "https://huggingface.co/leejet/FLUX.2-klein-base-4B-GGUF/resolve/d12671125306ca6b5f6db1b33ed4c80c8511a53f/flux-2-klein-base-4b-Q4_0.gguf",
					Size:     "2.5 GB",
				},
				kleinVAE,
				kleinLLM,
			},
		},
	}
}

// BundleByName finds a curated bundle.
func BundleByName(name BundleName) (Bundle, bool) {
	for _, bundle := range Catalog() {
		if bundle.Name.Equal(name) {
			return bundle, true
		}
	}
	return Bundle{}, false
}
