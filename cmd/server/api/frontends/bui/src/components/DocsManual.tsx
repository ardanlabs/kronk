import { useState, useEffect } from 'react';
import { useLocation } from 'react-router-dom';

export default function DocsManual() {
  const [activeSection, setActiveSection] = useState('');
  const location = useLocation();

  useEffect(() => {
    if (location.hash) {
      const id = location.hash.slice(1);
      const scrollToElement = () => {
        const element = document.getElementById(id);
        const container = document.querySelector('.main-content');
        if (element && container) {
          const containerRect = container.getBoundingClientRect();
          const elementRect = element.getBoundingClientRect();
          const offset = elementRect.top - containerRect.top + container.scrollTop;
          container.scrollTo({ top: offset - 20, behavior: 'smooth' });
        }
      };
      requestAnimationFrame(scrollToElement);
    }
  }, [location.key]);

  useEffect(() => {
    const container = document.querySelector('.main-content');
    if (!container) return;

    const handleScroll = () => {
      const sections = document.querySelectorAll('.manual-content h2, .manual-content h3');
      let current = '';
      sections.forEach((section) => {
        const rect = section.getBoundingClientRect();
        if (rect.top <= 100) {
          current = section.id;
        }
      });
      setActiveSection(current);
    };

    container.addEventListener('scroll', handleScroll);
    return () => container.removeEventListener('scroll', handleScroll);
  }, []);

  useEffect(() => {
    if (activeSection) {
      const activeLink = document.querySelector('.doc-sidebar a[href="#' + activeSection + '"]');
      if (activeLink) {
        const sidebar = document.querySelector('.doc-sidebar');
        if (sidebar) {
          const sidebarRect = sidebar.getBoundingClientRect();
          const linkRect = activeLink.getBoundingClientRect();
          const offset = linkRect.top - sidebarRect.top + sidebar.scrollTop - 20;
          sidebar.scrollTo({ top: offset, behavior: 'smooth' });
        }
      }
    }
  }, [activeSection]);

  return (
    <div>
      <div className="page-header">
        <h2>Kronk Manual</h2>
        <p>Complete documentation for the Kronk Model Server</p>
      </div>

      <div className="doc-layout">
        <div className="doc-content manual-content">
          <h2 id="chapter-1-introduction">Chapter 1: Introduction</h2>
          <h3 id="11-what-is-kronk">1.1 What Is Kronk</h3>
          <p>Kronk is a Go SDK and model server for running open-source models on your own hardware. You can generate text and speech, ask questions about images, create embeddings, rerank search results, and evaluate structured decisions. <strong>Bucky</strong> transcribes speech and translates spoken audio into English. <strong>Malina</strong> offers experimental image generation and editing.</p>
          <p>You can run models without Python or a CGO build toolchain. Kronk can download the native libraries required for inference on supported platforms.</p>
          <h3 id="12-sdk-or-model-server">1.2 SDK or Model Server</h3>
          <p>You can run models directly in a Go application or share them with clients over HTTP. Some SDK operations are unavailable over HTTP.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Use the SDK when you need...</th>
                <th>Use the Model Server when you need...</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Inference inside a Go process</td>
                <td>HTTP APIs for one or more clients</td>
              </tr>
              <tr>
                <td>Direct control over model loading and lifetime</td>
                <td>OpenAI-compatible APIs and an Anthropic-compatible Messages API</td>
              </tr>
              <tr>
                <td>No separate server process</td>
                <td>A browser interface for managing and testing models</td>
              </tr>
              <tr>
                <td>Application-specific caching and concurrency</td>
                <td>Authentication, authorization, and rate limiting</td>
              </tr>
            </tbody>
          </table>
          <p>Standalone SDK examples are available in the <a href="https://github.com/ardanlabs/kronk/tree/main/examples"><code>examples</code></a> directory.</p>
          <h3 id="13-capabilities">1.3 Capabilities</h3>
          <p><strong>Inference</strong></p>
          <ul>
            <li><strong>Text generation</strong> — chat completions and responses, including streaming, reasoning, and tool calls.</li>
            <li><strong>Vision</strong> — image understanding with compatible multimodal models.</li>
            <li><strong>Audio transcription</strong> — convert speech to text with Bucky. See <a href="https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription">Chapter 18: Bucky</a>.</li>
            <li><strong>Speech generation</strong> — convert text to speech with Chatterbox Turbo, Qwen3-TTS 1.7B Base, Kokoro, or TinyVoca. The Go SDK returns a complete WAV. <code>POST /v1/audio/speech</code> defaults to WAV and also supports PCM. MP3, Opus, AAC, and FLAC require FFmpeg on the server. Both interfaces return the complete audio after synthesis finishes. See <a href="https://www.kronkai.com/manual#119-text-to-speech">Chapter 11 §11.9</a> for models and voice options.</li>
            <li><strong>Image generation and editing</strong> — generate images from text or edit an existing image with Malina. See <a href="https://www.kronkai.com/manual#chapter-19-malina-image-generation">Chapter 19: Malina</a> for server capabilities and additional SDK-only operations.</li>
            <li><strong>Embeddings and reranking</strong> — vector generation and document relevance scoring for search and retrieval systems.</li>
            <li><strong>Structured decisions</strong> — evaluate choice, score, and calibrated yes/no questions against shared application state with supported decision models.</li>
          </ul>
          <p><strong>Performance</strong></p>
          <ul>
            <li><strong>Concurrent processing</strong> — serve multiple requests against a loaded model within configured concurrency and memory limits.</li>
            <li><strong>Message caching</strong> — reuse computed prompt prefixes instead of evaluating them again for every request.</li>
            <li><strong>Extended context</strong> — configure YaRN context extension for compatible models.</li>
            <li><strong>Model pooling</strong> — retain loaded models within per-backend count limits and shared RAM/VRAM budgets, evicting idle models when space is needed. Optional time-to-live expiration can also unload idle models; it is disabled by default.</li>
          </ul>
          <p><strong>Operation</strong></p>
          <ul>
            <li><strong>Model catalog</strong> — discover, download, and configure a curated set of models through the CLI or Browser UI (BUI).</li>
            <li><strong>Client APIs</strong> — use OpenAI-compatible endpoints, the Anthropic-compatible Messages endpoint, or integrations such as OpenWebUI and OpenCode.</li>
            <li><strong>Security</strong> — protect endpoints with JWT authentication, scoped authorization, and rate limits.</li>
            <li><strong>Observability</strong> — collect traces and Prometheus metrics for external observability systems.</li>
          </ul>
          <p>Kronk stores its managed files under <code>~/.kronk/</code> by default. The location is configurable; the official containers use <code>/kronk</code> so the directory can be mounted as persistent storage.</p>
          <p>Hardware support differs by operating system, architecture, inference engine, and release artifact. Kronk can use CPU inference and GPU backends such as Metal, CUDA, Vulkan, and ROCm where a compatible library bundle is available. See <a href="https://www.kronkai.com/manual#chapter-2-installation-quick-start">Chapter 2: Installation &amp; Quick Start</a> for the currently distributed native and container options.</p>
          <p>Memory requirements depend on more than model parameter count. Quantization, context size, KV cache type, batch size, concurrency, and multimodal projections all affect RAM and VRAM use. See <a href="https://www.kronkai.com/manual#chapter-3-model-configuration">Chapter 3: Model Configuration</a> before selecting a large model or context window.</p>
          <h3 id="14-how-kronk-operates">1.4 How Kronk Operates</h3>
          <p>Models run on the machine hosting your Go application or the model server. The model you choose determines which operations you can perform.</p>
          <pre className="code-block"><code className="language-text">{`     Go application             HTTP clients and BUI
            │                            │
            ▼                            ▼
      Embedded SDK                  Model server
            │                            │
            └─────────────┬──────────────┘
                          ▼
                   Local inference
             Text, vision, and decisions
              Embeddings and reranking
         Transcription and speech generation
             Image generation and editing`}</code></pre>
          <p>With the SDK, your application decides when to load and unload models. With the server, clients request a model by name. The server checks available memory before loading a model and can keep it loaded for later requests. When a model reaches its concurrency limit, additional requests can wait for capacity.</p>
          <p>For conversational generation, Incremental Message Caching (IMC) can avoid reprocessing a compatible prompt prefix from an earlier request. Chat-completion clients still send the complete conversation; caching does not replace conversation history management. An inactive conversation does not hold an execution slot, but its cached state still consumes storage. Changes to messages, tools, templates, or media can reduce or prevent reuse. See <a href="https://www.kronkai.com/manual#chapter-4-batch-processing">Chapter 4</a> for concurrency and request handling, and <a href="https://www.kronkai.com/manual#chapter-5-message-caching">Chapter 5</a> for cache behavior and limitations.</p>
          <h3 id="15-where-to-go-next">1.5 Where to Go Next</h3>
          <ul>
            <li><strong>Install Kronk and run your first model:</strong> <a href="https://www.kronkai.com/manual#chapter-2-installation-quick-start">Chapter 2: Installation &amp; Quick Start</a></li>
            <li><strong>Choose memory, context, and GPU settings:</strong> <a href="https://www.kronkai.com/manual#chapter-3-model-configuration">Chapter 3: Model Configuration</a></li>
            <li><strong>Connect an editor, agent, or other client:</strong> <a href="https://www.kronkai.com/manual#chapter-14-client-integration">Chapter 14: Client Integration</a></li>
            <li><strong>Run speech-to-text models:</strong> <a href="https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription">Chapter 18: Bucky</a></li>
            <li><strong>Generate or edit images:</strong> <a href="https://www.kronkai.com/manual#chapter-19-malina-image-generation">Chapter 19: Malina</a></li>
          </ul>
          <hr />
          <h2 id="chapter-2-installation-quick-start">Chapter 2: Installation &amp; Quick Start</h2>
          <h3 id="21-native-quick-start">2.1 Native Quick Start</h3>
          <p>This path installs Kronk on the host, downloads a starter model, and starts the model server. The first run requires an internet connection for native libraries and model files. These examples assume the default server settings; an existing installation keeps its saved configuration.</p>
          <p><strong>1. Install the CLI with Homebrew (macOS or Linux)</strong></p>
          <pre className="code-block"><code className="language-shell">{`brew install ardanlabs/kronk/kronk`}</code></pre>
          <p>The fully qualified formula name adds the tap and trusts only the Kronk formula. Do not run <code>brew trust ardanlabs/kronk</code> unless you intend to trust every current and future formula, cask, and external command published by the tap.</p>
          <p>Other installation methods are listed in <a href="#22-choose-an-installation-method">Section 2.2</a>.</p>
          <p><strong>2. Install the native inference libraries</strong></p>
          <pre className="code-block"><code className="language-shell">{`kronk libs --local`}</code></pre>
          <p><code>--local</code> runs this operation on the current machine without a server. Library, model, and catalog commands that support this flag otherwise use a running server by default.</p>
          <p>Kronk selects a library bundle for your operating system, architecture, and detected hardware. If GPU detection is inconclusive or a library fails to load, Kronk may not switch to CPU. See <a href="#24-libraries">Section 2.4</a> to select CPU explicitly.</p>
          <p><strong>3. Download a starter model</strong></p>
          <pre className="code-block"><code className="language-shell">{`kronk model pull mradermacher/Qwopus3.5-4B-Coder.Q8_0 --local`}</code></pre>
          <p>This coding model requires about 5.3 GB of disk space, including its multimodal projection. On memory-constrained or CPU-only systems, start with the smaller <code>unsloth/Qwen3-0.6B-Q8_0</code> instead, using that ID in both the pull command and the API examples below. Disk size is not the model's runtime memory requirement. For CPU-only inference, <a href="#24-libraries">configure CPU placement</a> for that model before starting the server. A smaller model still defaults to GPU placement.</p>
          <p><strong>4. Start the server in the background</strong></p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --api-host=127.0.0.1:11435 -d`}</code></pre>
          <p>The explicit host keeps this unauthenticated quick-start server reachable only from the local machine. The API listens on <code>http://localhost:11435</code>. The Browser UI (BUI) is enabled by default at <code>http://localhost:11435/admin/</code>.</p>
          <p>The command can return while Kronk is still starting. Check the API before opening the BUI:</p>
          <pre className="code-block"><code className="language-shell">{`curl --fail --show-error http://127.0.0.1:11435/v1/liveness`}</code></pre>
          <p>Wait for a response containing <code>"status":"up"</code>. If the connection fails, retry after a few seconds. If it keeps failing, check <a href="#26-running-the-server">the server logs</a>.</p>
          <p><strong>5. Try the model</strong></p>
          <p>Open <code>http://localhost:11435/admin/</code>, select <strong>Apps → Chat</strong>, and choose the downloaded model. The first request takes longer because Kronk must load the model into memory.</p>
          <p>You can also call the API directly:</p>
          <pre className="code-block"><code className="language-shell">{`curl http://localhost:11435/v1/chat/completions \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "mradermacher/Qwopus3.5-4B-Coder.Q8_0",
    "messages": [{"role": "user", "content": "Write a Go function that reverses a string."}],
    "max_tokens": 256
  }'`}</code></pre>
          <p>Stop the background server with:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server stop`}</code></pre>
          <h3 id="22-choose-an-installation-method">2.2 Choose an Installation Method</h3>
          <p>The CLI can run before you install inference libraries or download a model. To generate a response, Kronk needs compatible libraries, the model files on disk, and enough memory to load the model. The server normally installs missing libraries at startup and loads a requested model on first use.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Method</th>
                <th>Platforms</th>
                <th>Prerequisite</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Homebrew</td>
                <td>macOS and Linux</td>
                <td>Homebrew</td>
              </tr>
              <tr>
                <td>DEB / RPM package</td>
                <td>Linux amd64 and arm64</td>
                <td>apt or dnf; systemd for the optional user service</td>
              </tr>
              <tr>
                <td>Release archive</td>
                <td>Supported release platforms</td>
                <td>None beyond the host OS</td>
              </tr>
              <tr>
                <td><code>go install</code></td>
                <td>Platforms supported by the Go toolchain and Kronk libraries</td>
                <td>Go 1.27.0 or later for this release</td>
              </tr>
              <tr>
                <td>Container</td>
                <td>Any host supported by the selected Linux image</td>
                <td>Docker or another OCI runtime</td>
              </tr>
              <tr>
                <td>Kubernetes / Helm</td>
                <td>Linux nodes supported by the selected image</td>
                <td>Helm, kubectl, a cluster, and a suitable StorageClass</td>
              </tr>
            </tbody>
          </table>
          <p>Regardless of installation method, model downloads require enough disk space, and inference requires enough RAM or VRAM for the selected model and configuration. Quantization, context size, KV cache type, and concurrency all affect memory use; parameter count alone is not a reliable requirement. See <a href="https://www.kronkai.com/manual#chapter-3-model-configuration">Chapter 3: Model Configuration</a>.</p>
          <h4 id="homebrew">Homebrew</h4>
          <pre className="code-block"><code className="language-shell">{`brew install ardanlabs/kronk/kronk`}</code></pre>
          <p>Homebrew automatically adds the tap and records trust for this formula. This is narrower than <code>brew trust ardanlabs/kronk</code>, which trusts every current and future item in the tap.</p>
          <p>Upgrade an existing installation with:</p>
          <pre className="code-block"><code className="language-shell">{`brew upgrade ardanlabs/kronk/kronk`}</code></pre>
          <h4 id="linux-deb-rpm-packages">Linux DEB / RPM Packages</h4>
          <p>Download the <code>.deb</code> or <code>.rpm</code> for your architecture from the <a href="https://github.com/ardanlabs/kronk/releases">Kronk releases page</a>. DEB filenames use <code>amd64</code> or <code>arm64</code>; RPM filenames use <code>x86_64</code> or <code>aarch64</code>. Install the downloaded file with your distribution's package manager, replacing <code>&lt;file&gt;</code> with its filename:</p>
          <pre className="code-block"><code className="language-shell">{`# Debian / Ubuntu
sudo apt install ./<file>.deb

# Fedora / RHEL-compatible distributions
sudo dnf install ./<file>.rpm`}</code></pre>
          <p>Packages install <code>/usr/bin/kronk</code> and declare host runtime dependencies. Native inference libraries are downloaded separately by <code>kronk libs --local</code> or during normal server startup; the first download requires internet access. GPU drivers and backend-specific runtimes must already be installed on the host. <code>ffmpeg</code> is a recommended dependency for audio formats that need transcoding; its availability depends on your distribution's enabled repositories. There is no Kronk apt or yum repository, so download each new release package explicitly.</p>
          <p>Package installation does not create an account, register a service, or start the server. To opt into the existing systemd <strong>user service</strong>, run as your normal user, <strong>without sudo</strong>:</p>
          <pre className="code-block"><code className="language-shell">{`kronk systemd install --boot
kronk systemd start
curl --fail http://127.0.0.1:11435/v1/liveness`}</code></pre>
          <p><code>--boot</code> enables user lingering so the service starts before login and continues after logout; this may require authorization. Installation requires an available systemd user manager. Omit <code>--boot</code> for startup at login only. Stop any manually started Kronk server before starting the service. No system-wide <code>kronk.service</code> is installed; <code>sudo systemctl enable --now kronk</code> is not this installation method.</p>
          <p>The service reuses your models, libraries, and keys under <code>~/.kronk</code> by default, and reads optional settings from <code>~/.config/kronk/kronk.env</code>. Existing base-path and XDG overrides still apply. See <a href="https://www.kronkai.com/manual#88-running-as-a-systemd-service">Chapter 8 §8.8</a> for configuration and security settings before exposing the server remotely.</p>
          <p>To upgrade, install the newer package with the same apt or dnf command, then run <code>kronk systemd restart</code> as each user running the service. The stable executable path means re-registering the service is not required. Packages do not restart user services automatically or replace user configuration.</p>
          <p>Before removing the package, each user who installed a service should run:</p>
          <pre className="code-block"><code className="language-shell">{`kronk systemd uninstall`}</code></pre>
          <p>Then remove the binary with <code>sudo apt remove kronk</code> or <code>sudo dnf remove kronk</code>. Models, libraries, keys, user configuration, and lingering are preserved. Package removal does not stop or unregister user services on users' behalf.</p>
          <h4 id="release-archive">Release archive</h4>
          <p>Download the archive for your operating system and architecture from the <a href="https://github.com/ardanlabs/kronk/releases">Kronk releases page</a>, extract the <code>kronk</code> executable, and place it on your <code>PATH</code>.</p>
          <h4 id="go-toolchain">Go toolchain</h4>
          <pre className="code-block"><code className="language-shell">{`go install github.com/ardanlabs/kronk/cmd/kronk@latest`}</code></pre>
          <p>Ensure the Go binary directory (normally <code>$(go env GOPATH)/bin</code>) is on your <code>PATH</code>.</p>
          <h4 id="confirm-the-cli-is-installed">Confirm the CLI is installed</h4>
          <pre className="code-block"><code className="language-shell">{`kronk --version
kronk --help`}</code></pre>
          <p>Use <code>kronk &lt;command&gt; --help</code> for the current command and flag reference rather than relying on copied CLI output.</p>
          <h3 id="23-container-quick-start">2.3 Container Quick Start</h3>
          <p>Release images are published to GHCR and Docker Hub. Each image contains the Kronk executable, BUI, ffmpeg, and native llama.cpp and whisper.cpp libraries. Linux amd64 images also include stable-diffusion.cpp libraries for Malina; arm64 images do not. The tag identifies the llama.cpp backend, not a guarantee that every inference engine uses that backend: ROCm images use Vulkan for transcription, and CUDA images provide Vulkan or CPU for image generation.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Tag</th>
                <th>Intended hardware</th>
                <th>Published platforms</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>latest</code> or <code>latest-cpu</code></td>
                <td>CPU inference</td>
                <td><code>linux/amd64</code>, <code>linux/arm64</code></td>
              </tr>
              <tr>
                <td><code>latest-cuda</code></td>
                <td>NVIDIA GPU</td>
                <td><code>linux/amd64</code>, <code>linux/arm64</code></td>
              </tr>
              <tr>
                <td><code>latest-vulkan</code></td>
                <td>AMD, NVIDIA, or Intel through Vulkan</td>
                <td><code>linux/amd64</code>, <code>linux/arm64</code></td>
              </tr>
              <tr>
                <td><code>latest-all</code></td>
                <td>CPU, CUDA and Vulkan</td>
                <td><code>linux/amd64</code>, <code>linux/arm64</code></td>
              </tr>
            </tbody>
          </table>
          <p>ROCm builds are paused because llama.cpp b13753 lacks an Ubuntu ROCm bundle. The <code>latest-rocm</code> tag may still point to an older release. Use <code>latest-vulkan</code> for AMD GPUs until ROCm builds resume.</p>
          <p>Versioned tags use the form <code>vX.Y.Z-&lt;variant&gt;</code>. Pin a versioned tag for a reproducible deployment; <code>latest-*</code> tags move when a release is published.</p>
          <p><strong>Local CPU container</strong></p>
          <p>This command binds the service only to the local machine and persists all state in a named volume:</p>
          <pre className="code-block"><code className="language-shell">{`docker run -d \\
  --name kronk \\
  --restart unless-stopped \\
  -e KRONK_PROCESSOR=cpu \\
  -p 127.0.0.1:11435:11435 \\
  -v kronk-data:/kronk \\
  ghcr.io/ardanlabs/kronk:latest`}</code></pre>
          <p>Open <code>http://localhost:11435/admin/</code> and download a model from the catalog. Set <code>ngpu-layers: -1</code> for that model in <code>/kronk/models/model_config.yaml</code> as shown in <a href="#24-libraries">Section 2.4</a>. Run <code>docker restart kronk</code>, then use <strong>Apps → Chat</strong> to test it.</p>
          <p><strong>NVIDIA container</strong></p>
          <p>Install the <a href="https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html">NVIDIA Container Toolkit</a>, then add GPU access and use the CUDA image:</p>
          <pre className="code-block"><code className="language-shell">{`docker run -d \\
  --name kronk \\
  --restart unless-stopped \\
  --runtime=nvidia --gpus all \\
  -p 127.0.0.1:11435:11435 \\
  -v kronk-data:/kronk \\
  ghcr.io/ardanlabs/kronk:latest-cuda`}</code></pre>
          <p><strong>AMD ROCm container (older Linux amd64 images only)</strong></p>
          <p>The host needs a ROCm-compatible GPU and kernel driver, with <code>/dev/kfd</code> and <code>/dev/dri</code> available. Pass the host's numeric device-group IDs so the container's non-root user can access the GPU:</p>
          <pre className="code-block"><code className="language-shell">{`docker run -d \\
  --name kronk \\
  --restart unless-stopped \\
  --device=/dev/kfd --device=/dev/dri \\
  --group-add "$(getent group video | cut -d: -f3)" \\
  --group-add "$(getent group render | cut -d: -f3)" \\
  --security-opt seccomp=unconfined \\
  -p 127.0.0.1:11435:11435 \\
  -v kronk-data:/kronk \\
  ghcr.io/ardanlabs/kronk:latest-rocm`}</code></pre>
          <p>This ROCm example disables Docker's default seccomp filter; apply your deployment's security policy before using it on shared infrastructure.</p>
          <p><strong>Vulkan container (AMD or Intel on Linux)</strong></p>
          <p>Use a compatible host kernel driver and expose the GPU render devices:</p>
          <pre className="code-block"><code className="language-shell">{`docker run -d \\
  --name kronk \\
  --restart unless-stopped \\
  --device=/dev/dri \\
  --group-add "$(getent group video | cut -d: -f3)" \\
  --group-add "$(getent group render | cut -d: -f3)" \\
  -p 127.0.0.1:11435:11435 \\
  -v kronk-data:/kronk \\
  ghcr.io/ardanlabs/kronk:latest-vulkan`}</code></pre>
          <p>For both examples, check <code>getent group video</code> and <code>getent group render</code> first. If your distribution uses different device groups, substitute the numeric GIDs that own the GPU devices on your host. These examples expose all devices under <code>/dev/dri</code>; expose individual render nodes instead when you need to restrict device access.</p>
          <p><strong>Vulkan container (NVIDIA on Linux)</strong></p>
          <p>Use the NVIDIA Container Toolkit and request graphics capabilities in addition to compute and utility access:</p>
          <pre className="code-block"><code className="language-shell">{`docker run -d \\
  --name kronk \\
  --restart unless-stopped \\
  --runtime=nvidia --gpus all \\
  -e NVIDIA_DRIVER_CAPABILITIES=compute,utility,graphics \\
  -p 127.0.0.1:11435:11435 \\
  -v kronk-data:/kronk \\
  ghcr.io/ardanlabs/kronk:latest-vulkan`}</code></pre>
          <p>Run only one of these examples at a time: they reuse the same container name and port. Stop and remove an existing container before switching backends; keep <code>kronk-data</code>. For production authentication, resource limits, and a local Jetson build, see <a href="https://www.kronkai.com/manual#87-container-operations">8.7 Container Operations</a>.</p>
          <p><strong>Docker Compose</strong></p>
          <p>The repository includes Compose files in <a href="https://github.com/ardanlabs/kronk/tree/main/zarf/docker/kronk"><code>zarf/docker/kronk</code></a> that store state in <code>~/.kronk/docker/kronk</code> on the host. The default file selects CPU inference and publishes the API (<code>11435</code>) and debug server (<code>11445</code>, including metrics and profiling) on localhost. Remove a <code>kronk</code> container started with <code>docker run</code> first; its models are kept in the old named volume. Copy its data to <code>~/.kronk/docker/kronk</code> before starting Compose if you want to reuse it; Compose does not migrate existing data automatically:</p>
          <pre className="code-block"><code className="language-shell">{`docker rm -f kronk
git clone --depth 1 https://github.com/ardanlabs/kronk.git
cd kronk/zarf/docker/kronk
docker compose up -d`}</code></pre>
          <p>Each backend has its own self-contained file. For a GPU, use the matching one instead of <code>compose.yaml</code>:</p>
          <pre className="code-block"><code className="language-shell">{`docker compose -f compose.cuda.yaml up -d     # NVIDIA, needs the NVIDIA Container Toolkit
docker compose -f compose.rocm.yaml up -d     # AMD with ROCm, needs /dev/kfd and /dev/dri
docker compose -f compose.vulkan.yaml up -d   # AMD or Intel with Vulkan, needs /dev/dri`}</code></pre>
          <p>To use the <code>latest-all</code> image, set the GPU file's image to <code>ghcr.io/ardanlabs/kronk:latest-all</code> and keep its device access settings. The GPU Compose files leave processor selection automatic. To require a specific llama.cpp backend, add <code>KRONK_PROCESSOR=cuda</code>, <code>KRONK_PROCESSOR=rocm</code>, or <code>KRONK_PROCESSOR=vulkan</code> to the service's <code>environment</code> list.</p>
          <p>Settings, server options such as authentication, GPU details, and upgrades are covered in <a href="https://www.kronkai.com/manual#87-container-operations">8.7 Container Operations</a>.</p>
          <p>The container runs as UID/GID <code>10001</code>. A named volume needs no preparation. If you use a host directory such as <code>/srv/kronk</code>, make it writable by that user before starting the container:</p>
          <pre className="code-block"><code className="language-shell">{`sudo mkdir -p /srv/kronk
sudo chown -R 10001:10001 /srv/kronk`}</code></pre>
          <p>For pinned releases, updates, and remote operation, see <a href="https://www.kronkai.com/manual#87-container-operations">Chapter 8: Model Server</a>.</p>
          <p><strong>Kubernetes with Helm</strong></p>
          <p>From a repository checkout, with your intended Kubernetes context selected:</p>
          <pre className="code-block"><code className="language-shell">{`helm upgrade --install kronk zarf/helm/kronk -n kronk --create-namespace \\
  -f zarf/helm/kronk/examples/cpu.yaml --wait --timeout 20m`}</code></pre>
          <p>This installs one StatefulSet replica, a retained <code>50Gi</code> RWO data claim, and the small <code>unsloth/Qwen3-0.6B-Q8_0</code> starter model. A default StorageClass is required unless you select another class or an existing claim. Unlike the local container quick start, the chart defaults to authenticated access and disables the BUI. See <a href="https://www.kronkai.com/manual#810-kubernetes-with-helm">8.10 Kubernetes with Helm</a> for installation and essential operating warnings, and the <a href="https://github.com/ardanlabs/kronk/blob/main/zarf/helm/kronk/README.md">chart README</a> for configuration, the first chat request, and troubleshooting. Installation is from the local chart only. GPU examples require validation on real nodes with compatible drivers and runtimes.</p>
          <h3 id="24-libraries">2.4 Libraries</h3>
          <p>Kronk needs a native llama.cpp library bundle before it can run GGUF models. By default, the server checks the selected bundle during startup and installs it when needed. To install it explicitly before starting the server, run:</p>
          <pre className="code-block"><code className="language-shell">{`kronk libs --local`}</code></pre>
          <p>The server also installs and initializes Bucky and Malina libraries by default where supported. For a server that does not need transcription or image generation, <code>--media-backends-enabled=false</code> skips those backend downloads and initialization. This does not disable vision or audio input supported by a llama.cpp model.</p>
          <h4 id="selecting-a-library-bundle">Selecting a library bundle</h4>
          <p>The default location is:</p>
          <pre className="code-block"><code className="language-text">{`~/.kronk/libraries/<os>/<arch>/<processor>/`}</code></pre>
          <p>Examples include <code>darwin/arm64/metal</code> and <code>linux/amd64/cuda</code>. You can install several bundles side by side. Installing one does not make it the default.</p>
          <p>The llama.cpp b13753 release has no Linux ROCm bundle. For AMD GPUs on Linux amd64, set <code>KRONK_PROCESSOR=vulkan</code> for installation and startup or use the <code>latest-vulkan</code> container. Windows amd64 still has a ROCm bundle.</p>
          <p>On macOS, llama.cpp b13753 provides CPU and Metal bundles for Apple Silicon only. On an Intel Mac, use the CLI with a remote Kronk server or supply a compatible local build as described below.</p>
          <p>Automatic selection favors a supported accelerator. CUDA 13 requires compute capability 7.5 or newer on every visible NVIDIA GPU. If any GPU is too old or <code>CUDA_VISIBLE_DEVICES</code> hides them all, Kronk prefers a supported ROCm or Vulkan runtime and otherwise selects CPU. If detection is inconclusive, Kronk retains CUDA.</p>
          <p>If the preferred accelerator bundle reports no device, the server can switch to another installed bundle of the same llama.cpp version that reports a working accelerator. It does not download alternatives or guarantee CPU fallback. Check the startup logs for the preferred and selected processors and the reason for the selection.</p>
          <p><code>KRONK_ARCH</code> and <code>KRONK_OS</code> select the bundle's target architecture and operating system. Set <code>KRONK_PROCESSOR</code> when automatic backend selection is not appropriate, such as deliberately running CPU inference on a GPU host. An explicit processor or library path disables the server's automatic runtime substitution; setting only the architecture or operating system does not.</p>
          <p>List the supported and installed bundles without a running server:</p>
          <pre className="code-block"><code className="language-shell">{`kronk libs --local --list-combinations
kronk libs --local --list-installs`}</code></pre>
          <p>For CPU-only inference, select both the library and the model placement. <code>KRONK_PROCESSOR=cpu</code> selects the CPU library. It does not change the default GPU placement for language models. Set <code>ngpu-layers: -1</code> for each model you want to run on the CPU in <code>~/.kronk/models/model_config.yaml</code>.</p>
          <p>For example, use this minimal file for the smaller quick-start model. If you already have a file, merge the setting into its existing <code>models:</code> section:</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  unsloth/Qwen3-0.6B-Q8_0:
    ngpu-layers: -1`}</code></pre>
          <p>For a local install, select the CPU library for both commands. Setting the variable for one command does not persist it:</p>
          <pre className="code-block"><code className="language-shell">{`KRONK_PROCESSOR=cpu kronk libs --local
KRONK_PROCESSOR=cpu kronk server start --api-host=127.0.0.1:11435`}</code></pre>
          <p>Use <code>KRONK_LIB_PATH</code> or <code>--lib-path</code> to select a specific llama.cpp library directory. Restart the server after changing the processor or library path.</p>
          <p>Kronk treats a non-empty directory without <code>version.json</code> as a read-only, user-managed build. Default startup checks fail because the installation metadata is missing. For a trusted build you have verified yourself, start the server with both automatic downloads and managed verification disabled:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --lib-path=/path/to/llama-libraries \\
  --lib-download-enabled=false --lib-verify-enabled=false`}</code></pre>
          <p><strong>Disabling verification also affects Bucky and Malina.</strong> You are responsible for verifying the libraries and replacing your custom build with a compatible version when you upgrade Kronk.</p>
          <p>Linux CUDA bundles depend on CUDA runtime libraries supplied by the host. A working <code>nvidia-smi</code> confirms the driver but not necessarily the CUDA runtime. If the CUDA backend does not load, inspect <code>libggml-cuda.so</code> with <code>ldd</code> and install the runtime packages appropriate for the CUDA version used by the current bundle. The CUDA container image already includes its matching runtime.</p>
          <h4 id="versions-and-upgrades">Versions and upgrades</h4>
          <p>On a fresh installation, the normal command installs the llama.cpp build pinned for the installed Kronk release and verifies the download against its pinned release manifest. A newer installed build is retained rather than automatically downgraded; use <code>--version</code> to select a particular release. Once verification metadata is cached, subsequent verification can run offline. Older installations without that metadata need an online verification first.</p>
          <p>Prefer the pinned build. <code>--upgrade</code> opts into the latest published llama.cpp build, which may be incompatible with the installed Kronk release:</p>
          <pre className="code-block"><code className="language-shell">{`kronk libs --local --upgrade`}</code></pre>
          <p>Use <code>kronk libs --help</code> for explicit version selection, cross-platform bundle installation, and removal. The compatibility matrix is kept in the repository <a href="https://github.com/ardanlabs/kronk#project-status">README</a>. Native backend environment settings and their restart requirements are covered in <a href="https://www.kronkai.com/manual#native-backend-environment-settings">Chapter 3</a>.</p>
          <p>The 1.33.6 release candidate pins llama.cpp b13753. The b13695 bundle from Kronk 1.33.5 is incompatible with these bindings and can crash during model loading. Stop the server, install the matching bundle with the new CLI while online, then restart the server:</p>
          <pre className="code-block"><code className="language-shell">{`kronk libs --local \\
  --version=b13753@sha256:5a3c2cb1976e8eaf74b970054c8dced6de88241a9e07d2b9d14fbebec4cf18a9`}</code></pre>
          <p>Remove any conflicting <code>KRONK_LIB_VERSION</code> or automatic upgrade setting before restarting. For other Kronk releases, use their matching native version.</p>
          <h5>Remote GPUs with RPC</h5>
          <p>If you use remote GPUs through llama.cpp RPC, upgrade the remote RPC servers alongside Kronk's native runtime. b13753 uses RPC protocol 12 and cannot connect to protocol 11 servers. Use b13753 on both ends. This does not change Kronk's HTTP API or affect inference using only local CPUs/GPUs.</p>
          <p>Check that your local bundle includes the RPC backend and the remote host has the RPC server. Availability varies by build. On Linux, check dependencies with <code>ldd /path/to/libggml-rpc.so</code>. On Debian/Ubuntu, install <code>libgomp1</code> for OpenMP. RDMA builds also require <code>libibverbs1</code>, <code>librdmacm1</code>, and compatible hardware, drivers, and networking. TCP-only builds do not need the RDMA packages.</p>
          <h4 id="openvino-preview-bundles">OpenVINO preview bundles</h4>
          <p>OpenVINO targets Intel CPUs, GPUs, and NPUs on Linux amd64 and Windows amd64. For AMD GPUs use ROCm or Vulkan. For NVIDIA GPUs use CUDA.</p>
          <p>Linux hosts need the OpenMP runtime (<code>libgomp1</code> on Debian/Ubuntu). Windows hosts need the Microsoft Visual C++ 2015–2022 x64 Redistributable. The bundles include the OpenVINO 2026.5.1 runtime. Install Intel GPU or NPU drivers separately and give the account running Kronk access to the device.</p>
          <p>Kronk never selects OpenVINO automatically. Set these environment variables before starting Kronk and restart after changing them:</p>
          <ul>
            <li><code>KRONK_PROCESSOR=openvino</code> selects the OpenVINO llama.cpp bundle.</li>
            <li><code>GGML_OPENVINO_DEVICE=CPU|GPU|GPU.&lt;index&gt;|NPU</code> selects the device used by OpenVINO. The default is <code>CPU</code>. Requesting an unavailable device reports an error listing the available devices. OpenVINO does not silently switch to CPU.</li>
          </ul>
          <p>To install the pinned bundle and start Kronk on an Intel GPU on Linux:</p>
          <pre className="code-block"><code className="language-shell">{`export KRONK_PROCESSOR=openvino
kronk libs --local
GGML_OPENVINO_DEVICE=GPU kronk server start`}</code></pre>
          <p>On Windows (PowerShell):</p>
          <pre className="code-block"><code className="language-powershell">{`$env:KRONK_PROCESSOR = "openvino"
kronk libs --local
$env:GGML_OPENVINO_DEVICE = "GPU"
kronk server start`}</code></pre>
          <p>Check the startup logs, then send a <a href="#27-verify-the-installation">chat request</a> with the model and settings you plan to use. The first request can take longer while OpenVINO compiles the model. Listing a device alone does not establish that a particular model runs on it. Compare performance with <code>KRONK_PROCESSOR=cpu</code> before choosing OpenVINO for CPU inference.</p>
          <h5>Memory and disk space</h5>
          <p>Keep loaded GGUF files available and unchanged until you unload the model. On Linux and Windows GPUs, OpenVINO can release host memory and later read the files again. Set <code>GGML_OPENVINO_RELEASE_WEIGHTS=0</code> to retain those weights in RAM.</p>
          <p>On Linux and Windows, <code>GGML_OPENVINO_MEMORY_OPTIMIZE=1</code> can use temporary disk space during CPU or GPU model loading and compilation. Allow more free space than the model size on a writable disk. Use <code>GGML_OPENVINO_COMPILE_MEM_SPILL_DIR</code> to choose the directory or <code>GGML_OPENVINO_COMPILE_MEM_SPILL=0</code> to avoid these writes at the cost of potentially higher RAM use. Windows does not support the fractional RAM limit available on Linux 5.4 and newer.</p>
          <h5>Reusing compiled models after an upgrade</h5>
          <p>Before starting b13753, unset <code>GGML_OPENVINO_REQUANT_KQUANT</code> if you set it to <code>q4_sym128</code> or <code>q4_sym128_all</code>. Either value now aborts startup. Remove <code>GGML_OPENVINO_DISABLE_FUSED_RECURRENCE</code> as well. OpenVINO now ignores it.</p>
          <p>Set <code>GGML_OPENVINO_COMPILED_MODEL_CACHE_DIR</code> to reuse compiled models across starts. <code>GGML_OPENVINO_CACHE_DIR</code> controls a separate plugin cache. Neither cache stores conversation history or requires clearing Kronk's IMC.</p>
          <p>The b13753 runtime uses compiled-model cache revision 29. Rebuild older caches in a new, dedicated directory and keep the old one for rollback. On CPU or GPU, set <code>GGML_OPENVINO_COMPILED_MODEL_CACHE_ONLY=0</code> until you have run each workload once. On an Intel NPU running Linux, stop the server and run:</p>
          <pre className="code-block"><code className="language-shell">{`KRONK_PROCESSOR=openvino \\
GGML_OPENVINO_DEVICE=NPU \\
GGML_OPENVINO_COMPILED_MODEL_CACHE_DIR="$HOME/.cache/kronk/openvino-b13753" \\
GGML_OPENVINO_SELF_CONTAINED_MMAP=0 \\
kronk server start`}</code></pre>
          <p>Run each intended workload once. Keep the same model, device, context size, cache directory, and compilation settings on later starts. On NPU, you can then set <code>GGML_OPENVINO_SELF_CONTAINED_MMAP=1</code> to reduce peak RAM use. With the compiled-model cache enabled, this setting fails if a required model is missing from the cache. Set it back to <code>0</code> to rebuild.</p>
          <p>For other device-specific settings and restrictions, see the <a href="https://github.com/ggml-org/llama.cpp/blob/b13753/docs/backend/OPENVINO.md">OpenVINO guide for b13753</a>.</p>
          <h4 id="bucky-and-malina-libraries">Bucky and Malina libraries</h4>
          <p>Speech-to-text and image generation use separate bundles. To install them explicitly without a running server:</p>
          <pre className="code-block"><code className="language-shell">{`kronk bucky libs --local
kronk malina libs --local`}</code></pre>
          <p>Platform and backend support differ from llama.cpp. See <a href="https://www.kronkai.com/manual#182-install-whisper-libraries">Chapter 18: Bucky</a> and <a href="https://www.kronkai.com/manual#192-install-stable-diffusion-libraries">Chapter 19: Malina</a> for supported bundles, models, and configuration.</p>
          <h3 id="25-models-and-data-paths">2.5 Models and Data Paths</h3>
          <p>List the starter catalog and download a model directly on the host:</p>
          <pre className="code-block"><code className="language-shell">{`kronk catalog list --local
kronk model pull unsloth/Qwen3-0.6B-Q8_0 --local`}</code></pre>
          <p>Model sources may be canonical <code>provider/model</code> IDs, Hugging Face URLs, or repository-and-quantization shorthands. Run <code>kronk model pull --help</code> for all accepted forms. To pin both the repository and file, use <code>owner/repo/file.gguf</code> or a Hugging Face <code>blob</code> or <code>resolve</code> URL. Kronk then resolves that exact file only within that repository.</p>
          <p>The default data layout is:</p>
          <pre className="code-block"><code className="language-text">{`~/.kronk/
├── catalog/
│   └── catalog.yaml
├── libraries/
│   └── <os>/<arch>/<processor>/
├── lora/
│   └── [<organization>/]<adapter>.gguf
├── models/
│   ├── model_config.yaml
│   └── <provider>/<family>/<model files>
├── bucky-libraries/
├── bucky-models/
├── malina-libraries/
├── malina-models/
└── keys/`}</code></pre>
          <p>Set <code>KRONK_BASE_PATH</code> or the global <code>--base-path</code> flag to select a different data root. This does not move existing files; migrate them separately when reusing an installation. Use the same root for local management commands and the server. Official containers set it to <code>/kronk</code>.</p>
          <p>The Windows service instead defaults to <code>%ProgramData%\Kronk</code>, not your interactive user's <code>~/.kronk</code>. Select a custom service data root with the existing global <code>--base-path</code> or <code>KRONK_BASE_PATH</code> at installation. Use that same root explicitly when preparing models and libraries with <code>--local</code>.</p>
          <p>The <code>lora</code> directory holds optional, user-provided LoRA adapter GGUF files. Kronk does not download these files. See <a href="https://www.kronkai.com/manual#lora-adapters">Chapter 3 §3.7</a> for placement and configuration.</p>
          <p><code>models/model_config.yaml</code> contains server settings and overrides for language, Bucky, and Malina models, including language-model variants. Kronk creates it when absent and preserves existing edits. Restart the server after changing it. Do not copy configuration values based only on model size; use <a href="https://www.kronkai.com/manual#chapter-3-model-configuration">Chapter 3</a> for context, cache, GPU, and sampling settings. To write it interactively, run <code>kronk config</code>; see <a href="https://www.kronkai.com/manual#85-model-configuration-files">Chapter 8 §8.5</a>.</p>
          <h3 id="26-running-the-server">2.6 Running the Server</h3>
          <p>Start in the foreground:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --api-host=127.0.0.1:11435`}</code></pre>
          <p>Stop a foreground server with Ctrl-C. To run in the background instead:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --api-host=127.0.0.1:11435 -d`}</code></pre>
          <p>The background process writes logs to <code>~/.kronk/kronk.log</code> by default. To see the last ten lines and follow new output, run:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server logs`}</code></pre>
          <p>Press Ctrl-C to stop following the logs. The server keeps running. To stop the background server, run:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server stop`}</code></pre>
          <p>If you selected another data root, use the same <code>--base-path</code> or <code>KRONK_BASE_PATH</code> for logs and stop commands. A background launch can return while startup is still in progress; follow the logs and verify the API before sending inference requests.</p>
          <p>The server defaults to <code>127.0.0.1:11435</code> for local-only access. The API and BUI share port <code>11435</code>; the BUI is enabled by default and is served under <code>/admin/</code>. Disable it for a headless server with:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start \\
  --api-host=127.0.0.1:11435 \\
  --web-admin-enabled=false`}</code></pre>
          <p>Peer downloads are separately controlled by <code>KRONK_DOWNLOAD_ENABLED</code>, which defaults to <code>false</code>. It shares this server's models and library bundles with other Kronk servers on the network.</p>
          <p>See <a href="https://www.kronkai.com/manual#chapter-8-model-server">Chapter 8</a> for server flags, model pooling, runtime paths, and deployment operations.</p>
          <h4 id="run-as-a-linux-service-systemd">Run as a Linux Service (systemd)</h4>
          <p>With Kronk installed in a permanent location, run these as your normal user:</p>
          <pre className="code-block"><code className="language-shell">{`kronk systemd install
kronk systemd start
kronk systemd status`}</code></pre>
          <p>The user service uses your existing <code>~/.kronk</code> by default and enables startup at login. Use <code>kronk systemd install --boot</code> instead to enable startup before login and operation after logout (may require authorization). Stop any manually started server before starting the service. Use <code>kronk systemd stop</code> and <code>kronk systemd logs</code> for this process, not the detached-server commands. See <a href="https://www.kronkai.com/manual#88-running-as-a-systemd-service">Chapter 8 §8.8</a> for configuration, upgrades, and removal.</p>
          <h4 id="run-as-a-macos-agent-launchd">Run as a macOS Agent (launchd)</h4>
          <p>With Kronk installed in a permanent location, run these as your normal user:</p>
          <pre className="code-block"><code className="language-shell">{`kronk launchd install
kronk launchd start
kronk launchd status`}</code></pre>
          <p>The LaunchAgent uses your existing <code>~/.kronk</code> by default and enables startup at desktop login. Stop any manually started server before starting the agent. Use <code>kronk launchd stop</code> and <code>kronk launchd logs</code> to manage it. This is a per-user agent, not a system-wide service or a before-login boot service. See <a href="https://www.kronkai.com/manual#89-running-as-a-launchd-agent">Chapter 8 §8.9</a> for configuration, upgrades, logs, and removal.</p>
          <h4 id="run-as-a-windows-service">Run as a Windows Service</h4>
          <p>Place <code>kronk.exe</code> at a permanent absolute path in an administrator-controlled directory, such as <code>C:\Program Files\Kronk</code>. In an elevated PowerShell with that directory on <code>PATH</code>, stop any manually started server, then run:</p>
          <pre className="code-block"><code className="language-powershell">{`kronk service install
kronk service start
kronk service status
curl.exe http://localhost:11435/v1/liveness`}</code></pre>
          <p>Installation registers automatic startup without starting the server. The default account is <code>NT AUTHORITY\LocalService</code>, with data under <code>%ProgramData%\Kronk</code>; it does not reuse your interactive profile's data. Use <code>kronk service stop</code> and <code>kronk service logs</code>, not detached-server commands. <code>status</code> reports Windows Service Control Manager state, not HTTP readiness. The service workflow is unverified on Windows. Before relying on it, follow the Windows 11 acceptance procedure in <a href="https://www.kronkai.com/manual#812-running-as-a-windows-service">Chapter 8 §8.12</a>.</p>
          <h3 id="27-verify-the-installation">2.7 Verify the Installation</h3>
          <p>For a native installation, check the CLI and local bundles first. For a container or remote server, skip to the HTTP checks and use the server's URL.</p>
          <pre className="code-block"><code className="language-shell">{`kronk --version
kronk libs --local --list-installs`}</code></pre>
          <p>The first command prints the installed Kronk version. The second lists managed bundles on this machine. An installed bundle does not guarantee that the server can load it or use the intended accelerator.</p>
          <p>If authentication is enabled, add <code>-H "Authorization: Bearer $KRONK_TOKEN"</code> to protected requests. Health endpoints remain public.</p>
          <p>Check server liveness:</p>
          <pre className="code-block"><code className="language-shell">{`curl --fail http://localhost:11435/v1/liveness`}</code></pre>
          <p>A healthy server returns HTTP 200 with <code>"status":"up"</code>. This confirms the API is responding. Next, check which models the server recognizes:</p>
          <pre className="code-block"><code className="language-shell">{`curl --fail http://localhost:11435/v1/models`}</code></pre>
          <p>Look for the downloaded model's <code>id</code> in the <code>data</code> array. If it is missing, check that the download finished and that the server and local commands use the same <a href="#25-models-and-data-paths">data root</a>.</p>
          <p>Test the starter model from Section 2.1, or substitute another downloaded chat model's ID:</p>
          <pre className="code-block"><code className="language-shell">{`curl http://localhost:11435/v1/chat/completions \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "mradermacher/Qwopus3.5-4B-Coder.Q8_0",
    "messages": [{"role": "user", "content": "Hello!"}],
    "max_tokens": 100
  }'`}</code></pre>
          <p>A successful response contains a <code>choices</code> array with an assistant message. This confirms that the server can load the selected model and generate a response. The wording varies by model and sampling settings.</p>
          <h3 id="28-security-and-next-steps">2.8 Security and Next Steps</h3>
          <p>The native server defaults to open API access. Do not publish port <code>11435</code> to an untrusted network until authentication and TLS termination are configured. The BUI, management endpoints, and inference endpoints have separate security controls; see <a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12: Security &amp; Authentication</a> before operating a shared or internet-reachable server.</p>
          <p>Continue with:</p>
          <ul>
            <li><a href="https://www.kronkai.com/manual#chapter-3-model-configuration">Chapter 3: Model Configuration</a> for memory, context, GPU, cache, and sampling settings.</li>
            <li><a href="https://www.kronkai.com/manual#chapter-8-model-server">Chapter 8: Model Server</a> for server operation and deployment.</li>
            <li><a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12: Security &amp; Authentication</a> before exposing the service.</li>
            <li><a href="https://www.kronkai.com/manual#chapter-14-client-integration">Chapter 14: Client Integration</a> to connect an editor or coding agent.</li>
            <li><a href="https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription">Chapter 18: Bucky</a> for speech-to-text.</li>
            <li><a href="https://www.kronkai.com/manual#chapter-19-malina-image-generation">Chapter 19: Malina</a> for image generation.</li>
          </ul>
          <h3 id="29-cli-reference-and-shell-completion">2.9 CLI Reference and Shell Completion</h3>
          <p>The BUI's <strong>Docs → CLI</strong> reference and <code>kronk --help</code> list commands, flags, declared defaults, and examples. Use this manual for workflows, environment settings, and service configuration. Defaults shown in help are not necessarily the effective server settings: saved configuration and environment variables can supply values for flags you do not set. Chapter 8 describes server defaults and configuration precedence.</p>
          <p>Shell completion is available for Bash, Fish, PowerShell, and Zsh. For the current session:</p>
          <pre className="code-block"><code className="language-shell">{`# Bash
source <(kronk completion bash)

# Fish
kronk completion fish | source

# PowerShell
kronk completion powershell | Out-String | Invoke-Expression

# Zsh (initialize compinit first if your shell has not already done so)
autoload -Uz compinit && compinit
source <(kronk completion zsh)`}</code></pre>
          <p>For future sessions, save Fish output to <code>~/.config/fish/completions/kronk.fish</code>, or add the PowerShell command to your profile. Save Bash output to your installed bash-completion directory (<code>/etc/bash_completion.d/kronk</code> on many Linux systems, or <code>$(brew --prefix)/etc/bash_completion.d/kronk</code> with Homebrew). For Zsh, save the output as <code>_kronk</code> in a directory on <code>$fpath</code>, then initialize completion in your shell startup file. Create the destination directory if needed and use a location your account can write to. <code>kronk completion &lt;shell&gt; --help</code> describes shell-specific options such as omitting descriptions.</p>
          <hr />
          <h2 id="chapter-3-model-configuration">Chapter 3: Model Configuration</h2>
          <p>Kronk analyzes each model and the available hardware before loading it. Most models run well without manual tuning. Use per-model configuration when you need a different context window, more concurrent requests, explicit device placement, or an advanced feature such as speculative decoding.</p>
          <p>This chapter documents model runtime configuration. Server settings such as the listen address, authentication, and the number of models kept in the pool are covered in <a href="https://www.kronkai.com/manual#chapter-8-model-server">Chapter 8</a>.</p>
          <h3 id="31-configuration-file">3.1 Configuration File</h3>
          <p>The model server reads per-model overrides from:</p>
          <pre className="code-block"><code className="language-text">{`~/.kronk/models/model_config.yaml`}</code></pre>
          <p>To create or change entries interactively, run <code>kronk config</code>; see <a href="https://www.kronkai.com/manual#85-model-configuration-files">Chapter 8 §8.5</a>.</p>
          <p>Kronk creates this file on first use. Version 2 stores language-model overrides under <code>models</code>, Bucky overrides under <code>bucky-models</code>, and Malina overrides under <code>malina-models</code>. Version 1 files containing only <code>kms</code> and <code>models</code> remain supported. Language-model entries use the canonical ID shown by <code>kronk model list</code> or the <code>/v1/models</code> endpoint:</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  unsloth/Qwen3-0.6B-Q8_0:
    context-window: 32768
    nseq-max: 2
    admission-timeout: 3m
    queue-depth: 2
    imc-session-capacity: 8

bucky-models:
  tiny:
    nseq-max: 2
    queue-depth: 4

malina-models:
  sd-1.5:
    concurrency: 2
    queue-depth: 2`}</code></pre>
          <p>Files must declare <code>version: 1</code> or <code>version: 2</code>; missing or unsupported versions prevent server startup. Migrate legacy files with top-level model IDs into the <code>models:</code> mapping. A bare model name under <code>models:</code> also prevents startup. Use <code>provider/modelID</code> or <code>provider/modelID/variant</code>. Unless an example includes <code>models:</code>, place its entries under that key. Replace placeholders such as <code>some-provider/some-model</code> with an installed ID. Model settings use kebab-case, such as <code>context-window</code> and <code>nseq-max</code>. Keys nested under <code>sampling-parameters</code> use the API's snake_case names, such as <code>top_p</code>.</p>
          <p>The server reads this file during startup. Restart the server after changing it. To test a different file without replacing the default, run:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --model-config-file=./my-model-config.yaml`}</code></pre>
          <p>You can also set <code>KRONK_POOL_MODEL_CONFIG_FILE</code> to an alternative path. See <a href="https://www.kronkai.com/manual#85-model-configuration-files">Chapter 8 §8.5</a> for model config file management and <a href="https://www.kronkai.com/manual#25-models-and-data-paths">Chapter 2 §2.5</a> for all data paths.</p>
          <p>Inference requests require the canonical <code>provider/modelID</code> shown by <code>/v1/models</code>. Bare model IDs are rejected rather than searched across a list of providers. Bucky entries use the short ID shown by <code>kronk bucky model list</code>, and Malina entries use the bundle ID shown by <code>kronk malina model list</code>.</p>
          <h4 id="model-variants">Model variants</h4>
          <p>A suffix creates another configuration for the same downloaded model:</p>
          <pre className="code-block"><code className="language-yaml">{`models:
  unsloth/Qwen3-0.6B-Q8_0:
    context-window: 32768
    nseq-max: 4

  unsloth/Qwen3-0.6B-Q8_0/LONG:
    context-window: 65536`}</code></pre>
          <p>Select the variant by sending the complete name, including <code>/LONG</code>, as the API request's <code>model</code> value. The server rejects an undefined variant. Each variant has independent settings: <code>/LONG</code> does not inherit <code>nseq-max: 4</code> from the base entry. Kronk chooses its concurrency separately. Both entries share files on disk but can use separate memory and count as two loaded models.</p>
          <h4 id="which-settings-take-precedence?">Which settings take precedence?</h4>
          <ol>
            <li>The server uses the exact model or variant named in the request. Explicit loading settings in that entry constrain automatic tuning. Kronk supplies tuning recommendations or runtime defaults for omitted settings.</li>
            <li>The entry's <code>sampling-parameters</code> and <code>chat-template-kwargs</code> supply defaults for generation requests.</li>
            <li>Supported request fields override matching generation defaults for that request only. A chat request cannot change how the model was loaded, such as its context capacity, device placement, or concurrency.</li>
          </ol>
          <p>Applications embedding the SDK can configure loading without the server's YAML. A configured seed supplies a repeatable sampling default; an explicit request seed takes precedence. Without either, Kronk generates a random seed, which a matched IMC session can retain across turns. A fixed seed does not guarantee identical output across different backends or execution conditions. Those request fields are documented in <a href="https://www.kronkai.com/manual#chapter-10-request-parameters">Chapter 10</a>.</p>
          <p>The hardware processor (such as <code>cpu</code>, <code>metal</code>, <code>cuda</code>, <code>rocm</code>, or <code>vulkan</code>) selects a native library bundle rather than a per-model setting. Kronk normally detects it automatically. To override detection, apply <code>KRONK_PROCESSOR</code> to both library installation and server startup; a one-command setting does not persist. See <a href="https://www.kronkai.com/manual#24-libraries">Chapter 2 §2.4</a>.</p>
          <h4 id="311-chat-templates-define-the-model-protocol">3.1.1 Chat Templates Define the Model Protocol</h4>
          <p>A chat template formats messages, roles, tools, media, and reasoning controls in the form the model expects. With a mismatched template, a model can still produce fluent text while ignoring instructions, misusing tools, missing images, or handling reasoning incorrectly.</p>
          <p>For normal server model loads, Kronk resolves the template in this order:</p>
          <ol>
            <li>The explicit <code>template</code> path in <code>model_config.yaml</code>.</li>
            <li>A matching Jinja file under the data root's <code>jinja</code> directory, first matching the model name including quantization, then the name without its quantization suffix.</li>
            <li>The <code>tokenizer.chat_template</code> embedded in GGUF metadata.</li>
          </ol>
          <p>Relative <code>template</code> paths resolve under the Kronk data root, not beside the configuration file. An unreadable or empty explicit template prevents model loading. A custom in-memory template supplied by the Playground or an embedded application takes precedence over these file-based choices.</p>
          <p>Prefer the model's supplied template unless you are correcting known-bad metadata or deliberately testing a custom protocol. A template override must remain compatible with the model and with any tool-call output parser. Sampling controls such as <code>temperature</code>, <code>top_p</code>, penalties, and <code>max_tokens</code> do not become prompt text; they govern token selection and stopping after the template has rendered.</p>
          <p>Changing the template can reduce or prevent <a href="https://www.kronkai.com/manual#chapter-5-message-caching">message cache reuse</a> even when the <a href="https://www.kronkai.com/manual#chapter-9-api-endpoints">request messages</a> stay the same.</p>
          <h3 id="32-automatic-tuning">3.2 Automatic Tuning</h3>
          <p>The server automatically tunes generation, embedding, and reranking models using the model's metadata and available hardware. No <code>auto-tune</code> key is required. Tuning covers context size, concurrency, KV cache precision, GPU placement, Flash Attention, and multi-GPU splitting.</p>
          <p><a href="https://www.kronkai.com/manual#119-text-to-speech">Speech generation models</a> use fixed context, batch, and cache limits while accepting supported concurrency overrides. <a href="https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription">Bucky</a> and <a href="https://www.kronkai.com/manual#chapter-19-malina-image-generation">Malina</a> use their own settings rather than these tuning rules.</p>
          <p>Automatic tuning does not select the model weight loading mode. The default <code>auto</code> mode uses mmap when every selected device supports it and otherwise uses ordinary loading. Storage, filesystem support, page-cache reuse, memory-lock limits, and workload lifetime still determine whether an explicit mode is appropriate.</p>
          <p>Start without overrides and measure memory use and latency. If your workload requires a specific context or concurrency, set only those values. Kronk preserves explicit positive <code>context-window</code> and <code>nseq-max</code> values even if the estimated memory requirement exceeds the budget. For example:</p>
          <pre className="code-block"><code className="language-yaml">{`ornith-ai/Ornith-1.5-35B-Q8_0/AGENT:
  context-window: 262144
  nseq-max: 2`}</code></pre>
          <p>Leave <code>cache-type-k</code> and <code>cache-type-v</code> out unless the workload requires a specific cache format. In this example, Kronk sizes the exact 262144-token, two-sequence configuration with <code>f16</code> for both caches. If it cannot fit, Kronk rejects the load. To use <code>q8_0</code>, set each cache type you want to quantize.</p>
          <h4 id="what-autotune-chooses">What AutoTune chooses</h4>
          <p>AutoTune favors KV cache precision and full GPU placement over a longer context. The server's balanced recommendation uses these rules:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Setting</th>
                <th>When omitted</th>
                <th>When you set it</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>context-window</code></td>
                <td>Largest standard size that fits, up to the training context or 128K tokens, whichever is smaller</td>
                <td>A positive value fixes the per-sequence window.</td>
              </tr>
              <tr>
                <td><code>nseq-max</code></td>
                <td>One sequence</td>
                <td>A positive value fixes concurrency.</td>
              </tr>
              <tr>
                <td><code>cache-type-k</code>, <code>cache-type-v</code></td>
                <td><code>f16</code> for each</td>
                <td><code>auto</code> means <code>f16</code>. Setting one side leaves the other unchanged.</td>
              </tr>
              <tr>
                <td><code>physical-batch-size</code></td>
                <td>For eligible GPU generation, try smaller batches down to 512 tokens before shortening the context</td>
                <td>AutoTune keeps the requested size. Image and other workload requirements can raise the effective capacity.</td>
              </tr>
              <tr>
                <td><code>ngpu-layers</code></td>
                <td>All offloadable layers on the GPU</td>
                <td><code>0</code> means all, a positive count requests that many GPU layers, and <code>-1</code> selects CPU execution.</td>
              </tr>
              <tr>
                <td><code>moe.mode</code></td>
                <td>No automatic move of routed experts to the CPU to make the model fit</td>
                <td>Your <a href="#moe-expert-placement">expert placement</a> applies separately from layer placement.</td>
              </tr>
              <tr>
                <td><code>swa-full</code></td>
                <td>Compact cache for sliding-window attention</td>
                <td><code>true</code> requests the full cache, even under memory pressure.</td>
              </tr>
            </tbody>
          </table>
          <p>Standard context sizes are 4K, 8K, 16K, 32K, 64K and 128K tokens. If the training context is unknown, AutoTune starts at 8K. If it is below 4K, AutoTune uses that smaller limit. Smaller batches can slow prompt processing but save working memory without reducing cache precision.</p>
          <p>Kronk checks known RAM and VRAM budgets together on unified-memory systems and separately on discrete GPUs. Full GPU offload can still require host RAM. If analysis fails, a required GPU is unavailable or no configuration fits, Kronk stops before loading. An estimate cannot account for unknown memory limits or guarantee that a load will succeed.</p>
          <h4 id="how-the-memory-budget-affects-your-choices">How the memory budget affects your choices</h4>
          <ul>
            <li><strong>Everything fits.</strong> If a model trained for 32K tokens fits at 32K with the default settings, leave the settings out. You get one sequence, both caches at <code>f16</code> and all offloadable layers on the GPU.</li>
            <li><strong>A longer context would require lower precision.</strong> If 32K fits with <code>f16</code> and 64K fits only with <code>q8_0</code>, AutoTune chooses 32K. Setting only <code>context-window: 65536</code> makes the load fail in this example. To try 64K, also set <code>cache-type-k: q8_0</code> and <code>cache-type-v: q8_0</code> on a supported backend.</li>
            <li><strong>The weights alone exceed VRAM.</strong> Shortening the context cannot solve this. Choose a smaller model to keep full GPU offload, or explicitly accept slower inference with <a href="#model-layers">partial offload</a>. For example, on a discrete GPU with enough host RAM, this requests 20 GPU layers and keeps the remaining layers on the CPU:</li>
          </ul>
          <pre className="code-block"><code className="language-yaml">{`ornith-ai/Ornith-1.5-35B-Q8_0/AGENT:
  ngpu-layers: 20`}</code></pre>
          <p>Embedded applications must opt into automatic tuning. Explicit application settings constrain the recommendation in the same way as server overrides.</p>
          <h3 id="33-core-runtime-settings">3.3 Core Runtime Settings</h3>
          <h4 id="context-window">Context window</h4>
          <p><code>context-window</code> is the maximum number of tokens available to one sequence. Input and generated tokens both consume this capacity.</p>
          <pre className="code-block"><code className="language-yaml">{`unsloth/Qwen3-0.6B-Q8_0:
  context-window: 32768`}</code></pre>
          <p>A larger window increases KV-cache memory and can reduce the number of parallel sequences that fit. It also cannot create model capability that was absent during training. If the requested window exceeds the model's native context, the model may require RoPE scaling; see <a href="https://www.kronkai.com/manual#chapter-7-yarn-extended-context">Chapter 7</a>.</p>
          <h4 id="activation-precision">Activation precision</h4>
          <p><code>activation-type</code> controls intermediate calculations in the target and any draft model. The default is <code>f32</code>. To try experimental BF16 activations, set <code>activation-type: bf16</code> under the model in <code>model_config.yaml</code> and restart the server. In Go, use <code>model.WithActivationType(model.ActivationTypeBF16)</code>. Rounding can change scores and generated answers, even at temperature zero.</p>
          <pre className="code-block"><code className="language-yaml">{`models:
  unsloth/Qwen3.5-0.8B-Q8_0:
    activation-type: bf16`}</code></pre>
          <p>The only values are <code>bf16</code> and <code>f32</code>. Neither changes the model weights or KV cache precision. With <code>bf16</code>, llama.cpp can keep some operations in F32 or fall back to F32 for an entire context, for example with CPU layers, LoRA adapters, the MoE expert cache or an unsupported GPU operation.</p>
          <p>The model configuration shows the requested precision. To check what ran, start with <code>kronk server start --llama-log=1</code>, load the model and look for <code>resolve_act_type: act_type = bf16</code>. A line that continues with <code>is not used</code> gives the reason for F32 fallback. Check this before comparing throughput.</p>
          <h4 id="kv-cache-types">KV cache types</h4>
          <p>The KV cache stores attention state for tokens already processed. Configure the key and value caches independently:</p>
          <pre className="code-block"><code className="language-yaml">{`unsloth/Qwen3-0.6B-Q8_0:
  cache-type-k: q8_0
  cache-type-v: q8_0`}</code></pre>
          <p>Common choices are:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Value</th>
                <th>Meaning</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>f16</code></td>
                <td>Higher precision and larger cache</td>
              </tr>
              <tr>
                <td><code>f8_e4m3</code></td>
                <td>FP8 floating-point cache; requires model and backend support</td>
              </tr>
              <tr>
                <td><code>q8_0</code></td>
                <td>Smaller quantized cache</td>
              </tr>
              <tr>
                <td><code>q4_0</code></td>
                <td>More aggressive compression</td>
              </tr>
            </tbody>
          </table>
          <p>The actual memory reduction includes block and alignment overhead, so it is not an exact ratio for every model and backend. Start with automatic tuning. If an explicit quantized cache changes output quality, compare the same workload with <code>f16</code> before changing unrelated settings.</p>
          <p>Use <code>fp8</code> or <code>f8_e4m3</code> to request FP8 for either or both caches. The aliases <code>f8</code> and <code>q8</code> select <code>q8_0</code>, a different format. FP8 uses half the storage of <code>f16</code> for cached values without halving total model memory. Neither FP8 nor <code>q8_0</code> guarantees better output quality. Automatic tuning never selects FP8. FP8 does not itself require Flash Attention; it supports ordinary attention when the selected backend supports the required operations.</p>
          <p>Vulkan supports FP8 cache writes and Flash Attention. On compatible GPUs, using FP8 for both K and V can enable native FP8 acceleration at some cost to accuracy. Set <code>GGML_VK_DISABLE_FA_FP8=1</code> before startup to compare results without native FP8 acceleration while keeping FP8 storage.</p>
          <p>The current native libraries do not support FP8 cache writes on Metal. To experiment on a Mac, keep the cache and attention on the CPU with <code>offload-kqv: false</code> and <code>flash-attention: disabled</code>; expect a performance trade-off. GPU support is backend-dependent, not implied by accepting the configuration. Upstream rejects FP8 for MLA models and architectures including DeepSeek 3.2/4/4.1, GLM DSA/GLM Loop/GLM5 Next, Dots3Note, Mistral Large 4, HY V4, MiniMax M3, Qwen4 (<code>qwen4exp</code>), and DFlash. Do not select FP8 for those models. Model-provided cache scales, when present, must be finite and nonzero.</p>
          <h4 id="kv-cache-layout">KV Cache Layout</h4>
          <p><code>kv-cache-mode</code> selects how concurrent generation slots allocate KV storage:</p>
          <pre className="code-block"><code className="language-yaml">{`unsloth/Qwen3-0.6B-Q8_0:
  context-window: 8192
  nseq-max: 4
  kv-cache-mode: shared`}</code></pre>
          <p>The default, <code>partitioned</code>, gives each slot a dedicated context-window-sized partition. <code>shared</code> uses one aggregate pool. Both request total context capacity of <code>context-window × nseq-max</code>, isolate attention between requests, and keep Kronk's per-request context limit unchanged. Shared mode does not reserve a physical partition for each slot.</p>
          <p>Shared mode can improve throughput for concurrent requests but can also use more working memory and slow down long conversations. Compare both modes with your workload. Restart the server after changing the YAML setting.</p>
          <h4 id="file-backed-kv-cache">File-backed KV cache</h4>
          <p>On Linux and macOS, <code>kv-cache-offload</code> can move the target model's sparse attention keys and values into a temporary memory-mapped file. This can free GPU memory for longer contexts. It is <strong>off by default</strong>. Enable it for an individual model in <code>model_config.yaml</code>, then restart the server:</p>
          <pre className="code-block"><code className="language-yaml">{`unsloth/Qwen4-35B-A3B-UD-Q2_K_XL:
  context-window: 8192
  nseq-max: 2
  kv-cache-offload:
    enabled: true
    directory: ""`}</code></pre>
          <p>An empty or omitted <code>directory</code> uses <code>kv-cache-offload</code> under the Kronk base directory, normally <code>~/.kronk/kv-cache-offload</code>. <code>KRONK_BASE_PATH</code> changes that root. To use another drive, specify an absolute path on the server, for example <code>directory: /mnt/ssd/kronk-kv</code>. In a container, use the mounted path inside the container. Set <code>enabled: false</code> to ignore the directory without removing it from the configuration.</p>
          <p>The SDK equivalent is <code>model.WithKVCacheOffload(model.KVCacheOffload&#123;Enabled: true&#125;)</code>. Set <code>Directory</code> for a custom location. <code>model.WithBasePath</code> takes precedence over <code>KRONK_BASE_PATH</code> for the default location.</p>
          <p>The model must have eligible sparse layers. Supported GGUF architectures are <code>qwen4exp</code>, <code>nemochonk</code>, <code>kimi-k31</code>, <code>deepseek32</code>, <code>glm-dsa</code>, <code>dots3note</code>, <code>hy_v4</code> and <code>mistral-large4</code>. Not every checkpoint has eligible layers. Other KV rows retain their normal placement. Indexers, recurrent state and draft contexts do not move into the file. The setting does not change slot isolation, the per-request context limit or IMC persistence.</p>
          <p>Kronk creates missing directories and checks that the server can create and remove files and has space for the estimated mapping. Loading fails if these checks fail or the model is unsupported. Free space is <strong>not reserved</strong>. Leave room for other models and disk activity: running out of space while writing mapped pages can crash the process. Use a private, fast local volume. The file can contain request data. It is unlinked when opened and its space is released when the context closes. It cannot restore a conversation.</p>
          <p>The VRAM calculator counts the mapped bytes toward host RAM because the OS can keep those pages resident. Do not add the file size to the RAM estimate again. On unified memory, plan for the full working set. Page faults and disk I/O can slow generation, especially with concurrent requests. Compare the same workload with offload disabled before increasing the context window.</p>
          <h4 id="flash-attention">Flash Attention</h4>
          <p>Flash Attention can reduce attention memory traffic and improve performance, especially at longer contexts:</p>
          <pre className="code-block"><code className="language-yaml">{`unsloth/Qwen3-0.6B-Q8_0:
  flash-attention: auto`}</code></pre>
          <p>Valid values are <code>enabled</code>, <code>disabled</code>, and <code>auto</code>. Automatic tuning uses <code>auto</code> when a GPU is available and disables it for CPU-only analysis. Set an explicit value only for backend compatibility or controlled benchmarking.</p>
          <p>Quantized value caches such as <code>cache-type-v: q8_0</code> or <code>q4_0</code> require <code>flash-attention: auto</code> or <code>enabled</code>; combining them with <code>disabled</code> fails configuration validation. Backend and model support must still be verified.</p>
          <h4 id="sliding-window-attention">Sliding Window Attention</h4>
          <p>Kronk reads the sliding-window size from model metadata. <code>swa-full</code> controls the cache allocation used by models with sliding window attention:</p>
          <pre className="code-block"><code className="language-yaml">{`some-provider/some-swa-model:
  swa-full: false`}</code></pre>
          <p>Compact SWA is the default for both the model server and SDK, with or without AutoTune. Omitting <code>swa-full</code> or setting it to <code>false</code> uses the compact sliding-window cache, which saves memory but limits context caching and shifting. Set <code>swa-full: true</code> to request the full cache at a higher memory cost. This setting changes cache allocation, not the model's attention window. It has no effect on models without SWA metadata.</p>
          <h3 id="34-gpu-and-memory-placement">3.4 GPU and Memory Placement</h3>
          <p>Automatic tuning normally places model layers and operations. Use these settings when a model does not fit or when a multi-GPU deployment needs an explicit layout.</p>
          <h4 id="model-layers">Model layers</h4>
          <p><code>ngpu-layers</code> controls how many model layers are offloaded to the GPU:</p>
          <pre className="code-block"><code className="language-yaml">{`some-provider/some-model:
  ngpu-layers: 20`}</code></pre>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Value</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>0</code></td>
                <td>Offload all layers to the GPU</td>
              </tr>
              <tr>
                <td><code>-1</code></td>
                <td>Keep all layers on the CPU</td>
              </tr>
              <tr>
                <td>Positive integer</td>
                <td>Offload that many layers</td>
              </tr>
            </tbody>
          </table>
          <p>Partial offload can make a model fit in limited VRAM, but CPU-resident layers usually reduce inference speed. On unified-memory systems, CPU and GPU do not have separate memory pools, although placement can still affect performance.</p>
          <h4 id="moe-expert-placement">MoE expert placement</h4>
          <p>For MoE models, <code>moe.mode</code> controls routed expert placement separately from ordinary layer offload:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Value</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>auto</code></td>
                <td>Experts follow normal layer placement; no extra CPU override</td>
              </tr>
              <tr>
                <td><code>experts_cpu</code></td>
                <td>Keep routed expert weights on the CPU while other weights follow layer placement</td>
              </tr>
              <tr>
                <td><code>experts_gpu</code></td>
                <td>No extra CPU override; experts follow layer placement, so full GPU offload is still needed to put all experts on GPU</td>
              </tr>
              <tr>
                <td><code>keep_top_n</code></td>
                <td>Keep routed experts eligible for GPU placement in the highest-numbered N layers; force the remaining expert layers to CPU</td>
              </tr>
              <tr>
                <td><code>custom</code></td>
                <td>Use explicit <code>tensor-buft-overrides</code> for placement</td>
              </tr>
            </tbody>
          </table>
          <p>For example, on a discrete-GPU system with enough host RAM, this keeps the non-expert model weights eligible for GPU offload while placing routed experts in host memory:</p>
          <pre className="code-block"><code className="language-yaml">{`some-provider/large-moe-model:
  ngpu-layers: 0
  moe:
    mode: experts_cpu`}</code></pre>
          <p>To retain some expert layers on GPU, use <code>mode: keep_top_n</code> with <code>keep-experts-top-n: 4</code>, adjusting the count to fit the available VRAM. Here “top” means the highest-numbered layers, not the most frequently selected experts. An explicit <code>tensor-buft-overrides</code> list takes precedence over <code>moe.mode</code>. These settings redistribute weights; they do not reduce model size or create additional capacity on unified-memory systems. Measure throughput because CPU expert evaluation can become the bottleneck.</p>
          <h4 id="experimental-gpu-expert-cache">Experimental GPU expert cache</h4>
          <p><code>moe.cache-size</code> reserves additional GPU storage for frequently used experts whose original weights remain in host memory. The value is bytes per native context; it is one global budget shared across eligible GPUs, not a budget per GPU or per sequence slot. Unset or zero leaves the llama.cpp default unchanged (currently disabled). Non-MoE models ignore this setting.</p>
          <pre className="code-block"><code className="language-yaml">{`unsloth/Qwen3.6-35B-A3B-UD-Q4_K_M:
  moe:
    mode: experts_cpu
    cache-size: 1073741824 # 1 GiB of additional GPU expert-cache capacity
    cache-cpu-share: 0.25 # Compute a fraction of misses on CPU once full`}</code></pre>
          <p>The optional <code>moe.cache-cpu-share</code> is a finite fraction from 0 to 1. Once an active expert cache fills, this fraction of eligible cache misses is computed on CPU instead of uploading the missed experts to GPU. Unset or zero preserves the existing upload behavior; 1 requests CPU computation for all eligible misses after the cache fills. It has no effect without an active MoE expert cache. It does not reduce the cache capacity, reserved bytes, or original host weights. Benchmark latency and peak memory for your workload; CPU execution can change compute/scratch overhead and is not a guaranteed speedup.</p>
          <p>The cache primarily targets small-batch generation (up to 32 tokens per microbatch when capacity permits). Multiple GPUs are supported; tensor parallelism (<code>split-mode: tensor</code>) is not. Native pipeline parallelism is disabled when caching is requested. A cache too small for the selected experts can fail context initialization. Models without eligible host-resident experts may run without an active cache. Benchmark before assuming a speedup.</p>
          <p>All three BUI calculators (standalone, model details, and catalog details) expose <strong>MoE Expert Cache (GiB)</strong> and <strong>MoE Cache CPU Share (0–1)</strong> for MoE models and export <code>cache-size</code> in bytes and <code>cache-cpu-share</code> as a fraction. Changing CPU share does not discount the memory estimate. The calculator and pool reserve the cache budget in addition to model weights, KV, and compute memory. On unified-memory systems it increases the shared physical-memory footprint; original host weights are not deducted. Per-GPU allocation is an estimate: actual cache placement follows eligible layers and may use free-memory proportions. Retain backend/host-metadata headroom beyond the cache budget.</p>
          <h4 id="model-weight-loading">Model weight loading</h4>
          <p><code>load-mode</code> controls how Kronk reads model weights. Its default is <code>auto</code>:</p>
          <pre className="code-block"><code className="language-yaml">{`some-provider/some-model:
  load-mode: auto`}</code></pre>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Value</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>auto</code></td>
                <td>Use mmap when every selected device supports it; otherwise use ordinary loading; this is the default</td>
              </tr>
              <tr>
                <td><code>mmap</code></td>
                <td>Force memory-mapped model weights and use the operating system page cache</td>
              </tr>
              <tr>
                <td><code>none</code></td>
                <td>Load weights without mmap, mlock, or direct I/O</td>
              </tr>
              <tr>
                <td><code>mlock</code></td>
                <td>Load weights and request that their pages remain resident in RAM without forcing mmap</td>
              </tr>
              <tr>
                <td><code>mmap+mlock</code></td>
                <td>Memory-map weights and request that their pages remain resident in RAM</td>
              </tr>
              <tr>
                <td><code>direct-io</code></td>
                <td>Bypass the operating system page cache where the platform and filesystem support it</td>
              </tr>
            </tbody>
          </table>
          <p>Use <code>none</code> when mmap is unsuitable or when direct allocation is needed for a measured NUMA placement issue. Use <code>mlock</code> only when the host has enough physical and lockable RAM for the model plus the rest of the workload; process resource limits may prevent all pages from being locked. Use <code>mmap+mlock</code> when the model should be both memory mapped and kept resident. Direct I/O can avoid page-cache pollution for some local-storage and GPU-loading workloads, but it can also make repeated loads slower and is not supported by every filesystem. Benchmark the actual model path before selecting it.</p>
          <p>Kronk applies one load mode to the target model and any separate draft model.</p>
          <p>The former <code>use-mmap</code> and <code>use-direct-io</code> keys are no longer supported. Migrate existing configuration as follows:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Removed configuration</th>
                <th>Replacement</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>use-mmap: true</code></td>
                <td><code>load-mode: mmap</code></td>
              </tr>
              <tr>
                <td><code>use-mmap: false</code></td>
                <td><code>load-mode: none</code></td>
              </tr>
              <tr>
                <td><code>use-direct-io: true</code></td>
                <td><code>load-mode: direct-io</code></td>
              </tr>
            </tbody>
          </table>
          <h4 id="lazy-tensor-reading">Lazy tensor reading</h4>
          <p><code>lazy-mode</code> controls on-demand reading of tensors that llama.cpp marks eligible, such as the per-layer token embedding tables in Qwen4Exp and Gemma4. It is not whole-model lazy loading; models without eligible tensors are unaffected.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Value</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>auto</code></td>
                <td>Lazy-read eligible tensors larger than 4 GiB when all selected devices support mmap; this is the default</td>
              </tr>
              <tr>
                <td><code>off</code></td>
                <td>Read eligible tensors up front like ordinary weights</td>
              </tr>
              <tr>
                <td><code>on</code></td>
                <td>Request lazy reading regardless of tensor size; if platform mmap is unavailable, load fully into RAM and log a warning</td>
              </tr>
            </tbody>
          </table>
          <pre className="code-block"><code className="language-yaml">{`some-provider/some-model:
  lazy-mode: on
  load-mode: none`}</code></pre>
          <p>The setting applies to the target and its draft model. On Metal, mmap can bring an entire table into RAM even when logs report lazy reading. Unless the table has its own shard, use <code>load-mode: none</code> as above. Eligible lazy tables remain file-mapped; the other weights load normally.</p>
          <p>Kronk estimates a smaller RAM requirement only when it expects lazy reading to save memory. It budgets the full table with memory locking, with the Metal case above, or when eligibility is uncertain. In <code>auto</code> mode, only CPU and Metal currently qualify for the lower estimate. Actual RAM use can exceed the estimate and disk reads can slow generation. Measure both with your prompts.</p>
          <h4 id="kv-cache-and-operations">KV cache and operations</h4>
          <p>The KV cache and host tensor operations are offloaded to the GPU by default:</p>
          <pre className="code-block"><code className="language-yaml">{`some-provider/some-model:
  offload-kqv: false
  op-offload: false`}</code></pre>
          <p><code>offload-kqv: false</code> keeps the KV cache on the CPU. <code>op-offload: false</code> keeps host tensor operations on the CPU. These options can reduce discrete-GPU VRAM pressure at a performance cost. They do not reduce total memory requirements.</p>
          <p><code>GGML_OP_OFFLOAD_MIN_BATCH</code> sets the minimum batch size for offloading supported host operations on applicable GPU backends; the default is 32. It is process-wide, not a per-model setting. Set it before server startup and restart after changing it.</p>
          <p>For multimodal models, <code>proj-on-cpu: true</code> keeps the media projector on the CPU without changing placement of the language model itself. To place the projector on a specific accelerator, set <code>proj-device</code> to a name reported by <code>kronk devices</code> (for example, <code>CUDA1</code> or <code>MTL0</code>). Omit both settings for automatic placement. <code>proj-device</code> cannot be combined with <code>proj-on-cpu: true</code>.</p>
          <h4 id="native-backend-environment-settings">Native backend environment settings</h4>
          <p>These optional llama.cpp settings are process-wide environment variables, not per-model YAML fields. They affect the CUDA backend and applicable ROCm/HIP paths. Leave them unset unless you need to override backend memory behavior.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Variable</th>
                <th>Effect when set to <code>1</code></th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>GGML_CUDA_ENABLE_UNIFIED_MEMORY</code></td>
                <td>Enable managed/unified memory allocation</td>
              </tr>
              <tr>
                <td><code>GGML_CUDA_NO_PINNED</code></td>
                <td>Disable pinned host-memory allocation</td>
              </tr>
              <tr>
                <td><code>GGML_CUDA_REGISTER_HOST</code></td>
                <td>Enable host-memory registration</td>
              </tr>
            </tbody>
          </table>
          <p>Use <code>1</code> to activate these three settings. An empty value, <code>0</code>, <code>true</code>, or <code>yes</code> does not activate them. For example:</p>
          <pre className="code-block"><code className="language-shell">{`GGML_CUDA_ENABLE_UNIFIED_MEMORY=1 kronk server start`}</code></pre>
          <p>Set these variables before backend initialization. Their values are cached on first use, so restart the server after changing them. Do not apply this numeric rule to every native setting: <code>GGML_CUDA_P2P</code> remains presence-based, so even <code>GGML_CUDA_P2P=0</code> enables it; unset it to disable it.</p>
          <h4 id="multiple-gpus">Multiple GPUs</h4>
          <p><code>split-mode</code> accepts:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Value</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>none</code></td>
                <td>Use one GPU</td>
              </tr>
              <tr>
                <td><code>layer</code></td>
                <td>Distribute whole layers across GPUs</td>
              </tr>
              <tr>
                <td><code>row</code></td>
                <td>Use legacy row-split parallelism where supported</td>
              </tr>
              <tr>
                <td><code>tensor</code></td>
                <td>Use experimental tensor parallelism where supported</td>
              </tr>
            </tbody>
          </table>
          <p>The ordinary default is <code>layer</code>, which can distribute one GGUF across multiple GPUs. With <code>split-mode</code> omitted, automatic tuning selects <code>tensor</code> only for exactly two selected ROCm GPUs, a compatible architecture, GPU offload enabled, and Flash Attention set to <code>auto</code> or <code>enabled</code>. Kronk excludes <code>glm5-next</code> from this automatic choice. Tensor mode requires Flash Attention. Set <code>split-mode: layer</code> explicitly to keep layer splitting.</p>
          <p>For explicit placement, <code>devices</code> names the devices and <code>tensor-split</code> gives their proportional shares:</p>
          <pre className="code-block"><code className="language-yaml">{`some-provider/some-model:
  devices: [CUDA0, CUDA1]
  split-mode: layer
  tensor-split: [0.6, 0.4]`}</code></pre>
          <p>The number of <code>tensor-split</code> values must match the number of devices. Omit the split to let the backend derive it from available memory. <code>main-gpu</code> selects the primary device when <code>split-mode</code> is <code>none</code>.</p>
          <h3 id="35-concurrency-and-batching">3.5 Concurrency and Batching</h3>
          <h4 id="active-requests-admission-and-cached-conversations">Active requests, admission, and cached conversations</h4>
          <p>For text generation, <code>nseq-max</code> limits how many requests can run at once. <code>queue-depth</code> counts layers of that many requests, including those running. The maximum admitted count is <code>nseq-max × queue-depth</code>.</p>
          <pre className="code-block"><code className="language-yaml">{`unsloth/Qwen3-0.6B-Q8_0:
  nseq-max: 4
  queue-depth: 2
  admission-timeout: 3m
  imc-session-capacity: 16`}</code></pre>
          <p>Here, up to four requests run at once. With all four busy, four more can wait inside the model. A ninth waits up to three minutes for admission unless the request ends sooner. This timeout is separate from the server's overall inference timeout. Set <code>queue-depth: 1</code> to admit only as many requests as can run. A value of <code>0</code> restores the default of <code>2</code>.</p>
          <p>Each request has its own <code>context-window</code> limit. Increasing concurrency increases total context capacity and can substantially increase memory use. See <a href="https://www.kronkai.com/manual#chapter-4-batch-processing">Chapter 4</a> for scheduling.</p>
          <p>The example allows <a href="https://www.kronkai.com/manual#chapter-5-message-caching">Incremental Message Caching (IMC)</a> to retain state for up to 16 conversations without increasing concurrency. Omitting <code>imc-session-capacity</code> or setting it to <code>0</code> uses the admission limit (eight here). A positive value below that limit, such as <code>4</code>, prevents the model from loading. IMC defaults to enabled for ordinary generation, with a minimum of 100 tokens for a reusable prefix. Set <code>incremental-cache: false</code> to disable it.</p>
          <h4 id="prompt-throughput-and-streaming-pauses">Prompt throughput and streaming pauses</h4>
          <p>Prefill is the work of processing a prompt before generating a response. <code>prefill-batch-size</code> limits the number of prompt tokens processed at a time (default <code>2048</code>). A larger value can speed up long prompts but use more memory and cause longer pauses in other streams.</p>
          <p>To experiment with shorter streaming pauses without reducing normal prefill throughput when no peer is generating, set <code>prefill-batch-size-while-generating</code> in the model's <code>model_config.yaml</code> entry:</p>
          <pre className="code-block"><code className="language-yaml">{`unsloth/Qwen3-0.6B-Q8_0:
  nseq-max: 2
  prefill-batch-size: 2048
  prefill-batch-size-while-generating: 512`}</code></pre>
          <p>This limits each ordinary text prefill or text-only IMC preparation chunk to 512 tokens while another active slot is generating. Otherwise the normal 2048-token limit applies. Queued, prefilling, finished, and cancelled peers do not activate the smaller limit. With one slot, it has no effect. The setting must be positive; values above <code>prefill-batch-size</code> cannot increase the normal limit. When omitted, it follows <code>prefill-batch-size</code>, preserving existing behavior.</p>
          <p>Smaller chunks trade prompt throughput and time to first token for more frequent generation opportunities; they do not guarantee a particular streaming latency. Ordinary text prompts share the limit across slots in each batch. Text-only IMC preparation has a separate chunk limit of the same size. Neither limit changes compute capacity, media processing, cache storage, embedding, or reranking.</p>
          <p><code>kronk config</code> asks for this setting for generation models. <code>kronk model show</code> reports its configured value. The browser playground exposes <strong>Prefill Batch Size While Generating</strong>; its session configuration JSON key is <code>prefill_batch_size_while_generating</code>.</p>
          <h4 id="embeddings-and-reranking">Embeddings and reranking</h4>
          <p><code>nseq-max</code> limits the number of complete inputs or query-document pairs in a batch. The batch is constrained independently by input count and by <code>prefill-batch-size</code> combined tokens. For example, <code>nseq-max: 8</code> with <code>prefill-batch-size: 2048</code> can evaluate eight 256-token sequences, four 512-token sequences, two 1024-token sequences, or one 2048-token sequence in a single batch. Kronk does not multiply the token capacity by <code>nseq-max</code>; larger aggregate batches require more compute memory. Increase <code>prefill-batch-size</code> explicitly when the expected embedding or reranking workload needs a larger aggregate batch.</p>
          <h4 id="compute-memory-and-physical-batches">Compute memory and physical batches</h4>
          <p><code>physical-batch-size</code> controls how many tokens the model can process together without changing the text prefill limit. For example, a physical batch of 512 can process a 2048-token prompt in smaller groups. Smaller batches can reduce peak memory at the cost of prompt throughput.</p>
          <p>Leave this setting unset to let Kronk choose. With GPU offload and multiple selected GPUs, ordinary generation starts at 512, including vision models. Inkling2 and Inkling2 Loop also prefer 512. On eligible GPU workloads, tuning can reduce larger batches to 512 before lowering cache precision. It does not make this reduction for embedding, reranking, decision evaluation, or active speculative decoding.</p>
          <p>An explicit positive value overrides tuning. You do not need to add capacity for concurrent requests or <a href="https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp">MTP</a>. With MTP and no explicit size, Kronk normally fits prompt and draft processing in one batch. Image requirements can raise the effective batch size and context limits can cap it. Compare requested and effective values in the BUI's <strong>Slots</strong> view or the <code>batch-sizing</code> debug logs.</p>
          <h4 id="image-preprocessing-and-token-budgets">Image preprocessing and token budgets</h4>
          <p>Choose the setting based on the problem you see:</p>
          <ul>
            <li>If a complete image chunk does not fit, Kronk reports the required capacity. Set <code>image-batch-token-capacity</code> to at least that value. For example, <code>1120</code> allows a 1120-token image chunk while text prefill stays at <code>512</code>. This setting alone does not change image detail.</li>
            <li>If a model misses small text or fine details, increase <code>image-token-budget</code> on a supported projector. A positive budget also requests enough batch capacity for that budget. Only set a separate capacity if more room is needed.</li>
          </ul>
          <p>When <code>image-token-budget</code> is omitted, the projector determines the budget. Current defaults for common dynamic-resolution projectors are:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Projector family</th>
                <th>Default maximum image tokens</th>
                <th>Example higher budget</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Gemma 4</td>
                <td>280</td>
                <td>1120</td>
              </tr>
              <tr>
                <td>Qwen2-VL, Qwen2.5-VL, Qwen3-VL</td>
                <td>2116 or the projector's lower limit</td>
                <td>4096</td>
              </tr>
            </tbody>
          </table>
          <pre className="code-block"><code className="language-yaml">{`ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0:
  context-window: 8192
  prefill-batch-size: 512
  image-token-budget: 4096`}</code></pre>
          <p>Image dimensions and resizing can make the final token count differ from the budget. Very small budgets can prevent loading. Fixed-resolution projectors such as Gemma 3 do not support this adjustment. Larger budgets can increase startup memory, processing time, and prompt length. Leave context space for the image, text, and generated response. Restart after editing the YAML.</p>
          <h3 id="36-memory-planning-and-quantization">3.6 Memory Planning and Quantization</h3>
          <p>Model memory is not just the GGUF file size plus a simple KV-cache formula. Depending on the model and backend, memory use can include:</p>
          <ul>
            <li>model weights placed on each device;</li>
            <li>KV cache or recurrent state;</li>
            <li>compute and output buffers;</li>
            <li>multimodal projector weights and buffers;</li>
            <li>speculative drafter weights and state; and</li>
            <li>backend allocations and safety margins.</li>
          </ul>
          <p>Context length, <code>nseq-max</code>, cache precision, layer placement, SWA, and model architecture all affect the result. Use <strong>Apps → VRAM Calculator</strong> in the BUI to inspect the GGUF metadata and estimate a specific configuration. Treat the result as planning guidance and retain headroom for the backend and other processes.</p>
          <h4 id="glm-54-memory-planning">GLM-5.4 memory planning</h4>
          <p>GLM-5.4 (<code>glm-loop</code>) runs part of the model twice. Kronk counts the weights once. The first pass keeps full-context keys and stores indexer keys only on layers that own an indexer. The second pass keeps a separate sliding window on the same device as each repeated block. <code>swa-full: true</code> expands these windows to the full context. Leave headroom for compute buffers, which use a generic estimate for this architecture.</p>
          <p>Use <code>split-mode: layer</code> for multiple GPUs and the same cache type for K and V, such as <code>f16</code>. Tensor parallelism, FP8 KV cache, embedded MTP and disk-backed KV offload are unavailable for <code>glm-loop</code> in Kronk.</p>
          <h4 id="independent-dimensions-of-model-design">Independent dimensions of model design</h4>
          <p>Dense, MoE, and hybrid are not three mutually exclusive model types. Describe a model using independent dimensions:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Dimension</th>
                <th>Choices</th>
                <th>What it describes</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Parameter activation</td>
                <td>Dense or Mixture-of-Experts (MoE)</td>
                <td>Which feed-forward weights compute for a token</td>
              </tr>
              <tr>
                <td>Sequence processing</td>
                <td>Attention-only, recurrent/state-space-only, or hybrid</td>
                <td>How information from earlier tokens is processed</td>
              </tr>
              <tr>
                <td>Architecture</td>
                <td>A specific overall design identifier, such as the GGUF <code>general.architecture</code> value</td>
                <td>The model's concrete layout, operations, and conventions</td>
              </tr>
            </tbody>
          </table>
          <p>An architecture identifier is not another activation or sequence-processing category. It identifies the overall design; inspect that design and its metadata to determine both dimensions rather than treating its name as a third axis of mutually exclusive types.</p>
          <p>The catalog's existing <strong>Type</strong> column reports parameter activation: Dense or MoE. New downloads also store <code>architecture</code> (the GGUF architecture identifier) and <code>sequence_processing</code> (Attention-only, Recurrent, Hybrid, or Unknown) in catalog metadata, without adding list columns. Unknown means the available metadata does not establish the sequence-processing topology. The runtime uses independent MoE and sequence-processing properties for memory planning. A hybrid MoE model combines MoE parameter activation with hybrid sequence processing; neither property replaces the other.</p>
          <p>Dense and Mixture-of-Experts (MoE) describe how each layer's feed-forward weights are activated. A dense layer uses its complete feed-forward network for every token. An MoE layer stores many expert feed-forward networks and uses a learned router to select a small subset independently for each token and layer. Plan for the storage of all experts even though only a subset runs per token.</p>
          <p>For sequence processing, <strong>attention-only</strong> models use attention to access prior tokens (full, sliding-window, or sparse attention). <strong>Recurrent/state-space-only</strong> models carry information forward in recurrent state without attention layers; they are not automatically hybrid. Here, <strong>hybrid</strong> means a stack combining attention with recurrent/state-space mechanisms. Mixing full and sliding-window attention alone remains attention-only in this classification.</p>
          <p>For example, Qwen3.6-35B-A3B is both hybrid and MoE. Its hybrid design affects the memory needed for conversation history, while expert placement affects how much of the model must fit on the GPU.</p>
          <p><img src="https://raw.githubusercontent.com/ardanlabs/kronk/main/.manual/images/talk/03c-dense-moe-and-hybrid-inference.svg" alt="Independent model dimensions: Dense and MoE activation crossed with attention-only, recurrent/state-space-only, and hybrid sequence processing" /></p>
          <p>Hybrid recurrent models use both attention-cache memory and per-sequence recurrent state. Speculative decoding can add state copies, additional context memory, and drafter weights. Use the calculator for the intended speculative configuration; an ordinary transformer KV-cache formula can substantially misestimate these models.</p>
          <p>If a configuration does not fit, consider these changes one at a time:</p>
          <ol>
            <li>Reduce <code>context-window</code>.</li>
            <li>Reduce <code>nseq-max</code>.</li>
            <li>Set <code>cache-type-k</code> and <code>cache-type-v</code> to <code>q8_0</code> to compare a quantized KV cache.</li>
            <li>On discrete-GPU systems with sufficient host RAM, move the KV cache, model layers, or MoE experts to CPU to reduce VRAM pressure.</li>
            <li>Choose a smaller or more heavily quantized GGUF.</li>
          </ol>
          <h4 id="weight-quantization-versus-kv-cache-quantization">Weight quantization versus KV-cache quantization</h4>
          <p>The quantization in a GGUF filename describes the model's stored weights. It is selected when downloading the model and cannot be changed in <code>model_config.yaml</code>. Lower-bit files generally use less storage and memory, but the quality and speed trade-offs depend on the model, quantizer, and hardware. Parameter count alone is not enough to predict whether a model fits.</p>
          <p>Kronk recognizes <code>PTQ1_0</code> as a ternary weight format. Memory estimates count 28 bytes per block of 128 weights for each <code>PTQ1_0</code> tensor. A GGUF can mix formats, so this rate does not necessarily apply to every tensor in the file.</p>
          <p><code>cache-type-k</code> and <code>cache-type-v</code> quantize runtime attention state instead. They do not change model weights. Evaluate weight format and KV-cache format as separate choices.</p>
          <h3 id="37-advanced-features">3.7 Advanced Features</h3>
          <h4 id="lora-adapters">LoRA adapters</h4>
          <p>Kronk can apply one or more user-provided, llama.cpp-compatible LoRA or QLoRA adapter GGUF files when it loads a base model. The adapter must be compatible with that base model. An incompatible or invalid adapter prevents the model from loading.</p>
          <p>An <code>id</code> resolves beneath the Kronk data root's <code>lora</code> directory. Do not include the <code>.gguf</code> extension:</p>
          <pre className="code-block"><code className="language-yaml">{`some-provider/base-model:
  adapters:
    - id: acme/support
    - id: concise
      scale: 0.5`}</code></pre>
          <p>With the default data root, these IDs resolve to:</p>
          <pre className="code-block"><code className="language-text">{`~/.kronk/lora/acme/support.gguf
~/.kronk/lora/concise.gguf`}</code></pre>
          <p>Create the directories as needed and place the files there before loading the model. <code>KRONK_BASE_PATH</code> or <code>--base-path</code> selects the data root containing the <code>lora</code> directory; it does not move existing adapter files.</p>
          <p>To keep an adapter elsewhere, specify its absolute path instead:</p>
          <pre className="code-block"><code className="language-yaml">{`some-provider/base-model:
  adapters:
    - path: /opt/adapters/support.gguf
      scale: 1.0`}</code></pre>
          <p>Each entry must set exactly one of <code>id</code> or <code>path</code>. The file must exist, be a regular file, and have a <code>.gguf</code> extension. The optional <code>scale</code> must be a finite, non-negative number and defaults to <code>1.0</code>; an explicit <code>0</code> disables that adapter's contribution while keeping the configured set unchanged. Multiple adapters compose additively using their configured scales. Two entries cannot resolve to the same file path, even if they specify different scales.</p>
          <p>Adapter files and scales are fixed for the lifetime of the loaded model. After changing the YAML, restart the server. If only the adapter file changed, unload and reload the model. Kronk does not download adapters, resolve them through the model catalog, or accept per-request adapter changes.</p>
          <h4 id="speculative-decoding-and-mtp">Speculative decoding and MTP</h4>
          <p>Kronk supports a separate draft GGUF, Multi-Token Prediction (MTP), and matching DFlash2 or DSpark sidecars. MTP may be embedded in the target GGUF or supplied as a model-specific companion file that Kronk's catalog and download flow associates with the target. A separate classic draft must already be downloaded, must have a compatible vocabulary, and requires <code>nseq-max: 1</code>:</p>
          <pre className="code-block"><code className="language-yaml">{`some-provider/target-model:
  nseq-max: 1
  draft-model:
    model-id: some-provider/compatible-draft-model
    ndraft: 5`}</code></pre>
          <p>MTP, DFlash2, and DSpark are selected automatically from the downloaded target and its selected companion. All three request three proposals by default. DFlash2 and DSpark cap both the default and explicit counts at the companion's trained limit. A separate classic draft defaults to five proposals. To change only the proposal count for an embedded or companion drafter, omit <code>model-id</code>:</p>
          <pre className="code-block"><code className="language-yaml">{`some-provider/mtp-target-model:
  draft-model:
    ndraft: 6`}</code></pre>
          <p>Use <code>speculation</code> to select the implementation for a model:</p>
          <pre className="code-block"><code className="language-yaml">{`some-provider/mtp-target-model:
  speculation: disabled # auto, disabled, classic, mtp, dflash2, or dspark`}</code></pre>
          <p><code>auto</code> prefers a configured separate drafter, then companion MTP, embedded MTP, and finally the selected DFlash2 or DSpark companion. If none is usable, Kronk can run the target alone. <code>disabled</code> runs only the target and does not load draft resources. <code>classic</code> requires <code>draft-model.model-id</code>. <code>mtp</code> requires a supported, compatible embedded head or companion assistant and a native library that provides MTP; explicitly requiring unavailable MTP fails model loading instead of silently disabling it. Do not combine <code>mtp</code> with a separate <code>draft-model.model-id</code>. Likewise, <code>dflash2</code> and <code>dspark</code> require their respective compatible sidecars and fail model loading if unavailable; neither can use the other's sidecar. The shipped Inkling-2 catalog entries select DFlash2 automatically, so no explicit mode or draft-count override is needed.</p>
          <p>Do not use model names or benchmark results as universal draft-selection rules. Measure acceptance and throughput on the actual workload. See <a href="https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp">Chapter 6</a> for drafter selection, adaptive throttling, observability, and limitations.</p>
          <h4 id="extended-context-with-yarn">Extended context with YaRN</h4>
          <p>Do not add RoPE scaling merely because a large <code>context-window</code> fits in memory. Scaling must match the model and its native training context. Configuration uses <code>rope-scaling-type</code> and the <code>yarn-*</code> keys described in <a href="https://www.kronkai.com/manual#chapter-7-yarn-extended-context">Chapter 7</a>.</p>
          <h4 id="per-model-sampling-defaults">Per-model sampling defaults</h4>
          <p><code>sampling-parameters</code> supplies defaults for requests using one model:</p>
          <pre className="code-block"><code className="language-yaml">{`unsloth/Qwen3-0.6B-Q8_0:
  sampling-parameters:
    temperature: 0.7
    top_p: 0.8
    top_k: 20`}</code></pre>
          <p>The nested keys use snake_case. A request can override individual defaults. For example, <code>temperature: 0</code> under <code>sampling-parameters</code> leaves the temperature to the model metadata or Kronk's default. To request greedy generation, send <code>"temperature": 0</code> explicitly in the chat request. A seed of <code>0</code>, by contrast, is a valid explicit seed in either location. See <a href="https://www.kronkai.com/manual#chapter-10-request-parameters">Chapter 10</a> for behavior and the full parameter reference.</p>
          <h4 id="per-model-chat-template-defaults">Per-model chat-template defaults</h4>
          <p><code>chat-template-kwargs</code> supplies model-specific Jinja variables independently from sampling defaults. Request-level <code>chat_template_kwargs</code> override matching model defaults. First-class request parameters such as <code>reasoning_effort</code> remain top-level and are resolved separately:</p>
          <pre className="code-block"><code className="language-yaml">{`unsloth/gemma-4-26B-A4B-it-UD-Q8_K_XL:
  sampling-parameters:
    enable_thinking: true
  chat-template-kwargs:
    preserve_thinking: true`}</code></pre>
          <p><code>enable_thinking</code> requests thinking for the next answer. Omit it to let the template choose when the request does not specify a value or constrain output. <code>preserve_thinking</code> is template-only. Requests should send it inside <code>chat_template_kwargs</code>; it is not a sampling parameter.</p>
          <p>Only templates that reference a key respond to it. For example, Gemma 4 uses <code>preserve_thinking</code> to retain reasoning from earlier assistant messages that contain tool calls. This can make rendered prompts more stable across user turns, but it increases input-token use and does not change Gemma's separate look-ahead behavior at some assistant/tool boundaries.</p>
          <p><code>MODEL-CONFIG</code> and per-request <code>FINAL-PARAMS</code> logs include the effective template-kwarg keys. Boolean values are shown directly so settings such as <code>preserve_thinking=true</code> can be verified; arbitrary non-boolean values are reported as <code>configured</code> instead of being written to logs.</p>
          <h3 id="38-complete-example-and-key-reference">3.8 Complete Example and Key Reference</h3>
          <p>This example shows the file structure and naming conventions. It is not a recommendation that every model needs these overrides:</p>
          <pre className="code-block"><code className="language-yaml">{`# ~/.kronk/models/model_config.yaml

version: 2
kms: {}
models:
  unsloth/Qwen3-0.6B-Q8_0:
    context-window: 32768
    nseq-max: 2
    cache-type-k: q8_0
    cache-type-v: q8_0
    flash-attention: auto
    incremental-cache: true
    sampling-parameters:
      temperature: 0.7
      top_p: 0.8

  unsloth/Qwen3-0.6B-Q8_0/LONG:
    context-window: 65536
    nseq-max: 1

  some-provider/large-model:
    context-window: 16384
    ngpu-layers: 20
    offload-kqv: false`}</code></pre>
          <h4 id="how-zero-differs-from-omission">How zero differs from omission</h4>
          <p>These rules apply to language models under <code>models:</code>. Bucky and Malina have their own queue and concurrency settings.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Setting</th>
                <th>Effect of an explicit zero</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>ngpu-layers</code></td>
                <td>Request all layers on GPU. Use <code>-1</code> for CPU.</td>
              </tr>
              <tr>
                <td><code>queue-depth</code></td>
                <td>Use <code>2</code>. Use <code>1</code> to admit only active capacity.</td>
              </tr>
              <tr>
                <td><code>admission-timeout</code></td>
                <td>Use <code>3m</code> (write a zero duration as <code>0s</code>).</td>
              </tr>
              <tr>
                <td><code>imc-session-capacity</code></td>
                <td>Use <code>nseq-max × queue-depth</code> after defaults apply.</td>
              </tr>
              <tr>
                <td><code>cache-min-tokens</code></td>
                <td>Use <code>100</code> when IMC is enabled.</td>
              </tr>
              <tr>
                <td><code>image-batch-token-capacity</code></td>
                <td>Reserve no extra space for images.</td>
              </tr>
              <tr>
                <td><code>prefill-batch-size</code>, <code>prefill-batch-size-while-generating</code>, <code>physical-batch-size</code>, <code>image-token-budget</code></td>
                <td>Invalid. Omit the key for automatic behavior.</td>
              </tr>
              <tr>
                <td><code>moe.cache-size</code></td>
                <td>Leave the GPU expert cache disabled by default.</td>
              </tr>
              <tr>
                <td>Adapter <code>scale</code></td>
                <td>Disable that adapter's contribution. Omission uses <code>1.0</code>.</td>
              </tr>
            </tbody>
          </table>
          <h4 id="model-entry-keys">Model entry keys</h4>
          <p>Use the following keys under a model ID. Dotted names such as <code>moe.mode</code> refer to nested YAML fields. Hardware-dependent defaults follow <a href="#32-automatic-tuning">automatic tuning</a>.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Key</th>
                <th>Values</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>context-window</code></td>
                <td>Positive token count</td>
                <td>Per-sequence context capacity</td>
              </tr>
              <tr>
                <td><code>activation-type</code></td>
                <td><code>f32</code> (default), <code>bf16</code> (experimental)</td>
                <td>Requested intermediate precision, with F32 fallback when BF16 is unsupported</td>
              </tr>
              <tr>
                <td><code>cache-type-k</code>, <code>cache-type-v</code></td>
                <td><code>auto</code> (default), <code>f32</code>, <code>f16</code>, <code>bf16</code>, <code>f8_e4m3</code>, <code>q8_0</code>, <code>q5_0</code>, <code>q5_1</code>, <code>q4_0</code>, <code>q4_1</code></td>
                <td>Independent key and value precision, subject to model and backend support</td>
              </tr>
              <tr>
                <td><code>kv-cache-mode</code></td>
                <td><code>partitioned</code> (default), <code>shared</code></td>
                <td>Dedicated slot partitions or shared aggregate KV capacity</td>
              </tr>
              <tr>
                <td><code>kv-cache-offload.enabled</code></td>
                <td>Boolean, default <code>false</code></td>
                <td>Map eligible sparse KV rows to a temporary file on Linux or macOS</td>
              </tr>
              <tr>
                <td><code>kv-cache-offload.directory</code></td>
                <td>Absolute path, default <code>""</code></td>
                <td>Empty uses <code>kv-cache-offload</code> under the Kronk base directory; ignored when disabled</td>
              </tr>
              <tr>
                <td><code>flash-attention</code></td>
                <td><code>enabled</code>, <code>disabled</code>, <code>auto</code></td>
                <td>Tuning selects <code>auto</code> with GPU support, <code>disabled</code> on CPU alone. Quantized V caches require <code>auto</code> or <code>enabled</code>.</td>
              </tr>
              <tr>
                <td><code>nseq-max</code></td>
                <td>Positive integer, balanced default <code>1</code></td>
                <td>Active generation requests or embedding/reranking batch width</td>
              </tr>
              <tr>
                <td><code>admission-timeout</code></td>
                <td>Non-negative duration, default <code>3m</code></td>
                <td>Maximum wait for admission, separate from <code>KRONK_WEB_INFERENCE_TIMEOUT</code> (default <code>60m</code>)</td>
              </tr>
              <tr>
                <td><code>queue-depth</code></td>
                <td>Non-negative integer, default <code>2</code></td>
                <td>Admitted request layers: <code>1</code> allows slot occupants only; <code>2</code> adds one waiting layer</td>
              </tr>
              <tr>
                <td><code>imc-session-capacity</code></td>
                <td><code>0</code> or at least <code>nseq-max × queue-depth</code></td>
                <td>Maximum reusable conversations; defaults to the admission limit</td>
              </tr>
              <tr>
                <td><code>cache-min-tokens</code></td>
                <td>Token count, default <code>100</code> with IMC</td>
                <td>Minimum reusable prompt length</td>
              </tr>
              <tr>
                <td><code>prefill-batch-size</code></td>
                <td>Positive token count, default <code>2048</code></td>
                <td>Prompt tokens processed at a time, or combined embedding/reranking tokens per batch</td>
              </tr>
              <tr>
                <td><code>prefill-batch-size-while-generating</code></td>
                <td>Positive token count; follows <code>prefill-batch-size</code> when omitted</td>
                <td>Text prefill/IMC preparation chunk limit while a peer generates; capped by normal prefill size; no native capacity change</td>
              </tr>
              <tr>
                <td><code>physical-batch-size</code></td>
                <td>Positive token count up to <code>2147483647</code>; unset by default</td>
                <td>Requested generation compute batch size; AutoTune can choose it, and correctness constraints determine the effective capacity</td>
              </tr>
              <tr>
                <td><code>image-batch-token-capacity</code></td>
                <td>Non-negative token count, default <code>0</code></td>
                <td>Image-capacity floor for native generation batches; does not change image detail</td>
              </tr>
              <tr>
                <td><code>image-token-budget</code></td>
                <td>Positive token count up to <code>2147483647</code>; unset by default</td>
                <td>Explicit projector preprocessing budget; may reduce image detail; also contributes to native capacity</td>
              </tr>
              <tr>
                <td><code>ngpu-layers</code></td>
                <td><code>-1</code>, <code>0</code>, or a positive count</td>
                <td>CPU/GPU layer placement</td>
              </tr>
              <tr>
                <td><code>nthreads</code>, <code>nthreads-batch</code></td>
                <td>Integer; omitted or non-positive selects automatic sizing</td>
                <td>CPU threads for generation and batch processing, respectively</td>
              </tr>
              <tr>
                <td><code>numa</code></td>
                <td><code>""</code> (disabled by default), <code>distribute</code>, <code>isolate</code>, <code>numactl</code>, <code>mirror</code></td>
                <td>CPU placement across NUMA nodes</td>
              </tr>
              <tr>
                <td><code>insecure-logging</code></td>
                <td>Boolean, default <code>false</code></td>
                <td>Allow sensitive data such as message content in logs. Use only for debugging.</td>
              </tr>
              <tr>
                <td><code>moe.mode</code></td>
                <td><code>auto</code>, <code>experts_cpu</code>, <code>experts_gpu</code>, <code>keep_top_n</code>, <code>custom</code></td>
                <td>Routed-expert placement; explicit tensor overrides take precedence</td>
              </tr>
              <tr>
                <td><code>moe.keep-experts-top-n</code></td>
                <td>Non-negative layer count</td>
                <td>Required for <code>keep_top_n</code>; highest-numbered expert layers eligible for GPU placement</td>
              </tr>
              <tr>
                <td><code>moe.cache-size</code></td>
                <td>Non-negative byte count</td>
                <td>Additional experimental GPU expert-cache budget</td>
              </tr>
              <tr>
                <td><code>moe.cache-cpu-share</code></td>
                <td>Finite fraction from <code>0</code> (default) to <code>1</code></td>
                <td>Share of eligible misses handled by CPU after the expert cache fills</td>
              </tr>
              <tr>
                <td><code>tensor-buft-overrides</code></td>
                <td>CPU-placement patterns</td>
                <td>Advanced tensor placement overriding <code>moe.mode</code></td>
              </tr>
              <tr>
                <td><code>lazy-mode</code></td>
                <td><code>auto</code>, <code>off</code>, <code>on</code></td>
                <td>On-demand reading of eligible tensors; default <code>auto</code></td>
              </tr>
              <tr>
                <td><code>load-mode</code></td>
                <td><code>auto</code>, <code>mmap</code>, <code>none</code>, <code>mlock</code>, <code>mmap+mlock</code>, <code>direct-io</code></td>
                <td>Model weight loading strategy</td>
              </tr>
              <tr>
                <td><code>offload-kqv</code></td>
                <td>Boolean</td>
                <td>Place KV cache on GPU when true</td>
              </tr>
              <tr>
                <td><code>op-offload</code></td>
                <td>Boolean</td>
                <td>Place host tensor operations on GPU when true</td>
              </tr>
              <tr>
                <td><code>proj-on-cpu</code></td>
                <td>Boolean</td>
                <td>Keep multimodal projector on CPU</td>
              </tr>
              <tr>
                <td><code>proj-device</code></td>
                <td>Device name</td>
                <td>Place multimodal projector on a specific accelerator</td>
              </tr>
              <tr>
                <td><code>devices</code></td>
                <td>Device-name list</td>
                <td>Devices available to the model</td>
              </tr>
              <tr>
                <td><code>split-mode</code></td>
                <td><code>none</code>, <code>layer</code>, <code>row</code>, <code>tensor</code></td>
                <td>Defaults to <code>layer</code> except for eligible two-GPU ROCm configurations</td>
              </tr>
              <tr>
                <td><code>main-gpu</code></td>
                <td>Device index</td>
                <td>Primary device in single-GPU mode</td>
              </tr>
              <tr>
                <td><code>tensor-split</code></td>
                <td>Numeric share list</td>
                <td>Proportional multi-GPU placement</td>
              </tr>
              <tr>
                <td><code>swa-full</code></td>
                <td>Boolean, default <code>false</code></td>
                <td>Full or compact SWA cache</td>
              </tr>
              <tr>
                <td><code>incremental-cache</code></td>
                <td>Boolean, default <code>true</code> for ordinary generation</td>
                <td>Incremental Message Cache</td>
              </tr>
              <tr>
                <td><code>adapters</code></td>
                <td>List of <code>id</code> or absolute <code>path</code>, plus optional <code>scale</code></td>
                <td>Fixed load-time LoRA adapters</td>
              </tr>
              <tr>
                <td><code>draft-model</code></td>
                <td>Mapping</td>
                <td>Separate drafter or MTP/DFlash2/DSpark draft-count override</td>
              </tr>
              <tr>
                <td><code>speculation</code></td>
                <td><code>auto</code>, <code>disabled</code>, <code>classic</code>, <code>mtp</code>, <code>dflash2</code>, <code>dspark</code></td>
                <td>Select speculative-decoding implementation</td>
              </tr>
              <tr>
                <td><code>rope-scaling-type</code></td>
                <td><code>none</code> (default), <code>linear</code>, <code>yarn</code></td>
                <td>Leave model scaling unchanged or select extended-context scaling</td>
              </tr>
              <tr>
                <td><code>rope-freq-base</code>, <code>rope-freq-scale</code></td>
                <td>Numeric overrides</td>
                <td>RoPE frequency base and scale; omit to use model defaults</td>
              </tr>
              <tr>
                <td><code>yarn-orig-ctx</code></td>
                <td>Token count</td>
                <td>Original context length for <a href="https://www.kronkai.com/manual#chapter-7-yarn-extended-context">YaRN</a></td>
              </tr>
              <tr>
                <td><code>yarn-attn-factor</code>, <code>yarn-ext-factor</code>, <code>yarn-beta-fast</code>, <code>yarn-beta-slow</code></td>
                <td>Numeric overrides</td>
                <td>Model-specific YaRN settings; see <a href="https://www.kronkai.com/manual#chapter-7-yarn-extended-context">Chapter 7</a></td>
              </tr>
              <tr>
                <td><code>sampling-parameters</code></td>
                <td>Mapping</td>
                <td>Per-model generation defaults</td>
              </tr>
              <tr>
                <td><code>chat-template-kwargs</code></td>
                <td>Mapping</td>
                <td>Per-model Jinja template defaults; request values override matching keys</td>
              </tr>
              <tr>
                <td><code>template</code></td>
                <td>File path</td>
                <td>Override the model's chat template</td>
              </tr>
            </tbody>
          </table>
          <p>Cache aliases: <code>fp32</code> selects <code>f32</code>, <code>fp16</code> selects <code>f16</code>, <code>bfloat16</code> selects <code>bf16</code>, and <code>fp8</code> selects <code>f8_e4m3</code>. The names <code>q4</code>, <code>q5</code>, and <code>q8</code> select <code>q4_0</code>, <code>q5_0</code>, and <code>q8_0</code> respectively. <strong><code>f8</code> also selects <code>q8_0</code>.</strong></p>
          <p>Prefer the automatic values until a measured workload gives you a reason to override them. Change one setting at a time so memory, quality, and throughput effects remain attributable.</p>
          <hr />
          <h2 id="chapter-4-batch-processing">Chapter 4: Batch Processing</h2>
          <p>Kronk can process several requests together on one loaded model. When the model is busy, a generation request can wait twice: first for admission, then for a chance to run. Knowing which wait dominates helps you decide whether to admit more requests, run more at once, or reduce the work per request.</p>
          <h3 id="41-understanding-batch-processing">4.1 Understanding Batch Processing</h3>
          <p>The unit of work depends on the task. For generation, a <strong>slot</strong> gives one request room to process its prompt and generate a response. For embedding and reranking, a single request can supply many inputs to a batch.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Workload</th>
                <th>What <code>nseq-max</code> limits per model instance</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Text generation</td>
                <td>Requests occupying execution slots at the same time</td>
              </tr>
              <tr>
                <td>Generation with image or audio input</td>
                <td>The same slots used by text requests</td>
              </tr>
              <tr>
                <td>Embedding</td>
                <td>Complete inputs evaluated together</td>
              </tr>
              <tr>
                <td>Reranking</td>
                <td>Complete query-document pairs evaluated together</td>
              </tr>
            </tbody>
          </table>
          <p>Each generation request keeps its own history, sampling settings, and output. With <code>context-window: 32768</code> and two slots, each request can use up to 32768 tokens of context. An idle slot does not double the other request's limit. These limits apply in both partitioned and shared KV-cache modes.</p>
          <p>Increasing <code>nseq-max</code> can improve total throughput when requests overlap. It also increases generation memory requirements, and each response can take longer when more requests share the same hardware. For speech transcription with Bucky, see <a href="https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription">Chapter 18</a>.</p>
          <h3 id="42-admission-and-execution-capacity">4.2 Admission and Execution Capacity</h3>
          <p><strong>Admission</strong> limits how many requests a model can have in progress, including requests preparing their prompts or waiting for a slot. <strong>Execution</strong> limits how many can process prompts and generate responses at once. For generation, after configuration defaults apply:</p>
          <pre className="code-block"><code className="language-text">{`Maximum admitted requests = nseq-max × queue-depth
Maximum occupied slots   = nseq-max`}</code></pre>
          <p>For example, add the following settings to <code>~/.kronk/models/model_config.yaml</code>. Use the model ID from your requests and restart the server after editing the file.</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  mradermacher/Qwopus3.5-4B-Coder.Q8_0:
    context-window: 32768
    nseq-max: 2
    queue-depth: 2
    admission-timeout: 3m`}</code></pre>
          <p>Suppose two responses are streaming when three more requests arrive. If neither response finishes, the model can admit two more requests. The fifth request must wait outside the admission limit.</p>
          <pre className="code-block"><code className="language-diagram">{`                      ┌────── 4 admitted requests ──────┐
 Waiting to enter     │ Preparing or waiting   Running  │
 Request 5       ───▶ │ Requests 3 and 4   ──▶ 1 and 2  │
                      └─────────────────────────────────┘`}</code></pre>
          <p>When a running request finishes, a waiting request can use the free slot and another request can enter. The numbers illustrate capacity. They do not guarantee the order in which requests start or finish.</p>
          <p><code>queue-depth</code> includes the requests already running. At <code>1</code>, this model admits two requests in total. At the default of <code>2</code>, it admits four. Raising the depth to <code>3</code> admits six but still leaves only two execution slots. A deeper queue can absorb a short burst, but it cannot make a busy model run more requests at once.</p>
          <h3 id="43-the-generation-request-lifecycle">4.3 The Generation Request Lifecycle</h3>
          <ol>
            <li><strong>Wait for admission.</strong> If the model has reached its admission limit, the request waits until another request leaves or a deadline expires.</li>
            <li><strong>Prepare the prompt.</strong> Kronk validates the generation settings and uses the model's chat template to format messages, roles, tools, and media. The formatted prompt determines how many tokens the model sees. A change to a tool definition can change both prompt length and cache reuse.</li>
            <li><strong>Wait for a slot.</strong> A prepared request still counts against admission while all slots are busy. A conversation has no permanent slot.</li>
            <li><strong>Process the prompt and generate output.</strong> The request occupies a slot during both phases. When it finishes, fails, or is cancelled, Kronk releases the capacity it used. Compatible history can remain available for a later request.</li>
          </ol>
          <p>Time to first token includes both waits, preparation, processing the uncached prompt, and producing the first token. A request can therefore start slowly even if the rest of its response streams quickly.</p>
          <h3 id="44-prefill-generation-and-streaming">4.4 Prefill, Generation, and Streaming</h3>
          <p><strong>Prefill</strong> is the work the model does to process prompt tokens it cannot reuse. A long prompt can delay another new prompt even when both requests have slots. Each text prompt keeps its turn until it finishes. The next waiting slot in rotation can use any remaining text prefill budget in the same batch. For example, with a 2048-token budget, a prompt that needs 300 more tokens leaves 1748 for other slots. Responses already streaming can continue during prefill, but clients may see longer pauses between tokens.</p>
          <p>By default, Kronk processes up to 2048 text prompt tokens at a time. If a long prompt interrupts the flow of another response, try these settings under the model's entry:</p>
          <pre className="code-block"><code className="language-yaml">{`prefill-batch-size: 2048
prefill-batch-size-while-generating: 512`}</code></pre>
          <p>While another slot generates output, Kronk processes up to 512 tokens at a time for ordinary text prefill and text-only message cache preparation. Otherwise the 2048-token limit applies. Smaller groups can shorten pauses in the existing stream at the cost of a longer wait for the new response. The second setting has no effect with one slot.</p>
          <p>If a follow-up request reuses a cached image or audio prefix and adds only text, Kronk processes the new text in chunks under the same limits. Other slots can generate between chunks. These limits do not split an image or audio clip into smaller pieces.</p>
          <p>Images and audio can add processing time before the first token. If Kronk rejects an image because it cannot fit in a single batch, increase <code>image-batch-token-capacity</code> and reload the model. This changes capacity, not image detail.</p>
          <p>Multi-Token Prediction (MTP) uses the same slot limit. With MTP, Kronk normally uses one physical batch unless you set a positive <code>physical-batch-size</code>. Image requirements can raise the effective size and context limits can cap it. See <a href="https://www.kronkai.com/manual#35-concurrency-and-batching">Chapter 3 §3.5</a> and <a href="https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp">Chapter 6</a>.</p>
          <p>Streaming clients receive output as it becomes available. Generation can end normally when the model finishes its response, a stop condition matches, or the request reaches <code>max_tokens</code>. See <a href="https://www.kronkai.com/manual#chapter-9-api-endpoints">Chapter 9</a> for stream formats and <a href="https://www.kronkai.com/manual#chapter-10-request-parameters">Chapter 10</a> for output limits.</p>
          <p>If a client reads too slowly, Kronk pauses generation for that stream while other slots continue. The paused stream still occupies its slot. With one slot, the next request must wait until the stream finishes or is cancelled.</p>
          <h3 id="45-timeouts-and-cancellation">4.5 Timeouts and Cancellation</h3>
          <p>The server's inference deadline runs while a request waits for admission. Whichever deadline expires first determines the timeout. Before the server starts the response, the HTTP status distinguishes the two cases:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Setting</th>
                <th>Default</th>
                <th>Time covered</th>
                <th>HTTP status on timeout</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>admission-timeout</code> (per model)</td>
                <td><code>3m</code></td>
                <td>Waiting for admission only</td>
                <td>429 Too Many Requests</td>
              </tr>
              <tr>
                <td><code>KRONK_WEB_INFERENCE_TIMEOUT</code> (server)</td>
                <td><code>60m</code></td>
                <td>Entire inference request, including both waits, preparation, and execution</td>
                <td>504 Gateway Timeout</td>
              </tr>
            </tbody>
          </table>
          <p>For example, if admission takes two minutes, the default server deadline leaves about 58 minutes for the rest of the request. The three-minute admission timeout no longer applies. There is no separate slot-wait timeout. Once streaming begins, a failure can interrupt the response without changing the HTTP status the client already received.</p>
          <p>A caller can cancel while waiting, preparing, or generating. An earlier caller deadline still applies. A waiting request does not cause Kronk to cancel a running request. Model shutdown can interrupt pending and active requests.</p>
          <p>If you use the SDK, set an overall deadline on the request context. <code>max_tokens</code> limits output length, not elapsed time. If you stop reading a stream, cancel its context so Kronk can release the slot without waiting for you to read the remaining output. If cancellation interrupts a synchronous <code>Chat</code> call before it finishes, the call returns an error rather than treating partial output as a complete response.</p>
          <h3 id="46-embedding-and-reranking">4.6 Embedding and Reranking</h3>
          <p>For embedding and reranking, <code>nseq-max</code> limits admitted requests without a <code>queue-depth</code> multiplier. It also limits how many complete inputs can share a batch. One request can span several batches, and a batch can contain inputs from several requests.</p>
          <p>Each embedding input or formatted reranking query-document pair counts once. <code>prefill-batch-size</code> limits the <strong>combined</strong> tokens in a batch. With <code>nseq-max: 8</code> and <code>prefill-batch-size: 2048</code>, assuming each input fits the model's individual limits:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Inputs</th>
                <th>Combined tokens</th>
                <th>Fits one batch?</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>8 × 256 tokens</td>
                <td>2048</td>
                <td>Yes</td>
              </tr>
              <tr>
                <td>2 × 1024 tokens</td>
                <td>2048</td>
                <td>Yes</td>
              </tr>
              <tr>
                <td>9 × 128 tokens</td>
                <td>1152</td>
                <td>No, too many inputs</td>
              </tr>
              <tr>
                <td>8 × 2048 tokens</td>
                <td>16384</td>
                <td>No, too many tokens</td>
              </tr>
            </tbody>
          </table>
          <p>Splitting a request across batches cannot make a single oversized input fit. Each input must fit the context window and the effective native batch limits. Embedding and reranking use <code>prefill-batch-size</code> for both logical and physical capacity. The generation setting <code>physical-batch-size</code> does not override it. If a complete input cannot fit in the remaining space, smaller inputs may fill that space. Deferred inputs take priority in the next batch.</p>
          <ul>
            <li>Embeddings reject oversized inputs by default. Set <code>truncate: true</code> to discard tokens from the end, or also set <code>truncate_direction: "left"</code> to discard tokens from the beginning. Required boundary tokens count toward the limit and survive truncation.</li>
            <li>Reranking rejects oversized pairs. Shorten the query or split the document, allowing room for the model's formatting and special tokens.</li>
          </ul>
          <h3 id="47-how-message-caching-affects-batching">4.7 How Message Caching Affects Batching</h3>
          <p>Incremental Message Caching (IMC) can reduce prefill by reusing a compatible prompt prefix. Some models can also reuse an earlier saved checkpoint when a conversation changes. Similar wording alone does not guarantee a match. A cache hit still requires admission and an execution slot.</p>
          <p>Releasing a slot does not necessarily discard reusable history. A later request can benefit from that history without returning to the same slot. An unrelated request never inherits the previous conversation or its output.</p>
          <p>With IMC enabled, omitting <code>imc-session-capacity</code> or setting it to <code>0</code> uses the generation admission limit. A positive value must be at least that large. In the two-slot example, four conversations can stay cached by default. Setting the capacity to eight lets Kronk retain more conversations while still admitting four requests and running two. Budget additional host RAM for the extra history. See <a href="https://www.kronkai.com/manual#chapter-5-message-caching">Chapter 5</a> for cache eligibility and invalidation.</p>
          <h3 id="48-measuring-and-tuning-performance">4.8 Measuring and Tuning Performance</h3>
          <p>Compare client timing with the <code>queue-wait</code> trace span and the <code>chat_queue_wait_seconds</code> histogram. For requests that receive a slot, these measure the wait from submitting a prepared request until it gets a slot. They exclude admission and prompt preparation. A low queue wait alone cannot rule out a busy model.</p>
          <p>Use the request <code>id</code> to compare these log events:</p>
          <ul>
            <li><code>schedule-job</code> (<code>status[complete]</code>): <code>engine_pickup_wait</code> measures time until the engine receives the prepared request. <code>pending_slot_wait</code> covers the rest of <code>queue_wait</code> through slot assignment. <code>available_slots_at_pickup</code> counts free slots at pickup, before assigning pending requests.</li>
            <li><code>prefill-done</code>: <code>prepared_ttft</code> measures time from prepared submission to the first generated token, including queue wait. <code>ttft</code> starts after slot assignment. <code>prefill_owner_wait</code> is part of <code>ttft</code>: it sums the waits for the first turn of IMC text preparation and ordinary text prefill when used. These times exclude delivery to the client.</li>
            <li><code>imc-preparation-chunk</code> and <code>prefill-scheduled</code>: compare <code>configured_chunk_limit</code> with <code>effective_chunk_limit</code>. <code>chunk_limit_reason</code> identifies the constraint: <code>configured</code>, <code>while-generating</code>, <code>batch-capacity</code>, <code>system-boundary</code>, or <code>rollback-boundary</code>. <code>chunk_tokens</code> can be smaller if fewer tokens remain. <code>available_slots</code>, <code>generating_slots</code>, and <code>preparing_slots</code> describe the workload when Kronk selected the chunk.</li>
          </ul>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Symptom</th>
                <th>What to check first</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Admission timeouts during bursts</td>
                <td>Compare the burst size with the admission limit and how quickly requests finish.</td>
              </tr>
              <tr>
                <td>Increasing slot wait</td>
                <td>Compare request volume, prompt lengths, and response lengths with available slots.</td>
              </tr>
              <tr>
                <td>Slow first token despite little slot wait</td>
                <td>Check admission delay, prompt preparation, cache reuse, and media processing.</td>
              </tr>
              <tr>
                <td>A stream pauses when a new prompt arrives</td>
                <td>Try a smaller <code>prefill-batch-size-while-generating</code> and measure both responses.</td>
              </tr>
              <tr>
                <td>Higher total throughput but slower responses</td>
                <td>Compare per-request latency at a lower <code>nseq-max</code>.</td>
              </tr>
              <tr>
                <td>Few embedding inputs per batch</td>
                <td>Check whether long inputs consume the token budget or too few requests overlap.</td>
              </tr>
            </tbody>
          </table>
          <p>For embedding and reranking, <code>inference_requests_total</code> and <code>inference_active_requests</code> count admitted requests. They exclude requests that time out or are cancelled before admission. Compare request duration in <code>gen_ai_server_request_duration_seconds</code> with <code>batchseq_queue_wait_seconds</code> for the wait until the first batch. Use <code>batchseq_items</code> for inputs per batch and <code>batchseq_batches_total</code> for the number of batches evaluated.</p>
          <p>Start with automatic tuning or use <code>nseq-max: 1</code> for a baseline. Repeat the same mix of concurrent requests as you increase <code>nseq-max</code> one step at a time. Keep an increase only if throughput improves and memory use, time to first token, and response latency stay within your requirements.</p>
          <p>If memory limits concurrency, try a smaller context window when prompts and responses allow it, a smaller KV-cache type, or a smaller model. Use the BUI's <strong>Apps → VRAM Calculator</strong> to estimate memory before increasing concurrency. See <a href="https://www.kronkai.com/manual#36-memory-planning-and-quantization">Chapter 3 §3.6</a> for memory planning and <a href="https://www.kronkai.com/manual#chapter-15-observability">Chapter 15</a> for metrics and tracing.</p>
          <hr />
          <h2 id="chapter-5-message-caching">Chapter 5: Message Caching</h2>
          <h3 id="51-understanding-message-caching">5.1 Understanding Message Caching</h3>
          <p>The Incremental Message Cache (IMC) lets Kronk skip work the model has already done on the beginning of a prompt. This can shorten the wait for the first token, especially when a conversation includes a long document, many tool results, or an image that stays the same across turns. Kronk enables IMC by default for ordinary generation models.</p>
          <p><strong>Chat Completions clients still send the full conversation on every turn.</strong> Include earlier assistant replies, tool calls, tool results, and media that the model needs. Kronk finds compatible history automatically. There is no <code>cache_id</code> for selecting a conversation or retrieving omitted messages.</p>
          <p>Suppose you ask Kronk to review a long Go source file. Each row below shows what you send, assuming the earlier messages keep the same formatting and the cache remains available.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Turn</th>
                <th>Conversation sent to Kronk</th>
                <th>Work Kronk can reuse</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>1</td>
                <td>System instructions, source file, and “Explain this worker pool.”</td>
                <td>With an empty cache, the model processes the full prompt.</td>
              </tr>
              <tr>
                <td>2</td>
                <td>All of turn 1, the assistant's explanation, and “How would you improve cancellation?”</td>
                <td>The instructions, file, and first question.</td>
              </tr>
              <tr>
                <td>3</td>
                <td>All of turn 2, the assistant's recommendation, and “Show me those changes.”</td>
                <td>The earlier conversation through the second question.</td>
              </tr>
            </tbody>
          </table>
          <p>Kronk may also reuse part of a previous response when you send it back as input. <strong>IMC does not replay an answer.</strong> Each request generates a new response using its own sampling settings. Repeating a prompt can produce a different answer even when the cache matches.</p>
          <p>Cached tokens still count toward the context window and remain part of the history used for repetition penalties and DRY. Caching a long document does not make room for a longer answer.</p>
          <h3 id="52-how-conversation-history-is-reused">5.2 How Conversation History Is Reused</h3>
          <p>A <strong>prefix</strong> is the beginning of the prompt as the model sees it. The model's chat template formats roles, messages, tools, and other instructions. Two requests with the same visible chat text can therefore have different prefixes.</p>
          <p>For best results, keep shared instructions and documents at the beginning, keep tool definitions consistent, and append new turns at the end. For example, put a changing task description after a shared document. Putting it before the document can prevent reuse of the entire document.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Change to the request</th>
                <th>What to expect</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Repeat the same eligible prompt</td>
                <td>Kronk can reuse the saved prompt and generate a fresh response.</td>
              </tr>
              <tr>
                <td>Append an assistant reply, user question, or tool result</td>
                <td>Kronk can reuse earlier history if it still forms the beginning of the new prompt.</td>
              </tr>
              <tr>
                <td>Edit or remove an earlier message</td>
                <td>Kronk may still reuse a shorter compatible prefix. Expect to process the changed portion and what follows it again.</td>
              </tr>
              <tr>
                <td>Change tools, thinking settings, or chat template arguments</td>
                <td>An exact match can fail even if the visible text looks identical.</td>
              </tr>
              <tr>
                <td>Change only the sampling temperature</td>
                <td>The temperature changes how Kronk generates the answer without changing the prompt.</td>
              </tr>
            </tbody>
          </table>
          <p>Some templates change how they format an earlier assistant reply when a new turn arrives. Others add no separate cue for the next assistant turn. The absence of a cue alone does not prevent text reuse. Even on an exact match, Kronk can still have prompt work to do before generating the first token.</p>
          <p>There are three common outcomes:</p>
          <ul>
            <li><strong>Reuse:</strong> Kronk skips some previously completed prompt processing.</li>
            <li><strong>Rebuild:</strong> Kronk processes the prompt again and can save the new history for later requests.</li>
            <li><strong>Bypass:</strong> Kronk processes the prompt without using or updating IMC.</li>
          </ul>
          <p>A match requires compatible history that is available when the request runs. If two requests arrive together, one may process a prompt that the other is still preparing. Sending requests concurrently does not guarantee that they will share the work.</p>
          <h4 id="reusing-reasoning-when-a-tool-call-changes">Reusing reasoning when a tool call changes</h4>
          <p>Suppose an agent keeps the assistant's reasoning but replaces an unfinished tool call with empty arguments and an error result. Kronk can resume near the end of the reasoning instead of processing it all again. This also works when the client reformats a completed tool call. The formatted tokens must match from the start of the prompt through the recovery point. Omitting the reasoning or summarizing earlier messages can break that match.</p>
          <p>Recovery is automatic for eligible text-only IMC requests on Metal. The request must provide tools and allow tool calls. Neither <code>imc_readonly: true</code> nor <code>imc_ignore: true</code> allows recovery.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>GGUF architecture</th>
                <th>Minimum reasoning tokens</th>
                <th>Supported decoding</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>qwen4exp</code></td>
                <td>512</td>
                <td>Target alone or embedded MTP</td>
              </tr>
              <tr>
                <td><code>nemochonk</code></td>
                <td>256</td>
                <td>Target alone or a separate MTP companion</td>
              </tr>
            </tbody>
          </table>
          <p>Once the minimum is met, Kronk can save a recovery point near the end of reasoning, slightly before <code>max_reasoning_tokens</code> if the model approaches that limit. Kronk keeps the point only after a tool call or a length stop. If the entire live sequence still matches, Kronk prefers to continue it directly. Otherwise, it uses the recovery point only when it can reuse more tokens than the ordinary cache would allow.</p>
          <h3 id="53-system-prompts-and-conversation-branches">5.3 System Prompts and Conversation Branches</h3>
          <p>Kronk can reuse a <strong>system prompt</strong> across conversations that have different user messages. For example, two agents can share the same long coding instructions while working on different files. When the conversation history no longer matches, Kronk may still skip processing those instructions.</p>
          <p>The formatted system prompt must meet <code>cache-min-tokens</code> and match the beginning of the conversation prompt. A template that formats system instructions differently when user messages are present can prevent this reuse. The System cache covers system instructions only. It does not grow to include the first user message or a document supplied in that message.</p>
          <h4 id="branching-from-an-earlier-point">Branching from an earlier point</h4>
          <p>Suppose two questions follow the same long document. An eligible model can reuse an earlier saved point, called a <strong>rollback checkpoint</strong>, even when the second question no longer matches the latest conversation.</p>
          <pre className="code-block"><code className="language-diagram">{`                 Shared document
                        │
               Saved earlier point
                        │
            ┌───────────┴───────────┐
            ▼                       ▼
    Summarize the risks      List the deadlines
    Main conversation        Read-only branch`}</code></pre>
          <p>Kronk can retain one earlier point per eligible conversation. Everything before that point must match. You cannot select the point or assume that Kronk can resume at any message boundary. A change near the beginning of the document can prevent this kind of reuse.</p>
          <p>Rollback applies to text-only history on models with GGUF architecture <code>qwen35</code>, <code>qwen35moe</code>, <code>qwen4exp</code>, <code>gemma4</code>, <code>nemotron_h_moe</code>, or <code>nemochonk</code>, with speculative decoding disabled or with supported Multi-Token Prediction (MTP). Other speculative methods and conversations containing media do not support rollback. Earlier points require additional host RAM and disappear on model unload or restart, even with optional persistence.</p>
          <p>When Kronk uses an earlier checkpoint, the branch is automatically read-only. It does not replace the original conversation or save the branch. If no earlier point matches, a normal request can still create or update a cache entry. Set <code>imc_readonly: true</code> whenever a side request must leave the cache unchanged regardless of whether it matches.</p>
          <h3 id="54-media-requests">5.4 Media Requests</h3>
          <p>For image and audio inputs, Kronk checks the content, order, and placement of the media relative to the text. A follow-up question can reuse earlier media processing even though the client must send the media again.</p>
          <p>Suppose the first request includes a photograph and asks “What is on this shelf?” The following examples assume you send the earlier conversation along with each follow-up.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Follow-up</th>
                <th>Expected behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Repeat the original request unchanged</td>
                <td>Kronk can reuse the earlier media prompt.</td>
              </tr>
              <tr>
                <td>Append “Which items are glass?”</td>
                <td>Kronk can reuse the photograph without encoding it again for the model.</td>
              </tr>
              <tr>
                <td>Append a second photograph and ask for a comparison</td>
                <td>Kronk can reuse the first prompt if the model supports causal attention for the added media and the earlier prefix stays compatible.</td>
              </tr>
              <tr>
                <td>Replace the original photograph, move it, or insert another image before it</td>
                <td>The original media prefix no longer matches. Kronk needs another compatible entry or must process the prompt again.</td>
              </tr>
            </tbody>
          </table>
          <p>Reusing media does not eliminate the time needed to send and prepare the input. The text minimum <code>cache-min-tokens</code> does not apply to the full media prompt. It still applies to a separately reusable text-only system prompt. See <a href="https://www.kronkai.com/manual#chapter-11-multimodal-models">Chapter 11</a> for supported inputs and model requirements.</p>
          <h3 id="55-request-level-cache-controls">5.5 Request-Level Cache Controls</h3>
          <p>Use these booleans on Chat Completions, Responses, or SDK chat requests. Both default to <code>false</code>. Neither enables IMC when the model has it disabled.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Request</th>
                <th>Can reuse history?</th>
                <th>Can save or replace a session?</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Default</td>
                <td>Yes, when eligible</td>
                <td>Yes, except for automatic read-only branches</td>
              </tr>
              <tr>
                <td><code>imc_readonly: true</code></td>
                <td>Eligible text conversation history already in RAM</td>
                <td>No</td>
              </tr>
              <tr>
                <td><code>imc_ignore: true</code></td>
                <td>No</td>
                <td>No</td>
              </tr>
            </tbody>
          </table>
          <p>For example, an application can generate a title without adding the title request to the main conversation. Send the same model ID, original messages, and assistant reply, then append the title instruction. This abbreviated <code>POST /v1/chat/completions</code> example shows the request format. In practice, send the full original text so the shared prefix can meet the cache minimum.</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "imc_readonly": true,
  "messages": [
    { "role": "user", "content": "Explain the worker pool in this Go file." },
    {
      "role": "assistant",
      "content": "The workers read jobs until the input channel closes."
    },
    {
      "role": "user",
      "content": "Give this conversation a title in five words or fewer."
    }
  ]
}`}</code></pre>
          <p>A read-only request can use an earlier rollback point, but it does not use the separate System cache or load a conversation from persistent storage. If the matching history is no longer available when the request runs, Kronk processes the full prompt without creating or evicting a session. Media requests with <code>imc_readonly: true</code> bypass IMC entirely.</p>
          <p>Use <code>imc_ignore: true</code> for a one-shot task or to measure performance without reuse. It takes precedence over <code>imc_readonly</code> for both text and media. Existing sessions and persistent records remain unchanged. An ignored request can still displace temporary history in the slot it uses. See <a href="https://www.kronkai.com/manual#108-cache-control">Chapter 10 §10.8</a>.</p>
          <h3 id="56-session-capacity-and-memory">5.6 Session Capacity and Memory</h3>
          <p>A <strong>session</strong> holds reusable conversation history. A <strong>slot</strong> runs one request at a time. Keeping a conversation cached does not reserve a slot, and a cache hit still requires admission and execution capacity.</p>
          <p>By default, the number of working sessions equals <code>nseq-max × queue-depth</code> after defaults apply. Kronk can retain the same number of separate System entries. Several conversations can share one System entry.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th><code>nseq-max</code></th>
                <th><code>queue-depth</code></th>
                <th><code>imc-session-capacity</code></th>
                <th>Running requests</th>
                <th>Admitted requests</th>
                <th>Working sessions</th>
                <th>System entries</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>2</td>
                <td>1</td>
                <td>Omitted</td>
                <td>2</td>
                <td>2</td>
                <td>2</td>
                <td>2</td>
              </tr>
              <tr>
                <td>2</td>
                <td>2</td>
                <td><code>0</code></td>
                <td>2</td>
                <td>4</td>
                <td>4</td>
                <td>4</td>
              </tr>
              <tr>
                <td>2</td>
                <td>2</td>
                <td><code>8</code></td>
                <td>2</td>
                <td>4</td>
                <td>8</td>
                <td>8</td>
              </tr>
            </tbody>
          </table>
          <p>These are maximum counts. When the cache fills, a new conversation can replace the least recently used available entry. If clients often return to conversations that have already been replaced, increase <code>imc-session-capacity</code> rather than increasing <code>nseq-max</code> just to keep more history. <a href="https://www.kronkai.com/manual#chapter-4-batch-processing">Chapter 4</a> covers admission, waiting, and execution limits.</p>
          <p>Session capacity limits the number of entries, not their size in bytes. Budget host RAM for the longest conversations you expect to keep available together. Memory use depends on the model, cache precision, conversation length, and how many entries have been used. System entries, earlier checkpoints, and some <a href="https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp">MTP configurations</a> can require additional RAM.</p>
          <p>Each slot can hold one reasoning recovery point in up to 96 MiB of additional host RAM. This point lasts only while the slot holds the matching live sequence. It does not occupy a session entry or survive a restart.</p>
          <p>Memory use grows as conversations grow. A shorter replacement conversation or a long idle period does not guarantee that memory use will fall. Kronk can reuse allocated memory, and the operating system may not report an immediate decrease even after Kronk releases it.</p>
          <h3 id="57-configuration-and-persistence">5.7 Configuration and Persistence</h3>
          <p>Configure IMC under the requested model ID in <code>~/.kronk/models/model_config.yaml</code>. Restart the server after changing the file.</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  unsloth/Qwen3-1.7B-UD-Q8_K_XL:
    nseq-max: 2
    queue-depth: 2
    incremental-cache: true
    cache-min-tokens: 100
    imc-session-capacity: 8`}</code></pre>
          <p>This configuration can keep eight conversations available while admitting up to four requests and running two at a time.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Setting</th>
                <th>Default</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>incremental-cache</code></td>
                <td><code>true</code> for ordinary generation</td>
                <td>Set to <code>false</code> to disable IMC for the model.</td>
              </tr>
              <tr>
                <td><code>cache-min-tokens</code></td>
                <td><code>100</code></td>
                <td>Minimum reusable text prompt length. Zero or negative values select the default.</td>
              </tr>
              <tr>
                <td><code>imc-session-capacity</code></td>
                <td>Admission limit</td>
                <td>Omit or set to <code>0</code> to use the default. A positive value must be at least <code>nseq-max × queue-depth</code>.</td>
              </tr>
            </tbody>
          </table>
          <p>The text minimum applies to the reusable portion of the formatted prompt, excluding material needed only to begin the next response. A text request below the minimum still runs but does not create or reuse an IMC session. The minimum also applies separately to system prompts and rollback points.</p>
          <h4 id="what-survives-a-restart">What survives a restart</h4>
          <p>The model server keeps its built-in cache in RAM. Unloading the model or restarting the server clears that history. There is no model YAML setting for durable IMC storage.</p>
          <p>Applications that embed the SDK can supply persistent storage in addition to the working RAM cache. With a durable store, a later request can recover compatible conversation history after a model unload or process restart. Unloading a model does not delete the application's saved records. Separate System entries and rollback points remain RAM-only.</p>
          <p>Persistence is best effort. A saved record may be unavailable, incompatible, or too large to recover. Storage operations default to a five-second timeout and a 4 GiB limit on the combined uncompressed data per record. Slow storage can delay other requests. Kronk does not retry failed saves in the background.</p>
          <p>The application controls access to saved records, their lifetime, and their separation by user or tenant. <strong>Separate storage namespaces do not isolate in-memory cache matching within a shared model instance.</strong> Do not use IMC as the application's conversation database or as an access-control boundary.</p>
          <h3 id="58-invalidation-and-limitations">5.8 Invalidation and Limitations</h3>
          <p>A cache miss normally means more prompt processing. It does not mean the request failed or that Kronk deleted every earlier conversation. A different branch, an earlier checkpoint, or the system prompt may still be reusable.</p>
          <ul>
            <li>A different model or an incompatible configuration can prevent reuse of previously saved history.</li>
            <li>If the template changes the beginning of the prompt when preparing it for generation, Kronk can bypass caching. Media formatting can also prevent reuse even when the original image or audio is unchanged.</li>
            <li>A failure to recover selected model state can fail the request. A later request with the full history can rebuild the affected entry.</li>
            <li>If the main model can reuse its history but the speculative model cannot, generation can continue without speculative decoding for that request.</li>
          </ul>
          <p>Short, unrelated prompts often gain little from IMC. Formatting the full conversation and recovering cached history still take time. Compare repeated turns with and without reuse before changing the model-wide setting.</p>
          <h3 id="59-measuring-and-troubleshooting-cache-reuse">5.9 Measuring and Troubleshooting Cache Reuse</h3>
          <p>For Chat Completions, start with <code>usage.prompt_tokens_details.cached_tokens</code>. It reports how many prompt tokens Kronk actually reused. For example, an abbreviated response might contain:</p>
          <pre className="code-block"><code className="language-json">{`{
  "usage": {
    "prompt_tokens": 4200,
    "prompt_tokens_details": { "cached_tokens": 3800 },
    "completion_tokens": 150,
    "total_tokens": 4350
  }
}`}</code></pre>
          <p>Kronk reused 3800 of 4200 prompt tokens, leaving 400 uncached. All 4200 prompt tokens count toward context usage. The 150 output tokens bring the total to 4350. Do not add the cached tokens a second time.</p>
          <p>In the <code>batch-engine</code> logs, <code>imc_active</code> can be true even on a cold build. Check <code>slot-finished</code> for the result: <code>imc_cache_hit</code> is true when <code>imc_actual_reused_tokens</code> is positive. <code>imc_reuse_source</code> tells you whether Kronk continued a live sequence (<code>resident</code>), resumed from a reasoning recovery point (<code>resident-recovery</code>), restored a conversation checkpoint (<code>checkpoint</code>) or a system prompt (<code>system</code>), or reused nothing (<code>none</code>).</p>
          <p><code>resident-recovery-captured</code> records a save, not a cache hit. Look for <code>imc-resident-recovery-hit</code> on the follow-up. Subtract <code>fallback_position</code> from <code>reused_input_tokens</code> to see how many extra tokens Kronk reused. <code>resident-recovery-skipped</code> means the save failed. <code>resident-recovery-failed</code> means Kronk could not restore the point and must fall back to ordinary IMC.</p>
          <p>For text requests eligible for resident reuse, <code>imc-resident-miss</code> reports how many of the slot's <code>resident_tokens</code> match the start of the new prompt (<code>common_prefix_tokens</code>). <code>required_rewind_tokens</code> counts how many resident tokens Kronk would have to discard to reach a usable boundary. This can include matching tokens beyond the stable prefix.</p>
          <p><code>fallback_position</code> is where prefill starts instead. <code>input_tokens_to_decode</code> counts all remaining prompt tokens. <code>additional_prefill_tokens</code> counts only the extra work compared with resuming at the matching stable boundary. For example, a one-token rewind with 10,000 extra prefill tokens means a small rewind could save substantial work if the model supported it.</p>
          <p>To check reuse, send a long text prompt, wait for the response, then send the full conversation with the response and a follow-up question. Compare the cached token count and <code>usage.time_to_first_token_ms</code> with the same follow-up sent using <code>imc_ignore: true</code>. Keep the model, prompt, and load comparable. For streaming Chat Completions, request usage with <code>stream_options.include_usage: true</code>.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Symptom</th>
                <th>What to check</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Cached tokens stay at zero</td>
                <td>Check <code>incremental-cache</code>, the text minimum, request flags, and whether the client resends the complete history.</td>
              </tr>
              <tr>
                <td>Reuse disappears between turns</td>
                <td>Compare earlier messages, tool definitions, template settings, and media. Check whether the model unloaded or other conversations displaced the entry.</td>
              </tr>
              <tr>
                <td>Many tokens are cached but the first token is slow</td>
                <td>Compare admission and slot waits, prompt preparation, media processing, and cache recovery time.</td>
              </tr>
              <tr>
                <td>Host memory grows across conversations</td>
                <td>Check active and idle session sizes, capacity, conversation length, and MTP use.</td>
              </tr>
              <tr>
                <td>Background requests change the main conversation's cache</td>
                <td>Use <code>imc_readonly</code> for eligible text reuse or <code>imc_ignore</code> for a complete bypass.</td>
              </tr>
              <tr>
                <td>Reuse disappears after restart</td>
                <td>The server's built-in cache is temporary. SDK applications should check storage availability and model compatibility.</td>
              </tr>
            </tbody>
          </table>
          <p>The BUI's <strong>IMC Sessions</strong> page shows working sessions and System entries on separate tabs. It shows current entries, not a history of every conversation. Use it to compare retained conversations with capacity. Use response usage to check individual requests, since a planned match in the logs does not guarantee actual reuse. See <a href="https://www.kronkai.com/manual#chapter-15-observability">Chapter 15</a> for session metrics, logs, and tracing.</p>
          <hr />
          <h2 id="chapter-6-speculative-decoding-and-mtp">Chapter 6: Speculative Decoding and MTP</h2>
          <h3 id="61-understanding-speculative-decoding">6.1 Understanding Speculative Decoding</h3>
          <p>Speculative decoding can speed up generation by letting a <strong>drafter</strong> suggest several tokens at a time. The <strong>target</strong> is the model you asked to generate the response. It decides which suggestions to accept. Your application still sends its usual chat or Responses request to the target.</p>
          <p>For example, suppose the prompt ends with “The capital of France is”. The drafter suggests four more words, and the target agrees with the first three. The example uses words for clarity. A word can span several tokens.</p>
          <pre className="code-block"><code className="language-diagram">{`Drafter suggests     Paris    and    it    has
                       │       │      │      │
Target accepts         ✓       ✓      ✓      ✗
                                             │
Target supplies                             is

Response so far      The capital of France is Paris and it is`}</code></pre>
          <p>The target can reject the first suggestion or accept several in a row. If it accepts them all, it can supply another token. Stop conditions and output limits still apply, even partway through a group of suggestions.</p>
          <p>Drafting costs time and memory. It helps when the work saved by accepting suggestions outweighs the cost of making and checking them. Start with <code>auto</code>, then compare it with <code>disabled</code> on your own workload before deciding whether to keep it enabled.</p>
          <h3 id="62-choosing-a-speculation-method">6.2 Choosing a Speculation Method</h3>
          <p>Kronk supports four methods. A <strong>companion</strong> is an additional file designed for a particular target. Multi-Token Prediction (MTP) can use either a prediction head included in the target GGUF or a matching companion.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Method</th>
                <th>What you need</th>
                <th>Concurrent requests</th>
                <th>Media drafting</th>
                <th>Default <code>ndraft</code></th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Classic</td>
                <td>A separate, tokenizer-compatible draft model</td>
                <td>One slot</td>
                <td>No</td>
                <td>5</td>
              </tr>
              <tr>
                <td>MTP</td>
                <td>A supported embedded head or MTP companion</td>
                <td>Multiple slots</td>
                <td>On compatible models</td>
                <td>3</td>
              </tr>
              <tr>
                <td>DFlash2</td>
                <td>A matching DFlash2 companion</td>
                <td>Multiple slots</td>
                <td>No</td>
                <td>3</td>
              </tr>
              <tr>
                <td>DSpark</td>
                <td>A matching DSpark companion</td>
                <td>Multiple slots</td>
                <td>No</td>
                <td>3</td>
              </tr>
            </tbody>
          </table>
          <p>If your catalog entry already provides a compatible drafter, try it first. For a workload that includes images or audio, MTP is the only method that can also draft on media requests. DFlash2 and DSpark support text requests on compatible targets, but their companions are not interchangeable.</p>
          <p>Consider classic drafting when the target has no suitable built-in or companion option and you can dedicate the model to one execution slot. Choose a draft that costs substantially less to run than the target. Both models must use the same tokenizer and token IDs. Kronk rejects different vocabulary sizes, but equal sizes or similar model names alone do not establish compatibility.</p>
          <p>All four methods require additional resources. A classic draft loads another model and its context. Even an embedded MTP head needs memory and compute. If concurrent throughput matters, compare the number of requests completed per minute as well as the speed of a single response.</p>
          <h3 id="63-automatic-selection-and-model-compatibility">6.3 Automatic Selection and Model Compatibility</h3>
          <p>The model-level <code>speculation</code> setting controls which method Kronk selects when it loads the target. Only one drafter can be active for a loaded model.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th><code>speculation</code></th>
                <th>Behavior at model load</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>auto</code> (default)</td>
                <td>Prefer a configured classic draft, then companion MTP, embedded MTP, and finally the selected DFlash2 or DSpark companion. Otherwise run the target alone.</td>
              </tr>
              <tr>
                <td><code>disabled</code></td>
                <td>Run the target alone, even when draft files remain installed.</td>
              </tr>
              <tr>
                <td><code>classic</code></td>
                <td>Require a separate draft specified by <code>draft-model.model-id</code> and <code>nseq-max: 1</code>.</td>
              </tr>
              <tr>
                <td><code>mtp</code></td>
                <td>Require a compatible MTP companion or embedded head.</td>
              </tr>
              <tr>
                <td><code>dflash2</code></td>
                <td>Require a compatible DFlash2 companion.</td>
              </tr>
              <tr>
                <td><code>dspark</code></td>
                <td>Require a compatible DSpark companion.</td>
              </tr>
            </tbody>
          </table>
          <p>When both DFlash2 and DSpark match and the catalog has not selected one, Kronk prefers DFlash2. Set <code>speculation: dspark</code> to use an installed DSpark companion instead.</p>
          <p><strong>Requiring a method makes a missing or incompatible drafter a model-load error.</strong> Do not supply a classic <code>draft-model.model-id</code> when requiring MTP, DFlash2, or DSpark. Automatic selection can skip an unsupported method, but errors loading an already selected drafter can still prevent the model from loading. A successful load does not guarantee drafting on every request.</p>
          <h4 id="mtp-compatibility">MTP compatibility</h4>
          <p>Check the exact downloaded GGUF and the installed llama.cpp library. Some files retain MTP metadata even though the publisher removed the prediction weights. Neither an MTP filename nor a larger <code>ndraft</code> supplies missing weights. If the library lacks MTP support, <code>auto</code> can run the target alone; <code>speculation: mtp</code> fails to load it.</p>
          <p><code>ndraft</code> limits proposed tokens per round. Supported Qwen, NemoChonk, and Nemotron models reuse one MTP block for every proposal, so <code>ndraft: 3</code> does not require three blocks. A Gemma4 assistant runs all its layers for each proposal.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Target</th>
                <th>What to look for</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Qwen3.5 and Qwen3.6</td>
                <td>A GGUF that retains the supported embedded MTP head.</td>
              </tr>
              <tr>
                <td>Qwen3.8-27B</td>
                <td>A compatible companion, available under <code>MTP/</code> in supported repositories.</td>
              </tr>
              <tr>
                <td>Qwen3.8 Flash Next (<code>qwen4exp</code>)</td>
                <td>An embedded head or self-contained MTP companion. Companions that depend on shared target tensors are incompatible.</td>
              </tr>
              <tr>
                <td>Gemma4</td>
                <td>The matching model-specific MTP assistant.</td>
              </tr>
              <tr>
                <td>NVIDIA Nemotron 3 Super (<code>nemotron_h_moe</code>)</td>
                <td>Embedded MTP. Separate Nemotron MTPv2 companions and Nemotron Puzzle MTP are unsupported.</td>
              </tr>
              <tr>
                <td>NemoChonk Nano (<code>nemochonk</code>)</td>
                <td>Separate MTP companion only. For Nano 95B A7B Preview MXFP4, use <code>mtp-NemoChonk-Nano-95B-A7B-Preview-MXFP4.gguf</code>.</td>
              </tr>
              <tr>
                <td>GLM5 Next</td>
                <td>Runs target-only in <code>auto</code> without another drafter. Requiring <code>mtp</code> fails.</td>
              </tr>
            </tbody>
          </table>
          <p>On a fresh Hugging Face pull, Kronk can discover an MTP companion at the repository root or under <code>MTP/</code>. If it confirms a supported embedded head, it skips the automatically discovered MTP companion. An explicit catalog selection or pull override still requests the companion. This does not remove existing downloads. When both are available at load time, <code>auto</code> prefers the selected compatible companion over the embedded head.</p>
          <h4 id="dflash2-compatibility">DFlash2 compatibility</h4>
          <p>Use a DFlash2 companion trained for the exact target model and version. Kronk accepts text generation models that expose the layer inputs the companion needs. The embedding widths and token IDs must match. A file named <code>dflash-</code> can also be an older DFlash variant, which is incompatible.</p>
          <p>For example, <code>unsloth/Muse-Glimmer-1.5-30B-Q8_0</code> pairs with <code>dflash/dflash-Muse-Glimmer-1.5-30B-Q8_0.gguf</code> in the same repository. Use <code>speculation: dflash2</code> to require the companion at load time. With <code>auto</code>, Kronk can skip an incompatible companion and run the target alone.</p>
          <h4 id="inkling-2-mini-companions">Inkling-2-Mini companions</h4>
          <p>The shipped catalog selects the BF16 DFlash2 companion from <code>maternion/Inkling-2-Mini-DFlash2-GGUF</code> for both <code>ggml-org/Inkling-2-Mini-Q8_0</code> and <code>unsloth/Inkling-2-Mini-UD-Q8_K_XL</code>. The installed companion filename follows the target name, but the companion remains BF16 for both targets. Both combinations have been exercised on Metal. Do not assume the same results on other backends or with other DFlash-family files.</p>
          <p>DSpark has been validated on CPU and Metal with <code>Inkling-2-Mini-Q8_0.gguf</code> from <code>ggml-org/Inkling-2-Mini-GGUF</code> and <code>dspark-Inkling-2-Mini-Q8_0.gguf</code>. That pairing does not establish compatibility with other quantizations, CUDA, or Vulkan. Select the DSpark companion explicitly instead of relying on the catalog's DFlash2 selection.</p>
          <p>For DFlash2 and DSpark, <code>device_rows[true]</code> at load time means the companion reads features directly from the target's backend. If it needs a different layer order or cannot read that buffer, Kronk copies features through host memory instead. <code>device_rows[false]</code> still allows drafting. To compare the two paths, start the server with <code>LLAMA_DFLASH_DEV=0</code> to force host copies. Unset it and restart the server to restore automatic selection.</p>
          <p>DFlash2 needs its own KV cache. With the default <code>ndraft: 3</code>, Kronk estimates up to four output rows per slot: the current token and three proposals. Lowering <code>ndraft</code> reduces proposal storage, but the native graph still needs space for a full microbatch. The estimate counts target feature storage once on unified memory and keeps an allowance for host fallback.</p>
          <h3 id="64-configuring-speculative-decoding">6.4 Configuring Speculative Decoding</h3>
          <p>Set <code>speculation</code> and <code>draft-model</code> under the <strong>target model ID</strong> in <code>~/.kronk/models/model_config.yaml</code>. Replace placeholder IDs with installed IDs from <code>kronk model list</code>. Each YAML example below is a separate configuration. If you already have a file, edit the matching entry under <code>models</code> and restart the server. These settings do not belong in a chat request. See <a href="https://www.kronkai.com/manual#chapter-3-model-configuration">Chapter 3</a> for the complete file format.</p>
          <h4 id="use-automatic-selection-or-require-mtp">Use automatic selection or require MTP</h4>
          <p>For a supported embedded head or catalog-provided companion, start without a <code>speculation</code> or <code>draft-model</code> setting. To keep automatic selection but raise the proposal limit to six, supply only <code>ndraft</code>:</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  some-provider/target-model:
    draft-model:
      ndraft: 6`}</code></pre>
          <p>This changes the ceiling for MTP, DFlash2, or DSpark, whichever Kronk selects. It has no effect if the target runs alone. To require MTP and use its default proposal count instead:</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  some-provider/target-model:
    speculation: mtp`}</code></pre>
          <h4 id="select-a-classic-draft">Select a classic draft</h4>
          <p>Download both models first. Adding <code>model-id</code> selects a classic draft in <code>auto</code> mode. It also limits the target to one slot. The following example makes that choice explicit:</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  some-provider/target-model:
    speculation: classic
    nseq-max: 1
    draft-model:
      model-id: some-provider/compatible-draft-model
      ndraft: 5`}</code></pre>
          <h4 id="download-and-require-dflash2">Download and require DFlash2</h4>
          <p>With the server stopped, pull the catalog target, its projector, and the matching DFlash2 companion into the local model store:</p>
          <pre className="code-block"><code className="language-shell">{`kronk model pull ggml-org/Inkling-2-Mini-Q8_0 --local`}</code></pre>
          <p>Omit <code>--local</code> to pull through a running server. The catalog installs <code>Inkling-2-Mini-DFlash2-Draft-BF16.gguf</code> as <code>dflash2-Inkling-2-Mini-Q8_0.gguf</code>. The default <code>auto</code> setting uses the compatible companion with up to three proposals. To require DFlash2 and request up to five:</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  ggml-org/Inkling-2-Mini-Q8_0:
    speculation: dflash2
    draft-model:
      ndraft: 5`}</code></pre>
          <h4 id="select-dspark-instead">Select DSpark instead</h4>
          <p>Changing <code>speculation</code> alone cannot turn a DFlash2 file into a DSpark companion. To select DSpark at download time, supply both the companion method and its URL:</p>
          <pre className="code-block"><code className="language-shell">{`kronk model pull ggml-org/Inkling-2-Mini-Q8_0 --local \\
  --draft-method dspark \\
  --draft https://huggingface.co/unsloth/Inkling-2-Mini-GGUF/resolve/main/dspark-Inkling-2-Mini-Q8_0.gguf`}</code></pre>
          <p>Require the matching method in the target entry:</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  ggml-org/Inkling-2-Mini-Q8_0:
    speculation: dspark`}</code></pre>
          <p>See <a href="https://www.kronkai.com/manual#86-catalog-operations">Chapter 8 §8.6</a> for catalog selection and companion overrides.</p>
          <h4 id="run-the-target-alone">Run the target alone</h4>
          <p>Keep the same downloaded files and set <code>speculation: disabled</code> for a baseline. Preserve any unrelated model settings in your existing entry.</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  ggml-org/Inkling-2-Mini-Q8_0:
    speculation: disabled`}</code></pre>
          <h3 id="65-draft-size-and-performance-trade-offs">6.5 Draft Size and Performance Trade-offs</h3>
          <p><code>ndraft</code> sets the maximum number of suggestions the drafter can make at a time. A larger value can help when the target frequently accepts several suggestions in a row. It can also waste work and increase memory use when the target often rejects the first few suggestions.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th><code>ndraft</code></th>
                <th>Classic separate model</th>
                <th>MTP, DFlash2, or DSpark count-only override</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Omitted or <code>0</code></td>
                <td>5</td>
                <td>3</td>
              </tr>
              <tr>
                <td>Positive</td>
                <td>Requested ceiling</td>
                <td>Requested ceiling, subject to companion limits</td>
              </tr>
              <tr>
                <td>Negative</td>
                <td>Uses the default of 5</td>
                <td>Rejected when drafting is enabled</td>
              </tr>
            </tbody>
          </table>
          <p><strong>Use <code>speculation: disabled</code> to turn drafting off.</strong> A zero count selects the default. DFlash2 and DSpark also cap the count at the companion's trained limit. For example, requesting ten proposals from a companion trained for seven still allows at most seven. Remaining context, output limits, and batch capacity can reduce the actual count further.</p>
          <p>Classic drafting adapts within a request. When acceptance drops, Kronk can reduce the count or temporarily stop drafting. It periodically tries again and starts each new request with independent acceptance history. MTP, DFlash2, and DSpark do not automatically tune the ceiling based on acceptance.</p>
          <p>Try different values on representative tasks. A count that works well for source code may perform poorly for prose or structured output. Keep the change only if the workload gets faster within your memory budget.</p>
          <h3 id="66-sampling-media-and-message-caching">6.6 Sampling, Media, and Message Caching</h3>
          <p>Classic, DFlash2, and DSpark requests run target-only when they use grammar constraints, Adaptive-P, DRY, XTC, nonzero frequency or presence penalties, or a <code>repeat_penalty</code> other than <code>1.0</code>. Check the model's sampling defaults as well as the request. DFlash2 and DSpark support greedy text (<code>temperature: 0</code>) and positive temperatures with <code>top_k</code>, <code>top_p</code>, <code>min_p</code>, and token suppression.</p>
          <p>MTP does not have those same sampling restrictions. At positive temperatures, the target still uses the request's sampling settings, but MTP does not guarantee the same output distribution as target-only sampling. A fixed <code>seed</code> does not guarantee identical output across speculation methods, batch sizes, or backends. See <a href="https://www.kronkai.com/manual#chapter-10-request-parameters">Chapter 10</a> for sampling and repeatability.</p>
          <p>Classic, DFlash2, and DSpark do not draft on media requests, even when the target supports images or the media was cached. Compatible MTP models can draft on media requests. If MTP cannot continue with the supplied media, the target can still generate the response. See <a href="https://www.kronkai.com/manual#chapter-11-multimodal-models">Chapter 11</a>.</p>
          <p><strong>Prompt reuse and drafting are independent benefits.</strong> A follow-up can reuse conversation history and continue drafting, or reuse the prompt while generating the answer with the target alone. Check <code>cached_tokens</code> under <code>usage.prompt_tokens_details</code> for prompt reuse and <code>usage.draft_tokens</code> for drafting. See <a href="https://www.kronkai.com/manual#chapter-5-message-caching">Chapter 5</a> for cache controls and read-only branches.</p>
          <h3 id="67-measuring-performance">6.7 Measuring Performance</h3>
          <p>With the server running, send this text request using the same Inkling target for both the baseline and the enabled method. Add <code>-H "Authorization: Bearer $KRONK_TOKEN"</code> if inference requires authentication.</p>
          <pre className="code-block"><code className="language-shell">{`curl -sS http://localhost:11435/v1/chat/completions \\
  -H 'Content-Type: application/json' \\
  -d '{
    "model": "ggml-org/Inkling-2-Mini-Q8_0",
    "messages": [{"role": "user", "content": "Explain why the sky is blue and how sunsets change its color."}],
    "temperature": 0.7,
    "top_k": 20,
    "top_p": 0.95,
    "min_p": 0.0,
    "repeat_penalty": 1.0,
    "frequency_penalty": 0.0,
    "presence_penalty": 0.0,
    "imc_ignore": true,
    "seed": 42,
    "max_tokens": 256,
    "stream": false
  }'`}</code></pre>
          <p>Chat Completions and SDK chat report draft statistics in <code>usage</code>. For streaming Chat Completions, set <code>stream_options.include_usage</code> to <code>true</code>. The Responses API does not include these draft statistics. Here is an illustrative excerpt, not a measured result from the command above:</p>
          <pre className="code-block"><code className="language-json">{`{
  "usage": {
    "completion_tokens": 200,
    "draft_tokens": 150,
    "draft_accepted_tokens": 120,
    "draft_acceptance_rate": 0.8,
    "draft_coverage": 0.9,
    "tokens_per_second": 85.2,
    "time_to_first_token_ms": 340
  }
}`}</code></pre>
          <p><strong>Acceptance</strong> measures how often the target accepted a suggestion: 120 of 150 proposals, or 80%. <strong>Coverage</strong> measures how much output came from rounds that used drafting: 180 of 200 output positions, or 90%. Coverage includes tokens the target supplied during those rounds. High acceptance with low coverage means drafting affected little of the answer.</p>
          <p>For requests with DFlash2 draft tokens, the <code>slot-finished</code> log reports <code>dflash2_rounds</code> and cumulative generation times, excluding prompt prefill. <code>dflash2_proposal</code> excludes the time spent choosing tokens (<code>dflash2_selector</code>). <code>dflash2_verify</code>, <code>dflash2_injection</code>, and <code>dflash2_rollback</code> measure checking proposals, updating the companion with accepted rows, and rolling back the target. Both <code>dflash2_target_decode</code> and <code>dflash2_injection</code> include time spent on shared batches. Adding them across slots can count the same work twice.</p>
          <p>When several slots contribute accepted rows, <code>dflash2_batched_injections</code> counts the shared injections that included this request, and <code>dflash2_batched_injection_rows</code> counts its rows, including the current token. Sum <code>dflash2_injection_decodes_saved</code> across requests to count avoided submissions. For example, four slots sharing one injection save three submissions.</p>
          <p>Zero-valued draft fields can be absent. A positive <code>draft_tokens</code> count shows that drafting ran, but only a comparison can show whether it helped.</p>
          <ol>
            <li>Run with <code>speculation: disabled</code>. Warm the loaded model before timing it.</li>
            <li>Repeat a representative mix of prompts at the expected concurrency. Record generation speed, first-token and total latency, throughput, and memory.</li>
            <li>Enable the method, restart the server, warm the model again, and repeat with the same hardware, target, context window, slot count, and sampling settings.</li>
            <li>Use <code>imc_ignore: true</code> in both runs to isolate generation. If users depend on cached conversations, also compare equivalent multi-turn requests with normal caching enabled.</li>
          </ol>
          <p>For example, these <strong>illustrative numbers</strong> show why response length matters:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Measurement</th>
                <th>Disabled</th>
                <th>Enabled</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Generation speed</td>
                <td>70 tokens/s</td>
                <td>85.2 tokens/s</td>
              </tr>
              <tr>
                <td>Time to first token</td>
                <td>300 ms</td>
                <td>340 ms</td>
              </tr>
              <tr>
                <td>Draft acceptance</td>
                <td>N/A</td>
                <td>80%</td>
              </tr>
              <tr>
                <td>Draft coverage</td>
                <td>N/A</td>
                <td>90%</td>
              </tr>
            </tbody>
          </table>
          <p>Generation is about 22% faster, but the first token arrives 40 ms later. A long answer can benefit while a short reply may finish sooner with drafting disabled. Compare total response time for the tasks users run.</p>
          <h3 id="68-limitations-and-troubleshooting">6.8 Limitations and Troubleshooting</h3>
          <p>Check startup logs to see which method loaded. Then inspect each request's draft counts and <code>usage.draft_disable_reason</code> when present. A reason can describe the first problem encountered even if several restrictions apply.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Symptom or reason</th>
                <th>What to check</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Required method fails to load</td>
                <td>Verify the exact target, companion, installed libraries, and method. Remove conflicting classic <code>model-id</code> settings.</td>
              </tr>
              <tr>
                <td>Classic draft rejected with multiple slots</td>
                <td>Set <code>nseq-max: 1</code> or choose a compatible multi-slot method.</td>
              </tr>
              <tr>
                <td>No draft tokens</td>
                <td>Check whether <code>auto</code> found a drafter, whether the response was very short, and whether sampling or media prevented drafting. Classic can skip drafting without an explicit reason.</td>
              </tr>
              <tr>
                <td><code>unsupported-sampling</code></td>
                <td>Check the effective sampling settings against the DFlash2 and DSpark restrictions in §6.6.</td>
              </tr>
              <tr>
                <td><code>unsupported-media</code></td>
                <td>DFlash2 or DSpark received media. Try a text-only request.</td>
              </tr>
              <tr>
                <td><code>imc-hit</code></td>
                <td>MTP could not resume from the cached history. The target can still reuse the prompt.</td>
              </tr>
              <tr>
                <td><code>accepted-prefix-unavailable</code></td>
                <td>DFlash2 or DSpark could not continue from the available history. Compare with an uncached request.</td>
              </tr>
              <tr>
                <td><code>sync-error</code></td>
                <td>MTP could not continue reliably. Check the completion logs for the affected request.</td>
              </tr>
              <tr>
                <td>High acceptance but little speedup</td>
                <td>Check coverage, try a smaller <code>ndraft</code>, and compare throughput with the target alone.</td>
              </tr>
              <tr>
                <td>Fast generation but slow responses</td>
                <td>Compare prompt length, cache reuse, and waiting time using <a href="https://www.kronkai.com/manual#chapter-4-batch-processing">Chapter 4</a>.</td>
              </tr>
              <tr>
                <td>Memory pressure after enabling drafting</td>
                <td>Compare memory with <code>disabled</code>, reduce the proposal ceiling, or choose a smaller compatible drafter.</td>
              </tr>
            </tbody>
          </table>
          <p>When only the drafter becomes unavailable, Kronk can continue with the target alone for that request. If the target itself cannot safely resume, Kronk fails the request. See <a href="https://www.kronkai.com/manual#chapter-15-observability">Chapter 15</a> for logging and metrics configuration.</p>
          <hr />
          <h2 id="chapter-7-yarn-extended-context">Chapter 7: YaRN Extended Context</h2>
          <h3 id="71-understanding-extended-context">7.1 Understanding Extended Context</h3>
          <p>Increasing <code>context-window</code> gives a request more room for input and output. It does not guarantee that the model can recall a fact near the beginning of a long document or connect it to a fact near the end.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Term</th>
                <th>Meaning</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Native context</td>
                <td>The length the model supports without additional scaling.</td>
              </tr>
              <tr>
                <td>Configured context</td>
                <td>The token capacity Kronk makes available to each request through <code>context-window</code>.</td>
              </tr>
              <tr>
                <td>Extended context</td>
                <td>A length beyond the native context that a model can use with a supported scaling method.</td>
              </tr>
            </tbody>
          </table>
          <p>Models that use Rotary Position Embeddings (RoPE) rely on position information to interpret a sequence. YaRN is a RoPE scaling method that helps supported models interpret positions beyond their native context. <strong>YaRN does not increase <code>context-window</code>, and increasing <code>context-window</code> does not enable YaRN.</strong> Choose the capacity and scaling method together.</p>
          <h3 id="72-when-to-use-yarn">7.2 When to Use YaRN</h3>
          <p>Count the formatted prompt and the output you need. If they fit within the native context, start with the model's defaults. If they exceed it, check the documentation for the exact model and downloaded GGUF before choosing a larger window.</p>
          <ul>
            <li>If the GGUF already specifies the recommended scaling, configure the required window and leave the scaling overrides out.</li>
            <li>If the provider recommends explicit YaRN settings, choose the smallest supported extension that covers the request and fits in memory.</li>
            <li>If the provider does not document a suitable extension, shorten the input or choose a model with a longer native context. RoPE support alone does not establish YaRN compatibility.</li>
          </ul>
          <p>Kronk uses static YaRN. The configured scale applies even to short prompts and can reduce their quality. If only some requests need extended context, consider separate <a href="#75-native-and-extended-context-variants">model variants</a>.</p>
          <h3 id="73-choosing-a-scaling-factor">7.3 Choosing a Scaling Factor</h3>
          <p>The <a href="https://huggingface.co/Qwen/Qwen3-8B#processing-long-texts">Qwen3-8B model documentation</a> identifies 32,768 tokens as the native context and reports validation up to 131,072 tokens with YaRN. Use 32,768 as the original context for this model, even if its configuration lists a higher maximum length.</p>
          <p>Kronk takes the <strong>reciprocal</strong> of the provider's extension factor as <code>rope-freq-scale</code>. For a factor of 4, enter 1 ÷ 4 = <code>0.25</code>, not <code>4</code>. Kronk does not calculate this value from <code>context-window</code>.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Qwen3-8B context</th>
                <th>Extension factor</th>
                <th><code>rope-freq-scale</code></th>
                <th><code>yarn-orig-ctx</code></th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>32,768 tokens</td>
                <td>Native</td>
                <td>Omit</td>
                <td>Omit</td>
              </tr>
              <tr>
                <td>65,536 tokens</td>
                <td>2×</td>
                <td><code>0.5</code></td>
                <td><code>32768</code></td>
              </tr>
              <tr>
                <td>131,072 tokens</td>
                <td>4×</td>
                <td><code>0.25</code></td>
                <td><code>32768</code></td>
              </tr>
            </tbody>
          </table>
          <p>For a workload that fits in 65,536 tokens, try 2× before 4×. Keep <code>yarn-orig-ctx</code> at the original length in both cases. The arithmetic converts a supported factor into a setting. It cannot tell you which factors work for a different model.</p>
          <h3 id="74-configuring-yarn">7.4 Configuring YaRN</h3>
          <p>Run <code>kronk model list</code> and replace <code>owner/Qwen3-8B-GGUF</code> with the installed Qwen3-8B model ID. Choose one example below for <code>~/.kronk/models/model_config.yaml</code>. If the file already exists, update the matching entry under <code>models</code> and preserve the other entries. Restart the server after editing the file.</p>
          <p>For a 2× extension to 65,536 tokens:</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  owner/Qwen3-8B-GGUF:
    context-window: 65536
    rope-scaling-type: yarn
    rope-freq-scale: 0.5
    yarn-orig-ctx: 32768`}</code></pre>
          <p>For a 4× extension to 131,072 tokens:</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  owner/Qwen3-8B-GGUF:
    context-window: 131072
    rope-scaling-type: yarn
    rope-freq-scale: 0.25
    yarn-orig-ctx: 32768`}</code></pre>
          <h4 id="scaling-methods-and-overrides">Scaling methods and overrides</h4>
          <p>Prefer the named <code>rope-scaling-type</code> values in configuration files. Kronk also accepts numeric aliases.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Method</th>
                <th>Alias</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>none</code> (default)</td>
                <td><code>0</code></td>
                <td>Leave the model's scaling method unchanged.</td>
              </tr>
              <tr>
                <td><code>linear</code></td>
                <td><code>1</code></td>
                <td>Request linear RoPE scaling when the provider recommends it.</td>
              </tr>
              <tr>
                <td><code>yarn</code></td>
                <td><code>2</code></td>
                <td>Request YaRN scaling.</td>
              </tr>
            </tbody>
          </table>
          <p><strong><code>none</code> does not force scaling off.</strong> It preserves the method specified by the GGUF and does not cancel separate numeric overrides. To return to the model's defaults, remove <code>rope-scaling-type</code> and all explicit <code>rope-freq-*</code> and <code>yarn-*</code> settings. Restore the desired <code>context-window</code> separately.</p>
          <p>Omitting a numeric override or setting it to YAML <code>null</code> leaves the model or runtime default in place. An explicit number, including zero, supplies an override. Use the advanced settings only when the provider specifies them.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Setting</th>
                <th>What it controls</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>rope-freq-scale</code></td>
                <td>Frequency multiplier for the chosen extension factor.</td>
              </tr>
              <tr>
                <td><code>yarn-orig-ctx</code></td>
                <td>Original context length in tokens, before extension.</td>
              </tr>
              <tr>
                <td><code>rope-freq-base</code></td>
                <td>Model-specific base frequency for RoPE.</td>
              </tr>
              <tr>
                <td><code>yarn-ext-factor</code></td>
                <td>Balance between interpolation and extrapolation. This is not the context extension factor.</td>
              </tr>
              <tr>
                <td><code>yarn-attn-factor</code></td>
                <td>Strength of YaRN's attention adjustment.</td>
              </tr>
              <tr>
                <td><code>yarn-beta-fast</code>, <code>yarn-beta-slow</code></td>
                <td>Model-specific limits for YaRN's frequency adjustment.</td>
              </tr>
            </tbody>
          </table>
          <h3 id="75-native-and-extended-context-variants">7.5 Native and Extended Context Variants</h3>
          <p>If most requests are short, keep the base model at its native context and add a <code>/LONG</code> variant for long documents. This example assumes the GGUF uses native scaling by default.</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  owner/Qwen3-8B-GGUF:
    context-window: 32768
    nseq-max: 2

  owner/Qwen3-8B-GGUF/LONG:
    context-window: 131072
    nseq-max: 1
    rope-scaling-type: yarn
    rope-freq-scale: 0.25
    yarn-orig-ctx: 32768`}</code></pre>
          <p>After restarting the server, select the configuration with the request's <code>model</code> field. Send <code>owner/Qwen3-8B-GGUF</code> for ordinary conversations or <code>owner/Qwen3-8B-GGUF/LONG</code> for the larger window, substituting your installed ID in both names. Kronk does not switch variants based on prompt length.</p>
          <p>The variants share downloaded files but have independent settings. <code>/LONG</code> does not inherit settings from the base entry. If both load at once, budget memory for two loaded models. Do not count on reusing cached conversation history when switching variants. See <a href="https://www.kronkai.com/manual#chapter-3-model-configuration">Chapter 3</a> for model IDs and variants.</p>
          <h3 id="76-memory-and-context-budgeting">7.6 Memory and Context Budgeting</h3>
          <h4 id="reserve-room-for-the-answer">Reserve room for the answer</h4>
          <p>For example, a request with a 65,536-token window and 60,000 tokens of formatted input has at most 5,536 tokens left for generation.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Part of the request</th>
                <th>Tokens</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>System instructions, tools, and template formatting</td>
                <td>2,000</td>
              </tr>
              <tr>
                <td>Conversation history</td>
                <td>8,000</td>
              </tr>
              <tr>
                <td>Document</td>
                <td>50,000</td>
              </tr>
              <tr>
                <td>Remaining capacity for reasoning and the visible answer</td>
                <td>5,536</td>
              </tr>
            </tbody>
          </table>
          <p>Include any media in the input budget. <a href="https://www.kronkai.com/manual#chapter-5-message-caching">Cached prompt tokens</a> still count, and reasoning tokens use part of the remaining output budget. Raising the request's output limit cannot extend the window.</p>
          <h4 id="budget-memory-for-all-execution-slots">Budget memory for all execution slots</h4>
          <p>Each generation slot has the full per-request context limit. Aggregate context capacity is <code>context-window × nseq-max</code> in both shared and partitioned KV-cache modes.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th><code>context-window</code></th>
                <th><code>nseq-max</code></th>
                <th>Aggregate token capacity</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>32,768</td>
                <td>1</td>
                <td>32,768</td>
              </tr>
              <tr>
                <td>32,768</td>
                <td>4</td>
                <td>131,072</td>
              </tr>
              <tr>
                <td>65,536</td>
                <td>2</td>
                <td>131,072</td>
              </tr>
              <tr>
                <td>131,072</td>
                <td>1</td>
                <td>131,072</td>
              </tr>
              <tr>
                <td>131,072</td>
                <td>4</td>
                <td>524,288</td>
              </tr>
            </tbody>
          </table>
          <p>Four 32,768-token slots cannot serve one 131,072-token request. Equal aggregate token counts also do not guarantee equal memory use. Use the BUI's <strong>Apps → VRAM Calculator</strong> to estimate memory for your model, cache types, and concurrency, then check actual use under load.</p>
          <p>Automatic tuning preserves explicit positive <code>context-window</code> and <code>nseq-max</code> values even when the estimate exceeds available memory. If the model does not fit, reduce the window or slot count, or try a supported quantized KV cache. Setting <code>offload-kqv: false</code> keeps the cache on the CPU and can free discrete GPU memory at a performance cost. On unified-memory systems the cache still consumes the same shared physical memory budget. See <a href="https://www.kronkai.com/manual#36-memory-planning-and-quantization">Chapter 3 §3.6</a> and <a href="https://www.kronkai.com/manual#chapter-4-batch-processing">Chapter 4</a>.</p>
          <h3 id="77-validating-quality-and-troubleshooting">7.7 Validating Quality and Troubleshooting</h3>
          <p>Loading the model confirms that the configuration can run. Check whether the model can use the extra context on a task with known answers.</p>
          <ol>
            <li>Start with a document that fits the native window. Put a distinct fact near the beginning, middle, and end. For example, put a project code at the start, the corresponding team in the middle, and its deadline at the end.</li>
            <li>Ask for each fact separately, then ask which team owns the project code and when its work is due. Record accuracy and response times.</li>
            <li>Repeat the same short test with YaRN enabled. Keep the GGUF, sampling settings, and cache conditions the same so you can spot regressions.</li>
            <li>Add representative material until the document approaches the intended length, leaving room for the answer. Repeat the questions with the facts at different positions, including near the limits of the extended window.</li>
            <li>Compare accuracy, time to first token, generation speed, and memory use at each supported scale. Keep the smallest extension that meets your needs.</li>
          </ol>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Symptom</th>
                <th>What to check</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>The model misses facts near the beginning</td>
                <td>Verify <code>yarn-orig-ctx</code> and the reciprocal scale. Try a smaller supported extension or a model with a longer native context.</td>
              </tr>
              <tr>
                <td>Short answers become less reliable</td>
                <td>Compare the same prompts on the native variant. Static YaRN also affects short requests.</td>
              </tr>
              <tr>
                <td>The model fails to load after increasing the window</td>
                <td>Check available memory, <code>nseq-max</code>, cache types, and whether both variants are loaded.</td>
              </tr>
              <tr>
                <td>Requests still exceed the context limit</td>
                <td>Check the requested variant and budget for the complete formatted input, reasoning, and answer.</td>
              </tr>
              <tr>
                <td>The first token takes longer to arrive</td>
                <td>Compare prompt length, cache reuse, and waiting time under the same load.</td>
              </tr>
              <tr>
                <td><code>none</code> does not restore previous behavior</td>
                <td>Check GGUF scaling metadata and remove any remaining numeric overrides.</td>
              </tr>
              <tr>
                <td>A configuration change has no effect</td>
                <td>Verify the request's full model ID, the active configuration file, and that you restarted the server.</td>
              </tr>
            </tbody>
          </table>
          <hr />
          <h2 id="chapter-8-model-server">Chapter 8: Model Server</h2>
          <p>The Kronk server provides OpenAI-compatible inference APIs and manages downloaded models, native libraries, and loaded model instances. Start with <a href="https://www.kronkai.com/manual#chapter-2-installation-quick-start">Chapter 2</a> for installation. This chapter covers running the server, controlling access, and managing models on disk and in memory.</p>
          <h3 id="81-server-lifecycle">8.1 Server Lifecycle</h3>
          <p>Start the server in the foreground to see startup messages in your terminal:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start`}</code></pre>
          <p>These are the built-in defaults for a native installation. Configuration files, environment variables, and container deployments can change them.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Service</th>
                <th>Default address</th>
                <th>Default access</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Inference and management API</td>
                <td><code>127.0.0.1:11435</code></td>
                <td>Open to local clients without a token</td>
              </tr>
              <tr>
                <td>Browser UI (BUI)</td>
                <td><code>http://127.0.0.1:11435/admin/</code></td>
                <td>Enabled on the API listener</td>
              </tr>
              <tr>
                <td>Debug server, metrics, and profiling</td>
                <td><code>127.0.0.1:11445</code></td>
                <td>Unauthenticated</td>
              </tr>
              <tr>
                <td>Embedded MCP</td>
                <td><code>localhost:9000</code></td>
                <td>Enabled without bearer authentication</td>
              </tr>
              <tr>
                <td>Peer downloads</td>
                <td>API listener</td>
                <td>Disabled</td>
              </tr>
            </tbody>
          </table>
          <p><strong>API authorization does not protect the debug or MCP listeners.</strong> Keep debug access private. Disable MCP if unused or require an admin token with <code>--mcp-auth-enabled</code>. Before binding the API to another interface, restrict network access, configure TLS at a reverse proxy, and replace the built-in browser password or disable the BUI. Set <code>--authorization-mode=full-protected</code> to protect inference and management. <code>management</code> mode leaves inference public. See <a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12</a> and <a href="https://www.kronkai.com/manual#chapter-16-mcp-service">Chapter 16</a>.</p>
          <h4 id="start-and-stop-a-detached-server">Start and stop a detached server</h4>
          <pre className="code-block"><code className="language-shell">{`kronk server start --detach`}</code></pre>
          <p>The command can return while startup is still in progress. The default process ID file is <code>~/.kronk/kronk.pid</code> and the log is <code>~/.kronk/kronk.log</code>. Use the same <code>--base-path</code> or <code>KRONK_BASE_PATH</code> for starting, following logs, and stopping. Changing the root does not move existing files.</p>
          <pre className="code-block"><code className="language-shell">{`kronk server logs`}</code></pre>
          <p>Press Ctrl+C to stop following the log. To request shutdown of the detached server:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server stop`}</code></pre>
          <p>Kronk records the PID and a unique launch ID in <code>kronk.pid</code>. The stop command waits up to three seconds for that instance to acknowledge shutdown. Success means shutdown has started, not that the server has finished unloading models. The command never signals a process by PID. If the file contains only a PID, the identity is invalid, or the instance does not respond, the command reports an error and leaves the file in place. Keep the data root private and writable by the account running both commands.</p>
          <p>For a foreground server, use Ctrl+C. For a managed service, use its service manager. Kronk handles <code>SIGINT</code> and <code>SIGTERM</code> and allows time for in-flight requests and model unloading. Stopping the server clears loaded models and in-memory conversation caches but preserves downloads, configuration, and keys.</p>
          <h4 id="verify-the-server">Verify the server</h4>
          <p>Run these checks from another terminal. For protected management commands, set <code>KRONK_TOKEN</code> to an admin token as described in <a href="https://www.kronkai.com/manual#122-initial-credentials">Chapter 12 §12.2</a>.</p>
          <pre className="code-block"><code className="language-shell">{`curl -i http://localhost:11435/v1/liveness
curl -i http://localhost:11435/v1/readiness
kronk model list
kronk model ps`}</code></pre>
          <p>Liveness returns build and host information. Readiness returns <code>204 No Content</code> when the HTTP service is running. Both routes remain public. <code>model list</code> shows installed models; <code>model ps</code> shows loaded models. An empty list of loaded models is normal before the first inference request.</p>
          <p>Neither health check tests a model, GPU, or inference library. A server can respond while a backend is unavailable. Send a representative request using <a href="https://www.kronkai.com/manual#27-verify-the-installation">Chapter 2 §2.7</a> and check the logs for the selected device. The first request can take longer because Kronk loads the requested model on demand.</p>
          <h3 id="82-local-and-server-backed-cli-commands">8.2 Local and Server-Backed CLI Commands</h3>
          <p>Model and catalog commands normally operate on the running server. For example, these commands use <code>http://localhost:11435</code> by default:</p>
          <pre className="code-block"><code className="language-shell">{`kronk catalog list
kronk model pull unsloth/Qwen3-0.6B-Q8_0`}</code></pre>
          <p>Set <code>KRONK_WEB_API_HOST</code> for the client to administer a different server. The client accepts a URL or a bare <code>host:port</code> (HTTP). For example, with an admin token already in <code>KRONK_TOKEN</code> and a TLS proxy in front of Kronk:</p>
          <pre className="code-block"><code className="language-shell">{`KRONK_WEB_API_HOST=https://kronk.example.com kronk model ps`}</code></pre>
          <p>On the server, the same variable specifies a <strong>bind address</strong> such as <code>127.0.0.1:11435</code>. Do not use a client URL as the server's bind address.</p>
          <p>Where supported, <code>--local</code> works directly on the machine running the CLI. Use it to prepare a stopped server's data directory. It bypasses the server, but a download can still need network access.</p>
          <pre className="code-block"><code className="language-shell">{`kronk catalog list --local
kronk model pull unsloth/Qwen3-0.6B-Q8_0 --local
kronk libs --local`}</code></pre>
          <p>Use the server's data root and account when preparing its files. A local pull on your laptop does not install a model on a remote server. <code>kronk model ps</code> requires a running server. <a href="#editing-the-file-with-kronk-config">Kronk config</a> always edits local files, even when preparing a configuration for another host.</p>
          <h3 id="83-essential-server-configuration">8.3 Essential Server Configuration</h3>
          <p>For settings supplied in more than one place, the highest-priority value wins:</p>
          <pre className="code-block"><code className="language-diagram">{`Lowest    Built-in defaults
                 │
                 ▼
          model_config.yaml → kms
                 │
                 ▼
          KRONK_* environment variables
                 │
                 ▼
Highest   Explicit kronk server start flags`}</code></pre>
          <p>For example, if <code>kms.pool.models-in-pool</code> is <code>4</code>, this command sets the effective limit to eight models per pool. The flag overrides the environment value of six, which would otherwise override the file.</p>
          <pre className="code-block"><code className="language-shell">{`KRONK_POOL_MODELS_IN_POOL=6 kronk server start --models-in-pool=8`}</code></pre>
          <p>The tables below show effective defaults before overrides. Run <code>kronk server start --help</code> for the full flag list. <code>--detach</code> controls the CLI process and has no environment equivalent.</p>
          <h4 id="network-and-timeouts">Network and timeouts</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Flag</th>
                <th>Environment variable</th>
                <th>Default</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>--api-host</code></td>
                <td><code>KRONK_WEB_API_HOST</code></td>
                <td><code>127.0.0.1:11435</code></td>
                <td>API and BUI listener</td>
              </tr>
              <tr>
                <td><code>--debug-host</code></td>
                <td><code>KRONK_WEB_DEBUG_HOST</code></td>
                <td><code>127.0.0.1:11445</code></td>
                <td>Metrics and profiling listener</td>
              </tr>
              <tr>
                <td><code>--read-timeout</code></td>
                <td><code>KRONK_WEB_READ_TIMEOUT</code></td>
                <td><code>30s</code></td>
                <td>Read an HTTP request</td>
              </tr>
              <tr>
                <td><code>--inference-timeout</code></td>
                <td><code>KRONK_WEB_INFERENCE_TIMEOUT</code></td>
                <td><code>60m</code></td>
                <td>Entire inference request, including admission and slot waits</td>
              </tr>
              <tr>
                <td><code>--write-timeout</code></td>
                <td><code>KRONK_WEB_WRITE_TIMEOUT</code></td>
                <td><code>61m</code></td>
                <td>Write an HTTP response</td>
              </tr>
              <tr>
                <td><code>--idle-timeout</code></td>
                <td><code>KRONK_WEB_IDLE_TIMEOUT</code></td>
                <td><code>1m</code></td>
                <td>Wait for another request on an idle connection</td>
              </tr>
              <tr>
                <td><code>--shutdown-timeout</code></td>
                <td><code>KRONK_WEB_SHUTDOWN_TIMEOUT</code></td>
                <td><code>1m</code></td>
                <td>Allow work to finish at shutdown</td>
              </tr>
              <tr>
                <td><code>--cors-allowed-origins</code></td>
                <td><code>KRONK_WEB_CORS_ALLOWED_ORIGINS</code></td>
                <td><code>*</code></td>
                <td>Allowed browser origins</td>
              </tr>
            </tbody>
          </table>
          <p>The server refuses to start unless the inference timeout is positive and the write timeout is either <code>0</code> (disabled) or longer than the inference timeout. For example, raising inference to <code>90m</code> also requires adjusting the default write timeout. <code>--idle-timeout</code> does not control model retention.</p>
          <h4 id="authorization-and-browser-administration">Authorization and browser administration</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Flag</th>
                <th>Environment variable</th>
                <th>Default</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>--authorization-mode</code></td>
                <td><code>KRONK_AUTHORIZATION_MODE</code></td>
                <td><code>open</code></td>
                <td>API access: <code>open</code>, <code>management</code>, <code>authenticated</code>, or <code>full-protected</code></td>
              </tr>
              <tr>
                <td><code>--web-admin-enabled</code></td>
                <td><code>KRONK_WEB_ADMIN_ENABLED</code></td>
                <td><code>true</code></td>
                <td>Serve the BUI under <code>/admin/</code></td>
              </tr>
              <tr>
                <td><code>--web-admin-password-sha-256</code></td>
                <td><code>KRONK_WEB_ADMIN_PASSWORD_SHA_256</code></td>
                <td>Built-in password digest</td>
                <td>Set a private browser password using its 64-character SHA-256 hex digest</td>
              </tr>
              <tr>
                <td><code>--web-admin-session-duration</code></td>
                <td><code>KRONK_WEB_ADMIN_SESSION_DURATION</code></td>
                <td><code>12h</code></td>
                <td>Browser login lifetime, at least <code>1s</code></td>
              </tr>
              <tr>
                <td><code>--auth-host</code></td>
                <td><code>KRONK_AUTH_HOST</code></td>
                <td>Unset</td>
                <td>Use an external authentication service instead of local authentication</td>
              </tr>
            </tbody>
          </table>
          <p>With protected management and an external auth host, disable the BUI: browser password login requires local authentication. Keep secrets out of command arguments and shared scripts. See <a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12</a> for authorization modes, credentials, and external authentication.</p>
          <h4 id="data-and-model-pools">Data and model pools</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Flag</th>
                <th>Environment variable</th>
                <th>Default</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>--base-path</code></td>
                <td><code>KRONK_BASE_PATH</code></td>
                <td><code>~/.kronk</code></td>
                <td>Data root</td>
              </tr>
              <tr>
                <td><code>--model-config-file</code></td>
                <td><code>KRONK_POOL_MODEL_CONFIG_FILE</code></td>
                <td><code>&lt;base&gt;/models/model_config.yaml</code></td>
                <td>Server and model settings</td>
              </tr>
              <tr>
                <td><code>--models-in-pool</code></td>
                <td><code>KRONK_POOL_MODELS_IN_POOL</code></td>
                <td><code>10</code></td>
                <td>Maximum loaded entries per backend pool</td>
              </tr>
              <tr>
                <td><code>--pool-ttl</code></td>
                <td><code>KRONK_POOL_TTL</code></td>
                <td><code>0m</code></td>
                <td>Idle model lifetime; zero disables idle expiration</td>
              </tr>
              <tr>
                <td><code>--budget-percent</code></td>
                <td><code>KRONK_POOL_BUDGET_PERCENT</code></td>
                <td><code>0</code></td>
                <td>Use default memory budgets unless overridden</td>
              </tr>
            </tbody>
          </table>
          <h4 id="native-libraries-and-runtime-selection">Native libraries and runtime selection</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Flag</th>
                <th>Environment variable</th>
                <th>Default</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>--processor</code></td>
                <td><code>KRONK_PROCESSOR</code></td>
                <td>Detected</td>
                <td>Select a processor bundle such as <code>metal</code>, <code>cuda</code>, <code>rocm</code>, <code>vulkan</code>, <code>openvino</code>, or <code>cpu</code></td>
              </tr>
              <tr>
                <td><code>--arch</code></td>
                <td><code>KRONK_ARCH</code></td>
                <td>Host architecture</td>
                <td>Override bundle architecture</td>
              </tr>
              <tr>
                <td><code>--os</code></td>
                <td><code>KRONK_OS</code></td>
                <td>Host OS</td>
                <td>Override bundle operating system</td>
              </tr>
              <tr>
                <td><code>--lib-path</code></td>
                <td><code>KRONK_LIB_PATH</code></td>
                <td>Bundle under <code>&lt;base&gt;/libraries</code></td>
                <td>Exact llama.cpp directory</td>
              </tr>
              <tr>
                <td><code>--bucky-lib-path</code></td>
                <td><code>KRONK_BUCKY_LIB_PATH</code></td>
                <td>Bundle under <code>&lt;base&gt;/bucky-libraries</code></td>
                <td>Exact whisper.cpp directory</td>
              </tr>
              <tr>
                <td><code>--malina-lib-path</code></td>
                <td><code>KRONK_MALINA_LIB_PATH</code></td>
                <td>Bundle under <code>&lt;base&gt;/malina-libraries</code></td>
                <td>Exact stable-diffusion.cpp directory</td>
              </tr>
              <tr>
                <td><code>--lib-version</code></td>
                <td><code>KRONK_LIB_VERSION</code></td>
                <td>Unset</td>
                <td>Select a llama.cpp release, optionally pinned as <code>VERSION@sha256:&lt;64-hex-digest&gt;</code></td>
              </tr>
              <tr>
                <td><code>--lib-download-enabled</code></td>
                <td><code>KRONK_LIB_DOWNLOAD_ENABLED</code></td>
                <td><code>true</code></td>
                <td>Install llama.cpp libraries at startup when needed</td>
              </tr>
              <tr>
                <td><code>--media-backends-enabled</code></td>
                <td><code>KRONK_MEDIA_BACKENDS_ENABLED</code></td>
                <td><code>true</code></td>
                <td>Install and initialize Bucky and Malina where supported</td>
              </tr>
              <tr>
                <td><code>--lib-verify-enabled</code></td>
                <td><code>KRONK_LIB_VERIFY_ENABLED</code></td>
                <td><code>true</code></td>
                <td>Verify managed bundles for all enabled backends</td>
              </tr>
              <tr>
                <td><code>--allow-upgrade</code></td>
                <td><code>KRONK_ALLOW_UPGRADE</code></td>
                <td><code>false</code></td>
                <td>Allow automatic native-library upgrades</td>
              </tr>
            </tbody>
          </table>
          <p>With automatic selection, Kronk can switch to another installed, same-version bundle when the preferred one finds no accelerator. Check the selected processor in the startup logs. An explicit <code>--processor</code> or <code>--lib-path</code> disables automatic llama.cpp fallback. Bucky and Malina have separate paths.</p>
          <p>Disabling llama.cpp downloads still requires an installed library and leaves verification enabled. Disabling media backends skips their installation and initialization without disabling llama.cpp. With verification enabled, installation or verification errors normally stop startup. Older llama.cpp releases without per-file digests can produce a warning instead. A later initialization failure can leave the HTTP service running without that backend.</p>
          <p>For a trusted user-managed llama.cpp build without <code>version.json</code>, set <code>--lib-path</code> and both <code>--lib-download-enabled=false</code> and <code>--lib-verify-enabled=false</code>. <strong>This also disables verification for enabled media backends.</strong> Restart after changing library settings. See <a href="https://www.kronkai.com/manual#24-libraries">Chapter 2 §2.4</a> for installation, verification, and platform requirements.</p>
          <h4 id="mcp-and-downloads">MCP and downloads</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Flag</th>
                <th>Environment variable</th>
                <th>Default</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>--mcp-enabled</code></td>
                <td><code>KRONK_MCP_ENABLED</code></td>
                <td><code>true</code></td>
                <td>Start embedded MCP when no external host is set</td>
              </tr>
              <tr>
                <td><code>--mcp-auth-enabled</code></td>
                <td><code>KRONK_MCP_AUTH_ENABLED</code></td>
                <td><code>false</code></td>
                <td>Require an admin bearer token for embedded MCP</td>
              </tr>
              <tr>
                <td><code>--mcp-host</code></td>
                <td><code>KRONK_MCP_HOST</code></td>
                <td>Unset</td>
                <td>A nonempty value disables embedded MCP; Kronk does not proxy to it</td>
              </tr>
              <tr>
                <td><code>--download-enabled</code></td>
                <td><code>KRONK_DOWNLOAD_ENABLED</code></td>
                <td><code>false</code></td>
                <td>Share model and library files with peer Kronk servers</td>
              </tr>
              <tr>
                <td><code>--hf-token</code></td>
                <td><code>KRONK_HF_TOKEN</code></td>
                <td>Unset</td>
                <td>Authenticate downloads from gated Hugging Face repositories</td>
              </tr>
            </tbody>
          </table>
          <p>Leave peer downloads disabled unless other trusted servers need to fetch artifacts from this server. You can still pull models from Hugging Face.</p>
          <h4 id="logging-and-tracing">Logging and tracing</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Flag</th>
                <th>Environment variable</th>
                <th>Default</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>--llama-log</code></td>
                <td><code>KRONK_LLAMA_LOG</code></td>
                <td><code>0</code></td>
                <td>Set to <code>1</code> for llama.cpp logs</td>
              </tr>
              <tr>
                <td><code>--insecure-logging</code></td>
                <td><code>KRONK_INSECURE_LOGGING</code></td>
                <td><code>false</code></td>
                <td>Include sensitive details such as prompts and model configuration; use only for controlled debugging</td>
              </tr>
              <tr>
                <td><code>--tempo-host</code></td>
                <td><code>KRONK_TEMPO_HOST</code></td>
                <td><code>localhost:4317</code></td>
                <td>Trace destination</td>
              </tr>
              <tr>
                <td><code>--tempo-service-name</code></td>
                <td><code>KRONK_TEMPO_SERVICE_NAME</code></td>
                <td><code>kronk</code></td>
                <td>Service name in traces</td>
              </tr>
              <tr>
                <td><code>--tempo-probability</code></td>
                <td><code>KRONK_TEMPO_PROBABILITY</code></td>
                <td><code>0.25</code></td>
                <td>Fraction of requests sampled for tracing</td>
              </tr>
            </tbody>
          </table>
          <h4 id="moxie-fine-tuning">Moxie fine-tuning</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Flag</th>
                <th>Environment variable</th>
                <th>Default</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>--moxie-enabled</code></td>
                <td><code>KRONK_MOXIE_ENABLED</code></td>
                <td><code>false</code></td>
                <td>Enable Moxie fine-tuning storage and Temporal workers</td>
              </tr>
              <tr>
                <td><code>--moxie-address</code></td>
                <td><code>KRONK_MOXIE_ADDRESS</code></td>
                <td><code>127.0.0.1:7233</code></td>
                <td>Temporal server address</td>
              </tr>
              <tr>
                <td><code>--moxie-namespace</code></td>
                <td><code>KRONK_MOXIE_NAMESPACE</code></td>
                <td><code>default</code></td>
                <td>Temporal namespace</td>
              </tr>
              <tr>
                <td><code>--moxie-models</code></td>
                <td><code>KRONK_MOXIE_MODELS</code></td>
                <td>unset</td>
                <td>Comma-separated approved training model IDs</td>
              </tr>
              <tr>
                <td><code>--moxie-root</code></td>
                <td><code>KRONK_MOXIE_ROOT</code></td>
                <td><code>~/.moxie</code></td>
                <td>Moxie storage directory</td>
              </tr>
              <tr>
                <td><code>--moxie-database-url</code></td>
                <td><code>KRONK_MOXIE_DATABASE_URL</code></td>
                <td>unset</td>
                <td>PostgreSQL URL or <code>host:port[?options]</code>; empty uses file storage</td>
              </tr>
              <tr>
                <td><code>--moxie-database-password</code></td>
                <td><code>KRONK_MOXIE_DATABASE_PASSWORD</code></td>
                <td>unset</td>
                <td>Password for address shorthand; ignored with full URLs or DSNs</td>
              </tr>
            </tbody>
          </table>
          <p>Moxie is disabled by default. Disabled Moxie does not initialize its storage or dataset catalog, connect to its database, or start Temporal workers. Other Kronk inference services remain available.</p>
          <p>To enable it with an approved training model:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --moxie-enabled --moxie-models=ggml-org/gemma-3-1b-it-Q8_0`}</code></pre>
          <p>Fine-tuning requires Temporal at <code>--moxie-address</code>, an existing configured namespace, and a nonempty approved-model list. Missing model downloads do not block startup or empty dashboard histories; the model must be downloaded before submitting training that uses it.</p>
          <p>Kronk can start before PostgreSQL or Temporal is available. Enabled Moxie connects and starts its workers on the first authorized fine-tuning API request. If this fails, the request returns <code>503 Service Unavailable</code>; a later request tries again. After starting the dependencies, select <strong>Refresh</strong> on the dashboard. Restarting Kronk is not required. Workers do not start until fine-tuning is first used.</p>
          <p>Once connected, Moxie retains its database pool and Temporal clients through ordinary service outages and reconnects when the services return. Requests that need an unavailable service can fail with <code>503</code>, or <code>504</code> if their deadline expires. Requests have a one-minute limit, or the caller's earlier deadline. The SQL-backed run list can still show saved observations while Temporal is unavailable. No failed submission is automatically replayed by an HTTP request. Other Kronk inference services remain available throughout these outages.</p>
          <p>In the fine-tuning dashboard, <strong>Stop</strong> requests a resumable stop, not permanent cancellation. <strong>Stopping…</strong> means the current operation is finishing and saving; wait for <strong>Stopped</strong>, then select <strong>Resume</strong> to continue the same run with its original dataset version and settings. Preparation keeps its saved records; new training runs also save optimizer progress and evaluation answers. Stopped runs release their worker and do not consume active-work time limits while idle.</p>
          <p>During PDF extraction, Stop waits for the current batch of up to 10 pages to finish and be saved, then stops before submitting the next batch to Docling. Resume reuses saved batches and converts only the remaining pages. Saved batches survive a Docling or Kronk restart when the run's storage is preserved. This does not interrupt a conversion halfway through a batch, and conversion time is not bounded by the page count. Word documents are converted as one operation, so Stop waits for the whole Word conversion to finish and be saved.</p>
          <p>An explicitly stopped run remains stopped after restarting Kronk. Preserve its Moxie storage at the same path, PostgreSQL catalog, Temporal history, base model, and computation backend. Missing, corrupt, or incompatible committed training checkpoints fail rather than silently restarting optimization. Tokenization can repeat after resuming; completed optimizer updates and saved evaluation answers are restored. An abrupt crash can repeat computation since the last committed checkpoint; it is not equivalent to waiting for an acknowledged Stop.</p>
          <p>Training runs submitted before durable training checkpoints were introduced retain their original in-memory pause behavior: keep Kronk running to resume those runs. Previously cancelled runs remain <strong>Cancelled</strong>, without Resume. <strong>Delete</strong> is separate and permanent: review its confirmation before removing a stopped or finished run and its selected artifacts. Resume checkpoints remain in the run's workspace until deletion and require additional disk space.</p>
          <p>The equivalent <code>model_config.yaml</code> settings are all under <code>kms.moxie</code>:</p>
          <pre className="code-block"><code className="language-yaml">{`kms:
  moxie:
    enabled: true
    address: 127.0.0.1:7233
    namespace: default
    models:
      - ggml-org/gemma-3-1b-it-Q8_0
    root: ""
    database-url: ""
    database-password: ""`}</code></pre>
          <p>An empty <code>root</code> uses <code>~/.moxie</code>. To use PostgreSQL, provide the connection URL through <code>KRONK_MOXIE_DATABASE_URL</code> and initialize its schema with <code>make moxie-up</code> from the repository before using fine-tuning. Keep database credentials out of shared command lines and configuration files.</p>
          <p>For the local Compose services, set these variables in your project's <code>.env</code>:</p>
          <pre className="code-block"><code className="language-shell">{`export KRONK_MOXIE_DATABASE_URL='localhost:5432'
export KRONK_MOXIE_DATABASE_PASSWORD='your-postgres-password'
export KRONK_MOXIE_TEMPORAL_DATABASE_PASSWORD='your-temporal-password'`}</code></pre>
          <p>Docker Compose reads the same <code>KRONK_MOXIE_DATABASE_PASSWORD</code> as Kronk and uses <code>KRONK_MOXIE_TEMPORAL_DATABASE_PASSWORD</code> for Temporal's database roles. This Temporal password is only used by Docker Compose; Kronk connects to Temporal's API and does not connect to its database. The API connection uses <code>KRONK_MOXIE_ADDRESS</code> (default <code>127.0.0.1:7233</code>) and <code>KRONK_MOXIE_NAMESPACE</code> (default <code>default</code>). For existing databases, keep the original password values; changing these variables does not reset stored database credentials. Run <code>make moxie-up</code> to start the dependencies.</p>
          <p>Kronk constructs the URL with user <code>postgres</code>, database <code>moxiedb</code>, and the password from <code>KRONK_MOXIE_DATABASE_PASSWORD</code>, safely encoding special characters. This shorthand requires a nonempty password and defaults to <code>sslmode=disable</code> for local Compose. It also accepts PostgreSQL query options, for example <code>localhost:5432?sslmode=require&amp;connect_timeout=10</code>. An explicit <code>sslmode</code> overrides the local default, and other options are passed through to PostgreSQL. Use a full PostgreSQL URL to select a different user or database; full URLs remain unchanged and do not use <code>KRONK_MOXIE_DATABASE_PASSWORD</code>. Restart <code>make kronk-server-moxie</code> after changing <code>.env</code>.</p>
          <p>There is no separate <code>kms.training</code> configuration block or training enable switch. Move older <code>kms.training</code> settings into <code>kms.moxie</code>, and change the environment-variable prefix from <code>KRONK_TRAINING_</code> to <code>KRONK_MOXIE_</code>.</p>
          <h3 id="84-model-pool-and-resource-budgets">8.4 Model Pool and Resource Budgets</h3>
          <p>The catalog records where to get a model. Downloading installs its files on disk. Loading makes the model available in memory. An active model is serving requests; an idle model can stay loaded to speed up the next request.</p>
          <pre className="code-block"><code className="language-diagram">{` Catalog entry ── pull ──▶ Downloaded files
                                │
                          First request
                                ▼
                         Loaded and active ◀──┐
                                │             │
                         Work completes   New request
                                ▼             │
                         Loaded and idle ─────┘
                                │
                     Expiration, eviction, or unload
                                ▼
                     Files remain on disk`}</code></pre>
          <h4 id="inspect-and-unload-models">Inspect and unload models</h4>
          <p>List loaded models and check memory reservations before increasing limits. For protected management, set <code>KRONK_TOKEN</code> for the CLI and add <code>-H "Authorization: Bearer $KRONK_TOKEN"</code> to each curl command below.</p>
          <pre className="code-block"><code className="language-shell">{`kronk model ps
curl -sS http://localhost:11435/v1/pool/budget`}</code></pre>
          <p>To free memory without deleting files, use the exact loaded ID, including any variant suffix. For example:</p>
          <pre className="code-block"><code className="language-shell">{`curl -sS -X POST http://localhost:11435/v1/kronk/models/unload \\
  -H 'Content-Type: application/json' \\
  -d '{"id":"unsloth/Qwen3-0.6B-Q8_0"}'`}</code></pre>
          <p>A successful response reports <code>status: unloaded</code>. Kronk refuses to unload a language, audio, or image model while it is processing requests. Unloading clears the model's built-in conversation cache but keeps its catalog entry and downloaded files. The next request can load it again.</p>
          <h4 id="retention-and-eviction">Retention and eviction</h4>
          <p>The language, Bucky, and Malina pools share a memory budget. Each has its own <code>models-in-pool</code> count limit. <code>pool-ttl</code> sets how long an idle model can stay loaded. With the default <code>0</code>, inactivity alone does not unload it. Count limits, memory pressure, manual unloads, and shutdown still apply.</p>
          <p>When a model can fit the budget but needs room, Kronk can evict idle models from the requesting pool. Active models stay loaded. An idle Bucky model can occupy memory needed by a language model without being evicted for it. Unload the idle model or wait for its TTL if one is configured.</p>
          <p>If no idle entries can free enough capacity, the server can report that it is busy. A model that exceeds its entire budget is rejected without evicting other models. Retrying that configuration unchanged will not make it fit.</p>
          <h4 id="memory-budgets">Memory budgets</h4>
          <p><code>budget-percent</code> controls how much memory Kronk can reserve for loaded models. It is not a hard limit on process memory. <strong>Explicitly setting <code>100</code> differs from leaving the setting at its default.</strong></p>
          <table className="flags-table">
            <thead>
              <tr>
                <th><code>budget-percent</code></th>
                <th>Each dedicated GPU</th>
                <th>System RAM</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Omitted, zero, or negative</td>
                <td>100% of VRAM</td>
                <td>85%</td>
              </tr>
              <tr>
                <td><code>80</code></td>
                <td>80% minus 256 MiB</td>
                <td>75%</td>
              </tr>
              <tr>
                <td><code>90</code></td>
                <td>90% minus 256 MiB</td>
                <td>85%</td>
              </tr>
              <tr>
                <td><code>100</code></td>
                <td>100% minus 256 MiB</td>
                <td>95%</td>
              </tr>
            </tbody>
          </table>
          <p>Explicit percentages from 1 through 100 reserve 256 MiB per separately budgeted GPU and subtract five percentage points from the RAM percentage, with a floor of zero. Values above 100 are invalid. Unified-memory systems such as Apple Silicon share host memory. On multi-GPU systems each device's assigned share must fit its own budget. Free space on another GPU cannot cover an oversized share.</p>
          <p>Estimates include model weights, context, and runtime memory. Actual allocations can differ. A CUDA or ROCm load can still fail if it leaves too little free memory. On Metal and Vulkan, live memory checks are advisory. See <a href="https://www.kronkai.com/manual#36-memory-planning-and-quantization">Chapter 3 §3.6</a> for sizing and <a href="#811-diagnosing-server-and-resource-problems">§8.11</a> for errors.</p>
          <h3 id="85-model-configuration-files">8.5 Model Configuration Files</h3>
          <p>Kronk creates the default <code>~/.kronk/models/model_config.yaml</code> on first use and preserves edits across upgrades. Use version 2 for server settings under <code>kms</code> and model overrides under <code>models</code>, <code>bucky-models</code>, and <code>malina-models</code>. Version 1 files containing only <code>kms</code> and <code>models</code> remain supported.</p>
          <p>For example, this local, headless server requires API authorization, disables embedded MCP, and expires idle models after 30 minutes. Use your own installed model IDs. Omit sections you do not need.</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
kms:
  web:
    api-host: 127.0.0.1:11435
    debug-host: 127.0.0.1:11445
    admin:
      enabled: false
  authorization:
    mode: full-protected
  mcp:
    enabled: false
  pool:
    models-in-pool: 4
    ttl: 30m
models:
  unsloth/Qwen3-0.6B-Q8_0:
    context-window: 32768
    nseq-max: 2
bucky-models:
  tiny:
    nseq-max: 2
malina-models:
  sd-1.5:
    concurrency: 2`}</code></pre>
          <p>Use <code>kronk model list</code> for language model IDs, <code>kronk bucky model list</code> for short audio IDs, and <code>kronk malina model list</code> for image bundle IDs. In this example, both sequences must fit at 32768 tokens each. If the estimate exceeds the budget, the server rejects the model load before inference. It does not shorten the requested window, drop a sequence, quantize the caches or move layers to the CPU. Omit <code>context-window</code> to let <a href="https://www.kronkai.com/manual#32-automatic-tuning">AutoTune</a> choose a window while keeping <code>nseq-max: 2</code>.</p>
          <p>To use a different file, choose one of these equivalent commands:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --model-config-file=./my-model_config.yaml`}</code></pre>
          <pre className="code-block"><code className="language-shell">{`KRONK_POOL_MODEL_CONFIG_FILE=./my-model_config.yaml kronk server start`}</code></pre>
          <p>Kronk selects the file <strong>before</strong> reading <code>kms</code>. Without an explicit file, <code>--base-path</code> or <code>KRONK_BASE_PATH</code> determines the default location. Setting <code>kms.base-path</code> inside the file changes the data root but cannot select a different configuration file. Restart after editing. Check environment and flag overrides if changes do not take effect.</p>
          <h4 id="editing-the-file-with-kronk-config">Editing the file with kronk config</h4>
          <p>Run <code>kronk config</code> in a terminal. It does not require a running server. Use <code>kronk config --theme light</code> or <code>--theme dark</code> if the terminal's automatic colors are hard to read.</p>
          <ol>
            <li>Choose this machine or another machine. For this machine, the tool offers the server's file first, using <code>KRONK_POOL_MODEL_CONFIG_FILE</code> or the default path. For another machine, it starts with <code>model_config.yaml</code> in the current directory. You can select other <code>model_config*.yaml</code> files or enter a new path.</li>
            <li>Choose server settings or a model. For a local model configuration, install the llama.cpp libraries first so Kronk can detect hardware. For another machine, enter its GPU count, type, memory per GPU, and RAM.</li>
            <li>For a model, choose its task or <strong>All models</strong>. Installed models appear first. You can also configure a catalog model or an incomplete download. Catalog lookups may need network access. Choose an existing entry or add a variant for the same model.</li>
            <li>Answer the applicable questions. Existing answers start with the saved values. Leaving an unset setting at its default normally leaves it out of the file so runtime defaults and automatic tuning still apply.</li>
            <li>Choose <strong>Review and save</strong>. Check the changes and memory estimate. You can accept a memory warning or choose a suggested adjustment. Correct invalid combinations before saving.</li>
          </ol>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Key</th>
                <th>Action</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Enter</td>
                <td>Accept an answer or open a selection</td>
              </tr>
              <tr>
                <td>Space</td>
                <td>Toggle a multi-select item</td>
              </tr>
              <tr>
                <td>Esc</td>
                <td>Return to the previous question or close a list</td>
              </tr>
              <tr>
                <td><code>/</code></td>
                <td>Search the model list</td>
              </tr>
              <tr>
                <td>Ctrl+O</td>
                <td>Open the answer list, jump to a question, or go to review</td>
              </tr>
              <tr>
                <td>Ctrl+X</td>
                <td>Mark a saved secret for removal or undo that choice on a secret question</td>
              </tr>
              <tr>
                <td>Ctrl+Q or Ctrl+C</td>
                <td>Quit, with options to save, discard, or continue when changes are pending</td>
              </tr>
            </tbody>
          </table>
          <p>For server settings, select the sections to edit. An empty secret answer keeps the existing value. The tool masks secrets and saves the browser password as a SHA-256 digest. Set the data root outside the tool.</p>
          <p>Model questions depend on the task and hardware. For example, a dense model skips MoE settings. Conventional quantized value caches such as <code>q8_0</code> require Flash Attention on or automatic; FP8 has separate backend requirements. Add advanced overrides such as <code>physical-batch-size</code> by hand when needed. See the commented reference in <code>zarf/kms/model_config.yaml</code>.</p>
          <p>Saving updates the selected entry or <code>kms</code> section, preserves other entries and comments, and keeps the previous file as <code>&lt;file&gt;.bak</code>. Protect the backup like the original. For a missing local model, choose <strong>Install now</strong> or <strong>Copy command</strong>. Cancelling a download leaves the saved configuration intact. For a remote machine, copy the file and run the suggested pull command there. Restart the intended server to apply the changes.</p>
          <h3 id="86-catalog-operations">8.6 Catalog Operations</h3>
          <p>Kronk seeds a personal catalog at <code>~/.kronk/catalog/catalog.yaml</code> and adds model information as you discover or download models. Entries describe the provider, repository, revision, files, sizes, and capabilities. Chat templates come from the model or its configuration, not the catalog.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Task</th>
                <th>Command</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>List catalog entries and validation state</td>
                <td><code>kronk catalog list</code></td>
              </tr>
              <tr>
                <td>Inspect an entry</td>
                <td><code>kronk catalog show unsloth/Qwen3-0.6B-Q8_0</code></td>
              </tr>
              <tr>
                <td>Download missing or incomplete files</td>
                <td><code>kronk model pull unsloth/Qwen3-0.6B-Q8_0</code></td>
              </tr>
              <tr>
                <td>List installed models</td>
                <td><code>kronk model list</code></td>
              </tr>
              <tr>
                <td>List loaded models on the server</td>
                <td><code>kronk model ps</code></td>
              </tr>
            </tbody>
          </table>
          <h4 id="choose-a-source">Choose a source</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Source</th>
                <th>What it selects</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>provider/modelID</code></td>
                <td>A canonical model ID from that provider</td>
              </tr>
              <tr>
                <td><code>provider/repo:quantization</code></td>
                <td>A matching quantization in that repository</td>
              </tr>
              <tr>
                <td><code>owner/repo/file.gguf</code> or a Hugging Face <code>blob</code> or <code>resolve</code> URL</td>
                <td>The specified repository and file</td>
              </tr>
              <tr>
                <td>Repository root or tree URL</td>
                <td>A list of GGUF files for explicit selection</td>
              </tr>
            </tbody>
          </table>
          <p>An exact file selection never substitutes a same-quantization file from a different repository. The installed model ID can differ from the upstream filename. Use <code>kronk model list</code> to find the ID for requests.</p>
          <h4 id="update-installed-files">Update installed files</h4>
          <p>Ordinary pulls reuse complete installed files without checking for upstream changes. Use <code>--update</code> to check the selected files. Choose the command for the machine that holds the model:</p>
          <pre className="code-block"><code className="language-shell">{`# Update the local installation.
kronk model pull --local --update unsloth/Qwen3-0.6B-Q8_0

# Alternatively, update the running server's copy.
kronk model pull --update unsloth/Qwen3-0.6B-Q8_0`}</code></pre>
          <p>In the BUI, select an installed model and choose <strong>Update → Check for Updates</strong>. API clients send <code>"update": true</code> to <code>POST /v1/kronk/models/pull</code>. Unchanged files need no new transfer. Kronk verifies each changed shard, projector, or companion before replacing that file. A transfer or checksum failure leaves the previous copy of that file intact. Retry with <code>--update</code>.</p>
          <p>An update follows a branch such as <code>main</code>. To pin a file, use a commit ID in its URL: <code>https://huggingface.co/OWNER/REPO/resolve/COMMIT_ID/model.gguf</code>. Pin companion URLs separately. An offline pull can reuse complete files but cannot check upstream. <strong>Unload and reload a running model to use updated files.</strong> Loading alone does not check upstream for changes.</p>
          <h4 id="select-a-draft-companion">Select a draft companion</h4>
          <p>Catalog version <code>"3.2"</code> supports one optional <code>draft</code> per model. For example, this excerpt shows the DFlash2 selection for an Inkling target:</p>
          <pre className="code-block"><code className="language-yaml">{`version: "3.2"
models:
  ggml-org/Inkling-2-Mini-Q8_0:
    provider: ggml-org
    family: Inkling-2-Mini-GGUF
    revision: main
    files:
      - Inkling-2-Mini-Q8_0.gguf
    draft:
      method: dflash2
      file: dflash2-Inkling-2-Mini-Q8_0.gguf
      original: Inkling-2-Mini-DFlash2-Draft-BF16.gguf
      url: https://huggingface.co/maternion/Inkling-2-Mini-DFlash2-GGUF/resolve/main/Inkling-2-Mini-DFlash2-Draft-BF16.gguf
    draft_checked: true
    capabilities:
      draft: dflash2`}</code></pre>
          <p><code>file</code> names the installed companion beside the target. <code>original</code> is its upstream path relative to the repository. Without a <code>url</code>, Kronk uses the target's repository and revision. Use <code>url</code> for a different source. Optional <code>size</code> gives the byte count. Set <code>draft_checked: true</code> for an explicit choice.</p>
          <p>For new or unchecked entries, Kronk prefers a matching MTP companion, then DFlash2, then DSpark. A confirmed supported embedded MTP head can avoid an automatic MTP download. An explicit companion takes precedence. For DFlash2 and DSpark, automatic discovery looks beside the target for matching <code>dflash2-</code> or <code>dspark-</code> files ending in <code>.gguf</code> or <code>.gguf_file</code>. For Muse Glimmer 1.5 30B, Kronk also recognizes <code>dflash-</code> files beside the target or in its <code>dflash/</code> subdirectory. Quantizations can differ; Kronk prefers Q8_0 within each method. Use an explicit source for another directory or repository. To request a rescan during catalog reconciliation, remove any explicit <code>draft</code> block and set <code>draft_checked: false</code>. This does not delete installed files.</p>
          <p>Pulling a catalog ID includes its declared companion. To override it for a pull, supply <strong>both</strong> <code>--draft-method</code> and <code>--draft</code>. This example explicitly selects the same BF16 file as the catalog:</p>
          <pre className="code-block"><code className="language-shell">{`kronk model pull ggml-org/Inkling-2-Mini-Q8_0 \\
  --draft-method dflash2 \\
  --draft https://huggingface.co/maternion/Inkling-2-Mini-DFlash2-GGUF/resolve/main/Inkling-2-Mini-DFlash2-Draft-BF16.gguf`}</code></pre>
          <p>Methods are <code>mtp</code>, <code>dflash2</code>, <code>dspark</code>, and <code>conventional</code>. Overrides install as <code>&lt;method&gt;-&lt;target-model-id&gt;.gguf</code>. With a catalog ID, a draft override preserves the catalog projector unless you also set <code>--proj</code>. With a direct model URL and explicit overrides, only the supplied companions download. The same flags work with <code>--local</code>. The BUI offers the overrides under <strong>HF Pull</strong> and previews the catalog selection under <strong>Catalog Pull</strong>.</p>
          <p><code>capabilities.draft</code> describes the declared method, not whether drafting ran. An embedded head can report <code>mtp_source: embedded</code> without a companion file. If a different companion is present, <code>capabilities.draft</code> reports its method. A conventional companion still requires explicit <code>draft-model</code> configuration. See <a href="https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp">Chapter 6</a> for compatibility, configuration, and measuring actual drafting.</p>
          <h4 id="upgrade-a-catalog">Upgrade a catalog</h4>
          <p>Kronk migrates unversioned catalogs and versions 0, 1, 2, 3, and 3.1 to <code>"3.2"</code> on first load without network access or new model downloads. Quote catalog versions in YAML. Migration preserves existing entries and filenames, converts legacy MTP fields to <code>draft</code> metadata, and replaces the MTP-only capability with <code>capabilities.draft</code>. Validation or save failures leave the original file intact. Back up the catalog before upgrading if you might need an older Kronk release that cannot read version 3.2.</p>
          <h4 id="remove-files-or-catalog-entries">Remove files or catalog entries</h4>
          <p><strong>Both commands below delete files.</strong> To free memory only, use <a href="#84-model-pool-and-resource-budgets">§8.4</a> instead. Check the ID and whether you are managing the server or the local store before confirming removal.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Command</th>
                <th>What it removes</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>kronk model remove &lt;id&gt;</code></td>
                <td>Installed model files, leaving the catalog entry available for a later pull</td>
              </tr>
              <tr>
                <td><code>kronk catalog remove &lt;id&gt;</code></td>
                <td>Catalog entry, cached GGUF header data, and downloaded files</td>
              </tr>
            </tbody>
          </table>
          <h3 id="87-container-operations">8.7 Container Operations</h3>
          <h4 id="choose-a-deployment">Choose a deployment</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Deployment</th>
                <th>Best suited for</th>
                <th>Process management</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Foreground</td>
                <td>Interactive use and troubleshooting</td>
                <td>Terminal</td>
              </tr>
              <tr>
                <td>Detached</td>
                <td>Background use without installing a service</td>
                <td><code>kronk server</code></td>
              </tr>
              <tr>
                <td>Docker or Compose</td>
                <td>Persistent container deployments</td>
                <td>Docker</td>
              </tr>
              <tr>
                <td>systemd</td>
                <td>Linux login or boot</td>
                <td><code>kronk systemd</code></td>
              </tr>
              <tr>
                <td>launchd</td>
                <td>macOS desktop login</td>
                <td><code>kronk launchd</code></td>
              </tr>
              <tr>
                <td>Helm</td>
                <td>A single server on Kubernetes</td>
                <td>Helm and kubectl</td>
              </tr>
              <tr>
                <td>Windows service</td>
                <td>Unattended Windows operation</td>
                <td><code>kronk service</code></td>
              </tr>
            </tbody>
          </table>
          <h4 id="run-a-persistent-container">Run a persistent container</h4>
          <p>Chapter 2 covers image variants and initial container startup. For a persistent deployment, use a versioned image tag and retain <code>/kronk</code> in a volume. This headless example fully protects the API and exposes it only through the host loopback interface:</p>
          <pre className="code-block"><code className="language-shell">{`docker run -d \\
  --name kronk \\
  --restart unless-stopped \\
  -e KRONK_PROCESSOR=cpu \\
  -e KRONK_AUTHORIZATION_MODE=full-protected \\
  -e KRONK_WEB_ADMIN_ENABLED=false \\
  -p 127.0.0.1:11435:11435 \\
  -v kronk-data:/kronk \\
  ghcr.io/ardanlabs/kronk:vX.Y.Z-cpu`}</code></pre>
          <p>For this CPU container, set <code>ngpu-layers: -1</code> for each language model under <code>models:</code> in <code>/kronk/models/model_config.yaml</code> and run <code>docker restart kronk</code>. See <a href="https://www.kronkai.com/manual#24-libraries">Chapter 2</a> for a CPU example.</p>
          <p>Choose the processor-specific tag documented in Chapter 2. Terminate TLS at a reverse proxy or keep the service on a trusted private network. Read <a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12</a> before exposing an authenticated server remotely.</p>
          <p>The image sets the container API listener to <code>0.0.0.0:11435</code>, peer downloads off, and insecure logging off through environment variables. These override the corresponding YAML settings; host exposure is controlled separately by the published port above.</p>
          <p>On first initialization Kronk creates an administrator token at <code>/kronk/keys/master.jwt</code>. Capture it without printing it or enabling shell tracing:</p>
          <pre className="code-block"><code className="language-shell">{`set +x
KRONK_TOKEN=$(docker exec kronk cat /kronk/keys/master.jwt)`}</code></pre>
          <p>Send <code>Authorization: Bearer $KRONK_TOKEN</code> with protected API requests. Keep the token private and run <code>unset KRONK_TOKEN</code> when finished. This bootstrap also works with the Compose container below; do not disable authentication to obtain a token. See Chapter 12 for token management and scoped credentials.</p>
          <p>Install and inspect models directly in the persistent volume without enabling browser downloads:</p>
          <pre className="code-block"><code className="language-shell">{`docker exec kronk kronk model pull unsloth/Qwen3-0.6B-Q8_0 --local
docker exec kronk kronk catalog list --local`}</code></pre>
          <p>Inspect the running container with:</p>
          <pre className="code-block"><code className="language-shell">{`docker logs -f kronk
docker exec kronk kronk --version
curl http://localhost:11435/v1/liveness`}</code></pre>
          <p>To update a pinned image, pull the new tag and recreate the container with the same volume and settings:</p>
          <pre className="code-block"><code className="language-shell">{`docker pull ghcr.io/ardanlabs/kronk:vX.Y.Z-cpu
docker stop kronk
docker rm kronk
# Repeat the docker run command with the new versioned tag.`}</code></pre>
          <p>Models, configuration, catalog state, and authentication keys remain in the named volume. Removing <code>kronk-data</code> permanently deletes that state and is not part of a normal image update.</p>
          <p><strong>Container resource limits</strong></p>
          <p>Container limits and Kronk's model budgets serve different purposes. Docker and Kubernetes enforce CPU and host-memory limits; Kronk's <code>budget-percent</code> controls model admission, not a hard limit on the whole server process. Leave room for the server, native libraries, temporary allocations, and other work beyond model weights and KV caches. A model fitting Kronk's estimated budget does not guarantee that the container fits its RAM limit.</p>
          <ul>
            <li>CPU quotas can throttle inference and increase latency. Size thread counts and concurrency for the CPU capacity assigned to the container, not the host's total core count.</li>
            <li>A hard RAM limit can cause an OOM kill rather than a recoverable API error. Reducing context size, concurrent sequences, or resident models can lower memory demand. Inspect container memory usage and restarts under realistic load before rollout.</li>
            <li>CPU/RAM limits do not cap GPU VRAM. Device access such as <code>--gpus all</code> is not a per-container VRAM quota or an exclusive reservation. Account for other GPU workloads and leave VRAM headroom; do not treat <code>budget-percent</code> as isolation from other processes.</li>
            <li>With Docker Desktop, the Linux VM's CPU and memory allocation also bounds what containers can use. Increasing a container limit cannot increase the VM's available resources.</li>
          </ul>
          <p>For example, add <code>--cpus=2 --memory=8g</code> to the <code>docker run</code> command to limit it to two CPUs' worth of execution time and 8 GiB of host memory. These are illustrative limits, not sizing recommendations for every model. For Compose, add the equivalent settings to the same override file used for server settings:</p>
          <pre className="code-block"><code className="language-yaml">{`services:
  kronk:
    cpus: 2.0
    mem_limit: 8g`}</code></pre>
          <p>For Helm, set <code>resources.requests</code> and <code>resources.limits</code> in your values file. Requests guide scheduling; limits constrain runtime use. A GPU device request does not by itself specify a VRAM byte limit. See §8.4 for model budgets and Chapter 3 for context and concurrency tuning.</p>
          <p><strong>NVIDIA Jetson: build locally</strong></p>
          <p>Jetson is not part of the published image matrix: there is no automatically published <code>ghcr.io/ardanlabs/kronk:jetson</code> tag. The optional <code>runtime-jetson</code> target requires a Jetson compatible with JetPack 6 / L4T r36 and NVIDIA Container Runtime. Build natively on that device from a reviewed repository checkout, using a local image name:</p>
          <pre className="code-block"><code className="language-shell">{`docker buildx build --load \\
  --platform linux/arm64 \\
  --build-arg LLAMA_PROCESSORS=cuda \\
  --build-arg BUCKY_PROCESSORS=cuda \\
  --target runtime-jetson \\
  -t kronk-jetson:local \\
  -f zarf/docker/kronk/Dockerfile .

docker run -d \\
  --name kronk \\
  --restart unless-stopped \\
  --runtime=nvidia \\
  -e NVIDIA_DRIVER_CAPABILITIES=compute,utility,graphics \\
  -p 127.0.0.1:11435:11435 \\
  -v kronk-data:/kronk \\
  kronk-jetson:local`}</code></pre>
          <p>Use the authentication settings above for a protected deployment. To upgrade, build again from the desired release checkout, then stop and remove the old container and repeat the run command, retaining <code>kronk-data</code>. Validate inference on the actual device; a successful build or liveness response alone does not verify GPU inference.</p>
          <p><strong>Docker Compose</strong></p>
          <p>The Compose files in <a href="https://github.com/ardanlabs/kronk/tree/main/zarf/docker/kronk"><code>zarf/docker/kronk</code></a> use the same container name (<code>kronk</code>) as the examples above, so the <code>docker exec</code> and <code>docker logs</code> commands work unchanged. Compose stores state in the host directory <code>~/.kronk/docker/kronk</code>, not in the <code>kronk-data</code> named volume. Startup prepares directory ownership and seeds an empty directory with the image's libraries and model configuration. Existing nonempty storage is not overwritten or migrated. To reuse named-volume data, stop the old container, back up the volume, and copy its contents to this directory with numeric ownership preserved before starting Compose. Start with <a href="https://www.kronkai.com/manual#23-container-quick-start">2.3 Container Quick Start</a>. All <code>docker compose</code> commands run from the directory holding the files.</p>
          <p>Without a repository checkout, download only the Compose files. Replace <code>main</code> with the release tag of the image you pin:</p>
          <pre className="code-block"><code className="language-shell">{`mkdir kronk && cd kronk
for f in compose.yaml compose.cuda.yaml compose.rocm.yaml compose.vulkan.yaml; do
  curl -fsSLO "https://raw.githubusercontent.com/ardanlabs/kronk/main/zarf/docker/kronk/$f"
done`}</code></pre>
          <p>These variables configure the Compose files. Set them in the shell or in a <code>.env</code> file in the Compose directory:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Variable</th>
                <th>Default</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>KRONK_IMAGE_VERSION</code></td>
                <td><code>latest</code></td>
                <td><code>latest</code> or a release such as <code>vX.Y.Z</code>; pin a release outside local testing</td>
              </tr>
              <tr>
                <td><code>KRONK_BIND_ADDR</code></td>
                <td><code>127.0.0.1</code></td>
                <td>Host address for ports <code>11435</code> and <code>11445</code></td>
              </tr>
              <tr>
                <td><code>KRONK_DOWNLOAD_ENABLED</code></td>
                <td><code>false</code></td>
                <td>Share models and library bundles with other Kronk servers (peer downloads)</td>
              </tr>
              <tr>
                <td><code>KRONK_RENDER_GID</code> / <code>KRONK_VIDEO_GID</code></td>
                <td><code>render</code> / <code>video</code></td>
                <td>Host group IDs for GPU devices (ROCm, Vulkan)</td>
              </tr>
              <tr>
                <td><code>KRONK_TEMPO_HOST</code></td>
                <td>unset</td>
                <td>OTLP endpoint, e.g. <code>tempo:4317</code></td>
              </tr>
            </tbody>
          </table>
          <p>Only set <code>KRONK_BIND_ADDR=0.0.0.0</code> on a trusted network: port <code>11445</code> serves pprof and metrics without authentication, and Docker's published ports are not blocked by host firewalls such as ufw.</p>
          <p>Do not put server settings in <code>.env</code>. Compose uses <code>.env</code> only for the variables that the Compose files refer to, such as those in the table above. Any other variable in <code>.env</code> never reaches the container, and Compose gives no warning. For example, <code>KRONK_AUTHORIZATION_MODE=full-protected</code> in <code>.env</code> leaves the server unprotected. Pass server settings, such as the authentication settings above, through a <code>compose.override.yaml</code> next to the Compose files:</p>
          <pre className="code-block"><code className="language-yaml">{`services:
  kronk:
    environment:
      - KRONK_AUTHORIZATION_MODE=full-protected
      - KRONK_WEB_ADMIN_ENABLED=false`}</code></pre>
          <p>A plain <code>docker compose up -d</code> loads <code>compose.override.yaml</code> automatically. With <code>-f</code> or <code>COMPOSE_FILE</code>, list it last. To avoid repeating <code>-f</code>, create a <code>.env</code> such as this one, which selects Vulkan, loads the override, and pins the image (the separator line makes it work on Windows too):</p>
          <pre className="code-block"><code className="language-text">{`COMPOSE_PATH_SEPARATOR=:
COMPOSE_FILE=compose.vulkan.yaml:compose.override.yaml
KRONK_IMAGE_VERSION=vX.Y.Z`}</code></pre>
          <p>In a repository checkout, <code>make kronk-up KRONK_GPU=vulkan</code> (or <code>cuda</code>, <code>rocm</code>) starts the same from the repository root and adds the override when it exists.</p>
          <p>The GPU files need these host components:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>File</th>
                <th>Host requirements</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>compose.cuda.yaml</code></td>
                <td>NVIDIA driver and <a href="https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html">NVIDIA Container Toolkit</a></td>
              </tr>
              <tr>
                <td><code>compose.rocm.yaml</code></td>
                <td><code>linux/amd64</code>, ROCm-capable kernel driver, <code>/dev/kfd</code> and <code>/dev/dri</code></td>
              </tr>
              <tr>
                <td><code>compose.vulkan.yaml</code></td>
                <td>Mesa Vulkan drivers, <code>/dev/dri</code></td>
              </tr>
            </tbody>
          </table>
          <ul>
            <li>Check the backend in use with <code>docker compose logs kronk | grep "installing/updating libraries"</code>; the <code>processor</code> field shows it. <code>compose.yaml</code> sets <code>KRONK_PROCESSOR=cpu</code>, because the image's software Vulkan driver would otherwise make detection pick <code>vulkan</code> without a GPU.</li>
            <li>NVIDIA: to use specific cards, replace <code>count: all</code> in <code>compose.cuda.yaml</code> with <code>device_ids: ["0"]</code> (indices or UUIDs from <code>nvidia-smi -L</code>).</li>
            <li>ROCm: <code>HIP_VISIBLE_DEVICES</code> and <code>HSA_OVERRIDE_GFX_VERSION</code> are passed through. For an unlisted GPU that is not detected, try <code>HSA_OVERRIDE_GFX_VERSION=10.3.0</code> (RDNA2) or <code>11.0.0</code> (RDNA3). The ROCm image is about 30 GB unpacked; on integrated GPUs, Vulkan is usually smaller and faster.</li>
            <li>Vulkan: <code>VK_LOADER_DRIVERS_SELECT</code> and <code>MESA_VK_DEVICE_SELECT</code> are passed through to pick one GPU.</li>
            <li>Each file is self-contained and pulls the image for its own backend (<code>-cpu</code>, <code>-cuda</code>, <code>-rocm</code>, <code>-vulkan</code>). To run the <code>all</code> image, change the image tag in the matching GPU file to <code>-all</code>.</li>
            <li>Linux containers on macOS use the CPU. Run Kronk natively for Metal. On Windows, use <code>compose.cuda.yaml</code> for NVIDIA GPUs with Docker Desktop and WSL2. Startup errors are covered in <a href="https://www.kronkai.com/manual#172-libraries-and-devices">17.2 Libraries and Devices</a>.</li>
          </ul>
          <p>To upgrade, run from the Compose directory with the same <code>-f</code> files or <code>.env</code>:</p>
          <ul>
            <li>Pinned version: change <code>KRONK_IMAGE_VERSION</code> to the new release, then run <code>docker compose up -d</code>. If you downloaded the Compose files for a release tag, download them again for the new tag first.</li>
            <li><code>latest</code>: run <code>docker compose pull</code>, then <code>docker compose up -d</code>.</li>
          </ul>
          <p><strong>Stop and uninstall without deleting data</strong></p>
          <p>For a container created with <code>docker run</code>:</p>
          <pre className="code-block"><code className="language-shell">{`docker stop kronk
docker rm kronk`}</code></pre>
          <p>For Compose, run from its directory with the same <code>-f</code> files or <code>.env</code> used to start it:</p>
          <pre className="code-block"><code className="language-shell">{`docker compose stop
docker compose down`}</code></pre>
          <p><code>stop</code> leaves the container available to start again; <code>down</code> removes the Compose containers and network. Both retain the bind-mounted <code>~/.kronk/docker/kronk</code> directory, including when <code>down --volumes</code> is used. Deleting this host directory permanently deletes models, configuration, and keys. Back up important data before any deliberate removal. Old <code>kronk-data</code> named volumes are also retained and must not be removed until any migration has been verified.</p>
          <p>The <code>kronk-net</code> network is shared with the <a href="https://www.kronkai.com/manual#153-bundled-observability-stack">observability stack</a> and can remain after both stacks stop; remove it with <code>docker network rm kronk-net</code>.</p>
          <h3 id="88-running-as-a-systemd-service">8.8 Running as a systemd Service</h3>
          <p>On Linux, <code>kronk systemd</code> installs and manages a systemd <strong>user service</strong>. It runs as your normal user and uses your existing <code>~/.kronk</code> models, libraries, and keys. It is separate from <code>kronk server start --detach</code>: systemd owns the process, restarts it after failures, and stores its logs in the journal. Do not use <code>sudo kronk systemd</code>.</p>
          <p>Install Kronk in a permanent location using <code>go install</code>, Homebrew, or a release binary, then run:</p>
          <pre className="code-block"><code className="language-shell">{`kronk systemd install
kronk systemd start
kronk systemd status
curl http://localhost:11435/v1/liveness`}</code></pre>
          <p>Stop any existing foreground or detached server first to avoid port and database-lock conflicts. Use Ctrl-C for a foreground server or <code>kronk server stop</code> for a detached server. Once systemd manages the server, use <code>kronk systemd stop</code> and <code>kronk systemd logs</code> instead.</p>
          <h4 id="installation-and-startup">Installation and Startup</h4>
          <p>The service definition is embedded in the executable; there is no separate download or shell script. Installation records the absolute path of the running executable and writes <code>~/.config/systemd/user/kronk.service</code>. With <code>XDG_CONFIG_HOME</code> set, that directory replaces <code>~/.config</code> for both the service file and the optional configuration file below. Do not install using <code>go run</code>: its temporary executable will disappear.</p>
          <p>Installation enables startup at login but does not start the server. To start at boot without logging in and keep running after logout, use:</p>
          <pre className="code-block"><code className="language-shell">{`kronk systemd install --boot`}</code></pre>
          <p><code>--boot</code> runs <code>loginctl enable-linger</code> for your account. It may require authorization and affects all your user services. If already installed, use <code>loginctl enable-linger</code> directly, or reinstall with <code>--force --boot</code>. A machine-wide service with a dedicated system account is not installed.</p>
          <h4 id="configuration">Configuration</h4>
          <p>The optional <code>~/.config/kronk/kronk.env</code> contains server environment settings (see §8.3). Create its directory if needed and protect sensitive settings:</p>
          <pre className="code-block"><code className="language-shell">{`mkdir -p ~/.config/kronk
touch ~/.config/kronk/kronk.env
chmod 600 ~/.config/kronk/kronk.env`}</code></pre>
          <p>For example:</p>
          <pre className="code-block"><code className="language-text">{`KRONK_WEB_API_HOST=127.0.0.1:11435
KRONK_AUTHORIZATION_MODE=full-protected
KRONK_WEB_ADMIN_ENABLED=false
# Optional GPU settings; use values appropriate to your host:
# KRONK_PROCESSOR=rocm
# PATH=/opt/rocm/bin:/usr/local/bin:/usr/bin:/bin
# LD_LIBRARY_PATH=/opt/rocm/lib`}</code></pre>
          <p>This is not a shell script: use <code>NAME=value</code>, without <code>export</code>, and absolute paths, not <code>~</code>, <code>$HOME</code>, or <code>$PATH</code> substitutions. The service does not read your shell startup files. GPU detection tools and native libraries must be available in its environment. Configure GPU-specific values here if a working interactive shell depends on them.</p>
          <p><code>--base-path</code> or <code>KRONK_BASE_PATH</code> when installing records a custom data directory in the unit; <code>KRONK_BASE_PATH</code> in <code>kronk.env</code> overrides that value. Other shell settings are not copied into the unit automatically. The service loads the existing <code>model_config.yaml</code>; settings in <code>kronk.env</code> override its server settings. The built-in listener default is <code>127.0.0.1:11435</code>, but existing YAML can change it. The example above explicitly selects a local, protected, headless server. Review listener and authentication settings before starting. The initial administrator token is at <code>&lt;base-path&gt;/keys/master.jwt</code>; see <a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12</a> before remote exposure or enabling the BUI.</p>
          <h4 id="managing-and-removing-the-service">Managing and Removing the Service</h4>
          <pre className="code-block"><code className="language-shell">{`kronk systemd stop
kronk systemd start
kronk systemd restart
kronk systemd status
kronk systemd logs
kronk systemd uninstall`}</code></pre>
          <p>Restart after editing <code>kronk.env</code> or upgrading the binary at the same path. If the binary moves, run <code>kronk systemd install --force</code> to update its path, then restart. An existing unit is not overwritten without <code>--force</code>. <code>status</code> reports systemd process state, not HTTP readiness; startup can include library downloads. Check <code>/v1/liveness</code> before sending requests.</p>
          <p>Use <code>systemctl --user edit kronk</code> for systemd overrides. The unit allows 150 seconds to stop. If increasing <code>KRONK_WEB_SHUTDOWN_TIMEOUT</code> above its default of one minute, set <code>TimeoutStopSec</code> to at least twice that timeout plus 30 seconds. The unit requires systemd 240 or newer (<code>Type=exec</code>).</p>
          <p>Uninstall stops and disables the service, removes the unit, and reloads systemd. It preserves models, libraries, keys, <code>kronk.env</code>, and systemd drop-ins. It also preserves user lingering because other services may depend on it; use <code>loginctl disable-linger</code> only if none do.</p>
          <h3 id="89-running-as-a-launchd-agent">8.9 Running as a launchd Agent</h3>
          <p>On macOS, <code>kronk launchd</code> installs and manages a per-user <strong>LaunchAgent</strong>. It runs as you, reuses your existing <code>~/.kronk</code> models, libraries, keys, and server configuration, and starts at desktop login. It is not a system-wide LaunchDaemon and does not run before login or continue after logout. Run the commands as your normal user, not with <code>sudo</code>; a macOS desktop login session must be available.</p>
          <p>Install Kronk in a permanent location using <code>go install</code>, Homebrew, or a release binary, then run:</p>
          <pre className="code-block"><code className="language-shell">{`kronk launchd install
kronk launchd start
kronk launchd status
curl http://localhost:11435/v1/liveness`}</code></pre>
          <p>Installation writes the embedded definition to <code>~/Library/LaunchAgents/com.ardanlabs.kronk.plist</code> and enables startup at login, without loading or starting the agent immediately. It records the absolute path used to invoke Kronk, preserving stable symlinks such as Homebrew's <code>/opt/homebrew/bin/kronk</code> (Apple Silicon) or <code>/usr/local/bin/kronk</code> (Intel). Do not install using <code>go run</code>: its temporary executable will disappear.</p>
          <p>Stop any existing foreground server with Ctrl-C, or a detached server with <code>kronk server stop</code>, before starting the agent. The agent runs <code>kronk server start</code> in the foreground; launchd owns its process and logs. Use <code>kronk launchd stop</code> and <code>kronk launchd logs</code> for that process, not the detached-server commands.</p>
          <h4 id="launchagent-configuration">LaunchAgent Configuration</h4>
          <p><code>--base-path</code> or <code>KRONK_BASE_PATH</code> at installation records a custom data directory. Otherwise Kronk uses <code>~/.kronk</code>. Server settings in the existing <code>model_config.yaml</code> continue to apply (see §8.5). To override settings for the agent, edit its plist's <code>EnvironmentVariables</code> dictionary. For example, add these entries inside that dictionary:</p>
          <pre className="code-block"><code className="language-xml">{`<key>KRONK_WEB_API_HOST</key>
<string>127.0.0.1:11435</string>
<key>KRONK_AUTHORIZATION_MODE</key>
<string>full-protected</string>
<key>KRONK_WEB_ADMIN_ENABLED</key>
<string>false</string>`}</code></pre>
          <p>Launchd does not source shell startup files or read the systemd <code>kronk.env</code> file. Other shell settings are not automatically copied at installation. Use literal values and absolute paths, not <code>~</code>, <code>$HOME</code>, or <code>$PATH</code> substitutions. The plist includes a <code>PATH</code> covering both standard Homebrew locations and macOS system tools. Its initial permissions are <code>0600</code>; keep it private if adding sensitive environment values.</p>
          <p>Validate an edited plist, then reload it:</p>
          <pre className="code-block"><code className="language-shell">{`plutil -lint ~/Library/LaunchAgents/com.ardanlabs.kronk.plist
kronk launchd restart`}</code></pre>
          <p>The built-in API listener default is <code>127.0.0.1:11435</code>, but existing YAML can change it. The environment example above overrides YAML to select a local, protected, headless server. Review the effective settings before starting; the initial administrator token is at <code>&lt;base-path&gt;/keys/master.jwt</code>. See <a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12</a> before remote exposure or enabling the BUI. <code>status</code> shows launchd's agent information, not HTTP readiness; startup may include library downloads. Check <code>/v1/liveness</code> before sending requests.</p>
          <h4 id="launchagent-lifecycle-and-logs">LaunchAgent Lifecycle and Logs</h4>
          <pre className="code-block"><code className="language-shell">{`kronk launchd stop
kronk launchd start
kronk launchd restart
kronk launchd status
kronk launchd logs
kronk launchd uninstall`}</code></pre>
          <p><code>RunAtLoad</code> starts the server when the agent is loaded. <code>KeepAlive</code> restarts it if the process exits, with a 10-second throttle for repeated short-lived runs. <code>stop</code> unloads the agent so it stays stopped for the current login session, until explicitly started again. It starts again at the next desktop login. <code>restart</code> gracefully unloads and reloads the plist, applying configuration changes rather than just killing the process. The plist requests a 150-second <code>ExitTimeOut</code> for graceful HTTP shutdown and model unload, but the effective grace period can depend on macOS. Inspect <code>kronk launchd status</code> for the effective exit timeout. If shutdown can exceed it, reduce <code>KRONK_WEB_SHUTDOWN_TIMEOUT</code> so twice that timeout plus 30 seconds fits the available grace period. Merely increasing <code>ExitTimeOut</code> does not guarantee a longer grace period.</p>
          <p>Both standard output and standard error append to <code>~/Library/Logs/kronk/kronk.log</code>. <code>logs</code> follows that file, including after rotation; Ctrl-C stops following, not the server. Arrange log rotation if running long-term, since launchd does not impose a size limit on this file.</p>
          <p>Restart after upgrading the binary at the same path. If its location changes, reinstall with <code>kronk launchd install --force</code>, then restart. <code>--force</code> replaces the plist and resets manual plist edits; save those edits first. Models, keys, server YAML configuration, and logs are preserved. Uninstall unloads and disables the agent and removes its plist, retaining server data and logs. Any environment settings stored only in the removed plist are removed with it.</p>
          <h3 id="810-kubernetes-with-helm">8.10 Kubernetes with Helm</h3>
          <p>The chart in <code>zarf/helm/kronk</code> runs the published image as one server with a retained data PVC; it does not provide synchronized HA. Requirements are an existing Kubernetes 1.27+ cluster, Helm 3, kubectl, a default StorageClass (or configured storage), and enough node memory/disk for your models. The default claim is <code>50Gi</code> RWO. Image and model downloads require network access.</p>
          <p>From a repository checkout, copy the CPU example to your own values file and install into the intended cluster:</p>
          <pre className="code-block"><code className="language-shell">{`kubectl config current-context
cp zarf/helm/kronk/examples/cpu.yaml my-kronk.yaml
helm upgrade --install kronk zarf/helm/kronk -n kronk --create-namespace \\
  -f my-kronk.yaml --wait --timeout 20m
helm test kronk -n kronk
kubectl port-forward -n kronk service/kronk 11435:11435`}</code></pre>
          <p>The chart defaults to <code>authenticated</code> mode with the BUI disabled. Port-forwarding provides temporary local access; keep authentication enabled and configure TLS and access restrictions before exposing the API remotely. Optional metrics also expose unauthenticated pprof and must remain restricted to trusted clients.</p>
          <p>GPU deployments require compatible node drivers, device access, and runtime configuration; selecting an image variant does not provision a GPU. CPU smoke tests do not validate GPU inference. Uninstall retains data, but deleting its PVC <strong>or namespace</strong> can destroy models and keys. Back up before maintenance.</p>
          <p>See the <a href="https://github.com/ardanlabs/kronk/blob/main/zarf/helm/kronk/README.md">Helm chart README</a> for the complete first-request walkthrough, backend selection, configuration, troubleshooting, upgrades, and storage/key management. Keep deployment overrides in your own values file rather than editing the chart.</p>
          <h3 id="811-diagnosing-server-and-resource-problems">8.11 Diagnosing Server and Resource Problems</h3>
          <p>Check the error message as well as the status code. These examples apply before a response starts. Once streaming begins, check the stream and server logs for errors because the HTTP status can no longer change.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Symptom</th>
                <th>What to check or do</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Detached start returns but the API is unreachable</td>
                <td>Follow <code>kronk server logs</code> with the same data root. Check for a port conflict, invalid timeouts, or library errors. Retry readiness while startup continues.</td>
              </tr>
              <tr>
                <td>Readiness succeeds but inference fails</td>
                <td>Check the installed ID with <code>kronk model list</code> and the backend and device in the startup logs. Test the affected model directly.</td>
              </tr>
              <tr>
                <td>Configuration changes have no effect</td>
                <td>Check the service account, selected file, environment, and startup flags. Restart the correct instance.</td>
              </tr>
              <tr>
                <td>Updated model still behaves as before</td>
                <td>Unload the idle model and issue a new request to load the updated files.</td>
              </tr>
              <tr>
                <td><code>429</code> for insufficient memory</td>
                <td>Compare the model estimate with <code>/v1/pool/budget</code>. Reduce context or concurrency, or choose a smaller model if it cannot fit alone.</td>
              </tr>
              <tr>
                <td><code>429</code> while waiting for admission</td>
                <td>Reduce concurrent requests and retry after current work finishes.</td>
              </tr>
              <tr>
                <td><code>503</code> because the pool cannot free space</td>
                <td>Wait for active work to finish. Check <code>kronk model ps</code> for idle models in other pools that you can unload.</td>
              </tr>
              <tr>
                <td><code>504</code> inference deadline exceeded</td>
                <td>Include queue time and model loading when sizing the deadline. Adjust the write timeout too, as described in <a href="#83-essential-server-configuration">§8.3</a>.</td>
              </tr>
              <tr>
                <td><code>400</code> when unloading an active model</td>
                <td>Wait for its requests to finish before unloading.</td>
              </tr>
              <tr>
                <td><code>404</code> when unloading a model</td>
                <td>Check the loaded ID and variant with <code>kronk model ps</code>. The model may already have expired.</td>
              </tr>
            </tbody>
          </table>
          <h3 id="812-running-as-a-windows-service">8.12 Running as a Windows Service</h3>
          <p>On Windows, <code>kronk service</code> manages a machine-wide service through the Windows Service Control Manager (SCM). <strong>Real Windows validation has not yet been performed</strong>; verify the installation on Windows 11 before relying on unattended operation, especially GPU inference.</p>
          <h4 id="installation-and-startup">Installation and Startup</h4>
          <p>Install <code>kronk.exe</code> at a permanent absolute path in an administrator-controlled location, such as <code>C:\Program Files\Kronk\kronk.exe</code>. Do not register a temporary <code>go run</code> executable or a binary in a directory writable by untrusted users. Keep the executable and its parent directories protected against replacement. The service records the executable path; moving it breaks startup.</p>
          <p>From an elevated PowerShell with Kronk on <code>PATH</code>:</p>
          <pre className="code-block"><code className="language-powershell">{`kronk service install
kronk service start
kronk service status
curl.exe http://localhost:11435/v1/liveness`}</code></pre>
          <p>Stop any foreground server with Ctrl-C, or detached server with <code>kronk server stop</code>, before starting the service to avoid port and database-lock conflicts. Installation only registers the service; it does not start it. The default startup type is automatic, including startup at boot without login. Use <code>kronk service install --start-type manual</code> for explicit startup instead; <code>--start-type auto</code> selects the default.</p>
          <p>The service runs independently of your terminal and interactive login. Manage it with <code>kronk service</code>, not <code>kronk server stop</code> or <code>kronk server logs</code>.</p>
          <h4 id="accounts-data-and-configuration">Accounts, Data, and Configuration</h4>
          <p>The default identity is <code>NT AUTHORITY\LocalService</code>. <code>--account</code> supports built-in service accounts and named accounts. For example:</p>
          <pre className="code-block"><code className="language-powershell">{`kronk service install --account 'NT AUTHORITY\\NetworkService'
kronk service install --account 'CONTOSO\\kronk-svc'`}</code></pre>
          <p>These are alternative installations, not commands to run in sequence. For a named account, installation securely prompts for its password in the terminal; do not put the password in command arguments. Ensure the account has the Windows <strong>Log on as a service</strong> right and that local/domain policy does not deny it. Use the least-privileged account that can access the required files, devices, and network resources. Plan for account password changes and validate startup again after updating credentials.</p>
          <p>The data root defaults to <code>%ProgramData%\Kronk</code>. The existing global <code>--base-path</code> flag (or <code>KRONK_BASE_PATH</code>) at installation selects another root:</p>
          <pre className="code-block"><code className="language-powershell">{`kronk --base-path 'D:\\KronkData' service install --start-type auto -- --api-host=127.0.0.1:11435 --web-admin-enabled=false`}</code></pre>
          <p>Server flags go after <code>--</code>; install flags go before it. Detached mode (<code>--detach</code>/<code>-d</code>) and secrets in server arguments are rejected. Arguments are stored in the service registration and must not contain tokens, passwords, or API keys. Store secrets in the existing server configuration file, <code>&lt;base-path&gt;\models\model_config.yaml</code>, protected by Windows ACLs, instead (see §8.5). Installation creates a new dedicated data directory with a protected, inheritable ACL and administrator ownership. Its parent directories must already exist and be administrator-controlled. Drive roots and reparse points (including junctions and symbolic links) are not supported as service data locations.</p>
          <p>Existing data trees are checked recursively, not silently migrated or re-permissioned. Owners and access rules must be limited to Administrators, SYSTEM, and the selected service account, which must have full control. Installation rejects incompatible trees, including files copied with explicit permissions for another user. Use a new directory or have an administrator review ownership and ACLs throughout the tree. Changing service accounts may require preparing a new directory or securing the existing tree for the new identity first. Do not grant broad read access to keys or config.</p>
          <p>The service does not reuse your interactive user's <code>~/.kronk</code>, shell profile, mapped drives, or per-user environment automatically. Use absolute paths and the same explicit base path for local model/library preparation. Review the existing YAML before starting: it can change listeners and authentication. Keep the API on loopback unless deliberately securing remote access. No firewall exposure is configured automatically; remote access requires operator firewall rules, authentication, and appropriate network/TLS protection.</p>
          <p>GPU drivers, native libraries, profile-dependent configuration, proxy settings, and network credentials available in an interactive session may be unavailable in the service session. LocalService does not inherit your user's network credentials. Verify downloads and representative inference under the actual service account; an interactive <code>kronk diagnose</code> alone is not proof of service GPU or network access.</p>
          <h4 id="lifecycle-logs-and-removal">Lifecycle, Logs, and Removal</h4>
          <pre className="code-block"><code className="language-powershell">{`kronk service stop
kronk service start
kronk service restart
kronk service status
kronk service logs
kronk service uninstall`}</code></pre>
          <p><code>stop</code> waits for graceful HTTP shutdown and model-pool shutdown. Allow active shutdown to finish before replacing the executable or touching data. <code>status</code> reports SCM state, not HTTP readiness; probe <code>/v1/liveness</code> at the configured API address and test inference separately. Startup may include library downloads. CLI start/stop waits are bounded to five minutes; a timeout does not kill the server or prove it stopped. Check status and logs before retrying. Startup or shutdown that exceeds this interval may be reported as unresponsive by Windows; native operations are not forcibly interrupted. Windows may impose a shorter deadline during system shutdown; validate loaded-model shutdown on the target host before relying on reboot-time cleanup.</p>
          <p>Standard output and standard error append to <code>&lt;base-path&gt;\service.log</code>. Lifecycle entries also go to the Windows Event Log. <code>logs</code> discovers the base path from the installed service and follows <code>service.log</code>; Ctrl-C stops the follower, not the service. Log rotation is operator-controlled: stop the service, wait for shutdown, archive or rename <code>service.log</code>, then start again. Protect archived logs as well; there is no automatic rotation to rely on.</p>
          <p>Stop before upgrading the binary at the same path, then start it again. To change the executable path, startup type, account, or installed arguments, stop the service and reinstall with <code>kronk service install --force</code>, supplying the intended settings again. <code>--force</code> replaces only a <strong>stopped</strong> service registration; it is not a way to overwrite a running service. Installation still does not start the replacement.</p>
          <p>Omitting <code>--account</code> during a force update preserves the registered identity and its stored password. Other install settings, base-path selection, and server arguments are taken from the new invocation; supply them again rather than assuming they are merged with the previous registration.</p>
          <p>Uninstall removes the service registration, not user data. Stop first, then uninstall; models, libraries, keys, configuration, and logs remain in the data root. Back up that directory before maintenance and delete it only as a separate, deliberate operator action.</p>
          <h4 id="verify-the-installation-on-windows-11">Verify the installation on Windows 11</h4>
          <ol>
            <li>Confirm that installation leaves the service stopped. Check that the service account can access the data root and that other users cannot read its secrets.</li>
            <li>Start the service. Check <code>kronk service status</code>, <code>/v1/readiness</code>, and a representative inference request. Confirm the device in <code>kronk service logs</code>. A GPU available to an interactive user may be unavailable to the service.</li>
            <li>Check lifecycle messages in Event Viewer. Stop and restart the service, then confirm that requests succeed again.</li>
            <li>For automatic startup, reboot and verify readiness and inference before anyone signs in. Check access to any required network resources.</li>
          </ol>
          <h3 id="813-related-administration-guides">8.13 Related Administration Guides</h3>
          <ul>
            <li><a href="https://www.kronkai.com/manual#chapter-2-installation-quick-start">Chapter 2</a> covers installation, libraries, image variants, and data paths.</li>
            <li><a href="https://www.kronkai.com/manual#chapter-3-model-configuration">Chapter 3</a> covers model settings and memory planning.</li>
            <li><a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12</a> covers credentials, authorization, and remote access.</li>
            <li><a href="https://www.kronkai.com/manual#chapter-13-browser-ui-bui">Chapter 13</a> covers browser login and administration.</li>
            <li><a href="https://www.kronkai.com/manual#chapter-15-observability">Chapter 15</a> covers logs, metrics, tracing, and profiling.</li>
            <li><a href="https://www.kronkai.com/manual#chapter-16-mcp-service">Chapter 16</a> covers MCP access and search configuration.</li>
            <li><a href="https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription">Chapter 18</a> covers audio transcription.</li>
            <li><a href="https://www.kronkai.com/manual#chapter-19-malina-image-generation">Chapter 19</a> covers image generation.</li>
          </ul>
          <h2 id="chapter-9-api-endpoints">Chapter 9: API Endpoints</h2>
          <p>Kronk exposes several familiar inference API formats. This chapter describes their wire contracts and the Kronk-specific details needed to use them. See <a href="https://www.kronkai.com/manual#chapter-10-request-parameters">Chapter 10</a> for generation and sampling parameters.</p>
          <h3 id="91-api-conventions">9.1 API Conventions</h3>
          <p>The examples use the default server address, <code>http://localhost:11435</code>. JSON endpoints accept <code>Content-Type: application/json</code>. Streaming endpoints use Server-Sent Events (SSE).</p>
          <p>Send a single JSON object per inference request. Trailing whitespace is fine; another value or other trailing data returns HTTP 400. The following limits include all fields, base64 data and whitespace, even for chunked uploads:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>JSON request</th>
                <th>Maximum body size</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Chat Completions, Responses, Messages and Decisions</td>
                <td>64 MiB</td>
              </tr>
              <tr>
                <td>Embeddings, reranking, tokenization and image generation</td>
                <td>8 MiB</td>
              </tr>
              <tr>
                <td>Speech</td>
                <td>1 MiB</td>
              </tr>
            </tbody>
          </table>
          <p>Decisions accept up to 128 nested objects and arrays, counting the root object. Split oversized batches, shorten histories or resize inline media before retrying.</p>
          <h4 id="authorization">Authorization</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Mode</th>
                <th>Model discovery</th>
                <th>Inference</th>
                <th>Management</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>open</code> (default)</td>
                <td>Public</td>
                <td>Public</td>
                <td>Public</td>
              </tr>
              <tr>
                <td><code>management</code></td>
                <td>Public</td>
                <td>Public</td>
                <td>Admin token</td>
              </tr>
              <tr>
                <td><code>authenticated</code></td>
                <td>Valid token</td>
                <td>Valid token</td>
                <td>Admin token</td>
              </tr>
              <tr>
                <td><code>full-protected</code></td>
                <td>Valid token</td>
                <td>Endpoint grant or admin token</td>
                <td>Admin token</td>
              </tr>
            </tbody>
          </table>
          <p>Send a token in the request header when required. The examples assume open access unless they show this header:</p>
          <pre className="code-block"><code className="language-text">{`Authorization: Bearer <token>`}</code></pre>
          <p>External auth providers must also be configured to enforce authentication. See <a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12</a> for token creation, endpoint grants, and rate limits.</p>
          <h4 id="http-errors">HTTP errors</h4>
          <p>Application errors use an OpenAI-style error object (the Messages API uses its Anthropic error format):</p>
          <pre className="code-block"><code className="language-json">{`{
  "error": {
    "message": "missing model field",
    "type": "invalid_request_error",
    "code": "invalid_argument"
  }
}`}</code></pre>
          <p>Use the status and error message together to choose the next action:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>HTTP status</th>
                <th>What to do</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>400</td>
                <td>Correct the request or select a model that supports the operation.</td>
              </tr>
              <tr>
                <td>401 / 403</td>
                <td>Check the token, its expiry, and the required grant or admin access.</td>
              </tr>
              <tr>
                <td>404</td>
                <td>Check the route, installed model ID, and URL encoding.</td>
              </tr>
              <tr>
                <td>409</td>
                <td>Resolve the conflict with the current resource state before retrying.</td>
              </tr>
              <tr>
                <td>429</td>
                <td>Wait for a quota or admission limit to clear. For memory or model limits, reduce the workload instead.</td>
              </tr>
              <tr>
                <td>500 / 501</td>
                <td>Check the server logs for a failure or select a supported operation.</td>
              </tr>
              <tr>
                <td>503</td>
                <td>Wait for capacity or unload an idle model.</td>
              </tr>
              <tr>
                <td>504</td>
                <td>Shorten the request or review the inference deadline and queue time.</td>
              </tr>
            </tbody>
          </table>
          <p>See <a href="https://www.kronkai.com/manual#811-diagnosing-server-and-resource-problems">Chapter 8 §8.11</a> for resource and timeout errors.</p>
          <h4 id="recognizing-a-complete-response">Recognizing a complete response</h4>
          <p>Errors before streaming begins use the JSON error format and HTTP status above. Once SSE headers have been sent, a generation failure is reported inside the stream and the HTTP status cannot change. Clients must check stream error records rather than treating HTTP 200 as successful completion.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>API</th>
                <th>Normal end</th>
                <th>What else to check</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Chat Completions</td>
                <td>A final choice, optional usage chunk, then <code>[DONE]</code></td>
                <td>An <code>error</code> record can also precede <code>[DONE]</code>. Inspect <code>finish_reason</code> for an output limit or tool call.</td>
              </tr>
              <tr>
                <td>Responses</td>
                <td><code>response.completed</code></td>
                <td><code>response.incomplete</code> reports an output limit. <code>response.failed</code> and <code>error</code> report failures.</td>
              </tr>
              <tr>
                <td>Messages</td>
                <td><code>message_stop</code></td>
                <td>Check <code>stop_reason</code> in <code>message_delta</code> and watch for an <code>error</code> event.</td>
              </tr>
              <tr>
                <td>Streaming image generation or edit</td>
                <td><code>result</code></td>
                <td><code>error</code> reports a failure. The separate global progress feed has no per-request result.</td>
              </tr>
              <tr>
                <td>Speech</td>
                <td>Complete audio body</td>
                <td>Errors return JSON. Speech does not support SSE.</td>
              </tr>
            </tbody>
          </table>
          <p>Treat a disconnected stream without its expected terminal record as interrupted.</p>
          <h3 id="92-endpoint-overview">9.2 Endpoint Overview</h3>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Method and path</th>
                <th>Purpose</th>
                <th>Grant in <code>full-protected</code></th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>POST /v1/chat/completions</code></td>
                <td>OpenAI-style chat</td>
                <td><code>chat-completions</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/responses</code></td>
                <td>OpenAI-style responses</td>
                <td><code>responses</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/messages</code></td>
                <td>Anthropic-style messages</td>
                <td><code>messages</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/embeddings</code></td>
                <td>Embed text</td>
                <td><code>embeddings</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/rerank</code></td>
                <td>Rank documents</td>
                <td><code>rerank</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/reranking</code></td>
                <td>Alias for <code>/v1/rerank</code></td>
                <td><code>rerank</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/systemone</code></td>
                <td>Evaluate decision questions</td>
                <td><code>decision</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/decide</code></td>
                <td>Alias for <code>/v1/systemone</code></td>
                <td><code>decision</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/tokenize</code></td>
                <td>Count tokens</td>
                <td><code>tokenize</code></td>
              </tr>
              <tr>
                <td><code>GET /v1/models</code></td>
                <td>List available models</td>
                <td>None</td>
              </tr>
              <tr>
                <td><code>GET /v1/models/&#123;model&#125;</code></td>
                <td>Retrieve one model</td>
                <td>None</td>
              </tr>
              <tr>
                <td><code>POST /v1/images/generations</code></td>
                <td>Generate an image</td>
                <td><code>image-generations</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/images/edits</code></td>
                <td>Edit an image</td>
                <td><code>image-generations</code></td>
              </tr>
              <tr>
                <td><code>GET /v1/images/events</code></td>
                <td>Follow server-wide image progress</td>
                <td><code>image-generations</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/audio/speech</code></td>
                <td>Generate buffered speech</td>
                <td><code>speech</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/audio/transcriptions</code></td>
                <td>Transcribe audio</td>
                <td><code>transcriptions</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/audio/translations</code></td>
                <td>Translate audio into English</td>
                <td><code>transcriptions</code></td>
              </tr>
            </tbody>
          </table>
          <p>Model discovery requires a valid token in both protected inference modes, even though it has no endpoint grant. Sections 9.11 through 9.14 cover management routes. Speech requests are described in <a href="#915-text-to-speech">§9.15</a>.</p>
          <h3 id="93-chat-completions-and-tool-calls">9.3 Chat Completions and Tool Calls</h3>
          <p><code>POST /v1/chat/completions</code> accepts an OpenAI-style <code>model</code> and <code>messages</code> request:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [
    { "role": "system", "content": "Be concise." },
    { "role": "user", "content": "What is the capital of France?" }
  ]
}`}</code></pre>
          <p>A non-streaming response contains one entry in <code>choices</code> with an assistant <code>message</code> and a <code>finish_reason</code>. The response also includes token <code>usage</code>. Thinking models can return <code>reasoning_content</code>. Set the top-level <code>enable_thinking</code> boolean to request or suppress thinking when the model and its chat template support that option.</p>
          <p>The optional <code>n</code> field may be omitted, <code>null</code>, or <code>1</code>; other values are rejected because multiple choices are not supported.</p>
          <p>Use <code>max_completion_tokens</code> to set the output-token limit. The legacy <code>max_tokens</code> name remains supported; if both are supplied, <code>max_completion_tokens</code> takes precedence. Use <code>stop</code> with a string or an array of up to four strings to end generation when Kronk encounters one of those sequences. The matched sequence is omitted from the response. A custom stop has <code>finish_reason: "stop"</code>; a response that reaches its output-token limit has <code>finish_reason: "length"</code>.</p>
          <p>Set <code>"stream": true</code> to receive chat completion chunks as SSE records:</p>
          <pre className="code-block"><code className="language-text">{`data: {"id":"chatcmpl-...","object":"chat.completion.chunk",...}

data: [DONE]`}</code></pre>
          <p>By default, streaming chunks omit <code>usage</code>. To request usage, set <code>"stream_options": &#123;"include_usage": true&#125;</code>. Each completion chunk then has <code>"usage": null</code>, and Kronk sends one additional chunk before <code>[DONE]</code> with an empty <code>choices</code> array and the final usage totals. This option affects the streaming response; it does not change generation or server-side accounting.</p>
          <p>For a streamed tool call, group <code>delta.tool_calls</code> by <code>index</code>. The function name can arrive before its arguments. Append argument strings in arrival order and wait for <code>finish_reason: "tool_calls"</code> before parsing and validating the arguments. The final delta can be empty.</p>
          <p><code>usage.completion_tokens</code> includes all generated tokens, including reasoning, control, and tool-call syntax that does not appear as assistant text. <code>usage.completion_tokens_details.reasoning_tokens</code> reports the reasoning subset. <code>usage.total_tokens</code> is the sum of <code>prompt_tokens</code> and <code>completion_tokens</code>.</p>
          <h4 id="tool-calls">Tool calls</h4>
          <p>Add OpenAI-style function definitions in <code>tools</code> and use <code>"tool_choice": "auto"</code> to let the model select one. Tool calling requires a compatible model, chat template, and output parser; adding <code>tools</code> cannot give an incompatible model tool-calling ability. Use <code>"none"</code> to withhold tools and prevent structured tool-call output, <code>"required"</code> to request a call from a compatible model template, or the OpenAI forced-function object to limit the request to one declared function. With required or forced selection, generation fails if the model calls a function outside the selection or finishes normally without a call. A token limit or a client-supplied stop sequence can still end generation without a call. Wait for successful completion before executing a streamed call.</p>
          <p>For example, send this request to <code>POST /v1/chat/completions</code>:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [{ "role": "user", "content": "What is the weather in Paris?" }],
  "tools": [
    {
      "type": "function",
      "function": {
        "name": "get_weather",
        "description": "Get current weather for a city.",
        "parameters": {
          "type": "object",
          "properties": { "location": { "type": "string" } },
          "required": ["location"]
        }
      }
    }
  ],
  "tool_choice": "auto"
}`}</code></pre>
          <p>If the model requests the tool, <code>choices[0].message</code> can look like this:</p>
          <pre className="code-block"><code className="language-json">{`{
  "role": "assistant",
  "content": "",
  "tool_calls": [
    {
      "id": "call_abc123",
      "type": "function",
      "function": {
        "name": "get_weather",
        "arguments": "{\\"location\\":\\"Paris\\"}"
      }
    }
  ]
}`}</code></pre>
          <p>Your application validates and executes the requested function. Append the assistant message and one <code>tool</code> result per call, matching each <code>tool_call_id</code> to the returned <code>id</code>. Send the full conversation to the same endpoint:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [
    { "role": "user", "content": "What is the weather in Paris?" },
    {
      "role": "assistant",
      "content": "",
      "tool_calls": [
        {
          "id": "call_abc123",
          "type": "function",
          "function": {
            "name": "get_weather",
            "arguments": "{\\"location\\":\\"Paris\\"}"
          }
        }
      ]
    },
    {
      "role": "tool",
      "tool_call_id": "call_abc123",
      "content": "18 °C and sunny"
    }
  ]
}`}</code></pre>
          <p>Read the answer from <code>choices[0].message.content</code>. Include <code>tools</code> again if you want to allow more calls. To select a specific declared function, set <code>tool_choice</code> to <code>&#123;"type":"function","function":&#123;"name":"get_weather"&#125;&#125;</code>.</p>
          <h3 id="94-responses-api">9.4 Responses API</h3>
          <p><code>POST /v1/responses</code> accepts <code>input</code> as a string:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "input": "Explain quantum computing in simple terms."
}`}</code></pre>
          <p>For conversations, send an array of messages, reasoning items, function calls and call results. For a single user turn, you can instead send a flat array of <code>input_text</code> and <code>input_image</code> parts. To include those parts alongside history, put them in a message's <code>content</code> array. Mixing parts and history items at the top level returns HTTP 400.</p>
          <p>A non-streaming response places generated messages or function calls in <code>output</code>. Tools use Responses-style tool definitions. <code>tool_choice</code> accepts <code>"none"</code>, <code>"auto"</code>, or <code>"required"</code>. Select a specific function with the Responses form <code>&#123;"type":"function","name":"get_weather"&#125;</code>. The same selection rules apply as for Chat Completions.</p>
          <p>In both modes, <code>output</code> is <code>[]</code> when the model produces no items. Message and reasoning items appear in the order their text first appears. A reasoning-only response has no empty assistant message. A call without arguments uses the string <code>"&#123;&#125;"</code>.</p>
          <p>This is a compatible inference interface, not a stored-response service. Send the full conversation and function-call results in <code>input</code>; <code>previous_response_id</code> does not retrieve earlier turns, and <code>store</code> does not enable response persistence. File and <code>input_file</code> content parts are rejected.</p>
          <p>For example, after executing a returned <code>function_call</code>, send its <code>arguments</code> and <code>call_id</code> back with the original user message and a <code>function_call_output</code> that references the same <code>call_id</code>. Both items require a nonblank string <code>call_id</code>. A <code>function_call</code> also requires a nonblank string <code>name</code> and an <code>arguments</code> string containing a JSON object. Use the call ID, not the output item's <code>id</code>:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "input": [
    { "role": "user", "content": "What is the weather in Paris?" },
    {
      "type": "function_call",
      "call_id": "call_abc123",
      "name": "get_weather",
      "arguments": "{\\"location\\":\\"Paris\\"}"
    },
    {
      "type": "function_call_output",
      "call_id": "call_abc123",
      "output": "18 °C and sunny"
    }
  ]
}`}</code></pre>
          <p>Responses-native <code>text.format</code> supports <code>text</code>, <code>json_object</code>, and <code>json_schema</code>. For <code>json_schema</code>, provide a nonempty <code>name</code> and a <code>schema</code> object; optional <code>description</code> and <code>strict</code> are retained in response metadata. The supported schema subset is described in <a href="https://www.kronkai.com/manual#106-structured-output">Chapter 10 §10.6</a>. For example:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "input": "Return a language name.",
  "text": {
    "format": {
      "type": "json_schema",
      "name": "language",
      "schema": { "type": "string" }
    }
  }
}`}</code></pre>
          <p><code>reasoning.effort</code> accepts the same string values as Kronk's top-level <code>reasoning_effort</code>. Model/template support determines its effect. Existing top-level controls take precedence: <code>json_schema</code>, then a nonempty <code>grammar</code>, then <code>response_format</code>, then <code>text.format</code>; <code>reasoning_effort</code> overrides <code>reasoning.effort</code>. Prefer one format control per request.</p>
          <p>Response metadata retains instructions, user, metadata, tool definitions, reasoning configuration, and the selected text format. Generated reasoning is returned in <code>output</code> items with <code>type: "reasoning"</code> and <code>summary: [&#123;"type":"summary_text","text":"..."&#125;]</code>, not in the top-level <code>reasoning.summary</code> configuration field. That configuration accepts <code>auto</code>, <code>concise</code>, or <code>detailed</code>; it does not request a separate summarization pass or change the model's emitted reasoning. Reasoning items resent in conversation history are ignored; resend assistant messages and function calls as well.</p>
          <p>The HTTP body must contain exactly one JSON document; trailing whitespace is allowed, but additional values or garbage are rejected. Numeric schema values retain their JSON precision when decoded by the model server.</p>
          <p>Use <code>max_output_tokens</code> to set the Responses output limit. It takes precedence over both compatibility aliases, <code>max_completion_tokens</code> and <code>max_tokens</code>, in that order. As a Kronk extension, <code>stop</code> accepts a string or an array of up to four strings and ends generation when one is encountered; the matched sequence is omitted from the output. When the output-token limit is reached, the response has <code>status: "incomplete"</code>, <code>completed_at: null</code>, and:</p>
          <pre className="code-block"><code className="language-json">{`{ "incomplete_details": { "reason": "max_output_tokens" } }`}</code></pre>
          <p>Output items have the same <code>incomplete</code> status. Usage reports all generated output tokens in <code>output_tokens</code>, including reasoning and tool-call syntax; <code>output_tokens_details.reasoning_tokens</code> supplies the reasoning subset, and <code>total_tokens</code> includes both input and output.</p>
          <p>With <code>"stream": true</code>, each SSE record has a named event and matching JSON payload. Read <code>response.usage</code> from <code>response.completed</code> or <code>response.incomplete</code>. Unlike Chat Completions, Responses includes these totals automatically, without <code>stream_options.include_usage</code>. A text response commonly includes:</p>
          <pre className="code-block"><code className="language-text">{`event: response.created
data: {"type":"response.created",...}

event: response.output_text.delta
data: {"type":"response.output_text.delta","delta":"...",...}

event: response.completed
data: {"type":"response.completed",...}`}</code></pre>
          <p>Function calls produce corresponding <code>response.function_call_arguments.delta</code> and <code>.done</code> events. Reasoning has an output-item lifecycle and <code>response.reasoning_summary_part.added</code>, <code>response.reasoning_summary_text.delta</code>, <code>.done</code>, and <code>response.reasoning_summary_part.done</code> events, with <code>item_id</code>, <code>output_index</code>, and <code>summary_index</code> identifying each summary part. A token-limited stream ends with <code>response.incomplete</code> instead of <code>response.completed</code> and its embedded response carries the same incomplete details as a non-streaming response.</p>
          <p>On <code>response.failed</code>, read <code>response.error.code</code> and <code>response.error.message</code> from the embedded response. On a standalone <code>error</code> event, read the top-level <code>message</code> instead. Both end the stream. If the connection closes before any terminal event, discard the in-progress snapshot as an incomplete result.</p>
          <h3 id="95-anthropic-messages-api">9.5 Anthropic Messages API</h3>
          <p><code>POST /v1/messages</code> provides an Anthropic-style interface. <code>model</code> and a positive <code>max_tokens</code> are required:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "max_tokens": 256,
  "system": "Be concise.",
  "messages": [{ "role": "user", "content": "What is the capital of France?" }]
}`}</code></pre>
          <p><code>system</code> and message <code>content</code> may be strings or arrays of content blocks. The API supports text, image, <code>tool_use</code>, and <code>tool_result</code> blocks, subject to the selected model's capabilities. Anthropic-style tool definitions use <code>name</code>, <code>description</code>, and <code>input_schema</code>.</p>
          <p>Message roles must be <code>user</code> or <code>assistant</code>; <code>system</code> accepts only text. Tool definitions require an object <code>input_schema</code>. The complete schema is retained, but describing constraints in a tool schema does not guarantee that every model enforces them. Tool-result <code>content</code> accepts a string or an array of text/image blocks. Place <code>tool_result</code> blocks before any follow-up text or images in the user message. <code>is_error: true</code> marks the result visibly as <code>Tool execution failed: ...</code> for the model.</p>
          <p><code>tool_choice</code> supports <code>&#123;"type":"auto"&#125;</code>, <code>&#123;"type":"any"&#125;</code> (require a tool), <code>&#123;"type":"tool","name":"lookup"&#125;</code> (select a declared tool), and <code>&#123;"type":"none"&#125;</code>. These use Kronk's model-dependent tool selection; they do not guarantee schema-valid arguments. Setting <code>disable_parallel_tool_use</code> to <code>true</code>, or supplying <code>thinking</code> or <code>output_config</code>, is not supported and is rejected. Hosted tools, document blocks, and thinking blocks are not supported.</p>
          <p>With <code>"stream": true</code>, Kronk emits Anthropic-style named events including <code>message_start</code>, <code>content_block_start</code>, <code>content_block_delta</code>, <code>content_block_stop</code>, <code>message_delta</code>, and <code>message_stop</code>. Text streams as generated; tool blocks are emitted with complete arguments after generation, not as fine-grained argument fragments. Initial <code>message_start.usage.input_tokens</code> may be zero; final cumulative input/output totals are supplied in <code>message_delta.usage</code>.</p>
          <p>Responses include the standard <code>request-id</code> header and its legacy <code>anthropic-request-id</code> alias. HTTP errors use <code>&#123;"type":"error","error":&#123;"type":"invalid_request_error","message":"..."&#125;&#125;</code> with the error type and HTTP status appropriate to the failure. After a stream is committed, inference errors use SSE rather than appending an HTTP JSON body; transport failures can terminate the stream without a final event.</p>
          <p>Custom <code>stop_sequences</code> are not supported and are rejected. A request that reaches <code>max_tokens</code> returns <code>stop_reason: "max_tokens"</code>; natural completion uses <code>end_turn</code>, and a completed tool call uses <code>tool_use</code>. Streaming and non-streaming responses use the same mapping.</p>
          <h3 id="96-embeddings">9.6 Embeddings</h3>
          <p><code>POST /v1/embeddings</code> accepts one string or an array of strings:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "Qwen/Qwen3-Embedding-0.6B-Q8_0",
  "input": ["First document", "Second document"]
}`}</code></pre>
          <p>The response contains <code>object</code>, <code>created</code>, <code>model</code>, a <code>data</code> array, and <code>usage</code>. Each data item has an <code>index</code> and an <code>embedding</code> vector. Use an embedding model with sequence pooling. A filename containing <code>embedding</code> does not make a generation model compatible. Models without sequence pooling fail to load for embedding.</p>
          <p>Inputs exceeding the model's effective token limit are rejected by default. Set <code>truncate: true</code> to truncate them; the default <code>truncate_direction: "right"</code> drops the end, while <code>"left"</code> drops the beginning. The effective limit can include batch limits as well as the context window. Kronk includes the vocabulary's special tokens in the limit and in <code>usage</code>. Do not manually append an end token. Truncation preserves required beginning and end tokens, including a final separator for WordPiece models.</p>
          <p>Omit <code>dimensions</code> for the full vector. For models that support shorter vectors, set it to a positive integer no larger than the model's output width. Kronk selects the first <code>dimensions</code> values before L2 normalization. Invalid inputs and dimensions return HTTP 400.</p>
          <p>Each request accepts up to 2,048 inputs and 4,194,304 returned vector values in total. For example, at 4,096 dimensions, send up to 1,024 inputs per request. Split larger batches or reduce <code>dimensions</code> where the model supports it.</p>
          <h3 id="97-reranking">9.7 Reranking</h3>
          <p><code>POST /v1/rerank</code> and <code>POST /v1/reranking</code> are equivalent. Supply a reranker model, a query, and a nonempty array of at most 2,048 documents. <code>top_n</code> limits the results, not the number of documents scored:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "gpustack/bge-reranker-v2-m3-Q8_0",
  "query": "What is machine learning?",
  "documents": [
    "Machine learning is a branch of artificial intelligence.",
    "The weather is sunny."
  ],
  "top_n": 1,
  "return_documents": true
}`}</code></pre>
          <p>Results are sorted by descending relevance and returned in <code>data</code>, not <code>results</code>:</p>
          <pre className="code-block"><code className="language-json">{`{
  "object": "list",
  "created": 1738857600,
  "model": "gpustack/bge-reranker-v2-m3-Q8_0",
  "data": [
    {
      "index": 0,
      "relevance_score": 0.91,
      "document": "Machine learning is a branch of artificial intelligence."
    }
  ],
  "usage": { "prompt_tokens": 24, "total_tokens": 24 }
}`}</code></pre>
          <p>Documents are omitted from results by default. Set <code>return_documents</code> to <code>true</code> when the response should include their text. Omit <code>top_n</code> to return all documents or set it to a positive integer. Values larger than the document count return all documents. Invalid queries, document arrays, oversized pairs and invalid <code>top_n</code> values return HTTP 400.</p>
          <h4 id="model-compatibility-and-scores">Model compatibility and scores</h4>
          <p>Reranking requires a GGUF with a supported relevance-scoring head. A model name containing <code>rerank</code> is not sufficient; incompatible files fail to load instead of returning placeholder scores. Embedding models cannot be used as rerankers.</p>
          <p>Supported Qwen3 reranker GGUFs must include rank-pooling metadata, a two-class <code>yes</code>/<code>no</code> head, and an embedded <code>rerank</code> prompt containing <code>&#123;query&#125;</code> and <code>&#123;document&#125;</code>. Kronk uses that prompt and returns the probability of <code>yes</code>. For example, install a compatible file with:</p>
          <pre className="code-block"><code className="language-shell">{`kronk model pull ggml-org/Qwen3-Reranker-0.6B-Q8_0-GGUF/qwen3-reranker-0.6b-q8_0.gguf --local`}</code></pre>
          <p>The <code>mradermacher/Qwen3-Reranker-4B-GGUF/Qwen3-Reranker-4B.Q8_0.gguf</code> file does not contain a reranking head and is not supported by this endpoint. Use a GGUF converted with the required reranking output; renaming a file or supplying a chat template does not add that output.</p>
          <p>BGE-style scores range from 0 to 1. Scores are model-specific: do not reuse filtering thresholds across rerankers without evaluating them on representative queries and documents.</p>
          <p>Each formatted query-document pair, including prompt and special tokens, must fit the context window and batch token limits. Kronk rejects oversized pairs without truncation. Shorten or split the document, or increase <code>context-window</code>, <code>prefill-batch-size</code>, and <code>physical-batch-size</code> as needed within the model's supported limits.</p>
          <h3 id="98-decisions">9.8 Decisions</h3>
          <p><code>POST /v1/decide</code> and <code>POST /v1/systemone</code> accept the same request and return one answer per question about a shared <code>state</code>. Use a decision model. Its protocol determines which inputs it accepts, how it scores answers, and whether asking several questions together can change the results.</p>
          <h4 id="decision-requests">Decision requests</h4>
          <p>Supply a model ID, shared JSON state, and a nonempty <code>questions</code> object. Choose a distinct ID for each question. For example, save this request as <code>decision.json</code>:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "chaoliangUNSW/Jev-Style-0.8B-Decision-v3-Q8_0",
  "state": {
    "customer_message": "I was charged twice and need this fixed today.",
    "account_tier": "business"
  },
  "questions": {
    "route": {
      "type": "choice",
      "instructions": "Which team should handle this request?",
      "criteria": {
        "billing": "Payments, invoices, refunds, and duplicate charges",
        "technical_support": "Product bugs and technical problems",
        "sales": "Plans, pricing, and new purchases"
      }
    },
    "urgency": {
      "type": "score",
      "instructions": "How urgent is this request?",
      "criteria": ["not urgent", "normal", "urgent", "critical"]
    },
    "requires_human": {
      "type": "noul",
      "instructions": "Should a human review this request?"
    }
  }
}`}</code></pre>
          <p>Send it to the server with the decision model installed:</p>
          <pre className="code-block"><code className="language-shell">{`curl --fail-with-body http://localhost:11435/v1/decide \\
  -H 'Content-Type: application/json' \\
  --data-binary @decision.json`}</code></pre>
          <h4 id="question-types">Question types</h4>
          <p>Each question needs a <code>type</code>. Include <code>instructions</code> unless the protocol allows you to omit them. Use <code>criteria</code> to define the possible answers.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Type</th>
                <th>Request criteria</th>
                <th>Response</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>choice</code></td>
                <td>Object whose keys are option names and values describe each option</td>
                <td>Selected <code>choice</code>, option <code>probabilities</code>, and <code>confidence</code></td>
              </tr>
              <tr>
                <td><code>score</code></td>
                <td>Ordered array of 2–10 levels by default, 1–255 for H2O Lightning, or 2–256 for Nemotron</td>
                <td>Numeric <code>score</code>, level <code>legend</code>, level <code>probabilities</code>, and <code>confidence</code></td>
              </tr>
              <tr>
                <td><code>noul</code></td>
                <td>Optional object with <code>false</code> and <code>true</code> descriptions</td>
                <td>Probability of <code>true</code> in <code>noul</code>, from 0 through 1</td>
              </tr>
            </tbody>
          </table>
          <p>Most protocols, including Kev, accept 1–255 options per <code>choice</code> question. Check the model's limits on individual questions and on the entire request:</p>
          <ul>
            <li>NVIDIA Nemotron 3.5 Decision accepts up to 512 questions per request. Each <code>choice</code> question needs 2–256 options and each <code>score</code> question needs 2–256 levels. The state and each individual question must fit together in the context window.</li>
            <li>Decision2 accepts 2–255 options per choice question. Two questions with 128 options each are valid if each prompt fits.</li>
            <li>Clef and Clef Omni allow 255 scores across the entire request. Count one per choice option, one per score level, and two per <code>noul</code> question. For example, 127 two-option questions fit this limit, but 128 do not.</li>
            <li>OpenJEV with a <code>systemone</code> template accepts at most 52 options. Other OpenJEV models compare larger sets in groups, then compare the winners.</li>
            <li>Models that assign a label to each option need enough usable single-token labels for all options or score levels. The available labels depend on the model.</li>
          </ul>
          <p>Field order can affect results. Keep the order of state fields, questions, instructions, and criteria stable when comparing runs. Nemotron, Nimble, and both LFM3 d1 protocols preserve nested field order. Lev and Decision2 sort structured state keys. Clef sorts structured keys and choice options.</p>
          <h4 id="decision-responses">Decision responses</h4>
          <p>Match <code>answers</code> to your question IDs. Score levels start at zero, so the four urgency levels below run from 0 to 3. A fractional score is possible even when every level is an integer. For example:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "chaoliangUNSW/Jev-Style-0.8B-Decision-v3-Q8_0",
  "answers": {
    "route": {
      "type": "choice",
      "choice": "billing",
      "probabilities": {
        "billing": 0.96,
        "technical_support": 0.03,
        "sales": 0.01
      },
      "confidence": 0.94
    },
    "urgency": {
      "type": "score",
      "score": 2.69,
      "legend": {
        "0": "not urgent",
        "1": "normal",
        "2": "urgent",
        "3": "critical"
      },
      "probabilities": {
        "0": 0.01,
        "1": 0.04,
        "2": 0.2,
        "3": 0.75
      },
      "confidence": 0.69
    },
    "requires_human": {
      "type": "noul",
      "noul": 0.83
    }
  },
  "usage": {
    "input_tokens": 132,
    "output_tokens": 0
  }
}`}</code></pre>
          <p>Decision answers do not generate text, so <code>usage.output_tokens</code> is zero. <code>confidence</code> measures how strongly the model favors an answer. It need not equal the winning probability. Evaluate thresholds on representative data before applying them to a different model or protocol.</p>
          <h4 id="protocol-compatibility">Protocol compatibility</h4>
          <p>Kronk selects the protocol from the installed model. Unless noted below, provide instructions for every question and use text or structured JSON without media attachments.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Protocol or family</th>
                <th>Request and answer behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>OpenJEV and Jev-Style</td>
                <td>Choice confidence compares the winning probability with a uniform distribution. Score confidence reflects how closely the probabilities cluster around the most likely level.</td>
              </tr>
              <tr>
                <td>Laya/Julia, Lev, Kev, Nimble</td>
                <td>Text and structured inputs only. Use the model's supported criteria and check the returned legend for scores.</td>
              </tr>
              <tr>
                <td>Clef</td>
                <td>Vision-capable models accept images with a compatible projector and image-capable <code>systemone</code> template.</td>
              </tr>
              <tr>
                <td><code>cloudflare-clef-omni</code></td>
                <td>Accepts image and audio state with a compatible projector. Spoken instructions are unsupported.</td>
              </tr>
              <tr>
                <td><code>pplx-decider</code></td>
                <td>Evaluates each question independently.</td>
              </tr>
              <tr>
                <td><code>granite-switch</code></td>
                <td>Requires non-null state and a model with the embedded decision adapter and template. Evaluates questions independently and reports the probability-weighted mean score.</td>
              </tr>
              <tr>
                <td><code>h2o-lightning</code></td>
                <td>Requires non-null state. Omitted or empty instructions use the default question. Choice and score counts cannot exceed the model's label count or 255. Scores are probability-weighted means.</td>
              </tr>
              <tr>
                <td><code>lfm2-d1</code></td>
                <td>Returns model-calibrated option probabilities.</td>
              </tr>
              <tr>
                <td><code>lfm2-d1-omni</code></td>
                <td>Accepts null state. Text only, even with a projector. Reports the probability-weighted mean score.</td>
              </tr>
              <tr>
                <td><code>lfm3-d1</code></td>
                <td>Reports the median score level. Choice and score confidence equal the highest answer probability.</td>
              </tr>
              <tr>
                <td><code>lfm3-d1-omni</code></td>
                <td>Same scoring as <code>lfm3-d1</code>, with image and audio state and spoken instructions when a compatible projector is installed.</td>
              </tr>
              <tr>
                <td><code>nvidia-nemotron-decision</code></td>
                <td>Accepts text and structured JSON only. Scores are probability-weighted means of zero-based levels. Choice and score confidence follow the same rules as OpenJEV and Jev-Style.</td>
              </tr>
              <tr>
                <td><code>vllm-decision2</code></td>
                <td>Requires text, object, or array state and at least two choice options. Confidence measures how concentrated the answer probabilities are using normalized entropy.</td>
              </tr>
              <tr>
                <td><code>vllm-d3</code></td>
                <td>Omitted or empty instructions use the default question. Uses the same confidence measure as Decision2.</td>
              </tr>
            </tbody>
          </table>
          <p>For Nemotron, the HTTP request must include <code>state</code>, but its value can be <code>null</code>. If you omit <code>instructions</code> or set them to <code>null</code>, Kronk sends the model a null question. Nemotron has no default question. An empty string stays an empty string.</p>
          <h4 id="images-and-audio">Images and audio</h4>
          <p>Send media separately from <code>state</code>. Use nonempty base64 strings or base64 data URLs such as <code>data:image/jpeg;base64,...</code> and <code>data:audio/wav;base64,...</code>. Kronk does not fetch remote URLs or interpret attachments nested inside <code>state</code>. Video is unsupported. A projector alone cannot enable media on a text-only model. See <a href="https://www.kronkai.com/manual#chapter-11-multimodal-models">Chapter 11</a> for media and projector requirements.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Model</th>
                <th>Top-level fields and order before <code>state</code></th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Vision-capable Clef</td>
                <td><code>images</code> only, in array order. Use JPEG, PNG, GIF, or WebP.</td>
              </tr>
              <tr>
                <td>LFM3 d1 Omni</td>
                <td><code>images</code> first, then the image and audio entries in <code>files</code> in array order.</td>
              </tr>
              <tr>
                <td>Clef Omni</td>
                <td><code>images</code> and mixed <code>files</code>. All images precede all audio clips, preserving order within each kind.</td>
              </tr>
            </tbody>
          </table>
          <p>Only LFM3 d1 Omni accepts spoken question instructions. Replace the placeholder with the encoded audio in this example:</p>
          <pre className="code-block"><code className="language-json">{`{
  "type": "noul",
  "instructions": {
    "type": "input_audio",
    "input_audio": {
      "data": "data:audio/wav;base64,...",
      "format": "wav"
    }
  }
}`}</code></pre>
          <p><code>input_audio.data</code> must contain nonempty base64 audio or an audio base64 data URL. Only an instructions object with the exact <code>type</code> value <code>input_audio</code> triggers audio decoding; other structured instructions and state remain ordinary JSON.</p>
          <h4 id="input-limits-and-concurrency">Input limits and concurrency</h4>
          <p>The formatted prompt must fit <code>context-window</code>. Media counts toward <code>usage.input_tokens</code> and the prompt limit. For Kev, Laya/Julia, Clef and Clef Omni, each prompt must also fit one physical batch. If the prompt exceeds that batch, shorten it or increase <code>prefill-batch-size</code> in the model configuration. For Kev, start with the default <code>prefill-batch-size: 2048</code>. Larger batches can reserve substantially more GPU memory even for short prompts.</p>
          <p>Requests that exceed option, label, or prompt limits return HTTP 400 (<code>invalid_argument</code>). In the Go SDK, check <code>model.ErrDecisionRequest</code> for option or label counts and <code>model.ErrDecisionBudget</code> for prompt limits. Limit the number and dimensions of images from untrusted sources. See <a href="https://www.kronkai.com/manual#chapter-3-model-configuration">Chapter 3</a> for context and batch settings.</p>
          <ul>
            <li>Laya/Julia trims each option to 48 text tokens and may shorten options further or trim the question to meet the model's head target. It preserves the state. The model reserves at least eight tokens for the question and four per option including its marker, so the head can exceed that target. The context and physical batch limits still apply to the resulting prompt.</li>
            <li>H2O Lightning limits state to 32,000 tokens before escaping special tokens.</li>
            <li>LFM2 d1 Omni limits a prompt to the smaller of 16,384 tokens and the context window. For <code>n</code> options, the question budget is <code>B = max(96, min(24 × n + 32, 8192))</code> tokens, including its control token. Each option allows <code>max(2, floor((B - 3 × n) / n))</code> tokens, including its leading space and key. Two options allow 96 question tokens and 45 tokens per option. State must fit the remaining prompt budget.</li>
            <li>Decision2, D3, LFM2 d1 Omni, and both LFM3 d1 protocols can require more memory as the context window increases, even with a small prefill batch. Increasing <code>nseq-max</code> does not increase parallel execution for D3, LFM2 d1 Omni, or either LFM3 d1 protocol.</li>
          </ul>
          <p>With a compatible runtime, LFM3 d1 and LFM3 d1 Omni can evaluate up to 16 questions together within one request. Groups also split at the context limit. <code>usage.input_tokens</code> counts shared state and media once per group. Probabilities and confidence can differ from asking each question separately. Changing one question can affect other answers in the same group, even when the replacement has the same token count. For independent comparisons, submit one question per request.</p>
          <p>Requests with spoken instructions and runtimes without grouping support evaluate questions separately. Grouping never combines different requests or raises the limit for a single question. Concurrent requests to the same LFM3 d1 model run one at a time.</p>
          <h3 id="99-tokenization">9.9 Tokenization</h3>
          <p><code>POST /v1/tokenize</code> requires a nonempty input string and returns a token <strong>count</strong>, not token IDs:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "input": "The quick brown fox",
  "apply_template": true,
  "add_generation_prompt": true
}`}</code></pre>
          <p><code>apply_template</code> defaults to <code>false</code> for a raw count. When enabled, Kronk counts a single user message with the model's Chat template defaults, including thinking and reasoning effort. Set <code>add_generation_prompt</code> to override the model's assistant prefix setting, which defaults to <code>true</code>. Use JSON booleans for both flags. Raw counts ignore <code>add_generation_prompt</code>.</p>
          <pre className="code-block"><code className="language-json">{`{
  "object": "tokenize",
  "created": 1738857600,
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "tokens": 11
}`}</code></pre>
          <h3 id="910-models-image-generation-and-audio-transcription">9.10 Models, Image Generation, and Audio Transcription</h3>
          <h4 id="model-discovery">Model discovery</h4>
          <p><code>GET /v1/models</code> returns an OpenAI-style list of models and configured model variants whose base models are installed locally. A catalog entry alone does not make a model available. An installed model need not be loaded in memory. Use <code>GET /v1/kronk/models/ps</code> to see loaded models. Each discovery item includes <code>id</code>, <code>object</code>, <code>created</code>, and <code>owned_by</code>. The <code>id</code> uses the canonical <code>provider/modelID</code> form, including any variant suffix. <code>owned_by</code> comes from model metadata when available and otherwise defaults to <code>kronk</code>.</p>
          <p><code>GET /v1/models/&#123;model&#125;</code> returns the corresponding OpenAI-style model object for one model ID. It returns <code>404 Not Found</code> when the model is not available. For routes with <code>&#123;model&#125;</code>, encode the entire ID as one URL path segment. For example, use <code>unsloth/Qwen3-0.6B-Q8_0</code> in JSON but encode <code>/</code> as <code>%2F</code> in the URL:</p>
          <pre className="code-block"><code className="language-shell">{`curl --fail-with-body http://localhost:11435/v1/models/unsloth%2FQwen3-0.6B-Q8_0`}</code></pre>
          <h4 id="image-generation-and-editing">Image generation and editing</h4>
          <p><code>POST /v1/images/generations</code> accepts an OpenAI-style text-to-image request and generates one PNG with a locally installed Malina model bundle:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "sd-1.5",
  "prompt": "A lighthouse during a thunderstorm",
  "size": "512x512",
  "response_format": "b64_json",
  "negative_prompt": "blurry",
  "steps": 20,
  "cfg_scale": 7,
  "seed": -1
}`}</code></pre>
          <p><code>size</code> defaults to <code>512x512</code>. The response contains <code>created</code> and a <code>data</code> array whose single item contains <code>b64_json</code>, <code>seed</code>, <code>width</code>, and <code>height</code>. Only <code>n: 1</code>, <code>response_format: "b64_json"</code>, and PNG output are supported.</p>
          <p><code>POST /v1/images/edits</code> accepts the same controls as multipart form fields and requires an <code>image</code> PNG or JPEG file. The optional <code>strength</code> field controls how far the result may depart from the source and defaults to <code>0.75</code>; its range is greater than zero through <code>1</code>. When <code>size</code> is omitted, Kronk scales the source proportionally to fit within 1024 pixels per side, then rounds down to the model's required multiple (normally eight). The file must be at most 25 MiB, the entire multipart request at most 26 MiB, and the decoded image at most 33,554,432 pixels. Resizing that needs more than 256 MiB of temporary storage is rejected. For very tall or wide inputs, resize locally before uploading. Both image routes support <code>negative_prompt</code>, <code>steps</code>, <code>cfg_scale</code>, and <code>seed</code> and require the <code>image-generations</code> inference permission in <code>full-protected</code> mode.</p>
          <pre className="code-block"><code className="language-shell">{`curl http://localhost:11435/v1/images/edits \\
  -F model=sd-1.5 \\
  -F prompt='A watercolor illustration at sunset' \\
  -F image=@source.png \\
  -F strength=0.6 \\
  -F steps=20`}</code></pre>
          <p><code>GET /v1/images/events</code> opens a server-wide SSE stream. The first event reports <code>scope: "global"</code> and <code>status: "connected"</code>. Subsequent <code>status: "progress"</code> events report Malina sampling only, with <code>step</code>, <code>steps</code>, <code>percent</code>, and <code>seconds_per_step</code>. This feed does not report model loading or identify the request or client.</p>
          <p>For loading and generation progress on one request, set <code>stream: true</code> in the generation JSON body or <code>stream=true</code> in the edit multipart fields. Failures before the first event return a JSON error with an HTTP error status, including HTTP 429 for an admission timeout. Once streaming begins, the POST returns SSE with named <code>progress</code> events with <code>scope: "request"</code>, <code>step</code>, <code>steps</code>, and <code>percent</code>. Events may also include <code>stage</code>, <code>detail</code>, <code>unit</code>, and <code>sample_pass</code>. The stream ends with a <code>result</code> event containing the normal image response or an <code>error</code> event with <code>error.code</code>, <code>error.type</code>, and <code>error.message</code> in its JSON data. A zero <code>steps</code> means unknown total work. Disconnecting requests cancellation, which may take time. Requests without streaming return JSON.</p>
          <p>Mage-Flow Turbo and MiniT2I B/16 accept text generation only. MiniT2I requires 512×512 and defaults to 100 steps and CFG 6. Both Mage-Flow bundles default to 4 steps and CFG 1 and require dimensions divisible by 16.</p>
          <p>Mage-Flow Edit Turbo and MOSS Image Edit HQ require <code>/v1/images/edits</code>. Automatic sizing rounds both down to multiples of 16. Mage-Flow Edit Turbo and Klein Base use the upload as a reference. Omit <code>strength</code> for reference edits and MOSS Image Edit HQ. Klein Base defaults to 20 steps and CFG 4.</p>
          <p>The HTTP API does not offer ControlNet, ADetailer, video generation, or upscaling. See <a href="https://www.kronkai.com/manual#chapter-19-malina-image-generation">Chapter 19</a> for Malina model requirements and capabilities.</p>
          <h4 id="audio-transcription-and-translation">Audio transcription and translation</h4>
          <p><code>POST /v1/audio/transcriptions</code> accepts multipart audio uploads and uses the Bucky speech-to-text runtime. <code>POST /v1/audio/translations</code> accepts the same file, model, prompt, temperature, and response-format fields and translates speech from a supported language into English. Their request fields, formats, and administrative operations are documented in <a href="https://www.kronkai.com/manual#1861-request-and-response">Chapter 18</a>.</p>
          <h3 id="911-kronk-administration">9.11 Kronk Administration</h3>
          <p>These routes manage the llama.cpp runtime, local GGUF models, and the personal model catalog. Mutating routes may stream progress or perform network and disk operations. Clients should use the exact <code>/v1/kronk/...</code> prefix; the shorter <code>/v1/libs</code>, <code>/v1/models/pull</code>, and <code>/v1/catalog</code> forms are not aliases.</p>
          <h4 id="libraries">Libraries</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Method and path</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>GET /v1/kronk/libs</code></td>
                <td>Show the active llama.cpp library installation and upgrade state</td>
              </tr>
              <tr>
                <td><code>GET /v1/kronk/libs/integrity</code></td>
                <td>Hash and verify the selected llama.cpp bundle against Yzma's release manifest</td>
              </tr>
              <tr>
                <td><code>GET /v1/kronk/libs/combinations</code></td>
                <td>List supported operating-system, architecture, and processor combinations</td>
              </tr>
              <tr>
                <td><code>GET /v1/kronk/libs/installs</code></td>
                <td>List installed library bundles</td>
              </tr>
              <tr>
                <td><code>POST /v1/kronk/libs/pull</code></td>
                <td>Install a library bundle and stream progress</td>
              </tr>
              <tr>
                <td><code>DELETE /v1/kronk/libs/installs</code></td>
                <td>Remove the bundle selected by <code>arch</code>, <code>os</code>, and <code>processor</code> query parameters</td>
              </tr>
            </tbody>
          </table>
          <p><code>POST /v1/kronk/libs/pull</code> accepts optional <code>arch</code>, <code>os</code>, <code>processor</code>, and <code>version</code> query parameters. Supply <code>arch</code>, <code>os</code>, and <code>processor</code> together for a cross-platform bundle; omit all three to operate on the active platform. A version can be externally pinned as <code>VERSION@sha256:&lt;64-hex-digest&gt;</code>. Yzma checks the raw release-manifest bytes against that digest and then verifies the selected archive before extraction.</p>
          <p><code>GET /v1/kronk/libs/integrity</code> hashes the installed files and compares them with the file digests in Yzma's release manifest. Its optional <code>version</code> query parameter accepts the same pinned syntax, allowing the caller to supply the trusted manifest digest rather than trusting the server's install record or manifest host. The response identifies the backend, version, platform triple, overall result, per-file states, and changed, missing, or unexpected counts. Kronk's default llama.cpp version already carries its published manifest digest, so default downloads and startup verification use the authenticated manifest without an operator-supplied version.</p>
          <p>Every successful runtime-integrity response includes <code>verified_at</code>, <code>bundle_manifest_version</code>, and <code>bundle_digest</code>. The digest is a stable identity for the selected runtime files, independent of archive serialization. The response also exposes per-file verification evidence. When verification fails, the digest and verification time are omitted.</p>
          <p>This digest identifies the installed bytes; it does not establish that they are acceptable. Compare it with an allowlist obtained outside the server's mutable runtime environment. <code>manifest_authenticated</code> separately reports whether the publisher manifest was authenticated by an externally supplied pin.</p>
          <p>Verification requires a Yzma install record and a release manifest containing per-file hashes. A release or upstream asset with archive hashes only returns an error rather than claiming the installed files are verified.</p>
          <h4 id="models">Models</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Method and path</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>GET /v1/kronk/models</code></td>
                <td>List locally installed GGUF models with Kronk metadata</td>
              </tr>
              <tr>
                <td><code>GET /v1/kronk/models/integrity</code></td>
                <td>List local artifact digests and persisted verification evidence without hashing model files</td>
              </tr>
              <tr>
                <td><code>GET /v1/kronk/models/integrity/&#123;model&#125;</code></td>
                <td>Return integrity information for one local model without inspecting other models</td>
              </tr>
              <tr>
                <td><code>GET /v1/kronk/models/&#123;model&#125;</code></td>
                <td>Show detailed metadata and effective configuration for one model</td>
              </tr>
              <tr>
                <td><code>GET /v1/kronk/models/ps</code></td>
                <td>List models currently loaded in the pool</td>
              </tr>
              <tr>
                <td><code>GET /v1/kronk/models/slots</code></td>
                <td>Inspect processing slots and their current activity by model</td>
              </tr>
              <tr>
                <td><code>GET /v1/kronk/models/imc-sessions</code></td>
                <td>List active incremental-message-cache sessions</td>
              </tr>
              <tr>
                <td><code>GET /v1/kronk/models/imc-system-caches</code></td>
                <td>Inspect cached system prompts by model</td>
              </tr>
              <tr>
                <td><code>POST /v1/kronk/models/index</code></td>
                <td>Rebuild the index and return file counts: <code>verified</code>, <code>failed</code>, <code>unverified</code> (no checksum)</td>
              </tr>
              <tr>
                <td><code>POST /v1/kronk/models/pull</code></td>
                <td>Download a model and optional companion files and stream progress</td>
              </tr>
              <tr>
                <td><code>POST /v1/kronk/models/autotune</code></td>
                <td>Resolve an automatically tuned runtime configuration for a model</td>
              </tr>
              <tr>
                <td><code>POST /v1/kronk/models/vram</code></td>
                <td>Estimate model memory use for the requested runtime settings</td>
              </tr>
              <tr>
                <td><code>POST /v1/kronk/models/unload</code></td>
                <td>Unload a model or playground instance from the pool</td>
              </tr>
              <tr>
                <td><code>DELETE /v1/kronk/models/&#123;model&#125;</code></td>
                <td>Remove a locally installed model</td>
              </tr>
            </tbody>
          </table>
          <p>Use <code>GET /v1/kronk/models?extended-config=true</code> to include resolved model settings where available. For discovery without administrative metadata, use <a href="#910-models-image-generation-and-audio-transcription">§9.10</a>. See <a href="https://www.kronkai.com/manual#chapter-5-message-caching">Chapter 5</a> for the difference between conversation sessions and shared system caches.</p>
          <h4 id="download-or-update-a-model">Download or update a model</h4>
          <p>Send a catalog ID or a model source in <code>model_url</code>. This example checks for updates even if the server already has a complete copy:</p>
          <pre className="code-block"><code className="language-shell">{`curl --fail-with-body -N http://localhost:11435/v1/kronk/models/pull \\
  -H 'Content-Type: application/json' \\
  -d '{"model_url":"unsloth/Qwen3-0.6B-Q8_0","update":true}'`}</code></pre>
          <p>Omit <code>update</code> to reuse complete files. To override a projector, supply <code>proj_url</code>. A <code>draft</code> override requires both <code>method</code> and <code>url</code>. For example, send this JSON to the same endpoint to select a specific companion:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model_url": "ggml-org/Inkling-2-Mini-Q8_0",
  "draft": {
    "method": "dflash2",
    "url": "https://huggingface.co/maternion/Inkling-2-Mini-DFlash2-GGUF/resolve/main/Inkling-2-Mini-DFlash2-Draft-BF16.gguf"
  }
}`}</code></pre>
          <p>Read each SSE <code>data</code> record as JSON. Progress records can include <code>meta</code> and <code>progress</code>. A successful pull ends with <code>status: "downloaded"</code> and <code>model_files</code>, even when files were reused. <code>proj_file</code> and <code>draft_file</code> identify installed companions when present. A failure after HTTP 200 can appear as an error message in <code>status</code>. Do not assume success if the stream closes without the success record.</p>
          <p>Unload a running model before expecting it to use updated files. See <a href="https://www.kronkai.com/manual#86-catalog-operations">Chapter 8 §8.6</a> for source selection and updates, and <a href="https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp">Chapter 6</a> for draft compatibility.</p>
          <h4 id="model-integrity">Model integrity</h4>
          <p><code>GET /v1/kronk/models/integrity</code> returns each indexed physical model with its weight shards and any projector or draft companion. Each artifact includes the local filename and size, its Hugging Face SHA-256 digest when available, and one of these evidence states. For example:</p>
          <pre className="code-block"><code className="language-json">{`{
  "object": "model_integrity.list",
  "data": [
    {
      "id": "Qwen3-VL-30B-Q4_K_M",
      "owned_by": "unsloth",
      "model_family": "Qwen3-VL-30B-GGUF",
      "status": "unavailable",
      "verified": false,
      "artifacts": [
        {
          "role": "weights",
          "filename": "Qwen3-VL-30B-Q4_K_M.gguf",
          "digest": "sha256:1111111111111111111111111111111111111111111111111111111111111111",
          "size": 18456789012,
          "status": "verified",
          "verified": true,
          "verified_at": "2026-08-07T14:35:09Z"
        },
        {
          "role": "projection",
          "filename": "mmproj-Qwen3-VL-30B-Q4_K_M.gguf",
          "size": 734567890,
          "status": "unavailable",
          "verified": false,
          "reason": "digest_unavailable"
        }
      ]
    }
  ]
}`}</code></pre>
          <p><code>GET /v1/kronk/models/integrity/&#123;model&#125;</code> returns one model object without the list envelope. For example, a model with only verified weights returns:</p>
          <pre className="code-block"><code className="language-json">{`{
  "id": "Qwen3-VL-30B-Q4_K_M",
  "owned_by": "unsloth",
  "model_family": "Qwen3-VL-30B-GGUF",
  "status": "verified",
  "verified": true,
  "artifacts": [
    {
      "role": "weights",
      "filename": "Qwen3-VL-30B-Q4_K_M.gguf",
      "digest": "sha256:1111111111111111111111111111111111111111111111111111111111111111",
      "size": 18456789012,
      "status": "verified",
      "verified": true,
      "verified_at": "2026-08-07T14:35:09Z"
    }
  ]
}`}</code></pre>
          <p>The targeted route returns <code>404 Not Found</code> when the model is not present in the local index. It is preferable to the collection route on installations with a large model inventory when a caller needs only one model.</p>
          <p>The response envelope and model fields are:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Field</th>
                <th>Meaning</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>object</code></td>
                <td>Always <code>model_integrity.list</code>.</td>
              </tr>
              <tr>
                <td><code>data</code></td>
                <td>Models physically present in the local model index. Configured extension aliases are not duplicated here.</td>
              </tr>
              <tr>
                <td><code>id</code></td>
                <td>Kronk model ID from the local index.</td>
              </tr>
              <tr>
                <td><code>owned_by</code></td>
                <td>Provider or organization directory containing the model.</td>
              </tr>
              <tr>
                <td><code>model_family</code></td>
                <td>Model-family directory containing the artifacts.</td>
              </tr>
              <tr>
                <td><code>status</code></td>
                <td>Least trustworthy status among the model's required artifacts: <code>unavailable</code>, then <code>stale</code>, then <code>unverified</code>, then <code>verified</code>.</td>
              </tr>
              <tr>
                <td><code>verified</code></td>
                <td><code>true</code> only when every required artifact has status <code>verified</code>.</td>
              </tr>
              <tr>
                <td><code>artifacts</code></td>
                <td>Weight shards followed by an optional projector and optional draft companion.</td>
              </tr>
            </tbody>
          </table>
          <p>Each artifact provides:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Field</th>
                <th>Meaning</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>role</code></td>
                <td><code>weights</code>, <code>projection</code>, <code>mtp</code>, or <code>draft</code> for a non-MTP companion. Each weight shard is a separate artifact.</td>
              </tr>
              <tr>
                <td><code>filename</code></td>
                <td>Basename of the local artifact.</td>
              </tr>
              <tr>
                <td><code>digest</code></td>
                <td>Hugging Face Git LFS SHA-256 identity in <code>sha256:&lt;hex&gt;</code> form. Omitted when unavailable.</td>
              </tr>
              <tr>
                <td><code>size</code></td>
                <td>Current local file size in bytes. It is <code>0</code> when an indexed file is absent.</td>
              </tr>
              <tr>
                <td><code>status</code></td>
                <td>Current evidence state described below.</td>
              </tr>
              <tr>
                <td><code>verified</code></td>
                <td>Convenience boolean that is <code>true</code> only for status <code>verified</code>.</td>
              </tr>
              <tr>
                <td><code>verified_at</code></td>
                <td>UTC time of the last successful full-file verification. Omitted when no usable verification record exists.</td>
              </tr>
              <tr>
                <td><code>reason</code></td>
                <td>Machine-readable explanation when applicable: <code>digest_unavailable</code> or <code>file_metadata_changed</code>.</td>
              </tr>
            </tbody>
          </table>
          <p>Artifact statuses mean:</p>
          <ul>
            <li><code>verified</code>: the published digest, previous verification, file size, and modification time agree.</li>
            <li><code>unverified</code>: a published digest exists without a verification record.</li>
            <li><code>stale</code>: the earlier verification no longer matches the digest or file metadata.</li>
            <li><code>unavailable</code>: the published digest is missing or malformed.</li>
          </ul>
          <p><strong>Neither model integrity route performs a fresh checksum.</strong> A <code>verified</code> result describes a previous successful check with unchanged file metadata.</p>
          <h4 id="catalog">Catalog</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Method and path</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>GET /v1/kronk/catalog</code></td>
                <td>List personal catalog entries and local validation state</td>
              </tr>
              <tr>
                <td><code>GET /v1/kronk/catalog/&#123;id...&#125;</code></td>
                <td>Show one catalog entry; the ID may contain slashes</td>
              </tr>
              <tr>
                <td><code>POST /v1/kronk/catalog/lookup</code></td>
                <td>List GGUF files for a HuggingFace repository or URL</td>
              </tr>
              <tr>
                <td><code>POST /v1/kronk/catalog/resolve</code></td>
                <td>Resolve a model source to canonical download files without downloading</td>
              </tr>
              <tr>
                <td><code>POST /v1/kronk/catalog/reconcile</code></td>
                <td>Reconcile catalog metadata with locally installed models</td>
              </tr>
              <tr>
                <td><code>DELETE /v1/kronk/catalog/&#123;id...&#125;</code></td>
                <td>Remove a catalog entry and its downloaded and cached files</td>
              </tr>
            </tbody>
          </table>
          <p><code>POST /v1/kronk/catalog/lookup</code> accepts <code>&#123;"input":"..."&#125;</code>. The resolve route accepts <code>&#123;"source":"..."&#125;</code> and may add successfully resolved metadata to the personal catalog even though it does not download model files.</p>
          <h3 id="912-bucky-and-malina-administration">9.12 Bucky and Malina Administration</h3>
          <p>The Bucky management API mirrors the library and model lifecycle for the whisper.cpp backend:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Method and path</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>GET /v1/bucky/libs</code></td>
                <td>Show the active whisper.cpp library installation</td>
              </tr>
              <tr>
                <td><code>GET /v1/bucky/libs/integrity</code></td>
                <td>Hash and verify the selected whisper.cpp bundle against Bucky's release manifest</td>
              </tr>
              <tr>
                <td><code>GET /v1/bucky/libs/combinations</code></td>
                <td>List supported platform combinations</td>
              </tr>
              <tr>
                <td><code>GET /v1/bucky/libs/installs</code></td>
                <td>List installed library bundles</td>
              </tr>
              <tr>
                <td><code>POST /v1/bucky/libs/pull</code></td>
                <td>Install a library bundle and stream progress</td>
              </tr>
              <tr>
                <td><code>DELETE /v1/bucky/libs/installs</code></td>
                <td>Remove the selected library bundle</td>
              </tr>
              <tr>
                <td><code>GET /v1/bucky/models</code></td>
                <td>List installed whisper models</td>
              </tr>
              <tr>
                <td><code>GET /v1/bucky/models/catalog</code></td>
                <td>List the bundled short-name model catalog</td>
              </tr>
              <tr>
                <td><code>POST /v1/bucky/models/pull</code></td>
                <td>Download a whisper model and stream progress</td>
              </tr>
              <tr>
                <td><code>GET /v1/bucky/models/&#123;model&#125;/details</code></td>
                <td>Show model header and file details</td>
              </tr>
              <tr>
                <td><code>DELETE /v1/bucky/models/&#123;model&#125;</code></td>
                <td>Remove an installed whisper model</td>
              </tr>
            </tbody>
          </table>
          <p><code>POST /v1/bucky/libs/pull</code> accepts the same optional platform and <code>version</code> query parameters as the Kronk library route. Bucky always verifies the selected archive against its release manifest before extraction. A version in <code>VERSION@sha256:&lt;64-hex-digest&gt;</code> form also authenticates the manifest itself. The default Bucky version already includes its published manifest digest.</p>
          <p><code>GET /v1/bucky/libs/integrity</code> hashes the installed files. With no <code>version</code> query parameter, Kronk uses the version recorded for the active installation; the default installation therefore retains its authenticated manifest pin. The response includes <code>manifest_authenticated</code> and <code>source</code> in addition to the common library integrity fields.</p>
          <p>See <a href="https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription">Chapter 18</a> for installation, model naming, transcription formats, and Bucky-specific runtime behavior.</p>
          <h4 id="malina-models-and-runtime-integrity">Malina Models and Runtime Integrity</h4>
          <p>Use the catalog to find available bundles and the installed list to see which ones are on disk. Check <code>basic_text_to_image</code> and <code>image_to_image</code> separately: an editing bundle can support edits without supporting generation from text.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Method and path</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>GET /v1/malina/libs</code></td>
                <td>Show the active stable-diffusion.cpp installation</td>
              </tr>
              <tr>
                <td><code>GET /v1/malina/libs/integrity</code></td>
                <td>Hash and verify the selected stable-diffusion.cpp bundle against Malina's trusted manifest</td>
              </tr>
              <tr>
                <td><code>GET /v1/malina/libs/combinations</code></td>
                <td>List supported platform combinations</td>
              </tr>
              <tr>
                <td><code>GET /v1/malina/libs/installs</code></td>
                <td>List installed library bundles</td>
              </tr>
              <tr>
                <td><code>POST /v1/malina/libs/pull</code></td>
                <td>Install a library bundle and stream progress</td>
              </tr>
              <tr>
                <td><code>DELETE /v1/malina/libs/installs</code></td>
                <td>Remove the selected library bundle</td>
              </tr>
              <tr>
                <td><code>GET /v1/malina/models</code></td>
                <td>List installed model bundles and their capabilities</td>
              </tr>
              <tr>
                <td><code>GET /v1/malina/models/catalog</code></td>
                <td>List available bundles, licenses, access restrictions, capabilities, and files</td>
              </tr>
              <tr>
                <td><code>POST /v1/malina/models/pull</code></td>
                <td>Download a catalog bundle and stream progress</td>
              </tr>
              <tr>
                <td><code>DELETE /v1/malina/models/&#123;model&#125;</code></td>
                <td>Remove an installed model bundle from disk</td>
              </tr>
            </tbody>
          </table>
          <p>For a model pull, send the catalog ID as <code>&#123;"source":"sd-1.5"&#125;</code>. The final success status is <code>downloaded:sd-1.5</code> for this example. For a library pull, omit the platform to use the active one or supply <code>arch</code>, <code>os</code>, and <code>processor</code> together. <code>version</code> is optional. Specify all three platform parameters when removing a library installation.</p>
          <p>The integrity endpoint accepts an optional <code>version</code> query parameter, including <code>VERSION@sha256:&lt;64-hex-digest&gt;</code>. Its response uses the same canonical bundle identity and per-file evidence as the llama.cpp and whisper.cpp endpoints and reports <code>backend</code> as <code>stable-diffusion</code>.</p>
          <h3 id="913-operations-and-evaluation">9.13 Operations and Evaluation</h3>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Method and path</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>GET /v1/pool/budget</code></td>
                <td>Report shared host and device memory budgets and current reservations</td>
              </tr>
              <tr>
                <td><code>GET /v1/devices</code></td>
                <td>List detected compute devices</td>
              </tr>
              <tr>
                <td><code>GET /v1/diagnose</code></td>
                <td>Return the JSON diagnostic report; use <code>bench=true</code> to include a benchmark</td>
              </tr>
              <tr>
                <td><code>GET /v1/accuracy/functions</code></td>
                <td>List functions available to the code-recall accuracy test</td>
              </tr>
              <tr>
                <td><code>POST /v1/accuracy/test</code></td>
                <td>Run one code-recall comparison using <code>model</code> and <code>function</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/efficiency/run</code></td>
                <td>Warm a model, run one prompt, and report throughput measurements</td>
              </tr>
            </tbody>
          </table>
          <p><code>GET /v1/diagnose</code> also accepts optional <code>model</code> and <code>processor</code> query parameters for its benchmark. The accuracy request body is <code>&#123;"model":"...","function":"..."&#125;</code>. The efficiency request body contains <code>model</code>, <code>prompt</code>, and an optional positive <code>max_tokens</code>, which defaults to 512. These evaluation routes can load models and may take several minutes.</p>
          <h3 id="914-security-administration">9.14 Security Administration</h3>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Method and path</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>POST /v1/security/token/create</code></td>
                <td>Create a token with administrator status or endpoint grants and quotas</td>
              </tr>
              <tr>
                <td><code>GET /v1/security/keys</code></td>
                <td>List signing keys</td>
              </tr>
              <tr>
                <td><code>POST /v1/security/keys/add</code></td>
                <td>Create a signing key</td>
              </tr>
              <tr>
                <td><code>POST /v1/security/keys/remove/&#123;keyid&#125;</code></td>
                <td>Remove a non-master signing key and revoke its tokens</td>
              </tr>
            </tbody>
          </table>
          <p>These routes are authorized by the authentication service. In protected modes they require an administrator token. Token creation accepts <code>admin</code>, <code>duration</code>, and an <code>endpoints</code> map of endpoint grants and rate limits. See <a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12</a> for the request model, key rotation, and the effects of deleting a signing key.</p>
          <h3 id="915-text-to-speech">9.15 Text-to-Speech</h3>
          <p><code>POST /v1/audio/speech</code> generates speech from text using an installed Kronk speech model and its matching audio decoder. It does not use Bucky. All four supported bundles, installation commands, and model-specific text limits are listed in <a href="https://www.kronkai.com/manual#119-text-to-speech">§11.9</a>.</p>
          <h4 id="request">Request</h4>
          <p>Send <code>Content-Type: application/json</code>. In <code>full-protected</code> mode, a nonadmin token needs the independent <code>speech</code> grant; <code>transcriptions</code> is not sufficient. See <a href="https://www.kronkai.com/manual#124-endpoint-grants-and-rate-limits">Chapter 12</a>.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Field</th>
                <th>Type</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>model</code></td>
                <td>string, required</td>
                <td>Installed model ID, such as <code>ggml-org/Kokoro-82M-F32</code></td>
              </tr>
              <tr>
                <td><code>input</code></td>
                <td>string, required</td>
                <td>Nonblank UTF-8 text without NUL bytes, at most 64 KiB; model-specific limits also apply</td>
              </tr>
              <tr>
                <td><code>voice</code></td>
                <td>string, required</td>
                <td><code>default</code> or a supported preset in the selected bundle; names are case-sensitive</td>
              </tr>
              <tr>
                <td><code>response_format</code></td>
                <td>string, optional</td>
                <td><code>wav</code> (default), <code>pcm</code>, <code>mp3</code>, <code>opus</code>, <code>aac</code>, or <code>flac</code>; omission, empty string, or null selects WAV</td>
              </tr>
              <tr>
                <td><code>stream_format</code></td>
                <td>string, optional</td>
                <td>Omission, empty string, null, or <code>audio</code> returns buffered audio; <code>sse</code> is not supported</td>
              </tr>
              <tr>
                <td><code>speed</code></td>
                <td>any JSON value, optional</td>
                <td>Accepted and ignored; no speed control</td>
              </tr>
              <tr>
                <td><code>instructions</code></td>
                <td>any JSON value, optional</td>
                <td>Accepted and ignored; no style control</td>
              </tr>
            </tbody>
          </table>
          <p>The complete JSON body is limited to 1 MiB, allowing JSON escaping of the 64 KiB decoded text limit. Missing, null, or empty required fields, non-string values for stored string fields, malformed/trailing JSON, and invalid UTF-8 return 400. Unknown fields are ignored; they do not enable language selection, reference audio, voice cloning, chat sampling, or a <code>max_frames</code> override.</p>
          <h4 id="generate-and-save-a-wav">Generate and save a WAV</h4>
          <p>Install a bundle first (use <code>--local</code> on the same machine and data root as the server), then send the request. Set <code>KRONK_TOKEN</code> to a speech-enabled token for protected servers; omit the Authorization header for open access.</p>
          <pre className="code-block"><code className="language-shell">{`kronk model pull --local ggml-org/Kokoro-82M-F32

curl --fail-with-body http://localhost:11435/v1/audio/speech \\
  -H "Authorization: Bearer $KRONK_TOKEN" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "ggml-org/Kokoro-82M-F32",
    "input": "Your turn!",
    "voice": "default"
  }' \\
  --output speech.wav

afplay speech.wav # macOS; use a WAV player on other systems.`}</code></pre>
          <p>HTTP 200 returns raw audio bytes, not JSON or base64. WAV uses <code>Content-Type: audio/wav</code> and contains complete PCM16 little-endian mono audio with its sample rate in the header. All four currently supported bundles produce 24 kHz audio.</p>
          <p>For headerless samples, add <code>"response_format": "pcm"</code> and save as <code>speech.pcm</code>. The response uses <code>Content-Type: audio/pcm</code> and contains the same signed 16-bit little-endian mono samples without a WAV header or resampling. A raw PCM player must be configured for the model's sample rate (24 kHz for these bundles), mono, and signed 16-bit little-endian samples.</p>
          <h4 id="additional-formats-through-ffmpeg">Additional formats through ffmpeg</h4>
          <p>MP3, Opus, AAC, and FLAC require <code>ffmpeg</code> on the <strong>server's PATH</strong>, with the corresponding encoder available. WAV and PCM do not require ffmpeg. For example, install it with <code>brew install ffmpeg</code> on macOS or <code>sudo apt-get install ffmpeg</code> on Debian/Ubuntu, and ensure the service/container can find that executable.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th><code>response_format</code></th>
                <th>Content-Type</th>
                <th>Container / encoding</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>mp3</code></td>
                <td><code>audio/mpeg</code></td>
                <td>MP3 (<code>libmp3lame</code>)</td>
              </tr>
              <tr>
                <td><code>opus</code></td>
                <td><code>audio/ogg</code></td>
                <td>Ogg Opus (<code>libopus</code>); reports a 48 kHz playback rate</td>
              </tr>
              <tr>
                <td><code>aac</code></td>
                <td><code>audio/aac</code></td>
                <td>AAC in ADTS, not M4A/MP4</td>
              </tr>
              <tr>
                <td><code>flac</code></td>
                <td><code>audio/flac</code></td>
                <td>Lossless FLAC</td>
              </tr>
            </tbody>
          </table>
          <p>Set <code>"response_format": "mp3"</code> in the request above and change the output filename to <code>speech.mp3</code>; use the other format names and matching extensions in the same way. MP3, AAC, and FLAC retain the generated 24 kHz mono rate; Opus uses its codec-specific playback rate. Installing ffmpeg on the client alone is not sufficient.</p>
          <p>If ffmpeg cannot be found, a compressed-format request returns an actionable 400 before loading a model. A missing encoder or other encoding failure returns 500; the server never falls back to another format or returns a successful partial file. A deadline or disconnect cancels encoding as well as synthesis.</p>
          <p>All formats are buffered: successful audio is returned only after synthesis and any encoding finish. <code>stream_format: "audio"</code> does not enable incremental delivery. Failures return JSON instead of a successful partial audio response. When using curl, inspect the exit status before playing the output file: an HTTP error saved by <code>--fail-with-body</code> contains JSON, not audio.</p>
          <h4 id="errors-and-compatibility">Errors and compatibility</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>HTTP status</th>
                <th>Meaning</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>400</td>
                <td>Invalid request, unknown voice, unsupported format/stream format, missing ffmpeg for a compressed format, model-specific input limit, or model without supported speech capability</td>
              </tr>
              <tr>
                <td>401 / 403</td>
                <td>Missing/invalid token or missing speech grant in a protected mode</td>
              </tr>
              <tr>
                <td>404</td>
                <td>Model not installed</td>
              </tr>
              <tr>
                <td>429</td>
                <td>Endpoint quota, admission/resource capacity, or autoregressive frame limit exceeded</td>
              </tr>
              <tr>
                <td>503</td>
                <td>Pool busy with no evictable model</td>
              </tr>
              <tr>
                <td>504</td>
                <td>Request deadline exceeded</td>
              </tr>
              <tr>
                <td>500</td>
                <td>Internal synthesis, response-conversion, or ffmpeg encoding failure</td>
              </tr>
            </tbody>
          </table>
          <p>Unknown-voice errors list supported choices, including the <code>default</code> alias. An autoregressive frame-limit failure returns no partial audio; split long passages into smaller requests rather than treating 429 as successful output. Kokoro and Tiny-Voca use their own normalized-text/duration limits instead of the autoregressive frame cap.</p>
          <p>This is an OpenAI-compatible subset, not complete speech API parity. Unlike OpenAI's MP3 default, Kronk defaults to WAV. SSE and true streaming are unsupported. OpenAI voice names such as <code>alloy</code> are not universal Kronk presets: use <code>default</code> or a name supported by the loaded bundle. SDK reference-audio and language controls are not exposed by this endpoint. There is no BUI speech playground; the BUI token form can grant speech access.</p>
          <h2 id="chapter-10-request-parameters">Chapter 10: Request Parameters</h2>
          <p>Request parameters control what a model generates and how Kronk returns the answer. They cannot change the loaded model's context capacity, device placement, or concurrency. See <a href="https://www.kronkai.com/manual#chapter-3-model-configuration">Chapter 3</a> for those settings.</p>
          <h3 id="101-scope-and-defaults">10.1 Scope and Defaults</h3>
          <p>The tables use Chat Completions JSON field names unless otherwise indicated. Responses supports many of the same controls, with its own fields for output length, reasoning, and structured output. Messages accepts a smaller subset. See <a href="https://www.kronkai.com/manual#chapter-9-api-endpoints">Chapter 9</a> for request formats, tool selection, and streaming events.</p>
          <h4 id="which-value-applies?">Which value applies?</h4>
          <p>Sampling values must be finite and fit the parameter's numeric type. Kronk rejects <code>"NaN"</code>, <code>"Inf"</code> and values that overflow a 32-bit float, such as <code>1e100</code> for <code>temperature</code>.</p>
          <p>For each sampling parameter, start at the top and use the first applicable value. The <strong>baseline</strong> in each table is the fallback, so two models can behave differently with the same request.</p>
          <pre className="code-block"><code className="language-diagram">{`Highest   Explicit request value
                    │
                    ▼
          Model or variant configuration
                    │
                    ▼
          GGUF sampling recommendation
                    │
                    ▼
Lowest    Kronk baseline`}</code></pre>
          <p>Kronk uses GGUF recommendations for <code>temperature</code>, <code>top_k</code>, <code>top_p</code>, <code>min_p</code>, <code>repeat_last_n</code>, <code>xtc_probability</code>, and <code>xtc_threshold</code>. Missing or malformed recommendations fall back to the baseline. A matching conversation can also supply a retained <a href="#102-core-sampling">seed</a>.</p>
          <p>Use <code>sampling-parameters</code> for supported model defaults and <code>chat-template-kwargs</code> for template defaults. Send request-only controls such as <code>adaptive_p_target</code>, <code>stream</code>, <code>stop</code>, <code>logprobs</code>, and <code>imc_ignore</code> in the request body. See <a href="https://www.kronkai.com/manual#37-advanced-features">Chapter 3 §3.7</a> for configuration examples.</p>
          <h4 id="zero-and-omission-have-different-meanings">Zero and omission have different meanings</h4>
          <p>Omit a field to inherit its default. In model configuration, zero often means unset. For example, <code>temperature: 0</code> in <code>sampling-parameters</code> allows the model's recommendation or the baseline to apply. To request greedy generation, send <code>"temperature": 0</code> in the request itself.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Request field set to <code>0</code></th>
                <th>Effect</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>temperature</code></td>
                <td>Select the most likely remaining token.</td>
              </tr>
              <tr>
                <td><code>top_k</code>, <code>min_p</code></td>
                <td>Disable the corresponding filter.</td>
              </tr>
              <tr>
                <td><code>top_p</code></td>
                <td>Keep only the most likely candidate. Use <code>1</code> to disable this filter.</td>
              </tr>
              <tr>
                <td><code>repeat_last_n</code></td>
                <td>Disable the history window for repeat, frequency, and presence penalties.</td>
              </tr>
              <tr>
                <td><code>dry_penalty_last_n</code></td>
                <td>Disable the DRY history window.</td>
              </tr>
              <tr>
                <td><code>dry_multiplier</code>, <code>dry_base</code>, <code>dry_allowed_length</code></td>
                <td>Use the resolved model default for that field.</td>
              </tr>
              <tr>
                <td><code>xtc_probability</code>, <code>xtc_threshold</code>, <code>xtc_min_keep</code></td>
                <td>Use the resolved model default for that field.</td>
              </tr>
              <tr>
                <td><code>repeat_penalty</code></td>
                <td>Use <code>1.0</code>, disabling this penalty only.</td>
              </tr>
              <tr>
                <td><code>frequency_penalty</code>, <code>presence_penalty</code>, <code>adaptive_p_target</code></td>
                <td>Disable the corresponding control.</td>
              </tr>
              <tr>
                <td><code>max_tokens</code>, <code>max_completion_tokens</code>, <code>max_output_tokens</code></td>
                <td>Use the resolved output limit on Chat Completions or Responses. Messages requires a positive <code>max_tokens</code>.</td>
              </tr>
              <tr>
                <td><code>max_reasoning_tokens</code></td>
                <td>Remove the model's reasoning budget for this request. The overall output limit still applies.</td>
              </tr>
              <tr>
                <td><code>seed</code></td>
                <td>Use zero as an explicit seed. This also works in model configuration.</td>
              </tr>
            </tbody>
          </table>
          <p>For example, if the model enables DRY, sending <code>"dry_multiplier": 0</code> restores that strength. Send <code>"dry_penalty_last_n": 0</code> to prevent DRY from penalizing repeated sequences for this request. Similarly, <code>"xtc_probability": 0</code> does not disable XTC when the resolved probability is positive.</p>
          <h3 id="102-core-sampling">10.2 Core Sampling</h3>
          <p>Start with the model's defaults and change one control at a time. Compare results on representative prompts, including any tool calls or structured answers your application needs.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>JSON key</th>
                <th>Type</th>
                <th>Baseline</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>temperature</code></td>
                <td>number</td>
                <td><code>1.0</code></td>
                <td>Lower values favor likely tokens. Higher values give less likely candidates more opportunity. <code>0</code> requests greedy generation.</td>
              </tr>
              <tr>
                <td><code>top_k</code></td>
                <td>integer</td>
                <td><code>20</code></td>
                <td>Keep at most the K most likely tokens. Smaller positive values narrow the choice. <code>0</code> disables the filter.</td>
              </tr>
              <tr>
                <td><code>top_p</code></td>
                <td>number</td>
                <td><code>0.95</code></td>
                <td>Keep the smallest set of likely tokens whose cumulative probability reaches P. Lower values narrow the choice. <code>1</code> disables the filter.</td>
              </tr>
              <tr>
                <td><code>min_p</code></td>
                <td>number</td>
                <td><code>0.0</code></td>
                <td>Drop tokens below a fraction of the leading token's probability. Higher values exclude more candidates. <code>0</code> disables the filter.</td>
              </tr>
              <tr>
                <td><code>seed</code></td>
                <td>integer</td>
                <td>random</td>
                <td>Select a repeatable source of randomness. Valid values are 0 through 4294967295 inclusive.</td>
              </tr>
            </tbody>
          </table>
          <p>The filters work together. With <code>top_k: 20</code>, <code>top_p</code> can narrow the choice below 20 tokens. If the leading candidate has probability 0.4, <code>min_p: 0.1</code> excludes candidates below 0.04. Raising the temperature cannot bring back excluded candidates.</p>
          <h4 id="greedy-generation-and-seeded-sampling">Greedy generation and seeded sampling</h4>
          <p>For a greedy Chat Completions request, use:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [{ "role": "user", "content": "Suggest a name for a bakery." }],
  "temperature": 0
}`}</code></pre>
          <p>To sample among candidates while keeping the source of randomness fixed for comparisons, send the same prompt with a positive temperature and a seed:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [{ "role": "user", "content": "Suggest a name for a bakery." }],
  "temperature": 0.8,
  "seed": 42
}`}</code></pre>
          <p>Kronk selects the seed in this order:</p>
          <ol>
            <li>The explicit request <code>seed</code>, including <code>0</code>.</li>
            <li>The seed retained by a matching Incremental Message Cache (IMC) session.</li>
            <li>The model's <code>sampling-parameters.seed</code>.</li>
            <li>A newly generated random seed.</li>
          </ol>
          <p>A writable session retains the selected seed across turns. An explicit request seed replaces its previous seed. Read-only hits and automatic rollback forks inherit the parent session's seed. An explicit seed on a fork applies only to that request. Resetting or reassigning the session clears the retained value. Without a match, the configured seed still applies.</p>
          <p>Seeded requests do not consume each other's randomness. For repeatability, keep the request, sampling settings, model files, Kronk and library versions, backend, devices, speculative mode, and batching conditions the same. A seed does not guarantee identical results when these change.</p>
          <h3 id="103-repetition-control">10.3 Repetition Control</h3>
          <p>Token penalties discourage individual tokens. DRY discourages repeated sequences. Both can consider prompt tokens as well as generated tokens, so penalties can make it harder to copy names, quote text, or repeat JSON keys.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>JSON key</th>
                <th>Type</th>
                <th>Baseline</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>repeat_penalty</code></td>
                <td>number</td>
                <td><code>1.0</code></td>
                <td>Values above <code>1</code> discourage recently seen tokens. <code>1</code> disables the penalty.</td>
              </tr>
              <tr>
                <td><code>repeat_last_n</code></td>
                <td>integer</td>
                <td><code>64</code></td>
                <td>Recent tokens considered by repeat, frequency, and presence penalties. <code>0</code> disables the window; <code>-1</code> uses the full context.</td>
              </tr>
              <tr>
                <td><code>frequency_penalty</code></td>
                <td>number</td>
                <td><code>0.0</code></td>
                <td>Positive values discourage a token in proportion to its recent count. Negative values encourage frequent tokens.</td>
              </tr>
              <tr>
                <td><code>presence_penalty</code></td>
                <td>number</td>
                <td><code>0.0</code></td>
                <td>Positive values discourage a token once it has appeared, regardless of count. Negative values encourage reuse.</td>
              </tr>
              <tr>
                <td><code>dry_multiplier</code></td>
                <td>number</td>
                <td><code>0.0</code></td>
                <td>Positive values enable DRY and set its strength.</td>
              </tr>
              <tr>
                <td><code>dry_base</code></td>
                <td>number</td>
                <td><code>1.75</code></td>
                <td>Controls how quickly the penalty grows as a repeated sequence gets longer.</td>
              </tr>
              <tr>
                <td><code>dry_allowed_length</code></td>
                <td>integer</td>
                <td><code>2</code></td>
                <td>Number of tokens a sequence can repeat before DRY discourages its continuation.</td>
              </tr>
              <tr>
                <td><code>dry_penalty_last_n</code></td>
                <td>integer</td>
                <td><code>-1</code></td>
                <td>Separate DRY history window. <code>0</code> disables the window; <code>-1</code> uses the full context.</td>
              </tr>
            </tbody>
          </table>
          <p>For example, a token that occurred five times receives the same presence penalty as one that occurred once, but five times the frequency penalty. Changing <code>repeat_last_n</code> does not change the DRY window. See <a href="#101-scope-and-defaults">§10.1</a> before using zero to override model defaults.</p>
          <h3 id="104-advanced-sampling">10.4 Advanced Sampling</h3>
          <p>XTC occasionally excludes highly probable candidates to encourage less predictable continuations. Increasing <code>xtc_probability</code> makes this happen more often. Raising <code>xtc_threshold</code> makes fewer candidates eligible for exclusion.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>JSON key</th>
                <th>Type</th>
                <th>Baseline</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>xtc_probability</code></td>
                <td>number</td>
                <td><code>0.0</code></td>
                <td>Probability of applying XTC at a generation step. A request value of <code>0</code> inherits the model default.</td>
              </tr>
              <tr>
                <td><code>xtc_threshold</code></td>
                <td>number</td>
                <td><code>0.1</code></td>
                <td>Probability threshold for considering a candidate for exclusion.</td>
              </tr>
              <tr>
                <td><code>xtc_min_keep</code></td>
                <td>integer</td>
                <td><code>1</code></td>
                <td>Minimum number of candidates to retain.</td>
              </tr>
            </tbody>
          </table>
          <p>Adaptive-P adjusts sampling as generation proceeds to favor tokens near a target probability. Use it when you want to control how predictable the continuation is over time. When enabled, Adaptive-P selects the token after temperature scaling, replacing the usual random draw. Both fields are request-only.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>JSON key</th>
                <th>Type</th>
                <th>Baseline</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>adaptive_p_target</code></td>
                <td>number</td>
                <td><code>0.0</code></td>
                <td>Target probability. A positive value enables Adaptive-P.</td>
              </tr>
              <tr>
                <td><code>adaptive_p_decay</code></td>
                <td>number</td>
                <td><code>0.0</code></td>
                <td>Controls how much earlier selections influence the adjustment.</td>
              </tr>
            </tbody>
          </table>
          <h4 id="effect-on-speculative-decoding">Effect on speculative decoding</h4>
          <p>Classic, DFlash2, and DSpark use the target model alone when a request uses grammar constraints, Adaptive-P, DRY, XTC, nonzero frequency or presence penalties, or a <code>repeat_penalty</code> other than <code>1.0</code>. Check inherited values as well as explicit request fields. Disabling a history window does not reset the corresponding penalty strength. MTP has different restrictions. See <a href="https://www.kronkai.com/manual#66-sampling-media-and-message-caching">Chapter 6 §6.6</a>.</p>
          <h3 id="105-generation-and-reasoning">10.5 Generation and Reasoning</h3>
          <h4 id="output-limits">Output limits</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>API</th>
                <th>Preferred integer field</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Chat Completions</td>
                <td><code>max_completion_tokens</code></td>
                <td>Overrides <code>max_tokens</code>. Reaching the limit gives <code>finish_reason: "length"</code>.</td>
              </tr>
              <tr>
                <td>Responses</td>
                <td><code>max_output_tokens</code></td>
                <td>Overrides <code>max_completion_tokens</code> and <code>max_tokens</code>. Reaching the limit gives <code>status: "incomplete"</code> with reason <code>max_output_tokens</code>.</td>
              </tr>
              <tr>
                <td>Messages</td>
                <td><code>max_tokens</code></td>
                <td>Required and positive. Reaching the limit gives <code>stop_reason: "max_tokens"</code>.</td>
              </tr>
            </tbody>
          </table>
          <p>On Chat Completions and Responses, an omitted or nonpositive limit uses the model's <code>max_tokens</code> default. If that default is not positive, Kronk uses the configured context window. The prompt and output share that window, and reasoning and tool-call tokens count toward the output limit. The visible answer can therefore be shorter than the requested maximum.</p>
          <h4 id="reasoning-budget">Reasoning budget</h4>
          <p>On Chat Completions and Responses, set <code>max_reasoning_tokens</code> to a positive integer to limit reasoning across all reasoning blocks in one response. At the limit, Kronk finishes any partial UTF-8 character, sends the model's reasoning end marker, and continues generating an answer or tool call. The marker counts toward the overall output limit. Leave room for both the marker and the answer. A budget does not turn thinking on or guarantee a final answer.</p>
          <p>Omit the field to inherit the model setting. The baseline is <code>0</code> (no separate limit). Send <code>"max_reasoning_tokens": 0</code> to remove a configured budget for one request. Kronk rejects negative values and positive budgets on models without a supported reasoning end marker.</p>
          <p>For example, under a model or variant in <code>model_config.yaml</code>, use:</p>
          <pre className="code-block"><code className="language-yaml">{`sampling-parameters:
  max_reasoning_tokens: 2048
  max_tokens: 16384`}</code></pre>
          <h4 id="stopping-and-delivery">Stopping and delivery</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>JSON key</th>
                <th>Type</th>
                <th>Baseline</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>stop</code></td>
                <td>string or array of strings</td>
                <td>none</td>
                <td>Chat Completions and Responses stop at a matching sequence and omit the match. Supply at most four nonempty strings.</td>
              </tr>
              <tr>
                <td><code>n</code></td>
                <td>integer</td>
                <td><code>1</code></td>
                <td>Chat Completions returns one choice. Omit the field or send <code>null</code> or <code>1</code>. Other values are rejected.</td>
              </tr>
              <tr>
                <td><code>stream</code></td>
                <td>boolean</td>
                <td><code>false</code></td>
                <td>Request Server-Sent Events instead of a single JSON response.</td>
              </tr>
              <tr>
                <td><code>stream_options.include_usage</code></td>
                <td>boolean</td>
                <td><code>false</code></td>
                <td>On streaming Chat Completions, request a final usage chunk with empty <code>choices</code> before <code>[DONE]</code>.</td>
              </tr>
            </tbody>
          </table>
          <p>For example, <code>"stop": ["END", "\nUser:"]</code> stops at either sequence. An empty array or <code>null</code> supplies no custom stop. Chat Completions reports a matched sequence as <code>finish_reason: "stop"</code>. Messages rejects custom <code>stop_sequences</code>.</p>
          <p>Responses automatically includes usage in <code>response.completed</code> or <code>response.incomplete</code>. Messages supplies cumulative totals in <code>message_delta</code>. See <a href="https://www.kronkai.com/manual#91-api-conventions">Chapter 9 §9.1</a> for how to recognize successful and interrupted streams.</p>
          <h4 id="reasoning-and-template-arguments">Reasoning and template arguments</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>JSON key</th>
                <th>Type</th>
                <th>Baseline</th>
                <th>Behavior</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>enable_thinking</code></td>
                <td>boolean</td>
                <td>template default</td>
                <td>Requests or suppresses thinking on compatible models. Structured output changes the default.</td>
              </tr>
              <tr>
                <td><code>reasoning_effort</code></td>
                <td>string</td>
                <td>template default</td>
                <td>Requests a model-specific level such as <code>none</code>, <code>minimal</code>, <code>low</code>, <code>medium</code>, <code>high</code>, or <code>xhigh</code>.</td>
              </tr>
              <tr>
                <td><code>chat_template_kwargs</code></td>
                <td>object</td>
                <td>model defaults</td>
                <td>Supplies variables used by the selected chat template.</td>
              </tr>
            </tbody>
          </table>
          <p>On Responses, top-level <code>reasoning_effort</code> takes precedence over <code>reasoning.effort</code>. When neither the request nor the model supplies an effort, the template chooses its default. Kronk accepts strings beyond the examples above. A model can ignore, normalize, or reject an unsupported value.</p>
          <p>Request <code>chat_template_kwargs</code> override matching keys in the model's <code>chat-template-kwargs</code>. The object cannot contain another <code>chat_template_kwargs</code> key. Top-level <code>enable_thinking</code> wins over <code>enable_thinking</code> in the merged template arguments. Other template variables only affect templates that use them. For example, setting <code>temperature</code> inside <code>chat_template_kwargs</code> does not change sampling. Put sampling controls at the top level.</p>
          <p>Model-specific examples:</p>
          <ul>
            <li>Gemma 4 and Qwen3.5-0.8B templates in the catalog default to thinking off. Send <code>"enable_thinking": true</code> to request thinking.</li>
            <li>Qwen4 accepts <code>off</code>, <code>low</code>, <code>high</code>, and <code>xhigh</code>. With <code>enable_thinking</code> unset, <code>"reasoning_effort": "off"</code> disables thinking. If the model config sets <code>reasoning_effort: low</code>, override it with <code>"off"</code> when disabling thinking, including for JSON schema requests. The template rejects <code>none</code> and conflicting settings.</li>
            <li>Strict Mistral templates that support only <code>none</code> and <code>high</code> treat other nonempty efforts as <code>high</code>.</li>
            <li>NemoChonk Nano accepts <code>low</code>, <code>high</code> (default), and <code>max</code>. Its template cannot disable thinking. Kronk maps <code>none</code> and <code>minimal</code> to <code>low</code>, <code>xhigh</code> to <code>max</code>, and other unsupported efforts such as <code>medium</code> to <code>high</code>.</li>
            <li>Beam treats <code>none</code> as <code>minimal</code>.</li>
            <li>Muse Glimmer defaults to <code>high</code>. To request a lower reasoning strength, send <code>"chat_template_kwargs": &#123;"reasoning_strength": "low"&#125;</code>. The embedded template does not read <code>reasoning_effort</code> or <code>enable_thinking</code>.</li>
            <li>Kimi K3/K3.1 uses <code>thinking</code> and <code>thinking_effort</code> in <code>chat_template_kwargs</code>. It defaults to thinking enabled and effort <code>max</code>. Supported efforts are <code>low</code>, <code>high</code>, and <code>max</code>. Kronk does not translate <code>enable_thinking</code> or <code>reasoning_effort</code> into these variables. To disable thinking, even for structured output, send <code>"chat_template_kwargs": &#123;"thinking": false&#125;</code>.</li>
          </ul>
          <h3 id="106-structured-output">10.6 Structured Output</h3>
          <p>Use <code>response_format</code> for Chat Completions or <code>text.format</code> for Responses. Choose <code>text</code> for unconstrained text, <code>json_object</code> when any JSON object is acceptable, or <code>json_schema</code> to constrain the shape and values. For example, this Chat Completions request requires both a language name and a year:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [
    { "role": "user", "content": "Return a language and its year of creation." }
  ],
  "response_format": {
    "type": "json_schema",
    "json_schema": {
      "name": "language",
      "schema": {
        "type": "object",
        "properties": {
          "name": { "type": "string" },
          "year": { "type": "integer" }
        },
        "required": ["name", "year"]
      }
    }
  }
}`}</code></pre>
          <h4 id="which-constraint-applies?">Which constraint applies?</h4>
          <p>Prefer one format control per request. When several are present, the order from highest to lowest priority is:</p>
          <ol>
            <li>Top-level <code>json_schema</code>, containing the schema directly.</li>
            <li>A nonempty <code>grammar</code> in GBNF, including a model grammar inherited when the request omits <code>grammar</code>.</li>
            <li><code>response_format</code>.</li>
            <li><code>text.format</code> on Responses.</li>
          </ol>
          <p>When <code>grammar</code> takes precedence, supply it as a string. If the grammar leaves no token available after model suppression, generation fails for that request.</p>
          <p>For example, <code>response_format: &#123;"type":"text"&#125;</code> alone does not clear an inherited grammar. Send <code>"grammar": ""</code> to clear it for that request. On Responses, <code>text.format</code> must still be valid even if another control wins. See <a href="https://www.kronkai.com/manual#94-responses-api">Chapter 9 §9.4</a> for the Responses schema format.</p>
          <p>For <code>response_format.type: "json_schema"</code>, Kronk also accepts the schema directly in <code>response_format.json_schema</code> or, when that field is absent, in <code>response_format.schema</code>. An explicit <code>json_schema</code> takes precedence over its sibling <code>schema</code>, even when the former is an empty object.</p>
          <h4 id="supported-json-schema-subset">Supported JSON Schema subset</h4>
          <ul>
            <li>Basic <code>object</code>, <code>array</code>, <code>string</code>, <code>number</code>, <code>integer</code>, <code>boolean</code>, and <code>null</code> types, and nonempty <code>enum</code> lists. A declared type filters enum values.</li>
            <li>Objects with schema-valued <code>properties</code> and unique string <code>required</code> names referring to those properties. Declared properties appear in sorted key order. Optional properties may be omitted.</li>
            <li>Arrays with a single schema object in <code>items</code>, or unrestricted items when <code>items</code> is omitted.</li>
            <li>Boolean <code>additionalProperties</code>. Objects with declared properties emit only those properties, even when additional properties are allowed. An object without declared properties permits arbitrary JSON properties unless <code>additionalProperties</code> is <code>false</code>, in which case only <code>&#123;&#125;</code> is permitted.</li>
          </ul>
          <p>Empty schema objects allow any JSON value. Annotation keywords (<code>title</code>, <code>description</code>, <code>default</code>, <code>examples</code>, <code>$schema</code>, <code>$id</code>, <code>$comment</code>, <code>deprecated</code>, <code>readOnly</code>, <code>writeOnly</code>, <code>contentEncoding</code>, <code>contentMediaType</code>, and <code>contentSchema</code>) are accepted but do not constrain generation. <code>strict</code> does not expand the supported subset.</p>
          <p>Unsupported or malformed assertions return an invalid-request error. These include <code>allOf</code>/<code>anyOf</code>/<code>oneOf</code>, references, union-type arrays, boolean schemas, numeric bounds, string length, <code>pattern</code>, <code>format</code>, array length or uniqueness, schema-valued <code>additionalProperties</code>, and unknown keywords. Combining <code>enum</code> with object or array structural constraints is also rejected.</p>
          <h4 id="thinking-and-incomplete-answers">Thinking and incomplete answers</h4>
          <p>When a grammar or schema constrains output, Kronk disables thinking unless <code>enable_thinking</code> is explicit at the top level or in the merged template arguments. Enabling it can conflict with a constraint that requires the answer to begin with JSON. See <a href="#105-generation-and-reasoning">§10.5</a> for Kimi's separate <code>thinking</code> control.</p>
          <p>A constraint limits what the model can emit. It cannot guarantee that a year is accurate or that a response finishes. A token limit, stop sequence, context limit, or cancellation can leave an incomplete JSON value. Check the termination reason and validate the result before using it.</p>
          <h4 id="custom-gbnf-token-rules">Custom GBNF token rules</h4>
          <p>Token rules match whole tokens. List token IDs or inclusive ranges, for example <code>&lt;[1000,1005-1010]&gt;</code>. Prefix the expression with <code>!</code> to negate the set. IDs depend on the selected model's vocabulary.</p>
          <p>Tokens explicitly named in a token rule cannot match character rules anywhere in that grammar, including <code>.*</code> and character classes. A token rule cannot match after a character rule consumes part of that token's text. Include explicit token alternatives wherever those named tokens must be accepted. This restriction does not affect character-only grammars.</p>
          <h3 id="107-token-log-probabilities">10.7 Token Log Probabilities</h3>
          <p>On Chat Completions, set <code>logprobs: true</code> to request token log probabilities. <code>logprobs</code> defaults to <code>false</code> and <code>top_logprobs</code> defaults to <code>0</code>. Kronk clamps <code>top_logprobs</code> to 0–5. A positive value enables <code>logprobs</code> even if you explicitly set it to <code>false</code>.</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [{ "role": "user", "content": "What is 2 + 2?" }],
  "logprobs": true,
  "top_logprobs": 2,
  "max_completion_tokens": 10
}`}</code></pre>
          <p>Streaming responses attach log probabilities to text chunks. If a UTF-8 character spans several tokens, the chunk reports only the token that completed the character. Use a non-streaming request to collect the individual token probabilities in the final choice. An example entry from <code>choices[0].logprobs.content</code> is:</p>
          <pre className="code-block"><code className="language-json">{`{
  "token": "4",
  "logprob": -0.02,
  "bytes": "NA==",
  "top_logprobs": [
    { "token": "4", "logprob": -0.02, "bytes": "NA==" },
    { "token": "5", "logprob": -5.3, "bytes": "NQ==" }
  ]
}`}</code></pre>
          <p>The HTTP response encodes <code>bytes</code> as a base64 string. The top candidates can include the chosen token. Values closer to zero indicate higher model probability after token suppression, before temperature and sampling filters. They do not necessarily represent the final chance of selection or the likelihood that the answer is correct.</p>
          <h3 id="108-cache-control">10.8 Cache Control</h3>
          <p>Chat Completions and Responses accept two request booleans, <code>imc_readonly</code> and <code>imc_ignore</code>. Both default to <code>false</code>. Neither enables IMC on a model that has it disabled.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Request</th>
                <th>Can reuse cached history?</th>
                <th>Can update cached history?</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Default</td>
                <td>Yes, when eligible</td>
                <td>Yes, except for automatic read-only branches</td>
              </tr>
              <tr>
                <td><code>imc_readonly: true</code></td>
                <td>Eligible text conversation history already in memory</td>
                <td>No</td>
              </tr>
              <tr>
                <td><code>imc_ignore: true</code></td>
                <td>No</td>
                <td>No</td>
              </tr>
            </tbody>
          </table>
          <p>Use <code>imc_readonly</code> for a side request, such as generating a conversation title. It can reuse an eligible earlier rollback point, but cannot use the System cache, a checkpoint available only in persistent storage, or a media prefix. If no eligible history matches, Kronk processes the full prompt without saving it. Read-only media requests bypass IMC.</p>
          <p>Use <code>imc_ignore</code> for a one-shot request that must bypass IMC entirely. It takes precedence when both flags are <code>true</code>. Existing sessions and persisted records remain unchanged. See <a href="https://www.kronkai.com/manual#55-request-level-cache-controls">Chapter 5 §5.5</a> for examples and <a href="https://www.kronkai.com/manual#53-system-prompts-and-conversation-branches">§5.3</a> for automatic read-only branches.</p>
          <h2 id="chapter-11-multimodal-models">Chapter 11: Multimodal Models</h2>
          <p>Multimodal chat lets you ask questions about images and recordings and get a text answer. Choose the operation based on the result you need:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Task</th>
                <th>Operation</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Describe a photograph or compare several images</td>
                <td><a href="#113-sending-an-image">Vision-capable chat</a></td>
              </tr>
              <tr>
                <td>Summarize a recording or ask what a speaker meant</td>
                <td><a href="#114-sending-audio">Audio-capable chat</a></td>
              </tr>
              <tr>
                <td>Transcribe speech or translate it into English</td>
                <td><a href="https://www.kronkai.com/manual#1861-request-and-response">Bucky transcription or translation</a></td>
              </tr>
              <tr>
                <td>Read text aloud</td>
                <td><a href="#119-text-to-speech">Text-to-speech</a></td>
              </tr>
              <tr>
                <td>Generate or edit an image</td>
                <td><a href="https://www.kronkai.com/manual#chapter-19-malina-image-generation">Malina</a></td>
              </tr>
              <tr>
                <td>Choose an option or score a question about media</td>
                <td><a href="https://www.kronkai.com/manual#98-decisions">Decisions</a> with a compatible model</td>
              </tr>
            </tbody>
          </table>
          <h3 id="111-models-and-projectors">11.1 Models and Projectors</h3>
          <p>A language model needs a matching projector to interpret images or audio. The projector determines which kinds of media the model can use.</p>
          <pre className="code-block"><code className="language-diagram">{`Text-only chat
    Text ───────────────────────▶ Language model ──▶ Answer

Multimodal chat
    Image or audio ──▶ Projector ──┐
                                   ├──▶ Language model ──▶ Answer
    Text ──────────────────────────┘`}</code></pre>
          <p>With the server running, list the catalog and inspect a model before downloading it:</p>
          <pre className="code-block"><code className="language-shell">{`kronk catalog list
kronk catalog show ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0`}</code></pre>
          <p>The <code>MTMD</code> column marks entries with a companion file. It does not tell you whether the model accepts images, audio, or both. Speech models can use a similarly named file as an audio decoder. Check the catalog capabilities or use the <strong>Images</strong>, <strong>Audio</strong>, and <strong>Video</strong> filters in the browser UI.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Example catalog ID</th>
                <th>Suitable input for chat</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0</code></td>
                <td>Images</td>
              </tr>
              <tr>
                <td><code>ggml-org/Qwen2.5-Omni-3B-Q8_0</code></td>
                <td>Images and audio</td>
              </tr>
              <tr>
                <td><code>ggml-org/Qwen3-Omni-30B-A3B-Instruct-Q8_0</code></td>
                <td>Images and audio. The catalog's video capability does not enable video uploads.</td>
              </tr>
            </tbody>
          </table>
          <p>Pulling a catalog entry downloads its declared projector with the model. For the image examples below, run:</p>
          <pre className="code-block"><code className="language-shell">{`kronk model pull ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0`}</code></pre>
          <p><strong>A successful answer does not prove the model saw the image or heard the recording.</strong> Without a projector, a model can answer just the text in a mixed request. A loaded projector can also reject a media type it does not support. Use the exact model ID from <code>kronk model list</code> and check the answer against a detail present only in the media.</p>
          <h3 id="112-supported-inputs">11.2 Supported Inputs</h3>
          <p>Kronk recognizes the following containers from the file contents. A filename, MIME type, or <code>format</code> value cannot convert a file. Even a recognized container can fail to decode if it is incomplete or uses an unsupported encoding.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Media</th>
                <th>Recognized containers</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Images</td>
                <td>JPEG, PNG, GIF, WebP</td>
              </tr>
              <tr>
                <td>Audio</td>
                <td>WAV, MP3, Ogg, FLAC</td>
              </tr>
            </tbody>
          </table>
          <p>Use the request format for your endpoint. The examples below use Chat Completions. Other APIs use different fields for the same image.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Endpoint</th>
                <th>How to supply media</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>POST /v1/chat/completions</code></td>
                <td>In <code>messages[].content</code>, use <code>image_url</code> with <code>image_url.url</code>, or <code>input_audio</code> with <code>input_audio.data</code>. Both accept raw base64 or a base64 data URL.</td>
              </tr>
              <tr>
                <td><a href="https://www.kronkai.com/manual#94-responses-api">Responses</a></td>
                <td>In an input message, use an <code>input_image</code> part with the data URL directly in <code>image_url</code>, alongside <code>input_text</code> parts.</td>
              </tr>
              <tr>
                <td><a href="https://www.kronkai.com/manual#95-anthropic-messages-api">Messages</a></td>
                <td>Use an <code>image</code> block in a user message. Set <code>source.type</code> to <code>base64</code>, <code>source.media_type</code> to the image MIME type, and <code>source.data</code> to raw base64 without a data URL prefix.</td>
              </tr>
              <tr>
                <td><a href="https://www.kronkai.com/manual#98-decisions">Decisions</a></td>
                <td>Supply <code>images</code> or <code>files</code> separately from <code>state</code> according to the decision protocol. Only LFM3 d1 Omni supports spoken question instructions.</td>
              </tr>
            </tbody>
          </table>
          <p>Kronk does not fetch remote media URLs for inference. Download the file on the client and embed its contents. Chat Completions and Responses reject <code>file</code> and <code>input_file</code> parts. For Chat Completions, prefer an ordered array over a single base64 string as the whole message. The older single-string form can be treated as ordinary text if Kronk does not recognize the media.</p>
          <p>Kronk does not decode MP4 or WebM video containers, even with a <code>video_url</code> part or a video-capable catalog entry. Extract frames and send them as ordered images. Include timestamps in the text if timing matters.</p>
          <h3 id="113-sending-an-image">11.3 Sending an Image</h3>
          <p>Save a JPEG as <code>photo.jpg</code> in the current directory. The following shell examples use the default local server in open mode. For protected inference, add <code>-H "Authorization: Bearer $KRONK_TOKEN"</code> to each curl command. See <a href="https://www.kronkai.com/manual#92-endpoint-overview">Chapter 9 §9.2</a> for the required grants.</p>
          <p>Put the image before the question unless the model recommends another order. Kronk preserves content order, so you can also interleave text and media.</p>
          <pre className="code-block"><code className="language-shell">{`IMAGE_B64=$(base64 < photo.jpg | tr -d '\\n')

curl --fail-with-body http://localhost:11435/v1/chat/completions \\
  -H 'Content-Type: application/json' \\
  --data-binary @- <<EOF
{
  "model": "ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0",
  "messages": [{
    "role": "user",
    "content": [
      {"type": "image_url", "image_url": {"url": "data:image/jpeg;base64,\${IMAGE_B64}"}},
      {"type": "text", "text": "What is on this shelf?"}
    ]
  }],
  "max_completion_tokens": 1024
}
EOF`}</code></pre>
          <p>Read the answer from <code>choices[0].message.content</code>. Keep the original message and the assistant's reply if you plan to ask a follow-up question.</p>
          <h3 id="114-sending-audio">11.4 Sending Audio</h3>
          <p>Install an audio-capable model and save a recording as <code>meeting.wav</code>. The <code>input_audio</code> part carries the recording. The <code>format</code> field describes it for compatible clients; Kronk identifies the format from the decoded bytes.</p>
          <pre className="code-block"><code className="language-shell">{`kronk model pull ggml-org/Qwen2.5-Omni-3B-Q8_0
AUDIO_B64=$(base64 < meeting.wav | tr -d '\\n')

curl --fail-with-body http://localhost:11435/v1/chat/completions \\
  -H 'Content-Type: application/json' \\
  --data-binary @- <<EOF
{
  "model": "ggml-org/Qwen2.5-Omni-3B-Q8_0",
  "messages": [{
    "role": "user",
    "content": [
      {"type": "input_audio", "input_audio": {"data": "data:audio/wav;base64,\${AUDIO_B64}", "format": "wav"}},
      {"type": "text", "text": "What did the speakers agree to do next?"}
    ]
  }],
  "max_completion_tokens": 512
}
EOF`}</code></pre>
          <p>The answer is text in <code>choices[0].message.content</code>. For a transcript rather than an answer about the recording, use <code>POST /v1/audio/transcriptions</code>. For an English translation, use <code>POST /v1/audio/translations</code>. Both accept multipart file uploads. See <a href="https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription">Chapter 18</a>.</p>
          <h3 id="115-multiple-media-and-conversation-history">11.5 Multiple Media and Conversation History</h3>
          <p>To compare two photographs, send both in one user message. Refer to them in the order they appear. This example uses <code>before.jpg</code> and <code>after.jpg</code>:</p>
          <pre className="code-block"><code className="language-shell">{`BEFORE=$(base64 < before.jpg | tr -d '\\n')
AFTER=$(base64 < after.jpg | tr -d '\\n')

curl --fail-with-body http://localhost:11435/v1/chat/completions \\
  -H 'Content-Type: application/json' \\
  --data-binary @- <<EOF
{
  "model": "ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0",
  "messages": [{
    "role": "user",
    "content": [
      {"type": "image_url", "image_url": {"url": "data:image/jpeg;base64,\${BEFORE}"}},
      {"type": "image_url", "image_url": {"url": "data:image/jpeg;base64,\${AFTER}"}},
      {"type": "text", "text": "Which items appear in the second photo but not the first?"}
    ]
  }]
}
EOF`}</code></pre>
          <p>For mixed image and audio requests, use a model that supports both. Keep each media part next to the text that identifies it. The number of items that fit depends on their size, the model, and the remaining context.</p>
          <h4 id="ask-a-follow-up-question">Ask a follow-up question</h4>
          <p>Send the complete conversation each time, even with message caching enabled. For example, suppose the answer in <a href="#113-sending-an-image">§11.3</a> was “Two glass jars and a wooden box.” Send the following body to the same endpoint, replacing the placeholder with the original base64 data and using the actual assistant reply:</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0",
  "messages": [
    {
      "role": "user",
      "content": [
        {
          "type": "image_url",
          "image_url": { "url": "data:image/jpeg;base64,ORIGINAL_IMAGE_BASE64" }
        },
        { "type": "text", "text": "What is on this shelf?" }
      ]
    },
    { "role": "assistant", "content": "Two glass jars and a wooden box." },
    { "role": "user", "content": "Which jar is closer to the box?" }
  ]
}`}</code></pre>
          <p>To compare a new image with the original, append it to the new user turn. Replacing the earlier image changes what the previous question referred to.</p>
          <h3 id="116-configuration-and-resources">11.6 Configuration and Resources</h3>
          <p><strong>Image detail and processing capacity are separate settings.</strong> If the model misses small print, a larger image-token budget may help. If a complete image chunk does not fit, increase capacity to at least the size reported in the error. Increasing capacity alone does not restore detail.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Model setting</th>
                <th>What it controls</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>context-window</code></td>
                <td>Space for the conversation, media, and generated answer.</td>
              </tr>
              <tr>
                <td><code>image-token-budget</code></td>
                <td>Image detail on supported projectors. A positive budget also requests at least that much batch capacity, subject to context limits.</td>
              </tr>
              <tr>
                <td><code>image-batch-token-capacity</code></td>
                <td>Minimum batch capacity for image processing, independent of normal text prefill size.</td>
              </tr>
              <tr>
                <td><code>prefill-batch-size</code></td>
                <td>Normal prompt processing capacity. A smaller text batch does not bound the latency of an entire media operation.</td>
              </tr>
              <tr>
                <td><code>physical-batch-size</code></td>
                <td>Physical batch size. Some media chunks must fit in a single physical batch. Image capacity settings can raise the effective size.</td>
              </tr>
              <tr>
                <td><code>proj-on-cpu</code></td>
                <td>Set to <code>true</code> to reduce dedicated VRAM use at a possible speed cost. The projector still consumes memory on unified-memory systems.</td>
              </tr>
              <tr>
                <td><code>nseq-max</code></td>
                <td>Concurrent request capacity. More concurrent requests can require more memory.</td>
              </tr>
            </tbody>
          </table>
          <p>When <code>image-token-budget</code> is omitted, common dynamic-resolution projectors use these defaults:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Projector family</th>
                <th>Default maximum image tokens</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Gemma 4</td>
                <td>280</td>
              </tr>
              <tr>
                <td>Qwen2-VL, Qwen2.5-VL, Qwen3-VL</td>
                <td>2116 or the projector's lower limit</td>
              </tr>
            </tbody>
          </table>
          <p>For example, to request more detail on a compatible Qwen2.5-VL projector, merge this entry into <code>models</code> in <code>~/.kronk/models/model_config.yaml</code> and restart the server:</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0:
    context-window: 8192
    prefill-batch-size: 512
    image-token-budget: 4096`}</code></pre>
          <p>This leaves normal text prefill at 512. If you only need room for a larger image chunk, replace <code>image-token-budget</code> with <code>image-batch-token-capacity</code> and use the required token count. Fixed-resolution projectors such as Gemma 3 do not support adjusting the detail budget.</p>
          <p>Larger images, longer recordings, and more concurrent requests can increase memory use and delay other answers. Use the BUI VRAM Calculator and leave space for the projector and media. See <a href="https://www.kronkai.com/manual#image-preprocessing-and-token-budgets">Chapter 3</a> for sizing and <a href="https://www.kronkai.com/manual#chapter-4-batch-processing">Chapter 4</a> for concurrency. Classic, DFlash2, and DSpark use the target model alone on media requests. See <a href="https://www.kronkai.com/manual#66-sampling-media-and-message-caching">Chapter 6 §6.6</a>.</p>
          <h3 id="117-message-caching">11.7 Message Caching</h3>
          <p>Incremental Message Caching (IMC) can avoid repeating work on unchanged images and audio. It does not eliminate the time needed to send and prepare the media. Kronk cannot reconstruct omitted inputs from the cache.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Follow-up request</th>
                <th>Expected behavior with IMC enabled</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Keep the original conversation and append a text question</td>
                <td>Kronk can reuse previous media processing.</td>
              </tr>
              <tr>
                <td>Append another image</td>
                <td>Kronk can reuse the earlier conversation when the model supports extending it with media and the prefix still matches.</td>
              </tr>
              <tr>
                <td>Replace, move, or remove earlier media</td>
                <td>The original media prefix no longer matches. Kronk needs another compatible entry or must process the changed input again.</td>
              </tr>
              <tr>
                <td>Set <code>imc_ignore: true</code></td>
                <td>Bypass cache reads and writes.</td>
              </tr>
              <tr>
                <td>Set <code>imc_readonly: true</code> on a request containing media</td>
                <td>Bypass media cache reuse and leave the conversation cache unchanged.</td>
              </tr>
            </tbody>
          </table>
          <p>A text question sent with an earlier photograph in the history still counts as a media request. See <a href="https://www.kronkai.com/manual#54-media-requests">Chapter 5 §5.4</a> for reuse conditions and <a href="https://www.kronkai.com/manual#55-request-level-cache-controls">§5.5</a> for request controls.</p>
          <h3 id="118-limitations-and-troubleshooting">11.8 Limitations and Troubleshooting</h3>
          <p><strong>Limit untrusted media before sending it to chat.</strong> Multimodal chat has no fixed per-image dimension, media-count, or media-payload limit. A small compressed file can expand into a large image. Check the encoded size, decoded dimensions, audio duration, and total number of items together. The upload and pixel limits for <a href="https://www.kronkai.com/manual#910-models-image-generation-and-audio-transcription">Malina image edits</a> do not apply to chat.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Symptom</th>
                <th>What to check</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>The answer ignores the image or recording</td>
                <td>Check the installed model, its companion, and the endpoint's content format. Try one known image or short clip.</td>
              </tr>
              <tr>
                <td>Media decoding fails</td>
                <td>Verify that the original file opens, the base64 is complete, and the container and encoding are supported.</td>
              </tr>
              <tr>
                <td>An image chunk exceeds batch capacity</td>
                <td>Set <code>image-batch-token-capacity</code> to at least the reported requirement and verify that the context is large enough.</td>
              </tr>
              <tr>
                <td>The model misses small print</td>
                <td>Check the source resolution. Increase <code>image-token-budget</code> if the projector supports it.</td>
              </tr>
              <tr>
                <td>A long recording or conversation fails</td>
                <td>Try a shorter clip, fewer media items, or a larger supported context. Leave room for the answer.</td>
              </tr>
              <tr>
                <td>Follow-ups remain slow</td>
                <td>Check the model ID, original media, placement, conversation history, and cache controls.</td>
              </tr>
              <tr>
                <td>Concurrent requests exhaust memory</td>
                <td>Reduce <code>nseq-max</code> or the media workload. Consider <code>proj-on-cpu</code> if dedicated VRAM is scarce.</td>
              </tr>
            </tbody>
          </table>
          <h3 id="119-text-to-speech">11.9 Text-to-Speech</h3>
          <p>Text-to-speech reads text aloud. It uses a speech model and matching audio decoder, independently of chat and Bucky transcription. Both the HTTP API and SDK return complete audio after synthesis finishes. Neither streams partial audio or returns a playable fragment when synthesis fails.</p>
          <h4 id="1191-supported-models-and-installation">11.9.1 Supported Models and Installation</h4>
          <p>Choose a bundle based on its language and voice support. All four produce 24 kHz mono audio before any optional format conversion.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Model ID</th>
                <th>Decoder</th>
                <th>Language and voice support</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>ggml-org/chatterbox-turbo-Q8_0</code></td>
                <td>F16</td>
                <td>English. Default voice or SDK reference recording.</td>
              </tr>
              <tr>
                <td><code>ggml-org/Qwen3-TTS-12Hz-1.7B-Base-Q8_0</code></td>
                <td>Matching Q8_0</td>
                <td>Ten languages. Default voice or SDK reference recording, with an optional transcript on compatible decoders.</td>
              </tr>
              <tr>
                <td><code>ggml-org/Kokoro-82M-F32</code></td>
                <td>Matching F32</td>
                <td>US and British English. Default voice or supported presets such as <code>bf_emma</code>.</td>
              </tr>
              <tr>
                <td><code>ggml-org/tiny-voca-F32</code></td>
                <td>Matching F32</td>
                <td>English. <code>M2</code> by default or <code>F2</code>.</td>
              </tr>
            </tbody>
          </table>
          <p>Run the command for the bundle you want. These examples use <code>--local</code> on the server machine with the same data root and account as the server. Omit <code>--local</code> to install through a running server instead.</p>
          <pre className="code-block"><code className="language-shell">{`kronk model pull --local ggml-org/chatterbox-turbo-Q8_0
kronk model pull --local ggml-org/Qwen3-TTS-12Hz-1.7B-Base-Q8_0
kronk model pull --local ggml-org/Kokoro-82M-F32
kronk model pull --local ggml-org/tiny-voca-F32`}</code></pre>
          <p>Kronk downloads the matching decoder automatically. Although the companion filename begins with <code>mmproj-</code>, it decodes speech. Do not substitute a vision projector or a decoder from another variant. The default store is <code>~/.kronk/models/</code>. Use <a href="https://www.kronkai.com/manual#24-libraries">Chapter 2 §2.4</a> to install compatible libraries. Other sizes and variants in the same family are not necessarily supported.</p>
          <h4 id="1192-generating-speech">11.9.2 Generating Speech</h4>
          <p>With Kokoro installed and the server running, request the British English voice <code>bf_emma</code>. This example saves a WAV only if the HTTP request succeeds:</p>
          <pre className="code-block"><code className="language-shell">{`curl --fail http://localhost:11435/v1/audio/speech \\
  -H 'Content-Type: application/json' \\
  -d '{
    "model": "ggml-org/Kokoro-82M-F32",
    "input": "Your turn!",
    "voice": "bf_emma"
  }' --output speech.wav && afplay speech.wav`}</code></pre>
          <p><code>afplay</code> is the macOS WAV player. On other systems omit <code>&amp;&amp; afplay speech.wav</code> and open the saved file with a WAV player. For protected access, include the bearer header described in <a href="#113-sending-an-image">§11.3</a>. In <code>full-protected</code> mode, a nonadmin token needs the <code>speech</code> grant.</p>
          <p>The WAV contains signed 16-bit little-endian mono samples. The HTTP response is binary, not JSON or base64. See <a href="https://www.kronkai.com/manual#915-text-to-speech">Chapter 9 §9.15</a> for format names, headers, and HTTP errors.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Capability</th>
                <th>HTTP API</th>
                <th>SDK</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Complete WAV</td>
                <td>Default</td>
                <td>Yes</td>
              </tr>
              <tr>
                <td>Headerless PCM</td>
                <td>Yes</td>
                <td>WAV only</td>
              </tr>
              <tr>
                <td>MP3, Opus, AAC, FLAC</td>
                <td>Requires ffmpeg and the encoder on the server</td>
                <td>WAV only</td>
              </tr>
              <tr>
                <td>Default voice</td>
                <td>Required <code>voice</code> field, set to <code>"default"</code></td>
                <td>Empty voice or <code>"default"</code></td>
              </tr>
              <tr>
                <td>Named presets</td>
                <td>Model-dependent</td>
                <td>Model-dependent</td>
              </tr>
              <tr>
                <td>Reference recording</td>
                <td>No</td>
                <td>Qwen and Chatterbox</td>
              </tr>
              <tr>
                <td>Reference transcript</td>
                <td>No</td>
                <td>Qwen with a compatible decoder</td>
              </tr>
              <tr>
                <td>Language selection</td>
                <td>No</td>
                <td>Model-dependent</td>
              </tr>
              <tr>
                <td>Custom generation-frame limit</td>
                <td>No</td>
                <td>Qwen and Chatterbox</td>
              </tr>
              <tr>
                <td>Incremental audio streaming</td>
                <td>No</td>
                <td>No</td>
              </tr>
            </tbody>
          </table>
          <p>Chat sampling settings and <code>max_tokens</code> do not control speech. The HTTP API accepts but ignores <code>speed</code> and <code>instructions</code>. There is no speech synthesis playground in the BUI.</p>
          <h4 id="1193-voices-languages-and-reference-audio">11.9.3 Voices, Languages, and Reference Audio</h4>
          <p>Use <code>"default"</code> when unsure which voice names a bundle supports. Preset names are case-sensitive. An unknown voice error lists the available choices. Names such as <code>alloy</code> are not universal presets.</p>
          <ul>
            <li>Kokoro presets beginning with <code>a</code> use US English and those beginning with <code>b</code> use British English. The SDK accepts <code>en</code>, <code>en-us</code>, <code>en-gb</code>, or <code>english</code>.</li>
            <li>Tiny-Voca supports <code>M2</code> and <code>F2</code>. The SDK accepts <code>en</code>, <code>en-us</code>, or <code>english</code>.</li>
            <li>Chatterbox Turbo does not support explicit language selection or reference transcripts.</li>
            <li>Qwen defaults to English. The SDK accepts English (<code>en</code>), Chinese (<code>zh</code>), German (<code>de</code>), Italian (<code>it</code>), Portuguese (<code>pt</code>), Spanish (<code>es</code>), Japanese (<code>ja</code>), Korean (<code>ko</code>), French (<code>fr</code>), and Russian (<code>ru</code>). The installed model must support the selected language.</li>
          </ul>
          <p>Language names and codes are case-insensitive. Language selection affects pronunciation and does not translate text. Supply the words in the language you want to hear.</p>
          <p>For Qwen or Chatterbox, an SDK reference recording replaces the default voice. Use only a recording you own or have permission to use. Leave the voice empty or select <code>"default"</code>; a named preset cannot be combined with a recording. Voice similarity varies with the model and recording.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Reference requirement</th>
                <th>Accepted input</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Recording</td>
                <td>WAV file contents, PCM16 little-endian mono, 8–48 kHz. Filenames, base64 text, stereo, and compressed audio are unsupported.</td>
              </tr>
              <tr>
                <td>Duration and size</td>
                <td>One sample through 30 seconds, at most 8 MiB including metadata. A clip can meet these limits and still be too short to identify the speaker.</td>
              </tr>
              <tr>
                <td>Optional Qwen transcript</td>
                <td>The words in the recording, separate from the new text. Requires a recording. Nonblank UTF-8 without NUL bytes, at most 64 KiB.</td>
              </tr>
            </tbody>
          </table>
          <p>Older Qwen decoders can warn and use only the recording, ignoring the transcript. Kokoro and Tiny-Voca reject reference audio and transcripts.</p>
          <h4 id="1194-input-limits-and-resource-planning">11.9.4 Input Limits and Resource Planning</h4>
          <p>Supply nonblank UTF-8 text without NUL bytes, at most 64 KiB. This is a byte limit, not a guarantee that the entire passage fits. Split long passages at sentence boundaries and request each part separately.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Model</th>
                <th>Additional limits</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Qwen and Chatterbox</td>
                <td>The text, voice information, any supported transcript, and generation budget must fit 2048 context tokens per slot. The default generation ceiling is 512 frames.</td>
              </tr>
              <tr>
                <td>Kokoro</td>
                <td>One segment of 1–510 mapped phoneme tokens after normalization. Speed is fixed at <code>1.0</code>.</td>
              </tr>
              <tr>
                <td>Tiny-Voca</td>
                <td>1–509 normalized phoneme symbols across all sentences, including word breaks and punctuation. Unknown words are limited to 512 bytes each. Each utterance must fit 3000 duration frames. Speed is fixed at <code>1.0</code>.</td>
              </tr>
            </tbody>
          </table>
          <p>Phoneme counts measure pronunciation rather than written characters. For example, a short number can expand into several spoken words. Frames are model-specific units, not seconds or audio samples. For Qwen and Chatterbox, the SDK can lower the ceiling to 1–512 frames. Zero or omission selects 512. Reaching the ceiling before speech finishes fails the request without audio. Kokoro and Tiny-Voca reject nondefault frame limits. There is no <code>max-frames</code> setting in <code>model_config.yaml</code>.</p>
          <p>Speech uses fixed context, batch, and cache settings instead of chat tuning. Qwen and Chatterbox use 512-token prefill and physical batches and partitioned F16 caches. Kokoro and Tiny-Voca have their own normalized input limits. Incompatible overrides, IMC, speculative decoding, and adapters are rejected.</p>
          <p><code>nseq-max</code> defaults to one speech slot. More slots allow requests to overlap and require more memory, but synthesis runs serially and throughput may not increase. Admission and queue limits still apply. Cancellation can take time to finish. An active request protects its model from eviction.</p>
          <p>Allow memory for both the model and decoder, plus working space for each slot. Unified-memory systems charge shared memory once. Placing the decoder on the CPU shifts its cost to RAM. Qwen and Chatterbox estimates allow for a 30-second reference even when none is supplied. Lowering the frame limit does not remove that cost. Estimates are not peak guarantees, especially for reference recordings and non-Metal backends. Leave spare RAM and VRAM.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Problem</th>
                <th>Action</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Speech unavailable or decoder incompatible</td>
                <td>Verify the exact bundle and matching decoder, then check the installed libraries.</td>
              </tr>
              <tr>
                <td>Unknown voice</td>
                <td>Use <code>"default"</code> or a preset listed in the error.</td>
              </tr>
              <tr>
                <td>Input, context, or frame limit exceeded</td>
                <td>Shorten the passage or reference material. Retrying the same passage may fail again.</td>
              </tr>
              <tr>
                <td>WAV works but compressed output fails</td>
                <td>Check ffmpeg and the requested encoder on the server.</td>
              </tr>
              <tr>
                <td>Model cannot fit in memory</td>
                <td>Reduce concurrency or choose a smaller bundle. If capacity is temporarily busy, wait or unload an idle model. See <a href="https://www.kronkai.com/manual#84-model-pool-and-resource-budgets">Chapter 8 §8.4</a>.</td>
              </tr>
            </tbody>
          </table>
          <hr />
          <p><em>Next: <a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12: Security &amp; Authentication</a></em></p>
          <h2 id="chapter-12-security-and-authentication">Chapter 12: Security and Authentication</h2>
          <p>Kronk defaults to <code>open</code>. Anyone who can reach the API can run inference and manage the server. Choose <code>full-protected</code> to restrict applications to specific inference endpoints and request quotas.</p>
          <p>Three rules determine whether a protected request can proceed:</p>
          <ul>
            <li><strong>Authentication</strong> verifies the caller's signed bearer token (JWT).</li>
            <li><strong>Authorization</strong> checks whether the caller has the required administrator privileges or endpoint grant.</li>
            <li><strong>Rate limiting</strong> checks whether the caller has requests left in the current quota window.</li>
          </ul>
          <h3 id="121-authorization-modes">12.1 Authorization Modes</h3>
          <p><code>KRONK_AUTHORIZATION_MODE</code> selects the API access policy. The table assumes the authentication provider enforces token checks. Admin tokens bypass endpoint grants and quotas in every mode.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Operation or requirement</th>
                <th><code>open</code></th>
                <th><code>management</code></th>
                <th><code>authenticated</code></th>
                <th><code>full-protected</code></th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Model discovery</td>
                <td>Public</td>
                <td>Public</td>
                <td>Valid token</td>
                <td>Valid token</td>
              </tr>
              <tr>
                <td>Inference</td>
                <td>Public</td>
                <td>Public</td>
                <td>Valid token</td>
                <td>Admin or user token with matching grant</td>
              </tr>
              <tr>
                <td>Management</td>
                <td>Public</td>
                <td>Admin</td>
                <td>Admin</td>
                <td>Admin</td>
              </tr>
              <tr>
                <td>Browser login when the BUI is enabled</td>
                <td>No</td>
                <td>Required</td>
                <td>Required</td>
                <td>Required</td>
              </tr>
              <tr>
                <td>User endpoint grants and quotas enforced</td>
                <td>No</td>
                <td>No</td>
                <td>No</td>
                <td>Yes</td>
              </tr>
              <tr>
                <td>Health checks</td>
                <td>Public</td>
                <td>Public</td>
                <td>Public</td>
                <td>Public</td>
              </tr>
            </tbody>
          </table>
          <p>Model discovery consists of <code>GET /v1/models</code> and <code>GET /v1/models/&#123;model&#125;</code>. Native Kronk model, integrity, catalog, device, diagnostic, pool, playground, and security endpoints are management APIs.</p>
          <p>For example, to require grants for user inference and disable the browser interface, start the server with:</p>
          <pre className="code-block"><code className="language-shell">{`export KRONK_AUTHORIZATION_MODE=full-protected
export KRONK_WEB_ADMIN_ENABLED=false
kronk server start`}</code></pre>
          <p><strong>External authentication requires separate configuration.</strong> <code>KRONK_AUTH_HOST</code> selects an external provider. The standalone auth service defaults to <code>AUTH_AUTH_ENABLED=false</code>, which bypasses token validation; set it to <code>true</code> before relying on a protected Kronk mode. Selecting a protected mode on Kronk alone cannot make a disabled external provider enforce tokens. See <a href="#127-embedded-and-standalone-authentication">§12.7</a> before switching providers.</p>
          <p>Disabling the <a href="#128-browser-authentication-and-sessions">BUI</a> leaves management APIs available under the selected policy. Embedded MCP has a separate setting: set <code>KRONK_MCP_AUTH_ENABLED=true</code> to require an admin bearer token. Even <code>full-protected</code> leaves embedded MCP public if that setting is <code>false</code>.</p>
          <h3 id="122-initial-credentials">12.2 Initial Credentials</h3>
          <p>When the embedded provider starts with no signing keys, it creates the following credentials under <code>keys/</code> in the Kronk data directory, even in <code>open</code> mode. The default directory is <code>~/.kronk/keys/</code>.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>File</th>
                <th>Purpose</th>
                <th>What someone with a copy can do</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>master.pem</code></td>
                <td>RSA private key that signs the initial admin token</td>
                <td>Issue tokens, including admin tokens</td>
              </tr>
              <tr>
                <td><code>master.jwt</code></td>
                <td>Initial admin bearer token, valid for ten years</td>
                <td>Administer the server until the token expires or becomes invalid</td>
              </tr>
              <tr>
                <td><code>&lt;uuid&gt;.pem</code></td>
                <td>RSA private key for subsequent tokens</td>
                <td>Issue tokens, including admin tokens</td>
              </tr>
            </tbody>
          </table>
          <p>Kronk sets the key directory to <code>0700</code> and creates private keys and the master token with <code>0600</code> permissions. Back up the entire directory securely. Give applications only their own user tokens.</p>
          <p><strong>Restarting does not replace missing master credentials while other signing keys remain.</strong> Changing the configured issuer also makes existing tokens, including <code>master.jwt</code>, fail validation under the new issuer. Plan how you will retain admin access before changing it.</p>
          <h3 id="123-admin-and-user-tokens">12.3 Admin and User Tokens</h3>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Capability</th>
                <th>Admin token</th>
                <th>User token</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Model discovery</td>
                <td>Allowed</td>
                <td>Allowed</td>
              </tr>
              <tr>
                <td>Inference</td>
                <td>All endpoints</td>
                <td>Matching grants required only in <code>full-protected</code></td>
              </tr>
              <tr>
                <td>Management</td>
                <td>Allowed</td>
                <td>Only when management is public</td>
              </tr>
              <tr>
                <td>Request quotas</td>
                <td>Exempt</td>
                <td>Enforced only in <code>full-protected</code></td>
              </tr>
              <tr>
                <td>Expiration</td>
                <td>Applies</td>
                <td>Applies</td>
              </tr>
            </tbody>
          </table>
          <p>Load the initial admin token for CLI administration:</p>
          <pre className="code-block"><code className="language-shell">{`set +x
export KRONK_TOKEN=$(cat ~/.kronk/keys/master.jwt)`}</code></pre>
          <p>The security CLI requires <code>KRONK_TOKEN</code> for key and token commands even in <code>open</code> mode. Protected management requires a valid admin token. The CLI creates user tokens. To issue another admin token in the BUI, choose <strong>Security → Create Token</strong> and select <strong>Admin privileges</strong>.</p>
          <p>Create a short-lived application token with exact endpoint grants:</p>
          <pre className="code-block"><code className="language-shell">{`kronk security token create \\
  --duration 24h \\
  --endpoints chat-completions,responses,messages`}</code></pre>
          <p>Use the value printed after <code>TOKEN:</code> as the application credential. The command does not change <code>KRONK_TOKEN</code> in your shell.</p>
          <p><code>--duration</code> is required. Use seconds, minutes, or hours, such as <code>30m</code>, <code>1h30m</code>, or <code>24h</code>. For 30 days use <code>720h</code>; <code>d</code> is not a supported unit. <code>--endpoints</code> is optional. A user token without grants can run inference in <code>authenticated</code> mode. In <code>full-protected</code> it can discover models but cannot run inference. Grants restrict operations, not individual models.</p>
          <p>Each token has its own expiration and quota counters. Issuing a replacement starts new counters and leaves the previous token valid until it expires or its signing key is revoked.</p>
          <h3 id="124-endpoint-grants-and-rate-limits">12.4 Endpoint Grants and Rate Limits</h3>
          <p>Endpoint grants and quotas are enforced only in <code>full-protected</code> mode; admin tokens bypass both. In <code>authenticated</code> mode a valid user token can call inference without endpoint grants, and its endpoint quotas are not counted.</p>
          <p>All operations in the same row share one grant and one quota per user token.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Grant</th>
                <th>Endpoint</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>chat-completions</code></td>
                <td><code>POST /v1/chat/completions</code></td>
              </tr>
              <tr>
                <td><code>decision</code></td>
                <td><code>POST /v1/systemone</code> and <code>/v1/decide</code></td>
              </tr>
              <tr>
                <td><code>responses</code></td>
                <td><code>POST /v1/responses</code></td>
              </tr>
              <tr>
                <td><code>messages</code></td>
                <td><code>POST /v1/messages</code></td>
              </tr>
              <tr>
                <td><code>embeddings</code></td>
                <td><code>POST /v1/embeddings</code></td>
              </tr>
              <tr>
                <td><code>rerank</code></td>
                <td><code>POST /v1/rerank</code> and <code>/v1/reranking</code></td>
              </tr>
              <tr>
                <td><code>tokenize</code></td>
                <td><code>POST /v1/tokenize</code></td>
              </tr>
              <tr>
                <td><code>speech</code></td>
                <td><code>POST /v1/audio/speech</code></td>
              </tr>
              <tr>
                <td><code>transcriptions</code></td>
                <td><code>POST /v1/audio/transcriptions</code>, <code>POST /v1/audio/translations</code></td>
              </tr>
              <tr>
                <td><code>image-generations</code></td>
                <td><code>POST /v1/images/generations</code>, <code>POST /v1/images/edits</code>, <code>GET /v1/images/events</code></td>
              </tr>
            </tbody>
          </table>
          <p>Grant names are not validated when a token is created. Use the names above exactly; a typo produces a valid token with an unusable grant.</p>
          <p>For example, transcription and translation share <code>transcriptions</code>, while speech synthesis requires <code>speech</code>. Opening an image event stream uses one <code>image-generations</code> request from the same quota as generating or editing an image. Individual events do not count as additional requests.</p>
          <p>Each <code>--endpoints</code> entry has one of these forms:</p>
          <pre className="code-block"><code className="language-text">{`endpoint
endpoint:unlimited
endpoint:limit/window`}</code></pre>
          <p>An entry without a suffix is unlimited. A zero or negative limit with a calendar window permits <strong>no requests</strong>. For example, <code>speech:0/day</code> blocks speech requests, while <code>speech:unlimited</code> permits them without a quota.</p>
          <p>To combine daily, monthly, and unlimited access in one token:</p>
          <pre className="code-block"><code className="language-shell">{`kronk security token create \\
  --duration 720h \\
  --endpoints "chat-completions:1000/day,embeddings:500/month,responses:unlimited"`}</code></pre>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Window</th>
                <th>Quota resets at</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>day</code></td>
                <td>Midnight UTC each day</td>
              </tr>
              <tr>
                <td><code>month</code></td>
                <td>Midnight UTC on the first day of the next month</td>
              </tr>
              <tr>
                <td><code>year</code></td>
                <td>Midnight UTC on January 1 of the next year</td>
              </tr>
            </tbody>
          </table>
          <p>For example, a token that uses its last daily request at 23:59 UTC gets a fresh quota one minute later if it is still valid. A reset never extends a token's lifetime. Counters survive authentication service restarts when the provider keeps the same data directory.</p>
          <p>Kronk counts a request as soon as it passes the grant and quota checks. Later validation or inference failures still consume quota. The number of input tokens, output tokens, generated images, and seconds of processing does not affect the count.</p>
          <p>For a speech-only token allowing 100 requests per UTC day:</p>
          <pre className="code-block"><code className="language-shell">{`kronk security token create --duration 24h --endpoints "speech:100/day"`}</code></pre>
          <p>Alternatively, in the BUI choose <strong>Security → Create Token</strong>, enable <code>/v1/audio/speech</code>, select <strong>Per Day</strong>, and set <strong>Max Requests</strong> to <code>100</code>. Select <strong>Unlimited</strong> to disable its quota.</p>
          <h3 id="125-using-a-token">12.5 Using a Token</h3>
          <p>In a separate client shell, set <code>KRONK_TOKEN</code> to the application token. Check access without loading a model:</p>
          <pre className="code-block"><code className="language-shell">{`curl -i http://localhost:11435/v1/models \\
  -H "Authorization: Bearer $KRONK_TOKEN"`}</code></pre>
          <p>With an enforcing provider in <code>authenticated</code> or <code>full-protected</code> mode, <code>200 OK</code> confirms token acceptance. Discovery is public in the other modes, so success there tells you nothing about the token. Discovery never tests an inference grant.</p>
          <p>To test chat access, use an installed model ID and send the same bearer token:</p>
          <pre className="code-block"><code className="language-shell">{`curl http://localhost:11435/v1/chat/completions \\
  -H "Authorization: Bearer $KRONK_TOKEN" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
    "messages": [{"role": "user", "content": "Hello"}]
  }'`}</code></pre>
          <p>For authentication failures, use the status and response message together:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>HTTP status</th>
                <th>Meaning</th>
                <th>Action</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>401 Unauthorized</code></td>
                <td>Missing or invalid credential</td>
                <td>Check the <code>Bearer </code> prefix, signature, issuer, expiration, and signing key.</td>
              </tr>
              <tr>
                <td><code>403 Forbidden</code></td>
                <td>Missing grant or admin privileges</td>
                <td>Obtain a token with the required permission.</td>
              </tr>
              <tr>
                <td><code>429 Too Many Requests</code></td>
                <td>Endpoint quota exhausted</td>
                <td>Wait for the next UTC reset.</td>
              </tr>
              <tr>
                <td><code>500 Internal Server Error</code></td>
                <td>Internal authentication failure</td>
                <td>Check the provider logs.</td>
              </tr>
              <tr>
                <td><code>503 Service Unavailable</code></td>
                <td>Provider unavailable</td>
                <td>Check service availability and connectivity.</td>
              </tr>
              <tr>
                <td><code>504 Gateway Timeout</code></td>
                <td>Authentication timed out</td>
                <td>Check provider response times.</td>
              </tr>
            </tbody>
          </table>
          <p>Inference can also return <code>429</code> when the server cannot accept more work. Waiting for a quota reset will not resolve a concurrency limit. See <a href="https://www.kronkai.com/manual#chapter-9-api-endpoints">Chapter 9</a> for other API errors.</p>
          <h3 id="126-key-rotation-and-revocation">12.6 Key Rotation and Revocation</h3>
          <p>Security commands use the running server by default. With an admin token in <code>KRONK_TOKEN</code>, list the existing key IDs before creating a new signing key:</p>
          <pre className="code-block"><code className="language-shell">{`kronk security key list
kronk security key create`}</code></pre>
          <p><code>key create</code> generates a UUID-named private key. Kronk signs new tokens with the key whose file has the most recent modification time. Preserve these times when restoring backups. Creating a new key leaves existing tokens valid.</p>
          <p><strong>Revocation applies to a whole key.</strong> You cannot revoke just one token. Deleting a key invalidates every token and browser session it signed the next time Kronk checks the credential. Do not rely on revocation to stop requests already in progress.</p>
          <pre className="code-block"><code className="language-diagram">{`Credential                         After deleting key A
Key A (old)
    ├── Application token A        Invalid
    ├── Application token B        Invalid
    └── Admin session A            Invalid
Key B (current)
    ├── Application token C        Still valid
    └── Application token D        Still valid`}</code></pre>
          <p>After creating the new key, issue replacement tokens and switch clients to them. Verify that you still have admin access with a credential signed by a different key. Wait for old credentials to expire or confirm that nobody still needs them. Only then set <code>KEY_ID</code> to the old key's ID and run:</p>
          <pre className="code-block"><code className="language-shell">{`kronk security key delete --keyid "$KEY_ID"`}</code></pre>
          <p>The master key cannot be deleted through the security API. Keep it as the administrative recovery key.</p>
          <p>Add <code>--local</code> to operate directly on the local key store without the server:</p>
          <pre className="code-block"><code className="language-shell">{`kronk security key list --local`}</code></pre>
          <p>Local mode still requires <code>KRONK_TOKEN</code> containing a valid local admin token. Stop any service using that security store first. Local commands need exclusive access and use the fixed issuer <code>kronk project</code>. For a custom issuer, use server-backed commands with the matching provider instead.</p>
          <h3 id="127-embedded-and-standalone-authentication">12.7 Embedded and Standalone Authentication</h3>
          <p>Use the embedded provider for a self-contained server. Choose a standalone provider to manage credentials and quotas independently of the model server.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Setting or behavior</th>
                <th>Embedded (default)</th>
                <th>Standalone</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Startup</td>
                <td>Starts with Kronk</td>
                <td>Runs as a separate service</td>
              </tr>
              <tr>
                <td>Signing keys and quota counters</td>
                <td>In the local data directory</td>
                <td>Managed by the external provider</td>
              </tr>
              <tr>
                <td>API token enforcement</td>
                <td>Follows the authorization mode</td>
                <td>Requires <code>AUTH_AUTH_ENABLED=true</code> at the provider as well as a protected mode on Kronk</td>
              </tr>
              <tr>
                <td>Protected browser login</td>
                <td>Supported</td>
                <td>Unsupported</td>
              </tr>
              <tr>
                <td>TLS between Kronk and the provider</td>
                <td>No network connection needed</td>
                <td>Configurable separately from HTTPS for API clients</td>
              </tr>
            </tbody>
          </table>
          <p><strong>With an external provider and any mode other than <code>open</code>, set <code>KRONK_WEB_ADMIN_ENABLED=false</code>.</strong> Otherwise Kronk refuses to start because browser password login requires the embedded provider.</p>
          <p>Configure the model server with these settings:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Flag</th>
                <th>Environment variable</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>--authorization-mode</code></td>
                <td><code>KRONK_AUTHORIZATION_MODE</code></td>
                <td>Select <code>open</code>, <code>management</code>, <code>authenticated</code>, or <code>full-protected</code>. Defaults to <code>open</code>.</td>
              </tr>
              <tr>
                <td><code>--auth-issuer</code></td>
                <td><code>KRONK_AUTH_LOCAL_ISSUER</code></td>
                <td>Set the embedded JWT issuer. Defaults to <code>kronk project</code>.</td>
              </tr>
              <tr>
                <td><code>--auth-host</code></td>
                <td><code>KRONK_AUTH_HOST</code></td>
                <td>Connect to an external auth service instead.</td>
              </tr>
              <tr>
                <td><code>--auth-tls-enabled</code></td>
                <td><code>KRONK_AUTH_TLS_ENABLED</code></td>
                <td>Use TLS for an external auth connection.</td>
              </tr>
              <tr>
                <td><code>--auth-tls-ca-file</code></td>
                <td><code>KRONK_AUTH_TLS_CA_FILE</code></td>
                <td>Trust the certificates in this PEM CA file instead of the system roots.</td>
              </tr>
              <tr>
                <td><code>--auth-tls-server-name</code></td>
                <td><code>KRONK_AUTH_TLS_SERVER_NAME</code></td>
                <td>Override the TLS certificate server name.</td>
              </tr>
            </tbody>
          </table>
          <p>Setting <code>KRONK_AUTH_HOST</code> skips embedded auth startup. The standalone <code>auth</code> service uses <code>AUTH_AUTH_HOST</code> (default <code>0.0.0.0:6000</code>), <code>AUTH_AUTH_ISSUER</code> (default <code>kronk project</code>), and <code>AUTH_AUTH_ENABLED</code> (default <code>false</code>). Its separate debug listener defaults to <code>0.0.0.0:6010</code>. Bind both listeners explicitly to loopback for local use with <code>AUTH_AUTH_HOST=127.0.0.1:6000</code> and <code>AUTH_WEB_DEBUG_HOST=127.0.0.1:6010</code>, or restrict both through network policy. Enable <code>AUTH_AUTH_ENABLED=true</code> for token enforcement. Set <code>AUTH_AUTH_TLS_ENABLED=true</code>, <code>AUTH_AUTH_TLS_CERT_FILE</code>, and <code>AUTH_AUTH_TLS_KEY_FILE</code> to serve TLS. Configure token issuance and validation consistently at the provider and configure Kronk's connection for the same transport security. Kronk warns at startup when it connects to an external provider without TLS.</p>
          <p>The standalone MCP service uses <code>MCP_AUTH_TLS_ENABLED</code>, <code>MCP_AUTH_TLS_CA_FILE</code>, and <code>MCP_AUTH_TLS_SERVER_NAME</code> for its connection to the auth service.</p>
          <p>CLI web mode reads <code>KRONK_WEB_API_HOST</code>, which defaults to <code>localhost:11435</code>.</p>
          <h3 id="128-browser-authentication-and-sessions">12.8 Browser Authentication and Sessions</h3>
          <p>In <code>open</code> mode, anyone who can reach the enabled BUI at <code>/admin/</code> can use it without logging in. Setting a password alone does not change this. In <code>management</code>, <code>authenticated</code>, and <code>full-protected</code> modes, the BUI requires an administrator login.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Environment variable</th>
                <th>Default</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>KRONK_WEB_ADMIN_ENABLED</code></td>
                <td><code>true</code></td>
                <td>Serve the browser interface.</td>
              </tr>
              <tr>
                <td><code>KRONK_WEB_ADMIN_PASSWORD_SHA_256</code></td>
                <td>Built-in digest</td>
                <td>Set the password's SHA-256 digest as 64 hexadecimal characters.</td>
              </tr>
              <tr>
                <td><code>KRONK_WEB_ADMIN_SESSION_DURATION</code></td>
                <td><code>12h</code></td>
                <td>Set the session lifetime. The minimum is <code>1s</code>.</td>
              </tr>
            </tbody>
          </table>
          <p>For example, in Bash with <code>shasum</code> installed, use the embedded provider and prompt for a private password without recording it in shell history. Run this before starting the server:</p>
          <pre className="code-block"><code className="language-shell">{`set +x
export KRONK_AUTHORIZATION_MODE=full-protected
export KRONK_WEB_ADMIN_ENABLED=true
export KRONK_WEB_ADMIN_SESSION_DURATION=2h
IFS= read -r -s -p 'New browser password: ' password
printf '\\n'
if [[ -n $password ]]; then
  KRONK_WEB_ADMIN_PASSWORD_SHA_256=$(printf '%s' "$password" | shasum -a 256 | awk '{print $1}')
  unset password
  export KRONK_WEB_ADMIN_PASSWORD_SHA_256
  kronk server start
else
  echo 'Password required. Server not started.'
fi`}</code></pre>
          <p>Enter the original password at login. A successful login sets an HTTP-only cookie that grants admin access for the session lifetime. External API clients should use their own bearer tokens. Logging out clears the cookie in that browser. Changing the password affects future logins and does not revoke existing sessions or API tokens.</p>
          <p>Login attempts have their own limits: 20 per remote address and 100 across the server in a rolling minute. Further attempts return <code>429</code>. If several users connect through one proxy, they can share its address limit.</p>
          <p>Behind a trusted HTTPS reverse proxy, preserve the public <code>Host</code> including any nonstandard port, pass the browser's <code>Origin</code>, and set <code>X-Forwarded-Proto</code> to <code>https</code>. Kronk checks that the origin host matches the request host and uses the protocol to select a secure session cookie.</p>
          <h3 id="129-production-hardening">12.9 Production Hardening</h3>
          <p>Kronk listens on <code>127.0.0.1:11435</code> and serves plain HTTP by default. Before binding Kronk to another interface or allowing traffic outside a trusted host:</p>
          <ul>
            <li>select <code>management</code>, <code>authenticated</code>, or <code>full-protected</code> authorization as appropriate; <code>management</code> leaves inference public, and only <code>full-protected</code> enforces user endpoint grants and quotas;</li>
            <li>replace the built-in browser password and choose a session lifetime, or disable the BUI;</li>
            <li>require admin access to embedded MCP with <code>KRONK_MCP_AUTH_ENABLED=true</code> or disable it with <code>KRONK_MCP_ENABLED=false</code>;</li>
            <li>keep the debug listener (<code>127.0.0.1:11445</code> by default) private, including metrics and profiling endpoints;</li>
            <li>enable token enforcement at an external auth service before relying on it;</li>
            <li>terminate TLS at a trusted reverse proxy and do not expose the API port directly to the public internet;</li>
            <li>enable auth TLS whenever the auth service is reached across an untrusted network, or use an authenticated encrypted service mesh;</li>
            <li>restrict network access with host or cloud firewall rules;</li>
            <li>restrict <code>KRONK_WEB_CORS_ALLOWED_ORIGINS</code> instead of retaining <code>*</code>. CORS controls browser access and cannot authenticate callers;</li>
            <li>issue separate, short-lived, least-privilege tokens for each application;</li>
            <li>set quotas based on the workload and monitor authentication failures;</li>
            <li>when an application forwards untrusted media, validate request size, media count, payload size, and decoded image dimensions before forwarding it;</li>
            <li>back up every signing key and <code>master.jwt</code> securely, preserving file modification times; and</li>
            <li>rotate non-master signing keys deliberately, accounting for all tokens that a deletion will revoke.</li>
          </ul>
          <h4 id="verify-the-access-policy">Verify the access policy</h4>
          <p>Before allowing remote traffic, check <code>full-protected</code> with an enforcing provider. Use a client without a browser session and otherwise valid requests. For revocation checks, use a disposable test key in an isolated environment.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Request</th>
                <th>Expected result</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Model discovery without a token</td>
                <td><code>401 Unauthorized</code></td>
              </tr>
              <tr>
                <td>Model discovery with a valid user token and no grants</td>
                <td><code>200 OK</code></td>
              </tr>
              <tr>
                <td>Inference without the required grant</td>
                <td><code>403 Forbidden</code></td>
              </tr>
              <tr>
                <td>Management with a user token</td>
                <td><code>403 Forbidden</code></td>
              </tr>
              <tr>
                <td>Another request after exhausting the grant's quota</td>
                <td><code>429 Too Many Requests</code></td>
              </tr>
              <tr>
                <td>Model discovery with an expired token</td>
                <td><code>401 Unauthorized</code></td>
              </tr>
              <tr>
                <td>Model discovery with a token signed by a deleted key</td>
                <td><code>401 Unauthorized</code></td>
              </tr>
            </tbody>
          </table>
          <hr />
          <p><em>Next: <a href="https://www.kronkai.com/manual#chapter-13-browser-ui-bui">Chapter 13: Browser UI (BUI)</a></em></p>
          <h2 id="chapter-13-browser-ui-bui">Chapter 13: Browser UI (BUI)</h2>
          <p>Use the Browser UI (BUI) to install models, try them interactively, and monitor the server. Kronk includes the BUI. You don't need a separate installation.</p>
          <p>For a first chat, open <strong>Kronk → Catalog → List</strong>, select a chat model, and choose <strong>Pull → Pull Model</strong>. Once the download finishes, select the model in <strong>Apps → Chat</strong> and send a message. Open <strong>System → Running</strong> to see how much of the server's resource budget the model uses.</p>
          <h3 id="131-accessing-the-bui">13.1 Accessing the BUI</h3>
          <p>Start the server:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start`}</code></pre>
          <p>Open <code>http://localhost:11435/admin/</code> on the server machine. The BUI shares the API address (<code>KRONK_WEB_API_HOST</code>, default <code>127.0.0.1:11435</code>). When the BUI is enabled, <code>/</code> and <code>/admin</code> redirect to <code>/admin/</code>.</p>
          <p>In the default <code>open</code> mode, <strong>anyone who can reach the server can manage it.</strong> Configure <a href="#133-authentication">authentication</a> before allowing remote access. To run without the BUI, set <code>KRONK_WEB_ADMIN_ENABLED=false</code> before startup or run:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --web-admin-enabled=false`}</code></pre>
          <p>Disabling the BUI leaves the API available under the same authorization policy.</p>
          <h3 id="132-browser-and-server-responsibilities">13.2 Browser and Server Responsibilities</h3>
          <p>The BUI manages the server at the address you opened. If you connect from a laptop to another machine, pulling a model uses disk space on that machine. Downloading a transcript or generated image saves a file on your laptop.</p>
          <pre className="code-block"><code className="language-diagram">{`Browser                              Connected server
├── Current chat                     ├── Installed models and libraries
├── Saved conversations              ├── Catalog and configuration
├── Saved test results               ├── Loaded models and active requests
└── Interface preferences            └── Playground sessions and caches`}</code></pre>
          <p>Browser data does not automatically follow you to another browser, profile, or server address. Server operations such as unloading a model, deleting files, or revoking a signing key can affect other clients. See <a href="#1312-state-persistence-and-restarts">§13.12</a> before clearing data or restarting.</p>
          <h3 id="133-authentication">13.3 Authentication</h3>
          <p>In <code>open</code> mode the BUI opens without a login. In <code>management</code>, <code>authenticated</code>, and <code>full-protected</code> modes, enter the browser administrator password and choose <strong>Sign in</strong>. Use <strong>Security → Token → Session</strong> to check whether authentication is disabled or you have an authenticated admin session.</p>
          <p>The default session lasts 12 hours from login. Activity does not extend it. If the session expires, sign in again. A long test sweep can be interrupted, and signing back in or refreshing the page does not resume an unfinished run. Changes to the session lifetime apply to new logins.</p>
          <p>Choose <strong>Sign out</strong> in the sidebar to clear the browser session cookie. Signing out does not revoke the underlying token or erase local chat history. On a shared machine, manage saved conversations separately.</p>
          <p>Protected browser login requires the embedded authentication provider. For password setup, session duration, external authentication restrictions, and HTTPS proxy settings, see <a href="https://www.kronkai.com/manual#128-browser-authentication-and-sessions">Chapter 12 §12.8</a>.</p>
          <h3 id="134-apps">13.4 Apps</h3>
          <p>Use <strong>Apps</strong> to try a model or estimate memory before downloading it. For chat and decisions, install models under <strong>Kronk</strong>. For speech input to Translator use <strong>Bucky</strong>. For Image Generator use <strong>Malina</strong>.</p>
          <h4 id="1341-chat">13.4.1 Chat</h4>
          <p>Select an installed chat model. Set a system prompt if you want instructions to apply throughout the conversation. Adjust sampling for subsequent requests without changing the model's saved defaults. Press Enter to send a message or Shift+Enter for a new line. Use <strong>Stop</strong> to interrupt generation.</p>
          <p>Attach images or audio when the model supports them. Once the BUI knows the loaded model's input capabilities, it limits the available attachment types. An available attachment control alone does not prove the model can interpret a file. See <a href="https://www.kronkai.com/manual#chapter-11-multimodal-models">Chapter 11</a> for media requirements and <a href="https://www.kronkai.com/manual#chapter-10-request-parameters">Chapter 10</a> for sampling controls.</p>
          <p><strong>Clear chat</strong> starts a new conversation. Switching models also clears the current conversation. What happens to the previous messages depends on the <strong>Chat History</strong> switch:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Behavior</th>
                <th>ON (default)</th>
                <th>OFF</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Keep the current conversation in this browser across page reloads</td>
                <td>Yes</td>
                <td>Yes</td>
              </tr>
              <tr>
                <td>Save a nonempty chat to history when clearing it or switching models</td>
                <td>Yes</td>
                <td>No</td>
              </tr>
              <tr>
                <td>Keep previously saved conversations</td>
                <td>Yes</td>
                <td>Yes</td>
              </tr>
            </tbody>
          </table>
          <p><strong>Turning history off is not a private browsing mode.</strong> Open the history panel to restore a conversation or select saved entries to delete. Saved history keeps attachment names and types, not the original media. Attach the files again if a follow-up depends on their contents.</p>
          <p>Browser history lets you revisit messages. The server's Incremental Message Cache (IMC) reduces repeated prompt processing. Deleting a saved chat does not clear the server cache, and a cache entry cannot restore a deleted chat. See <a href="https://www.kronkai.com/manual#chapter-5-message-caching">Chapter 5</a>.</p>
          <h4 id="1342-decision">13.4.2 Decision</h4>
          <p>Try a customer-support example with a decision model from the catalog. Select a model that is already loaded or has been downloaded and validated. If the model is missing or failed validation, pull it from <strong>Kronk → Catalog → List</strong>.</p>
          <p>Edit the customer request and evaluate three fixed questions against the same information: which team should handle it, how urgent it is, and whether a person should review it. Compare the answers, probabilities, token usage, and raw response. To define your own questions, see the <a href="https://www.kronkai.com/manual#98-decisions">Decisions API</a>.</p>
          <h4 id="1343-vram-calculator">13.4.3 VRAM Calculator</h4>
          <p>Estimate memory for a Hugging Face model before downloading all its files. You can also open <strong>VRAM Calculator</strong> from an installed model or catalog entry.</p>
          <ol>
            <li>Match the intended context window, sequence slots, and cache precision.</li>
            <li>Select the devices, cache placement, layer and expert offload, and tensor split.</li>
            <li>Compare the weights, KV cache or recurrent state, and compute buffers on each device with the memory available there.</li>
          </ol>
          <p>For supported sparse models on Linux or macOS, turn on <strong>KV Cache Offload</strong> to estimate temporary disk space. The mapped bytes also count toward host RAM. In the playground, leave <strong>Offload Directory</strong> empty for the server's default or enter an absolute path on the server. Loading the session checks the directory and available space. See <a href="https://www.kronkai.com/manual#file-backed-kv-cache">File-backed KV cache</a>.</p>
          <p>For example, increasing the context or the number of simultaneous requests can increase cache memory while the model weights stay the same. For sliding window attention (SWA), an explicit calculator choice takes precedence over an installed model's <code>swa-full</code> setting. If neither specifies a value, the runtime default applies. Leaving the control unset does not guarantee compact SWA.</p>
          <p>The estimate neither reserves memory nor guarantees that the model will load. Leave headroom and check <strong>System → Running</strong> after loading. See <a href="https://www.kronkai.com/manual#chapter-3-model-configuration">Chapter 3</a> for sizing guidance.</p>
          <h4 id="1344-translator">13.4.4 Translator</h4>
          <p>Select an installed Bucky model, then record audio or upload a file. Leave the source language on automatic detection or choose the language spoken. An optional prompt can supply context such as names or specialized vocabulary.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Goal</th>
                <th>What to choose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Transcribe speech in the original language</td>
                <td>Leave <strong>Translate to English</strong> unchecked.</td>
              </tr>
              <tr>
                <td>Translate non-English speech into English</td>
                <td>Choose a multilingual model and enable <strong>Translate to English</strong>.</td>
              </tr>
            </tbody>
          </table>
          <p>English-only models disable translation and restrict the source language to English. After processing, inspect the timestamped segments or copy the text. Download <code>.txt</code> for plain text, <code>.srt</code> for SubRip subtitles, or <code>.vtt</code> for WebVTT subtitles. These are export choices for the result. See <a href="https://www.kronkai.com/manual#185-browser-ui">Chapter 18 §18.5</a>.</p>
          <h4 id="1345-image-generator">13.4.5 Image Generator</h4>
          <p>Select an installed Malina model and enter a prompt. The model determines which generation modes and controls are available.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Operation</th>
                <th>Input and result</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Text-to-image</td>
                <td>Describe the image to generate from scratch.</td>
              </tr>
              <tr>
                <td>Image-to-image</td>
                <td>Upload a PNG or JPEG and describe the transformation. Adjust strength where supported.</td>
              </tr>
              <tr>
                <td>Reference-image editing</td>
                <td>Upload a reference and describe the edits. Mage-Flow Edit Turbo and Klein Base use this approach without a strength control.</td>
              </tr>
            </tbody>
          </table>
          <p>Mage-Flow Edit Turbo and MOSS Image Edit HQ select image mode automatically. Mage-Flow Turbo and MiniT2I B/16 use text mode only. MiniT2I fixes the size at 512×512. Adjust the negative prompt, output size, steps, CFG scale, and seed as appropriate. Progress shows the stages and sampling steps for the current request. <strong>Cancel generation</strong> asks the server to stop; cancellation can take time. Check the dimensions and download the finished PNG to your browser machine. See <a href="https://www.kronkai.com/manual#chapter-19-malina-image-generation">Chapter 19</a> for model limitations.</p>
          <h3 id="135-system">13.5 System</h3>
          <p>Use <strong>Running</strong> to check memory, <strong>Slots</strong> to investigate a request in progress, <strong>IMC Sessions</strong> to inspect cache reuse, and <strong>Info</strong> to check the server environment.</p>
          <h4 id="1351-running">13.5.1 Running</h4>
          <p>An installed model occupies disk space. It appears in <strong>Running</strong> when the server starts loading it and can stay in memory after a request finishes. Check the model's status, active streams, and expiration alongside the resource budget for each device.</p>
          <p>A reservation counts against the budget even while the model is loading. During loading or unloading, the reservations and loaded model list can temporarily differ. <strong>Unload</strong> is disabled while a model is loading or has active streams. Unloading releases the model from memory and keeps the files for the next request.</p>
          <h4 id="1352-slots">13.5.2 Slots</h4>
          <p>A slot is idle when available for a request. An occupied slot can be processing the prompt (prefill) or generating the answer. Check request age, progress, and context usage to see which phase is taking time and how many requests are active together.</p>
          <p>Models on disk alone have no live slots. Embedding and reranking models do not use generation slots, so they can appear in <strong>Running</strong> without appearing here. See <a href="https://www.kronkai.com/manual#chapter-4-batch-processing">Chapter 4</a>.</p>
          <h4 id="1353-imc-sessions">13.5.3 IMC Sessions</h4>
          <p>Filter by loaded model and choose the view that matches your question:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Tab</th>
                <th>What to inspect</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Working Sessions</td>
                <td>Compare the latest request's input and output with the retained messages and tokens. Check allocated memory, peak usage, media, and last use.</td>
              </tr>
              <tr>
                <td>System Caches</td>
                <td>Check reusable system prompts, their token and memory costs, restore counts, active restores, and last use.</td>
              </tr>
            </tbody>
          </table>
          <p>For example, a rising restore count shows repeated use of a system prompt. Peak usage can exceed the current conversation size. Neither tab lists conversations saved in your browser.</p>
          <h4 id="1354-info">13.5.4 Info</h4>
          <p>Check the server, host, devices, libraries, and model diagnostics. If a model does not load as expected, confirm the server sees the intended device and library installation before changing model settings.</p>
          <h3 id="136-kronk">13.6 Kronk</h3>
          <p>Use <strong>Catalog</strong> to find a model, <strong>Models</strong> to inspect installed files and profiles, and <strong>Libs</strong> to manage the supporting libraries.</p>
          <h4 id="1361-models">13.6.1 Models</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Page under Kronk → Models</th>
                <th>When to use it</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>List</td>
                <td>Inspect installed GGUF models and configuration profiles, check for updates, or remove files.</td>
              </tr>
              <tr>
                <td>HF Pull</td>
                <td>Choose a GGUF file from a Hugging Face repository. A source such as <code>owner/repo/file.gguf</code> selects that exact file.</td>
              </tr>
              <tr>
                <td>KMS Pull</td>
                <td>Copy a model from another Kronk Model Server to the connected server.</td>
              </tr>
            </tbody>
          </table>
          <p>A configuration profile gives the same model files a different set of settings. Selecting another profile does not require another copy of the weights. Updating files through a profile affects the underlying model.</p>
          <h4 id="1362-model-details-and-updates">13.6.2 Model Details and Updates</h4>
          <p>Select a model or profile to open <strong>Summary</strong>. Available tabs depend on the model and whether its files are installed.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Tab</th>
                <th>What to look for</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Summary</td>
                <td>Trained and configured context, architecture, capabilities, quantization, size, and sampling overview.</td>
              </tr>
              <tr>
                <td>Model Card</td>
                <td>Model metadata and characteristics.</td>
              </tr>
              <tr>
                <td>Draft Model Card</td>
                <td>Details of a separate draft model when configured.</td>
              </tr>
              <tr>
                <td>Model Configuration</td>
                <td>Effective runtime settings, including configuration overrides.</td>
              </tr>
              <tr>
                <td>Sampling Parameters</td>
                <td>Sampling defaults to compare with the model's recommendations.</td>
              </tr>
              <tr>
                <td>Template</td>
                <td>How the model expects chat messages to be formatted.</td>
              </tr>
              <tr>
                <td>VRAM Calculator</td>
                <td>Estimated memory for the selected settings.</td>
              </tr>
              <tr>
                <td>Update</td>
                <td>Upstream file changes, download progress, results, and cancellation.</td>
              </tr>
            </tbody>
          </table>
          <p><strong>Unknown</strong> means a fact is unavailable. <strong>Not specified</strong> means the model did not provide a recommendation. Neither means a feature is unsupported. Tool-calling and reasoning badges indicate likely capabilities. An MTP declaration alone does not guarantee working speculative decoding. YaRN shows the configured extension, not a tested maximum context.</p>
          <p>The configuration display is read-only. To change persistent settings, edit <code>~/.kronk/models/model_config.yaml</code> or your selected configuration file and <strong>restart the server</strong>. Use <a href="#1310-testing">Testing</a> for temporary experiments.</p>
          <p>An ordinary pull reuses complete installed files without checking upstream. Choose <strong>Update → Check for Updates</strong> to check the selected revision and download changes. Unchanged files are reused and commit-pinned files stay pinned. Unload and reload a running model to use updated files.</p>
          <h4 id="1363-catalog">13.6.3 Catalog</h4>
          <p>Open <strong>Kronk → Catalog → List</strong> to browse the personal catalog, normally <code>~/.kronk/catalog/catalog.yaml</code>. Use <strong>Refresh</strong> to reread it. Search or filter by capabilities, size, download status, and validation status. Downloaded means the files are present. Validation reports whether they passed integrity checks.</p>
          <p>Select an entry to inspect its summary, files, template, and memory estimate. Entries without installed files do not show effective configuration or sampling defaults. Choose <strong>Pull → Pull Model</strong> to install the files.</p>
          <p><strong>Check which page you are on before selecting Remove Model.</strong> Both pages use the same button label, but removing a catalog entry also deletes files.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Action</th>
                <th>What changes on the server</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>System → Running → Unload</td>
                <td>Releases the loaded model. Keeps installed files and the catalog entry.</td>
              </tr>
              <tr>
                <td>Kronk → Models → List → Remove Model</td>
                <td>Deletes installed model files. Keeps the catalog entry for a later pull.</td>
              </tr>
              <tr>
                <td>Kronk → Catalog → List → Remove Model</td>
                <td>Deletes the catalog entry, its cached GGUF header, and downloaded files.</td>
              </tr>
            </tbody>
          </table>
          <p>See <a href="https://www.kronkai.com/manual#chapter-8-model-server">Chapter 8</a> for catalog sources and updates.</p>
          <h4 id="1364-libraries">13.6.4 Libraries</h4>
          <p>Under the appropriate subsystem, choose <strong>Libs → Manage</strong>. Select the operating system, architecture, and processor for the <strong>server</strong> and download the bundle. You can also remove unused installations here.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Subsystem</th>
                <th>Library</th>
                <th>Default directory</th>
                <th>Select a bundle with</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Kronk</td>
                <td>llama.cpp</td>
                <td><code>~/.kronk/libraries/</code></td>
                <td><code>KRONK_LIB_PATH</code></td>
              </tr>
              <tr>
                <td>Bucky</td>
                <td>whisper.cpp</td>
                <td><code>~/.kronk/bucky-libraries/</code></td>
                <td><code>KRONK_BUCKY_LIB_PATH</code></td>
              </tr>
              <tr>
                <td>Malina</td>
                <td>stable-diffusion.cpp</td>
                <td><code>~/.kronk/malina-libraries/</code></td>
                <td><code>KRONK_MALINA_LIB_PATH</code></td>
              </tr>
            </tbody>
          </table>
          <p>Downloading a library does not switch the running server to it. To select a specific installation, set the corresponding variable to the bundle's folder on the server and restart. See <a href="https://www.kronkai.com/manual#24-libraries">Chapter 2 §2.4</a>.</p>
          <h3 id="137-bucky">13.7 Bucky</h3>
          <p>Open <strong>Bucky → Models → List</strong> to download or remove Whisper models. Choose a multilingual model if you need translation into English. Check <strong>Bucky → Libs → Manage</strong> for compatible whisper.cpp libraries. Once both are available, open <strong>Apps → Translator</strong> and select the model. See <a href="https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription">Chapter 18</a>.</p>
          <h3 id="138-malina">13.8 Malina</h3>
          <p>Open <strong>Malina → Models → List</strong> to browse image model bundles and check which ones are installed. Choose <strong>Pull</strong> to download a bundle, <strong>Cancel</strong> to stop a download, or <strong>Remove</strong> to delete an installed bundle. Check <strong>Malina → Libs → Manage</strong> for compatible stable-diffusion.cpp libraries. Open <strong>Apps → Image Generator</strong> to use the installed model. Installing a library alone does not install an image model. See <a href="https://www.kronkai.com/manual#chapter-19-malina-image-generation">Chapter 19</a>.</p>
          <h3 id="139-security">13.9 Security</h3>
          <p>Use <strong>Security</strong> to manage the connected server's credentials. In <code>open</code> mode, anyone who can reach these tools can use them.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Page under Security</th>
                <th>Action</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Key → List</td>
                <td>Inspect signing key IDs before rotating keys.</td>
              </tr>
              <tr>
                <td>Key → Create</td>
                <td>Create a new signing key. Existing tokens remain valid.</td>
              </tr>
              <tr>
                <td>Key → Delete</td>
                <td>Invalidate all tokens and sessions signed by the selected key. The master key cannot be deleted here.</td>
              </tr>
              <tr>
                <td>Token → Create</td>
                <td>Set a duration and issue a user or administrator token.</td>
              </tr>
              <tr>
                <td>Token → Session</td>
                <td>Check the browser's admin authentication status.</td>
              </tr>
            </tbody>
          </table>
          <p>For a user token, leave <strong>Admin privileges</strong> unchecked. For example, enable <code>/v1/audio/speech</code>, select <strong>Per Day</strong>, and set <strong>Max Requests</strong> to <code>100</code>. This grants speech synthesis separately from transcription and translation. The BUI has no speech synthesis playground. Use the <a href="https://www.kronkai.com/manual#915-text-to-speech">speech API</a> to generate audio.</p>
          <p>Only <code>full-protected</code> enforces user grants and quotas. Administrators bypass both. A successful request from an admin session does not verify a user token's permissions. See <a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12</a> for token checks and key rotation.</p>
          <h3 id="1310-testing">13.10 Testing</h3>
          <p>Choose the test that answers your question. Use <strong>Accuracy</strong> and <strong>Efficiency</strong> to compare models, <strong>Basic</strong> for manual checks, and <strong>Sampling</strong> or <strong>Configuration</strong> to compare settings across repeated runs.</p>
          <h4 id="13101-accuracy">13.10.1 Accuracy</h4>
          <p>Compare a model's reproduction of known source functions with the original source. Run an individual comparison, a batch, or a comparison across models. The result measures reproduction on that material. It does not establish general reasoning ability or factual accuracy.</p>
          <h4 id="13102-efficiency">13.10.2 Efficiency</h4>
          <p>Use equivalent prompts and comparable server conditions across runs. Check input and output token counts, prompt and generation throughput, time to first token, and total elapsed time. Compare saved runs in <strong>History</strong>. A model that generates more tokens per second can still take longer to start answering.</p>
          <h4 id="13103-basic">13.10.3 Basic</h4>
          <ol>
            <li>Choose an installed model and inspect its runtime settings.</li>
            <li>Adjust any settings you want to test and select <strong>Load Model</strong>.</li>
            <li>Try a conversation, inspect the rendered prompt, or exercise tool calling.</li>
            <li>Review the result and select <strong>Unload Model</strong> when finished.</li>
          </ol>
          <p>For example, try <strong>Prefill Batch Size While Generating</strong> at <code>512</code> with <strong>Prefill Batch Size</strong> at <code>2048</code> and more than one slot. While another slot generates, smaller text prompt chunks can improve streaming responsiveness at the cost of a longer wait for the new answer. Leave the field blank to inherit the model setting. See <a href="https://www.kronkai.com/manual#35-concurrency-and-batching">Chapter 3 §3.5</a>.</p>
          <h4 id="13104-sampling-and-configuration">13.10.4 Sampling and Configuration</h4>
          <p>A sweep repeats a workload with different combinations of settings. Keep the workload comparable so you can tell which changes helped.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Tool</th>
                <th>What varies</th>
                <th>What to compare</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Sampling</td>
                <td>How the model selects output tokens</td>
                <td>Which settings produce suitable answers for the workload.</td>
              </tr>
              <tr>
                <td>Configuration</td>
                <td>Runtime settings used to load and run the model</td>
                <td>Which settings meet the workload's quality and performance needs.</td>
              </tr>
            </tbody>
          </table>
          <h4 id="13105-playground-sessions-and-history">13.10.5 Playground Sessions and History</h4>
          <p>Basic, Sampling, and Configuration use server-side playground sessions. Without overrides, a session can share a loaded model. Custom settings can require a separate instance and additional memory. They apply only to the test session and do not edit the server configuration file.</p>
          <p>Closing the browser tab does not explicitly delete a session. Use <strong>Unload Model</strong> when finished. Active requests can delay unloading, and another session sharing the model can keep it loaded. Otherwise the normal server eviction policy applies. Restarting the server ends active sessions.</p>
          <p>Open <strong>History</strong> in Sampling or Configuration to review saved runs. Use <strong>Export</strong> and <strong>Import</strong> to transfer results as JSON. Basic runs do not produce sweep history. Restoring saved results does not resume a running test.</p>
          <h3 id="1311-documentation">13.11 Documentation</h3>
          <p><strong>Docs</strong> includes an offline snapshot for the installed Kronk release. If the latest online documentation describes controls or options you cannot find, check the bundled reference for your version.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Page</th>
                <th>Use it for</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Manual</td>
                <td>User-facing behavior, configuration, and troubleshooting</td>
              </tr>
              <tr>
                <td>SDK</td>
                <td>Programming interfaces and examples</td>
              </tr>
              <tr>
                <td>CLI</td>
                <td>Commands, options, and usage</td>
              </tr>
              <tr>
                <td>Web API</td>
                <td>Inference and management endpoints and request formats</td>
              </tr>
            </tbody>
          </table>
          <h3 id="1312-state-persistence-and-restarts">13.12 State, Persistence, and Restarts</h3>
          <p><strong>Refreshing the page, reloading a model, and restarting the server have different effects.</strong> Choose the action that matches what changed.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Change</th>
                <th>When it takes effect</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Chat sampling controls</td>
                <td>Subsequent chat requests</td>
              </tr>
              <tr>
                <td>Playground runtime settings</td>
                <td>Load a test session with the new settings.</td>
              </tr>
              <tr>
                <td>Updated model files</td>
                <td>Unload and reload the running model.</td>
              </tr>
              <tr>
                <td>Persistent <code>model_config.yaml</code> settings</td>
                <td>Restart the server. Reloading a model alone is insufficient.</td>
              </tr>
              <tr>
                <td>Different library bundle</td>
                <td>Select the bundle path and restart the server.</td>
              </tr>
            </tbody>
          </table>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Data</th>
                <th>Where it lives</th>
                <th>Survives a model server restart?</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Current chat, saved history, and interface preferences</td>
                <td>Browser</td>
                <td>Yes, while retained locally</td>
              </tr>
              <tr>
                <td>Saved sweep results</td>
                <td>Browser</td>
                <td>Yes, while retained locally</td>
              </tr>
              <tr>
                <td>Installed models, libraries, catalog, and configuration</td>
                <td>Server storage</td>
                <td>Yes, with the same persistent data directory and configuration file</td>
              </tr>
              <tr>
                <td>Loaded models, generation slots, and in-memory caches</td>
                <td>Running server</td>
                <td>No</td>
              </tr>
              <tr>
                <td>Active playground sessions</td>
                <td>Running server</td>
                <td>No</td>
              </tr>
              <tr>
                <td>Signing keys and quota counters</td>
                <td>Authentication provider</td>
                <td>Yes, with persistent storage and subject to quota resets</td>
              </tr>
            </tbody>
          </table>
          <p>Clearing site data can erase local conversations, preferences, and test history. It does not remove models or change server configuration. Export any sweep results you want to keep before clearing browser data.</p>
          <hr />
          <p>Next: <a href="https://www.kronkai.com/manual#chapter-14-client-integration">Chapter 14: Client Integration</a></p>
          <h2 id="chapter-14-client-integration">Chapter 14: Client Integration</h2>
          <p>Kronk serves models through an OpenAI-compatible API. To connect a client, choose an API address the client can reach, a credential, and an installed model that supports the operation. Start with <a href="#1412-model-discovery-and-selection">model discovery</a> and <a href="#145-curl-and-other-http-clients">a direct chat request</a> before adding client-specific settings.</p>
          <h3 id="141-connection-settings">14.1 Connection Settings</h3>
          <h4 id="1411-api-address-and-credentials">14.1.1 API Address and Credentials</h4>
          <p>For a client running on the same machine as Kronk, use these settings:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Setting</th>
                <th>Value</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>OpenAI-compatible base URL</td>
                <td><code>http://localhost:11435/v1</code></td>
              </tr>
              <tr>
                <td>API key</td>
                <td>A Kronk application token for protected inference. For public inference, use <code>kronk</code> if the client requires a nonempty value.</td>
              </tr>
              <tr>
                <td>Model</td>
                <td>An exact <code>id</code> from <code>GET /v1/models</code></td>
              </tr>
              <tr>
                <td>Operation</td>
                <td>For example, Chat Completions for a conversational model</td>
              </tr>
            </tbody>
          </table>
          <p>Clients that append <code>/chat/completions</code> need a base URL ending in <code>/v1</code>. If a client asks for the complete endpoint instead, supply <code>http://localhost:11435/v1/chat/completions</code>. Include <code>/v1</code> only once.</p>
          <p>The server's authorization mode determines when an application needs a token. The following assumes the authentication provider enforces token checks.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Mode</th>
                <th>Model discovery</th>
                <th>Inference</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>open</code></td>
                <td>Public</td>
                <td>Public</td>
              </tr>
              <tr>
                <td><code>management</code></td>
                <td>Public</td>
                <td>Public</td>
              </tr>
              <tr>
                <td><code>authenticated</code></td>
                <td>Valid token</td>
                <td>Valid token</td>
              </tr>
              <tr>
                <td><code>full-protected</code></td>
                <td>Valid token</td>
                <td>User token with the operation's grant and available quota, or an admin token</td>
              </tr>
            </tbody>
          </table>
          <p>Give each application its own user token. Never use the master admin token as a client API key. In an API key field, enter the token alone. For direct HTTP requests, send <code>Authorization: Bearer &lt;token&gt;</code>. The shell examples use <code>KRONK_TOKEN</code> for the application token. Leave it unset for public inference.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Operation</th>
                <th>User grant in <code>full-protected</code></th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Model discovery</td>
                <td>No grant beyond authentication</td>
              </tr>
              <tr>
                <td>Chat Completions</td>
                <td><code>chat-completions</code></td>
              </tr>
              <tr>
                <td>Responses</td>
                <td><code>responses</code></td>
              </tr>
              <tr>
                <td>Anthropic Messages</td>
                <td><code>messages</code></td>
              </tr>
              <tr>
                <td>Embeddings</td>
                <td><code>embeddings</code></td>
              </tr>
              <tr>
                <td>Speech synthesis</td>
                <td><code>speech</code></td>
              </tr>
              <tr>
                <td>Transcription and translation</td>
                <td><code>transcriptions</code></td>
              </tr>
              <tr>
                <td>Image generation and editing</td>
                <td><code>image-generations</code></td>
              </tr>
            </tbody>
          </table>
          <p>A client can use more than one endpoint. For example, a chat application that also requests embeddings needs both grants. See <a href="https://www.kronkai.com/manual#124-endpoint-grants-and-rate-limits">Chapter 12 §12.4</a> for all grants and quota rules.</p>
          <h4 id="1412-model-discovery-and-selection">14.1.2 Model Discovery and Selection</h4>
          <p>On a public server, list the available IDs with:</p>
          <pre className="code-block"><code className="language-shell">{`curl --fail-with-body http://localhost:11435/v1/models`}</code></pre>
          <p>For protected discovery, set <code>KRONK_TOKEN</code> in your client shell and run:</p>
          <pre className="code-block"><code className="language-shell">{`curl --fail-with-body http://localhost:11435/v1/models \\
  -H "Authorization: Bearer $KRONK_TOKEN"`}</code></pre>
          <p>Choose an <code>id</code> from the response's <code>data</code> array. A catalog listing alone does not install a model. Configured profiles can appear as separate IDs when their base model is installed. Keep the provider name, capitalization, and any profile suffix exactly as returned.</p>
          <p><strong>Discovery confirms availability, not inference permission or capability.</strong> A listed model might not support chat, and a token that lists models might not have the chat grant. Models need not be in memory to appear in the list. The first request can take longer while Kronk loads the model. Check <strong>System → Running</strong> in the BUI to see which models are resident.</p>
          <h4 id="1413-host-and-container-networking">14.1.3 Host and Container Networking</h4>
          <p>Choose the address from the perspective of the process sending requests. For a web application, that can be its server rather than your browser.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Client location</th>
                <th>Kronk location</th>
                <th>Example API base URL</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Native application</td>
                <td>Same host</td>
                <td><code>http://localhost:11435/v1</code></td>
              </tr>
              <tr>
                <td>Container</td>
                <td>Native host with a reachable listener</td>
                <td><code>http://host.docker.internal:11435/v1</code></td>
              </tr>
              <tr>
                <td>Container</td>
                <td>Service named <code>kronk</code> on the same Docker network</td>
                <td><code>http://kronk:11435/v1</code></td>
              </tr>
              <tr>
                <td>Remote machine</td>
                <td>Behind an HTTPS reverse proxy</td>
                <td><code>https://kronk.example.com/v1</code></td>
              </tr>
            </tbody>
          </table>
          <p>Inside a container, <code>localhost</code> refers to that container. Resolving <code>host.docker.internal</code> does not guarantee access to a server listening only on <code>127.0.0.1</code>, especially on Linux. Use a private shared network or a listener reachable only by intended clients. Before allowing remote access, review <a href="https://www.kronkai.com/manual#chapter-8-model-server">Chapter 8</a> and <a href="https://www.kronkai.com/manual#129-production-hardening">Chapter 12 §12.9</a>.</p>
          <h3 id="142-opencode">14.2 OpenCode</h3>
          <h4 id="1421-choosing-a-launch-mode">14.2.1 Choosing a Launch Mode</h4>
          <p>Use <code>kronk launch opencode</code> to try one model without replacing your OpenCode settings. Install the repository's OpenCode v2 bundle to work in your own project with reusable settings. Both workflows need a running Kronk server and installed models.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Behavior</th>
                <th>Isolated launch</th>
                <th>Persistent bundle</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Kronk source checkout</td>
                <td>Unnecessary</td>
                <td>Required for the Make target</td>
              </tr>
              <tr>
                <td>Workspace</td>
                <td>Temporary directory</td>
                <td>Your working directory</td>
              </tr>
              <tr>
                <td>OpenCode settings</td>
                <td>Temporary, independent of existing user and project settings</td>
                <td>Installed user settings and applicable project settings</td>
              </tr>
              <tr>
                <td>Kronk models</td>
                <td>Only the requested model</td>
                <td>Models registered in the provider configuration</td>
              </tr>
              <tr>
                <td>Conversation titles</td>
                <td>Selected model</td>
                <td>Separately configured title model</td>
              </tr>
              <tr>
                <td>Session data</td>
                <td>Removed on normal exit</td>
                <td>Managed by OpenCode</td>
              </tr>
              <tr>
                <td>Kronk MCP</td>
                <td>Not connected</td>
                <td>Configured by default</td>
              </tr>
              <tr>
                <td>Local gopls MCP</td>
                <td>Configured</td>
                <td>Configured</td>
              </tr>
              <tr>
                <td>Inference credential</td>
                <td><code>KRONK_TOKEN</code> when set</td>
                <td>Provider credential</td>
              </tr>
            </tbody>
          </table>
          <p><strong>Temporary settings do not provide a security sandbox.</strong> OpenCode can still use tools and access resources permitted to it. Save any work you want to keep outside the temporary workspace before exiting.</p>
          <h4 id="1422-launching-an-isolated-session">14.2.2 Launching an Isolated Session</h4>
          <p>In the first terminal, install a coding model and start Kronk in the foreground:</p>
          <pre className="code-block"><code className="language-shell">{`kronk model pull mradermacher/Qwopus3.5-4B-Coder.Q8_0 --local
kronk server start`}</code></pre>
          <p>Leave that terminal running. In a second terminal, verify that the exact ID appears in <a href="#1412-model-discovery-and-selection">model discovery</a>, then launch:</p>
          <pre className="code-block"><code className="language-shell">{`kronk launch opencode mradermacher/Qwopus3.5-4B-Coder.Q8_0`}</code></pre>
          <p>The launcher checks the server and model before opening OpenCode. It does not start the server, download missing models, or resolve a short name that is absent from the list. Do not prepend <code>kronk/</code> to the discovered ID. For protected inference, export <code>KRONK_TOKEN</code> in the launch terminal first.</p>
          <p>The default launch address is <code>localhost:11435</code>. Unlike an OpenAI base URL, <code>--host</code> requires an explicit port and accepts no API path. Without a scheme it uses HTTP. For an HTTPS proxy listening on port 443, use:</p>
          <pre className="code-block"><code className="language-shell">{`kronk launch opencode mradermacher/Qwopus3.5-4B-Coder.Q8_0 \\
  --host https://kronk.example.com:443`}</code></pre>
          <p>Kronk prints the temporary location. In an interactive terminal, press Enter when prompted. The screen can briefly appear blank while OpenCode starts. Arguments after <code>--</code> go to OpenCode, for example:</p>
          <pre className="code-block"><code className="language-shell">{`kronk launch opencode mradermacher/Qwopus3.5-4B-Coder.Q8_0 -- --help`}</code></pre>
          <p>On normal exit Kronk removes the temporary environment. The server and its installed models remain available to other clients.</p>
          <h4 id="1423-installing-and-removing-opencode">14.2.3 Installing and Removing OpenCode</h4>
          <p>If OpenCode is missing, an interactive launch shows the installation command and asks for confirmation. A noninteractive launch reports the required steps instead. To install manually on macOS or Linux, use curl and Bash:</p>
          <pre className="code-block"><code className="language-shell">{`curl -fsSL https://opencode.ai/install | bash`}</code></pre>
          <p>On Windows, use npm:</p>
          <pre className="code-block"><code className="language-shell">{`npm install -g opencode-ai@latest`}</code></pre>
          <p>Verify installation with <code>opencode --version</code>. See the <a href="https://opencode.ai/download">OpenCode download page</a> for alternatives. To uninstall OpenCode itself, review the proposed removals and confirm only if you want to proceed:</p>
          <pre className="code-block"><code className="language-shell">{`kronk launch opencode uninstall`}</code></pre>
          <p>You do not need to uninstall OpenCode to clean up a temporary session.</p>
          <h4 id="1424-installing-the-persistent-configuration">14.2.4 Installing the Persistent Configuration</h4>
          <p><strong>Back up your existing OpenCode configuration first.</strong> Every run replaces <code>opencode.jsonc</code>, <code>tui.jsonc</code>, <code>auth.json</code>, <code>AGENTS.md</code>, and the entire <code>skills/</code> directory under <code>~/.config/opencode/</code>. This includes any credentials and customizations you saved there. To preserve an existing setup, merge the desired settings manually instead.</p>
          <p>From a Kronk source checkout, install the bundle with:</p>
          <pre className="code-block"><code className="language-shell">{`make agents-default-opencode`}</code></pre>
          <p>The bundle sets the Kronk provider URL to <code>http://127.0.0.1:11435/v1</code> and includes model registrations, agent instructions, terminal preferences, MCP connections, and the <code>kronk-mcp</code> and <code>use-modern-go</code> skills. It does not install OpenCode, <code>gopls</code>, or the models. Install <code>gopls</code> separately if you use the configured Go tools.</p>
          <p>Check both model roles before running <code>opencode</code> in your project:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Role</th>
                <th>Shipped OpenCode selection</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Coding (<code>model</code>)</td>
                <td><code>kronk/unsloth/Qwen4-35B-A3B-UD-Q8_K_XL/AGENT</code></td>
              </tr>
              <tr>
                <td>Conversation titles (<code>agents.title.model</code>)</td>
                <td><code>kronk/ornith-ai/Ornith-1.5-9B-Q4_K_M/AGENT</code></td>
              </tr>
            </tbody>
          </table>
          <p>If only the coding model is available, chat can work while title generation fails. You can point both roles at the same model as shown below.</p>
          <h4 id="1425-configuring-and-changing-models">14.2.5 Configuring and Changing Models</h4>
          <p><code>/AGENT</code> is a profile name used by the bundle. OpenCode can also use a discovered base model directly. A profile reuses the base model's files with different server settings.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Where the name appears</th>
                <th>Example</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Installed base model</td>
                <td><code>mradermacher/Qwopus3.5-4B-Coder.Q8_0</code></td>
              </tr>
              <tr>
                <td>Kronk profile and OpenCode provider model ID</td>
                <td><code>mradermacher/Qwopus3.5-4B-Coder.Q8_0/AGENT</code></td>
              </tr>
              <tr>
                <td>OpenCode selection including the provider prefix</td>
                <td><code>kronk/mradermacher/Qwopus3.5-4B-Coder.Q8_0/AGENT</code></td>
              </tr>
            </tbody>
          </table>
          <p>To use this profile, install the base model from §14.2.2. Merge the entry under <code>models</code> in the server's active configuration file. The default is <code>~/.kronk/models/model_config.yaml</code>. The development target <code>make kronk-server</code> uses <code>zarf/kms/model_config.yaml</code>, which already includes this profile.</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
models:
  mradermacher/Qwopus3.5-4B-Coder.Q8_0/AGENT:
    context-window: 65536
    sampling-parameters:
      max_tokens: 8192
      temperature: 1
      top_k: 20
      top_p: 0.95`}</code></pre>
          <p>Restart Kronk after editing the file. Confirm the profile appears in <code>GET /v1/models</code>. In <code>~/.config/opencode/opencode.jsonc</code>, merge these settings into the existing OpenCode v2 configuration. Keep the other models, permissions, MCP servers, and preferences you want to use.</p>
          <pre className="code-block"><code className="language-json">{`{
  "model": "kronk/mradermacher/Qwopus3.5-4B-Coder.Q8_0/AGENT",
  "providers": {
    "kronk": {
      "package": "@opencode/ai/providers/openai-compatible",
      "name": "Kronk (local)",
      "settings": { "baseURL": "http://127.0.0.1:11435/v1" },
      "models": {
        "mradermacher/Qwopus3.5-4B-Coder.Q8_0/AGENT": {
          "name": "Qwopus3.5 4B-Coder Q8_0",
          "capabilities": {
            "tools": true,
            "input": ["text", "image"],
            "output": ["text"]
          },
          "limit": { "context": 65536, "output": 8192 }
        }
      }
    }
  },
  "agents": {
    "title": {
      "model": "kronk/mradermacher/Qwopus3.5-4B-Coder.Q8_0/AGENT",
      "disabled": false
    }
  }
}`}</code></pre>
          <p>For another model, use its discovered ID under <code>providers.kronk.models</code>, match its capabilities and limits, then select it with the <code>kronk/</code> prefix. Restart OpenCode to use the edited configuration.</p>
          <p>Client limits do not expand the server context. In this example, reserving 8,192 tokens for output leaves at most 57,344 for the formatted input, including tools, prior messages, and tool results. Larger contexts and more concurrent sequences can require more memory. See <a href="https://www.kronkai.com/manual#chapter-3-model-configuration">Chapter 3</a> and <a href="https://www.kronkai.com/manual#chapter-4-batch-processing">Chapter 4</a>.</p>
          <h4 id="1426-authentication-and-mcp-services">14.2.6 Authentication and MCP Services</h4>
          <p>The bundle's <code>~/.config/opencode/auth.json</code> uses <code>kronk</code> as a placeholder API key. For protected inference, replace the <code>key</code> under <code>kronk</code> with a user token that permits the operations OpenCode calls. Protect that file and keep credentials out of source control.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Connection</th>
                <th>Default destination</th>
                <th>Access requirement</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Inference</td>
                <td><code>http://127.0.0.1:11435/v1</code></td>
                <td>Application token when inference is protected</td>
              </tr>
              <tr>
                <td>Kronk MCP</td>
                <td><code>http://localhost:9000/mcp</code></td>
                <td>Separate admin bearer token when MCP authentication is enabled</td>
              </tr>
              <tr>
                <td>gopls MCP</td>
                <td>Local <code>gopls mcp</code> command</td>
                <td>The executable must be available to OpenCode</td>
              </tr>
            </tbody>
          </table>
          <p>Changing <code>providers.kronk.settings.baseURL</code> does not change the MCP address. Configure MCP separately under <code>mcp.servers</code> in the persistent bundle. An inference grant does not authorize protected MCP calls. If you do not want to give the client admin access, leave protected Kronk MCP disconnected. The <code>web_search</code> tool also needs a Brave Search API key on the MCP server. See <a href="https://www.kronkai.com/manual#chapter-16-mcp-service">Chapter 16</a>.</p>
          <h3 id="143-open-webui">14.3 Open WebUI</h3>
          <p>Open WebUI manages its own users, settings, and conversations. Kronk handles model discovery and inference. Open WebUI history is independent of Kronk's browser history and server-side message caching.</p>
          <h4 id="1431-connecting-to-a-native-server">14.3.1 Connecting to a Native Server</h4>
          <p>When both applications run directly on the same host, configure an OpenAI connection in Open WebUI with URL <code>http://localhost:11435/v1</code> and the API key from <a href="#1411-api-address-and-credentials">§14.1.1</a>. Select a discovered chat model and send a short message. If discovery works but chat fails, check the <code>chat-completions</code> grant and the model's capabilities.</p>
          <h4 id="1432-running-open-webui-in-docker">14.3.2 Running Open WebUI in Docker</h4>
          <p>The repository's <code>openwebui</code> service is intended for local use. It disables Open WebUI login, enables offline mode, and stores application data under <code>zarf/docker/openwebui/</code>. Anyone who can access this interface can use its configured inference connection. Keep it on a trusted machine. Kronk's own authentication policy still applies.</p>
          <p><strong>The supplied port mapping does not match the pinned image.</strong> <code>make owu-up</code> publishes host port <code>8081</code> to container port <code>11435</code>, but Open WebUI v0.11.1 listens on <code>8080</code>. Port <code>11435</code> is Kronk's API port. Use the one-off command below instead of <code>make owu-up</code> to publish the correct port on loopback without editing the Compose file.</p>
          <p>From the repository root, pull the image first. The service does not automatically pull a missing image:</p>
          <pre className="code-block"><code className="language-shell">{`docker pull ghcr.io/open-webui/open-webui:v0.11.1`}</code></pre>
          <p>For native Kronk, the container uses <code>http://host.docker.internal:11435/v1</code> by default. Check <a href="#1413-host-and-container-networking">host reachability</a> first. For containerized Kronk, set the address in §14.3.3 before continuing. Use an application token for protected inference. For public inference, leave <code>KRONK_TOKEN</code> unset so the example uses a placeholder.</p>
          <pre className="code-block"><code className="language-shell">{`OPENAI_API_KEY="\${KRONK_TOKEN:-kronk}" docker compose -f zarf/docker/compose.yaml \\
  run --rm --publish 127.0.0.1:8081:8080 --env OPENAI_API_KEY openwebui`}</code></pre>
          <p>Leave the command running. Open <code>http://localhost:8081/</code> or run <code>make owu-browse</code> in another terminal. Stop the foreground container with Ctrl+C. Removing this container leaves the mounted application data in place. <code>make owu-down</code> applies to the regular <code>make owu-up</code> workflow.</p>
          <h4 id="1433-connecting-to-a-containerized-server">14.3.3 Connecting to a Containerized Server</h4>
          <p>If Kronk runs in the repository's <a href="https://www.kronkai.com/manual#23-container-quick-start">container setup</a>, both services use the <code>kronk-net</code> network. In the terminal that will start Open WebUI, set the service address before running the command in §14.3.2:</p>
          <pre className="code-block"><code className="language-shell">{`export KRONK_OWU_API_URL=http://kronk:11435/v1`}</code></pre>
          <p>The browser still connects to <code>http://localhost:8081/</code>. Only the address Open WebUI uses to reach Kronk changes. To return to the native host default, stop Open WebUI, run <code>unset KRONK_OWU_API_URL</code>, and start it again.</p>
          <h3 id="144-python-openai-sdk">14.4 Python OpenAI SDK</h3>
          <p>Install the <a href="https://github.com/openai/openai-python">OpenAI Python SDK</a>:</p>
          <pre className="code-block"><code className="language-shell">{`pip install openai`}</code></pre>
          <p>Use the <a href="#141-connection-settings">connection settings</a> for the SDK's base URL, API key, and model. Choose Chat Completions for the examples in this chapter. <code>KRONK_TOKEN</code> is the shell variable used here; supply its value to the client as the API key rather than assuming the SDK reads it automatically.</p>
          <p>Without streaming, the client receives one completed response. With streaming, it receives incremental results. Visible text, reasoning, tool calls, and optional usage totals can arrive separately. A chunk with no visible text does not necessarily mean the answer has finished. Check for errors even after the stream starts.</p>
          <p>For tool calls, the application decides whether to execute the requested tool and sends the result back with the conversation. See <a href="https://www.kronkai.com/manual#93-chat-completions-and-tool-calls">Chapter 9 §9.3</a> for the message and response formats.</p>
          <h3 id="145-curl-and-other-http-clients">14.5 curl and Other HTTP Clients</h3>
          <p>First <a href="#1412-model-discovery-and-selection">list the available models</a>. Replace <code>&lt;chat-model-id&gt;</code> in both requests with the same discovered chat model ID. These examples use a placeholder key if <code>KRONK_TOKEN</code> is unset. For public inference you can also omit the authorization header.</p>
          <h4 id="request-one-completed-answer">Request one completed answer</h4>
          <pre className="code-block"><code className="language-shell">{`curl --fail-with-body http://localhost:11435/v1/chat/completions \\
  -H "Authorization: Bearer \${KRONK_TOKEN:-kronk}" \\
  -H 'Content-Type: application/json' \\
  -d '{
    "model": "<chat-model-id>",
    "messages": [{"role": "user", "content": "Hello"}],
    "stream": false
  }'`}</code></pre>
          <p>Expect one JSON response. Read the answer from <code>choices[0].message.content</code> and check <code>choices[0].finish_reason</code> for a normal stop, an output limit, or a tool call.</p>
          <h4 id="receive-the-answer-incrementally">Receive the answer incrementally</h4>
          <pre className="code-block"><code className="language-shell">{`curl --fail-with-body -N http://localhost:11435/v1/chat/completions \\
  -H "Authorization: Bearer \${KRONK_TOKEN:-kronk}" \\
  -H 'Content-Type: application/json' \\
  -d '{
    "model": "<chat-model-id>",
    "messages": [{"role": "user", "content": "Hello"}],
    "stream": true
  }'`}</code></pre>
          <p><code>-N</code> disables curl's output buffering. Expect Server-Sent Events with <code>data:</code> lines. Visible answer fragments appear in <code>choices[0].delta.content</code>. If you request usage with <code>stream_options.include_usage</code>, the final usage chunk has an empty <code>choices</code> array.</p>
          <p><code>data: [DONE]</code> marks the end of a Chat Completions stream. An error can precede it, so check for error records as well as the finish reason. <code>--fail-with-body</code> reports HTTP failures but does not detect errors inside a stream that started successfully.</p>
          <h3 id="146-langchain">14.6 LangChain</h3>
          <p>Install the <a href="https://docs.langchain.com/oss/python/integrations/chat/openai">LangChain OpenAI integration</a>:</p>
          <pre className="code-block"><code className="language-shell">{`pip install langchain-openai`}</code></pre>
          <p>Select an OpenAI-compatible chat integration. Set the Kronk <code>/v1</code> base URL, application API key, and discovered chat model ID. Ensure the operation the integration selects matches the token's grants. Chat Completions and Responses use separate grants in <code>full-protected</code> mode.</p>
          <p>Choose how your application receives the answer. A client can receive a stream from Kronk, assemble it, and display only the completed message. To show text as it arrives, consume incremental results in the application. Keep the conversation history your workload needs and enable tools only when both the client and the model support them.</p>
          <h3 id="147-client-and-model-compatibility">14.7 Client and Model Compatibility</h3>
          <p>An OpenAI-compatible connection does not guarantee every platform feature. Check the <a href="https://www.kronkai.com/manual#92-endpoint-overview">supported endpoints</a> and the capabilities of the selected model.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Feature</th>
                <th>Requirements</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Text chat</td>
                <td>A chat-capable model and an endpoint the client supports</td>
              </tr>
              <tr>
                <td>Streaming</td>
                <td>A streaming endpoint and a client that consumes events. If you use a proxy, it must forward events promptly.</td>
              </tr>
              <tr>
                <td>Tool calling</td>
                <td>A compatible model and request format, plus a client that handles tool calls and results</td>
              </tr>
              <tr>
                <td>Reasoning display</td>
                <td>A model that returns reasoning and a client that displays it separately from answer text</td>
              </tr>
              <tr>
                <td>Image or audio input</td>
                <td>A compatible model and projector, plus the correct <a href="https://www.kronkai.com/manual#112-supported-inputs">media format</a> for the endpoint</td>
              </tr>
              <tr>
                <td>Structured output</td>
                <td>A supported request format and compatible generation constraints. See <a href="https://www.kronkai.com/manual#chapter-10-request-parameters">Chapter 10</a>.</td>
              </tr>
              <tr>
                <td>Embeddings</td>
                <td>An embedding model and access to the embeddings endpoint</td>
              </tr>
              <tr>
                <td>Context size</td>
                <td>The server's effective context window and any smaller limits the client imposes</td>
              </tr>
            </tbody>
          </table>
          <p>For Chat Completions, send the required conversation on every turn, including prior assistant replies, tool calls, results, and media. Kronk enables Incremental Message Caching by default for ordinary generation models. Reusing a matching prefix can shorten the wait for the next answer, but the cache cannot supply omitted history. See <a href="https://www.kronkai.com/manual#chapter-5-message-caching">Chapter 5</a>.</p>
          <h3 id="148-connection-troubleshooting">14.8 Connection Troubleshooting</h3>
          <p>Test discovery and a direct chat request from the same network as the client. If both work, compare the client's URL, credential, model ID, and operation with the successful requests. If only streaming fails, compare the two examples in <a href="#145-curl-and-other-http-clients">§14.5</a>.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Symptom</th>
                <th>What to check</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Connection refused</td>
                <td>Verify the server is running and listening on an address and port reachable by the client.</td>
              </tr>
              <tr>
                <td>No models listed</td>
                <td>Check <code>/v1/models</code>, the credential, and whether models are installed rather than only listed in the catalog.</td>
              </tr>
              <tr>
                <td>Model not found or OpenCode launch rejected</td>
                <td>Copy the exact discovered ID, including the profile suffix. Use the <code>kronk/</code> prefix only for OpenCode provider selection.</td>
              </tr>
              <tr>
                <td>OpenCode chat works but titles fail</td>
                <td>Check <code>agents.title.model</code> against the registered and installed models.</td>
              </tr>
              <tr>
                <td>OpenCode tools missing</td>
                <td>Check the launch mode, MCP address, separate MCP credentials, and local <code>gopls</code> installation.</td>
              </tr>
              <tr>
                <td>Open WebUI does not open</td>
                <td>Check the host publication to container port <code>8080</code> in <a href="#1432-running-open-webui-in-docker">§14.3.2</a>.</td>
              </tr>
              <tr>
                <td>Open WebUI opens but cannot reach Kronk</td>
                <td>Check the API URL from inside the container, host listener, and shared Docker network.</td>
              </tr>
              <tr>
                <td><code>401 Unauthorized</code></td>
                <td>Check for a missing, expired, or invalid token. A placeholder cannot authorize protected requests.</td>
              </tr>
              <tr>
                <td><code>403 Forbidden</code></td>
                <td>Check the grant for the actual endpoint or whether the operation requires admin privileges.</td>
              </tr>
              <tr>
                <td><code>429 Too Many Requests</code></td>
                <td>Check the response for an exhausted quota or server capacity limit before retrying.</td>
              </tr>
              <tr>
                <td>Slow first request</td>
                <td>Check whether the model is loading and whether the server has available resources.</td>
              </tr>
              <tr>
                <td>All text appears at once</td>
                <td>Check client consumption and proxy buffering. Compare direct streaming with <code>curl -N</code>.</td>
              </tr>
              <tr>
                <td>Reasoning but little visible text</td>
                <td>Check the client's reasoning display and whether the output budget was exhausted before the answer.</td>
              </tr>
              <tr>
                <td>Context overflow</td>
                <td>Reduce history, tool results, or requested output. Compare client limits with the active server configuration.</td>
              </tr>
            </tbody>
          </table>
          <hr />
          <p>Next: <a href="https://www.kronkai.com/manual#chapter-15-observability">Chapter 15: Observability</a></p>
          <h2 id="chapter-15-observability">Chapter 15: Observability</h2>
          <p>Start with the question you need to answer. A healthy API can still reject a model load, and a fast model can still leave a client waiting in a queue.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Question</th>
                <th>Start with</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Is the API responding?</td>
                <td>Liveness and readiness on the API port</td>
              </tr>
              <tr>
                <td>Can this model serve my workload?</td>
                <td>A representative inference request</td>
              </tr>
              <tr>
                <td>How often does the problem occur?</td>
                <td>Prometheus rates and latency distributions by model</td>
              </tr>
              <tr>
                <td>Where did one request spend its time?</td>
                <td>A sampled trace in Tempo</td>
              </tr>
              <tr>
                <td>Why did the request fail?</td>
                <td>Server logs for the same time and trace ID</td>
              </tr>
              <tr>
                <td>What is consuming CPU or Go heap space?</td>
                <td>A short profile during the workload</td>
              </tr>
            </tbody>
          </table>
          <pre className="code-block"><code className="language-text">{`Kronk
├── API port 11435 ───── health checks
├── Debug port 11445 ─── metrics, profiles and live runtime charts
├── OTLP export ──────── sampled traces to a collector
└── Standard output ──── structured server logs`}</code></pre>
          <h3 id="151-debug-and-health-endpoints">15.1 Debug and Health Endpoints</h3>
          <h4 id="1511-check-the-api">15.1.1 Check the API</h4>
          <p>The API listens on <code>127.0.0.1:11435</code> by default. Both health checks remain public even with <code>full-protected</code> enabled. Use <code>-i</code> to see the status when the response has no body.</p>
          <pre className="code-block"><code className="language-shell">{`curl -i http://127.0.0.1:11435/v1/liveness
curl -i http://127.0.0.1:11435/v1/readiness`}</code></pre>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Route</th>
                <th>Successful response</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>/v1/liveness</code></td>
                <td><code>200 OK</code> with JSON containing <code>status: up</code>, <code>build</code>, <code>host</code>, <code>GOMAXPROCS</code>, and <code>os</code>. The running binary may also report <code>vcs_revision</code> and <code>vcs_time</code>.</td>
              </tr>
              <tr>
                <td><code>/v1/readiness</code></td>
                <td><code>204 No Content</code> with an empty body. Configure the probe to accept this status.</td>
              </tr>
            </tbody>
          </table>
          <p>Neither check loads a model or tests inference. To investigate further, run these checks against the same server, supplying credentials where required:</p>
          <pre className="code-block"><code className="language-shell">{`kronk model list
kronk model ps
curl -sS http://127.0.0.1:11435/v1/pool/budget`}</code></pre>
          <p>The first command lists installed models. The second lists loaded models and can be empty before the first request. The budget shows what memory Kronk can reserve. Finally, <a href="https://www.kronkai.com/manual#27-verify-the-installation">send a representative request</a> with the model and input type your client uses. This tests the libraries, device and available memory for that workload.</p>
          <h4 id="1512-restrict-the-debug-server">15.1.2 Restrict the Debug Server</h4>
          <p><strong>The debug server has no authentication.</strong> API protection settings do not cover it. Anyone who can reach it can inspect process arguments, collect profiles and read metrics. Keep the default <code>127.0.0.1:11445</code> unless a remote collector needs access. Restrict that access to trusted hosts.</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --debug-host 127.0.0.1:11445`}</code></pre>
          <p>The equivalent settings are <code>KRONK_WEB_DEBUG_HOST=127.0.0.1:11445</code> or <code>kms.web.debug-host</code> in YAML. Check Docker port mappings separately.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Debug path</th>
                <th>What it shows</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>/metrics</code></td>
                <td>Prometheus measurements and descriptions</td>
              </tr>
              <tr>
                <td><code>/debug/pprof/</code></td>
                <td>Available profiles</td>
              </tr>
              <tr>
                <td><code>/debug/pprof/cmdline</code></td>
                <td>Process command line</td>
              </tr>
              <tr>
                <td><code>/debug/pprof/profile</code></td>
                <td>CPU samples over an interval</td>
              </tr>
              <tr>
                <td><code>/debug/pprof/heap</code></td>
                <td>Go heap memory</td>
              </tr>
              <tr>
                <td><code>/debug/pprof/goroutine</code></td>
                <td>Goroutine stacks</td>
              </tr>
              <tr>
                <td><code>/debug/pprof/trace</code></td>
                <td>Go runtime activity over an interval</td>
              </tr>
              <tr>
                <td><code>/debug/statsviz</code></td>
                <td>Live runtime charts</td>
              </tr>
            </tbody>
          </table>
          <h3 id="152-prometheus-metrics">15.2 Prometheus Metrics</h3>
          <h4 id="1521-collecting-metrics">15.2.1 Collecting Metrics</h4>
          <p>Read the running server's metric names, labels, <code>HELP</code> descriptions and <code>TYPE</code> declarations before writing an alert:</p>
          <pre className="code-block"><code className="language-shell">{`curl -sS http://127.0.0.1:11445/metrics`}</code></pre>
          <p>For a standalone Prometheus on the same host, add this job to the scrape configuration in <code>prometheus.yml</code>:</p>
          <pre className="code-block"><code className="language-yaml">{`scrape_configs:
  - job_name: kronk
    scrape_interval: 15s
    static_configs:
      - targets: ["127.0.0.1:11445"]`}</code></pre>
          <p>Prometheus stores the samples it collects. A series can be absent until a model loads or an operation occurs. Check target health before interpreting missing data as zero.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Type</th>
                <th>How to read it</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Counter</td>
                <td>A running total that can reset on restart. Use <code>rate()</code> for events per second or <code>increase()</code> for events over an interval.</td>
              </tr>
              <tr>
                <td>Gauge</td>
                <td>A value at scrape time, such as loaded models or reserved bytes. Short spikes can fall between scrapes.</td>
              </tr>
              <tr>
                <td>Histogram</td>
                <td><code>_count</code> counts observations, <code>_sum</code> totals their values, and <code>_bucket</code> counts observations up to each <code>le</code> boundary. Use the buckets to estimate percentiles.</td>
              </tr>
            </tbody>
          </table>
          <p>The endpoint also exposes <code>go_*</code> runtime and <code>process_*</code> process metrics. Most Kronk model metrics use <code>model_id</code>. For <code>gen_ai_*</code>, use <code>gen_ai_request_model</code>, <code>gen_ai_provider_name="kronk"</code> and <code>gen_ai_operation_name</code> (<code>chat</code>, <code>embeddings</code> or <code>rerank</code>).</p>
          <h4 id="1522-requests-errors-and-cancellations">15.2.2 Requests, Errors, and Cancellations</h4>
          <p>HTTP measurements (<code>requests</code>, <code>errors</code>, <code>panics</code>) cover API activity. <code>goroutines</code> measures concurrency in the Go runtime. Use <code>chat_requests_total</code> and <code>chat_errors_total</code> for chat activity and break errors down by <code>class</code>. An HTTP request can fail before inference starts, so the totals can differ.</p>
          <p>The <code>gen_ai_server_request_duration_seconds</code> histogram includes successful, failed and cancelled operations. Its <code>error_type</code> is empty on success. Separate cancellations such as <code>context-cancelled</code> or <code>cancel</code> from other failures before attributing a rise in errors to the model. The <code>runtime</code> label is <code>batch</code> for chat and <code>batchseq</code> for embedding and reranking. Historical metrics may also contain <code>context_pool</code>.</p>
          <h4 id="1523-latency">15.2.3 Latency</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Metric</th>
                <th>What it measures in seconds</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>model_load_seconds</code>, <code>model_load_proj_seconds</code></td>
                <td>Model and media projector loading</td>
              </tr>
              <tr>
                <td><code>chat_queue_wait_seconds</code></td>
                <td>Time chat requests wait in the queue</td>
              </tr>
              <tr>
                <td><code>model_prompt_creation_seconds</code></td>
                <td>Prompt preparation</td>
              </tr>
              <tr>
                <td><code>model_prefill_seconds</code></td>
                <td>Processing the prompt before generation</td>
              </tr>
              <tr>
                <td><code>model_prefill_ttft_seconds</code></td>
                <td>Time from the start of prefill to the first token</td>
              </tr>
              <tr>
                <td><code>gen_ai_server_time_to_first_token_seconds</code></td>
                <td>Server time to first token (TTFT) for successful chats</td>
              </tr>
              <tr>
                <td><code>gen_ai_server_time_per_output_token_seconds</code></td>
                <td>Average time per output token (TPOT) after the first token for each successful chat with at least two output tokens</td>
              </tr>
            </tbody>
          </table>
          <p>Kronk reports TTFT when a chat completes, using the time the first token was generated. A stream still in progress won't appear yet. Failed and cancelled chats contribute to request duration but neither TTFT nor TPOT. Check those outcomes alongside latency, especially when clients time out.</p>
          <p><strong>First token and first visible text can differ.</strong> Compare queue wait and prompt preparation with prefill timing. Check for a cold model load separately. Reasoning can precede visible text, and a proxy or a non-streaming client can delay delivery. Measure the client's wait at the client. The server's TTFT histogram has finite buckets through 120 seconds, so it cannot distinguish longer tail latencies precisely.</p>
          <h4 id="1524-token-usage-and-throughput">15.2.4 Token Usage and Throughput</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Counter</th>
                <th>What counts</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>gen_ai_client_inference_usage_input_tokens_total</code></td>
                <td>Input including cached tokens and, where applicable, media tokens. <code>gen_ai_token_modality</code> is <code>unknown</code> even for text-only requests.</td>
              </tr>
              <tr>
                <td><code>gen_ai_client_inference_usage_output_tokens_total</code></td>
                <td>Generated text including reasoning. The modality is <code>text</code>.</td>
              </tr>
              <tr>
                <td><code>gen_ai_client_inference_usage_reasoning_output_tokens_total</code></td>
                <td>Reasoning tokens already included in output. This counter has no modality label.</td>
              </tr>
            </tbody>
          </table>
          <p>For 1,000 input tokens, 200 visible tokens and 300 reasoning tokens, output is 500 tokens and total usage is <strong>1,500 tokens</strong>. Adding reasoning again would double-count it. Cached input counts toward usage even when the model skips processing that prefix.</p>
          <p>Chat counters include only successful completions. Embedding and reranking contribute positive input counts when available, even on errors. Filter by operation when comparing input and output for chat alone.</p>
          <p>Output tokens per second across all completions measure <strong>aggregate throughput</strong>. Concurrent requests can raise throughput while each user sees slower generation. For individual decode speed, compare TPOT instead. The reciprocal of mean TPOT gives the harmonic mean of request speeds: for two requests at 10 and 100 tokens per second, that is about 18.2, rather than the arithmetic mean of 55.</p>
          <h4 id="1525-model-pool-and-memory-budgets">15.2.5 Model Pool and Memory Budgets</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Question</th>
                <th>Metrics</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Is the pool near its entry limit?</td>
                <td><code>pool_items_in_pool</code>, <code>pool_max_items_in_pool</code></td>
              </tr>
              <tr>
                <td>Are models busy or loading?</td>
                <td><code>pool_active_streams</code>, <code>pool_inflight_loads</code></td>
              </tr>
              <tr>
                <td>How often does Kronk acquire or evict models?</td>
                <td><code>pool_acquire_total</code>, <code>pool_evictions_total</code></td>
              </tr>
              <tr>
                <td>How much memory does Kronk estimate for a model and a slot?</td>
                <td><code>vram_total_bytes</code>, <code>vram_slot_memory_bytes</code></td>
              </tr>
              <tr>
                <td>How much of the budget has Kronk reserved?</td>
                <td><code>resman_ram_used_bytes</code>, <code>resman_device_used_bytes</code>, <code>resman_reservation_bytes</code></td>
              </tr>
              <tr>
                <td>Why couldn't Kronk reserve memory?</td>
                <td><code>resman_reserve_rejections_total</code> grouped by <code>reason</code></td>
              </tr>
            </tbody>
          </table>
          <p>A pool can have free entries and still lack memory for another model. Reservations count against Kronk's <a href="https://www.kronkai.com/manual#84-model-pool-and-resource-budgets">memory budgets</a> across inference runtimes. Compare them with OS and device tools for actual physical usage. Adding estimates to reservations would count the same model twice.</p>
          <h4 id="1526-embedding-and-reranking">15.2.6 Embedding and Reranking</h4>
          <p><code>inference_requests_total</code> and <code>inference_active_requests</code> cover requests after admission. They exclude time waiting for admission and attempts that fail or are cancelled before admission. Filter by <code>runtime</code> and <code>operation</code>. Use <code>operation="embedding"</code> here and <code>gen_ai_operation_name="embeddings"</code> for the GenAI metrics. Both use <code>rerank</code> for reranking.</p>
          <p>For <code>batchseq</code>, compare <code>batchseq_queue_wait_seconds</code> with batch width (<code>batchseq_items</code>) and batch count (<code>batchseq_batches_total</code>). A wider batch can increase throughput while requests wait longer.</p>
          <h4 id="1527-imc-sessions">15.2.7 IMC Sessions</h4>
          <p>The incremental message cache (IMC) gauges identify working entries by <code>model_id</code> and <code>entry</code>. The BUI and Grafana <strong>IMC Sessions</strong> tables show current snapshots. An entry can be reused, so its label does not identify a conversation across time. For model-wide system caches, open <strong>System Caches</strong> on the BUI <strong>IMC Sessions</strong> page.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Metric</th>
                <th>Meaning</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>imc_session_state</code></td>
                <td><code>1</code> for the matching <code>state</code> (<code>active</code>, <code>idle</code> or <code>empty</code>), <code>0</code> for the others.</td>
              </tr>
              <tr>
                <td><code>imc_session_messages</code></td>
                <td>Complete messages retained for reuse.</td>
              </tr>
              <tr>
                <td><code>imc_session_context_tokens</code></td>
                <td>Tokens in the retained context.</td>
              </tr>
              <tr>
                <td><code>imc_session_allocated_tokens</code></td>
                <td>Largest context still covered by the retained allocation, in tokens.</td>
              </tr>
              <tr>
                <td><code>imc_session_latest_request_messages</code></td>
                <td>Messages in the latest completed request for this entry.</td>
              </tr>
              <tr>
                <td><code>imc_session_latest_request_input_tokens</code></td>
                <td>Full input for that request, including the template text that starts generation.</td>
              </tr>
              <tr>
                <td><code>imc_session_latest_request_output_tokens</code></td>
                <td>Generated tokens, including reasoning.</td>
              </tr>
              <tr>
                <td><code>imc_session_latest_request_context_tokens</code></td>
                <td>Latest completed input plus generated output.</td>
              </tr>
              <tr>
                <td><code>imc_session_peak_context_tokens</code></td>
                <td>Largest live context observed for this entry, including generated output.</td>
              </tr>
              <tr>
                <td><code>imc_session_window_tokens</code></td>
                <td>Configured context window.</td>
              </tr>
              <tr>
                <td><code>imc_session_used_percent</code></td>
                <td>Percentage of the window occupied by retained context.</td>
              </tr>
              <tr>
                <td><code>imc_session_peak_used_percent</code></td>
                <td>Percentage of the window reached at peak context.</td>
              </tr>
              <tr>
                <td><code>imc_session_has_media</code></td>
                <td><code>1</code> when the retained context includes media, otherwise <code>0</code>.</td>
              </tr>
              <tr>
                <td><code>imc_session_last_used_timestamp_seconds</code></td>
                <td>Unix time of last use for eviction, or zero if never used.</td>
              </tr>
            </tbody>
          </table>
          <p>Retained context can change while Kronk prepares a new prompt. Latest-request values still describe the previous completion, and peak usage can come from an even earlier request. Use peak usage to assess window pressure and retained context to assess reuse. For cache diagnostics, also check <code>imc_snapshot_skipped_total</code> and <code>imc_pure_hit_stale_session_total</code>.</p>
          <h4 id="1528-promql-examples">15.2.8 PromQL Examples</h4>
          <p>Run each expression separately. These examples assume one scrape per server. If both bundled targets reach the same process, add a filter such as <code>&#123;deployment="container"&#125;</code> to every metric selector before aggregation. For averages, sum the rates of the totals and counts separately so each observation has equal weight.</p>
          <p>Mean TTFT by model in seconds:</p>
          <pre className="code-block"><code className="language-promql">{`sum by (gen_ai_request_model) (rate(gen_ai_server_time_to_first_token_seconds_sum[5m]))
  / sum by (gen_ai_request_model) (rate(gen_ai_server_time_to_first_token_seconds_count[5m]))`}</code></pre>
          <p>Estimated 99th percentile (P99) TTFT by model in seconds:</p>
          <pre className="code-block"><code className="language-promql">{`histogram_quantile(0.99,
  sum by (le, gen_ai_request_model) (rate(gen_ai_server_time_to_first_token_seconds_bucket[5m])))`}</code></pre>
          <p>Chat errors per second by model and class:</p>
          <pre className="code-block"><code className="language-promql">{`sum by (model_id, class) (rate(chat_errors_total[5m]))`}</code></pre>
          <p>P99 chat queue wait by model in seconds:</p>
          <pre className="code-block"><code className="language-promql">{`histogram_quantile(0.99,
  sum by (le, model_id) (rate(chat_queue_wait_seconds_bucket[5m])))`}</code></pre>
          <p>Input tokens per second across operations by model:</p>
          <pre className="code-block"><code className="language-promql">{`sum by (gen_ai_request_model) (rate(gen_ai_client_inference_usage_input_tokens_total[5m]))`}</code></pre>
          <p>Aggregate output tokens per second by model:</p>
          <pre className="code-block"><code className="language-promql">{`sum by (gen_ai_request_model) (rate(gen_ai_client_inference_usage_output_tokens_total[5m]))`}</code></pre>
          <p>Harmonic mean decode speed in tokens per second by model:</p>
          <pre className="code-block"><code className="language-promql">{`sum by (gen_ai_request_model) (rate(gen_ai_server_time_per_output_token_seconds_count[5m]))
  / sum by (gen_ai_request_model) (rate(gen_ai_server_time_per_output_token_seconds_sum[5m]))`}</code></pre>
          <p>Mean sequence-batch width in items by model and operation:</p>
          <pre className="code-block"><code className="language-promql">{`sum by (model_id, operation) (rate(batchseq_items_sum[5m]))
  / sum by (model_id, operation) (rate(batchseq_items_count[5m]))`}</code></pre>
          <p>Pool evictions over five minutes:</p>
          <pre className="code-block"><code className="language-promql">{`increase(pool_evictions_total[5m])`}</code></pre>
          <p>Memory reservation rejections over five minutes by reason:</p>
          <pre className="code-block"><code className="language-promql">{`sum by (reason) (increase(resman_reserve_rejections_total[5m]))`}</code></pre>
          <h3 id="153-bundled-observability-stack">15.3 Bundled Observability Stack</h3>
          <p>The Docker Compose stack in <code>zarf/docker/compose.yaml</code> provides a Kronk dashboard and preconfigured Grafana data sources. It runs separately from the model server.</p>
          <p>Runtime data persists under <code>~/.kronk/docker/</code>, in the <code>grafana</code>, <code>prometheus</code>, <code>tempo</code>, <code>loki</code>, and <code>alloy</code> subdirectories. Startup prepares directory ownership for the containers' users. Configuration and dashboards remain read-only mounts from <code>zarf/docker/</code>. Stopping or removing containers does not delete host data. Existing container data and named volumes are not migrated automatically; back them up and copy required history before switching to these directories.</p>
          <pre className="code-block"><code className="language-text">{`Prometheus :9090 ── scrapes ──▶ Kronk :11445/metrics
Kronk ── OTLP gRPC :4317 ─────▶ Tempo :3200
Docker logs ──▶ Alloy :3102 ──▶ Loki :3101

Grafana :3100 queries Prometheus, Tempo and Loki`}</code></pre>
          <p><strong>Use this stack on a trusted development network.</strong> Grafana grants anonymous Admin access and Compose publishes ports beyond loopback by default. Restrict ports and configure authentication before allowing remote access. Alloy has Docker socket access and can collect logs from other containers. It does not automatically collect standard output from a native Kronk process.</p>
          <h4 id="1531-start-and-verify-the-stack">15.3.1 Start and Verify the Stack</h4>
          <p>From the repository root with Docker Compose running, pull the supporting images once and start the services in the foreground. The image download also includes Open WebUI, which the observability stack does not start.</p>
          <pre className="code-block"><code className="language-shell">{`make install-docker
make grafana-up`}</code></pre>
          <p>In a second terminal, open Grafana:</p>
          <pre className="code-block"><code className="language-shell">{`make grafana-browse`}</code></pre>
          <p>Check <a href="http://localhost:9090/targets">Prometheus targets</a> for an <code>UP</code> target matching your server. Send an inference request, then open the Kronk dashboard in <a href="http://localhost:3100/">Grafana</a>. Prometheus defaults to a 15-second scrape interval but scrapes Kronk every 5 seconds with a 2-second timeout. The stack configures one hour of retention for Prometheus metrics and Tempo traces.</p>
          <h4 id="1532-choose-the-right-target">15.3.2 Choose the Right Target</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Kronk location</th>
                <th>Prometheus target</th>
                <th><code>deployment</code></th>
                <th>Tempo address for Kronk</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Host</td>
                <td><code>host.docker.internal:11445</code></td>
                <td><code>host</code></td>
                <td><code>localhost:4317</code></td>
              </tr>
              <tr>
                <td>Kronk Compose network</td>
                <td><code>kronk:11445</code></td>
                <td><code>container</code></td>
                <td><code>tempo:4317</code></td>
              </tr>
            </tbody>
          </table>
          <p>An unused target normally shows <code>DOWN</code>. For a native server, Docker must resolve <code>host.docker.internal</code> and reach the debug listener. Some runtimes cannot reach host loopback. Use a restricted private interface if necessary.</p>
          <p>The <a href="https://www.kronkai.com/manual#23-container-quick-start">Kronk Compose files</a> share <code>kronk-net</code> with the stack. For example, start the CPU service with trace export from the repository root:</p>
          <pre className="code-block"><code className="language-shell">{`KRONK_TEMPO_HOST=tempo:4317 docker compose -f zarf/docker/kronk/compose.yaml up -d`}</code></pre>
          <p>If the container publishes the debug port on <code>0.0.0.0</code>, both targets may reach that container. Check <code>up&#123;job="kronk"&#125;</code> in Prometheus. The bundled dashboard has no deployment selector. To avoid double-counting, use Grafana Explore with a <code>deployment</code> filter or remove the duplicate scrape target.</p>
          <p>Stop the observability services from the repository root:</p>
          <pre className="code-block"><code className="language-shell">{`make grafana-down`}</code></pre>
          <h3 id="154-opentelemetry-tracing">15.4 OpenTelemetry Tracing</h3>
          <p>Kronk exports sampled traces over <strong>unencrypted OTLP gRPC</strong>. Use a trusted network. A trace can show how one request split its time among preparation, cache processing, queueing, prefill and token generation.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Setting</th>
                <th>Flag</th>
                <th>Environment variable</th>
                <th>Default</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Collector</td>
                <td><code>--tempo-host</code></td>
                <td><code>KRONK_TEMPO_HOST</code></td>
                <td><code>localhost:4317</code></td>
              </tr>
              <tr>
                <td>Service</td>
                <td><code>--tempo-service-name</code></td>
                <td><code>KRONK_TEMPO_SERVICE_NAME</code></td>
                <td><code>kronk</code></td>
              </tr>
              <tr>
                <td>Sampling probability</td>
                <td><code>--tempo-probability</code></td>
                <td><code>KRONK_TEMPO_PROBABILITY</code></td>
                <td><code>0.25</code></td>
              </tr>
            </tbody>
          </table>
          <p>Kronk checks for the collector at startup. If unavailable, the server still accepts requests and checks again every 60 seconds. Tracing starts when a check succeeds. Earlier requests are not exported retroactively.</p>
          <p>For example, sample about 5% of eligible new traces:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --tempo-host localhost:4317 --tempo-probability 0.05`}</code></pre>
          <p>The probability applies to traces that start at Kronk. Use <code>1.0</code> to sample all eligible new traces during a short investigation or <code>0.0</code> to sample none. With an incoming W3C Trace Context parent, Kronk inherits the parent's sampling decision. Liveness and readiness are excluded from sampling.</p>
          <p>In Grafana Explore, select Tempo and search by service name and time range. A <code>trace_id</code> in a log can identify an unsampled request. It does not guarantee that Tempo received or still retains a trace.</p>
          <h3 id="155-profiling-and-runtime-visualization">15.5 Profiling and Runtime Visualization</h3>
          <p>Open <a href="http://localhost:11445/debug/statsviz">Statsviz</a> for live heap, allocation, goroutine, garbage collection and scheduler charts. If a spike recurs, capture a short profile while reproducing it. Profiling and runtime tracing add overhead. Keep captures private, as they can contain sensitive process details.</p>
          <p>With the Go tools installed, run one command at a time for a 30-second CPU sample, a heap profile or a text snapshot of goroutine stacks:</p>
          <pre className="code-block"><code className="language-shell">{`go tool pprof 'http://localhost:11445/debug/pprof/profile?seconds=30'
go tool pprof 'http://localhost:11445/debug/pprof/heap'
curl 'http://localhost:11445/debug/pprof/goroutine?debug=2'`}</code></pre>
          <p>The Go heap excludes native model allocations and GPU memory. Compare it with process and device memory before concluding that a model leaked memory. For an interactive CPU profile, use a free local port:</p>
          <pre className="code-block"><code className="language-shell">{`go tool pprof -http=localhost:8082 \\
  'http://localhost:11445/debug/pprof/profile?seconds=30'`}</code></pre>
          <p>To inspect scheduling and pauses within the process, capture a Go execution trace. This records runtime activity across requests, unlike a distributed trace in Tempo that follows one request across services.</p>
          <pre className="code-block"><code className="language-shell">{`curl -fsS 'http://localhost:11445/debug/pprof/trace?seconds=5' -o kronk.trace
go tool trace kronk.trace`}</code></pre>
          <h3 id="156-logging">15.6 Logging</h3>
          <p>Kronk writes structured JSON server logs to standard output by default. Where you read them depends on how you started the server.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Launch mode</th>
                <th>Where to look</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Foreground</td>
                <td>Terminal running <code>kronk server start</code></td>
              </tr>
              <tr>
                <td>Detached</td>
                <td><code>kronk server logs</code> with the same data root. The default file is <code>~/.kronk/kronk.log</code>.</td>
              </tr>
              <tr>
                <td>Docker container named <code>kronk</code></td>
                <td><code>docker logs -f kronk</code> or Loki when Alloy is collecting the container's logs</td>
              </tr>
              <tr>
                <td>User systemd service</td>
                <td><code>journalctl --user -u kronk -f</code></td>
              </tr>
            </tbody>
          </table>
          <p>Use <code>time</code>, <code>level</code>, <code>service</code>, <code>msg</code> and <code>file</code> to locate an event. Match <code>trace_id</code> across records for the same request. Kronk can use a valid trace ID even without sampling or a fallback correlation ID when no trace ID is available. Search the logs even if Tempo has no matching trace.</p>
          <p>By default, Kronk omits sensitive prompts, responses and detailed model configuration. To include them temporarily on an isolated local server:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --insecure-logging`}</code></pre>
          <p>The environment equivalent is <code>KRONK_INSECURE_LOGGING=true</code>. Keep it off in production and when forwarding logs to shared storage. Restart without the setting after debugging. Removing it does not erase previously collected logs. For llama.cpp diagnostics, <code>KRONK_LLAMA_LOG=1</code> enables separate backend logs.</p>
          <h4 id="reading-model-memory-logs">Reading model memory logs</h4>
          <p>After a language model loads, search for its <code>model_id</code> and compare these records from the same load. They describe memory at load time. They do not track peak usage during inference.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Record</th>
                <th>What to look for</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>model-memory</code></td>
                <td><code>tensor_bytes</code> describes the model weights. Compare <code>estimated_vram_bytes</code> and <code>estimated_slot_bytes</code> with your planned configuration. <code>available_ram_bytes</code> refers to host RAM.</td>
              </tr>
              <tr>
                <td><code>context-memory</code></td>
                <td>Use <code>context</code> to distinguish the target, drafter or individual pool contexts. <code>shared_model</code> indicates shared weights. <code>compute_shareable</code> indicates whether compute buffers can be shared, without confirming actual savings.</td>
              </tr>
              <tr>
                <td><code>device-memory</code></td>
                <td>For each device and context, <code>moe_borrow_bytes</code> and <code>moe_borrow_max_tokens</code> describe the MoE cache borrowing allowance. They do not measure cache hits.</td>
              </tr>
            </tbody>
          </table>
          <p>In <code>model-memory</code>, compare <code>estimated_block_count</code> from the VRAM estimate with <code>placement_layers</code>, the number of weight layers llama.cpp considers for placement. This count includes NextN layers and excludes the output layer and extra passes that reuse weights. It does not tell you how many layers reside on the GPU. A drafter with separate weights reports its own <code>placement_layers</code> in <code>context-memory</code>.</p>
          <p>Available fields vary by model and backend. A missing value does not mean zero. Do not subtract potential savings from the <a href="#1525-model-pool-and-memory-budgets">pool reservation</a>. Use OS and GPU monitoring tools to measure actual usage under load.</p>
          <h3 id="157-diagnosing-performance-and-availability">15.7 Diagnosing Performance and Availability</h3>
          <p>Compare the same model, workload and time interval across signals. Check whether the model was already loaded and how many requests ran concurrently.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Symptom</th>
                <th>What to check next</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Readiness succeeds but inference fails</td>
                <td>Verify the model ID, inspect the memory budget and read the first load error in the logs.</td>
              </tr>
              <tr>
                <td>Only the first request is slow</td>
                <td>Compare model and projector load times with a repeat request. Check evictions if the delay keeps returning.</td>
              </tr>
              <tr>
                <td>First tokens slow down under load</td>
                <td>Compare P99 queue wait with prefill time. If both stay low, inspect a trace and check client buffering and reasoning.</td>
              </tr>
              <tr>
                <td>Throughput rises but each stream slows</td>
                <td>Compare TPOT with active streams. Aggregate throughput can hide slower individual requests.</td>
              </tr>
              <tr>
                <td>TTFT looks good while clients time out</td>
                <td>Check cancellations and failed request durations. Successful chats alone contribute to TTFT.</td>
              </tr>
              <tr>
                <td>Context usage looks lower than expected</td>
                <td>Compare retained, latest completed and peak IMC context for the same entry.</td>
              </tr>
              <tr>
                <td>Grafana shows no data or doubled rates</td>
                <td>Check the active targets, deployment labels and time range. Confirm the operation has occurred.</td>
              </tr>
              <tr>
                <td>Metrics appear but traces or logs are missing</td>
                <td>Check the collector address, sampling and retention. For native servers, read stdout or service logs directly.</td>
              </tr>
            </tbody>
          </table>
          <hr />
          <p>Next: <a href="https://www.kronkai.com/manual#chapter-16-mcp-service">Chapter 16: MCP Service</a></p>
          <h2 id="chapter-16-mcp-service">Chapter 16: MCP Service</h2>
          <p>Kronk includes a <a href="https://modelcontextprotocol.io/">Model Context Protocol (MCP)</a> service that provides <code>web_search</code> through the <a href="https://brave.com/search/api/">Brave Search API</a>.</p>
          <p>MCP clients discover and invoke the tool through Streamable HTTP. The repository includes a ready-to-use OpenCode configuration, described in Chapter 14.</p>
          <h3 id="161-service-modes-and-security">16.1 Service Modes and Security</h3>
          <p>MCP works independently of inference. Web search requires no loaded model.</p>
          <pre className="code-block"><code className="language-text">{`MCP client ── Streamable HTTP ──▶ /mcp (embedded or standalone)
                                  └── web_search ──▶ Brave Search`}</code></pre>
          <p>The service can run in either of these modes:</p>
          <ul>
            <li><strong>Embedded (default):</strong> <code>kronk server start</code> listens on <code>localhost:9000</code> when <code>KRONK_MCP_ENABLED</code> is true and <code>KRONK_MCP_HOST</code> is empty.</li>
            <li><strong>Standalone:</strong> <code>make mcp-server</code> runs the MCP service without the model server. It listens on <code>localhost:9000</code> and starts a debug server on <code>localhost:9010</code> by default.</li>
          </ul>
          <p>The embedded address is fixed. If another service already occupies that address, the model server can fail to start. Disable embedded MCP before starting both services on the same host, or choose a different standalone address.</p>
          <p>Keep MCP and debug endpoints bound to loopback by default. MCP bearer authentication can be enabled as described below, but it does not provide TLS or protect the separate debug endpoint. If remote access is required, also use TLS, firewall the listeners, and keep debug endpoints private.</p>
          <p>A restart invalidates existing sessions. If a request with an old session ID returns HTTP 404, initialize again without that ID. Reconnect manually if your client does not do this automatically.</p>
          <h3 id="162-prerequisites">16.2 Prerequisites</h3>
          <p>The MCP server needs internet access and a <a href="https://brave.com/search/api/">Brave Search API key</a>. If MCP authentication is enabled, the client needs an admin bearer token. Discovery lists <code>web_search</code> even without a Brave key. Kronk logs search queries. Brave receives the query and search filters. Keep sensitive information out of queries and restrict access to logs.</p>
          <h3 id="163-configuration">16.3 Configuration</h3>
          <h4 id="1631-embedded-mcp">16.3.1 Embedded MCP</h4>
          <p>Use <code>kronk server start</code> flags, environment variables or the corresponding keys under <code>kms.mcp</code> in the server configuration.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Flag</th>
                <th>Variable</th>
                <th>YAML key</th>
                <th>Default</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>--mcp-enabled</code></td>
                <td><code>KRONK_MCP_ENABLED</code></td>
                <td><code>enabled</code></td>
                <td><code>true</code></td>
              </tr>
              <tr>
                <td><code>--mcp-auth-enabled</code></td>
                <td><code>KRONK_MCP_AUTH_ENABLED</code></td>
                <td><code>auth-enabled</code></td>
                <td><code>false</code></td>
              </tr>
              <tr>
                <td><code>--mcp-brave-api-key</code></td>
                <td><code>KRONK_MCP_BRAVE_API_KEY</code></td>
                <td><code>brave-api-key</code></td>
                <td>Unset</td>
              </tr>
              <tr>
                <td><code>--mcp-host</code></td>
                <td><code>KRONK_MCP_HOST</code></td>
                <td><code>host</code></td>
                <td>Unset</td>
              </tr>
            </tbody>
          </table>
          <p>Start the model server with embedded MCP:</p>
          <pre className="code-block"><code className="language-shell">{`export KRONK_MCP_BRAVE_API_KEY="<your-brave-api-key>"
kronk server start`}</code></pre>
          <p>To run without embedded MCP:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --mcp-enabled=false`}</code></pre>
          <p>A nonempty <code>KRONK_MCP_HOST</code> or <code>--mcp-host</code> also disables embedded MCP. It does not change the listening address or make Kronk connect or proxy to another service. Configure the client to reach that service directly.</p>
          <p>Protect embedded MCP with the existing Kronk JWT system:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --mcp-auth-enabled --authorization-mode=management --web-admin-enabled=false`}</code></pre>
          <p><code>--mcp-auth-enabled</code> requires an admin bearer token on every MCP request; it does not protect REST administration or the BUI. The example separately selects <code>management</code> authorization and disables the BUI. Inference remains public in that mode; use <code>full-protected</code> for endpoint grants and quotas. Configure the MCP client to send <code>Authorization: Bearer &lt;admin-token&gt;</code>. Application tokens with inference endpoint grants are not sufficient for MCP access.</p>
          <h4 id="1632-standalone-mcp">16.3.2 Standalone MCP</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Variable</th>
                <th>Purpose</th>
                <th>Default</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>MCP_MCP_HOST</code></td>
                <td>MCP listen address</td>
                <td><code>localhost:9000</code></td>
              </tr>
              <tr>
                <td><code>MCP_WEB_DEBUG_HOST</code></td>
                <td>Separate debug listener</td>
                <td><code>localhost:9010</code></td>
              </tr>
              <tr>
                <td><code>MCP_MCP_BRAVE_API_KEY</code></td>
                <td>Brave Search credential</td>
                <td>Unset</td>
              </tr>
              <tr>
                <td><code>MCP_MCP_AUTH_ENABLED</code></td>
                <td>Require an admin bearer token</td>
                <td><code>false</code></td>
              </tr>
              <tr>
                <td><code>MCP_AUTH_HOST</code></td>
                <td>External authentication service address</td>
                <td>Unset</td>
              </tr>
              <tr>
                <td><code>MCP_AUTH_TLS_ENABLED</code></td>
                <td>Use TLS to reach the authentication service</td>
                <td><code>false</code></td>
              </tr>
              <tr>
                <td><code>MCP_AUTH_TLS_CA_FILE</code></td>
                <td>Trusted CA certificate file for that connection</td>
                <td>System roots</td>
              </tr>
              <tr>
                <td><code>MCP_AUTH_TLS_SERVER_NAME</code></td>
                <td>Override the certificate server name</td>
                <td>Unset</td>
              </tr>
            </tbody>
          </table>
          <p>From the repository root with Go and Make installed, run:</p>
          <pre className="code-block"><code className="language-shell">{`export MCP_MCP_BRAVE_API_KEY="<your-brave-api-key>"
make mcp-server`}</code></pre>
          <p>To protect a standalone MCP listener, connect it to an auth service that has authentication enabled:</p>
          <pre className="code-block"><code className="language-shell">{`export MCP_MCP_AUTH_ENABLED=true
export MCP_AUTH_HOST=localhost:6000
make mcp-server`}</code></pre>
          <p>The standalone MCP service then requires an admin token issued by that auth service. Startup fails if MCP authentication is enabled without <code>MCP_AUTH_HOST</code>. The example assumes a local authentication service on port 6000 with <code>AUTH_AUTH_ENABLED=true</code>.</p>
          <h4 id="1633-authentication-and-transport-security">16.3.3 Authentication and Transport Security</h4>
          <p><strong>Enable MCP authentication separately</strong>, even in <code>full-protected</code> mode. Use a separate admin credential only with clients you trust. See <a href="https://www.kronkai.com/manual#123-admin-and-user-tokens">Chapter 12</a> for token setup. Protect browser administration separately with a private password and a protected mode, or disable it. See <a href="https://www.kronkai.com/manual#133-authentication">Chapter 13</a>.</p>
          <p>The <code>MCP_AUTH_TLS_*</code> settings protect only the standalone service's connection to the authentication provider. They do not enable HTTPS on <code>/mcp</code>. For remote clients, terminate HTTPS at a trusted proxy and restrict direct access to MCP.</p>
          <h3 id="164-available-tools">16.4 Available Tools</h3>
          <h4 id="1641-web-search">16.4.1 Web Search</h4>
          <p><code>web_search</code> returns titles, URLs and descriptions as plain text. It does not retrieve the full contents of the pages. Kronk forwards optional country, freshness and safe search filters to Brave.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Parameter</th>
                <th>Type</th>
                <th>Required</th>
                <th>Description</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>query</code></td>
                <td>string</td>
                <td>Yes</td>
                <td>Nonempty search query</td>
              </tr>
              <tr>
                <td><code>count</code></td>
                <td>int</td>
                <td>No</td>
                <td>Requested maximum. Omitted or zero requests 10. Values above 20 request 20. Fewer results may be available.</td>
              </tr>
              <tr>
                <td><code>country</code></td>
                <td>string</td>
                <td>No</td>
                <td>Search country code, such as <code>US</code>, <code>GB</code>, or <code>DE</code></td>
              </tr>
              <tr>
                <td><code>freshness</code></td>
                <td>string</td>
                <td>No</td>
                <td><code>pd</code>, <code>pw</code>, <code>pm</code>, or <code>py</code> for the past day, week, month, or year</td>
              </tr>
              <tr>
                <td><code>safesearch</code></td>
                <td>string</td>
                <td>No</td>
                <td><code>off</code>, <code>moderate</code>, or <code>strict</code>; Brave defaults to <code>moderate</code></td>
              </tr>
            </tbody>
          </table>
          <p>Example arguments:</p>
          <pre className="code-block"><code className="language-json">{`{"query":"Model Context Protocol specification","count":1}`}</code></pre>
          <p>Example result format:</p>
          <pre className="code-block"><code className="language-text">{`Result 1:
Title: Model Context Protocol
URL: https://modelcontextprotocol.io/
Description: Documentation for the Model Context Protocol.`}</code></pre>
          <p><code>No results found.</code> is a successful response. An empty query, a rejected search or a timeout produces a tool error. The outbound search times out after 30 seconds.</p>
          <h3 id="165-client-configuration">16.5 Client Configuration</h3>
          <p>Configure an MCP-compatible client to use the Streamable HTTP endpoint:</p>
          <pre className="code-block"><code className="language-text">{`http://localhost:9000/mcp`}</code></pre>
          <p><code>localhost</code> means the client's machine or container. Configure the MCP URL separately from the inference URL. A client on a different host needs a reachable, protected endpoint. For protected MCP, configure the client to send an admin bearer token on every request, including session deletion.</p>
          <h4 id="1651-opencode">16.5.1 OpenCode</h4>
          <p>The <a href="https://www.kronkai.com/manual#142-opencode">OpenCode v2 setup</a> in Chapter 14 covers installation and which files the bundle replaces. The persistent bundle includes the following entry in <code>~/.config/opencode/opencode.jsonc</code>:</p>
          <pre className="code-block"><code className="language-jsonc">{`{
  "mcp": {
    "servers": {
      "kronk": {
        "type": "remote",
        "url": "http://localhost:9000/mcp"
      }
    }
  }
}`}</code></pre>
          <p>With the shipped <code>kronk</code> server key, OpenCode exposes <code>kronk_web_search</code>. Direct MCP calls use <code>web_search</code>. The example has no credentials. Leave the connection disabled if the service requires authentication and you cannot grant the client admin access.</p>
          <h3 id="166-testing-with-curl">16.6 Testing with curl</h3>
          <p>Run the following steps in the same terminal. These examples assume MCP authentication is enabled and <code>KRONK_TOKEN</code> contains an admin token. For an unprotected local listener, omit the Authorization header from every command.</p>
          <h4 id="1661-initialize-a-session">16.6.1 Initialize a Session</h4>
          <p>Start without a session ID. The client proposes a protocol version:</p>
          <pre className="code-block"><code className="language-shell">{`curl -i http://localhost:9000/mcp \\
  -H 'Content-Type: application/json' \\
  -H 'Accept: application/json, text/event-stream' \\
  -H "Authorization: Bearer $KRONK_TOKEN" \\
  -d '{
    "jsonrpc": "2.0", "id": 1, "method": "initialize",
    "params": {
      "protocolVersion": "2025-03-26",
      "capabilities": {},
      "clientInfo": {"name": "curl-client", "version": "1.0.0"}
    }
  }'`}</code></pre>
          <p>Expect <code>200 OK</code>. Copy the <code>Mcp-Session-Id</code> response header and the negotiated <code>result.protocolVersion</code> from the JSON-RPC response. With an event stream, look for the JSON on a <code>data:</code> line.</p>
          <h4 id="1662-complete-initialization">16.6.2 Complete Initialization</h4>
          <p>Replace both placeholders with the values returned above. Send the required notification without a JSON-RPC request ID:</p>
          <pre className="code-block"><code className="language-shell">{`SESSIONID="<session-id-from-response>"
PROTOCOL="<protocol-version-from-response>"
curl -i http://localhost:9000/mcp \\
  -H 'Content-Type: application/json' \\
  -H 'Accept: application/json, text/event-stream' \\
  -H "MCP-Protocol-Version: $PROTOCOL" \\
  -H "Authorization: Bearer $KRONK_TOKEN" \\
  -H "Mcp-Session-Id: $SESSIONID" \\
  -d '{"jsonrpc":"2.0","method":"notifications/initialized"}'`}</code></pre>
          <p>Expect <code>202 Accepted</code> with no JSON-RPC result.</p>
          <h4 id="1663-discover-tools">16.6.3 Discover Tools</h4>
          <pre className="code-block"><code className="language-shell">{`curl -i http://localhost:9000/mcp \\
  -H 'Content-Type: application/json' \\
  -H 'Accept: application/json, text/event-stream' \\
  -H "MCP-Protocol-Version: $PROTOCOL" \\
  -H "Authorization: Bearer $KRONK_TOKEN" \\
  -H "Mcp-Session-Id: $SESSIONID" \\
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}'`}</code></pre>
          <p>Expect <code>200 OK</code> and <code>web_search</code> under <code>result.tools</code>, including its input schema. You can stop here and close the session to check connectivity without sending anything to Brave.</p>
          <h4 id="1664-call-a-tool">16.6.4 Call a Tool</h4>
          <p>This example sends a search to Brave using the server's subscription:</p>
          <pre className="code-block"><code className="language-shell">{`curl -i http://localhost:9000/mcp \\
  -H 'Content-Type: application/json' \\
  -H 'Accept: application/json, text/event-stream' \\
  -H "MCP-Protocol-Version: $PROTOCOL" \\
  -H "Authorization: Bearer $KRONK_TOKEN" \\
  -H "Mcp-Session-Id: $SESSIONID" \\
  -d '{
    "jsonrpc": "2.0", "id": 3, "method": "tools/call",
    "params": {
      "name": "web_search",
      "arguments": {"query": "what is the Model Context Protocol", "count": 5}
    }
  }'`}</code></pre>
          <p><strong>HTTP 200 alone does not indicate tool success.</strong> Check the response in order:</p>
          <ol>
            <li>Check the HTTP status for transport, authentication or session problems.</li>
            <li>A top-level JSON-RPC <code>error</code> means the request failed, for example because the method or arguments were invalid.</li>
            <li>If <code>result.isError</code> is <code>true</code>, read the tool's error in <code>result.content</code>.</li>
            <li>Otherwise, read the returned text in <code>result.content</code>. An empty search result is a successful call.</li>
          </ol>
          <h4 id="1665-close-a-session">16.6.5 Close a Session</h4>
          <pre className="code-block"><code className="language-shell">{`curl -i -X DELETE http://localhost:9000/mcp \\
  -H "MCP-Protocol-Version: $PROTOCOL" \\
  -H "Authorization: Bearer $KRONK_TOKEN" \\
  -H "Mcp-Session-Id: $SESSIONID"`}</code></pre>
          <p>Expect <code>204 No Content</code>. Start a new session before making further calls.</p>
          <h3 id="167-troubleshooting">16.7 Troubleshooting</h3>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Symptom</th>
                <th>What to check</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Connection refused</td>
                <td>Check that MCP is enabled and the client can reach its host and port. The model API port does not serve <code>/mcp</code>.</td>
              </tr>
              <tr>
                <td>Model server fails to bind port 9000</td>
                <td>Check for an existing standalone MCP service. Disable embedded MCP or move the standalone listener.</td>
              </tr>
              <tr>
                <td>HTTP 401</td>
                <td>Check that every request carries a valid bearer token.</td>
              </tr>
              <tr>
                <td>HTTP 403</td>
                <td>Verify admin access with the configured authentication provider.</td>
              </tr>
              <tr>
                <td>HTTP 404 with a previously valid session</td>
                <td>Initialize again without the old session ID.</td>
              </tr>
              <tr>
                <td>Discovery works but search fails</td>
                <td>Check the key for the active service mode, outbound connectivity and the provider error.</td>
              </tr>
              <tr>
                <td>OpenCode shows no Kronk tools</td>
                <td>Check the launch mode, <code>mcp.servers</code> configuration, URL and MCP credentials.</td>
              </tr>
            </tbody>
          </table>
          <hr />
          <p>Next: <a href="https://www.kronkai.com/manual#chapter-17-troubleshooting">Chapter 17: Troubleshooting</a></p>
          <h2 id="chapter-17-troubleshooting">Chapter 17: Troubleshooting</h2>
          <p>Start with the failing server. The examples use the native loopback defaults. Substitute your server's address and ports. For protected management commands, set <code>KRONK_TOKEN</code> to an admin token in a separate client shell. Keep that token out of applications and problem reports.</p>
          <h3 id="171-start-with-diagnostics">17.1 Start with Diagnostics</h3>
          <h4 id="is-the-api-reachable?">Is the API reachable?</h4>
          <p>These checks need no token and do not load a model:</p>
          <pre className="code-block"><code className="language-shell">{`curl -i --max-time 5 http://127.0.0.1:11435/v1/liveness
curl -i --max-time 5 http://127.0.0.1:11435/v1/readiness`}</code></pre>
          <ul>
            <li><strong>Liveness</strong> returns <code>200 OK</code> with JSON containing <code>"status":"up"</code> and the build. Check that this is the version you intended to start.</li>
            <li><strong>Readiness</strong> returns <code>204 No Content</code> with an empty body. Accept <code>204</code> in your health check. Neither endpoint verifies inference, memory or GPU access.</li>
            <li><strong>Connection refused or timed out:</strong> check startup logs and <a href="#179-ports-processes-and-permissions">the listening ports</a>. If the checks work locally but not through a proxy, check its upstream address and route.</li>
          </ul>
          <p>If both checks pass, confirm the <a href="#173-models-catalog-and-storage">installed model ID</a> and <a href="https://www.kronkai.com/manual#27-verify-the-installation">test a request</a> with that model. Keep the unauthenticated debug port private; it is not needed for these checks.</p>
          <h4 id="does-the-local-installation-work?">Does the local installation work?</h4>
          <p>Run this under the server account with the same data root, library path and environment. It checks the machine running the command, not a remote API.</p>
          <pre className="code-block"><code className="language-shell">{`kronk diagnose --no-bench`}</code></pre>
          <p>Read the hints, versions, detected devices and <strong>ENGINE</strong> section, not just the exit code. Look for <code>loaded : true</code> and the expected backend. A CUDA bundle with <code>backend : cpu</code> did not find a usable GPU. If llama.cpp is missing or cannot load, see <a href="#172-libraries-and-devices">§17.2</a>.</p>
          <p><code>--no-bench</code> skips the benchmark. Without it, <code>kronk diagnose</code> can benchmark an installed model. Downloads require <code>--install</code>. Add <code>--format json</code> or <code>--format yaml</code> for a structured report.</p>
          <h4 id="where-is-the-error-logged?">Where is the error logged?</h4>
          <p>Check the terminal running <code>kronk server start</code>, or use <code>kronk server logs</code> with the same data root for a detached server. For a container named <code>kronk</code>, use <code>docker logs --tail 100 kronk</code>. For managed services, see <a href="#179-ports-processes-and-permissions">§17.9</a>. Do not start a second server to inspect the first one.</p>
          <p>Match <code>trace_id</code> across JSON records for the failed request. If needed, set <code>--llama-log 1</code> at startup for native logs and return to <code>0</code> afterward. Avoid <code>--insecure-logging</code>: it can expose prompts, responses and detailed configuration. See <a href="https://www.kronkai.com/manual#156-logging">Logging</a>.</p>
          <h3 id="172-libraries-and-devices">17.2 Libraries and Devices</h3>
          <h4 id="unable-to-load-library">Unable to load library</h4>
          <p>Check the installed bundles and published combinations first:</p>
          <pre className="code-block"><code className="language-shell">{`kronk libs --local --list-installs
kronk libs --local --list-combinations`}</code></pre>
          <p>If the selected llama.cpp bundle is missing, stop the server, install it under the same account and check the device list:</p>
          <pre className="code-block"><code className="language-shell">{`kronk libs --local
kronk devices`}</code></pre>
          <p>If another supported bundle detects the GPU, select it for <strong>both</strong> the installation and the server. For example, on a supported CUDA host:</p>
          <pre className="code-block"><code className="language-shell">{`KRONK_PROCESSOR=cuda kronk libs --local
KRONK_PROCESSOR=cuda kronk diagnose --no-bench`}</code></pre>
          <p>These assignments affect only those commands. Set <code>KRONK_PROCESSOR=cuda</code> in the service environment too, check for a conflicting <code>KRONK_LIB_PATH</code> or startup flag, then restart. The diagnostic's <code>--processor</code> flag selects the benchmark processor, not the engine check. For Bucky or Malina errors, check the corresponding <a href="https://www.kronkai.com/manual#24-libraries">media libraries</a> instead of reinstalling llama.cpp.</p>
          <h4 id="nvidia-is-visible-but-llamacpp-uses-the-cpu">NVIDIA is visible but llama.cpp uses the CPU</h4>
          <p><code>nvidia-smi</code> checks the driver, not the CUDA runtime. On Linux, change to the trusted bundle directory shown as <code>libPath</code> in the diagnostic and run:</p>
          <pre className="code-block"><code className="language-shell">{`nvidia-smi -L
ldd ./libggml-cuda.so | grep -iE 'not found|cudart|cublas'`}</code></pre>
          <p>Expect the GPU to be listed and runtime dependencies to resolve to files. For missing CUDA libraries, install the runtime matching the bundle and OS. For containers, use the matching <code>-cuda</code> image and grant GPU access with <code>--runtime=nvidia --gpus all</code>, or with Compose use <code>compose.cuda.yaml</code> from <a href="https://www.kronkai.com/manual#87-container-operations">8.7 Container Operations</a>; the required runtime libraries are included in that image.</p>
          <h4 id="container-fails-with-unknown-or-invalid-runtime-name-nvidia">Container fails with unknown or invalid runtime name: nvidia</h4>
          <p>Docker does not know the <code>nvidia</code> runtime that <code>--runtime=nvidia</code> and <code>compose.cuda.yaml</code> request. Install the <a href="https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html">NVIDIA Container Toolkit</a>, register the runtime, and restart Docker during a maintenance window. On a systemd host, restarting Docker can interrupt other containers:</p>
          <pre className="code-block"><code className="language-shell">{`sudo nvidia-ctk runtime configure --runtime=docker
sudo systemctl restart docker`}</code></pre>
          <h4 id="permission-denied-on-devdri-or-devkfd-in-a-container">Permission denied on /dev/dri or /dev/kfd in a container</h4>
          <p>Check the numeric group owners of the host devices and compare them with the groups of the running container user:</p>
          <pre className="code-block"><code className="language-shell">{`ls -ln /dev/dri/renderD*
getent group render video
docker exec kronk id`}</code></pre>
          <p>For ROCm also check <code>ls -ln /dev/kfd</code>. Set <code>KRONK_RENDER_GID</code> and <code>KRONK_VIDEO_GID</code> to the corresponding host group numbers in the Compose <code>.env</code> file. Recreate the container with the same GPU and override files used to start it. With <code>docker run</code>, use <code>--group-add</code> for each GID. On hosts with SELinux in enforcing mode, also check the audit log for denied device access.</p>
          <h4 id="a-library-update-introduced-crashes-or-bad-output">A library update introduced crashes or bad output</h4>
          <p>Compare the diagnostic versions with the build pinned for your Kronk release. Check <code>KRONK_LIB_PATH</code>, <code>KRONK_LIB_VERSION</code> and startup flags. <code>--upgrade</code> and <code>--allow-upgrade=true</code> can select a newer, incompatible build. Turning off upgrades and running <code>kronk libs --local</code> does <strong>not</strong> automatically downgrade a newer installation. Stop the server, select the matching build explicitly with <code>kronk libs --local --version=VERSION</code> (replace <code>VERSION</code> with the release tag), align the server settings and restart. See <a href="https://www.kronkai.com/manual#versions-and-upgrades">Versions and upgrades</a>.</p>
          <p>Also check native backend environment values. Starting with b11696, <code>GGML_CUDA_ENABLE_UNIFIED_MEMORY</code>, <code>GGML_CUDA_NO_PINNED</code>, and <code>GGML_CUDA_REGISTER_HOST</code> require numeric nonzero values such as <code>1</code>; <code>true</code>, <code>yes</code>, empty values, and <code>0</code> no longer activate them. Restart after changing these settings. See <a href="https://www.kronkai.com/manual#native-backend-environment-settings">Native backend environment settings</a> for details.</p>
          <p>Exact embeddings, logits, and generated text can differ across native versions, even with a fixed seed. Compare representative output quality and numerical tolerances rather than requiring byte-for-byte equality. Crashes, NaNs, or materially degraded results are not ordinary rounding differences; investigate and report them with the model, backend, library versions, and reproduction steps.</p>
          <h3 id="173-models-catalog-and-storage">17.3 Models, Catalog, and Storage</h3>
          <h4 id="a-downloaded-model-is-not-listed">A downloaded model is not listed</h4>
          <p>Check the running server first. Make sure <code>KRONK_WEB_API_HOST</code> points to the same API as your application:</p>
          <pre className="code-block"><code className="language-shell">{`kronk catalog list
kronk model list
kronk model ps`}</code></pre>
          <p>The catalog can include models not yet downloaded. Use the <strong>installed ID</strong> from <code>model list</code> in requests, not the GGUF filename. <code>model ps</code> shows loaded models only; an empty list before the first request is normal.</p>
          <p>If <code>kronk model list --local</code> shows a different list, check the host, account, container volume and <code>KRONK_BASE_PATH</code>. The native default is <code>~/.kronk</code>; the Windows service defaults to <code>%ProgramData%\Kronk</code>. A local pull on a workstation does not install a model on a remote server.</p>
          <h4 id="a-model-is-missing-incomplete-or-corrupt">A model is missing, incomplete, or corrupt</h4>
          <p>For an interrupted transfer, repeat the original pull on the server. Substitute your source for this example:</p>
          <pre className="code-block"><code className="language-shell">{`kronk model pull unsloth/Qwen3-0.6B-Q8_0
kronk model list`}</code></pre>
          <p>For a stopped installation, add <code>--local</code> to both commands under the server account. For a gated repository, confirm that the Hugging Face account has access. Supply its read token via <code>KRONK_HF_TOKEN</code> to the <strong>downloading process</strong> (the server for a remote pull, the CLI for <code>--local</code>). This is not the Kronk API token.</p>
          <p>An ordinary pull reuses complete files. <code>--update</code> checks for upstream changes; it is not a forced reinstall. If files exist but the index looks wrong, run <code>kronk model index</code> during a quiet period. This rebuilds the index and checks files against available checksum metadata. It can read many gigabytes. The CLI waits one minute by default. For large collections, use <code>kronk model index --timeout 30m</code>. A timeout or Ctrl+C stops the wait; the server may still be working. Check the server logs before retrying. For a stopped server use <code>kronk model index --local</code> without <code>--timeout</code>. Both modes report how many files passed, failed or lacked checksum metadata. Failed checks cause a nonzero exit even when the index was rebuilt. Check the server logs or local output for the affected files. Files without a checksum remain unverified and do not cause a failure.</p>
          <p>Only for confirmed damage, verify that you can download the exact files again, back up any irreplaceable files and unload the idle model. Then use <code>kronk model remove &lt;id&gt;</code> to <strong>delete the installed files</strong> and repeat the original pull. Do not remove the catalog entry.</p>
          <h4 id="the-edited-catalogyaml-no-longer-parses">The edited catalog.yaml no longer parses</h4>
          <p>The default catalog is <code>&lt;base&gt;/catalog/catalog.yaml</code>. Restore valid YAML from a backup before running catalog commands; those commands must parse the file and cannot repair malformed YAML. Do not use <code>catalog remove</code> as a syntax-repair tool because it also removes the selected model's downloaded files.</p>
          <p>Catalog administration is covered in <a href="https://www.kronkai.com/manual#86-catalog-operations">Chapter 8</a>.</p>
          <h3 id="174-memory-and-performance">17.4 Memory and Performance</h3>
          <h4 id="autotune-rejects-the-model-before-loading">AutoTune rejects the model before loading</h4>
          <p>Check the first <code>auto-tune</code> error in the <a href="https://www.kronkai.com/manual#156-logging">server logs</a>. The next step depends on what failed:</p>
          <ul>
            <li><code>no GPU available for offload</code>: If you expected a GPU, check the selected library and detected devices with <code>kronk diagnose --no-bench</code>. For CPU execution, <a href="https://www.kronkai.com/manual#24-libraries">select the CPU library</a> and set <code>ngpu-layers: -1</code> for the model. Choosing a smaller model alone does not change its placement.</li>
            <li><code>does not fit</code>: Compare the reported context, slots and cache types with your model settings. Remove an unnecessary <code>context-window</code> override or reduce <code>nseq-max</code> first. Both options preserve cache precision. If the weights alone exceed VRAM, choose a smaller model or explicitly configure <a href="https://www.kronkai.com/manual#34-gpu-and-memory-placement">partial offload</a>.</li>
          </ul>
          <p>Restart the server after editing <code>model_config.yaml</code> and retry the same request. <a href="https://www.kronkai.com/manual#32-automatic-tuning">AutoTune</a> keeps explicit settings, so retrying an unchanged configuration against the same budget will produce the same rejection.</p>
          <h4 id="http-429-for-insufficient-memory-or-503-because-the-pool-is-busy">HTTP 429 for insufficient memory or 503 because the pool is busy</h4>
          <p>Check loaded models and the server's memory budget. For protected management add <code>-H "Authorization: Bearer $KRONK_TOKEN"</code> to the curl command.</p>
          <pre className="code-block"><code className="language-shell">{`kronk model ps
curl -i http://127.0.0.1:11435/v1/pool/budget`}</code></pre>
          <p>If the model exceeds the entire budget, retrying unchanged will not help. Reduce the model's requirements below. If it fits but space is occupied, wait for active requests to finish or <a href="https://www.kronkai.com/manual#84-model-pool-and-resource-budgets">unload idle models</a>, including audio or image models. Unloading clears the model's in-memory conversation cache but keeps the files. The budget is an estimate, not a measurement of free memory.</p>
          <h4 id="unable-to-init-context-or-unable-to-get-memory">Unable to init context or unable to get memory</h4>
          <p>Check the preceding native error for unsupported settings or a failed allocation. For memory pressure, change one model setting at a time and reload the model before testing:</p>
          <ol>
            <li>Reduce <code>context-window</code>.</li>
            <li>Reduce <code>nseq-max</code>.</li>
            <li>Try <code>q8_0</code> for <code>cache-type-k</code> and <code>cache-type-v</code> if supported. Quantized values require <code>flash-attention: auto</code> or <code>enabled</code>.</li>
            <li>Move KV state or model layers to CPU.</li>
            <li>Choose a smaller or more heavily quantized GGUF.</li>
          </ol>
          <p>Use the BUI VRAM Calculator for a model-specific estimate and retain headroom. See <a href="https://www.kronkai.com/manual#36-memory-planning-and-quantization">Chapter 3: Memory Planning</a>.</p>
          <h4 id="input-tokens-exceed-the-context-window">Input tokens exceed the context window</h4>
          <p>The rendered prompt is already larger than the configured context. Shorten the conversation or system prompt, or increase <code>context-window</code> if memory permits. Cached prefix tokens still consume context capacity.</p>
          <h4 id="the-context-window-is-full">The context window is full</h4>
          <p>Input plus generated tokens exhausted the context during inference. Request fewer output tokens, shorten the input, or increase the context. YaRN may extend supported RoPE models, but it is not a generic memory fix; follow <a href="https://www.kronkai.com/manual#chapter-7-yarn-extended-context">Chapter 7</a>.</p>
          <h4 id="slow-inference-or-slow-time-to-first-token">Slow inference or slow time to first token</h4>
          <p>Start with <code>kronk diagnose --no-bench</code> and check the backend in the server logs. A cold request includes model loading, and a large uncached prompt includes prefill. Partial CPU offload can reduce token throughput. Compare representative requests after the model is warm rather than relying on the first request.</p>
          <p>Model loading defaults to <code>load-mode: auto</code>, which uses mmap when every selected device supports it and otherwise uses ordinary loading. Do not switch to <code>direct-io</code> solely because a GPU is present: its performance depends on the model's actual storage device and filesystem, and bypassing the page cache can make repeated loads slower. <code>mlock</code> stabilizes residency after loading but does not force mmap; use <code>mmap+mlock</code> when both behaviors are required. Both modes require enough lockable RAM and are not general cold-start optimizations. See <a href="https://www.kronkai.com/manual#model-weight-loading">Chapter 3 §3.4</a> before changing the mode.</p>
          <p>Compare client time with <a href="https://www.kronkai.com/manual#157-diagnosing-performance-and-availability">server metrics</a>. Low slot wait does not rule out a delay before admission. Server time to first token covers successful chats only. Check failed requests and cancellations too. For cache reuse, see <a href="#177-imc">§17.7</a>.</p>
          <h3 id="175-requests-and-streaming">17.5 Requests and Streaming</h3>
          <h4 id="context-deadline-exceeded">Context deadline exceeded</h4>
          <p>Compare elapsed time with the client, proxy and server deadlines. Before a response starts, the first timeout to expire determines the outcome:</p>
          <ul>
            <li><strong>429 admission timeout:</strong> the per-model <code>admission-timeout</code> defaults to <code>3m</code>. Reduce concurrent requests and retry after the burst passes.</li>
            <li><strong>504 inference timeout:</strong> <code>--inference-timeout</code> defaults to <code>60m</code>, including admission, preparation, slot waiting and generation.</li>
            <li><strong>Client disconnect or proxy timeout:</strong> compare a direct request with one through the proxy. Check upload time, idle limits and buffering.</li>
          </ul>
          <p><code>--read-timeout</code> (<code>30s</code>) covers reading the request, not model execution. <code>--write-timeout</code> defaults to <code>61m</code>. Increase the inference deadline only for intentionally longer operations, and keep a nonzero write timeout greater than it:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --inference-timeout 90m --write-timeout 91m`}</code></pre>
          <p>Apply these flags when restarting, not by starting another instance. A longer inference deadline does not extend the separate admission timeout.</p>
          <h4 id="a-stream-stops-or-does-not-parse">A stream stops or does not parse</h4>
          <p>For <code>/v1/chat/completions</code> with <code>"stream": true</code>, add <code>-i -N</code> to your curl request to see headers and unbuffered output. Expect <code>text/event-stream</code> and records separated by blank lines. For example, a stream can end with:</p>
          <pre className="code-block"><code className="language-text">{`data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: [DONE]`}</code></pre>
          <p>Ignore <code>: keep-alive</code> comments sent every 15 seconds. Handle a final usage record with empty <code>choices</code> if requested. Inspect <code>finish_reason</code> and check for an <code>error</code> record: <strong>even a failed stream</strong> can return <code>200</code> and end in <code>[DONE]</code>. If <code>[DONE]</code> is missing, check for cancellation, proxy timeouts and write failures in logs with the same <code>trace_id</code>. Do not replay tool actions just because a stream ended early. <code>/v1/messages</code> and <code>/v1/responses</code> use different <a href="https://www.kronkai.com/manual#chapter-9-api-endpoints">stream formats</a>.</p>
          <h3 id="176-authentication">17.6 Authentication</h3>
          <h4 id="a-token-works-for-model-discovery-but-not-for-inference">A token works for model discovery but not for inference</h4>
          <p>In an application client shell, set <code>KRONK_TOKEN</code> to the <strong>user token</strong> under test. Check discovery without loading a model:</p>
          <pre className="code-block"><code className="language-shell">{`curl -i http://127.0.0.1:11435/v1/models \\
  -H "Authorization: Bearer $KRONK_TOKEN"`}</code></pre>
          <p>With an enforcing provider, <code>200 OK</code> confirms the token only in <code>authenticated</code> and <code>full-protected</code> modes. Discovery is public in <code>open</code> and <code>management</code>. Discovery never tests an inference grant. Read the status and message from the <strong>failing endpoint</strong> together:</p>
          <ul>
            <li><strong>401 Unauthorized:</strong> check the <code>Bearer </code> prefix, token expiry, issuer and signing key. Check that the proxy forwards the authorization header.</li>
            <li><strong>403 Forbidden:</strong> in <code>full-protected</code>, obtain the matching grant, such as <code>chat-completions</code> for <code>/v1/chat/completions</code>. Protected management commands such as <code>kronk model list</code> require an admin token instead.</li>
            <li><strong>429 Too Many Requests:</strong> for an exhausted endpoint quota, wait for the next UTC reset. For admission or memory errors, reduce concurrent work or <a href="#174-memory-and-performance">check capacity</a> instead.</li>
          </ul>
          <p>If requests unexpectedly succeed without a token, check both the server mode and any external provider's enforcement settings. See <a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12</a> for least-privilege tokens, key rotation and provider errors.</p>
          <h3 id="177-imc">17.7 IMC</h3>
          <p>Incremental Message Cache (IMC) is on by default for ordinary generation. The server's cache is temporary: unloading a model or restarting the server clears its entries.</p>
          <h4 id="every-turn-rebuilds-the-cache">Every turn rebuilds the cache</h4>
          <p>For Chat Completions, send a long conversation, wait for the answer, then resend the full history including the answer and a follow-up. Check <code>usage.prompt_tokens_details.cached_tokens</code> on the second turn. For streaming, request <code>"stream_options": &#123;"include_usage": true&#125;</code>. A positive count shows actual reuse. If it stays at zero:</p>
          <ol>
            <li>Check <code>incremental-cache</code> and remove <code>imc_ignore: true</code> from the request.</li>
            <li>Check the reusable part of the formatted text prompt against <code>cache-min-tokens</code> (default <code>100</code>). Keep earlier messages, tool definitions, media and template settings stable.</li>
            <li>Check <strong>IMC Sessions</strong> in the BUI for other conversations displacing entries. To retain more conversations, consider <code>imc-session-capacity</code> if RAM permits. It defaults to the admission limit, not just <code>nseq-max</code>. See <a href="https://www.kronkai.com/manual#chapter-5-message-caching">Chapter 5</a>.</li>
          </ol>
          <h4 id="server-busy-processing-other-requests-try-again-shortly">Server busy processing other requests, try again shortly</h4>
          <p>If the error mentions IMC, the requested cache entry may have changed or no session was available. Let concurrent work finish, then retry a safe request. Avoid overlapping turns for the same conversation. Increasing <code>nseq-max</code> also increases execution capacity and can increase memory use.</p>
          <h4 id="cache-restore-errors-or-imc-extend-stale">Cache restore errors or imc extend stale</h4>
          <p>If the request failed, try the same history with <code>"imc_ignore": true</code> to bypass reuse for one request. If only cached requests fail repeatedly, check memory pressure and capture the error and request timing. Report whether the failure depends on concurrent requests or media input.</p>
          <h3 id="178-mcp">17.8 MCP</h3>
          <p>If inference works but MCP does not, check the client's Streamable HTTP URL: <code>http://localhost:9000/mcp</code> without a trailing slash. The API health checks do not test MCP.</p>
          <ul>
            <li><strong>Connection refused:</strong> check port <code>9000</code> and the startup logs. <code>KRONK_MCP_ENABLED=false</code> or a nonempty <code>KRONK_MCP_HOST</code> disables embedded MCP. The host setting does not proxy requests to another server.</li>
            <li><strong>Unknown tool:</strong> list tools in a fresh session and check how the client prefixes the server's <code>web_search</code> tool.</li>
            <li><strong>Brave authentication failure:</strong> set <code>KRONK_MCP_BRAVE_API_KEY</code> for embedded mode or <code>MCP_MCP_BRAVE_API_KEY</code> for standalone mode before startup.</li>
          </ul>
          <p>Keep MCP on loopback. For <code>401</code>, stale sessions after restart and a complete connection check, follow <a href="https://www.kronkai.com/manual#chapter-16-mcp-service">Chapter 16</a>.</p>
          <h3 id="179-ports-processes-and-permissions">17.9 Ports, Processes, and Permissions</h3>
          <h4 id="address-already-in-use">Address already in use</h4>
          <p>Default listeners are <code>11435</code> for the API, <code>11445</code> for model-server debugging, and <code>9000</code> for embedded MCP. Standalone MCP also starts a debug listener on <code>9010</code>. Find a conflicting process before changing ports:</p>
          <pre className="code-block"><code className="language-shell">{`lsof -nP -iTCP:11435 -sTCP:LISTEN
lsof -nP -iTCP:11445 -sTCP:LISTEN
lsof -nP -iTCP:9000 -sTCP:LISTEN`}</code></pre>
          <p>Check the command and PID before stopping anything. If another service needs the port, move Kronk to a free loopback address with <code>--api-host</code> or <code>--debug-host</code> and update clients or monitoring accordingly. Standalone MCP uses <code>MCP_MCP_HOST</code> and <code>MCP_WEB_DEBUG_HOST</code>.</p>
          <h4 id="stale-pid-or-database-lock">Stale PID or database lock</h4>
          <p>Detached mode stores <code>kronk.pid</code> and <code>kronk.log</code> under the data root. If <code>kronk server stop</code> reports an identity mismatch or no response, check that you used the same data root as <code>server start --detach</code>. On macOS or Linux, inspect the recorded PID and compare the start time with the server log:</p>
          <pre className="code-block"><code className="language-shell">{`ps -p "$(cut -d ' ' -f1 "\${KRONK_BASE_PATH:-$HOME/.kronk}/kronk.pid")" -o pid,user,lstart,comm`}</code></pre>
          <p>On Windows, check the PID and image in Task Manager's Details tab. Never terminate a process based on a PID alone. Older PID-only files cannot identify a launch, so the new CLI refuses to stop those servers. Verify that no Kronk process is starting, running or shutting down with that data root before removing only the stale PID file.</p>
          <p>Only one process can use the rate-limit database at <code>&lt;base&gt;/badger</code> at a time. On a lock error, check for an existing service or a server still shutting down. Wait for shutdown or use separate data roots. Do not delete the database lock file.</p>
          <h4 id="permission-denied-or-service-fails-to-start">Permission denied or service fails to start</h4>
          <p>For permission errors, make the selected base path writable by the service user. On Unix, use mode <code>0700</code> on <code>&lt;base&gt;/keys</code> and <code>0600</code> on private key files. Avoid recursively making credentials readable by other users.</p>
          <h4 id="linux-user-service-failures">Linux user service failures</h4>
          <p>For the Linux user service, use <code>kronk systemd status</code> and <code>kronk systemd logs</code>, not the detached-server commands. A failure to connect to the user bus means the systemd user manager is unavailable; run as your normal user in a systemd login session, not with <code>sudo</code>. To run at boot without login, enable lingering as described in <a href="https://www.kronkai.com/manual#88-running-as-a-systemd-service">Chapter 8 §8.8</a>.</p>
          <p>If the service cannot execute Kronk after moving the binary, reinstall with <code>kronk systemd install --force</code>, then restart. If GPU detection differs from your interactive shell, check the service's <code>PATH</code>, native library paths, device permissions, and GPU environment settings in <code>kronk.env</code> (§8.8). After five failed starts within five minutes, fix the journal's reported error, run <code>systemctl --user reset-failed kronk</code>, then <code>kronk systemd start</code>.</p>
          <h4 id="macos-launchagent-failures">macOS LaunchAgent failures</h4>
          <p>For the macOS LaunchAgent, use <code>kronk launchd status</code> and <code>kronk launchd logs</code>. A failure to find the <code>gui/&lt;uid&gt;</code> domain means a macOS desktop login session is unavailable; this agent is not a headless system service. Run as your normal user, not with <code>sudo</code>. A missing agent after <code>kronk launchd stop</code> is expected: <code>stop</code> unloads it to prevent <code>KeepAlive</code> from restarting it. Use <code>kronk launchd start</code> to load it again.</p>
          <p>If launchd keeps restarting a failing process, stop the agent and inspect <code>~/Library/Logs/kronk/kronk.log</code>. Check the recorded executable path, port conflicts, and the plist's <code>EnvironmentVariables</code>; shell startup files and <code>kronk.env</code> are not read. Validate manual edits with <code>plutil -lint</code> and run <code>kronk launchd restart</code> to reload them. See <a href="https://www.kronkai.com/manual#89-running-as-a-launchd-agent">Chapter 8 §8.9</a>.</p>
          <h4 id="windows-service-failures">Windows service failures</h4>
          <p>Use <code>kronk service status</code> and <code>kronk service logs</code>, not detached-server commands. <code>status</code> is SCM state, not HTTP readiness: probe <code>http://localhost:11435/v1/liveness</code> (or your configured address), then test inference separately. Real Windows validation has not yet been performed; see <a href="https://www.kronkai.com/manual#812-running-as-a-windows-service">how to verify the Windows 11 installation in §8.12</a>.</p>
          <ul>
            <li><strong>Access denied during service management:</strong> use an elevated terminal. Installation sets protected data ACLs; verify the selected service account can read configuration, keys, libraries, and the executable and can write data/logs. Do not fix this by granting everyone access to credentials.</li>
            <li><strong>Logon failure:</strong> check the <code>--account</code> identity, its password, <strong>Log on as a service</strong> right, and local/domain deny policies. Named accounts use a secure terminal password prompt during installation, not a password in arguments. Stop before replacing registration with <code>install --force</code>.</li>
            <li><strong>Missing executable or immediate exit:</strong> verify the recorded permanent absolute path, port conflicts, and server configuration. After moving the binary, stop and reinstall with <code>--force</code> from its new administrator-controlled location, supplying the intended settings again. Reinstallation does not start the service; a running registration cannot be force-replaced.</li>
            <li><strong>No log or early startup failure:</strong> inspect Windows Event Viewer for lifecycle entries and <code>&lt;installed-base-path&gt;\service.log</code> for appended stdout/stderr. <code>logs</code> discovers the installed base path, not your current interactive data root. The default is <code>%ProgramData%\Kronk</code>, not <code>~/.kronk</code>.</li>
            <li><strong>Works interactively but fails as a service:</strong> check service-session GPU driver/library access, profile-dependent settings, proxy/network access, and account permissions. Shell profiles, mapped drives, per-user environment, and your interactive network credentials are not automatically available. Validate inference and downloads under the actual service account.</li>
            <li><strong>Install rejects arguments:</strong> put non-secret server flags after <code>--</code>. Detached mode and secrets in arguments are rejected; keep secrets in the existing <code>&lt;base-path&gt;\models\model_config.yaml</code> with protected Windows ACLs.</li>
            <li><strong>Unsafe service data permissions:</strong> installation checks ownership and access rules throughout existing data trees; it does not migrate your interactive profile or reset permissions. Use a new dedicated directory or ask an administrator to secure the tree for Administrators, SYSTEM, and the service account. Junctions and symbolic links are not supported. Parent directories must exist and remain administrator-controlled.</li>
            <li><strong>Remote clients cannot connect:</strong> installation does not open the firewall. Check the configured listener and deliberate firewall rules, and configure authentication and network/TLS protection before enabling remote access.</li>
            <li><strong>Log keeps growing:</strong> rotation is operator-controlled. Stop the service, wait for graceful HTTP and pool shutdown, archive/rename <code>service.log</code>, then start again. Do not remove database lock files while shutdown is in progress.</li>
          </ul>
          <p><code>kronk service uninstall</code> preserves models, libraries, keys, configuration, and logs. Stop first; do not delete the data directory to repair a service registration problem.</p>
          <p>Whisper-specific failures are listed in <a href="https://www.kronkai.com/manual#189-troubleshooting">Chapter 18 §18.9</a>.</p>
          <h3 id="1710-reporting-a-problem">17.10 Reporting a Problem</h3>
          <p>Include:</p>
          <ul>
            <li><code>kronk diagnose --no-bench --format json</code> output from the affected host;</li>
            <li>the Kronk version and relevant JSON log records;</li>
            <li>operating system, architecture, GPU, and driver/runtime versions;</li>
            <li>model ID and non-default configuration;</li>
            <li>the complete error text and reproducible steps; and</li>
            <li>whether the failure occurs on the first request, after warmup, or only under concurrency.</li>
          </ul>
          <p>Remove tokens, prompts, responses, filesystem secrets, and other sensitive values before sharing diagnostic output.</p>
          <p>For API problems include the endpoint, HTTP status, <code>trace_id</code>, expected result and the smallest request that reproduces the issue with synthetic data. For streaming, include the last few sanitized records and whether the same request works without streaming or without a proxy.</p>
          <hr />
          <p>Next: <a href="https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription">Chapter 18: Bucky (Audio Transcription)</a></p>
          <h2 id="chapter-18-bucky-audio-transcription">Chapter 18: Bucky (Audio Transcription)</h2>
          <p>Bucky turns speech into text in the original language or translates it into English. Use <strong>Apps → Translator</strong> for a recording or upload, or send a file to the <a href="#1861-request-and-response">audio API</a> for text, JSON or subtitles. The <code>kronk bucky</code> commands manage libraries and models, not transcription.</p>
          <h3 id="181-overview">18.1 Overview</h3>
          <p>You need a compatible whisper.cpp library bundle and a Whisper GGML <code>.bin</code> model. A chat model in GGUF format cannot substitute for either. To try a small multilingual model on a machine without a running server:</p>
          <pre className="code-block"><code className="language-sh">{`kronk bucky model pull tiny --local
kronk server start`}</code></pre>
          <p>By default the server installs or verifies the libraries at startup and loads <code>tiny</code> on the first request. If the server is already running, use <code>kronk bucky model pull tiny</code> instead. In another terminal, replace <code>speech.wav</code> with a local recording and request plain text:</p>
          <pre className="code-block"><code className="language-sh">{`curl -sS http://localhost:11435/v1/audio/transcriptions \\
  -F model=tiny -F file=@speech.wav -F response_format=text`}</code></pre>
          <p>The examples assume the default <code>open</code> mode. For protected requests, add <code>-H "Authorization: Bearer $KRONK_TOKEN"</code> to curl. Both audio routes are public in <code>management</code> mode. <code>authenticated</code> requires a valid token; <code>full-protected</code> requires the <code>transcriptions</code> grant for non-admin tokens on <strong>both</strong> routes. See <a href="https://www.kronkai.com/manual#chapter-12-security-and-authentication">Chapter 12</a>.</p>
          <h3 id="182-install-whisper-libraries">18.2 Install Whisper Libraries</h3>
          <p>To prepare the server host before startup, install the default bundle locally:</p>
          <pre className="code-block"><code className="language-sh">{`kronk bucky libs --local
kronk bucky libs --list-installs --local`}</code></pre>
          <p>Bucky v1.1.7 defaults to whisper.cpp v1.9.6 with this authenticated pin:</p>
          <pre className="code-block"><code className="language-text">{`v1.9.6@sha256:65201f945ec1c04b8a7da162675ce3f89c017f5fc5df12c9f418e70d3fbbd99a`}</code></pre>
          <p>The digest authenticates the release manifest; each downloaded archive is verified against that manifest.</p>
          <p>Use <code>kronk bucky libs --list-combinations --local</code> to check available builds:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>OS (<code>--os</code>)</th>
                <th><code>--arch</code></th>
                <th><code>--processor</code></th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>macOS (<code>darwin</code>)</td>
                <td><code>amd64</code>, <code>arm64</code></td>
                <td><code>cpu</code>, <code>metal</code></td>
              </tr>
              <tr>
                <td><code>linux</code></td>
                <td><code>amd64</code>, <code>arm64</code></td>
                <td><code>cpu</code>, <code>cuda</code>, <code>cuda12</code>, <code>cuda13</code>, <code>vulkan</code></td>
              </tr>
              <tr>
                <td><code>windows</code></td>
                <td><code>amd64</code></td>
                <td><code>cpu</code>, <code>cuda</code>, <code>cuda12</code></td>
              </tr>
            </tbody>
          </table>
          <p>The v1.9.6 Linux CPU, Vulkan, and CUDA 13 binaries use Ubuntu 26.04 (glibc 2.43) as their supported runtime baseline. For older distributions, use a matching container or build the pinned native revision for that host; do not assume these binaries will load. CUDA 12 bundles retain their older build baselines: Ubuntu 24.04 for <code>amd64</code> and Ubuntu 22.04 for <code>arm64</code>.</p>
          <p>Without <code>--local</code>, commands manage the running server. For example:</p>
          <pre className="code-block"><code className="language-sh">{`# Install the server's default bundle.
kronk bucky libs

# Install another bundle alongside the active one.
kronk bucky libs --install --arch=amd64 --os=linux --processor=cuda

# Install the Linux CUDA 13 bundle alongside CUDA 12.
kronk bucky libs --install --arch=amd64 --os=linux --processor=cuda13

# List bundles and remove an unused CUDA 12 installation.
kronk bucky libs --list-installs
kronk bucky libs --remove-install --arch=amd64 --os=linux --processor=cuda`}</code></pre>
          <p>The default library root is <code>~/.kronk/bucky-libraries/</code>. For local commands, <code>--base-path</code> takes precedence over <code>KRONK_BASE_PATH</code>. Use the same base path and account as the server. <code>kronk bucky libs --local</code> uses this library root, not the server's <code>KRONK_BUCKY_LIB_PATH</code> override. Installing another bundle does not switch the running server to it. Restart after changing libraries.</p>
          <h4 id="automatic-selection">Automatic selection</h4>
          <p>Kronk treats the detected processor as a preference. CPU and Metal are retained when published for the platform. CUDA is retained only when <code>nvidia-smi</code> reports a compatible driver and every GPU visible through <code>CUDA_VISIBLE_DEVICES</code> meets the bundle's compute-capability requirement:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Platform</th>
                <th>Minimum reported CUDA version</th>
                <th>Minimum compute capability</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Linux <code>amd64</code></td>
                <td>12.9</td>
                <td>8.6</td>
              </tr>
              <tr>
                <td>Linux <code>arm64</code></td>
                <td>12.9</td>
                <td>8.7</td>
              </tr>
              <tr>
                <td>Windows <code>amd64</code></td>
                <td>12.4</td>
                <td>5.0</td>
              </tr>
            </tbody>
          </table>
          <p><code>cuda</code> and <code>cuda12</code> download the same CUDA 12 bundle into separate processor directories. On Linux, automatic detection with a <code>cuda</code> preference first tries <code>cuda13</code>: it requires a reported CUDA version of at least 13.0, the same GPU capability thresholds above, and installed <code>libcudart.so.13</code> and <code>libcublas.so.13</code>. If those checks fail, it tries CUDA 12. Linux CUDA 12 also requires installed <code>libcudart.so.12</code> and <code>libcublas.so.12</code>. Library discovery uses <code>ldconfig -p</code> and <code>LD_LIBRARY_PATH</code>; stale cache entries do not count. The Linux bundles do not include these NVIDIA user-space libraries. A newer driver alone does not supply them. Both CUDA runtime majors can coexist. Keep Jetson Orin on CUDA 12 unless its JetPack/runtime supports CUDA 13.</p>
          <p>The v1.9.6 CUDA 13 bundle is built with CUDA 13.5. Use CUDA 13.5 user-space libraries and a driver supporting the generated PTX. Automatic selection checks the driver version, GPU capability, and runtime-major libraries above; it does not verify every required runtime symbol or PTX version. Passing that probe alone does not establish compatibility with an older CUDA 13 installation.</p>
          <p>An explicit <code>--install --processor=cuda13</code> downloads the requested bundle without probing the current host, allowing installation for another machine. CUDA 13 archives use <code>cuda-13</code> in their filenames; the Bucky processor option is <code>cuda13</code>, without a hyphen. Windows remains CUDA 12 only.</p>
          <p>If the preferred CUDA or Vulkan runtime is unavailable or incompatible, Linux uses Vulkan when <code>vulkaninfo --summary</code> reports a usable GPU and otherwise uses CPU. Other supported platforms fall back to CPU. Bucky has no separate ROCm artifact, so a shared <code>KRONK_PROCESSOR=rocm</code> preference resolves to Vulkan on a usable Linux Vulkan host and otherwise to CPU. Startup logs report the preferred runtime, selected runtime, and reason.</p>
          <h4 id="selecting-a-specific-bundle">Selecting a specific bundle</h4>
          <p>To use an installed bundle, set its directory before starting the server:</p>
          <pre className="code-block"><code className="language-sh">{`export KRONK_BUCKY_LIB_PATH="$HOME/.kronk/bucky-libraries/linux/amd64/cuda"
kronk server start`}</code></pre>
          <p>For CUDA 13, use the corresponding <code>linux/amd64/cuda13</code> or <code>linux/arm64/cuda13</code> directory. Prefer this Bucky-specific override rather than setting <code>KRONK_PROCESSOR=cuda13</code> for the whole server: llama.cpp uses different CUDA-major option names.</p>
          <p>A non-empty <code>KRONK_BUCKY_LIB_PATH</code> bypasses automatic compatibility selection. If the directory contains <code>version.json</code>, Kronk adopts its recorded platform metadata unless explicitly overridden. A non-empty existing directory without that file is treated as a read-only user-managed build and is not installed, upgraded, or replaced. Default verified startup requires managed installation metadata and fails for such a build. Only use <code>--lib-verify-enabled=false</code> for independently trusted builds. It disables verification for <strong>all enabled backends</strong>, not just Bucky.</p>
          <h4 id="upgrades-and-offline-use">Upgrades and offline use</h4>
          <p>Default startup can replace a managed bundle even if it is <strong>newer</strong> than the pinned release. Before going offline, install the exact pin for the target platform. <code>kronk bucky libs --version=v1.9.6</code> requests a bare release tag, not the authenticated pin above. <code>--upgrade</code> tracks the latest release instead of requiring the default. Prefer the default for compatibility.</p>
          <p>When upgrading from v1.9.5 to v1.9.6, replace the entire bundle, including backend libraries and symlinks. The ggml library major changed from 0 to 1. Do not mix files from independently built Whisper and llama.cpp bundles.</p>
          <h4 id="platform-overrides">Platform overrides</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Variable</th>
                <th>Values</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>KRONK_ARCH</code></td>
                <td><code>amd64</code>, <code>arm64</code></td>
              </tr>
              <tr>
                <td><code>KRONK_OS</code></td>
                <td><code>linux</code>, <code>darwin</code>, <code>windows</code></td>
              </tr>
              <tr>
                <td><code>KRONK_PROCESSOR</code></td>
                <td><code>cpu</code>, <code>metal</code>, <code>cuda</code>, <code>cuda-12</code>, <code>cuda-13</code>, <code>vulkan</code>; <code>rocm</code> maps to Vulkan or CPU</td>
              </tr>
            </tbody>
          </table>
          <p>Only combinations listed by <code>--list-combinations</code> can be installed. Platform variables remain preferences during automatic Bucky selection; use <code>KRONK_BUCKY_LIB_PATH</code> when the selected server directory must be exact.</p>
          <p>The shared environment spellings <code>cuda-12</code> and <code>cuda-13</code> map to Bucky's <code>cuda12</code> and <code>cuda13</code> processors. For Bucky install commands, use the unhyphenated spelling shown by <code>--list-combinations</code>.</p>
          <h3 id="183-manage-models">18.3 Manage Models</h3>
          <p>List the bundled model catalog:</p>
          <pre className="code-block"><code className="language-sh">{`kronk bucky model catalog`}</code></pre>
          <p>The transcription models currently included in that catalog are:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Model</th>
                <th>Approximate size</th>
                <th>Language support</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>tiny</code></td>
                <td>75 MB</td>
                <td>Multilingual; fastest, lowest accuracy</td>
              </tr>
              <tr>
                <td><code>tiny.en</code></td>
                <td>75 MB</td>
                <td>English only</td>
              </tr>
              <tr>
                <td><code>base</code></td>
                <td>142 MB</td>
                <td>Multilingual; fast</td>
              </tr>
              <tr>
                <td><code>base.en</code></td>
                <td>142 MB</td>
                <td>English only</td>
              </tr>
              <tr>
                <td><code>small</code></td>
                <td>466 MB</td>
                <td>Multilingual; balanced</td>
              </tr>
              <tr>
                <td><code>small.en</code></td>
                <td>466 MB</td>
                <td>English only</td>
              </tr>
              <tr>
                <td><code>medium</code></td>
                <td>1.5 GB</td>
                <td>Multilingual; accurate</td>
              </tr>
              <tr>
                <td><code>medium.en</code></td>
                <td>1.5 GB</td>
                <td>English only</td>
              </tr>
              <tr>
                <td><code>large-v3</code></td>
                <td>2.9 GB</td>
                <td>Multilingual; highest accuracy</td>
              </tr>
              <tr>
                <td><code>large-v3-turbo</code></td>
                <td>1.5 GB</td>
                <td>Multilingual; faster large-model variant</td>
              </tr>
            </tbody>
          </table>
          <p>The catalog also contains <code>silero-vad</code>, an optional voice-activity detector for <a href="#187-capability-boundaries-and-developer-resources">live audio</a>. The installed list reports <code>silero-v5.1.2</code>. <strong>Bucky → Models → List</strong> marks <code>silero-vad</code> as installed and lets you remove it. <strong>Apps → Translator</strong> omits the detector. If it is the only model installed, download a Whisper model before transcribing audio.</p>
          <p>To install a model and confirm its ID on the running server:</p>
          <pre className="code-block"><code className="language-sh">{`kronk bucky model pull tiny
kronk bucky model list`}</code></pre>
          <p>The pull command accepts a catalog name, a catalog filename such as <code>ggml-tiny.bin</code>, or an HTTP or HTTPS URL to a compatible <code>.bin</code> file. Use the installed ID for requests and configuration. For example, <code>ggml-tiny.bin</code> appears as <code>tiny</code>. To delete its file, run <code>kronk bucky model remove tiny</code>.</p>
          <p>Add <code>--local</code> to any model command to operate directly on disk. Installed models are stored below <code>~/.kronk/bucky-models/</code> by default, using filenames such as <code>ggml-tiny.bin</code> and <code>ggml-base.en.bin</code>.</p>
          <h3 id="184-server-configuration">18.4 Server Configuration</h3>
          <p>Models work without a configuration entry. To change the defaults, edit <code>~/.kronk/models/model_config.yaml</code> and restart the server. Put <code>bucky-models</code> at the top level, alongside <code>kms</code> and <code>models</code>, using the short ID shown by <code>kronk bucky model list</code>. For example:</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
bucky-models:
  tiny:
    nseq-max: 2
    queue-depth: 4
    admission-timeout: 3m
    nthreads: 0`}</code></pre>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Setting</th>
                <th>Default</th>
                <th>Meaning</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>nseq-max</code></td>
                <td><code>1</code></td>
                <td>Concurrent operations on this model. Must be at least 1.</td>
              </tr>
              <tr>
                <td><code>queue-depth</code></td>
                <td><code>0</code></td>
                <td>Additional requests admitted to wait. Cannot be negative.</td>
              </tr>
              <tr>
                <td><code>admission-timeout</code></td>
                <td><code>3m</code></td>
                <td>Time to wait for admission, not completion. Must be positive.</td>
              </tr>
              <tr>
                <td><code>nthreads</code></td>
                <td><code>0</code></td>
                <td>Nonnegative thread count per operation. Zero uses the library default.</td>
              </tr>
            </tbody>
          </table>
          <p>The example lets two requests run and four more wait. Further requests can wait up to three minutes for admission before receiving HTTP <code>429</code>, unless the request ends sooner. Increasing <code>nseq-max</code> uses more memory without duplicating the weights. Increasing <code>queue-depth</code> does not increase throughput.</p>
          <p>Bucky shares a memory budget with language and image models. The server's <code>--models-in-pool</code> limit (default <code>10</code>) applies separately to each pool. <code>--pool-ttl=0</code> disables idle expiry by default, not eviction under pressure.</p>
          <p><code>--media-backends-enabled=false</code> / <code>KRONK_MEDIA_BACKENDS_ENABLED=false</code> skips both Bucky and Malina library downloads and initialization. Installing libraries alone does not re-enable inference: enable media backends and restart. Library installation/verification failures normally stop startup; native initialization failures can leave Bucky unavailable while the server continues.</p>
          <p>Use <code>--bucky-lib-path</code> or <code>KRONK_BUCKY_LIB_PATH</code> to select a whisper.cpp directory. <code>--lib-path</code> and <code>KRONK_LIB_PATH</code> select llama.cpp only.</p>
          <h3 id="185-browser-ui">18.5 Browser UI</h3>
          <p>Open <code>http://localhost:11435/admin/</code>. Use <strong>Bucky → Libs → Manage</strong> to install or remove bundles and <strong>Bucky → Models → List → Pull</strong> to download a model. Then open <strong>Apps → Translator</strong>:</p>
          <ol>
            <li>Select an installed Whisper model. Leave <strong>Source language</strong> on <strong>Auto-detect</strong> or choose the language spoken in the recording.</li>
            <li>For English output from another language, select <strong>Translate to English</strong> with a multilingual model. Optionally enter names or terms in <strong>Decoder prompt</strong>.</li>
            <li>Drop a file onto the page or select <strong>Record from microphone</strong>. Allow microphone access and stop when finished. Recording stops automatically after <strong>30 seconds</strong>. This timer does not apply to file uploads.</li>
            <li>Select <strong>Transcribe</strong> or <strong>Translate</strong>. Expand <strong>Segments</strong> for timings. Copy the text or download it as plain text, SRT or WebVTT.</li>
          </ol>
          <p>Translator submits the completed recording, not live audio. The same file size and decoding requirements apply as for the API. Use the API directly for word timestamps or sampling options.</p>
          <h3 id="186-transcriptions-and-translations-api">18.6 Transcriptions and Translations API</h3>
          <h4 id="1861-request-and-response">18.6.1 Request and Response</h4>
          <p>Send <code>multipart/form-data</code> to one of these routes:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Route</th>
                <th>Output</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>POST /v1/audio/transcriptions</code></td>
                <td>Original language unless <code>translate=true</code></td>
              </tr>
              <tr>
                <td><code>POST /v1/audio/translations</code></td>
                <td>English, even if you send <code>translate=false</code></td>
              </tr>
            </tbody>
          </table>
          <p>Both routes limit the <strong>file to 25 MiB</strong> and the <strong>entire request to 26 MiB</strong>, including form fields and multipart headers. The total request timeout is <code>--inference-timeout</code> / <code>KRONK_WEB_INFERENCE_TIMEOUT</code> (default <code>60m</code>).</p>
          <p>WAV, MP3 and FLAC need no external decoder. Other formats, including WebM/Opus, raw AAC (ADTS), MP4/AAC, OGG and M4A, require <code>ffmpeg</code> on the <strong>server's PATH</strong>. This applies to browser recordings in those formats, even if the browser plays them locally. Audio is converted to 16 kHz mono. The decoded limit is 26,214,400 samples (about 27 minutes 18 seconds), even if the compressed file fits the upload limit. Split longer recordings before uploading. Malformed or oversized audio returns HTTP 400. This includes nonfinite float WAV samples and FLAC recordings whose decoded length disagrees with a declared, nonzero sample count. For SDK callers using <code>DecodeChannels</code>, the same sample limit applies across all returned channels combined. A mono MP3 counts as one channel.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Field</th>
                <th>Required</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>file</code></td>
                <td>Yes</td>
                <td>Audio file to decode and transcribe</td>
              </tr>
              <tr>
                <td><code>model</code></td>
                <td>Yes</td>
                <td>Installed model ID, such as <code>tiny</code> or <code>base.en</code></td>
              </tr>
              <tr>
                <td><code>language</code></td>
                <td>No</td>
                <td>Whisper short language code such as <code>en</code>, <code>de</code>, or <code>fr</code>; empty means auto-detect</td>
              </tr>
              <tr>
                <td><code>prompt</code></td>
                <td>No</td>
                <td>Text that biases the initial decoder output</td>
              </tr>
              <tr>
                <td><code>translate</code></td>
                <td>No</td>
                <td>Kronk extension on the transcription route; <code>true</code> translates supported source speech to English</td>
              </tr>
              <tr>
                <td><code>temperature</code></td>
                <td>No</td>
                <td>Initial decoding temperature</td>
              </tr>
              <tr>
                <td><code>temperature_inc</code></td>
                <td>No</td>
                <td>Temperature increase used for fallback decoding</td>
              </tr>
              <tr>
                <td><code>entropy_threshold</code></td>
                <td>No</td>
                <td>Entropy threshold for deciding whether to retry a decode</td>
              </tr>
              <tr>
                <td><code>logprob_threshold</code></td>
                <td>No</td>
                <td>Average log-probability threshold for deciding whether to retry a decode</td>
              </tr>
              <tr>
                <td><code>no_speech_threshold</code></td>
                <td>No</td>
                <td>Silence probability threshold. Only positive values override the default.</td>
              </tr>
              <tr>
                <td><code>greedy_best_of</code></td>
                <td>No</td>
                <td>Number of candidates considered by greedy sampling</td>
              </tr>
              <tr>
                <td><code>beam_size</code></td>
                <td>No</td>
                <td>Positive beam size that selects beam-search sampling</td>
              </tr>
              <tr>
                <td><code>beam_search_patience</code></td>
                <td>No</td>
                <td>Patience used by beam-search sampling</td>
              </tr>
              <tr>
                <td><code>length_penalty</code></td>
                <td>No</td>
                <td>Decoder length penalty</td>
              </tr>
              <tr>
                <td><code>response_format</code></td>
                <td>No</td>
                <td><code>json</code> (default), <code>verbose_json</code>, <code>text</code>, <code>srt</code>, or <code>vtt</code></td>
              </tr>
              <tr>
                <td><code>timestamp_granularities[]</code></td>
                <td>No</td>
                <td><code>word</code> enables word-level timestamps in <code>verbose_json</code></td>
              </tr>
            </tbody>
          </table>
          <p>Omit sampling fields to use library defaults. <code>greedy_best_of</code> and <code>beam_size</code> accept signed 32-bit decimal integers. Other sampling fields require finite numbers. Empty numeric fields are invalid. Decoding is greedy unless <code>beam_size</code> is positive.</p>
          <p>For a transcript with word timings, replace <code>speech.wav</code> with your file:</p>
          <pre className="code-block"><code className="language-sh">{`curl -sS http://localhost:11435/v1/audio/transcriptions \\
  -F file=@speech.wav -F model=tiny \\
  -F temperature=0 \\
  -F response_format=verbose_json \\
  -F 'timestamp_granularities[]=word'`}</code></pre>
          <p>For English subtitles from a Spanish recording:</p>
          <pre className="code-block"><code className="language-sh">{`curl -fsS http://localhost:11435/v1/audio/translations \\
  -F file=@spanish.mp3 -F model=tiny -F language=es \\
  -F response_format=vtt -o english.vtt`}</code></pre>
          <p>By default, both routes return a JSON object with one field, <code>text</code>:</p>
          <pre className="code-block"><code className="language-json">{`{"text":"And so my fellow Americans..."}`}</code></pre>
          <p><code>verbose_json</code> adds <code>task</code>, <code>language</code>, audio <code>duration</code> and <code>segments</code>. Each segment includes <code>id</code>, <code>text</code>, <code>start</code>, <code>end</code> and <code>no_speech_prob</code>. With <code>timestamp_granularities[]=word</code>, the response also includes a top-level <code>words</code> array with <code>word</code>, <code>start</code> and <code>end</code>. Durations and times are in seconds. Segment <code>seek</code>, <code>tokens</code>, <code>temperature</code>, <code>avg_logprob</code> and <code>compression_ratio</code> are zero or empty placeholders, not measurements.</p>
          <p>The route determines the metadata. <code>/translations</code> reports <code>task: translate</code> and <code>language: english</code>. <code>/transcriptions</code> reports <code>task: transcribe</code> and the specified or detected source language, even with <code>translate=true</code>.</p>
          <p><code>text</code>, <code>srt</code> and <code>vtt</code> return UTF-8 content directly, with media types <code>text/plain</code>, <code>application/x-subrip</code> and <code>text/vtt</code>, respectively.</p>
          <h4 id="1862-bucky-management-endpoints">18.6.2 Bucky Management Endpoints</h4>
          <p>The CLI and BUI use these management routes:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Method and path</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>GET /v1/bucky/libs</code></td>
                <td>Show the active library installation</td>
              </tr>
              <tr>
                <td><code>GET /v1/bucky/libs/integrity</code></td>
                <td>Verify the selected library bundle</td>
              </tr>
              <tr>
                <td><code>GET /v1/bucky/libs/combinations</code></td>
                <td>List supported platform combinations</td>
              </tr>
              <tr>
                <td><code>GET /v1/bucky/libs/installs</code></td>
                <td>List installed library bundles</td>
              </tr>
              <tr>
                <td><code>POST /v1/bucky/libs/pull</code></td>
                <td>Install a library bundle</td>
              </tr>
              <tr>
                <td><code>DELETE /v1/bucky/libs/installs</code></td>
                <td>Remove a library bundle</td>
              </tr>
              <tr>
                <td><code>GET /v1/bucky/models</code></td>
                <td>List installed models</td>
              </tr>
              <tr>
                <td><code>GET /v1/bucky/models/catalog</code></td>
                <td>List the bundled catalog</td>
              </tr>
              <tr>
                <td><code>POST /v1/bucky/models/pull</code></td>
                <td>Download a model</td>
              </tr>
              <tr>
                <td><code>GET /v1/bucky/models/&#123;model&#125;/details</code></td>
                <td>Show model header and file details</td>
              </tr>
              <tr>
                <td><code>DELETE /v1/bucky/models/&#123;model&#125;</code></td>
                <td>Remove a model</td>
              </tr>
            </tbody>
          </table>
          <p>All these routes, including list and details requests, require an admin token outside <code>open</code> mode. For example, to download <code>tiny</code> and see progress:</p>
          <pre className="code-block"><code className="language-sh">{`curl -sSN http://localhost:11435/v1/bucky/models/pull \\
  -H 'Content-Type: application/json' -d '{"source":"tiny"}'`}</code></pre>
          <h3 id="187-capability-boundaries-and-developer-resources">18.7 Capability Boundaries and Developer Resources</h3>
          <p>The audio API and Translator return one result per upload. They do not label speakers or stream partial transcripts. The Bucky SDK offers two additional workflows:</p>
          <ul>
            <li><strong>Separate channels.</strong> For WAV, MP3 or FLAC with one speaker per channel, each channel can have its own transcript. This does not identify speakers mixed on one channel. Formats requiring <code>ffmpeg</code> are mixed down to mono.</li>
            <li><strong>Live audio.</strong> Partial transcripts can change as more speech arrives. Silence can finalize an utterance. The default energy detector needs no extra model; Silero voice detection is optional.</li>
          </ul>
          <h3 id="188-languages">18.8 Languages</h3>
          <p>Whisper supports approximately 99 languages. Use its short language codes, such as <code>en</code>, <code>de</code>, <code>fr</code>, <code>es</code>, or <code>zh</code>. An empty language value asks Whisper to auto-detect the language.</p>
          <p>Use a multilingual model (<code>tiny</code>, <code>base</code>, <code>small</code>, <code>medium</code>, <code>large-v3</code>, or <code>large-v3-turbo</code>) for non-English speech. Models ending in <code>.en</code> are English only. They accept <code>en</code> or an omitted or empty hint and reject translation, even with <code>language=en</code>. For translation, <code>language</code> identifies the <strong>source</strong>; the target is always English.</p>
          <h3 id="189-troubleshooting">18.9 Troubleshooting</h3>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Symptom</th>
                <th>Action</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Server logs <code>bucky init failed, running in degraded mode</code></td>
                <td>Install a library bundle compatible with the host, then restart the server.</td>
              </tr>
              <tr>
                <td>Transcription reports an unknown model</td>
                <td>Run <code>kronk bucky model list</code> against the running server. Pull the missing model there, not on the client with <code>--local</code>.</td>
              </tr>
              <tr>
                <td>Translator cannot list models but audio requests work</td>
                <td>Model listing is a management operation. Check the browser session and admin access.</td>
              </tr>
              <tr>
                <td>HTTP <code>429</code> while waiting for admission</td>
                <td>Reduce simultaneous requests or retry later. Check <code>admission-timeout</code> before increasing the total request timeout.</td>
              </tr>
              <tr>
                <td>An English-only model rejects the language</td>
                <td>Use <code>en</code>, omit the hint, or switch to a multilingual model.</td>
              </tr>
              <tr>
                <td>The upload is rejected for its size</td>
                <td>Keep the audio file at or below 25 MiB. Split long recordings or re-encode them at a lower bitrate.</td>
              </tr>
              <tr>
                <td>Audio decodes to no samples</td>
                <td>The file may be corrupt or unsupported. Re-encode it as a 16 kHz mono WAV and retry.</td>
              </tr>
              <tr>
                <td>GPU inference is unexpectedly slow</td>
                <td>Check <code>KRONK_BUCKY_LIB_PATH</code> and the active bundle. A CPU bundle runs without GPU acceleration.</td>
              </tr>
              <tr>
                <td>Browser recordings fail to decode</td>
                <td>Make ffmpeg available on the server/container PATH and restart after a previous failed lookup.</td>
              </tr>
              <tr>
                <td>Server startup fails during library installation or verification</td>
                <td>Check the selected directory and error. To reinstall a damaged managed bundle, use <code>kronk bucky libs --install --local</code> with its <code>--arch</code>, <code>--os</code> and <code>--processor</code>. Restart with verification enabled.</td>
              </tr>
              <tr>
                <td>Libraries exist but audio inference is unavailable</td>
                <td>Check <code>KRONK_MEDIA_BACKENDS_ENABLED</code>, enable it if needed, and restart.</td>
              </tr>
            </tbody>
          </table>
          <p>To convert an upload locally before sending it, run:</p>
          <pre className="code-block"><code className="language-sh">{`ffmpeg -i recording.webm -ac 1 -ar 16000 -c:a pcm_s16le speech.wav`}</code></pre>
          <p>Check the resulting size before uploading. Uncompressed WAV can be larger than the original recording.</p>
          <hr />
          <p>Next: <a href="https://www.kronkai.com/manual#chapter-19-malina-image-generation">Chapter 19: Malina (Image Generation)</a></p>
          <h2 id="chapter-19-malina-image-generation">Chapter 19: Malina (Image Generation)</h2>
          <p>Use Malina to turn a prompt into a PNG or change an existing image. To ask questions about an image and get a text answer instead, use <a href="https://www.kronkai.com/manual#113-sending-an-image">multimodal chat</a>.</p>
          <h3 id="191-overview">19.1 Overview</h3>
          <p>Malina needs both the <a href="https://github.com/leejet/stable-diffusion.cpp">stable-diffusion.cpp</a> libraries for your machine and an image model bundle. A language model and its vision projector cannot replace either one.</p>
          <p>For a first image, run these commands on the server machine as the user who will run Kronk. Allow about 4.3 GB for the SD 1.5 model plus space for the libraries and temporary downloads.</p>
          <pre className="code-block"><code className="language-shell">{`kronk malina libs --local
kronk malina model pull sd-1.5 --local
kronk malina model list --local
kronk server start`}</code></pre>
          <p>Check that the list includes <code>sd-1.5</code>. Leave the server running and use the <a href="#195-browser-ui">Image Generator</a> or the <a href="#196-image-generation-and-editing-api">API</a> from a second terminal. If the server is already running, you can install a model through the browser instead of starting a second server.</p>
          <p>The Malina CLI requires <code>--local</code>. It manages files on the machine where you run it, not on a remote server. It does not generate images. The server and browser support generation and editing. The experimental Malina SDK also supports <a href="#198-limitations-and-developer-resources">other workflows</a>.</p>
          <h3 id="192-install-stable-diffusion-libraries">19.2 Install Stable Diffusion Libraries</h3>
          <p>The server normally installs and verifies compatible libraries at startup. To check platform support, install the default release for this machine and see which releases are on disk, run:</p>
          <pre className="code-block"><code className="language-shell">{`kronk malina libs --list-combinations --local
kronk malina libs --local
kronk malina libs --list-installs --local`}</code></pre>
          <p>The host install reports the version and path after it loads the libraries. The default directory is <code>~/.kronk/malina-libraries/&lt;os&gt;/&lt;arch&gt;/&lt;processor&gt;/</code>.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Operating system</th>
                <th>Architecture</th>
                <th>Processors</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>darwin</code> (macOS)</td>
                <td><code>arm64</code></td>
                <td><code>cpu</code>, <code>metal</code></td>
              </tr>
              <tr>
                <td><code>linux</code></td>
                <td><code>amd64</code></td>
                <td><code>cpu</code>, <code>vulkan</code>, <code>rocm</code></td>
              </tr>
              <tr>
                <td><code>windows</code></td>
                <td><code>amd64</code></td>
                <td><code>cpu</code>, <code>cuda</code>, <code>vulkan</code>, <code>rocm</code></td>
              </tr>
            </tbody>
          </table>
          <p>The macOS choices share a Metal-capable archive. Selecting <code>cpu</code> does not force CPU execution. The Linux archives target Ubuntu 24.04. Other systems need compatible system libraries, even for CPU execution. GPU builds also need compatible drivers and runtimes. There is no Linux CUDA archive in this release.</p>
          <p>To install for a specific platform, supply all three values. For example:</p>
          <pre className="code-block"><code className="language-shell">{`kronk malina libs --local --install --os=darwin --arch=arm64 --processor=metal`}</code></pre>
          <p>Use <code>--remove-install</code> instead of <code>--install</code> with the same three values to remove a managed installation you no longer use.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Setting</th>
                <th>Effect</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>KRONK_BASE_PATH</code></td>
                <td>Changes the data root for libraries and models. Does not move files.</td>
              </tr>
              <tr>
                <td><code>KRONK_OS</code>, <code>KRONK_ARCH</code>, <code>KRONK_PROCESSOR</code></td>
                <td>Set platform preferences. Kronk may select a compatible fallback.</td>
              </tr>
              <tr>
                <td><code>KRONK_MALINA_LIB_PATH</code></td>
                <td>Sets the exact server library directory and bypasses automatic selection.</td>
              </tr>
            </tbody>
          </table>
          <p>For a server override, specify the installation directory, not its parent. An empty directory can receive a new installation. Kronk treats a nonempty directory without <code>version.json</code> as read-only. Default verification requires managed metadata. The local install command uses the data root, so check that the server actually selects the directory you installed.</p>
          <p><strong>Upgrades and offline use.</strong> Malina v1.2.9 uses <code>master-1288-addada6</code>. Run <code>kronk malina libs --local</code> after upgrading Kronk, then restart the server. The default install replaces a different managed release, even a numerically newer one. Install the matching runtime and models before going offline. <code>--upgrade</code> and <code>--version</code> select downloads, but cannot make an incompatible release loadable. Kronk checks the recorded release and manifest digest before loading, even when file verification is disabled.</p>
          <p>The GGML backend ABI changed from 3 to 4. If you manage your own directory, replace or rebuild the entire library set at the pinned revision, including backend libraries. Kronk cannot identify unmarked builds or update them for you. Older Metal builds can crash when running Wan S2V.</p>
          <h3 id="193-manage-model-bundles">19.3 Manage Model Bundles</h3>
          <p>The catalog lists available bundles, file counts, licenses, access restrictions and descriptions. The installed list shows sizes and local paths.</p>
          <pre className="code-block"><code className="language-shell">{`kronk malina model catalog --local
kronk malina model pull sd-1.5 --local
kronk malina model list --local`}</code></pre>
          <p>Bundles live under <code>~/.kronk/malina-models/&lt;bundle&gt;/</code> by default. A bundle can be a single checkpoint or several matching files. Pull the bundle ID, not a repository URL or individual component. Complete downloads are reused. To delete the example <strong>after</strong> you finish using it, run <code>kronk malina model remove sd-1.5 --local</code>.</p>
          <p>The API defaults to <strong>20 steps</strong> and <strong>CFG scale 7</strong> unless noted below. Steps control how many sampling iterations you request. CFG scale controls how strongly the prompt guides generation. Recommended settings in the table are not automatic overrides.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Bundle</th>
                <th>Use and starting settings</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>sd-1.5</code>, <code>sdxl-base-1.0</code></td>
                <td>General generation and editing. Start with the defaults.</td>
              </tr>
              <tr>
                <td><code>z-image-turbo</code></td>
                <td>Set 8 steps and CFG 1.</td>
              </tr>
              <tr>
                <td><code>llada-image-turbo</code></td>
                <td>Set 4 steps and CFG 1. Its separate reference editing mode is not available.</td>
              </tr>
              <tr>
                <td><code>moss-image-sft</code></td>
                <td>Try CFG 3 and dimensions divisible by 16.</td>
              </tr>
              <tr>
                <td><code>mage-flow-turbo</code></td>
                <td>Text only. Defaults to 4 steps and CFG 1. Use multiples of 16.</td>
              </tr>
              <tr>
                <td><code>mage-flow-edit-turbo</code></td>
                <td>Reference editing only. Defaults to 4 steps and CFG 1. Use multiples of 16.</td>
              </tr>
              <tr>
                <td><code>minit2i-b-16</code></td>
                <td>Text only, 512×512. Defaults to 100 steps and CFG 6.</td>
              </tr>
              <tr>
                <td><code>flux2-klein-4b</code></td>
                <td>Distilled generation and reference editing. Defaults to 4 steps and CFG 1.</td>
              </tr>
              <tr>
                <td><code>flux2-klein-base-4b</code></td>
                <td>Undistilled generation and reference editing. Defaults to 20 steps and CFG 4.</td>
              </tr>
              <tr>
                <td><code>moss-image-edit-hq</code></td>
                <td>Editing only. Requires a source image. Use multiples of 16.</td>
              </tr>
            </tbody>
          </table>
          <p>All 24 bundles are ungated. Check each bundle's license before use. If your <code>flux2-klein-4b</code> installation uses <code>ae.safetensors</code>, run <code>kronk malina model pull --local flux2-klein-4b</code> to install the matching <code>flux2-vae.safetensors</code> and refresh the manifest. The two Mage-Flow bundles each store a copy of the Qwen3-VL encoder and Mage VAE. For reference editing, pull <code>kronk malina model pull mage-flow-edit-turbo --local</code>. The text-only checkpoint cannot replace the editing checkpoint.</p>
          <h3 id="194-server-configuration-and-resources">19.4 Server Configuration and Resources</h3>
          <p>Media backends are enabled by default. <code>--media-backends-enabled=false</code> or <code>KRONK_MEDIA_BACKENDS_ENABLED=false</code> skips startup downloads and initialization for <strong>both Malina and Bucky</strong>. Installing files does not enable a disabled backend. To enable both on startup:</p>
          <pre className="code-block"><code className="language-shell">{`kronk server start --media-backends-enabled=true`}</code></pre>
          <p>To let two requests wait behind one running SD 1.5 request, merge this example into <code>~/.kronk/models/model_config.yaml</code>. Replace <code>malina-models: &#123;&#125;</code> if present, keep the other sections and restart the server.</p>
          <pre className="code-block"><code className="language-yaml">{`version: 2
malina-models:
  sd-1.5:
    concurrency: 1
    queue-depth: 2
    admission-timeout: 3m
    cpu-threads: 0`}</code></pre>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Setting</th>
                <th>Default</th>
                <th>Meaning</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>concurrency</code></td>
                <td><code>1</code></td>
                <td>Simultaneous generations. Each additional slot loads another model copy.</td>
              </tr>
              <tr>
                <td><code>queue-depth</code></td>
                <td><code>0</code></td>
                <td>Extra requests admitted to wait. Does not increase generation speed.</td>
              </tr>
              <tr>
                <td><code>admission-timeout</code></td>
                <td><code>3m</code></td>
                <td>Maximum wait to enter a full queue or take a free slot.</td>
              </tr>
              <tr>
                <td><code>cpu-threads</code></td>
                <td><code>0</code></td>
                <td>Use the library default. Set a positive count to override it.</td>
              </tr>
            </tbody>
          </table>
          <p>In this example a fourth request can wait up to three minutes <strong>to enter</strong> the queue. Even with <code>queue-depth: 0</code>, callers can wait for admission. The separate <code>--inference-timeout</code> (default <code>60m</code>) covers the entire POST, including waits and generation.</p>
          <p>Download size is not a RAM or VRAM estimate. Start with one slot. The server normally retains up to ten models per backend with no idle expiry. The backends share a memory budget, but Malina can evict only its own idle models. An idle language model can still prevent an image model from loading. See <a href="https://www.kronkai.com/manual#84-model-pool-and-resource-budgets">Model Pool and Resource Budgets</a>.</p>
          <h3 id="195-browser-ui">19.5 Browser UI</h3>
          <ol>
            <li>Open <code>http://localhost:11435/admin/</code>. Check <strong>Malina → Libs → Manage</strong> and <strong>Malina → Models → List</strong>. Choose <strong>Pull</strong> if the model is missing.</li>
            <li>Open <strong>Apps → Image Generator</strong>. Select an installed generation model. Changing models resets <strong>Steps</strong> and <strong>CFG scale</strong> to the API defaults.</li>
            <li>Choose <strong>Text to image</strong> and describe the result, or <strong>Image to image</strong>, upload a PNG or JPEG and describe the change. The browser selects the mode automatically when a bundle supports only one operation.</li>
            <li>Leave <strong>Size</strong> on <strong>Automatic</strong> or choose an output size. Open <strong>Generation settings</strong> to adjust sampling, seed and, where available, edit strength.</li>
            <li>Choose <strong>Generate Image</strong> or <strong>Transform Image</strong>. Check the dimensions beside the result and choose <strong>Download PNG</strong> to save it.</li>
          </ol>
          <p>The progress panel follows this request only. An indeterminate bar means the total is not known yet. <strong>Cancel generation</strong> asks the server to stop. The slot may remain busy until the current operation stops.</p>
          <h3 id="196-image-generation-and-editing-api">19.6 Image Generation and Editing API</h3>
          <p>The <code>/v1/images/</code> routes are public in <code>open</code> and <code>management</code> modes. <code>authenticated</code> requires a valid token. <code>full-protected</code> also requires the <code>image-generations</code> grant. For protected requests, add <code>-H "Authorization: Bearer $KRONK_TOKEN"</code> to each <code>curl</code> command below.</p>
          <h4 id="generate-and-save-a-png">Generate and save a PNG</h4>
          <p>Send JSON to <code>POST /v1/images/generations</code>. These shell examples use <code>jq</code> and <code>base64</code> to save just the PNG rather than print the encoded image.</p>
          <pre className="code-block"><code className="language-shell">{`curl -fsS http://localhost:11435/v1/images/generations \\
  -H 'Content-Type: application/json' \\
  -d '{
    "model": "sd-1.5",
    "prompt": "A lighthouse during a thunderstorm",
    "size": "512x512",
    "steps": 20,
    "cfg_scale": 7,
    "seed": 42,
    "response_format": "b64_json"
  }' -o generation.json &&
jq -er '.data[0].b64_json' generation.json | base64 -d > lighthouse.png`}</code></pre>
          <p>The response contains <code>created</code> (Unix seconds) and a one-element <code>data</code> array. Inspect the dimensions and seed without displaying the image data:</p>
          <pre className="code-block"><code className="language-shell">{`jq '.data[0] | {width, height, seed}' generation.json`}</code></pre>
          <p>Expect <code>width</code> and <code>height</code> of <code>512</code> and <code>seed</code> of <code>42</code>. The response echoes the requested seed, including <code>-1</code> for random selection. It does not reveal the random seed used. Set a fixed seed to compare settings. Changing models, libraries or hardware can change the result even with the same seed.</p>
          <h4 id="request-fields">Request fields</h4>
          <p>Use these fields for either operation. Generation rejects unknown JSON fields.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Field</th>
                <th>Default</th>
                <th>Accepted values</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>model</code></td>
                <td>Required</td>
                <td>Installed bundle ID for the operation</td>
              </tr>
              <tr>
                <td><code>prompt</code></td>
                <td>Required</td>
                <td>Nonblank description or editing instruction</td>
              </tr>
              <tr>
                <td><code>negative_prompt</code></td>
                <td>Empty</td>
                <td>Features to avoid. Neither prompt may contain a NUL character.</td>
              </tr>
              <tr>
                <td><code>size</code></td>
                <td>Automatic</td>
                <td><code>WIDTHxHEIGHT</code>, 64–1024 each, multiples of 8 unless stricter rules apply below</td>
              </tr>
              <tr>
                <td><code>steps</code></td>
                <td>By bundle</td>
                <td>Integer from 1 to 1,000. See <a href="#193-manage-model-bundles">bundle defaults</a>.</td>
              </tr>
              <tr>
                <td><code>cfg_scale</code></td>
                <td>By bundle</td>
                <td>Positive finite number. See <a href="#193-manage-model-bundles">bundle defaults</a>.</td>
              </tr>
              <tr>
                <td><code>seed</code></td>
                <td><code>-1</code></td>
                <td>Signed 64-bit integer. Use <code>-1</code> for a random result.</td>
              </tr>
              <tr>
                <td><code>n</code></td>
                <td><code>1</code></td>
                <td>One image only. Zero also selects the default.</td>
              </tr>
              <tr>
                <td><code>response_format</code></td>
                <td><code>b64_json</code></td>
                <td>Base64 PNG only. No URL output.</td>
              </tr>
              <tr>
                <td><code>stream</code></td>
                <td><code>false</code></td>
                <td><code>true</code> for <a href="#197-progress-and-administration">progress and result events</a></td>
              </tr>
              <tr>
                <td><code>user</code></td>
                <td>Empty</td>
                <td>Optional string. Does not select a model or grant access.</td>
              </tr>
            </tbody>
          </table>
          <p>Omit <code>size</code> for automatic sizing. Text generation defaults to <code>512x512</code>. MiniT2I accepts only <code>512x512</code>. Both Mage-Flow bundles require multiples of 16.</p>
          <h4 id="edit-an-image">Edit an image</h4>
          <p>Send <code>multipart/form-data</code> to <code>POST /v1/images/edits</code>. This example uses the PNG from the previous request. The response has the same JSON format.</p>
          <pre className="code-block"><code className="language-shell">{`curl -fsS http://localhost:11435/v1/images/edits \\
  -F model=sd-1.5 \\
  -F prompt='A watercolor illustration at sunset' \\
  -F image=@lighthouse.png \\
  -F strength=0.6 \\
  -F steps=20 -o edit.json &&
jq -er '.data[0].b64_json' edit.json | base64 -d > watercolor.png`}</code></pre>
          <p>Supply one PNG or JPEG in <code>image</code>. The file limit is 25 MiB, the entire multipart body limit is 26 MiB and the decoded image limit is 33,554,432 pixels. The server determines output dimensions and uses the upload differently depending on the model:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Workflow</th>
                <th>How the upload is used</th>
                <th>Output alignment</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Standard image-to-image</td>
                <td>Resizes the source to the output size and uses it as the starting image.</td>
                <td>8 pixels</td>
              </tr>
              <tr>
                <td><code>moss-image-edit-hq</code></td>
                <td>Resizes the source for the bundled editing workflow. No strength control.</td>
                <td>16 pixels</td>
              </tr>
              <tr>
                <td><code>mage-flow-edit-turbo</code></td>
                <td>Uses the source as a reference for the instruction. No strength control.</td>
                <td>16 pixels</td>
              </tr>
              <tr>
                <td><code>flux2-klein-4b</code>, <code>flux2-klein-base-4b</code></td>
                <td>Use the source as a reference for the instruction. No strength control.</td>
                <td>8 pixels</td>
              </tr>
            </tbody>
          </table>
          <p>For standard edits, <code>strength</code> defaults to <code>0.75</code>. Use a finite number greater than 0 and at most 1. Lower values retain more of the original. Omit <code>strength</code> for MOSS Image Edit HQ and reference edits.</p>
          <p>With automatic sizing, the server scales down proportionally to fit within 1024×1024, then rounds each side down to the required multiple. For example, 1600×901 becomes 1024×576 with SD 1.5. A 139×119 source becomes 128×112 with MOSS Image Edit HQ or Mage-Flow Edit Turbo. If a side falls below 64 pixels, crop or resize the source first.</p>
          <p>An explicit <code>size</code> must already be aligned. It can stretch a standard or MOSS edit if the proportions differ. For reference edits it sets the output size, not the reference size. The server scales the reference down only if a side exceeds 1024 pixels.</p>
          <h3 id="197-progress-and-administration">19.7 Progress and Administration</h3>
          <h4 id="follow-one-request">Follow one request</h4>
          <p>Set <code>"stream": true</code> in generation JSON or add <code>-F stream=true</code> to an edit. Use <code>curl -N</code> to see server-sent events as they arrive. This example saves the stream, including the large final image, to <code>generation.sse</code>:</p>
          <pre className="code-block"><code className="language-shell">{`curl -NsS http://localhost:11435/v1/images/generations \\
  -H 'Content-Type: application/json' \\
  -d '{"model":"sd-1.5","prompt":"A lighthouse at dusk","stream":true}' \\
  -o generation.sse`}</code></pre>
          <p>The POST returns <code>text/event-stream</code> instead of a single JSON document. Each named event has a JSON <code>data</code> payload:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Event</th>
                <th>Meaning</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>progress</code></td>
                <td><code>scope: "request"</code>, <code>status: "progress"</code>, <code>step</code>, <code>steps</code> and <code>percent</code> for current work</td>
              </tr>
              <tr>
                <td><code>result</code></td>
                <td>The complete image response, including <code>data[0].b64_json</code></td>
              </tr>
              <tr>
                <td><code>error</code></td>
                <td>Generation failed. Check <code>error.code</code>, <code>error.type</code> and <code>error.message</code>.</td>
              </tr>
            </tbody>
          </table>
          <p>Progress can include <code>stage</code>, <code>detail</code>, <code>unit</code> and <code>sample_pass</code>. A total of <code>steps: 0</code> means unknown. The total can differ from the requested sampling steps or change between stages. A stage reaching 100% does not mean the PNG is ready. Wait for <code>result</code>. Errors before streaming starts, including input validation failures, use HTTP errors. Closing the POST requests cancellation.</p>
          <h4 id="watch-server-wide-sampling">Watch server-wide sampling</h4>
          <pre className="code-block"><code className="language-shell">{`curl -N http://localhost:11435/v1/images/events`}</code></pre>
          <p>This separate stream sends an initial <code>connected</code> status, then unnamed events with <code>scope: "global"</code>, <code>status: "progress"</code>, <code>step</code>, <code>steps</code>, <code>percent</code> and <code>seconds_per_step</code>. It reports sampling across all requests, not loading stages or individual results. Closing this stream stops monitoring, not generation. Neither stream provides preview images.</p>
          <h4 id="manage-the-server-installation">Manage the server installation</h4>
          <p>The <code>/v1/malina/</code> routes require administrator access except in <code>open</code> mode. This includes listing installed models, even when image generation is public.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Method and path</th>
                <th>Purpose</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>GET /v1/malina/libs</code></td>
                <td>Inspect the selected library installation.</td>
              </tr>
              <tr>
                <td><code>GET /v1/malina/libs/integrity</code></td>
                <td>Verify that installation.</td>
              </tr>
              <tr>
                <td><code>GET /v1/malina/libs/combinations</code></td>
                <td>List supported platforms.</td>
              </tr>
              <tr>
                <td><code>GET /v1/malina/libs/installs</code></td>
                <td>List installed libraries.</td>
              </tr>
              <tr>
                <td><code>POST /v1/malina/libs/pull</code></td>
                <td>Install for the host or specify <code>os</code>, <code>arch</code> and <code>processor</code> together as query parameters.</td>
              </tr>
              <tr>
                <td><code>DELETE /v1/malina/libs/installs</code></td>
                <td>Remove the installation named by <code>os</code>, <code>arch</code> and <code>processor</code> query parameters.</td>
              </tr>
              <tr>
                <td><code>GET /v1/malina/models</code></td>
                <td>List installed bundles, sizes and supported image operations.</td>
              </tr>
              <tr>
                <td><code>GET /v1/malina/models/catalog</code></td>
                <td>List available bundles, files, licenses and access restrictions.</td>
              </tr>
              <tr>
                <td><code>POST /v1/malina/models/pull</code></td>
                <td>Download a bundle with a JSON body such as <code>&#123;"source":"sd-1.5"&#125;</code>.</td>
              </tr>
              <tr>
                <td><code>DELETE /v1/malina/models/&#123;model&#125;</code></td>
                <td>Remove a bundle by ID.</td>
              </tr>
            </tbody>
          </table>
          <p>For example, to see which installed bundles can generate or edit images:</p>
          <pre className="code-block"><code className="language-shell">{`curl -fsS http://localhost:11435/v1/malina/models |
  jq '.models[] | {id, basic_text_to_image, image_to_image}'`}</code></pre>
          <h3 id="198-limitations-and-developer-resources">19.8 Limitations and Developer Resources</h3>
          <p>The catalog includes more than the server can run. A successful pull means the files are installed, not that the bundle works with <code>/v1/images/</code>. Image Generator lists only installed bundles with <code>basic_text_to_image</code> or <code>image_to_image</code> enabled.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Bundle</th>
                <th>Availability outside the image API</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>controlnet-canny-sd1.5</code>, <code>controlnet-union-sdxl</code>, <code>z-image-turbo-controlnet-union</code></td>
                <td>SDK only. Guide generation with a control image.</td>
              </tr>
              <tr>
                <td><code>adetailer-face-yolov8n</code></td>
                <td>SDK only. Refine faces with SD 1.5.</td>
              </tr>
              <tr>
                <td><code>animatediff-sd1.5</code>, <code>wan2.1-t2v-1.3b</code>, <code>wan2.2-s2v-14b</code></td>
                <td>SDK only. Generate video from text or use audio-conditioned Wan S2V.</td>
              </tr>
              <tr>
                <td><code>realesrgan-x4-anime</code></td>
                <td>SDK only. Upscale an image with Real-ESRGAN.</td>
              </tr>
              <tr>
                <td><code>kandinsky-imagesr-2.0</code>, <code>kandinsky-imagesr-2.0-int8</code>, <code>kandinsky-imagesr-2.0-flash</code></td>
                <td>SDK only. Enhance or enlarge an image with <code>malina.UpscaleKandinsky</code>.</td>
              </tr>
              <tr>
                <td><code>nucleus-image</code>, <code>fastwan2.2-ti2v-5b</code></td>
                <td>Download only. Neither the Kronk SDK nor the server offers these workflows.</td>
              </tr>
            </tbody>
          </table>
          <p>SDXL Union requires a prepared control image and an explicit task: pose, depth, scribble, Canny edges, surface normals or segmentation. Selecting a task does not prepare the input. The SD 1.5 Canny bundle needs no task selection. ADetailer inpainting and AnimateDiff output dimensions must be multiples of 64. AnimateDiff does not accept image or audio conditioning.</p>
          <p><strong>Video.</strong> For <code>wan2.1-t2v-1.3b</code>, pass <code>model.WithWan21T2V()</code> with the bundle's diffusion, T5XXL and VAE paths to <code>malina.NewWithContext</code>. Supply only text. Use dimensions divisible by 16 and one frame plus groups of four. The SDK uses Euler, CFG 6 and flow shift 3. For example, with a loaded handle:</p>
          <pre className="code-block"><code className="language-go">{`p := model.NewVideoParams()
p.Prompt = "A red sailboat crossing a blue lake"
p.Width, p.Height = 432, 256
p.Frames, p.FPS, p.Steps = 33, 16, 20
video, err := handle.GenerateVideo(ctx, p)
if err != nil {
    return err
}
return model.SaveAVI("sailboat.avi", video.Frames, video.FPS, 90)`}</code></pre>
          <p>Wan 2.1 honors the requested FPS. Wan S2V outputs 16 fps and now uses Metal for both text and audio encoding on Apple Silicon. Use the returned FPS for playback. Video results can include audio, but Motion-JPEG AVI is video-only.</p>
          <p><strong>ImageSR.</strong> After <code>malina.Init</code>, pass the installed bundle's paths and an <code>image.Image</code> up to 1024×1024. Set <code>Flash</code> only for the Flash transformer. Scale 1 enhances at the original size, while 2 and 4 enlarge. Creativity ranges from 0 to 8 and defaults to 4 when omitted. Higher values allow more changes. Memory use grows with output area even with tiling.</p>
          <pre className="code-block"><code className="language-go">{`result, err := malina.UpscaleKandinsky(ctx, input, model.KandinskyParams{
    DiffusionModelPath: manifest.Files[models.RoleDiffusion.String()],
    VAEPath: manifest.Files[models.RoleVAE.String()],
    Flash: manifest.Bundle == models.BundleKandinskyImageSR20Flash,
    Scale: 2, Creativity: new(0),
})`}</code></pre>
          <p>On success, <code>result.Image</code> and <code>result.GenerationInfo</code> remain valid after the call. <code>malina.NewUpscaler</code> accepts ESRGAN weights only.</p>
          <p><strong>SDK loading and attention.</strong> <code>model.WithPreloadModels(true)</code> loads generic generation components during construction without sampling. It does not force GPU placement. Dedicated workflows such as AnimateDiff and ADetailer still load on execution. Batched CFG now defaults to enabled on Metal too. Use <code>model.WithBatchedCFG(false)</code> to disable it. <code>model.WithAttentionType</code> accepts <code>auto</code>, <code>flash</code>, <code>off</code> or per-module settings such as <code>auto,diffusion=sage2,vae=off</code>. Sage variants, INT8, Sol and Spark require a compatible diffusion backend. Leave the type empty to retain legacy Flash and Sage flags.</p>
          <p>For direct SDK use, set <code>Steps</code> and <code>CFGScale</code> explicitly to match the table. Both Klein bundles use <code>DiffusionModelPath</code>, <code>LLMPath</code> and <code>VAEPath</code>. Supply <code>RefImages</code> for editing and leave <code>InitImage</code> unset. For Mage-Flow, set <code>DiffusionModelPath</code>, <code>LLMPath</code> and <code>VAEPath</code>. For editing, also set <code>LLMVisionPath</code> and supply <code>RefImages</code> instead of <code>InitImage</code>. For MiniT2I, set <code>DiffusionModelPath</code> and point <code>T5XXLPath</code> at FLAN-T5 Large. Leave <code>VAEPath</code> empty. Kronk does not expose embedded media metadata inspection.</p>
          <p>The server does not accept masks, multiple reference uploads, video inputs or arbitrary generation scripts. A prompt containing a path or URL does not upload an image. Use the multipart edit endpoint. For SDK-specific options, see the Malina and Malina Model references in the browser's SDK documentation. The SDK is experimental and its interface may change.</p>
          <h3 id="199-troubleshooting">19.9 Troubleshooting</h3>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Symptom</th>
                <th>What to check</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Startup stops during installation or verification</td>
                <td>Run <code>kronk malina libs --local</code> on the server host. Check the version and path, remove unintended path overrides and restart. Keep verification enabled.</td>
              </tr>
              <tr>
                <td>Server runs but images are unavailable</td>
                <td>Check startup logs for a disabled backend, unsupported runtime or initialization failure. Check <code>kronk malina libs --list-combinations --local</code> and driver compatibility. Restart after repairs.</td>
              </tr>
              <tr>
                <td>Files exist but Image Generator has no model</td>
                <td>Compare <code>kronk malina model list --local</code> with <code>GET /v1/malina/models</code>. Check the server user, data root and image operation flags. Reload the page after a CLI download.</td>
              </tr>
              <tr>
                <td>A model download returns 401 or 403</td>
                <td>Check license acceptance and the Hugging Face read token on the downloading machine. For a Kronk management route, check administrator access instead.</td>
              </tr>
              <tr>
                <td>The request is rejected</td>
                <td>Check the bundle ID, nonblank prompt, output alignment and upload limits. Use <code>/v1/images/edits</code> for MOSS Image Edit HQ. Remove unsupported JSON fields.</td>
              </tr>
              <tr>
                <td>The edit looks stretched or changes too much</td>
                <td>Try automatic sizing. For standard edits, reduce <code>strength</code>. For reference edits, describe what should stay the same.</td>
              </tr>
              <tr>
                <td>Images are black or white, or logs report NaN</td>
                <td>Check the pinned runtime and bundle settings. Record the processor, bundle, dimensions, steps, CFG and fixed seed when reporting the problem.</td>
              </tr>
              <tr>
                <td>Requests time out or the model will not load</td>
                <td>Check active requests and available memory. Unload unused models and try one slot and a smaller image. A deeper queue cannot free memory.</td>
              </tr>
              <tr>
                <td>Progress reaches 100% but no PNG appears</td>
                <td>Check the POST for a final <code>result</code> or <code>error</code>. Global progress cannot identify your request.</td>
              </tr>
            </tbody>
          </table>
          <p>See <a href="https://www.kronkai.com/manual#157-diagnosing-performance-and-availability">Chapter 15</a> for logs, metrics and checks that distinguish a running server from one that can serve your request.</p>
          <hr />
          <p>Next: <a href="https://www.kronkai.com/manual#chapter-20-developer-guide">Chapter 20: Developer Guide</a></p>
          <h2 id="chapter-20-developer-guide">Chapter 20: Developer Guide</h2>
          <h3 id="201-how-to-use-this-guide">20.1 How to Use This Guide</h3>
          <p>This chapter is a durable orientation guide for contributors and coding agents. It describes ownership boundaries, lifecycle contracts, and the smallest useful checks for common changes. It intentionally does not narrate every function, reproduce private structures, or freeze today's source layout at the individual-file level.</p>
          <h4 id="2011-source-of-truth-hierarchy">20.1.1 Source-of-truth hierarchy</h4>
          <ol>
            <li>Read the root <code>AGENTS.md</code> and any instructions scoped to the paths you will change. More specific guidance applies within its subtree.</li>
            <li>Check the current owner, its callers and focused tests for actual behavior. For generated material, inspect the authored input and generator first.</li>
            <li>Use the Make targets, hooks and workflows for current build, CI and release procedures. Check prerequisites and side effects before invoking them.</li>
            <li>Use this chapter to locate those sources and identify the contracts at risk. Use Chapters 1–19 for the behavior users expect to see.</li>
          </ol>
          <h4 id="2012-a-productive-agent-loop">20.1.2 A productive agent loop</h4>
          <p>Start with a concrete outcome and a counterexample. For instance, if two callers wait for one cold model, cancelling one caller must leave the other able to use the model. Locate the owner of the shared load, then trace the two callers back to their independent deadlines. A test that only acquires a warm model cannot distinguish a correct change from one that cancels both callers.</p>
          <p>Change the owner, verify the observable result and inspect cleanup after failure. If implementation and documentation disagree, establish which contract the task authorizes you to change before modifying either.</p>
          <h3 id="202-task-to-owner-and-verification-map">20.2 Task-to-Owner and Verification Map</h3>
          <p>Start in the row that owns the decision. If the change crosses a boundary, add one check at the caller that can observe the difference. Apply the package checks in <a href="#209-verification-for-llm-agents">§20.9</a> to Go changes.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Change</th>
                <th>Start with</th>
                <th>Smallest useful check</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>CLI flags or output</td>
                <td><code>cmd/kronk</code> and the corresponding <code>sdk/tools</code> manager</td>
                <td>Test flag translation and a safe invocation. Compare local and server modes where both exist.</td>
              </tr>
              <tr>
                <td>Model or server settings</td>
                <td>Backend config, <code>sdk/tools/modelconfig</code>, server configuration and <code>cmd/kronk/config</code></td>
                <td>Follow an omitted and an explicit value from configuration to the resolved model. Check interactive questions.</td>
              </tr>
              <tr>
                <td>Route, grant or error</td>
                <td><code>cmd/server/app/domain</code>, <code>app/sdk/mid</code> and <code>app/sdk/errs</code> under <code>cmd/server</code></td>
                <td>Exercise the bound route with valid, invalid and unauthorized input.</td>
              </tr>
              <tr>
                <td>Response shape or streaming</td>
                <td>Follow the response writer to the domain or public SDK</td>
                <td>Compare status, headers, records and terminal behavior, including failure after the first write.</td>
              </tr>
              <tr>
                <td>Server startup</td>
                <td><code>cmd/server/api/services</code></td>
                <td>Check configuration and service composition, then build the affected service.</td>
              </tr>
              <tr>
                <td>MCP</td>
                <td><code>mcpapp</code> and embedded or standalone service configuration</td>
                <td>Check discovery and authentication through the service.</td>
              </tr>
              <tr>
                <td>Language model API</td>
                <td><code>sdk/kronk</code></td>
                <td>Test the public call and its streaming counterpart where available.</td>
              </tr>
              <tr>
                <td>Scheduling, caching or speculation</td>
                <td><code>sdk/kronk/model</code></td>
                <td>Exercise two distinct sequences, cancel one and reuse its slot. Check the survivor.</td>
              </tr>
              <tr>
                <td>Parser</td>
                <td>Family under <code>sdk/kronk/model/internal/parsers</code> and model selection</td>
                <td>Compare complete and fragmented input, including literal delimiter text.</td>
              </tr>
              <tr>
                <td>Persistence</td>
                <td><code>sdk/kronk/imc</code>, the model and the chosen storage backend</td>
                <td>Exercise an exact restore, incompatible input, interrupted save and revision conflict.</td>
              </tr>
              <tr>
                <td>Loading or eviction</td>
                <td>Affected typed pool, <code>sdk/pool/engine</code> and its resource manager</td>
                <td>Check shared acquisition, a failed load, active eviction refusal and reservation balance.</td>
              </tr>
              <tr>
                <td>Transcription or translation</td>
                <td><code>audioapp</code> and <code>sdk/bucky</code></td>
                <td>Check input limits and state release after cancellation.</td>
              </tr>
              <tr>
                <td>Speech synthesis</td>
                <td><code>audioapp</code> and <code>sdk/kronk</code></td>
                <td>Check voice validation, output format and missing encoder behavior.</td>
              </tr>
              <tr>
                <td>Image generation or editing</td>
                <td><code>imageapp</code> and <code>sdk/malina</code></td>
                <td>Check bundle requirements, cancellation and subsequent context use.</td>
              </tr>
              <tr>
                <td>BUI or manual</td>
                <td>BUI source or <code>.manual</code></td>
                <td>Check the affected page and anchors, then the embedded build when in scope.</td>
              </tr>
              <tr>
                <td>Packaging or CI</td>
                <td>Workflow, build target and deployment owner in <a href="#2010-ci-release-containers-and-nix">§20.10</a></td>
                <td>Validate the affected artifact or job without publishing it.</td>
              </tr>
            </tbody>
          </table>
          <h3 id="203-repository-ownership-map">20.3 Repository Ownership Map</h3>
          <p><img src="https://raw.githubusercontent.com/ardanlabs/kronk/main/.manual/images/talk/02-kronk-architecture.svg" alt="Kronk architecture: application access, SDKs, bindings, native engines, and models" /></p>
          <h4 id="2031-commands-and-server">20.3.1 Commands and server</h4>
          <p><code>cmd/kronk</code> owns the installed CLI, process control, command defaults and the choice between local work and a server request. Put reusable catalog, library, download and device behavior in <code>sdk/tools</code> so both modes agree. A local command and a remote request may operate on different data roots.</p>
          <p>The interactive configuration tool consumes server setting metadata, but its model questions are authored separately. When adding a field, check the owning backend, the server's effective settings and what <code>kronk config</code> actually writes. A test that validates existing question names cannot detect a missing question. Use the root instructions for the current field, enum and device checklists.</p>
          <p>Under <code>cmd/server</code>, <code>api/services</code> composes dependencies, listeners and startup policy. <code>app/domain</code> owns routes and protocol adapters. <code>app/sdk</code> owns shared application middleware, authentication clients and error translation. <code>foundation</code> provides the underlying HTTP lifecycle and logging primitives. Keep application policy out of foundation and server dependencies out of SDKs.</p>
          <h4 id="2032-language-model-sdk-and-engine">20.3.2 Language-model SDK and engine</h4>
          <p><code>sdk/kronk</code> exposes a handle for one primary model. It owns public operations, admission, active-use accounting and shutdown. Draft resources belong to that model's lifecycle. Applications can use the handle without an HTTP server.</p>
          <p><code>sdk/kronk/model</code> owns execution: prompt planning, native contexts, sequence isolation, sampling, caching and selection of the appropriate model runtime. Family parsers, decision models, speech and speculation have separate concerns. Keep format inspection, device-memory estimates and instrumentation with their SDK owners instead of recreating them in client or server adapters.</p>
          <h4 id="2033-pools-and-shared-resources">20.3.3 Pools and shared resources</h4>
          <p><code>sdk/pool</code> gives the application access to the configured Kronk, Bucky and Malina pools. Each backend's <code>pool</code> package translates a model ID and settings into a load plan, handle, status and unload operation. Check both service wiring and typed defaults before inferring what a standalone caller will receive.</p>
          <p><code>sdk/pool/engine</code> owns shared acquisition, residency, invalidation, expiration and eviction policy. Its resource manager accounts for RAM and device reservations across backends. Entry limits and eviction candidates belong to each typed pool. A common budget does not make an idle model in another pool an eviction candidate.</p>
          <h4 id="2034-bucky-malina-tools-ui-examples-and-deployment">20.3.4 Bucky, Malina, tools, UI, examples, and deployment</h4>
          <p>Keep native Whisper work in Bucky and diffusion work in Malina. Their managers under <code>sdk/tools</code> own installation and model discovery. See <a href="#208-audio-and-image-lifecycles">§20.8</a> for the differences between sharing weights, reserving worker capacity and holding a native context.</p>
          <p>The BUI under <code>cmd/server/api/frontends/bui</code> consumes the server API. <code>examples</code> is a separate Go module that exercises public SDKs without server internals. Both examples and public API comments feed generated documentation alongside the CLI and <code>.manual</code>. Deployment material lives under <code>zarf</code>; workflows own the supported build and publication matrix.</p>
          <h3 id="204-developer-setup-and-daily-commands">20.4 Developer Setup and Daily Commands</h3>
          <p>Run commands from the repository root unless noted. <code>.go-version</code> pins the toolchain and <code>go.mod</code> declares the minimum Go version. Their major and minor versions must agree. Check the examples module separately when changing a dependency visible to examples.</p>
          <pre className="code-block"><code className="language-shell">{`./.github/scripts/check-go-version.sh
go build -o /dev/null ./cmd/kronk`}</code></pre>
          <p>The build checks compilation without replacing your installed CLI. To install the checkout, use <code>go install ./cmd/kronk</code>. Use <code>make help</code> to find current targets. Inspect the server target before comparing it with an installed CLI: development targets can select repository configuration and environment files.</p>
          <p><code>make setup</code> configures the repository hooks. The pre-commit hook regenerates documentation, builds the BUI and can refresh Nix dependency data. It stages the BUI directory and embedded assets, which can include unrelated frontend edits. Check the working tree and index before a partial commit.</p>
          <h4 id="native-windows-development">Native Windows development</h4>
          <p>Use Windows PowerShell 5.1 or later from the repository root. With Go and Git on your PATH, you can install the CLI and pinned libraries and start the server without Make, Bash or WSL:</p>
          <pre className="code-block"><code className="language-powershell">{`.\\pwr.ps1 help
.\\pwr.ps1 install-libraries
.\\pwr.ps1 kronk-diagnose
.\\pwr.ps1 kronk-server`}</code></pre>
          <p>The development server uses <code>zarf/kms/model_config.yaml</code>. Use <code>kronk-server-llama-log</code> instead for llama.cpp logs, or <code>kronk-server-detach</code> to run in the background. Use <code>kronk-server-logs</code> to follow its output and <code>kronk-server-stop</code> to stop it. Run <code>.\pwr.ps1 kronk-config</code> for interactive configuration.</p>
          <p>Choose a focused test before downloading the full test set:</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>PowerShell target</th>
                <th>What it installs and runs</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>test-bucky</code></td>
                <td>Installs Whisper, the tiny model and voice activity detector, then runs the transcription tests.</td>
              </tr>
              <tr>
                <td><code>test-speech</code></td>
                <td>Installs libraries and runs speech tests. Run <code>install-speak-models</code> first for the speech bundles.</td>
              </tr>
              <tr>
                <td><code>test-decision</code></td>
                <td>Installs and tests the local decision model set.</td>
              </tr>
              <tr>
                <td><code>test-malina</code></td>
                <td>Installs the image library and all runnable image and video bundles, then runs SDK and server tests.</td>
              </tr>
            </tbody>
          </table>
          <p>Both <code>make test-malina</code> and <code>.\pwr.ps1 test-malina</code> run <code>install-test-malina</code> first. The initial download can be large. To test only installed bundles with Make, use <code>make -o install-test-malina test-malina</code> with the pinned library and <code>sd-1.5</code> already installed.</p>
          <p>PowerShell mirrors the installation, development, server, CLI, example and agent targets. When changing those targets, run <code>.\.github\scripts\check-powershell.ps1</code> to check registration, help and example paths without downloading models. Windows CI runs the same check.</p>
          <h4 id="2041-native-library-compatibility-and-sdk-initialization">20.4.1 Native-library compatibility and SDK initialization</h4>
          <p>Treat the binding, pinned native library and backend as a tested set. Check the root and examples modules, installer defaults, README compatibility table, container variants and Nix dependencies together. A successful Go build cannot establish native ABI compatibility.</p>
          <p>Resolve, install and verify the selected library before creating a model. Initialize the SDK with that resolved library path so initialization cannot silently choose a different bundle. Keep library setup separate from model download. Reproduce failures with the same backend, device and model variant before attributing them to scheduling or sampling.</p>
          <h4 id="2042-server-adversarial-probes">20.4.2 Server adversarial probes</h4>
          <p>Probes exercise a running service and can consume substantial model time. They are separate from focused package checks. Agents need an explicit request and permission before running reliability tools. Follow the repository's probing guidance for the target, workload and evidence to retain.</p>
          <p>For a maintainer investigation, <code>.tools/adversarial</code> owns the HTTP contract probes and their result format. Check the harness help and the corresponding Make target before selecting a tier. Confirm the server, model, credentials and whether the harness or the operator owns shutdown. Avoid sending test traffic to an unspecified server.</p>
          <h5>Triaging the findings</h5>
          <p>Distinguish a failed assertion, incomplete coverage and a run that never started. Compare the saved request and response with the contract, then correlate server logs before repeating a costly run. A probe finding can originate in the expectation, transport, model, binding or native backend. Keep captures private and redact credentials, prompts and media before sharing.</p>
          <h3 id="205-request-and-model-lifecycle">20.5 Request and Model Lifecycle</h3>
          <h4 id="2051-server-request-flow">20.5.1 Server request flow</h4>
          <pre className="code-block"><code className="language-text">{`Request and cancellation context
  ↓
HTTP lifecycle and application middleware  → access, deadlines, tracing
  ↓
Domain route                              → protocol and model selection
  ↓
Application pool and typed backend         → residency and memory budget
  ↓
One-model handle                          → admission and active use
  ↓
Model runtime                             → native execution and isolation
  ↓
SDK or domain response writer             → one response or terminal stream`}</code></pre>
          <p>This is the inference path. Administrative routes and direct SDK calls enter at different boundaries. A request waiting for a cold load, an admitted request waiting for execution and a stream blocked on delivery hold different resources. Before changing a timeout, identify which wait it bounds and who releases each resource if the caller leaves.</p>
          <h4 id="2052-typed-pool-acquisition-loading-and-eviction">20.5.2 Typed pool acquisition, loading, and eviction</h4>
          <p>Resolve the backend configuration once for planning and loading. Concurrent acquisitions of the same key share work. Cancelling one waiter must not cancel the shared load for other callers. Reserve the plan before native loading and publish only a fully initialized, validated handle. If a load fails validation or finishes after shutdown, clean up the unpublished handle and reservation.</p>
          <p>Distinguish a model that can never fit the budget from temporary pressure. Eviction can only help if idle candidates release the resources the new plan needs. A handle returned by a lookup is not a separate lease. Recheck active use before unloading, including on explicit invalidation.</p>
          <p>An asynchronous invalidation can return before cleanup finishes. A synchronous one reports the outcome. If unload fails, restore the entry and retain its reservation. Do not report available memory while the backend still owns it.</p>
          <h4 id="2053-semaphore-lifetime-and-cancellation">20.5.3 Semaphore lifetime and cancellation</h4>
          <p>Admission limits operations on one handle. A permit lasts through the return of a synchronous operation or terminal cleanup of a stream. Returning a stream to the caller does not release capacity. Track active use across the operation so eviction cannot destroy a context that is still in use.</p>
          <p>Propagate cancellation into waits, execution and delivery. Release each owned permit, counter, reservation and worker exactly once, including early errors. The producer owns completion of its output. A consumer that stops reading must signal cancellation so a blocked send cannot strand the operation.</p>
          <p>Channel closure alone does not establish success for synchronous <code>Chat</code>. Require a finish reason. If the channel closes without one, return the context error when available, otherwise report an incomplete response.</p>
          <p>Coordinate unload with admission and outstanding work. A caller's deadline does not prove that native work has stopped. Check the backend's shutdown contract before reusing a handle or releasing its memory budget.</p>
          <h4 id="2054-batch-slots-and-sequence-isolation">20.5.4 Batch slots and sequence isolation</h4>
          <p><img src="https://raw.githubusercontent.com/ardanlabs/kronk/main/.manual/images/talk/08-wait-for-execution-slot.svg" alt="How two requests move from prefill to generation and how non-MTP and MTP batch sizing supports them" /></p>
          <p>A generation slot owns one active job at a time. Its sequence ID isolates native state inside a shared context. Preserve the mapping from every input token and media position to its sequence and from every output row to its job. Test unequal prompt lengths and completion times so a swapped index is visible.</p>
          <p>If a stream send would block, park that slot and let the batch loop continue with other slots. The delivery worker owns only the unsent responses from the current round. Deliver them in order, including tool deltas, finish and usage. The batch loop retains the native state and keeps the slot assigned until the worker reports completion, cancellation or shutdown. Only then can the loop resume generation or finish the job and release the slot.</p>
          <p>Reset request-specific parser, sampler, proposal, media, cancellation and error state on reuse. Eligible successful text work can leave a resident sequence. Reuse requires an exact token prefix and aligned target and companion state. Cancellation and errors clear the affected state without disturbing other jobs. A failed shared decode must identify all affected jobs and prevent publication of partially advanced cache state.</p>
          <h4 id="2055-generation-versus-embedding-and-reranking-engines">20.5.5 Generation versus embedding and reranking engines</h4>
          <p>Embedding and reranking process complete inputs or query-document pairs on separate sequences. They do not consume generation slots. Keep result order, pooling and normalization independent of batching. Test a mixed-length batch against the individual inputs, including cancellation of one participant.</p>
          <p>One owner goroutine evaluates sequence batches on one context. Copy pooled outputs before the next evaluation. A cancelled caller can return while the owner is still running. If unload times out, retry with a fresh context; do not free the native batch or reopen admission in the meantime. Check token IDs against the vocabulary's special-token policy independently of batch comparisons. A native failure may terminate the process, so catching a decode error and retrying is not a safe compatibility test.</p>
          <h3 id="206-core-inference-invariants">20.6 Core Inference Invariants</h3>
          <h4 id="2061-imc-sessions-slots-and-external-storage">20.6.1 IMC sessions, slots, and external storage</h4>
          <p>An incremental message cache (IMC) session owns reusable input state. A slot owns execution. A session may move between slots, and the next job on a slot may belong to a different conversation. A matching ID or digest alone never authorizes reuse. Verify the complete rendered prefix, model compatibility, media plan and expected revision before restoring it.</p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>State</th>
                <th>Ownership and lifetime</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Working checkpoint</td>
                <td>The model publishes a stable input prefix and matching native snapshot together. A writer reserves the session across queueing, restore and publication.</td>
              </tr>
              <tr>
                <td>Resident sequence</td>
                <td>An idle slot can continue verified live state instead of restoring a less useful checkpoint. It does not own the session, sampler or request.</td>
              </tr>
              <tr>
                <td>Reasoning recovery point</td>
                <td>One partial checkpoint depends on the slot's live attention KV. Only a successfully delivered tool call or length stop transfers it from the request to the resident.</td>
              </tr>
              <tr>
                <td>System prefix</td>
                <td>The model retains immutable, independently rendered system prefixes in RAM. Readers restore into independent working state.</td>
              </tr>
              <tr>
                <td>Rollback point</td>
                <td>A RAM-only earlier boundary is usable only with its matching full checkpoint and required companion state.</td>
              </tr>
              <tr>
                <td>Persistent record</td>
                <td>An optional application-owned store holds a complete revision. The model decides whether it can be imported and restored.</td>
              </tr>
            </tbody>
          </table>
          <p><strong>Publication and borrowing.</strong> Keep a checkpoint hidden while metadata and bytes disagree. A restore borrows committed bytes read-only until the restore finishes. Exclude reset, import and replacement during that borrow. Do not retain a slice across preparation, commit, reset or close. Keep cache ownership and native decode synchronization separate. A read-only fork restores into its own sequence and never becomes a writer, even if its source disappears.</p>
          <p>The stable boundary precedes the generation tail. Prime repetition penalties and DRY from the complete logical prompt after restoring KV. Only rewind a resident suffix when the runtime can recover the earlier state. Recurrent, sliding-window and speculative state need a verified continuation boundary. Never derive a shorter native checkpoint by slicing serialized bytes.</p>
          <p><strong>Resident recovery.</strong> Treat the reasoning closer as a capture hint. Near a forced close, request capture early enough to allow for a verification round and a client trimming the last token. Wait until all slots finish verification. Require accepted token history and native positions to agree. Pair the target partial state with independent MTP draft state and a copy of the hidden row at that position. Count all three against the 96 MiB per-slot limit.</p>
          <p>Prefer direct continuation. For recovery, require an exact prefix through the saved position, stay within the stable input, leave the final logits token to decode and improve on the planned fallback. Under <code>decodeMu</code>, restore partial state over the matching live KV, remove the suffix and verify the final target and draft positions. Discard the point with the resident. Never replace the session's rollback point with a slot's recovery point.</p>
          <p><strong>Failure contracts differ by path.</strong></p>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Failure</th>
                <th>Required outcome</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Stale expected revision</td>
                <td>Treat as retryable contention. Leave the newer publication intact.</td>
              </tr>
              <tr>
                <td>Failed resident recovery</td>
                <td>Clear the slot's target and independent draft sequences before trying the original fallback. If cleanup fails, fail the request.</td>
              </tr>
              <tr>
                <td>Empty or partially restored session target snapshot</td>
                <td>Fail the request and invalidate the unusable state.</td>
              </tr>
              <tr>
                <td>Incomplete target snapshot during a text build, append or initial media build</td>
                <td>Invalidate that working checkpoint. Current generation can still continue if its live target is valid.</td>
              </tr>
              <tr>
                <td>Failed staged media advance</td>
                <td>Fail the advance and preserve the previous published anchor. An ordinary reassignment does not offer this guarantee.</td>
              </tr>
              <tr>
                <td>Missing optional System retention or external save</td>
                <td>Preserve valid working state and inference.</td>
              </tr>
            </tbody>
          </table>
          <p><strong>Rollback and companion state.</strong> An earlier partial checkpoint supplements the full snapshot. Restore the full state into the fork, recover the earlier recurrent or sliding-window state and remove the suffix there. Keep the parent intact. Require tested architecture support and matching positions. For MTP, pair the earlier hidden state with the correct target and any independent draft state. Reject incomplete pairs before reuse. A failed paired rollback must fail the request, even where an ordinary draft-only restore could fall back to the target. Shared target KV must never be serialized or restored a second time.</p>
          <p><strong>Memory accounting.</strong> Distinguish committed length from retained capacity. A metadata reset normally keeps the allocation. Reclamation requires sustained evidence from successful working publications and an exclusive reassignment to a shorter conversation. Evaluate target and draft allocations independently. Do not transfer the evidence to a new allocation, reclaim on failure or include System entries in this policy. Include partial state when measuring capacity.</p>
          <h5>Template stability and the System cache pool</h5>
          <p>Look for exact or append reuse in working sessions first. A template can change an earlier turn when the next message arrives. Only use an independently rendered, nonempty, eligible System prefix if it exactly prefixes the stable input. Protect it while restoring and never advance it with user content. Concurrent readers can seed separate working sessions from the same source. When testing, distinguish a working append, a System restart and a full rebuild.</p>
          <p><strong>Persistence.</strong> <code>sdk/kronk/imc</code> defines the store contract; <code>sdk/storage/disk</code> provides a backend. The application owns access, retention and store lifetime. Model unload must neither close a shared store nor delete saved records. Storage namespaces do not isolate in-memory matching within a shared model.</p>
          <p>Reserve a destination before import and keep storage I/O outside the cache lock. Discovery returns bounded summaries. Open the exact candidate revision, verify it and close the reader. A replaced revision can disappear between discovery and open. Never silently substitute a newer one.</p>
          <p>When persistence is enabled, keep the reservation through completion and the synchronous save so borrowed data remains valid. Publish the complete input, target, compatible draft and media together under a strictly increasing revision. A failed save must not expose partial data. Inspect an uncertain publication before retrying a conflict. System and rollback state stay in RAM. See <a href="https://www.kronkai.com/manual#57-configuration-and-persistence">Chapter 5</a> for the user-visible limits.</p>
          <h4 id="2062-prompt-plans-text-and-media">20.6.2 Prompt plans: text and media</h4>
          <p>The rendered plan, cache identity, accounting and native positions must agree. Media identity includes ordered content, sizing, projection and placement, even when the surrounding text is identical. Test a changed image, reordered parts and an unchanged prefix followed by new text.</p>
          <p>Use the media runtime's logical continuation positions. Embedding row counts alone cannot establish where the next token belongs. Consume or copy borrowed native outputs before another decode or projection can overwrite them. Replay projected embeddings with their positions and pair any independent draft snapshot with the same target boundary and hidden state.</p>
          <p>For a text-only suffix after a cached M-RoPE media prefix, queue the tokens for ordinary chunked text prefill. Decoding the entire suffix during slot setup would delay other slots. Start at the cached logical position and use the physical count of cached KV cells for prompt accounting.</p>
          <h4 id="2063-parser-registry-ownership">20.6.3 Parser registry ownership</h4>
          <p>The model owns the public parser contract, registration and selection. Custom factories registered before model loading take precedence in registration order. Built-ins follow, with the fallback last. Family packages own framing, reasoning and tool extraction without importing the parent model. Keep generic JSON repair independent of family recognition.</p>
          <p>Distinguish complete native control tokens from ordinary text spelling the same marker. Follow the loaded vocabulary and family's policy: a dedicated delimiter requires token provenance, while a text delimiter can span chunks. Preserve literal markers in argument data through final parsing. Treat end of generation separately from request-level stop truncation.</p>
          <p>Keep vocabulary policy across resets and clear request data. Compare streamed and complete output for split tags, partial JSON, literal marker text, tool arguments and the final flush. Include a second request on the same slot.</p>
          <h4 id="2064-responses-normalization">20.6.4 Responses normalization</h4>
          <p>The public Responses operations in <code>sdk/kronk</code> prepare a shallow copy of the request before chat validation. Normalization can mutate its working document. Do not depend on top-level changes appearing in the caller's map or assume a shallow copy isolates nested objects.</p>
          <p>Existing <code>messages</code> take precedence. Convert <code>input</code> only when <code>messages</code> is absent. Preserve validation of unsupported file inputs, tool choices and native Responses controls. Keep the original request metadata available when forming the response. Stream preparation requests usage without replacing the caller's top-level options.</p>
          <p>Check input-only and mixed requests, malformed tool output, reasoning and tool item order, stable stream indexes, final usage and token-limit termination. Compare public behavior with the working-document conversion separately.</p>
          <h4 id="2065-tracing-and-logging">20.6.5 Tracing and logging</h4>
          <p>Propagate the request context through acquisition, queueing, prefill, execution and delivery. Measure waits at their owner. Keep operation duration separate from engine timings and distinguish success, failure and cancellation. A successful-chat latency distribution cannot explain timeouts on its own.</p>
          <p>Keep metric labels bounded. Do not use request IDs, raw errors, prompts or media as labels. Avoid per-token spans and duplicate measurements at wrappers. Check whether logs contain sensitive input before forwarding them. Use <a href="https://www.kronkai.com/manual#152-prometheus-metrics">Chapter 15</a> for metric populations and the distinction between estimates, reservations and actual use.</p>
          <h4 id="2066-speculative-decoding-and-mtp">20.6.6 Speculative decoding and MTP</h4>
          <p><img src="https://raw.githubusercontent.com/ardanlabs/kronk/main/.manual/images/chapter-06/speculative-decoding.svg" alt="Speculative decoding proposal, target verification, acceptance, and state synchronization" /></p>
          <p>The target decides what becomes visible. A separate draft model owns its own context and KV. A multi-token prediction (MTP) head may use independent state or share target KV. A separate file alone does not imply independent memory. Use backend capabilities for planning, cleanup, snapshotting and rollback.</p>
          <p>Read every slot's verification logits and required hidden-state rows before mutating any slot's native state. A mutation can invalidate another slot's borrowed output. After verification, sampled history, emitted tokens, positions and target and draft state must agree on the accepted prefix.</p>
          <p>Ordinary attention may support suffix removal. Recurrent state requires enough effective rollback depth for the round or a complete pre-round snapshot and replay of the accepted prefix. Restore independent draft state before mirroring accepted target state. Never apply independent draft rollback to shared target KV. If synchronization fails, fail the affected work or disable speculation only where a valid target-only continuation is guaranteed.</p>
          <p>Test rejection at the first and last proposed tokens, full acceptance and different acceptance lengths in one batch. Check cancellation and the next request as well as the current output.</p>
          <h3 id="207-server-bui-and-generated-documentation">20.7 Server, BUI, and Generated Documentation</h3>
          <h4 id="2071-routes-middleware-and-domains">20.7.1 Routes, middleware, and domains</h4>
          <p>Follow a neighboring route from service composition through access policy, request validation, model selection and response delivery. Register the correct grant and timeout. Keep common authentication, tracing and recovery in shared middleware. Map SDK error identities through <code>errs.FromSDK</code> before losing the underlying cause.</p>
          <p>Find the <strong>response owner</strong> before editing a wire format. Several inference routes delegate headers, JSON and streaming writes to the SDK. Other domains own typed responses, multipart validation or protocol translation. Once a writer has committed a response, the outer handler must not append a second error body. Test both sides of that boundary. Keep wire encoding on <code>encoding/json</code> v1 and preserve field presence, numeric precision and streaming behavior.</p>
          <h4 id="2072-bui-ownership-and-embedding">20.7.2 BUI ownership and embedding</h4>
          <p>The BUI owns client state, presentation and API consumption. Check its scoped instructions. Verify the changed interaction in the browser, including loading, empty and error states where applicable. A dev server can display newer code than the installed binary. The service embeds the production bundle at build time, so rebuild the BUI before rebuilding the service.</p>
          <h4 id="2073-documentation-generation">20.7.3 Documentation generation</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Authored source</th>
                <th>Generated surface</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Registered CLI commands, flags, descriptions and examples</td>
                <td>CLI reference and navigation</td>
              </tr>
              <tr>
                <td>Public SDK Go documentation</td>
                <td>SDK reference</td>
              </tr>
              <tr>
                <td>Public examples module</td>
                <td>Example pages</td>
              </tr>
              <tr>
                <td><code>.manual</code> chapters and headings</td>
                <td>Manual content and section anchors</td>
              </tr>
            </tbody>
          </table>
          <p>Edit the source and inspect the generated result. Keep API reference pages and manual navigation in sync where they are authored separately. A heading change can break another chapter, sidebar entry or repository skill even when the BUI compiles. Check inbound links before renaming a section. Keep operational defaults in the manual distinct from raw CLI flag defaults.</p>
          <h3 id="208-audio-and-image-lifecycles">20.8 Audio and Image Lifecycles</h3>
          <h4 id="2081-owners">20.8.1 Owners</h4>
          <table className="flags-table">
            <thead>
              <tr>
                <th>Operation</th>
                <th>Protocol owner</th>
                <th>Execution owner</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>Transcription and translation</td>
                <td><code>audioapp</code></td>
                <td>Bucky handle and Whisper states</td>
              </tr>
              <tr>
                <td>Text-to-speech</td>
                <td><code>audioapp</code></td>
                <td>Kronk handle and speech runtime</td>
              </tr>
              <tr>
                <td>Image generation and edits</td>
                <td><code>imageapp</code></td>
                <td>Malina handle and diffusion contexts</td>
              </tr>
            </tbody>
          </table>
          <p>Administrative routes use the tooling managers. The service composes the backends, while typed pools resolve configuration and reserve memory. Check the actual route before documenting an SDK capability as a server feature. Chapters 18 and 19 own user-facing setup, limits and examples.</p>
          <h4 id="2082-lifecycle-invariants">20.8.2 Lifecycle invariants</h4>
          <p><strong>Bucky.</strong> A handle shares model weights and the Whisper context. Each active transcription needs an isolated state. Admission can include queued work, but waiting callers do not each allocate a state. Plan for the shared model once and for every configured state. Use the same resolved concurrency when loading.</p>
          <p>Release admission and state on success, error and cancellation. A live SDK stream holds both until its worker exits. Normal close requests a final flush and waits for completion. A terminal worker error also releases resources. Keep close idempotent and prevent unload from destroying a context in use. Test a cancelled waiter, a failed stream and a subsequent transcription.</p>
          <p><strong>Speech.</strong> Keep input and response-format validation in the audio route and model and voice selection in the Kronk path. Check the native audio result independently of optional encoding. A missing converter should be distinguishable from a model-load failure.</p>
          <p><strong>Malina.</strong> Resolve the bundle and placement before planning. Each reusable native context executes one generation at a time. A cancelled waiter must not consume a worker. For running work, request cancellation, wait for native execution to stop and ensure the context is safe before reuse. A failed reset must not hand a damaged context to another request. If an unload caller times out, cleanup can continue and a later call can wait for it.</p>
          <p>Keep per-request progress and final results associated with the correct caller. Test cancellation during a run, a second queued request and an error after progress has started. Verify the next request succeeds or receives a clear unavailable result. A progress event alone does not prove image delivery.</p>
          <h3 id="209-verification-for-llm-agents">20.9 Verification for LLM Agents</h3>
          <h4 id="2091-required-go-post-edit-sequence">20.9.1 Required Go post-edit sequence</h4>
          <p>Run the repository's required tools for each changed Go package. For example, after editing the pool engine, substitute the actual changed files in the formatting command. Review any additional edits made by <code>go fix</code>.</p>
          <pre className="code-block"><code className="language-shell">{`go fix ./sdk/pool/engine
gofmt -s -w sdk/pool/engine/acquire.go
go vet ./sdk/pool/engine
staticcheck ./sdk/pool/engine
go build ./sdk/pool/engine`}</code></pre>
          <p>Before focused tests set <code>GITHUB_WORKSPACE</code> to the absolute repository root. For example, check the shared-load cancellation contract with:</p>
          <pre className="code-block"><code className="language-shell">{`export GITHUB_WORKSPACE="$(pwd -P)"
go test -count=1 -run '^TestAcquireCallerCancellationDoesNotCancelSharedLoad$' ./sdk/pool/engine`}</code></pre>
          <p>Confirm the selected test actually ran. Agents must never run a full repository test suite or tests under <code>sdk/kronk/tests</code>. Check Make prerequisites before using a shortcut. Some install large fixtures or run broad integration suites.</p>
          <h4 id="2092-choosing-effective-checks">20.9.2 Choosing effective checks</h4>
          <ul>
            <li>For pure logic, exercise the changed boundary and a nearby control. For a concurrency change, coordinate the contested lifetime and run focused race coverage where supported. Check recovery after cancellation.</li>
            <li>For HTTP requests, use the relevant service's API tests under <code>cmd/server/api/services</code>, including for in-process HTTP tests. Assert status, headers and body against a bound route. Keep parsing, conversion and stream state tests in their owning packages.</li>
            <li>For a settings change, check both the interactive tool and server settings:</li>
          </ul>
          <pre className="code-block"><code className="language-shell">{`go test ./cmd/kronk/config/... ./cmd/server/api/services/kronk/`}</code></pre>
          <ul>
            <li>For native changes, separate model-free checks from integration evidence. Record the required model, libraries and device. If a fixture is authorized, use <code>kronk model pull &lt;SOURCE&gt; --local</code> with <code>--proj</code> where needed. Do not substitute a successful build for a native inference result.</li>
            <li>For public SDK changes, check a direct consumer and build the affected example from the examples module. Confirm generated documentation still describes the supported API.</li>
          </ul>
          <h4 id="2093-markdown-generated-docs-and-bui">20.9.3 Markdown, generated docs, and BUI</h4>
          <p>For normal documentation work, run the following from the repository root with frontend dependencies installed. For a BUI-only change, skip generation unless its inputs changed.</p>
          <pre className="code-block"><code className="language-shell">{`make kronk-docs
make bui-build
go build -o /dev/null ./cmd/server/api/services/kronk
git diff --check`}</code></pre>
          <p>Check the generated diff, links, tables and examples. Build success alone cannot detect a broken fragment or an incorrect command. If the task restricts edits to Markdown, validate in an isolated copy or leave generation pending. Do not hand-edit generated components or bundled assets.</p>
          <h3 id="2010-ci-release-containers-and-nix">20.10 CI, Release, Containers, and Nix</h3>
          <h4 id="20101-linux-ci">20.10.1 Linux CI</h4>
          <p>Use <code>.github/workflows</code> for the active jobs, triggers and permissions. Linux separates static checks, race coverage, server API tests and SDK integration. Inspect the shared setup action and <code>.github/test-models.txt</code> when changing fixtures. A local unit test does not reproduce the CI device or model matrix.</p>
          <p>Runner labels are cumulative requirements. Request the backend and Docker capabilities the job actually uses. Keep custom labels aligned with actionlint. Review the event trust boundary before routing work to self-hosted runners. Unreviewed code must not gain access to persistent caches or trusted credentials.</p>
          <h5>Runner caches</h5>
          <p><code>zarf/docker/runner</code> owns runner setup, isolation, proxy and cache policy. Separate per-job state from persistent build layers and shared Go caches. Never clear a fleet-wide cache from an individual job. Validate a change with both a cold job and a subsequent warm job, checking that no private state or live container crosses the boundary. Use the runner checks for the selected fleet rather than inferring capabilities from a host name.</p>
          <h4 id="20102-release">20.10.2 Release</h4>
          <p>The release workflow controls the trigger, permissions, version checks and publication. GoReleaser owns packaging. The tag must equal <code>v</code> followed by the exported <code>sdk/kronk</code> version. Check the intended tag with <code>.github/scripts/check-version.sh</code> before tagging. A local snapshot verifies packaging, not publication, signing or attestations.</p>
          <p>Keep the README compatibility row aligned with the candidate version without the <code>-rc</code> suffix. Record incompatible public behavior and migration steps in <code>BREAKING_CHANGES.md</code>. Document compatible additions in the manual. A matched binding and native-library upgrade alone is not a public breaking change.</p>
          <h4 id="20103-containers">20.10.3 Containers</h4>
          <p>The Docker workflow owns published variants, platforms and signing. <code>zarf/docker</code> owns build inputs, entrypoint and runtime configuration. Verify the affected variant's startup, native library selection, data mounts and listener addresses. Test connectivity from the intended client network as well as inside the container.</p>
          <p>For chart-only changes, run <code>zarf/helm/kronk/test.sh</code> with Helm and PyYAML. Preserve single-replica storage, retained data, authenticated defaults, Secret reconciliation and private metrics access. Use only an explicitly selected disposable context for a cluster smoke test. Rendering cannot prove device availability, and a CPU smoke test cannot establish GPU inference.</p>
          <p>Keep the chart README and <a href="https://www.kronkai.com/manual#810-kubernetes-with-helm">Chapter 8</a> aligned with operator-facing changes. Bump the chart version for chart changes. The application version must identify a published image.</p>
          <h4 id="20104-nix">20.10.4 Nix</h4>
          <p><code>zarf/nix</code> owns the flake and generated Go dependency data. Check the shell hook for generated changes. After a dependency change, refresh the data with the repository's configured generator and evaluate or build the affected entry point. Keep packaging-specific environment choices in the package.</p>
          <h3 id="2011-change-and-release-checklists">20.11 Change and Release Checklists</h3>
          <h4 id="20111-focused-change-checklist">20.11.1 Focused change checklist</h4>
          <ul>
            <li>[ ] Identify the owner and the public behavior at risk.</li>
            <li>[ ] Verify a distinguishing success case and the relevant failure or cancellation path.</li>
            <li>[ ] Check the direct consumer, resource release and subsequent reuse where applicable.</li>
            <li>[ ] Inspect authored and generated diffs, including unrelated changes and sensitive data.</li>
            <li>[ ] Report what ran, what remains unverified and any required migration.</li>
          </ul>
          <h4 id="20112-release-checklist">20.11.2 Release checklist</h4>
          <ul>
            <li>[ ] Match the SDK version, intended tag, toolchain and compatibility documentation.</li>
            <li>[ ] Check binding and library pairs, CI fixtures, release notes and dependency outputs.</li>
            <li>[ ] Rebuild documentation, the BUI and the embedded service from the release inputs.</li>
            <li>[ ] Confirm required CI jobs and review authorized integration and probe evidence.</li>
            <li>[ ] Validate packaging and review platform, publication, signing and attestation settings.</li>
            <li>[ ] Confirm the intended clean release commit before a maintainer authorizes publication.</li>
          </ul>
        </div>

        <nav className="doc-sidebar">
          <div className="doc-sidebar-content">
            <div className="doc-index-section">
              <a href="#chapter-1-introduction" className={`doc-index-header ${activeSection === 'chapter-1-introduction' ? 'active' : ''}`}>Chapter 1: Introduction</a>
              <ul>
                <li><a href="#11-what-is-kronk" className={activeSection === '11-what-is-kronk' ? 'active' : ''}>1.1 What Is Kronk</a></li>
                <li><a href="#12-sdk-or-model-server" className={activeSection === '12-sdk-or-model-server' ? 'active' : ''}>1.2 SDK or Model Server</a></li>
                <li><a href="#13-capabilities" className={activeSection === '13-capabilities' ? 'active' : ''}>1.3 Capabilities</a></li>
                <li><a href="#14-how-kronk-operates" className={activeSection === '14-how-kronk-operates' ? 'active' : ''}>1.4 How Kronk Operates</a></li>
                <li><a href="#15-where-to-go-next" className={activeSection === '15-where-to-go-next' ? 'active' : ''}>1.5 Where to Go Next</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-2-installation-quick-start" className={`doc-index-header ${activeSection === 'chapter-2-installation-quick-start' ? 'active' : ''}`}>Chapter 2: Installation &amp; Quick Start</a>
              <ul>
                <li><a href="#21-native-quick-start" className={activeSection === '21-native-quick-start' ? 'active' : ''}>2.1 Native Quick Start</a></li>
                <li><a href="#22-choose-an-installation-method" className={activeSection === '22-choose-an-installation-method' ? 'active' : ''}>2.2 Choose an Installation Method</a></li>
                <li><a href="#23-container-quick-start" className={activeSection === '23-container-quick-start' ? 'active' : ''}>2.3 Container Quick Start</a></li>
                <li><a href="#24-libraries" className={activeSection === '24-libraries' ? 'active' : ''}>2.4 Libraries</a></li>
                <li><a href="#25-models-and-data-paths" className={activeSection === '25-models-and-data-paths' ? 'active' : ''}>2.5 Models and Data Paths</a></li>
                <li><a href="#26-running-the-server" className={activeSection === '26-running-the-server' ? 'active' : ''}>2.6 Running the Server</a></li>
                <li><a href="#27-verify-the-installation" className={activeSection === '27-verify-the-installation' ? 'active' : ''}>2.7 Verify the Installation</a></li>
                <li><a href="#28-security-and-next-steps" className={activeSection === '28-security-and-next-steps' ? 'active' : ''}>2.8 Security and Next Steps</a></li>
                <li><a href="#29-cli-reference-and-shell-completion" className={activeSection === '29-cli-reference-and-shell-completion' ? 'active' : ''}>2.9 CLI Reference and Shell Completion</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-3-model-configuration" className={`doc-index-header ${activeSection === 'chapter-3-model-configuration' ? 'active' : ''}`}>Chapter 3: Model Configuration</a>
              <ul>
                <li><a href="#31-configuration-file" className={activeSection === '31-configuration-file' ? 'active' : ''}>3.1 Configuration File</a></li>
                <li><a href="#32-automatic-tuning" className={activeSection === '32-automatic-tuning' ? 'active' : ''}>3.2 Automatic Tuning</a></li>
                <li><a href="#33-core-runtime-settings" className={activeSection === '33-core-runtime-settings' ? 'active' : ''}>3.3 Core Runtime Settings</a></li>
                <li><a href="#34-gpu-and-memory-placement" className={activeSection === '34-gpu-and-memory-placement' ? 'active' : ''}>3.4 GPU and Memory Placement</a></li>
                <li><a href="#35-concurrency-and-batching" className={activeSection === '35-concurrency-and-batching' ? 'active' : ''}>3.5 Concurrency and Batching</a></li>
                <li><a href="#36-memory-planning-and-quantization" className={activeSection === '36-memory-planning-and-quantization' ? 'active' : ''}>3.6 Memory Planning and Quantization</a></li>
                <li><a href="#37-advanced-features" className={activeSection === '37-advanced-features' ? 'active' : ''}>3.7 Advanced Features</a></li>
                <li><a href="#38-complete-example-and-key-reference" className={activeSection === '38-complete-example-and-key-reference' ? 'active' : ''}>3.8 Complete Example and Key Reference</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-4-batch-processing" className={`doc-index-header ${activeSection === 'chapter-4-batch-processing' ? 'active' : ''}`}>Chapter 4: Batch Processing</a>
              <ul>
                <li><a href="#41-understanding-batch-processing" className={activeSection === '41-understanding-batch-processing' ? 'active' : ''}>4.1 Understanding Batch Processing</a></li>
                <li><a href="#42-admission-and-execution-capacity" className={activeSection === '42-admission-and-execution-capacity' ? 'active' : ''}>4.2 Admission and Execution Capacity</a></li>
                <li><a href="#43-the-generation-request-lifecycle" className={activeSection === '43-the-generation-request-lifecycle' ? 'active' : ''}>4.3 The Generation Request Lifecycle</a></li>
                <li><a href="#44-prefill-generation-and-streaming" className={activeSection === '44-prefill-generation-and-streaming' ? 'active' : ''}>4.4 Prefill, Generation, and Streaming</a></li>
                <li><a href="#45-timeouts-and-cancellation" className={activeSection === '45-timeouts-and-cancellation' ? 'active' : ''}>4.5 Timeouts and Cancellation</a></li>
                <li><a href="#46-embedding-and-reranking" className={activeSection === '46-embedding-and-reranking' ? 'active' : ''}>4.6 Embedding and Reranking</a></li>
                <li><a href="#47-how-message-caching-affects-batching" className={activeSection === '47-how-message-caching-affects-batching' ? 'active' : ''}>4.7 How Message Caching Affects Batching</a></li>
                <li><a href="#48-measuring-and-tuning-performance" className={activeSection === '48-measuring-and-tuning-performance' ? 'active' : ''}>4.8 Measuring and Tuning Performance</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-5-message-caching" className={`doc-index-header ${activeSection === 'chapter-5-message-caching' ? 'active' : ''}`}>Chapter 5: Message Caching</a>
              <ul>
                <li><a href="#51-understanding-message-caching" className={activeSection === '51-understanding-message-caching' ? 'active' : ''}>5.1 Understanding Message Caching</a></li>
                <li><a href="#52-how-conversation-history-is-reused" className={activeSection === '52-how-conversation-history-is-reused' ? 'active' : ''}>5.2 How Conversation History Is Reused</a></li>
                <li><a href="#53-system-prompts-and-conversation-branches" className={activeSection === '53-system-prompts-and-conversation-branches' ? 'active' : ''}>5.3 System Prompts and Conversation Branches</a></li>
                <li><a href="#54-media-requests" className={activeSection === '54-media-requests' ? 'active' : ''}>5.4 Media Requests</a></li>
                <li><a href="#55-request-level-cache-controls" className={activeSection === '55-request-level-cache-controls' ? 'active' : ''}>5.5 Request-Level Cache Controls</a></li>
                <li><a href="#56-session-capacity-and-memory" className={activeSection === '56-session-capacity-and-memory' ? 'active' : ''}>5.6 Session Capacity and Memory</a></li>
                <li><a href="#57-configuration-and-persistence" className={activeSection === '57-configuration-and-persistence' ? 'active' : ''}>5.7 Configuration and Persistence</a></li>
                <li><a href="#58-invalidation-and-limitations" className={activeSection === '58-invalidation-and-limitations' ? 'active' : ''}>5.8 Invalidation and Limitations</a></li>
                <li><a href="#59-measuring-and-troubleshooting-cache-reuse" className={activeSection === '59-measuring-and-troubleshooting-cache-reuse' ? 'active' : ''}>5.9 Measuring and Troubleshooting Cache Reuse</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-6-speculative-decoding-and-mtp" className={`doc-index-header ${activeSection === 'chapter-6-speculative-decoding-and-mtp' ? 'active' : ''}`}>Chapter 6: Speculative Decoding and MTP</a>
              <ul>
                <li><a href="#61-understanding-speculative-decoding" className={activeSection === '61-understanding-speculative-decoding' ? 'active' : ''}>6.1 Understanding Speculative Decoding</a></li>
                <li><a href="#62-choosing-a-speculation-method" className={activeSection === '62-choosing-a-speculation-method' ? 'active' : ''}>6.2 Choosing a Speculation Method</a></li>
                <li><a href="#63-automatic-selection-and-model-compatibility" className={activeSection === '63-automatic-selection-and-model-compatibility' ? 'active' : ''}>6.3 Automatic Selection and Model Compatibility</a></li>
                <li><a href="#64-configuring-speculative-decoding" className={activeSection === '64-configuring-speculative-decoding' ? 'active' : ''}>6.4 Configuring Speculative Decoding</a></li>
                <li><a href="#65-draft-size-and-performance-trade-offs" className={activeSection === '65-draft-size-and-performance-trade-offs' ? 'active' : ''}>6.5 Draft Size and Performance Trade-offs</a></li>
                <li><a href="#66-sampling-media-and-message-caching" className={activeSection === '66-sampling-media-and-message-caching' ? 'active' : ''}>6.6 Sampling, Media, and Message Caching</a></li>
                <li><a href="#67-measuring-performance" className={activeSection === '67-measuring-performance' ? 'active' : ''}>6.7 Measuring Performance</a></li>
                <li><a href="#68-limitations-and-troubleshooting" className={activeSection === '68-limitations-and-troubleshooting' ? 'active' : ''}>6.8 Limitations and Troubleshooting</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-7-yarn-extended-context" className={`doc-index-header ${activeSection === 'chapter-7-yarn-extended-context' ? 'active' : ''}`}>Chapter 7: YaRN Extended Context</a>
              <ul>
                <li><a href="#71-understanding-extended-context" className={activeSection === '71-understanding-extended-context' ? 'active' : ''}>7.1 Understanding Extended Context</a></li>
                <li><a href="#72-when-to-use-yarn" className={activeSection === '72-when-to-use-yarn' ? 'active' : ''}>7.2 When to Use YaRN</a></li>
                <li><a href="#73-choosing-a-scaling-factor" className={activeSection === '73-choosing-a-scaling-factor' ? 'active' : ''}>7.3 Choosing a Scaling Factor</a></li>
                <li><a href="#74-configuring-yarn" className={activeSection === '74-configuring-yarn' ? 'active' : ''}>7.4 Configuring YaRN</a></li>
                <li><a href="#75-native-and-extended-context-variants" className={activeSection === '75-native-and-extended-context-variants' ? 'active' : ''}>7.5 Native and Extended Context Variants</a></li>
                <li><a href="#76-memory-and-context-budgeting" className={activeSection === '76-memory-and-context-budgeting' ? 'active' : ''}>7.6 Memory and Context Budgeting</a></li>
                <li><a href="#77-validating-quality-and-troubleshooting" className={activeSection === '77-validating-quality-and-troubleshooting' ? 'active' : ''}>7.7 Validating Quality and Troubleshooting</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-8-model-server" className={`doc-index-header ${activeSection === 'chapter-8-model-server' ? 'active' : ''}`}>Chapter 8: Model Server</a>
              <ul>
                <li><a href="#81-server-lifecycle" className={activeSection === '81-server-lifecycle' ? 'active' : ''}>8.1 Server Lifecycle</a></li>
                <li><a href="#82-local-and-server-backed-cli-commands" className={activeSection === '82-local-and-server-backed-cli-commands' ? 'active' : ''}>8.2 Local and Server-Backed CLI Commands</a></li>
                <li><a href="#83-essential-server-configuration" className={activeSection === '83-essential-server-configuration' ? 'active' : ''}>8.3 Essential Server Configuration</a></li>
                <li><a href="#84-model-pool-and-resource-budgets" className={activeSection === '84-model-pool-and-resource-budgets' ? 'active' : ''}>8.4 Model Pool and Resource Budgets</a></li>
                <li><a href="#85-model-configuration-files" className={activeSection === '85-model-configuration-files' ? 'active' : ''}>8.5 Model Configuration Files</a></li>
                <li><a href="#86-catalog-operations" className={activeSection === '86-catalog-operations' ? 'active' : ''}>8.6 Catalog Operations</a></li>
                <li><a href="#87-container-operations" className={activeSection === '87-container-operations' ? 'active' : ''}>8.7 Container Operations</a></li>
                <li><a href="#88-running-as-a-systemd-service" className={activeSection === '88-running-as-a-systemd-service' ? 'active' : ''}>8.8 Running as a systemd Service</a></li>
                <li><a href="#89-running-as-a-launchd-agent" className={activeSection === '89-running-as-a-launchd-agent' ? 'active' : ''}>8.9 Running as a launchd Agent</a></li>
                <li><a href="#810-kubernetes-with-helm" className={activeSection === '810-kubernetes-with-helm' ? 'active' : ''}>8.10 Kubernetes with Helm</a></li>
                <li><a href="#811-diagnosing-server-and-resource-problems" className={activeSection === '811-diagnosing-server-and-resource-problems' ? 'active' : ''}>8.11 Diagnosing Server and Resource Problems</a></li>
                <li><a href="#812-running-as-a-windows-service" className={activeSection === '812-running-as-a-windows-service' ? 'active' : ''}>8.12 Running as a Windows Service</a></li>
                <li><a href="#813-related-administration-guides" className={activeSection === '813-related-administration-guides' ? 'active' : ''}>8.13 Related Administration Guides</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-9-api-endpoints" className={`doc-index-header ${activeSection === 'chapter-9-api-endpoints' ? 'active' : ''}`}>Chapter 9: API Endpoints</a>
              <ul>
                <li><a href="#91-api-conventions" className={activeSection === '91-api-conventions' ? 'active' : ''}>9.1 API Conventions</a></li>
                <li><a href="#92-endpoint-overview" className={activeSection === '92-endpoint-overview' ? 'active' : ''}>9.2 Endpoint Overview</a></li>
                <li><a href="#93-chat-completions-and-tool-calls" className={activeSection === '93-chat-completions-and-tool-calls' ? 'active' : ''}>9.3 Chat Completions and Tool Calls</a></li>
                <li><a href="#94-responses-api" className={activeSection === '94-responses-api' ? 'active' : ''}>9.4 Responses API</a></li>
                <li><a href="#95-anthropic-messages-api" className={activeSection === '95-anthropic-messages-api' ? 'active' : ''}>9.5 Anthropic Messages API</a></li>
                <li><a href="#96-embeddings" className={activeSection === '96-embeddings' ? 'active' : ''}>9.6 Embeddings</a></li>
                <li><a href="#97-reranking" className={activeSection === '97-reranking' ? 'active' : ''}>9.7 Reranking</a></li>
                <li><a href="#98-decisions" className={activeSection === '98-decisions' ? 'active' : ''}>9.8 Decisions</a></li>
                <li><a href="#99-tokenization" className={activeSection === '99-tokenization' ? 'active' : ''}>9.9 Tokenization</a></li>
                <li><a href="#910-models-image-generation-and-audio-transcription" className={activeSection === '910-models-image-generation-and-audio-transcription' ? 'active' : ''}>9.10 Models, Image Generation, and Audio Transcription</a></li>
                <li><a href="#911-kronk-administration" className={activeSection === '911-kronk-administration' ? 'active' : ''}>9.11 Kronk Administration</a></li>
                <li><a href="#912-bucky-and-malina-administration" className={activeSection === '912-bucky-and-malina-administration' ? 'active' : ''}>9.12 Bucky and Malina Administration</a></li>
                <li><a href="#913-operations-and-evaluation" className={activeSection === '913-operations-and-evaluation' ? 'active' : ''}>9.13 Operations and Evaluation</a></li>
                <li><a href="#914-security-administration" className={activeSection === '914-security-administration' ? 'active' : ''}>9.14 Security Administration</a></li>
                <li><a href="#915-text-to-speech" className={activeSection === '915-text-to-speech' ? 'active' : ''}>9.15 Text-to-Speech</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-10-request-parameters" className={`doc-index-header ${activeSection === 'chapter-10-request-parameters' ? 'active' : ''}`}>Chapter 10: Request Parameters</a>
              <ul>
                <li><a href="#101-scope-and-defaults" className={activeSection === '101-scope-and-defaults' ? 'active' : ''}>10.1 Scope and Defaults</a></li>
                <li><a href="#102-core-sampling" className={activeSection === '102-core-sampling' ? 'active' : ''}>10.2 Core Sampling</a></li>
                <li><a href="#103-repetition-control" className={activeSection === '103-repetition-control' ? 'active' : ''}>10.3 Repetition Control</a></li>
                <li><a href="#104-advanced-sampling" className={activeSection === '104-advanced-sampling' ? 'active' : ''}>10.4 Advanced Sampling</a></li>
                <li><a href="#105-generation-and-reasoning" className={activeSection === '105-generation-and-reasoning' ? 'active' : ''}>10.5 Generation and Reasoning</a></li>
                <li><a href="#106-structured-output" className={activeSection === '106-structured-output' ? 'active' : ''}>10.6 Structured Output</a></li>
                <li><a href="#107-token-log-probabilities" className={activeSection === '107-token-log-probabilities' ? 'active' : ''}>10.7 Token Log Probabilities</a></li>
                <li><a href="#108-cache-control" className={activeSection === '108-cache-control' ? 'active' : ''}>10.8 Cache Control</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-11-multimodal-models" className={`doc-index-header ${activeSection === 'chapter-11-multimodal-models' ? 'active' : ''}`}>Chapter 11: Multimodal Models</a>
              <ul>
                <li><a href="#111-models-and-projectors" className={activeSection === '111-models-and-projectors' ? 'active' : ''}>11.1 Models and Projectors</a></li>
                <li><a href="#112-supported-inputs" className={activeSection === '112-supported-inputs' ? 'active' : ''}>11.2 Supported Inputs</a></li>
                <li><a href="#113-sending-an-image" className={activeSection === '113-sending-an-image' ? 'active' : ''}>11.3 Sending an Image</a></li>
                <li><a href="#114-sending-audio" className={activeSection === '114-sending-audio' ? 'active' : ''}>11.4 Sending Audio</a></li>
                <li><a href="#115-multiple-media-and-conversation-history" className={activeSection === '115-multiple-media-and-conversation-history' ? 'active' : ''}>11.5 Multiple Media and Conversation History</a></li>
                <li><a href="#116-configuration-and-resources" className={activeSection === '116-configuration-and-resources' ? 'active' : ''}>11.6 Configuration and Resources</a></li>
                <li><a href="#117-message-caching" className={activeSection === '117-message-caching' ? 'active' : ''}>11.7 Message Caching</a></li>
                <li><a href="#118-limitations-and-troubleshooting" className={activeSection === '118-limitations-and-troubleshooting' ? 'active' : ''}>11.8 Limitations and Troubleshooting</a></li>
                <li><a href="#119-text-to-speech" className={activeSection === '119-text-to-speech' ? 'active' : ''}>11.9 Text-to-Speech</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-12-security-and-authentication" className={`doc-index-header ${activeSection === 'chapter-12-security-and-authentication' ? 'active' : ''}`}>Chapter 12: Security and Authentication</a>
              <ul>
                <li><a href="#121-authorization-modes" className={activeSection === '121-authorization-modes' ? 'active' : ''}>12.1 Authorization Modes</a></li>
                <li><a href="#122-initial-credentials" className={activeSection === '122-initial-credentials' ? 'active' : ''}>12.2 Initial Credentials</a></li>
                <li><a href="#123-admin-and-user-tokens" className={activeSection === '123-admin-and-user-tokens' ? 'active' : ''}>12.3 Admin and User Tokens</a></li>
                <li><a href="#124-endpoint-grants-and-rate-limits" className={activeSection === '124-endpoint-grants-and-rate-limits' ? 'active' : ''}>12.4 Endpoint Grants and Rate Limits</a></li>
                <li><a href="#125-using-a-token" className={activeSection === '125-using-a-token' ? 'active' : ''}>12.5 Using a Token</a></li>
                <li><a href="#126-key-rotation-and-revocation" className={activeSection === '126-key-rotation-and-revocation' ? 'active' : ''}>12.6 Key Rotation and Revocation</a></li>
                <li><a href="#127-embedded-and-standalone-authentication" className={activeSection === '127-embedded-and-standalone-authentication' ? 'active' : ''}>12.7 Embedded and Standalone Authentication</a></li>
                <li><a href="#128-browser-authentication-and-sessions" className={activeSection === '128-browser-authentication-and-sessions' ? 'active' : ''}>12.8 Browser Authentication and Sessions</a></li>
                <li><a href="#129-production-hardening" className={activeSection === '129-production-hardening' ? 'active' : ''}>12.9 Production Hardening</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-13-browser-ui-bui" className={`doc-index-header ${activeSection === 'chapter-13-browser-ui-bui' ? 'active' : ''}`}>Chapter 13: Browser UI (BUI)</a>
              <ul>
                <li><a href="#131-accessing-the-bui" className={activeSection === '131-accessing-the-bui' ? 'active' : ''}>13.1 Accessing the BUI</a></li>
                <li><a href="#132-browser-and-server-responsibilities" className={activeSection === '132-browser-and-server-responsibilities' ? 'active' : ''}>13.2 Browser and Server Responsibilities</a></li>
                <li><a href="#133-authentication" className={activeSection === '133-authentication' ? 'active' : ''}>13.3 Authentication</a></li>
                <li><a href="#134-apps" className={activeSection === '134-apps' ? 'active' : ''}>13.4 Apps</a></li>
                <li><a href="#135-system" className={activeSection === '135-system' ? 'active' : ''}>13.5 System</a></li>
                <li><a href="#136-kronk" className={activeSection === '136-kronk' ? 'active' : ''}>13.6 Kronk</a></li>
                <li><a href="#137-bucky" className={activeSection === '137-bucky' ? 'active' : ''}>13.7 Bucky</a></li>
                <li><a href="#138-malina" className={activeSection === '138-malina' ? 'active' : ''}>13.8 Malina</a></li>
                <li><a href="#139-security" className={activeSection === '139-security' ? 'active' : ''}>13.9 Security</a></li>
                <li><a href="#1310-testing" className={activeSection === '1310-testing' ? 'active' : ''}>13.10 Testing</a></li>
                <li><a href="#1311-documentation" className={activeSection === '1311-documentation' ? 'active' : ''}>13.11 Documentation</a></li>
                <li><a href="#1312-state-persistence-and-restarts" className={activeSection === '1312-state-persistence-and-restarts' ? 'active' : ''}>13.12 State, Persistence, and Restarts</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-14-client-integration" className={`doc-index-header ${activeSection === 'chapter-14-client-integration' ? 'active' : ''}`}>Chapter 14: Client Integration</a>
              <ul>
                <li><a href="#141-connection-settings" className={activeSection === '141-connection-settings' ? 'active' : ''}>14.1 Connection Settings</a></li>
                <li><a href="#142-opencode" className={activeSection === '142-opencode' ? 'active' : ''}>14.2 OpenCode</a></li>
                <li><a href="#143-open-webui" className={activeSection === '143-open-webui' ? 'active' : ''}>14.3 Open WebUI</a></li>
                <li><a href="#144-python-openai-sdk" className={activeSection === '144-python-openai-sdk' ? 'active' : ''}>14.4 Python OpenAI SDK</a></li>
                <li><a href="#145-curl-and-other-http-clients" className={activeSection === '145-curl-and-other-http-clients' ? 'active' : ''}>14.5 curl and Other HTTP Clients</a></li>
                <li><a href="#146-langchain" className={activeSection === '146-langchain' ? 'active' : ''}>14.6 LangChain</a></li>
                <li><a href="#147-client-and-model-compatibility" className={activeSection === '147-client-and-model-compatibility' ? 'active' : ''}>14.7 Client and Model Compatibility</a></li>
                <li><a href="#148-connection-troubleshooting" className={activeSection === '148-connection-troubleshooting' ? 'active' : ''}>14.8 Connection Troubleshooting</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-15-observability" className={`doc-index-header ${activeSection === 'chapter-15-observability' ? 'active' : ''}`}>Chapter 15: Observability</a>
              <ul>
                <li><a href="#151-debug-and-health-endpoints" className={activeSection === '151-debug-and-health-endpoints' ? 'active' : ''}>15.1 Debug and Health Endpoints</a></li>
                <li><a href="#152-prometheus-metrics" className={activeSection === '152-prometheus-metrics' ? 'active' : ''}>15.2 Prometheus Metrics</a></li>
                <li><a href="#153-bundled-observability-stack" className={activeSection === '153-bundled-observability-stack' ? 'active' : ''}>15.3 Bundled Observability Stack</a></li>
                <li><a href="#154-opentelemetry-tracing" className={activeSection === '154-opentelemetry-tracing' ? 'active' : ''}>15.4 OpenTelemetry Tracing</a></li>
                <li><a href="#155-profiling-and-runtime-visualization" className={activeSection === '155-profiling-and-runtime-visualization' ? 'active' : ''}>15.5 Profiling and Runtime Visualization</a></li>
                <li><a href="#156-logging" className={activeSection === '156-logging' ? 'active' : ''}>15.6 Logging</a></li>
                <li><a href="#157-diagnosing-performance-and-availability" className={activeSection === '157-diagnosing-performance-and-availability' ? 'active' : ''}>15.7 Diagnosing Performance and Availability</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-16-mcp-service" className={`doc-index-header ${activeSection === 'chapter-16-mcp-service' ? 'active' : ''}`}>Chapter 16: MCP Service</a>
              <ul>
                <li><a href="#161-service-modes-and-security" className={activeSection === '161-service-modes-and-security' ? 'active' : ''}>16.1 Service Modes and Security</a></li>
                <li><a href="#162-prerequisites" className={activeSection === '162-prerequisites' ? 'active' : ''}>16.2 Prerequisites</a></li>
                <li><a href="#163-configuration" className={activeSection === '163-configuration' ? 'active' : ''}>16.3 Configuration</a></li>
                <li><a href="#164-available-tools" className={activeSection === '164-available-tools' ? 'active' : ''}>16.4 Available Tools</a></li>
                <li><a href="#165-client-configuration" className={activeSection === '165-client-configuration' ? 'active' : ''}>16.5 Client Configuration</a></li>
                <li><a href="#166-testing-with-curl" className={activeSection === '166-testing-with-curl' ? 'active' : ''}>16.6 Testing with curl</a></li>
                <li><a href="#167-troubleshooting" className={activeSection === '167-troubleshooting' ? 'active' : ''}>16.7 Troubleshooting</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-17-troubleshooting" className={`doc-index-header ${activeSection === 'chapter-17-troubleshooting' ? 'active' : ''}`}>Chapter 17: Troubleshooting</a>
              <ul>
                <li><a href="#171-start-with-diagnostics" className={activeSection === '171-start-with-diagnostics' ? 'active' : ''}>17.1 Start with Diagnostics</a></li>
                <li><a href="#172-libraries-and-devices" className={activeSection === '172-libraries-and-devices' ? 'active' : ''}>17.2 Libraries and Devices</a></li>
                <li><a href="#173-models-catalog-and-storage" className={activeSection === '173-models-catalog-and-storage' ? 'active' : ''}>17.3 Models, Catalog, and Storage</a></li>
                <li><a href="#174-memory-and-performance" className={activeSection === '174-memory-and-performance' ? 'active' : ''}>17.4 Memory and Performance</a></li>
                <li><a href="#175-requests-and-streaming" className={activeSection === '175-requests-and-streaming' ? 'active' : ''}>17.5 Requests and Streaming</a></li>
                <li><a href="#176-authentication" className={activeSection === '176-authentication' ? 'active' : ''}>17.6 Authentication</a></li>
                <li><a href="#177-imc" className={activeSection === '177-imc' ? 'active' : ''}>17.7 IMC</a></li>
                <li><a href="#178-mcp" className={activeSection === '178-mcp' ? 'active' : ''}>17.8 MCP</a></li>
                <li><a href="#179-ports-processes-and-permissions" className={activeSection === '179-ports-processes-and-permissions' ? 'active' : ''}>17.9 Ports, Processes, and Permissions</a></li>
                <li><a href="#1710-reporting-a-problem" className={activeSection === '1710-reporting-a-problem' ? 'active' : ''}>17.10 Reporting a Problem</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-18-bucky-audio-transcription" className={`doc-index-header ${activeSection === 'chapter-18-bucky-audio-transcription' ? 'active' : ''}`}>Chapter 18: Bucky (Audio Transcription)</a>
              <ul>
                <li><a href="#181-overview" className={activeSection === '181-overview' ? 'active' : ''}>18.1 Overview</a></li>
                <li><a href="#182-install-whisper-libraries" className={activeSection === '182-install-whisper-libraries' ? 'active' : ''}>18.2 Install Whisper Libraries</a></li>
                <li><a href="#183-manage-models" className={activeSection === '183-manage-models' ? 'active' : ''}>18.3 Manage Models</a></li>
                <li><a href="#184-server-configuration" className={activeSection === '184-server-configuration' ? 'active' : ''}>18.4 Server Configuration</a></li>
                <li><a href="#185-browser-ui" className={activeSection === '185-browser-ui' ? 'active' : ''}>18.5 Browser UI</a></li>
                <li><a href="#186-transcriptions-and-translations-api" className={activeSection === '186-transcriptions-and-translations-api' ? 'active' : ''}>18.6 Transcriptions and Translations API</a></li>
                <li><a href="#187-capability-boundaries-and-developer-resources" className={activeSection === '187-capability-boundaries-and-developer-resources' ? 'active' : ''}>18.7 Capability Boundaries and Developer Resources</a></li>
                <li><a href="#188-languages" className={activeSection === '188-languages' ? 'active' : ''}>18.8 Languages</a></li>
                <li><a href="#189-troubleshooting" className={activeSection === '189-troubleshooting' ? 'active' : ''}>18.9 Troubleshooting</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-19-malina-image-generation" className={`doc-index-header ${activeSection === 'chapter-19-malina-image-generation' ? 'active' : ''}`}>Chapter 19: Malina (Image Generation)</a>
              <ul>
                <li><a href="#191-overview" className={activeSection === '191-overview' ? 'active' : ''}>19.1 Overview</a></li>
                <li><a href="#192-install-stable-diffusion-libraries" className={activeSection === '192-install-stable-diffusion-libraries' ? 'active' : ''}>19.2 Install Stable Diffusion Libraries</a></li>
                <li><a href="#193-manage-model-bundles" className={activeSection === '193-manage-model-bundles' ? 'active' : ''}>19.3 Manage Model Bundles</a></li>
                <li><a href="#194-server-configuration-and-resources" className={activeSection === '194-server-configuration-and-resources' ? 'active' : ''}>19.4 Server Configuration and Resources</a></li>
                <li><a href="#195-browser-ui" className={activeSection === '195-browser-ui' ? 'active' : ''}>19.5 Browser UI</a></li>
                <li><a href="#196-image-generation-and-editing-api" className={activeSection === '196-image-generation-and-editing-api' ? 'active' : ''}>19.6 Image Generation and Editing API</a></li>
                <li><a href="#197-progress-and-administration" className={activeSection === '197-progress-and-administration' ? 'active' : ''}>19.7 Progress and Administration</a></li>
                <li><a href="#198-limitations-and-developer-resources" className={activeSection === '198-limitations-and-developer-resources' ? 'active' : ''}>19.8 Limitations and Developer Resources</a></li>
                <li><a href="#199-troubleshooting" className={activeSection === '199-troubleshooting' ? 'active' : ''}>19.9 Troubleshooting</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#chapter-20-developer-guide" className={`doc-index-header ${activeSection === 'chapter-20-developer-guide' ? 'active' : ''}`}>Chapter 20: Developer Guide</a>
              <ul>
                <li><a href="#201-how-to-use-this-guide" className={activeSection === '201-how-to-use-this-guide' ? 'active' : ''}>20.1 How to Use This Guide</a></li>
                <li><a href="#202-task-to-owner-and-verification-map" className={activeSection === '202-task-to-owner-and-verification-map' ? 'active' : ''}>20.2 Task-to-Owner and Verification Map</a></li>
                <li><a href="#203-repository-ownership-map" className={activeSection === '203-repository-ownership-map' ? 'active' : ''}>20.3 Repository Ownership Map</a></li>
                <li><a href="#204-developer-setup-and-daily-commands" className={activeSection === '204-developer-setup-and-daily-commands' ? 'active' : ''}>20.4 Developer Setup and Daily Commands</a></li>
                <li><a href="#205-request-and-model-lifecycle" className={activeSection === '205-request-and-model-lifecycle' ? 'active' : ''}>20.5 Request and Model Lifecycle</a></li>
                <li><a href="#206-core-inference-invariants" className={activeSection === '206-core-inference-invariants' ? 'active' : ''}>20.6 Core Inference Invariants</a></li>
                <li><a href="#207-server-bui-and-generated-documentation" className={activeSection === '207-server-bui-and-generated-documentation' ? 'active' : ''}>20.7 Server, BUI, and Generated Documentation</a></li>
                <li><a href="#208-audio-and-image-lifecycles" className={activeSection === '208-audio-and-image-lifecycles' ? 'active' : ''}>20.8 Audio and Image Lifecycles</a></li>
                <li><a href="#209-verification-for-llm-agents" className={activeSection === '209-verification-for-llm-agents' ? 'active' : ''}>20.9 Verification for LLM Agents</a></li>
                <li><a href="#2010-ci-release-containers-and-nix" className={activeSection === '2010-ci-release-containers-and-nix' ? 'active' : ''}>20.10 CI, Release, Containers, and Nix</a></li>
                <li><a href="#2011-change-and-release-checklists" className={activeSection === '2011-change-and-release-checklists' ? 'active' : ''}>20.11 Change and Release Checklists</a></li>
              </ul>
            </div>
          </div>
        </nav>
      </div>
    </div>
  );
}
