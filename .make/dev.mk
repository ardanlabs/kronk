##@ Development and tests

# ==============================================================================
# Llama.cpp programs

# Use this to see what devices are available on your machine. You need to
# install llama first.
llama-bench: ## List available llama.cpp devices
	$$HOME/.kronk/libraries/llama-bench --list-devices

# ==============================================================================
# Protobuf support

authapp-proto-gen: ## Generate authentication protobuf bindings
	protoc --go_out=cmd/server/app/domain/authapp --go_opt=paths=source_relative \
		--go-grpc_out=cmd/server/app/domain/authapp --go-grpc_opt=paths=source_relative \
		--proto_path=cmd/server/app/domain/authapp \
		cmd/server/app/domain/authapp/authapp.proto

# ==============================================================================
# Tests

.PHONY: test-tmprl test-tmprl-down

# On-demand only: excluded from ordinary local and GitHub test suites.
# Step unit tests, workflows, and the controlled-model end-to-end pipeline.
# Server-backed tests start/reuse Docker automatically, like Service's dbtest.
# TEMPORAL_ADDRESS/TEMPORAL_NAMESPACE optionally select an existing server.
# Individual step: go test -v ./cmd/server/app/sdk/tmprl/jobs/modeltraining/stages/preparation/extract
test-tmprl:
	RUN_IN_PARALLEL=yes GITHUB_WORKSPACE="$(CURDIR)" \
		go test -race -v -count=1 -timeout 10m ./cmd/server/foundation/tmprl/... ./cmd/server/app/sdk/tmprl/...

# Disposable test history is removed. Other Temporal containers are untouched.
test-tmprl-down:
	@docker info > /dev/null && \
	id="$$(docker ps -aq --filter 'name=^/$(TMPRL_TEST_CONTAINER)$$')" && \
	if [ -n "$$id" ]; then \
		owner="$$(docker inspect --format '{{ index .Config.Labels "com.ardanlabs.moxie.tmprl-test" }}' "$$id")" && \
		[ "$$owner" = true ] || { echo "Refusing to remove an unowned test container" >&2; exit 1; }; \
		docker stop "$$id" && docker rm "$$id"; \
	else \
		echo "No tmprl test container to remove"; \
	fi

lint: ## Run Go vet and staticcheck
	go vet ./...
	staticcheck -checks=all ./...

vuln-check: ## Check Go dependencies for vulnerabilities
	govulncheck ./...

diff: ## Preview Go fix changes
	go fix -diff ./...

test-only: install-libraries install-test-models ## Install fixtures and run the main test suite
	@echo ========== RUN TESTS ==========
	# Unset path and CI-mode overrides so a developer's shell environment
	# (e.g. KRONK_BASE_PATH=/data/kronk or KRONK_TEST_HOSTED=1) cannot leak into the suite —
	# defaults.BaseDir consults KRONK_BASE_PATH when no override is
	# supplied, and several SDK tests rely on the $HOME/.kronk default.
	unset KRONK_TEST_HOSTED KRONK_BASE_PATH KRONK_LIB_PATH KRONK_BUCKY_LIB_PATH KRONK_MALINA_LIB_PATH MALINA_LIB KRONK_PROCESSOR KRONK_ARCH KRONK_OS && \
	export GITHUB_WORKSPACE=$(shell pwd) && \
	go test -v -p=1 -count=1 ./cmd/kronk/... && \
	go test -v -p=1 -count=1 $$(go list ./cmd/server/... | grep -Ev '/cmd/server/(app/sdk|foundation)/tmprl(/|$$)') && \
	go test -v -p=1 -count=1 ./sdk/... && \
	go -C examples test -v -p=1 -count=1 ./...

test: test-only lint vuln-check diff ## Run tests, lint, vulnerability checks, and Go fix preview

