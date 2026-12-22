//go:build malina_integration

package pool

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"testing"

	"github.com/ardanlabs/kronk/sdk/malina"
	"github.com/ardanlabs/kronk/sdk/malina/model"
	"github.com/ardanlabs/kronk/sdk/tools/malina/models"
)

// TestMalinaInstalledBundles uses the server's component mapping. Run serially
// so only one bundle's weights occupy device memory at a time. The SDK tests
// cover SD 1.5, ADetailer and Real-ESRGAN separately.
func TestMalinaInstalledBundles(t *testing.T) {
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := malina.Init(); err != nil {
		t.Fatal(err)
	}
	sd := StableDiffusion{models: mdls}
	for _, name := range models.SupportedBundles() {
		switch name {
		case models.BundleSD15, models.BundleADetailerFaceYOLOv8N, models.BundleRealESRGANX4Anime:
			continue
		case models.BundleNucleusImage, models.BundleFastWan22TI2V5B:
			continue // Download-only bundles.
		}

		t.Run(name.String(), func(t *testing.T) {
			switch name {
			case models.BundleKandinskyImageSR20, models.BundleKandinskyImageSR20INT8, models.BundleKandinskyImageSR20Flash:
				testImageSR(t, mdls, name)
				return
			}
			cfg, err := sd.resolveConfig(name.String())
			if errors.Is(err, os.ErrNotExist) {
				t.Skipf("not installed: kronk malina model pull --local %s", name)
			}
			if err != nil {
				t.Fatal(err)
			}
			if name == models.BundleFlux2Klein4B {
				cfg.AttentionType, cfg.PreloadModels = "auto", true
			}
			handle, err := malina.NewWithContext(t.Context(), model.WithConfig(cfg))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := handle.Unload(context.Background()); err != nil {
					t.Error(err)
				}
			})

			switch name {
			case models.BundleAnimateDiffSD15, models.BundleWan21T2V13B, models.BundleWan22S2V14B:
				testBundleVideo(t, handle, name)
			default:
				testBundleImage(t, handle, name)
			}
		})
	}
}

func testImageSR(t *testing.T, mdls *models.Models, name models.BundleName) {
	t.Helper()
	manifest, err := mdls.LoadManifest(name)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("not installed: kronk malina model pull --local %s", name)
	}
	if err != nil {
		t.Fatal(err)
	}
	p := model.KandinskyParams{
		DiffusionModelPath: manifest.Files[models.RoleDiffusion.String()],
		VAEPath:            manifest.Files[models.RoleVAE.String()],
		Flash:              name == models.BundleKandinskyImageSR20Flash,
		Scale:              2,
	}
	if p.Flash {
		p.Scale, p.Creativity = 1, new(0)
	}
	result, err := malina.UpscaleKandinsky(t.Context(), conditioningImage(137, 93), p)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := result.Image.Bounds().Size(), image.Pt(137, 93).Mul(int(p.Scale)); got != want || result.GenerationInfo == "" {
		t.Fatalf("ImageSR: got %v and %d metadata bytes, want %v with metadata", got, len(result.GenerationInfo), want)
	}
}

func testBundleImage(t *testing.T, handle *malina.Malina, name models.BundleName) {
	t.Helper()

	p := model.NewGenerateParams()
	p.Prompt = "a red sailboat on a blue lake"
	p.Width, p.Height = 128, 64
	p.Steps, p.Seed = 2, 73
	switch name {
	case models.BundleSDXLBase10:
	case models.BundleControlNetCannySD15:
		p.ControlImage = conditioningImage(p.Width, p.Height)
		p.Canny = model.NewCannyParams()
	case models.BundleControlNetUnionSDXL:
		p.ControlImage = conditioningImage(p.Width, p.Height)
		p.ControlType = model.ControlTypeDepth
	case models.BundleZImageTurbo, models.BundleZImageTurboControlNetUnion:
		p.CFGScale = 1
		if name == models.BundleZImageTurboControlNetUnion {
			p.ControlImage = conditioningImage(p.Width, p.Height)
		}
	case models.BundleLLaDAImageTurbo, models.BundleMageFlowTurbo:
		p.Steps, p.CFGScale = 4, 1
	case models.BundleMiniT2IB16:
		p.Width, p.Height, p.CFGScale = 512, 512, 6
	case models.BundleMOSSImageSFT:
		p.CFGScale = 3
	case models.BundleMOSSImageEditHQ:
		p.Prompt = "Make the image blue."
		p.InitImage = conditioningImage(p.Width, p.Height)
	case models.BundleMageFlowEditTurbo, models.BundleFlux2KleinBase4B, models.BundleFlux2Klein4B:
		p.Prompt = "Add a sailboat to the scene."
		p.RefImages = []image.Image{conditioningImage(384, 256)}
		p.CFGScale = 4
		if name != models.BundleFlux2KleinBase4B {
			p.Steps, p.CFGScale = 4, 1
		}
	default:
		t.Fatalf("missing generation recipe for %s", name)
	}

	result, err := handle.Generate(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(result.PNG))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := img.Bounds().Size(), image.Pt(p.Width, p.Height); got != want {
		t.Errorf("PNG dimensions: got %v, want %v", got, want)
	}
}

func testBundleVideo(t *testing.T, handle *malina.Malina, name models.BundleName) {
	t.Helper()

	p := model.NewVideoParams()
	p.Prompt = "a cat walking"
	p.Width, p.Height = 128, 64
	p.Steps, p.Seed = 2, 73
	p.Frames, p.FPS = 3, 11
	wantFPS := p.FPS
	if name == models.BundleWan21T2V13B {
		p.Width, p.Height, p.Frames = 192, 128, 9
	}
	if name == models.BundleWan22S2V14B {
		p.Prompt = "a person talking"
		p.Width, p.Height = 192, 128
		p.Frames, p.FPS = 9, 24
		wantFPS = 16 // Only S2V overrides the requested frame rate.
		p.InitImage = conditioningImage(p.Width, p.Height)
		audio := model.Audio{SampleRate: 16000, Channels: 1, Data: make([]float32, 16000)}
		for i := range audio.Data {
			audio.Data[i] = float32(0.25 * math.Sin(2*math.Pi*440*float64(i)/16000))
		}
		p.RefAudios = []model.Audio{audio}
	}

	result, err := handle.GenerateVideo(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Frames) != p.Frames || result.FPS != wantFPS {
		t.Fatalf("video: got %d frames at %d fps, want %d at %d fps", len(result.Frames), result.FPS, p.Frames, wantFPS)
	}
	for i, frame := range result.Frames {
		if got, want := frame.Bounds().Size(), image.Pt(p.Width, p.Height); got != want {
			t.Errorf("frame %d dimensions: got %v, want %v", i, got, want)
		}
	}
}

func conditioningImage(width, height int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 255 / width), G: uint8(y * 255 / height), B: 90, A: 255})
		}
	}
	return img
}
