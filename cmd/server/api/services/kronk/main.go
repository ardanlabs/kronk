// Package kronk is the model server.
package kronk

import (
	"context"
	"embed"
	"errors"
	"expvar"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"time"

	"github.com/ardanlabs/conf/v3"
	"github.com/ardanlabs/kronk/cmd/server/api/services/kronk/build"
	"github.com/ardanlabs/kronk/cmd/server/app/domain/authapp"
	"github.com/ardanlabs/kronk/cmd/server/app/domain/mcpapp"
	"github.com/ardanlabs/kronk/cmd/server/app/domain/trainapp"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/authclient"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/debug"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/malinaprogress"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/mux"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/security"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/datasets"
	datasetstore "github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/datasets/store"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/moxiedb"
	"github.com/ardanlabs/kronk/cmd/server/foundation/logger"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/providers"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/uploads"
	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
	"github.com/ardanlabs/kronk/sdk/bucky"
	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/otel"
	"github.com/ardanlabs/kronk/sdk/malina"
	"github.com/ardanlabs/kronk/sdk/pool"
	buckylibs "github.com/ardanlabs/kronk/sdk/tools/bucky/libs"
	buckymodels "github.com/ardanlabs/kronk/sdk/tools/bucky/models"
	"github.com/ardanlabs/kronk/sdk/tools/defaults"
	"github.com/ardanlabs/kronk/sdk/tools/libs"
	malinalibs "github.com/ardanlabs/kronk/sdk/tools/malina/libs"
	malinamodels "github.com/ardanlabs/kronk/sdk/tools/malina/models"
	"github.com/ardanlabs/kronk/sdk/tools/models"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"google.golang.org/grpc/test/bufconn"
)

//go:embed static
var static embed.FS

// Run starts the service until ctx is canceled or an interrupt/termination signal
// arrives, then shuts down HTTP and the model pool. If ready is non-nil, it is
// called after the API listener binds successfully and before requests are served.
func Run(ctx context.Context, showHelp bool, ready func()) error {
	log := logger.New(os.Stdout, logger.LevelInfo, "KRONK", web.GetTraceID)

	// -------------------------------------------------------------------------

	if err := run(ctx, log, showHelp, ready); err != nil {
		return err
	}

	return nil
}

