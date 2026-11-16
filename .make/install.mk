##@ Installation

# ==============================================================================
# Setup

# Configure git to use project hooks so pre-commit runs for all developers.
setup: ## Set up the development environment
	git config core.hooksPath .githooks

# ==============================================================================
# Install

install-gotooling: ## Install Go development tools
	go install honnef.co/go/tools/cmd/staticcheck@latest
	go install golang.org/x/vuln/cmd/govulncheck@latest
	go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
	go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
	go install github.com/nix-community/gomod2nix@latest

install-tooling: ## Install development tooling
	brew list protobuf || brew install protobuf
	brew list grpcurl || brew install grpcurl
	brew list node || brew install node
	brew list rg || brew install rg
	brew list ffmpeg || brew install ffmpeg

# Install the kronk cli.
install-kronk: ## Install the Kronk CLI
	@echo ========== INSTALL KRONK ==========
	go install ./cmd/kronk
	@echo

# Use this to install or update llama.cpp, whisper.cpp, and
# stable-diffusion.cpp to the pinned version.
# Run the checkout CLI so another kronk earlier on PATH cannot select old pins.
install-libraries: install-kronk ## Install native inference libraries
	@echo "========== INSTALL LLAMA LIBRARIES (pinned) =========="
	go run ./cmd/kronk libs --local
	@echo
	@echo "========== INSTALL WHISPER LIBRARIES (pinned) =========="
	go run ./cmd/kronk bucky libs --local
	@echo
	@echo "========== INSTALL STABLE DIFFUSION LIBRARIES (pinned) =========="
	go run ./cmd/kronk malina libs --local
	@echo

install-test-gh-models: install-kronk ## Download the GitHub test fixtures
	./.github/scripts/pull-models.sh .github/test-models.txt

# Use this to install the test models.
install-test-models: install-kronk ## Download test models
	@echo ========== INSTALL KRONK MODELS ==========
	./.github/scripts/pull-models.sh .make/models-test.txt
	while read -r model; do kronk model pull --local "$$model" || exit 1; done < .make/models-speech.txt
	@echo
	@echo ========== INSTALL BUCKY MODELS ==========
	while read -r model; do kronk bucky model pull --local "$$model" || exit 1; done < .make/models-bucky.txt
	@echo

# Download published llama.cpp speech bundles and their auto-discovered decoders.
# Soprano and Pocket TTS still need compatible backbone/mmproj publications;
# the single-file GGUFs for other runtimes are not interchangeable with these.
install-speak-models: install-kronk ## Download published speech model bundles
	@echo ========== INSTALL SPEECH MODELS ==========
	while read -r model; do kronk model pull --local "$$model" || exit 1; done < .make/models-speech.txt
	@echo "Soprano and Pocket TTS are not installed: compatible backbone/mmproj bundles have not been verified."
	@echo "Downloading these models does not verify Kronk speech runtime or pool support."
	@echo

# Use the checkout CLI so an older kronk earlier on PATH cannot install
# libraries incompatible with the bindings used by the opt-in Malina tests.
install-test-malina: install-kronk ## Download Malina test fixtures
	@echo ========== INSTALL STABLE DIFFUSION LIBRARIES ==========
	go run ./cmd/kronk malina libs --local
	@echo
	@echo ========== INSTALL MALINA TEST MODELS ==========
	while read -r model; do go run ./cmd/kronk malina model pull --local "$$model" || exit 1; done < .make/models-malina.txt
	@echo

# Install the libraries and published fixtures for the opt-in decision suite.
# Keep models-decision.txt aligned with TestDecisionModels in sdk/kronk/model.
install-test-decision: install-kronk ## Download local decision test fixtures
	@echo ========== INSTALL DECISION LIBRARIES AND MODELS ==========
	unset KRONK_TEST_HOSTED KRONK_BASE_PATH KRONK_LIB_PATH KRONK_PROCESSOR KRONK_ARCH KRONK_OS && \
	kronk libs --local && \
	while read -r model; do kronk model pull --local "$$model" || exit 1; done < .make/models-decision.txt
	@echo "Decision2 is skipped until an upstream-compatible GGUF is published."
	@echo

# Use this to install models for the class.
install-class-models: install-kronk ## Download class models
	@echo ========== INSTALL MODELS ==========
	./.github/scripts/pull-models.sh .make/models-class.txt
	@echo

OPENWEBUI  := ghcr.io/open-webui/open-webui:v0.12.4
GRAFANA    := grafana/grafana:13.2.4
PROMETHEUS := prom/prometheus:v3.15.1
TEMPO      := grafana/tempo:3.1.1
LOKI       := grafana/loki:3.7.9
ALLOY      := grafana/alloy:v1.21.2
DOCLING    := quay.io/docling-project/docling-serve:v1.38.1
POSTGRES   := postgres:16
TEMPORAL   := temporalio/server:1.32.2
TEMPORAL_ADMIN := temporalio/admin-tools:1.32.2

# Keep these values in sync with cmd/server/foundation/tmprl/docker_test.go.
TMPRL_TEST_IMAGE := temporalio/temporal:1.9.1
TMPRL_TEST_CONTAINER := moxie-tmprl-test

# Install the docker images.
install-docker: ## Pull supporting Docker images
	docker pull $(OPENWEBUI) & \
	docker pull $(GRAFANA) & \
	docker pull $(PROMETHEUS) & \
	docker pull $(TEMPO) & \
	docker pull $(LOKI) & \
	docker pull $(ALLOY) & \
	docker pull $(DOCLING) & \
	docker pull $(POSTGRES) & \
	docker pull $(TEMPORAL) & \
	docker pull $(TEMPORAL_ADMIN) & \
	docker pull $(TMPRL_TEST_IMAGE) & \
	wait;