test-gh-only: install-libraries install-test-gh-models ## Install GitHub fixtures and run CI tests
	@echo ========== RUN GH ONLY TESTS ==========
	unset KRONK_BASE_PATH KRONK_LIB_PATH KRONK_BUCKY_LIB_PATH KRONK_PROCESSOR KRONK_ARCH KRONK_OS && \
	export GITHUB_WORKSPACE=$(shell pwd) && \
	go test -v -p=1 -count=1 ./cmd/kronk/... && \
	go test -v -p=1 -count=1 $$(go list ./cmd/server/... | grep -Ev '/cmd/server/(app/sdk|foundation)/tmprl(/|$$)') && \
	go test -v -p=1 -count=1 $$(go list ./sdk/... | grep -v '/sdk/kronk/tests') && \
	go test -v -count=1 -timeout 20m ./sdk/kronk/tests/qwen3 && \
	go test -v -count=1 -timeout 6m -run '^TestLengthTerminatedToolCallBecomesContent$$' ./sdk/kronk/tests/qwen06 && \
	go test -v -count=1 -timeout 6m -run '^TestSuite$$' ./sdk/kronk/tests/draft && \
	go test -v -count=1 -timeout 6m -run '^(TestSuite|Test_PooledVision|TestUncachedMediaSmallBatch)$$' ./sdk/kronk/tests/vision && \
	go test -v -count=1 -timeout 6m -run '^TestSuite$$' ./sdk/kronk/tests/vision_imc && \
	go test -v -count=1 -timeout 6m -run '^TestSuite$$' ./sdk/kronk/tests/embed && \
	go test -v -count=1 -timeout 6m -run '^TestSuite$$' ./sdk/kronk/tests/rerank && \
	go test -v -count=1 -timeout 6m -run '^TestSuite$$' ./sdk/kronk/tests/decision && \
	go test -v -count=1 -timeout 20m ./sdk/kronk/tests/hybrid && \
	go test -v -count=1 -timeout 6m -run '^TestSuite$$' ./sdk/kronk/tests/hybrid_vision_imc && \
	go test -v -count=1 -timeout 20m -run '^(TestSuite|TestSuiteMultiSlot)$$' ./sdk/kronk/tests/inkling2 && \
	go test -v -count=1 -timeout 20m ./sdk/kronk/tests/qwen4

test-gh: test-gh-only lint vuln-check diff ## Run CI tests and static checks

# Keep Whisper verification independent of the larger llama and image fixtures.
# Use the checkout CLI so library installation follows this module's native pin.
test-bucky: ## Install Whisper libraries and small fixtures, then run Bucky tests
	@echo ========== RUN BUCKY TESTS ==========
	unset KRONK_TEST_HOSTED KRONK_BASE_PATH KRONK_LIB_PATH KRONK_BUCKY_LIB_PATH KRONK_MALINA_LIB_PATH MALINA_LIB KRONK_PROCESSOR KRONK_ARCH KRONK_OS && \
	export GITHUB_WORKSPACE="$(shell pwd)" && \
	go run ./cmd/kronk bucky libs --local && \
	while read -r model; do go run ./cmd/kronk bucky model pull --local "$$model" || exit 1; done < .make/models-bucky.txt && \
	go test -v -p=1 -count=1 -timeout 10m ./sdk/bucky/... ./sdk/tools/bucky/...

# Requires make install-speak-models fixtures.
# Run packages serially after installing libraries, as with the main test suite.
# Model-specific native smoke tests are gated by the speech_integration tag.
test-speech: install-libraries ## Run speech configuration, memory, and native lifecycle tests
	@echo ========== RUN SPEECH TESTS ==========
	unset KRONK_TEST_HOSTED KRONK_BASE_PATH KRONK_LIB_PATH KRONK_BUCKY_LIB_PATH KRONK_MALINA_LIB_PATH MALINA_LIB KRONK_PROCESSOR KRONK_ARCH KRONK_OS && \
	export GITHUB_WORKSPACE=$(shell pwd) && \
	go test -v -p=1 -count=1 -timeout 20m -tags speech_integration ./sdk/kronk/model/internal/speech && \
	go test -v -p=1 -count=1 -timeout 20m -run 'Speech|^TestFromBytes(Kokoro|TinyVoca|Qwen3TTS)' ./sdk/kronk/model ./sdk/kronk/modelprofile ./sdk/kronk/modelprofile/arch ./sdk/kronk/vram ./sdk/kronk/pool

