package kronk

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/backend"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"github.com/ardanlabs/kronk/sdk/tools/libs"
	"github.com/ardanlabs/kronk/sdk/tools/models"
	yzmaspec "github.com/hybridgroup/yzma/exp/speculative"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
)

var (
	initMu   sync.Mutex
	initDone bool
)

type initOptions struct {
	libPath  string
	logLevel LogLevel
}

// InitOption represents options for configuring Init.
type InitOption func(*initOptions)

// WithLibPath sets a custom library path.
func WithLibPath(libPath string) InitOption {
	return func(o *initOptions) {
		o.libPath = libPath
	}
}

// WithLogLevel sets the log level for the backend.
func WithLogLevel(logLevel LogLevel) InitOption {
	return func(o *initOptions) {
		o.logLevel = logLevel
	}
}

// Initialized reports whether the Kronk backend has been successfully
// initialized. This can be used to determine if the server is running
// in a degraded state due to missing libraries.
func Initialized() bool {
	initMu.Lock()
	defer initMu.Unlock()

	return initDone
}

// Init initializes the Kronk backend support. If initialization fails,
// subsequent calls will retry, allowing libraries to be downloaded and
// loaded without restarting the server. When also using Bucky or Malina,
// call Kronk's Init first. If either has already loaded its native library
// before llama.cpp, Init returns an error and the process must be restarted.
func Init(opts ...InitOption) error {
	initMu.Lock()
	defer initMu.Unlock()

	if initDone {
		return nil
	}

	backend.NativeInit.Lock()
	defer backend.NativeInit.Unlock()

	if backend.NativeInit.WhisperLoaded && !backend.NativeInit.LlamaLoaded {
		return errors.New("init: cannot load llama.cpp after Bucky has loaded whisper.cpp: restart the process and call kronk.Init() before bucky.Init() to avoid incompatible GGML libraries")
	}

	if backend.NativeInit.SDLoaded && !backend.NativeInit.LlamaLoaded {
		return errors.New("init: cannot load llama.cpp after Malina has loaded stable-diffusion.cpp: restart the process and call kronk.Init() before malina.Init() to avoid incompatible GGML libraries")
	}

	var o initOptions
	for _, opt := range opts {
		opt(&o)
	}

	// Register the llama backend with the cross-backend registry so
	// CLI / server code that dispatches by kind can construct llama
	// libs and catalogs without importing the concrete packages
	// directly. Registration is idempotent; subsequent Init calls (or
	// other backends registering themselves) compose cleanly.
	if err := backend.Register(backend.Backend{
		Kind: backend.KindLlama,
		NewLibs: func() (backend.LibsManager, error) {
			return libs.New()
		},
		NewCatalog: func(basePath string) (backend.Catalog, error) {
			return models.NewWithPaths(basePath)
		},
	}); err != nil {
		return fmt.Errorf("init: register llama backend: %w", err)
	}

	// NOTE: This is the only place where the sdk/kronk is reaching for a
	// tools package for support. There is no way around this and I can't move
	// the libs package out of tools for backwards compatibility. This is a
	// function of wanting a separation between inference and supporting
	// inference. The libs package is still a support package, but sdk/kronk
	// needs the support in this case as well.
	libPath := libs.Path(o.libPath)

	// Yzma handles bundled DLL discovery on Windows without modifying PATH.
	// Preserve the existing library search path setup on other platforms.
	if runtime.GOOS != "windows" {
		if v := os.Getenv("LD_LIBRARY_PATH"); !strings.Contains(v, libPath) {
			os.Setenv("LD_LIBRARY_PATH", fmt.Sprintf("%s:%s", libPath, v))
		}
	}

	devices.SetReady(false)
	if err := llama.Load(libPath); err != nil {
		return fmt.Errorf("init: unable to load library: %w", err)
	}

	backend.NativeInit.LlamaLoaded = true

	if err := mtmd.Load(libPath); err != nil {
		return fmt.Errorf("init: unable to load mtmd library: %w", err)
	}

	// Install log callbacks BEFORE llama.Init(). Newer ggml/llama.cpp
	// builds eagerly initialize backend devices (e.g. Metal) inside
	// llama.Init(), and any log messages emitted during that init would
	// otherwise bypass the silencer and print to stderr.
	if o.logLevel != LogSilent && o.logLevel != LogNormal {
		o.logLevel = LogSilent
	}

	switch o.logLevel {
	case LogSilent:
		llama.LogSet(llama.LogSilent())
		mtmd.LogSet(llama.LogSilent())
	default:
		llama.LogSet(llama.LogNormal)
		mtmd.LogSet(llama.LogNormal)
	}

	// Inline of llama.Init so we can gate GGMLBackendLoadAllFromPath on
	// the registry being empty. If bucky/whisper was initialized first
	// from a sibling lib directory, its libggml-*.{so,dylib,dll} files
	// have already self-registered via different absolute paths; calling
	// load-all from the kronk lib dir here would dlopen a second copy of
	// each backend and publish duplicate Vulkan0 / Vulkan1 / CPU entries
	// that the resman snapshot rejects with "duplicate device name".
	llama.BackendInit()
	if llama.GGMLBackendDeviceCount() == 0 {
		if err := llama.GGMLBackendLoadAllFromPath(libPath); err != nil {
			return fmt.Errorf("init: unable to load ggml backends: %w", err)
		}
	}

	if err := yzmaspec.Load(libPath); err != nil {
		return fmt.Errorf("init: unable to load yzma speculative bindings: %w", err)
	}

	// We will always keep this function call even if there is nothing to init.
	if err := model.InitYzmaWorkarounds(libPath); err != nil {
		return fmt.Errorf("init: unable to initialize yzma workarounds: %w", err)
	}

	// A retry rewrites the FFI bindings. Device readers do not hold initMu,
	// so publish readiness only when no initialization step can still fail.
	initDone = true
	devices.SetReady(true)

	return nil
}
