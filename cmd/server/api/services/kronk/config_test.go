package kronk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ardanlabs/conf/v3"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/security/auth"
	"github.com/ardanlabs/kronk/sdk/kronk"
)

func TestRunCanceledBeforeStartup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := Run(ctx, false, func() { t.Error("canceled server announced readiness") })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run: got %v, want context cancellation before loading configuration or native libraries", err)
	}
}

func TestNewConfigBuild(t *testing.T) {
	if got := newConfig().Build; got != kronk.Version {
		t.Errorf("Build: got %q, want %q", got, kronk.Version)
	}
}

func TestLoadConfigOmittedMemoryBudget(t *testing.T) {
	unsetEnv(t, "KRONK_POOL_BUDGET_PERCENT")
	unsetEnv(t, "KRONK_HF_TOKEN")
	unsetEnv(t, "KRONK_LLAMA_LOG")
	path := filepath.Join(t.TempDir(), "model_config.yaml")
	if err := os.WriteFile(path, []byte("version: 2\nmodels: {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KRONK_POOL_MODEL_CONFIG_FILE", path)
	got, err := loadConfig(false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Pool.BudgetPercent != 0 {
		t.Errorf("BudgetPercent: got %d, want 0", got.Pool.BudgetPercent)
	}
}

func TestNewConfigLibraryDownloadEnabled(t *testing.T) {
	if !newConfig().LibDownloadEnabled {
		t.Error("LibDownloadEnabled: got false, want true")
	}
}

func TestNewConfigMediaBackendsEnabled(t *testing.T) {
	if !newConfig().MediaBackendsEnabled {
		t.Error("MediaBackendsEnabled: got false, want true")
	}
}

func TestNewConfigLibraryVerifyEnabled(t *testing.T) {
	if !newConfig().LibVerifyEnabled {
		t.Error("LibVerifyEnabled: got false, want true")
	}
}

func TestNewConfigAuthorizationMode(t *testing.T) {
	if got := newConfig().Authorization.Mode; !got.Equal(auth.Open) {
		t.Errorf("Authorization.Mode: got %q, want %q", got, auth.Open)
	}
}

func TestLoadConfig(t *testing.T) {
	unsetEnv(t, "KRONK_HF_TOKEN")
	unsetEnv(t, "KRONK_LLAMA_LOG")
	unsetEnv(t, "KRONK_MOXIE_ENABLED")

	path := filepath.Join(t.TempDir(), "model_config.yaml")
	data := []byte(`version: 2
models: {}
bucky-models:
  tiny:
    nseq-max: 2
malina-models: {}
kms:
  web:
    api-host: yaml.example:9000
    read-timeout: 12s
  authorization:
    mode: authenticated
  mcp:
    enabled: false
  moxie:
    enabled: true
    address: yaml-temporal.example:7233
    namespace: moxie
    models:
      - huggingface/model-a
      - huggingface/model-b
    root: /yaml/moxie
    database-url: postgres://yaml:yaml-secret@localhost/moxiedb
  pool:
    budget-percent: 80
    ttl: 5m
  bucky-lib-path: /yaml/bucky
  malina-lib-path: /yaml/malina
  hf-token: yaml-token
  llama-log: 0
`)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	t.Setenv("KRONK_POOL_MODEL_CONFIG_FILE", path)
	t.Setenv("KRONK_WEB_API_HOST", "env.example:9001")
	t.Setenv("KRONK_POOL_BUDGET_PERCENT", "75")
	t.Setenv("KRONK_LIB_DOWNLOAD_ENABLED", "false")
	t.Setenv("KRONK_MEDIA_BACKENDS_ENABLED", "false")
	t.Setenv("KRONK_LIB_VERIFY_ENABLED", "true")
	t.Setenv("KRONK_MOXIE_ADDRESS", "env-temporal.example:7233")
	t.Setenv("KRONK_MOXIE_DATABASE_URL", "postgres://env:private-test-password@localhost/moxiedb")

	cfg, err := loadConfig(false)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}

	if cfg.Web.APIHost != "env.example:9001" {
		t.Errorf("APIHost: got %q, want %q", cfg.Web.APIHost, "env.example:9001")
	}
	if cfg.Web.ReadTimeout != 12*time.Second {
		t.Errorf("ReadTimeout: got %s, want %s", cfg.Web.ReadTimeout, 12*time.Second)
	}
	if cfg.MCP.Enabled {
		t.Error("MCP.Enabled: got true, want false")
	}
	if !cfg.Moxie.Enabled || cfg.Moxie.Address != "env-temporal.example:7233" || cfg.Moxie.Namespace != "moxie" || len(cfg.Moxie.Models) != 2 || cfg.Moxie.Models[0] != "huggingface/model-a" || cfg.Moxie.Models[1] != "huggingface/model-b" {
		t.Error("unexpected Moxie worker configuration")
	}
	if !cfg.Moxie.Enabled || cfg.Moxie.Root != "/yaml/moxie" || !strings.Contains(cfg.Moxie.DatabaseURL, "private-test-password") {
		t.Fatal("Moxie YAML defaults or environment precedence changed")
	}
	t.Setenv("KRONK_MOXIE_ENABLED", "false")
	if overridden, err := loadConfig(false); err != nil || overridden.Moxie.Enabled {
		t.Fatalf("Moxie environment override: got enabled=%t error=%v, want false and nil", overridden.Moxie.Enabled, err)
	}
	printed, err := conf.String(&cfg)
	if err != nil || strings.Contains(printed, "private-test-password") || strings.Contains(printed, "yaml-secret") {
		t.Fatal("database credentials are not masked")
	}
	if got := cfg.Pool.BudgetPercent; got != 75 {
		t.Errorf("BudgetPercent: got %d, want 75", got)
	}
	if cfg.Pool.TTL != 5*time.Minute {
		t.Errorf("TTL: got %s, want %s", cfg.Pool.TTL, 5*time.Minute)
	}
	if cfg.BuckyLibPath != "/yaml/bucky" {
		t.Errorf("BuckyLibPath: got %q, want %q", cfg.BuckyLibPath, "/yaml/bucky")
	}
	if cfg.MalinaLibPath != "/yaml/malina" {
		t.Errorf("MalinaLibPath: got %q, want %q", cfg.MalinaLibPath, "/yaml/malina")
	}
	if cfg.LibDownloadEnabled {
		t.Error("LibDownloadEnabled: got true, want false")
	}
	if cfg.MediaBackendsEnabled {
		t.Error("MediaBackendsEnabled: got true, want false")
	}
	if !cfg.LibVerifyEnabled {
		t.Error("LibVerifyEnabled: got false, want true")
	}
	if token := os.Getenv("KRONK_HF_TOKEN"); token != "yaml-token" {
		t.Errorf("KRONK_HF_TOKEN: got %q, want %q", token, "yaml-token")
	}
	if level := os.Getenv("KRONK_LLAMA_LOG"); level != "0" {
		t.Errorf("KRONK_LLAMA_LOG: got %q, want %q", level, "0")
	}
	if cfg.Authorization.Mode.String() != "authenticated" {
		t.Errorf("Authorization.Mode: got %q, want %q", cfg.Authorization.Mode, "authenticated")
	}
	if cfg.Pool.ModelConfigFile != path {
		t.Errorf("ModelConfigFile: got %q, want %q", cfg.Pool.ModelConfigFile, path)
	}
}

func TestLoadConfigAdminSessionDuration(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		env     string
		want    time.Duration
		wantErr bool
	}{
		{name: "default", want: 12 * time.Hour},
		{name: "yaml", yaml: "3h", want: 3 * time.Hour},
		{name: "environment overrides yaml", yaml: "3h", env: "7h30m", want: 450 * time.Minute},
		{name: "minimum", yaml: "1s", want: time.Second},
		{name: "zero", yaml: "0s", wantErr: true},
		{name: "negative", env: "-1h", wantErr: true},
		{name: "subsecond", yaml: "500ms", wantErr: true},
		{name: "invalid", env: "overnight", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			unsetEnv(t, "KRONK_HF_TOKEN")
			unsetEnv(t, "KRONK_LLAMA_LOG")
			unsetEnv(t, "KRONK_WEB_ADMIN_SESSION_DURATION")
			if tt.env != "" {
				t.Setenv("KRONK_WEB_ADMIN_SESSION_DURATION", tt.env)
			}
			data := "version: 2\nmodels: {}\n"
			if tt.yaml != "" {
				data += "kms:\n  web:\n    admin:\n      session-duration: " + tt.yaml + "\n"
			}
			path := filepath.Join(t.TempDir(), "model_config.yaml")
			if err := os.WriteFile(path, []byte(data), 0644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			t.Setenv("KRONK_POOL_MODEL_CONFIG_FILE", path)
			cfg, err := loadConfig(false)
			if (err != nil) != tt.wantErr {
				t.Fatalf("loadConfig: got error %v, wantErr %t", err, tt.wantErr)
			}
			if err == nil && cfg.Web.Admin.SessionDuration != tt.want {
				t.Errorf("SessionDuration: got %s, want %s", cfg.Web.Admin.SessionDuration, tt.want)
			}
		})
	}
}

