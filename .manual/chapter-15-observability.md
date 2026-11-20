# Chapter 15: Observability

## Table of Contents

- [15.1 Debug and Health Endpoints](#151-debug-and-health-endpoints)
- [15.2 Prometheus Metrics](#152-prometheus-metrics)
  - [15.2.1 Collecting Metrics](#1521-collecting-metrics)
  - [15.2.2 Requests, Errors, and Cancellations](#1522-requests-errors-and-cancellations)
  - [15.2.3 Latency](#1523-latency)
  - [15.2.4 Token Usage and Throughput](#1524-token-usage-and-throughput)
  - [15.2.5 Model Pool and Memory Budgets](#1525-model-pool-and-memory-budgets)
  - [15.2.6 Embedding and Reranking](#1526-embedding-and-reranking)
  - [15.2.7 IMC Sessions](#1527-imc-sessions)
  - [15.2.8 PromQL Examples](#1528-promql-examples)
- [15.3 Bundled Observability Stack](#153-bundled-observability-stack)
- [15.4 OpenTelemetry Tracing](#154-opentelemetry-tracing)
- [15.5 Profiling and Runtime Visualization](#155-profiling-and-runtime-visualization)
- [15.6 Logging](#156-logging)
- [15.7 Diagnosing Performance and Availability](#157-diagnosing-performance-and-availability)

---

Start with the question you need to answer. A healthy API can still reject a
model load, and a fast model can still leave a client waiting in a queue.

| Question                                | Start with                                          |
| --------------------------------------- | --------------------------------------------------- |
| Is the API responding?                  | Liveness and readiness on the API port              |
| Can this model serve my workload?       | A representative inference request                  |
| How often does the problem occur?       | Prometheus rates and latency distributions by model |
| Where did one request spend its time?   | A sampled trace in Tempo                            |
| Why did the request fail?               | Server logs for the same time and trace ID          |
| What is consuming CPU or Go heap space? | A short profile during the workload                 |

```text
Kronk
├── API port 11435 ───── health checks
├── Debug port 11445 ─── metrics, profiles and live runtime charts
├── OTLP export ──────── sampled traces to a collector
└── Standard output ──── structured server logs
```

### 15.1 Debug and Health Endpoints

#### 15.1.1 Check the API

The API listens on `127.0.0.1:11435` by default. Both health checks remain
public even with `full-protected` enabled. Use `-i` to see the status when
the response has no body.

```shell
curl -i http://127.0.0.1:11435/v1/liveness
curl -i http://127.0.0.1:11435/v1/readiness
```

| Route           | Successful response                                                                                                                                    |
| --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `/v1/liveness`  | `200 OK` with JSON containing `status: up`, `build`, `host`, `GOMAXPROCS`, and `os`. The running binary may also report `vcs_revision` and `vcs_time`. |
| `/v1/readiness` | `204 No Content` with an empty body. Configure the probe to accept this status.                                                                        |

Neither check loads a model or tests inference. To investigate further, run
these checks against the same server, supplying credentials where required:

```shell
kronk model list
kronk model ps
curl -sS http://127.0.0.1:11435/v1/pool/budget
```

The first command lists installed models. The second lists loaded models and
can be empty before the first request. The budget shows what memory Kronk can
reserve. Finally, [send a representative request](https://www.kronkai.com/manual#27-verify-the-installation)
with the model and input type your client uses. This tests the libraries,
device and available memory for that workload.

#### 15.1.2 Restrict the Debug Server

**The debug server has no authentication.** API protection settings do not
cover it. Anyone who can reach it can inspect process arguments, collect
profiles and read metrics. Keep the default `127.0.0.1:11445` unless a
remote collector needs access. Restrict that access to trusted hosts.

```shell
kronk server start --debug-host 127.0.0.1:11445
```

The equivalent settings are `KRONK_WEB_DEBUG_HOST=127.0.0.1:11445` or
`kms.web.debug-host` in YAML. Check Docker port mappings separately.

| Debug path               | What it shows                            |
| ------------------------ | ---------------------------------------- |
| `/metrics`               | Prometheus measurements and descriptions |
| `/debug/pprof/`          | Available profiles                       |
| `/debug/pprof/cmdline`   | Process command line                     |
| `/debug/pprof/profile`   | CPU samples over an interval             |
| `/debug/pprof/heap`      | Go heap memory                           |
| `/debug/pprof/goroutine` | Goroutine stacks                         |
| `/debug/pprof/trace`     | Go runtime activity over an interval     |
| `/debug/statsviz`        | Live runtime charts                      |

### 15.2 Prometheus Metrics

#### 15.2.1 Collecting Metrics

Read the running server's metric names, labels, `HELP` descriptions and
`TYPE` declarations before writing an alert:

```shell
curl -sS http://127.0.0.1:11445/metrics
```

For a standalone Prometheus on the same host, add this job to the scrape
configuration in `prometheus.yml`:

```yaml
scrape_configs:
  - job_name: kronk
    scrape_interval: 15s
    static_configs:
      - targets: ["127.0.0.1:11445"]
```

Prometheus stores the samples it collects. A series can be absent until a
model loads or an operation occurs. Check target health before interpreting
missing data as zero.

| Type      | How to read it                                                                                                                                                 |
| --------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Counter   | A running total that can reset on restart. Use `rate()` for events per second or `increase()` for events over an interval.                                     |
| Gauge     | A value at scrape time, such as loaded models or reserved bytes. Short spikes can fall between scrapes.                                                        |
| Histogram | `_count` counts observations, `_sum` totals their values, and `_bucket` counts observations up to each `le` boundary. Use the buckets to estimate percentiles. |

The endpoint also exposes `go_*` runtime and `process_*` process metrics.
Most Kronk model metrics use `model_id`. For `gen_ai_*`, use
`gen_ai_request_model`, `gen_ai_provider_name="kronk"` and
`gen_ai_operation_name` (`chat`, `embeddings` or `rerank`).

#### 15.2.2 Requests, Errors, and Cancellations

HTTP measurements (`requests`, `errors`, `panics`) cover API activity.
`goroutines` measures concurrency in the Go runtime. Use `chat_requests_total`
and `chat_errors_total` for chat activity and break errors down by `class`.
An HTTP request can fail before inference starts, so the totals can differ.

The `gen_ai_server_request_duration_seconds` histogram includes successful,
failed and cancelled operations. Its `error_type` is empty on success.
Separate cancellations such as `context-cancelled` or `cancel` from other
failures before attributing a rise in errors to the model. The `runtime`
label is `batch` for chat and `batchseq` for embedding and reranking.
Historical metrics may also contain `context_pool`.

#### 15.2.3 Latency

| Metric                                          | What it measures in seconds                                                                                         |
| ----------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| `model_load_seconds`, `model_load_proj_seconds` | Model and media projector loading                                                                                   |
| `chat_queue_wait_seconds`                       | Time chat requests wait in the queue                                                                                |
| `model_prompt_creation_seconds`                 | Prompt preparation                                                                                                  |
| `model_prefill_seconds`                         | Processing the prompt before generation                                                                             |
| `model_prefill_ttft_seconds`                    | Time from the start of prefill to the first token                                                                   |
| `gen_ai_server_time_to_first_token_seconds`     | Server time to first token (TTFT) for successful chats                                                              |
| `gen_ai_server_time_per_output_token_seconds`   | Average time per output token (TPOT) after the first token for each successful chat with at least two output tokens |

Kronk reports TTFT when a chat completes, using the time the first token was
generated. A stream still in progress won't appear yet. Failed and cancelled
chats contribute to request duration but neither TTFT nor TPOT. Check those
outcomes alongside latency, especially when clients time out.

**First token and first visible text can differ.** Compare queue wait and
prompt preparation with prefill timing. Check for a cold model load separately.
Reasoning can precede visible text, and a proxy or a non-streaming client can
delay delivery. Measure the client's wait at the client. The server's TTFT
histogram has finite buckets through 120 seconds, so it cannot distinguish
longer tail latencies precisely.

#### 15.2.4 Token Usage and Throughput

| Counter                                                       | What counts                                                                                                                          |
| ------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| `gen_ai_client_inference_usage_input_tokens_total`            | Input including cached tokens and, where applicable, media tokens. `gen_ai_token_modality` is `unknown` even for text-only requests. |
| `gen_ai_client_inference_usage_output_tokens_total`           | Generated text including reasoning. The modality is `text`.                                                                          |
| `gen_ai_client_inference_usage_reasoning_output_tokens_total` | Reasoning tokens already included in output. This counter has no modality label.                                                     |

For 1,000 input tokens, 200 visible tokens and 300 reasoning tokens, output
is 500 tokens and total usage is **1,500 tokens**. Adding reasoning again
would double-count it. Cached input counts toward usage even when the model
skips processing that prefix.

Chat counters include only successful completions. Embedding and reranking
contribute positive input counts when available, even on errors. Filter by
operation when comparing input and output for chat alone.

Output tokens per second across all completions measure **aggregate
throughput**. Concurrent requests can raise throughput while each user sees
slower generation. For individual decode speed, compare TPOT instead. The
reciprocal of mean TPOT gives the harmonic mean of request speeds: for two
requests at 10 and 100 tokens per second, that is about 18.2, rather than
the arithmetic mean of 55.

#### 15.2.5 Model Pool and Memory Budgets

| Question                                                    | Metrics                                                                         |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------- |
| Is the pool near its entry limit?                           | `pool_items_in_pool`, `pool_max_items_in_pool`                                  |
| Are models busy or loading?                                 | `pool_active_streams`, `pool_inflight_loads`                                    |
| How often does Kronk acquire or evict models?               | `pool_acquire_total`, `pool_evictions_total`                                    |
| How much memory does Kronk estimate for a model and a slot? | `vram_total_bytes`, `vram_slot_memory_bytes`                                    |
| How much of the budget has Kronk reserved?                  | `resman_ram_used_bytes`, `resman_device_used_bytes`, `resman_reservation_bytes` |
| Why couldn't Kronk reserve memory?                          | `resman_reserve_rejections_total` grouped by `reason`                           |

A pool can have free entries and still lack memory for another model.
Reservations count against Kronk's [memory budgets](https://www.kronkai.com/manual#84-model-pool-and-resource-budgets)
across inference runtimes. Compare them with OS and device tools for actual
physical usage. Adding estimates to reservations would count the same model
twice.

#### 15.2.6 Embedding and Reranking

`inference_requests_total` and `inference_active_requests` cover requests
after admission. They exclude time waiting for admission and attempts that
fail or are cancelled before admission. Filter by `runtime` and `operation`.
Use `operation="embedding"` here and `gen_ai_operation_name="embeddings"`
for the GenAI metrics. Both use `rerank` for reranking.

For `batchseq`, compare `batchseq_queue_wait_seconds` with batch width
(`batchseq_items`) and batch count (`batchseq_batches_total`). A wider batch
can increase throughput while requests wait longer.

#### 15.2.7 IMC Sessions

The incremental message cache (IMC) gauges identify working entries by
`model_id` and `entry`. The BUI and Grafana **IMC Sessions** tables show
current snapshots. An entry can be reused, so its label does not identify a
conversation across time. For model-wide system caches, open **System Caches**
on the BUI **IMC Sessions** page.

| Metric                                      | Meaning                                                                          |
| ------------------------------------------- | -------------------------------------------------------------------------------- |
| `imc_session_state`                         | `1` for the matching `state` (`active`, `idle` or `empty`), `0` for the others.  |
| `imc_session_messages`                      | Complete messages retained for reuse.                                            |
| `imc_session_context_tokens`                | Tokens in the retained context.                                                  |
| `imc_session_allocated_tokens`              | Largest context still covered by the retained allocation, in tokens.             |
| `imc_session_latest_request_messages`       | Messages in the latest completed request for this entry.                         |
| `imc_session_latest_request_input_tokens`   | Full input for that request, including the template text that starts generation. |
| `imc_session_latest_request_output_tokens`  | Generated tokens, including reasoning.                                           |
| `imc_session_latest_request_context_tokens` | Latest completed input plus generated output.                                    |
| `imc_session_peak_context_tokens`           | Largest live context observed for this entry, including generated output.        |
| `imc_session_window_tokens`                 | Configured context window.                                                       |
| `imc_session_used_percent`                  | Percentage of the window occupied by retained context.                           |
| `imc_session_peak_used_percent`             | Percentage of the window reached at peak context.                                |
| `imc_session_has_media`                     | `1` when the retained context includes media, otherwise `0`.                     |
| `imc_session_last_used_timestamp_seconds`   | Unix time of last use for eviction, or zero if never used.                       |

Retained context can change while Kronk prepares a new prompt. Latest-request
values still describe the previous completion, and peak usage can come from
an even earlier request. Use peak usage to assess window pressure and retained
context to assess reuse. For cache diagnostics, also check
`imc_snapshot_skipped_total` and `imc_pure_hit_stale_session_total`.

#### 15.2.8 PromQL Examples

Run each expression separately. These examples assume one scrape per server.
If both bundled targets reach the same process, add a filter such as
`{deployment="container"}` to every metric selector before aggregation.
For averages, sum the rates of the totals and counts separately so each
observation has equal weight.

Mean TTFT by model in seconds:

```promql
sum by (gen_ai_request_model) (rate(gen_ai_server_time_to_first_token_seconds_sum[5m]))
  / sum by (gen_ai_request_model) (rate(gen_ai_server_time_to_first_token_seconds_count[5m]))
```

Estimated 99th percentile (P99) TTFT by model in seconds:

```promql
histogram_quantile(0.99,
  sum by (le, gen_ai_request_model) (rate(gen_ai_server_time_to_first_token_seconds_bucket[5m])))
```

Chat errors per second by model and class:

```promql
sum by (model_id, class) (rate(chat_errors_total[5m]))
```

P99 chat queue wait by model in seconds:

```promql
histogram_quantile(0.99,
  sum by (le, model_id) (rate(chat_queue_wait_seconds_bucket[5m])))
```

Input tokens per second across operations by model:

```promql
sum by (gen_ai_request_model) (rate(gen_ai_client_inference_usage_input_tokens_total[5m]))
```

Aggregate output tokens per second by model:

```promql
sum by (gen_ai_request_model) (rate(gen_ai_client_inference_usage_output_tokens_total[5m]))
```

Harmonic mean decode speed in tokens per second by model:

```promql
sum by (gen_ai_request_model) (rate(gen_ai_server_time_per_output_token_seconds_count[5m]))
  / sum by (gen_ai_request_model) (rate(gen_ai_server_time_per_output_token_seconds_sum[5m]))
```

Mean sequence-batch width in items by model and operation:

```promql
sum by (model_id, operation) (rate(batchseq_items_sum[5m]))
  / sum by (model_id, operation) (rate(batchseq_items_count[5m]))
```

Pool evictions over five minutes:

```promql
increase(pool_evictions_total[5m])
```

Memory reservation rejections over five minutes by reason:

```promql
sum by (reason) (increase(resman_reserve_rejections_total[5m]))
```

### 15.3 Bundled Observability Stack

The Docker Compose stack in `zarf/docker/compose.yaml` provides a Kronk
dashboard and preconfigured Grafana data sources. It runs separately from
the model server.

Runtime data persists under `~/.kronk/docker/`, in the `grafana`, `prometheus`,
`tempo`, `loki`, and `alloy` subdirectories. Startup prepares directory ownership
for the containers' users. Configuration and dashboards remain read-only mounts
from `zarf/docker/`. Stopping or removing containers does not delete host data.
Existing container data and named volumes are not migrated automatically; back
them up and copy required history before switching to these directories.

```text
Prometheus :9090 ── scrapes ──▶ Kronk :11445/metrics
Kronk ── OTLP gRPC :4317 ─────▶ Tempo :3200
Docker logs ──▶ Alloy :3102 ──▶ Loki :3101

Grafana :3100 queries Prometheus, Tempo and Loki
```

**Use this stack on a trusted development network.** Grafana grants anonymous
Admin access and Compose publishes ports beyond loopback by default. Restrict
ports and configure authentication before allowing remote access. Alloy has
Docker socket access and can collect logs from other containers. It does not
automatically collect standard output from a native Kronk process.

#### 15.3.1 Start and Verify the Stack

From the repository root with Docker Compose running, pull the supporting
images once and start the services in the foreground. The image download
also includes Open WebUI, which the observability stack does not start.

```shell
make install-docker
make grafana-up
```

In a second terminal, open Grafana:

```shell
make grafana-browse
```

Check [Prometheus targets](http://localhost:9090/targets) for an `UP` target
matching your server. Send an inference request, then open the Kronk dashboard
in [Grafana](http://localhost:3100/). Prometheus defaults to a 15-second scrape
interval but scrapes Kronk every 5 seconds with a 2-second timeout. The stack
configures one hour of retention for Prometheus metrics and Tempo traces.

#### 15.3.2 Choose the Right Target

| Kronk location        | Prometheus target            | `deployment` | Tempo address for Kronk |
| --------------------- | ---------------------------- | ------------ | ----------------------- |
| Host                  | `host.docker.internal:11445` | `host`       | `localhost:4317`        |
| Kronk Compose network | `kronk:11445`                | `container`  | `tempo:4317`            |

An unused target normally shows `DOWN`. For a native server, Docker must
resolve `host.docker.internal` and reach the debug listener. Some runtimes
cannot reach host loopback. Use a restricted private interface if necessary.

The [Kronk Compose files](https://www.kronkai.com/manual#23-container-quick-start)
share `kronk-net` with the stack. For example, start the CPU service with
trace export from the repository root:

```shell
KRONK_TEMPO_HOST=tempo:4317 docker compose -f zarf/docker/kronk/compose.yaml up -d
```

If the container publishes the debug port on `0.0.0.0`, both targets may
reach that container. Check `up{job="kronk"}` in Prometheus. The bundled
dashboard has no deployment selector. To avoid double-counting, use Grafana
Explore with a `deployment` filter or remove the duplicate scrape target.

Stop the observability services from the repository root:

```shell
make grafana-down
```

### 15.4 OpenTelemetry Tracing

Kronk exports sampled traces over **unencrypted OTLP gRPC**. Use a trusted
network. A trace can show how one request split its time among preparation,
cache processing, queueing, prefill and token generation.

| Setting              | Flag                   | Environment variable       | Default          |
| -------------------- | ---------------------- | -------------------------- | ---------------- |
| Collector            | `--tempo-host`         | `KRONK_TEMPO_HOST`         | `localhost:4317` |
| Service              | `--tempo-service-name` | `KRONK_TEMPO_SERVICE_NAME` | `kronk`          |
| Sampling probability | `--tempo-probability`  | `KRONK_TEMPO_PROBABILITY`  | `0.25`           |

Kronk checks for the collector at startup. If unavailable, the server still
accepts requests and checks again every 60 seconds. Tracing starts when a
check succeeds. Earlier requests are not exported retroactively.

For example, sample about 5% of eligible new traces:

```shell
kronk server start --tempo-host localhost:4317 --tempo-probability 0.05
```

The probability applies to traces that start at Kronk. Use `1.0` to sample
all eligible new traces during a short investigation or `0.0` to sample
none. With an incoming W3C Trace Context parent, Kronk inherits the parent's
sampling decision. Liveness and readiness are excluded from sampling.

In Grafana Explore, select Tempo and search by service name and time range.
A `trace_id` in a log can identify an unsampled request. It does not guarantee
that Tempo received or still retains a trace.

### 15.5 Profiling and Runtime Visualization

Open [Statsviz](http://localhost:11445/debug/statsviz) for live heap,
allocation, goroutine, garbage collection and scheduler charts. If a spike
recurs, capture a short profile while reproducing it. Profiling and runtime
tracing add overhead. Keep captures private, as they can contain sensitive
process details.

With the Go tools installed, run one command at a time for a 30-second CPU
sample, a heap profile or a text snapshot of goroutine stacks:

```shell
go tool pprof 'http://localhost:11445/debug/pprof/profile?seconds=30'
go tool pprof 'http://localhost:11445/debug/pprof/heap'
curl 'http://localhost:11445/debug/pprof/goroutine?debug=2'
```

The Go heap excludes native model allocations and GPU memory. Compare it
with process and device memory before concluding that a model leaked memory.
For an interactive CPU profile, use a free local port:

```shell
go tool pprof -http=localhost:8082 \
  'http://localhost:11445/debug/pprof/profile?seconds=30'
```

To inspect scheduling and pauses within the process, capture a Go execution
trace. This records runtime activity across requests, unlike a distributed
trace in Tempo that follows one request across services.

```shell
curl -fsS 'http://localhost:11445/debug/pprof/trace?seconds=5' -o kronk.trace
go tool trace kronk.trace
```

### 15.6 Logging

Kronk writes structured JSON server logs to standard output by default.
Where you read them depends on how you started the server.

| Launch mode                    | Where to look                                                                          |
| ------------------------------ | -------------------------------------------------------------------------------------- |
| Foreground                     | Terminal running `kronk server start`                                                  |
| Detached                       | `kronk server logs` with the same data root. The default file is `~/.kronk/kronk.log`. |
| Docker container named `kronk` | `docker logs -f kronk` or Loki when Alloy is collecting the container's logs           |
| User systemd service           | `journalctl --user -u kronk -f`                                                        |

Use `time`, `level`, `service`, `msg` and `file` to locate an event. Match
`trace_id` across records for the same request. Kronk can use a valid trace
ID even without sampling or a fallback correlation ID when no trace ID is
available. Search the logs even if Tempo has no matching trace.

By default, Kronk omits sensitive prompts, responses and detailed model
configuration. To include them temporarily on an isolated local server:

```shell
kronk server start --insecure-logging
```

The environment equivalent is `KRONK_INSECURE_LOGGING=true`. Keep it off in
production and when forwarding logs to shared storage. Restart without the
setting after debugging. Removing it does not erase previously collected logs.
For llama.cpp diagnostics, `KRONK_LLAMA_LOG=1` enables separate backend logs.

#### Reading model memory logs

After a language model loads, search for its `model_id` and compare these
records from the same load. They describe memory at load time. They do not
track peak usage during inference.

| Record | What to look for |
| --- | --- |
| `model-memory` | `tensor_bytes` describes the model weights. Compare `estimated_vram_bytes` and `estimated_slot_bytes` with your planned configuration. `available_ram_bytes` refers to host RAM. |
| `context-memory` | Use `context` to distinguish the target, drafter or individual pool contexts. `shared_model` indicates shared weights. `compute_shareable` indicates whether compute buffers can be shared, without confirming actual savings. |
| `device-memory` | For each device and context, `moe_borrow_bytes` and `moe_borrow_max_tokens` describe the MoE cache borrowing allowance. They do not measure cache hits. |

In `model-memory`, compare `estimated_block_count` from the VRAM estimate
with `placement_layers`, the number of weight layers llama.cpp considers for
placement. This count includes NextN layers and excludes the output layer
and extra passes that reuse weights. It does not tell you how many layers
reside on the GPU. A drafter with separate weights reports its own
`placement_layers` in `context-memory`.

Available fields vary by model and backend. A missing value does not mean
zero. Do not subtract potential savings from the [pool reservation](#1525-model-pool-and-memory-budgets).
Use OS and GPU monitoring tools to measure actual usage under load.

### 15.7 Diagnosing Performance and Availability

Compare the same model, workload and time interval across signals. Check
whether the model was already loaded and how many requests ran concurrently.

| Symptom                                       | What to check next                                                                                                    |
| --------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| Readiness succeeds but inference fails        | Verify the model ID, inspect the memory budget and read the first load error in the logs.                             |
| Only the first request is slow                | Compare model and projector load times with a repeat request. Check evictions if the delay keeps returning.           |
| First tokens slow down under load             | Compare P99 queue wait with prefill time. If both stay low, inspect a trace and check client buffering and reasoning. |
| Throughput rises but each stream slows        | Compare TPOT with active streams. Aggregate throughput can hide slower individual requests.                           |
| TTFT looks good while clients time out        | Check cancellations and failed request durations. Successful chats alone contribute to TTFT.                          |
| Context usage looks lower than expected       | Compare retained, latest completed and peak IMC context for the same entry.                                           |
| Grafana shows no data or doubled rates        | Check the active targets, deployment labels and time range. Confirm the operation has occurred.                       |
| Metrics appear but traces or logs are missing | Check the collector address, sampling and retention. For native servers, read stdout or service logs directly.        |

---

Next: [Chapter 16: MCP Service](https://www.kronkai.com/manual#chapter-16-mcp-service)