# Run the native Malina SDK and model-server integration tests explicitly.
test-malina: install-test-malina ## Install and test all runnable Malina bundles
	@echo ========== RUN MALINA INTEGRATION TESTS ==========
	unset KRONK_TEST_HOSTED KRONK_BASE_PATH KRONK_LIB_PATH KRONK_BUCKY_LIB_PATH KRONK_MALINA_LIB_PATH MALINA_LIB KRONK_PROCESSOR KRONK_ARCH KRONK_OS && \
	export GITHUB_WORKSPACE=$(shell pwd) && \
	go test -v -p=1 -count=1 ./sdk/tools/malina/... ./cmd/server/app/domain/imageapp && \
	go test -v -p=1 -count=1 -timeout 60m -tags=malina_integration -run '^TestMalina' ./sdk/malina ./sdk/malina/pool && \
	go test -v -p=1 -count=1 -timeout 20m -tags=malina_integration -run '^(TestImageGenerationModel|TestListMalina.*)$$' ./cmd/server/api/services/kronk/tests

# Keep the full native decision matrix opt-in, separate from the CI smoke tests.
# See sdk/kronk/model/decision_model_test.go for fixture and memory requirements.
test-decision: install-test-decision ## Install fixtures and run all local decision models
	@echo ========== RUN DECISION INTEGRATION TESTS ==========
	unset KRONK_TEST_HOSTED KRONK_BASE_PATH KRONK_LIB_PATH KRONK_PROCESSOR KRONK_ARCH KRONK_OS && \
	export GITHUB_WORKSPACE=$(shell pwd) && \
	go test -v -p=1 -count=1 -timeout 60m -tags=decision_integration -run '^TestDecisionModels$$' ./sdk/kronk/model

# Run the native OpenVINO diagnostic and inference probe explicitly. This test
# downloads the pinned llama.cpp bundle and small diagnostic model, and is not
# part of the ordinary local or GitHub test suites. OPENVINO_DEVICE selects the
# OpenVINO target: CPU, GPU, GPU.<index>, or NPU.
OPENVINO_DEVICE ?= CPU
test-openvino: ## Run OpenVINO tests
	@platform="$$(go env GOOS)/$$(go env GOARCH)"; \
	case "$$platform" in \
		linux/amd64|windows/amd64) ;; \
		*) echo "test-openvino requires linux/amd64 or windows/amd64; got $$platform" >&2; exit 1 ;; \
	esac
	@case "$(OPENVINO_DEVICE)" in \
		CPU|GPU|NPU|GPU.[0-9]*) ;; \
		*) echo "OPENVINO_DEVICE must be CPU, GPU, GPU.<index>, or NPU" >&2; exit 1 ;; \
	esac
	@echo ========== RUN OPENVINO INTEGRATION TEST device[$(OPENVINO_DEVICE)] ==========
	unset KRONK_LIB_PATH KRONK_ARCH KRONK_OS && \
	export KRONK_PROCESSOR=openvino && \
	export GGML_OPENVINO_DEVICE=$(OPENVINO_DEVICE) && \
	export GITHUB_WORKSPACE=$(shell pwd) && \
	go test -v -p=1 -count=1 -timeout 20m -tags=openvino_integration -run '^TestOpenVINOInference$$' ./sdk/tools/diagnose

# ==============================================================================
# Go Modules support

tidy: ## Tidy Go module dependencies
	go mod tidy
	cd examples && go mod tidy

deps-upgrade: bui-upgrade ## Upgrade Go and frontend dependencies
	go get -u -v ./...
	go get github.com/hybridgroup/yzma@main
	go mod tidy
	cd examples && go get -u -v ./...
	cd examples && go get github.com/hybridgroup/yzma@main
	cd examples && go mod tidy

build-deps-upgrade: deps-upgrade ## Upgrade dependencies and build Kronk
	./zarf/docker/kronk/upgrade-pins.sh

yzma-latest: ## Upgrade Yzma to the latest revision
	GOPROXY=direct go get github.com/hybridgroup/yzma@main