func TestLoadConfigVersionOneCompatibility(t *testing.T) {
	unsetEnv(t, "KRONK_HF_TOKEN")
	unsetEnv(t, "KRONK_LLAMA_LOG")

	path := filepath.Join(t.TempDir(), "model_config.yaml")
	data := []byte("version: 1\nmodels: {}\nkms:\n  pool:\n    budget-percent: 80\n")
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	t.Setenv("KRONK_POOL_MODEL_CONFIG_FILE", path)

	cfg, err := loadConfig(false)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if got := cfg.Pool.BudgetPercent; got != 80 {
		t.Errorf("BudgetPercent: got %d, want 80", got)
	}
}

func TestMoxieConfig(t *testing.T) {
	cfg := newConfig().Moxie
	if cfg.Enabled || cfg.Address != "127.0.0.1:7233" || cfg.Namespace != "default" || len(cfg.Models) != 0 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	for _, test := range []struct {
		name      string
		enabled   bool
		address   string
		namespace string
		models    []string
		wantError bool
	}{
		{"disabled", false, "", "", nil, false},
		{"enabled", true, "localhost:7233", "default", []string{"huggingface/model"}, false},
		{"no-models", true, "localhost:7233", "default", nil, true},
		{"no-address", true, "", "default", []string{"huggingface/model"}, true},
		{"no-namespace", true, "localhost:7233", "", []string{"huggingface/model"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := newConfig()
			cfg.Moxie.Enabled = test.enabled
			cfg.Moxie.Address = test.address
			cfg.Moxie.Namespace = test.namespace
			cfg.Moxie.Models = test.models
			if err := validateMoxieConfig(cfg); (err != nil) != test.wantError {
				t.Fatalf("validation: %v, want error %t", err, test.wantError)
			}
		})
	}
}