func run(ctx context.Context, log *logger.Logger, showHelp bool, ready func()) error {

	// -------------------------------------------------------------------------
	// GOMAXPROCS

	if !showHelp {
		log.Info(ctx, "startup", "GOMAXPROCS", runtime.GOMAXPROCS(0), "VERSION", kronk.Version)
	}

	// -------------------------------------------------------------------------
	// Configuration

	// AUTHORIZATION_MODE provides the explicit API access policy:
	// - open: discovery, inference, and management are open.
	// - management: management requires an administrator; discovery and inference are open.
	// - authenticated: discovery and inference require a valid JWT; management requires an administrator.
	// - full-protected: inference requires endpoint grants, discovery requires a valid JWT, and management requires an administrator.
	//
	// The default mode is open. WEB_ADMIN_ENABLED independently controls whether
	// the BUI is served under /admin/.

	cfg, err := loadConfig(showHelp)
	if err != nil {
		return err
	}
	mcpAuthEnabled := cfg.MCP.Enabled && cfg.MCP.Host == "" && cfg.MCP.AuthEnabled
	inferenceAuthEnabled, managementAuthEnabled, authServiceAdminEnabled := resolveAuthorizationSettings(
		cfg.Authorization.Mode,
		mcpAuthEnabled,
	)
	if err := validateAdminConfig(managementAuthEnabled, cfg.Web.Admin.Enabled, cfg.Web.Admin.PasswordSHA256, cfg.Auth.Host); err != nil {
		return err
	}
	if err := validateTimeoutConfig(cfg.Web.InferenceTimeout, cfg.Web.WriteTimeout); err != nil {
		return err
	}
	if err := validateTrainingConfig(cfg.Training); err != nil {
		log.Error(ctx, "startup", "status", "fine-tuning disabled", "ERROR", err)
		cfg.Training.Enabled = false
	}

	// -------------------------------------------------------------------------
	// App Starting

	log.Info(ctx, "starting service", "version", cfg.Build)
	defer log.Info(ctx, "shutdown complete")

	out, err := conf.String(&cfg)
	if err != nil {
		return fmt.Errorf("generating config for output: %w", err)
	}
	log.Info(ctx, "startup", "config", out)

	log.BuildInfo(ctx)

	expvar.NewString("build").Set(cfg.Build)

	fmt.Println(logo)

	// -------------------------------------------------------------------------
	// Start Tracing Support

	log.Info(ctx, "startup", "status", "initializing tracing support")

	traceProvider, teardown, err := otel.InitTracing(log.Info, otel.Config{
		ServiceName: cfg.Tempo.ServiceName,
		Host:        cfg.Tempo.Host,
		ExcludedRoutes: map[string]struct{}{
			"/v1/liveness":  {},
			"/v1/readiness": {},
		},
		Probability: cfg.Tempo.Probability,
	})

	if err != nil {
		return fmt.Errorf("starting tracing: %w", err)
	}

	defer func() {
		log.Info(ctx, "shutdown", "status", "teardown otel")
		teardown(context.Background())
	}()

	tracer := traceProvider.Tracer(cfg.Tempo.ServiceName)

	// -------------------------------------------------------------------------
	// Start the auth server

	var authClientOpts []func(*authclient.Client)
	var sec *security.Security

	// If no host is provided for the auth service, we will start it ourselves
	// with a bufconn listener.
	if cfg.Auth.Host == "" {
		sec, err = security.New(security.Config{
			BasePath: cfg.BasePath,
			Issuer:   cfg.Auth.Local.Issuer,
		})

		if err != nil {
			return fmt.Errorf("unable to initialize security system: %w", err)
		}

		defer sec.Close()

		log.Info(ctx, "startup", "status", "starting auth server")

		lis := bufconn.Listen(1024 * 1024)

		authApp := authapp.Start(ctx, authapp.Config{
			Log:              log,
			Security:         sec,
			Listener:         lis,
			Tracer:           tracer,
			Enabled:          inferenceAuthEnabled,
			AdminAuthEnabled: authServiceAdminEnabled,
		})

		defer authApp.Shutdown(ctx)

		authClientOpts = append(authClientOpts,
			authclient.WithLocalAuth(inferenceAuthEnabled, authServiceAdminEnabled),
			authclient.WithDialer(func(ctx context.Context, _ string) (net.Conn, error) {
				return lis.Dial()
			}),
		)
	}

	// -------------------------------------------------------------------------
	// Initialize Auth Client

	log.Info(ctx, "startup", "status", "initializing authentication client")

	authHost := cfg.Auth.Host
	if len(authClientOpts) > 0 {
		authHost = "passthrough:///bufnet"
	}
	if cfg.Auth.Host != "" {
		if cfg.Auth.TLS.Enabled {
			creds, err := authclient.TLSCredentials(cfg.Auth.TLS.CAFile, cfg.Auth.TLS.ServerName)
			if err != nil {
				return fmt.Errorf("failed to initialize authentication TLS: %w", err)
			}
			authClientOpts = append(authClientOpts, authclient.WithTransportCredentials(creds))
		} else {
			log.Warn(ctx, "startup", "status", "external authentication uses plaintext transport", "host", cfg.Auth.Host)
		}
	} else if cfg.Auth.TLS.Enabled {
		return errors.New("configuration: auth TLS requires an external auth host")
	}

	authClient, err := authclient.New(log, authHost, authClientOpts...)
	if err != nil {
		return fmt.Errorf("failed to initialize authentication client: %w", err)
	}

	defer authClient.Close()

	// -------------------------------------------------------------------------
	// yzma (LLama.cpp) Library System

	libVersion := defaults.LibVersion(cfg.LibVersion)
	llamaLibs, err := libs.New(
		libs.WithDetectOverrides(ctx, log.Info, cfg.LibPath, cfg.Arch, cfg.OS, cfg.Processor),
		libs.WithBasePath(cfg.BasePath),
		libs.WithAllowUpgrade(cfg.AllowUpgrade),
		libs.WithValidation(cfg.LibVerifyEnabled),
		libs.WithVersion(libVersion),
	)
	if err != nil {
		return fmt.Errorf("unable to create libs api: %w", err)
	}

	libVerified := !cfg.LibVerifyEnabled
	if cfg.LibDownloadEnabled {
		log.Info(ctx, "startup", "status", "installing/updating libraries", "libPath", llamaLibs.LibsPath(), "arch", llamaLibs.Arch(), "os", llamaLibs.OS(), "processor", llamaLibs.Processor(), "update", true)

		downloadCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		_, err := llamaLibs.Download(downloadCtx, log.Info)
		cancel()
		if err != nil {
			if cfg.LibVerifyEnabled {
				return fmt.Errorf("unable to install and verify llama.cpp: %w", err)
			}
			log.Info(ctx, "startup", "WARNING", "unable to install llama.cpp, running in degraded mode", "ERROR", err)
		} else {
			libVerified = true
		}
	} else {
		log.Info(ctx, "startup", "status", "automatic llama.cpp library download disabled", "libPath", llamaLibs.LibsPath())
	}

	// Capability fallback applies only to automatic processor selection. An
	// explicit processor or library path remains a strict user choice. When
	// verification is enabled, every bundle is checked before its executable
	// device probe runs.
	if cfg.Processor == "" && cfg.LibPath == "" {
		var selected *libs.Libs
		var decision libs.RuntimeSelection
		var err error
		if cfg.LibVerifyEnabled {
			verifyCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
			selected, decision, err = llamaLibs.SelectInstalledRuntime(verifyCtx, log.Info)
			cancel()
		} else {
			selected, decision, err = llamaLibs.SelectInstalledRuntime(ctx, log.Info)
		}
		if err != nil {
			status := "unable to select installed llama.cpp runtime"
			if cfg.LibVerifyEnabled {
				return fmt.Errorf("unable to select and verify installed llama.cpp runtime: %w", err)
			}
			log.Info(ctx, "startup", "WARNING", status, "ERROR", err)
		} else {
			llamaLibs = selected
			libVerified = true
			log.Info(ctx, "startup", "status", "selected llama.cpp runtime", "preferred", decision.PreferredProcessor, "selected", decision.SelectedProcessor, "reason", decision.Reason)
		}
	} else if cfg.LibVerifyEnabled && !libVerified {
		// Download normally validates the selected bundle through
		// WithValidation. Verify directly only when Download was disabled or
		// failed and the explicit runtime bypassed selection-time validation.
		verifyCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		report, err := llamaLibs.Verify(verifyCtx, libVersion)
		cancel()
		if errors.Is(err, libs.ErrNoFileDigests) {
			libVerified = true
			log.Info(ctx, "startup", "WARNING", "llama.cpp post-install validation unavailable", "version", libVersion, "ERROR", err)
		} else if err != nil {
			return fmt.Errorf("unable to verify selected llama.cpp runtime: %w", err)
		} else if !report.OK() {
			return fmt.Errorf("selected llama.cpp runtime failed verification: %d changed and %d missing files", report.Changed, report.Missing)
		} else {
			libVerified = true
			log.Info(ctx, "startup", "status", "verified llama.cpp runtime", "version", report.Tag, "files", report.Verified, "unexpected", report.Unexpected)
		}
	}

	// -------------------------------------------------------------------------
	// Model System

	models, err := models.NewWithPaths(cfg.BasePath)
	if err != nil {
		return fmt.Errorf("unable to create catalog system: %w", err)
	}

	log.Info(ctx, "startup", "status", "model integrity checks, may take a few seconds")

	if err := models.BuildIndex(log.Info, false); err != nil {
		return fmt.Errorf("unable to build model index: %w", err)
	}

	if err := models.ReconcileCatalog(ctx, log.Info); err != nil {
		log.Info(ctx, "startup", "WARNING", "reconcile catalog", "ERROR", err)
	}

	// -------------------------------------------------------------------------
	// Bucky (whisper) Libs + Models

	// The server exposes both the /v1/bucky/* admin endpoints (library
	// installs + downloaded whisper model management) and the
	// /v1/audio/transcriptions and /v1/audio/translations inference
	// endpoints. bucky.Init wires up the whisper.cpp shared library so
	// the bucky pool can load models on demand; failure is non-fatal so
	// the admin endpoints still work when the runtime library has not
	// been downloaded yet.

	buckyLibs, err := buckylibs.New(
		buckylibs.WithBasePath(cfg.BasePath),
		buckylibs.WithLibPath(cfg.BuckyLibPath),
		buckylibs.WithAllowUpgrade(cfg.AllowUpgrade),
		buckylibs.WithValidation(cfg.LibVerifyEnabled),
		buckylibs.WithDetect(ctx, log.Info),
	)
	if err != nil {
		return fmt.Errorf("unable to create bucky libs api: %w", err)
	}

	log.Info(ctx, "startup", "status", "bucky libs ready", "libPath", buckyLibs.LibsPath(), "arch", buckyLibs.Arch(), "os", buckyLibs.OS(), "processor", buckyLibs.Processor())

	buckyLibVerified := !cfg.LibVerifyEnabled
	if cfg.MediaBackendsEnabled {
		downloadCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		buckyVersion, err := buckyLibs.Download(downloadCtx, log.Info)
		cancel()
		if err != nil {
			if cfg.LibVerifyEnabled {
				return fmt.Errorf("unable to install and verify whisper.cpp: %w", err)
			}
			log.Info(ctx, "startup", "WARNING", "unable to install whisper.cpp, running in degraded mode", "ERROR", err)
		} else {
			buckyLibVerified = true
			if cfg.LibVerifyEnabled {
				log.Info(ctx, "startup", "status", "verified whisper.cpp runtime", "version", buckyVersion.Version)
			}
		}
	} else {
		log.Info(ctx, "startup", "status", "bucky backend download disabled", "libPath", buckyLibs.LibsPath())
	}

	buckyModels, err := buckymodels.NewWithPaths(cfg.BasePath)
	if err != nil {
		return fmt.Errorf("unable to create bucky models api: %w", err)
	}

	if err := buckyModels.BuildIndex(log.Info, false); err != nil {
		log.Info(ctx, "startup", "WARNING", "bucky build index", "ERROR", err)
	}

	// -------------------------------------------------------------------------
	// Malina (stable-diffusion.cpp) Library System

	malinaLibs, err := malinalibs.New(
		malinalibs.WithBasePath(cfg.BasePath),
		malinalibs.WithLibPath(cfg.MalinaLibPath),
		malinalibs.WithAllowUpgrade(cfg.AllowUpgrade),
		malinalibs.WithValidation(cfg.LibVerifyEnabled),
		malinalibs.WithDetect(ctx, log.Info),
	)
	if err != nil {
		if !errors.Is(err, malinalibs.ErrNoSupportedRuntime) {
			return fmt.Errorf("unable to create malina libs api: %w", err)
		}
		log.Info(ctx, "startup", "WARNING", "malina backend unavailable, continuing without image generation", "ERROR", err)
	} else {
		log.Info(ctx, "startup", "status", "malina libs ready", "libPath", malinaLibs.LibsPath(), "arch", malinaLibs.Arch(), "os", malinaLibs.OS(), "processor", malinaLibs.Processor())
	}

	malinaLibVerified := !cfg.LibVerifyEnabled
	if cfg.MediaBackendsEnabled && malinaLibs != nil {
		downloadCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		malinaVersion, err := malinaLibs.Download(downloadCtx, log.Info)
		cancel()
		if err != nil {
			if cfg.LibVerifyEnabled {
				return fmt.Errorf("unable to install and verify stable-diffusion.cpp: %w", err)
			}
			log.Info(ctx, "startup", "WARNING", "unable to install stable-diffusion.cpp, running in degraded mode", "ERROR", err)
		} else {
			malinaLibVerified = true
			if cfg.LibVerifyEnabled {
				log.Info(ctx, "startup", "status", "verified stable-diffusion.cpp runtime", "version", malinaVersion.Version)
			}
		}
	} else if malinaLibs != nil {
		log.Info(ctx, "startup", "status", "malina backend download disabled", "libPath", malinaLibs.LibsPath())
	}

	malinaModels, err := malinamodels.NewWithPaths(cfg.BasePath)
	if err != nil {
		return fmt.Errorf("unable to create malina models api: %w", err)
	}

	if err := malinaModels.BuildIndex(log.Info, false); err != nil {
		log.Info(ctx, "startup", "WARNING", "malina build index", "ERROR", err)
	}

	// -------------------------------------------------------------------------
	// Model Config

	modelConfigFile := cfg.Pool.ModelConfigFile

	log.Info(ctx, "startup", "status", "model config", "path", modelConfigFile)

	// -------------------------------------------------------------------------
	// Jinja Templates

	// Seed the embedded chat templates to disk on every start so fixes
	// shipped in the binary always replace older on-disk copies.

	if err := defaults.WriteJinjaFiles("", cfg.BasePath); err != nil {
		return fmt.Errorf("writing jinja files: %w", err)
	}

	log.Info(ctx, "startup", "status", "jinja templates", "path", filepath.Join(defaults.BaseDir(cfg.BasePath), "jinja"))

	// -------------------------------------------------------------------------
	// Init Kronk

	log.Info(ctx, "startup", "status", "initializing kronk")

	// The server may use a base path that differs from the process default.
	// Initialize from the manager's resolved path so that base-path and
	// library-path configuration remain authoritative.
	llamaLogLevel := kronk.LogSilent
	if cfg.LlamaLog == 1 {
		llamaLogLevel = kronk.LogNormal
	}

	if !libVerified {
		return errors.New("kronk init blocked because llama.cpp runtime verification did not succeed")
	} else if err := kronk.Init(kronk.WithLibPath(llamaLibs.LibsPath()), kronk.WithLogLevel(llamaLogLevel)); err != nil {
		log.Info(ctx, "startup", "WARNING", "kronk init failed, running in degraded mode (use BUI to download libraries)", "ERROR", err)
	}

	if !cfg.MediaBackendsEnabled {
		log.Info(ctx, "startup", "status", "bucky backend initialization disabled")
	} else if !buckyLibVerified {
		return errors.New("bucky init blocked because whisper.cpp runtime verification did not succeed")
	} else if err := bucky.Init(bucky.WithLibPath(buckyLibs.LibsPath())); err != nil {
		log.Info(ctx, "startup", "WARNING", "bucky init failed, running in degraded mode (use BUI to download whisper libraries)", "ERROR", err)
	}

	malinaProgress := malinaprogress.New()
	if !cfg.MediaBackendsEnabled || malinaLibs == nil {
		log.Info(ctx, "startup", "status", "malina backend initialization disabled")
	} else if !malinaLibVerified {
		return errors.New("malina init blocked because stable-diffusion.cpp runtime verification did not succeed")
	} else if err := malina.Init(malina.WithLibPath(malinaLibs.LibsPath()), malina.WithProgress(malinaProgress.Publish)); err != nil {
		log.Info(ctx, "startup", "WARNING", "malina init failed, running in degraded mode (install stable-diffusion libraries and restart)", "ERROR", err)
	}

	// -------------------------------------------------------------------------
	// Pool

	// One call to pool.New constructs the shared resource manager and
	// every enabled backend pool (kronk + bucky + malina). The resman is
	// shared so VRAM/RAM budgeting is unified across backends.

	p, err := pool.New(pool.Config{
		Log:             log.Info,
		KronkModels:     models,
		BuckyModels:     buckyModels,
		MalinaModels:    malinaModels,
		ModelConfigFile: modelConfigFile,
		BudgetPercent:   cfg.Pool.BudgetPercent,
		ModelsInPool:    cfg.Pool.ModelsInPool,
		TTL:             cfg.Pool.TTL,
		InsecureLogging: cfg.InsecureLogging,
	})
	if err != nil {
		return fmt.Errorf("initializing pool: %w", err)
	}

	defer func() {
		log.Info(ctx, "shutdown", "status", "shutting down pool")

		ctx, cancel := context.WithTimeout(context.Background(), cfg.Web.ShutdownTimeout)
		defer cancel()

		if err := p.Shutdown(ctx); err != nil {
			log.Error(ctx, "pool", "ERROR", err)
		}
	}()

	unregisterIMCMetrics, err := registerIMCSessionMetrics(p)
	if err != nil {
		return fmt.Errorf("registering IMC session metrics: %w", err)
	}
	defer unregisterIMCMetrics()

	// -------------------------------------------------------------------------
	// Start the MCP server

	if cfg.MCP.Enabled && cfg.MCP.Host == "" {
		log.Info(ctx, "startup", "status", "starting local mcp server")

		mcpLis, err := net.Listen("tcp", "localhost:9000")
		if err != nil {
			return fmt.Errorf("failed to listen for mcp: %w", err)
		}

		var authenticate func(context.Context, string) error
		if mcpAuthEnabled {
			authenticate = func(ctx context.Context, bearerToken string) error {
				_, err := authClient.AuthenticateRequired(ctx, bearerToken, true, "")
				return err
			}
		}

		mcpApp := mcpapp.Start(ctx, mcpapp.Config{
			Log:          log,
			Listener:     mcpLis,
			BraveAPIKey:  cfg.MCP.BraveAPIKey,
			Authenticate: authenticate,
		})

		defer mcpApp.Shutdown(context.WithoutCancel(ctx))

		log.Info(ctx, "startup", "status", "local mcp server started", "host", mcpLis.Addr().String())
	}

	// -------------------------------------------------------------------------
	// Start Debug Service

	requestCtx, cancelRequests := context.WithCancel(ctx)
	defer cancelRequests()

	debugServer := http.Server{
		Addr:    cfg.Web.DebugHost,
		Handler: debug.Mux(),
		BaseContext: func(net.Listener) context.Context {
			return requestCtx
		},
		ErrorLog: logger.NewStdLogger(log, logger.LevelError),
	}
	defer func() {
		if err := debugServer.Close(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error(context.Background(), "shutdown", "status", "could not close debug server", "ERROR", err)
		}
	}()

	go func() {
		log.Info(requestCtx, "startup", "status", "debug v1 router started", "host", cfg.Web.DebugHost)

		if err := debugServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error(requestCtx, "shutdown", "status", "debug v1 router closed", "host", cfg.Web.DebugHost, "msg", err)
		}
	}()

	// -------------------------------------------------------------------------
	// Start API Service

	log.Info(ctx, "startup", "status", "initializing V1 API support")

	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfgMux := mux.Config{
		Build:                cfg.Build,
		Log:                  log,
		AuthClient:           authClient,
		Pool:                 p,
		Libs:                 llamaLibs,
		LibVersion:           libVersion,
		LibVerifyEnabled:     cfg.LibVerifyEnabled,
		Models:               models,
		BuckyLibs:            buckyLibs,
		BuckyModels:          buckyModels,
		MalinaLibs:           malinaLibs,
		MalinaModels:         malinaModels,
		MalinaProgress:       malinaProgress,
		DownloadEnabled:      cfg.Download.Enabled,
		AuthorizationMode:    cfg.Authorization.Mode,
		AdminAuthEnabled:     managementAuthEnabled,
		WebAdminEnabled:      cfg.Web.Admin.Enabled,
		AdminPasswordSHA256:  cfg.Web.Admin.PasswordSHA256,
		AdminSessionDuration: cfg.Web.Admin.SessionDuration,
		Security:             sec,
		InferenceTimeout:     cfg.Web.InferenceTimeout,
	}

	options := []func(*mux.Options){mux.WithCORS(cfg.Web.CORSAllowedOrigins)}
	if cfg.Web.Admin.Enabled {
		options = append(options, mux.WithFileServer(true, static, "static", "/admin/", []string{"admin/api", "v1"}))
	}
	// Fine-tuning never stops the server: when it cannot start, the server runs without it.
	trainConfig, stopTraining, err := startTraining(ctx, log, cfg.Training, cfg.Moxie.Root, cfg.Moxie.DatabaseURL, models, p)
	if err != nil {
		log.Error(ctx, "startup", "status", "fine-tuning unavailable", "ERROR", err)
	}
	defer stopTraining()

	webAPI := mux.WebAPI(cfgMux, build.Routes(build.Config{Training: trainConfig}), options...)

	api := http.Server{
		Addr:         cfg.Web.APIHost,
		Handler:      webAPI,
		ReadTimeout:  cfg.Web.ReadTimeout,
		WriteTimeout: cfg.Web.WriteTimeout,
		IdleTimeout:  cfg.Web.IdleTimeout,
		BaseContext: func(net.Listener) context.Context {
			return requestCtx
		},
		ErrorLog: logger.NewStdLogger(log, logger.LevelError),
	}

	serverErrors := make(chan error, 1)

	listener, err := net.Listen("tcp", api.Addr)
	if err != nil {
		return fmt.Errorf("listening for API requests: %w", err)
	}
	listener = web.TrackDeadlines(&api, listener)
	defer listener.Close()
	if ready != nil {
		ready()
	}

	go func() {
		log.Info(ctx, "startup", "status", "api router started", "host", api.Addr)

		serverErrors <- api.Serve(listener)
	}()

	// -------------------------------------------------------------------------
	// Shutdown

	select {
	case err := <-serverErrors:
		return fmt.Errorf("server error: %w", err)

	case <-ctx.Done():
		log.Info(ctx, "shutdown", "status", "shutdown started", "reason", context.Cause(ctx))
		cancelRequests()

		ctx, cancel := context.WithTimeout(context.Background(), cfg.Web.ShutdownTimeout)
		defer cancel()

		if err := debugServer.Shutdown(ctx); err != nil {
			log.Error(ctx, "shutdown", "status", "could not stop debug server gracefully", "ERROR", err)
			if closeErr := debugServer.Close(); closeErr != nil && !errors.Is(closeErr, http.ErrServerClosed) {
				log.Error(ctx, "shutdown", "status", "could not close debug server", "ERROR", closeErr)
			}
		}

		if err := api.Shutdown(ctx); err != nil {
			if closeErr := api.Close(); closeErr != nil && !errors.Is(closeErr, http.ErrServerClosed) {
				return errors.Join(fmt.Errorf("could not stop server gracefully: %w", err), fmt.Errorf("could not close server: %w", closeErr))
			}
			return fmt.Errorf("could not stop server gracefully: %w", err)
		}

		log.Info(ctx, "shutdown", "status", "shutdown complete")
	}

	return nil
}

