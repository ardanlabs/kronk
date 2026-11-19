##@ Browser UI and server

# ==============================================================================
# Kronk BUI

BUI_DIR := cmd/server/api/frontends/bui

bui-install: ## Install browser UI dependencies
	cd $(BUI_DIR) && npm install

bui-run: kronk-docs ## Generate docs and start the browser UI dev server
	cd $(BUI_DIR) && npm run dev

bui-build: ## Build the browser UI
	cd $(BUI_DIR) && npm run build

bui-upgrade: ## Update browser UI dependencies and verify the build
	cd $(BUI_DIR) && npm update && npm run build

bui-upgrade-latest: ## Upgrade browser UI dependencies to latest versions
	cd $(BUI_DIR) && npx npm-check-updates -u && npm install

# ==============================================================================
# Kronk Server

kronk-build: kronk-docs bui-build ## Generate documentation and build the browser UI

kronk-docs: ## Generate documentation
	go run cmd/server/api/tooling/docs/*.go

kronk-server: ## Start the model server
	. .env 2>/dev/null || true && \
	export KRONK_POOL_MODEL_CONFIG_FILE=zarf/kms/model_config.yaml && \
	go run cmd/kronk/main.go server start | go run cmd/server/api/tooling/logfmt/main.go

kronk-server-moxie: bui-build ## Start the model server
	. .env 2>/dev/null || true && \
	export KRONK_POOL_MODEL_CONFIG_FILE=zarf/kms/model_config.yaml && \
	export KRONK_MOXIE_ENABLED=true && \
	go run cmd/kronk/main.go server start | go run cmd/server/api/tooling/logfmt/main.go

kronk-server-build: kronk-build ## Build assets and start the model server
	. .env 2>/dev/null || true && \
	export KRONK_POOL_MODEL_CONFIG_FILE=zarf/kms/model_config.yaml && \
	go run cmd/kronk/main.go server start | go run cmd/server/api/tooling/logfmt/main.go

kronk-server-llama-log: ## Start the server with llama.cpp logging
	. .env 2>/dev/null || true && \
	export KRONK_POOL_MODEL_CONFIG_FILE=zarf/kms/model_config.yaml && \
	go run cmd/kronk/main.go server start --llama-log=1 | go run cmd/server/api/tooling/logfmt/main.go

kronk-server-detach: kronk-build ## Build assets and start the server detached
	go run cmd/kronk/main.go server start --detach

kronk-server-logs: ## Follow server logs
	go run cmd/kronk/main.go server logs

kronk-server-stop: ## Stop the server
	go run cmd/kronk/main.go server stop

llama-ornith: ## Start llama-server with the configured Ornith model
	$(HOME)/.kronk/libraries/darwin/arm64/metal/llama-server \
		-m $(HOME)/.kronk/models/ornith-ai/Ornith-1.5-35B-A3B-GGUF/Ornith-1.5-35B-Q8_0.gguf \
		--alias ornith-ai/Ornith-1.5-35B-Q8_0/AGENT \
		--host 127.0.0.1 \
		--port 11435 \
		--no-cache-prompt \
		--ctx-size 262144 \
		--parallel 2 \
		--batch-size 4096 \
		--ubatch-size 4096 \
		--flash-attn auto \
		--swa-full \
		--cache-type-k f16 \
		--cache-type-v f16 \
		--temperature 0.6 \
		--top-k 20 \
		--top-p 1 \
		--min-p 0 \
		--repeat-last-n 64 \
		--repeat-penalty 1 \
		--dry-multiplier 0 \
		--jinja \
		--reasoning auto \
		--reasoning-format deepseek \
		--metrics