func TestLoadConfigRejectsVersionZero(t *testing.T) {
	unsetEnv(t, "KRONK_HF_TOKEN")
	unsetEnv(t, "KRONK_LLAMA_LOG")

	path := filepath.Join(t.TempDir(), "model_config.yaml")
	data := []byte("owner/model:\n  context-window: 4096\nkms:\n  web:\n    api-host: ignored:9000\n")
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	t.Setenv("KRONK_POOL_MODEL_CONFIG_FILE", path)

	if _, err := loadConfig(false); err == nil {
		t.Fatal("loadConfig: got nil error, want unsupported version error")
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != string(data) {
		t.Errorf("model config: got %q, want unchanged %q", got, data)
	}
}

func TestLoadConfigUnsupportedVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model_config.yaml")
	if err := os.WriteFile(path, []byte("version: 3\nmodels: {}\n"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	t.Setenv("KRONK_POOL_MODEL_CONFIG_FILE", path)

	if _, err := loadConfig(false); err == nil {
		t.Fatal("loadConfig: got nil error, want unsupported version error")
	}
}

func TestResolveAuthorizationSettings(t *testing.T) {
	tests := []struct {
		name                 string
		mode                 auth.Mode
		mcp                  bool
		wantInference        bool
		wantManagement       bool
		wantServiceAdminAuth bool
	}{
		{name: "open", mode: auth.Open},
		{name: "open preserves MCP auth service", mode: auth.Open, mcp: true, wantServiceAdminAuth: true},
		{name: "management", mode: auth.Management, wantManagement: true, wantServiceAdminAuth: true},
		{name: "authenticated", mode: auth.Authenticated, wantInference: true, wantManagement: true, wantServiceAdminAuth: true},
		{name: "full protected", mode: auth.FullProtected, wantInference: true, wantManagement: true, wantServiceAdminAuth: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotInference, gotManagement, gotServiceAdminAuth := resolveAuthorizationSettings(tt.mode, tt.mcp)
			if gotInference != tt.wantInference {
				t.Errorf("inference enabled: got %t, want %t", gotInference, tt.wantInference)
			}
			if gotManagement != tt.wantManagement {
				t.Errorf("management enabled: got %t, want %t", gotManagement, tt.wantManagement)
			}
			if gotServiceAdminAuth != tt.wantServiceAdminAuth {
				t.Errorf("service admin auth enabled: got %t, want %t", gotServiceAdminAuth, tt.wantServiceAdminAuth)
			}
		})
	}
}

func TestValidateTimeoutConfig(t *testing.T) {
	tests := []struct {
		name      string
		inference time.Duration
		write     time.Duration
		wantErr   bool
	}{
		{name: "defaults", inference: 60 * time.Minute, write: 61 * time.Minute},
		{name: "write disabled", inference: time.Minute},
		{name: "inference zero", write: time.Minute, wantErr: true},
		{name: "inference negative", inference: -time.Second, write: time.Minute, wantErr: true},
		{name: "write equal", inference: time.Minute, write: time.Minute, wantErr: true},
		{name: "write shorter", inference: time.Minute, write: time.Second, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateTimeoutConfig(tt.inference, tt.write)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateTimeoutConfig() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestValidateAdminConfig(t *testing.T) {
	sha := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	tests := []struct {
		name     string
		admin    bool
		web      bool
		password string
		host     string
		wantErr  bool
	}{
		{name: "open"},
		{name: "admin only", admin: true},
		{name: "open web admin", web: true},
		{name: "protected web admin", admin: true, web: true, password: sha},
		{name: "protected web missing password", admin: true, web: true, wantErr: true},
		{name: "inactive password", password: sha},
		{name: "inactive web password with external auth", web: true, password: sha, host: "auth:9000"},
		{name: "short digest", admin: true, password: "abcd", wantErr: true},
		{name: "non hex digest", admin: true, password: sha[:63] + "z", wantErr: true},
		{name: "external browser login", admin: true, web: true, password: sha, host: "auth:9000", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateAdminConfig(tt.admin, tt.web, tt.password, tt.host)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateAdminConfig() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestMoxieRoot(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root, err := moxieRoot("")
	if err != nil || root != filepath.Join(os.Getenv("HOME"), ".moxie") {
		t.Fatalf("existing default changed: %q %v", root, err)
	}
	custom := filepath.Join(t.TempDir(), "relocated")
	if got, err := moxieRoot(custom); err != nil || got != custom {
		t.Fatalf("explicit root: %q %v", got, err)
	}
	if _, err := moxieRoot(" "); err == nil {
		t.Fatal("blank root accepted")
	}
	if newConfig().Moxie.DatabaseURL != "" {
		t.Fatal("SQL mode must remain explicit")
	}
	if newConfig().Moxie.Enabled {
		t.Fatal("Moxie must be disabled by default")
	}
}

func TestStartMoxieOptIn(t *testing.T) {
	for name, enabled := range map[string]bool{"disabled": false, "enabled": true} {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "moxie")
			// Disabled Moxie ignores invalid settings; enabled Moxie validates
			// them before initializing storage or contacting any service.
			cfg := newConfig()
			cfg.Moxie.Enabled = enabled
			cfg.Moxie.Root = root
			cfg.Moxie.DatabaseURL = "invalid-database-url"
			got, stop, err := startMoxie(t.Context(), nil, cfg, nil, nil)
			if (err != nil) != enabled {
				t.Fatalf("Moxie validation: got %v, want error=%t", err, enabled)
			}
			t.Cleanup(stop)
			if got.Uploads != nil || got.Datasets != nil || got.Job != nil {
				t.Fatalf("Moxie services: got %+v, want no resources", got)
			}
			_, err = os.Stat(root)
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("Moxie directory: got %v, want no directory", err)
			}
		})
	}
}

func unsetEnv(t *testing.T, name string) {
	t.Helper()

	value, exists := os.LookupEnv(name)
	if err := os.Unsetenv(name); err != nil {
		t.Fatalf("Unsetenv %s: %v", name, err)
	}
	t.Cleanup(func() {
		if exists {
			if err := os.Setenv(name, value); err != nil {
				t.Errorf("Setenv %s: %v", name, err)
			}
			return
		}
		if err := os.Unsetenv(name); err != nil {
			t.Errorf("Unsetenv %s: %v", name, err)
		}
	})
}