func registerIMCSessionMetrics(p *pool.Pool) (func(), error) {
	return metrics.RegisterIMCSessionsProvider(func() []metrics.IMCSession {
		sessions := p.Kronk.IMCSessions()
		details := make([]metrics.IMCSession, len(sessions))

		for i, session := range sessions {
			details[i] = metrics.IMCSession{
				ModelID:       session.ModelID,
				Entry:         session.ID,
				State:         session.State.String(),
				Messages:      session.Messages,
				Context:       session.Context,
				Allocated:     session.Allocated,
				InputMessages: session.InputMessages,
				InputTokens:   session.InputTokens,
				OutputTokens:  session.OutputTokens,
				PeakContext:   session.PeakContext,
				Window:        session.ContextWindow,
				HasMedia:      session.HasMedia,
				LastUsed:      session.LastUsed,
			}
		}

		return details
	})
}

var logo = `
██╗  ██╗██████╗  ██████╗ ███╗   ██╗██╗  ██╗    ███╗   ███╗███████╗
██║ ██╔╝██╔══██╗██╔═══██╗████╗  ██║██║ ██╔╝    ████╗ ████║██╔════╝
█████╔╝ ██████╔╝██║   ██║██╔██╗ ██║█████╔╝     ██╔████╔██║███████╗
██╔═██╗ ██╔══██╗██║   ██║██║╚██╗██║██╔═██╗     ██║╚██╔╝██║╚════██║
██║  ██╗██║  ██║╚██████╔╝██║ ╚████║██║  ██╗    ██║ ╚═╝ ██║███████║
╚═╝  ╚═╝╚═╝  ╚═╝ ╚═════╝ ╚═╝  ╚═══╝╚═╝  ╚═╝    ╚═╝     ╚═╝╚══════╝                                                                                         
`

