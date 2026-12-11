package main

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"image"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/malina"
	malinamodel "github.com/ardanlabs/kronk/sdk/malina/model"
	malinalibs "github.com/ardanlabs/kronk/sdk/tools/malina/libs"
	malinamodels "github.com/ardanlabs/kronk/sdk/tools/malina/models"
)

//go:embed slide-demo/slide.html
var slideHTML string

// A fixed template, escaped text and embedded image bytes keep model-generated
// HTML, scripts, URLs and file paths out of the browser.
func renderResponse(ctx context.Context, root *os.Root, title, text, imagePath string) (result model.D, retErr error) {
	if strings.TrimSpace(title) == "" || strings.TrimSpace(text) == "" {
		return nil, errors.New("title and text are required")
	}
	if utf8.RuneCountInString(title) > 100 || utf8.RuneCountInString(text) > 3000 {
		return nil, errors.New("title must be at most 100 characters and text at most 3000; summarize the answer first")
	}
	var illustration template.URL
	if imagePath != "" {
		if !filepath.IsLocal(imagePath) {
			return nil, errors.New("image_path must be relative and inside the workspace")
		}
		info, err := root.Stat(imagePath)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("illustration must be a regular file")
		}
		f, err := root.Open(imagePath)
		if err != nil {
			return nil, err
		}
		data, readErr := io.ReadAll(io.LimitReader(f, (8<<20)+1))
		if err := errors.Join(readErr, f.Close()); err != nil {
			return nil, err
		}
		if len(data) > 8<<20 {
			return nil, errors.New("illustration exceeds 8 MiB")
		}
		cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || (kind != "png" && kind != "jpeg") {
			return nil, errors.New("illustration must be PNG or JPEG")
		}
		if cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 32_000_000 {
			return nil, errors.New("illustration exceeds 8192 pixels per side or 32 megapixels")
		}
		// Only this validated data URI bypasses template URL filtering.
		illustration = template.URL("data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(data))
	}

	browser, err := findBrowser()
	if err != nil {
		return nil, err
	}
	tmpl, err := template.New("slide").Parse(slideHTML)
	if err != nil {
		return nil, err
	}
	var page bytes.Buffer
	if err := tmpl.Execute(&page, struct {
		Title string
		Text  string
		Image template.URL
	}{title, text, illustration}); err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp("", "kronk-chat-render-")
	if err != nil {
		return nil, err
	}
	defer func() { retErr = errors.Join(retErr, os.RemoveAll(dir)) }()
	if err := os.WriteFile(filepath.Join(dir, "slide.html"), page.Bytes(), 0600); err != nil {
		return nil, err
	}
	pageURL := url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(dir, "slide.html"))}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	args := []string{"--headless", "--disable-background-networking", "--no-first-run", "--no-default-browser-check",
		"--user-data-dir=" + filepath.Join(dir, "profile"), "--hide-scrollbars", "--force-device-scale-factor=1",
		"--window-size=1280,720", "--timeout=20000", "--virtual-time-budget=1000"}
	screenshotArgs := append(append([]string{}, args...), "--dump-dom", "--screenshot="+filepath.Join(dir, "slide.png"), pageURL.String())
	dom, err := exec.CommandContext(ctx, browser, screenshotArgs...).Output()
	if err != nil {
		return nil, fmt.Errorf("render PNG with Chrome/Chromium: %w", err)
	}
	if !bytes.Contains(dom, []byte(`<html lang="en" data-fit="ok">`)) {
		return nil, errors.New("content does not fit one slide; shorten the text or remove the illustration")
	}
	pdfArgs := append(append([]string{}, args...), "--no-pdf-header-footer", "--print-to-pdf="+filepath.Join(dir, "slide.pdf"), pageURL.String())
	if err := exec.CommandContext(ctx, browser, pdfArgs...).Run(); err != nil {
		return nil, fmt.Errorf("render PDF with Chrome/Chromium: %w", err)
	}
	files := map[string][]byte{"slide.html": page.Bytes()}
	for _, name := range []string{"slide.png", "slide.pdf"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		files[name] = data
	}
	return saveVisual(ctx, root, files)
}

func findBrowser() (string, error) {
	if path := os.Getenv("KRONK_CHAT_BROWSER"); path != "" {
		return exec.LookPath(path)
	}
	for _, path := range []string{"chromium", "chromium-browser", "google-chrome", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", `C:\Program Files\Google\Chrome\Application\chrome.exe`} {
		if executable, err := exec.LookPath(path); err == nil {
			return executable, nil
		}
	}
	return "", errors.New("install Chrome/Chromium or set KRONK_CHAT_BROWSER to its executable path")
}

// Load only on demand and unload before the next language-model call. Both
// models still need to fit in memory while this SDK-only demo is running.
func generateImage(ctx context.Context, root *os.Root, prompt string) (result model.D, retErr error) {
	if strings.TrimSpace(prompt) == "" || utf8.RuneCountInString(prompt) > 3000 {
		return nil, errors.New("prompt is required and must be at most 3000 characters")
	}
	models, err := malinamodels.New()
	if err != nil {
		return nil, err
	}
	manifest, err := models.LoadManifest(malinamodels.BundleZImageTurbo)
	if err != nil {
		return nil, fmt.Errorf("install artwork bundle first with kronk malina model pull z-image-turbo --local: %w", err)
	}
	libs, err := malinalibs.New(malinalibs.WithValidation(true))
	if err != nil {
		return nil, err
	}
	if _, err := libs.Download(ctx, applog.DiscardLogger); err != nil {
		return nil, fmt.Errorf("install matching Malina libraries: %w", err)
	}
	if err := malina.Init(malina.WithLibPath(libs.LibsPath())); err != nil {
		return nil, err
	}
	files := manifest.Files
	mln, err := malina.NewWithContext(ctx,
		malinamodel.WithDiffusionModelPath(files[malinamodels.RoleDiffusion.String()]),
		malinamodel.WithLLMPath(files[malinamodels.RoleLLM.String()]),
		malinamodel.WithVAEPath(files[malinamodels.RoleVAE.String()]))
	if err != nil {
		return nil, err
	}
	defer func() { retErr = errors.Join(retErr, mln.Unload(context.Background())) }()
	params := malinamodel.NewGenerateParams()
	params.Prompt, params.Width, params.Height = prompt, 768, 768
	params.Steps, params.CFGScale = 8, 1
	generated, err := mln.Generate(ctx, params)
	if err != nil {
		return nil, err
	}
	return saveVisual(ctx, root, map[string][]byte{"artwork.png": generated.PNG})
}

// Each approved call gets a new directory. The model never selects an output
// destination, and all writes use os.Root rather than browser-controlled paths.
func saveVisual(ctx context.Context, root *os.Root, files map[string][]byte) (model.D, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	output := filepath.Join("chat", "slide-demo", "output")
	if err := root.MkdirAll(output, 0700); err != nil {
		return nil, err
	}
	dir := filepath.Join(output, rand.Text())
	if err := root.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	result := model.D{}
	for name, data := range files {
		path := filepath.Join(dir, name)
		f, err := root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, fmt.Errorf("save visual in %s: %w", dir, err)
		}
		_, writeErr := f.Write(data)
		if err := errors.Join(writeErr, f.Close()); err != nil {
			return nil, fmt.Errorf("save visual in %s: %w", dir, err)
		}
		key := strings.TrimPrefix(filepath.Ext(name), ".") + "_path"
		if name == "artwork.png" {
			key = "image_path"
		}
		result[key] = path
	}
	return result, nil
}
