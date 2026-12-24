package imageapp

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
)

func TestEditResizeBudget(t *testing.T) {
	// Check the proposed sizes without allocating source or scratch buffers.
	for _, bounds := range []image.Rectangle{image.Rect(0, 0, 64, 131072), image.Rect(0, 0, 32<<20, 1)} {
		if got := resizeScratchBytes(bounds, 1024, 512); got <= maxResizeScratchBytes {
			t.Errorf("%v: got %d scratch bytes, want over limit", bounds, got)
		}
	}
	source := image.NewRGBA(image.Rect(0, 0, 64, 128))
	req := generationRequest{Model: "sd-1.5", Prompt: "image", Size: "1024x512"}
	p, err := editParams(req, source, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.InitImage.Bounds(); got != image.Rect(0, 0, 1024, 512) {
		t.Errorf("stretched bounds: got %v, want 1024x512", got)
	}
}

func TestEditStrength(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for _, value := range []string{"", "0.5", "NaN", "+Inf", "-Inf", "1.1", "0"} {
		form := multipart.Form{Value: map[string][]string{"prompt": {"image"}, "model": {"flux2-klein-4b"}}}
		if value != "" {
			form.Value["strength"] = []string{value}
		}
		req, strength, err := parseEditRequest(&http.Request{MultipartForm: &form})
		if err != nil {
			t.Fatal(err)
		}
		p, err := editParams(req, source, strength)
		if err != nil || p.Strength != 0.75 {
			t.Errorf("reference strength %q: got %v, %v; want 0.75, nil", value, p.Strength, err)
		}
		req.Model = "sd-1.5"
		p, err = editParams(req, source, strength)
		if value == "" || value == "0.5" {
			if err != nil || p.Strength != strength {
				t.Errorf("standard strength %q: got %v, %v; want %v, nil", value, p.Strength, err, strength)
			}
		} else if err == nil {
			t.Errorf("standard strength %q: got nil, want validation error", value)
		}
	}
}

func TestEditMultipartQueryErrorCleanup(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)

	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	file, err := w.CreateFormFile("image", "edit.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(make([]byte, maxImageUploadBytes+1)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	// Timeout passes a copy whose form net/http cannot clean up.
	original := httptest.NewRequest(http.MethodPost, "/v1/images/edits?x=a;b", &body)
	original.Header.Set("Content-Type", w.FormDataContentType())
	r := original.WithContext(t.Context())
	resp := new(app).edits(t.Context(), r)
	if e, ok := resp.(*errs.Error); !ok || e.HTTPStatus() != http.StatusBadRequest || !strings.Contains(e.Message, "invalid semicolon") {
		t.Errorf("got %v, want 400 for invalid query", resp)
	}
	if r.MultipartForm == nil || len(r.MultipartForm.File["image"]) != 1 || r.MultipartForm.File["image"][0].Size <= maxImageUploadBytes {
		t.Fatal("expected a file larger than the in-memory limit on the request copy")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Errorf("temporary files: got %v, want none", files)
	}
}

func TestEditMultipartLimit(t *testing.T) {
	// A valid image with no model stops at parameter validation, before lookup.
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	file, err := mw.CreateFormFile("image", "edit.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, image.NewRGBA(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	const limit = 26 << 20
	epilogue := make([]byte, limit+1-form.Len())
	for _, tt := range []struct {
		name    string
		size    int
		chunked bool
		want    string
	}{
		{"fixed exact", limit, false, "model is required"},
		{"fixed over", limit + 1, false, "exceeds 26 MiB"},
		{"chunked exact", limit, true, "model is required"},
		{"chunked over", limit + 1, true, "request body too large"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := io.MultiReader(bytes.NewReader(form.Bytes()), bytes.NewReader(epilogue[:tt.size-form.Len()]))
			r := httptest.NewRequest(http.MethodPost, "/v1/images/edits", body)
			r.Header.Set("Content-Type", mw.FormDataContentType())
			r.ContentLength = int64(tt.size)
			if tt.chunked {
				r.ContentLength = -1
				r.TransferEncoding = []string{"chunked"}
			}
			resp := new(app).edits(t.Context(), r)
			if got, ok := resp.(*errs.Error); !ok || got.Code != errs.InvalidArgument || !strings.Contains(got.Message, tt.want) {
				t.Errorf("got %v, want invalid argument containing %q", resp, tt.want)
			}
		})
	}
}