// startTraining starts fine-tuning: its storage, dataset catalog, Temporal
// worker, and job catalog. On failure it undoes what it started and returns
// the error, so the server runs without fine-tuning. stop shuts down what
// started, in reverse order.
func startTraining(ctx context.Context, log *logger.Logger, cfg trainingConfig, moxiePath, databaseURL string, catalog *models.Models, p *pool.Pool) (_ trainapp.Config, stop func(), err error) {
	var cleanup []func()
	stop = func() {
		for _, c := range slices.Backward(cleanup) {
			c()
		}
	}
	defer func() {
		if err != nil {
			stop()
			stop = func() {}
		}
	}()

	root, err := moxieRoot(moxiePath)
	if err != nil {
		return trainapp.Config{}, stop, err
	}
	var database *moxiedb.DB
	if databaseURL != "" {
		database, err = moxiedb.Open(ctx, databaseURL)
		if err != nil {
			return trainapp.Config{}, stop, fmt.Errorf("opening Moxie database: %w", err)
		}
		cleanup = append(cleanup, func() { database.Close() })
		if err := database.CheckSchema(ctx); err != nil {
			return trainapp.Config{}, stop, fmt.Errorf("checking Moxie schema; run make tuning-up: %w", err)
		}
	}
	store, err := uploads.New(uploads.Config{Root: filepath.Join(root, "uploads")})
	if err != nil {
		return trainapp.Config{}, stop, fmt.Errorf("initializing training uploads: %w", err)
	}
	datasetFiles, err := datasetstore.New(datasetstore.Config{Root: filepath.Join(root, "preparation-datasets")})
	if err != nil {
		return trainapp.Config{}, stop, fmt.Errorf("initializing preparation datasets: %w", err)
	}
	trainConfig := trainapp.Config{Uploads: store}
	var trainingWorkers []worker.Worker
	if cfg.Enabled {
		approvedModels := make(map[string]string, len(cfg.Models))
		for _, id := range cfg.Models {
			path, err := catalog.FullPath(id)
			if err != nil {
				return trainapp.Config{}, stop, fmt.Errorf("resolving approved training model %q: %w", id, err)
			}
			if len(path.ModelFiles) != 1 || path.ModelFiles[0] == "" {
				return trainapp.Config{}, stop, fmt.Errorf("approved training model %q must resolve to one GGUF file", id)
			}
			approvedModels[id] = path.ModelFiles[0]
		}
		dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		temporalClient, err := client.DialContext(dialCtx, client.Options{HostPort: cfg.Address, Namespace: cfg.Namespace})
		cancel()
		if err != nil {
			return trainapp.Config{}, stop, fmt.Errorf("connecting training Temporal client: %w", err)
		}
		cleanup = append(cleanup, temporalClient.Close)
		extractor, err := providers.NewDoclingExtractor("", nil)
		if err != nil {
			return trainapp.Config{}, stop, fmt.Errorf("initializing document extractor: %w", err)
		}
		job, err := training.New(temporalClient, training.Config{
			Uploads: store, Datasets: datasetFiles, MoxieDB: database, StorageRoot: root,
			Namespace: cfg.Namespace,
			Models:    approvedModels, ModelPool: p.Kronk, Extractor: extractor, Log: log.Info,
		})
		if err != nil {
			return trainapp.Config{}, stop, fmt.Errorf("initializing training job: %w", err)
		}
		trainingWorkers = job.Workers()
		trainConfig.Job = job
	}
	trainConfig.Datasets = datasets.New(datasets.Config{
		Files: datasetFiles, Job: trainConfig.Job, DB: database, Uploads: store, Namespace: cfg.Namespace,
	})
	// A damaged dataset version affects only that dataset.
	if err := trainConfig.Datasets.Initialize(ctx); err != nil {
		log.Error(ctx, "startup", "status", "initializing datasets", "ERROR", err)
	}
	for _, w := range trainingWorkers {
		if err := w.Start(); err != nil {
			return trainapp.Config{}, stop, fmt.Errorf("starting training worker: %w", err)
		}
		cleanup = append(cleanup, w.Stop)
	}
	if len(trainingWorkers) > 0 {
		cleanup = append(cleanup, func() {
			// Running preparation units finish and save before the worker stops,
			// within the 120 seconds SageMaker and Unsloth allow (the
			// systemd/launchd stop limit is 150). Unsaved units repeat after restart.
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			log.Info(ctx, "shutdown", "status", "saving preparation work")
			if err := trainConfig.Job.Jobs().Drain(ctx); err != nil {
				log.Error(ctx, "shutdown", "status", "preparation save incomplete; unsaved units repeat after restart", "ERROR", err)
			}
		})
		log.Info(ctx, "startup", "status", "training worker started", "namespace", cfg.Namespace)
	}
	if database != nil && trainConfig.Job != nil {
		catalogCtx, cancelCatalog := context.WithCancel(ctx)
		catalogDone := make(chan struct{})
		go func() {
			defer close(catalogDone)
			trainConfig.Job.RunCatalog(catalogCtx)
		}()
		cleanup = append(cleanup, func() {
			cancelCatalog()
			<-catalogDone
		})
	}
	return trainConfig, stop, nil
}
