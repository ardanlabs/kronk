// Package training defines the document-preparation and model-training job.
// Foundation owns execution; this package supplies training inputs and steps.
package training

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	datasetstore "github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/datasets/store"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/extract"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/generate"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/preview"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/verify"
	optimization "github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training/evaluate"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training/publish"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training/split"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training/train"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/moxiedb"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/providers"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/uploads"
	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/pool"
	"github.com/ardanlabs/kronk/sdk/tools/models"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
)

//go:embed job.yaml
var jobYAML []byte

const storageDirectory = "training-jobs"

// Request selects either document preparation or an imported prepared dataset.
type Request struct {
	ID              string                          `json:"id"`
	PreparationOnly bool                            `json:"preparation_only,omitzero"`
	Model           string                          `json:"model"`
	Training        optimization.Training           `json:"training"`
	DatasetID       string                          `json:"dataset_id,omitzero"`
	Prepare         *preparation.PreparationRequest `json:"prepare,omitzero"`
	SavedDataset    *SavedDataset                   `json:"saved_dataset,omitzero"`
	// Only an extraction recovery can supply a cached prefix of this request.
	ExtractionRun string `json:"extraction_run,omitempty"`
	Extracted     int    `json:"extracted,omitempty"`
}

// SavedDataset selects a saved dataset version as training input. Training reads
// the version's records from the dataset store; nothing is uploaded.
type SavedDataset struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	// CompareVersion groups evaluation results without changing training input.
	CompareVersion int `json:"compare_version,omitzero"`
}

// Artifacts retains the outputs owned by each stage of the job.
type Artifacts struct {
	Preview     *preparation.PreparationResult `json:"preview,omitzero"`
	Preparation *preparation.PreparationResult `json:"preparation,omitzero"`
	Training    optimization.Artifacts         `json:"training"`
}

// State combines an execution observation with training output readiness and ETA.
// Catalog persistence uses a sanitized projection; execution history and stage
// artifacts retain their existing formats.
type State struct {
	tmprl.Run[Request, Artifacts]
	EvaluationAvailable bool
	AdapterAvailable    bool
	RemainingSeconds    int64
	Processing          *preparation.Budget `json:"-"`
	FailureReason       string
	ExtendDocumentID    string         `json:"extend_document_id,omitempty"`
	AddedRecords        int            `json:"added_records,omitempty"`
	FailedSource        int            `json:"-"`
	FailedDocument      string         `json:"-"`
	FailureLog          []FailureEntry `json:"failure_log,omitempty"`
	FailureDetails      string         `json:"failure_details,omitempty"`
	Issues              []RunIssue     `json:"issues,omitempty"`
}

// RunIssue contains only a stable diagnostic code and counts, never error text.
type RunIssue struct {
	Code     string `json:"code"`
	Count    int    `json:"count"`
	Required int    `json:"required,omitempty"`
}

// Describe interprets an execution observation without querying or changing it.
func Describe(run tmprl.Run[Request, Artifacts]) State {
	state := State{
		Run:                 run,
		EvaluationAvailable: run.Artifacts.Training.Report != "",
		AdapterAvailable: (run.Status == tmprl.StatusCompleted || run.Status == optimization.StatusNeedsImprovement) &&
			run.Artifacts.Training.Report != "" && run.Artifacts.Training.Adapter != "",
		FailureReason: FailureReason(run.FailureTypes),
		FailureLog:    failureLog(run),
	}
	if p := run.Request.Prepare; p != nil && p.ExtendDocumentID != "" {
		state.ExtendDocumentID = p.ExtendDocumentID
		if result := run.Artifacts.Preparation; result != nil && result.SavedVersion != 0 && result.TrainingRecords != nil {
			state.AddedRecords = *result.TrainingRecords - result.SavedSkippedRecords
		}
	}
	if run.Status == tmprl.StatusFailed {
		state.FailureDetails = run.Error
		for _, stage := range run.Stages {
			for _, step := range stage.Steps {
				if state.FailureDetails == "" && step.Status == tmprl.StatusFailed {
					state.FailureDetails = step.LastError
				}
			}
		}
	}
	if run.Progress != nil && run.Status == tmprl.StatusRunning && !run.StateStale && run.Progress.Stage == run.Stage && run.Progress.Step == run.Step {
		state.RemainingSeconds = int64(run.Progress.Remaining().Round(time.Second) / time.Second)
	}
	return state
}

// Config supplies worker-local training resources, not execution policies.
// Models maps approved identifiers to GGUF paths. Empty paths are resolved from
// ModelCatalog when training is submitted or executed, not at worker startup.
// Trainer defaults to GoMLX.
// ModelPool supplies KMS inference for the default trainer and completer.
type Config struct {
	TaskQueue       string
	Namespace       string
	Uploads         *uploads.Store
	Datasets        *datasetstore.Store
	MoxieDB         *moxiedb.DB
	StorageRoot     string
	ModelConfigFile string
	Models          map[string]string
	ModelCatalog    *models.Models
	Trainer         optimization.Trainer
	ModelPool       *pool.Pool
	Extractor       preparation.DocumentExtractor
	Completer       preparation.ModelCompleter
	Log             applog.Logger
}

// Job validates training submissions and connects stage resources to the runner.
type Job struct {
	cfg    Config
	client client.Client
	jobs   *tmprl.Jobs[Request, Artifacts]
}

// New constructs the job without contacting Temporal or loading a model.
// The host owns the client, providers, storage, and worker lifetimes.
func New(c client.Client, cfg Config) (*Job, error) {
	if cfg.Uploads == nil || cfg.StorageRoot == "" {
		return nil, fmt.Errorf("%w: uploads and execution storage root are required", tmprl.ErrInvalidArgument)
	}
	root, err := filepath.Abs(cfg.StorageRoot)
	if err != nil {
		return nil, fmt.Errorf("resolving execution storage: %w", err)
	}
	cfg.StorageRoot = root
	if cfg.Datasets == nil {
		cfg.Datasets, err = datasetstore.New(datasetstore.Config{Root: filepath.Join(root, "preparation-datasets")})
		if err != nil {
			return nil, err
		}
	}
	if cfg.TaskQueue == "" {
		cfg.TaskQueue = "moxie-training"
	}
	if cfg.Namespace == "" {
		cfg.Namespace = "default"
	}
	cfg.Models = maps.Clone(cfg.Models)
	for id, path := range cfg.Models {
		if strings.TrimSpace(id) == "" || path == "" && cfg.ModelCatalog == nil {
			return nil, fmt.Errorf("%w: model identifiers and paths are required", tmprl.ErrInvalidArgument)
		}
		if path == "" {
			continue
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("resolving model: %w", err)
		}
		cfg.Models[id] = absolute
	}
	if cfg.Trainer == nil {
		cfg.Trainer, err = optimization.NewGoMLXTrainer(cfg.ModelPool)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Completer == nil && cfg.ModelPool != nil {
		cfg.Completer, err = providers.NewKMSCompleter(cfg.ModelPool)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Log == nil {
		cfg.Log = applog.FmtLogger
	}
	j := Job{cfg: cfg, client: c}
	jobs, err := tmprl.New(c, tmprl.Config[Request, Artifacts]{
		Names:     tmprl.Names{Workflow: "moxie.training.Job", Activity: "moxie.training.Step", Memo: "moxie.training.job", Query: "training-state", Control: "training-control"},
		TaskQueue: cfg.TaskQueue, Queue: j.queue, StorageRoot: cfg.StorageRoot, StorageDirectory: storageDirectory,
		Steps: j.steps(), Outcomes: []tmprl.Status{optimization.StatusNeedsImprovement}, Log: cfg.Log,
	})
	if err != nil {
		return nil, err
	}
	plan, err := tmprl.ParseJob(jobYAML)
	if err != nil {
		return nil, fmt.Errorf("loading training definition: %w", err)
	}
	if err := jobs.ValidatePlan(plan); err != nil {
		return nil, err
	}
	j.jobs = jobs
	return &j, nil
}

// Jobs exposes foundation's worker and infrastructure APIs to the host.
// Application callers use Start, Get, List, review methods, and Stop instead.
func (j *Job) Jobs() *tmprl.Jobs[Request, Artifacts] { return j.jobs }

// queue gives runs that train their own queue, so one preparation and one
// training run side by side. Preparation runs use TaskQueue.
func (j *Job) queue(r Request) string {
	if r.PreparationOnly {
		return j.cfg.TaskQueue
	}
	return j.cfg.TaskQueue + "-train"
}

// Workers creates one worker per queue: preparation and training. The host
// starts and stops them.
func (j *Job) Workers() []worker.Worker {
	training := j.jobs.NewQueueWorker(j.queue(Request{}))
	if j.cfg.MoxieDB != nil {
		training = &queueWorker{Worker: training, job: j}
	}
	return []worker.Worker{j.jobs.NewWorker(), training}
}

// Datasets exposes the configured reusable asset store for host integration.
// HTTP dependencies are supplied explicitly by the host, not discovered here.
func (j *Job) Datasets() *datasetstore.Store { return j.cfg.Datasets }

var (
	ErrNotFound      = errors.New("training resource not found")
	ErrAlreadyExists = errors.New("training job already exists")
	ErrUnavailable   = errors.New("training service is unavailable")
)

// executionError provides application error identities while preserving the cause.
func executionError(err error) error {
	if _, ok := errors.AsType[*serviceerror.NotFound](err); ok {
		return errors.Join(ErrNotFound, err)
	}
	if _, ok := errors.AsType[*serviceerror.WorkflowExecutionAlreadyStarted](err); ok {
		return errors.Join(ErrAlreadyExists, err)
	}
	if _, ok := errors.AsType[*serviceerror.Unavailable](err); ok {
		return errors.Join(ErrUnavailable, err)
	}
	if _, ok := errors.AsType[*serviceerror.DeadlineExceeded](err); ok {
		return errors.Join(context.DeadlineExceeded, err)
	}
	return err
}

// FinishPreparation ends training-example generation at the next verified batch.
// It neither resumes a paused job nor changes the evaluation time allowance.
func (j *Job) FinishPreparation(ctx context.Context, e tmprl.Execution) error {
	if err := e.Validate(); err != nil {
		return err
	}
	run, err := j.Get(ctx, e)
	if err != nil {
		return err
	}
	b := run.Processing
	if !run.Request.PreparationOnly || b == nil || run.Status != tmprl.StatusRunning || run.StateStale || run.Step != "generate" || run.ControlAction == "pause" || b.Used >= b.Limit || !b.CanFinish {
		return tmprl.ErrControlConflict
	}
	root, err := os.OpenRoot(filepath.Join(j.cfg.StorageRoot, storageDirectory, run.RunID, "steps", "preparation"))
	if err != nil {
		return err
	}
	defer root.Close()
	return preparation.RequestFinish(root)
}

// Get reads execution state and interprets training-specific output readiness.
func (j *Job) Get(ctx context.Context, e tmprl.Execution) (State, error) {
	var attempt moxiedb.Attempt
	if j.cfg.MoxieDB != nil {
		deleted, err := j.cfg.MoxieDB.IsDeletedExecution(ctx, j.cfg.Namespace, e.WorkflowID, e.RunID)
		if err != nil {
			return State{}, err
		}
		if deleted {
			return State{}, ErrNotFound
		}
		attempt, err = j.cfg.MoxieDB.GetAttempt(ctx, jobIdentity(j.cfg.Namespace, e.WorkflowID)+"/1")
		if err != nil && !errors.Is(err, moxiedb.ErrNotFound) {
			return State{}, err
		}
	}
	run, err := j.jobs.Get(ctx, e)
	if err != nil {
		return State{}, executionError(err)
	}
	if j.cfg.MoxieDB != nil {
		if attempt.AttemptID == "" {
			attempt, err = j.registerAttempt(ctx, run)
		} else {
			err = j.cfg.MoxieDB.LinkAttemptRun(ctx, attempt.AttemptID, run.RunID)
		}
		if err == nil {
			err = j.observe(ctx, attempt, run)
		}
		if err != nil {
			return State{}, err
		}
	}
	state := Describe(run)
	state.Issues = j.runIssues(run)
	p := run.Request.Prepare
	if p != nil && p.TimeLimitMinutes > 0 && tmprl.ValidName(run.RunID) {
		root, openErr := os.OpenRoot(filepath.Join(j.cfg.StorageRoot, storageDirectory, run.RunID, "steps", "preparation"))
		if openErr == nil {
			state.Processing, _ = preparation.ReadBudget(root)
			root.Close()
		}
	}
	if run.Status != tmprl.StatusFailed || !run.Request.PreparationOnly || p == nil || run.Step != "extract" {
		return state, nil
	}
	switch state.FailureReason {
	case failureEmpty, failurePageRange, failureExtractionFailed, failureExtractorUnavailable, failureNoSourceUnits:
	default:
		return state, nil
	}
	index, id := 1, p.DatasetID
	if len(p.AdditionalSources) > 0 {
		data, err := os.ReadFile(filepath.Join(j.cfg.StorageRoot, storageDirectory, run.RunID, "steps", "preparation", "failed-source.json"))
		if err != nil || json.Unmarshal(data, &index) != nil || index < 1 || index > len(p.AdditionalSources)+1 {
			return state, nil
		}
		if index > 1 {
			id = p.AdditionalSources[index-2].DatasetID
		}
	}
	if file, err := j.cfg.Uploads.Get(ctx, id); err == nil {
		state.FailedSource, state.FailedDocument = index, file.Name
	}
	return state, nil
}

// RecoverExtraction builds the next attempt from the original execution, never
// client-supplied paths, uploads, settings or document positions.
func (s State) RecoverExtraction(skip bool) (Request, error) {
	if s.Status != tmprl.StatusFailed || s.Request.Prepare == nil || s.FailedSource < 1 || s.FailedSource > len(s.Request.Prepare.AdditionalSources)+1 {
		return Request{}, fmt.Errorf("%w: no failed document to recover", tmprl.ErrInvalidArgument)
	}
	r := s.Request
	p := *r.Prepare
	r.ID = "recover-" + s.RunID
	r.ExtractionRun, r.Extracted = s.RunID, s.FailedSource-1
	if skip {
		if len(p.AdditionalSources) == 0 || s.FailureReason == failureExtractorUnavailable {
			return Request{}, fmt.Errorf("%w: cannot skip this document", tmprl.ErrInvalidArgument)
		}
		sources := append([]preparation.Source{{DatasetID: p.DatasetID, PageStart: p.PageStart, PageEnd: p.PageEnd}}, p.AdditionalSources...)
		sources = slices.Delete(sources, s.FailedSource-1, s.FailedSource)
		p.DatasetID, p.PageStart, p.PageEnd = sources[0].DatasetID, sources[0].PageStart, sources[0].PageEnd
		p.AdditionalSources = sources[1:]
	}
	r.Prepare = &p
	return r, nil
}

// List preserves runner ordering and pagination and interprets each observation.
func (j *Job) List(ctx context.Context, options tmprl.ListOptions) ([]State, []byte, error) {
	runs, next, err := j.jobs.List(ctx, options)
	if err != nil {
		return nil, nil, executionError(err)
	}
	states := make([]State, len(runs))
	for i, run := range runs {
		states[i] = Describe(run)
	}
	return states, next, nil
}

// Stop requests cooperative cancellation without deleting committed outputs.
// Acceptance is not terminal completion; Get or List establishes that outcome.
func (j *Job) Stop(ctx context.Context, e tmprl.Execution) error {
	if j.cfg.MoxieDB == nil {
		return executionError(j.jobs.Stop(ctx, e))
	}
	intent, err := j.beginControl(ctx, e, "stop", tmprl.Decision{})
	if err != nil || intent.State == "accepted" {
		return err
	}
	return j.settleControl(ctx, intent, executionError(j.jobs.Stop(ctx, e)))
}

// Start submits the embedded plan after validating and copying training inputs.
// Prepared JSONL skips preparation. Documents wait for Preview review;
// preparation-only runs finish after Verify, while combined runs wait for
// explicit authorization to enter Training, using one reserved worker.
func (j *Job) Start(ctx context.Context, input Request) (tmprl.Run[Request, Artifacts], error) {
	input.ID = strings.TrimSpace(input.ID)
	if input.ID == "" {
		input.ID = "training-" + rand.Text()
	}
	if j.cfg.MoxieDB != nil {
		return j.catalogSubmit(ctx, input)
	}
	input, plan, err := j.submission(ctx, input)
	if err != nil {
		return tmprl.Run[Request, Artifacts]{}, err
	}
	submission := tmprl.JobInput[Request]{Job: &plan, Request: input}
	switch {
	case input.PreparationOnly:
		submission.ControlStage = "preparation"
	case input.Prepare == nil:
		submission.ControlStage = "training"
	}
	run, err := j.jobs.Submit(ctx, input.ID, submission)
	return run, executionError(err)
}

func (j *Job) submission(ctx context.Context, input Request) (Request, tmprl.Job, error) {
	input, err := j.validate(ctx, input)
	if err != nil {
		return Request{}, tmprl.Job{}, err
	}
	plan, err := tmprl.ParseJob(jobYAML)
	if err != nil {
		return Request{}, tmprl.Job{}, err
	}
	if input.Prepare == nil {
		plan.Stages = slices.DeleteFunc(plan.Stages, func(stage tmprl.Stage) bool { return stage.Name == "preparation" })
	} else if input.Prepare.SkipReview {
		for i, step := range plan.Stages[0].Steps {
			if step.Name == "preview" {
				plan.Stages[0].Steps[i].WaitAfter = ""
			}
		}
	}
	if input.PreparationOnly {
		plan.Stages = slices.DeleteFunc(plan.Stages, func(stage tmprl.Stage) bool { return stage.Name == "training" })
		plan.Stages[0].WaitAfter = ""
		if input.Prepare.TimeLimitMinutes > 0 {
			// The 24-hour infrastructure timeout would preempt a full-day
			// processing interval after extraction, or a later Add time.
			stage := &plan.Stages[0]
			stage.Timeout = plan.ReservationTimeout
			for i := range stage.Steps {
				if stage.Steps[i].Name != "extract" {
					stage.Steps[i].Timeout = stage.Timeout
				}
			}
		}
	}
	return input, plan, nil
}

// ContinuePreview accepts edits to the saved examples and releases Preview.
// The receipt acknowledges accepted input, not completion of the full dataset.
func (j *Job) ContinuePreview(ctx context.Context, e tmprl.Execution, decision tmprl.Decision) (tmprl.Decision, error) {
	if err := decision.Validate(); err != nil {
		return tmprl.Decision{}, err
	}
	run, err := j.jobs.Get(ctx, e)
	if err != nil {
		return tmprl.Decision{}, executionError(err)
	}
	if run.Request.Prepare == nil || decision.CheckpointID != run.RunID+"/preparation/preview/preview-review" {
		return tmprl.Decision{}, fmt.Errorf("%w: decision must identify this run's Preview", tmprl.ErrInvalidArgument)
	}
	review, err := preview.ValidateReview(*run.Request.Prepare, run.Artifacts.Preview, decision.Payload)
	if err != nil {
		return tmprl.Decision{}, err
	}
	// Preserve legacy receipts. Larger reviews only journal what changed;
	// the immutable preview already holds the evidence and source identity.
	payload := review
	if len(review.Records) > 5 {
		payload = preparation.Review{Count: len(review.Records)}
		for i, record := range review.Records {
			original := run.Artifacts.Preview.Preview[i]
			if record.Prompt != strings.TrimSpace(original.Prompt) || record.Target != optimization.Normalized(original.Target) {
				payload.Edits = append(payload.Edits, preparation.ReviewEdit{Position: i + 1, Prompt: record.Prompt, Target: record.Target})
			}
		}
	}
	decision.Payload, err = json.Marshal(payload)
	if err != nil {
		return tmprl.Decision{}, err
	}
	for _, accepted := range run.Decisions {
		if accepted.CheckpointID == decision.CheckpointID {
			if accepted.SubmissionID == decision.SubmissionID && bytes.Equal(accepted.Payload, decision.Payload) {
				return accepted, nil
			}
			return tmprl.Decision{}, fmt.Errorf("%w: Preview review conflicts with accepted input", tmprl.ErrInvalidArgument)
		}
	}
	if run.Status.Terminal() || run.Checkpoint == nil || run.Checkpoint.ID != decision.CheckpointID || run.Checkpoint.Stage != "preparation" || run.Checkpoint.Step != "preview" {
		return tmprl.Decision{}, fmt.Errorf("%w: Preview is not waiting for review", tmprl.ErrInvalidArgument)
	}
	if p := run.Request.Prepare; p.ExtendDocumentID != "" {
		base, err := j.cfg.Datasets.Records(ctx, p.TargetDatasetID, p.BaseVersion)
		if err != nil {
			return tmprl.Decision{}, err
		}
		if len(optimization.ContributionRecords(base, review.Records)) != len(review.Records) {
			return tmprl.Decision{}, fmt.Errorf("%w: a preview question already exists in the dataset; edit it before continuing", tmprl.ErrInvalidArgument)
		}
	}
	return j.decide(ctx, e, "preview_review", decision)
}

// StartTraining authorizes the Training stage only after document preparation
// completes with a training-ready dataset. Decision has no application payload.
func (j *Job) StartTraining(ctx context.Context, e tmprl.Execution, decision tmprl.Decision) (tmprl.Decision, error) {
	if err := decision.Validate(); err != nil {
		return tmprl.Decision{}, err
	}
	if len(decision.Payload) != 0 {
		return tmprl.Decision{}, fmt.Errorf("%w: StartTraining does not accept a payload", tmprl.ErrInvalidArgument)
	}
	run, err := j.jobs.Get(ctx, e)
	if err != nil {
		return tmprl.Decision{}, executionError(err)
	}
	if run.Request.Prepare == nil || decision.CheckpointID != run.RunID+"/preparation//start-training" {
		return tmprl.Decision{}, fmt.Errorf("%w: decision must identify this run's completed Preparation", tmprl.ErrInvalidArgument)
	}
	for _, accepted := range run.Decisions {
		if accepted.CheckpointID == decision.CheckpointID {
			if accepted.SubmissionID == decision.SubmissionID && bytes.Equal(accepted.Payload, decision.Payload) {
				return accepted, nil
			}
			return tmprl.Decision{}, fmt.Errorf("%w: Training authorization conflicts with accepted input", tmprl.ErrInvalidArgument)
		}
	}
	if run.Status.Terminal() || run.Checkpoint == nil || run.Checkpoint.ID != decision.CheckpointID || run.Checkpoint.Stage != "preparation" || run.Checkpoint.Step != "" || !slices.ContainsFunc(run.Stages, func(stage tmprl.StageState) bool {
		return stage.Name == "preparation" && stage.Status == tmprl.StatusCompleted
	}) {
		return tmprl.Decision{}, fmt.Errorf("%w: Preparation has not completed", tmprl.ErrInvalidArgument)
	}
	if _, err := j.records(ctx, run.Request, run.Artifacts, run.RunID); err != nil {
		return tmprl.Decision{}, err
	}
	return j.decide(ctx, e, "authorize_training", decision)
}

// Evaluation reads the persisted report, including a rejected candidate's report.
func (j *Job) Evaluation(ctx context.Context, e tmprl.Execution) (evaluate.EvaluationReport, error) {
	file, err := j.openArtifact(ctx, e, false)
	if err != nil {
		return evaluate.EvaluationReport{}, err
	}
	defer file.Close()
	var report evaluate.EvaluationReport
	err = json.NewDecoder(tmprl.ContextReader{Context: ctx, Reader: file}).Decode(&report)
	return report, err
}

// OpenAdapter streams a saved, evaluated adapter. The caller closes it.
func (j *Job) OpenAdapter(ctx context.Context, e tmprl.Execution) (io.ReadCloser, error) {
	file, err := j.openArtifact(ctx, e, true)
	if err != nil {
		return nil, err
	}
	return file, nil
}

// OpenDataset streams a completed preparation dataset, even if it is too small
// for training. The caller closes it. Artifact paths never select the file.
func (j *Job) OpenDataset(ctx context.Context, e tmprl.Execution) (io.ReadCloser, error) {
	if j.cfg.MoxieDB != nil {
		deleted, err := j.cfg.MoxieDB.IsDeletedExecution(ctx, j.cfg.Namespace, e.WorkflowID, e.RunID)
		if err != nil {
			return nil, err
		}
		if deleted {
			return nil, ErrNotFound
		}
	}
	run, err := j.jobs.Get(ctx, e)
	if err != nil {
		return nil, executionError(err)
	}
	if run.Request.Prepare == nil || run.Artifacts.Preparation == nil || run.Artifacts.Preparation.RecordsPath == "" || run.Artifacts.Preparation.DatasetID != run.Request.Prepare.DatasetID {
		return nil, fmt.Errorf("%w: prepared dataset is not available", tmprl.ErrInvalidArgument)
	}
	if result := run.Artifacts.Preparation; result.SavedDatasetID != "" {
		if _, err := j.dataset(ctx, result.SavedDatasetID, result.SavedVersion); err != nil {
			return nil, err
		}
		records, err := j.cfg.Datasets.Records(ctx, result.SavedDatasetID, result.SavedVersion)
		if err != nil {
			return nil, err
		}
		var data bytes.Buffer
		for _, record := range records {
			if err := json.NewEncoder(&data).Encode(record); err != nil {
				return nil, err
			}
		}
		return io.NopCloser(&data), nil
	}
	return j.openRunFile(ctx, e, run.Request, "preparation", "dataset.jsonl")
}

// =============================================================================

func (j *Job) validate(ctx context.Context, r Request) (Request, error) {
	r.ID, r.Model, r.DatasetID = strings.TrimSpace(r.ID), strings.TrimSpace(r.Model), strings.TrimSpace(r.DatasetID)
	_, approved := j.cfg.Models[r.Model]
	if len(r.ID) > 200 || !r.PreparationOnly && !approved {
		return Request{}, fmt.Errorf("%w: approved model and ID of at most 200 bytes are required", tmprl.ErrInvalidArgument)
	}
	if !r.PreparationOnly {
		if _, err := j.modelPath(r.Model); err != nil {
			return Request{}, err
		}
	}
	inputs := 0
	for _, selected := range []bool{r.Prepare != nil, r.DatasetID != "", r.SavedDataset != nil} {
		if selected {
			inputs++
		}
	}
	if inputs != 1 {
		return Request{}, fmt.Errorf("%w: select exactly one document preparation, prepared dataset, or saved dataset version", tmprl.ErrInvalidArgument)
	}
	if r.PreparationOnly && r.Prepare == nil {
		return Request{}, fmt.Errorf("%w: preparation-only requires a source document", tmprl.ErrInvalidArgument)
	}
	if r.Training == (optimization.Training{}) {
		r.Training = optimization.Training{MaximumEpochs: 10, BatchSize: 2, LearningRate: 0.0002, Seed: 3407}
	}
	if r.Training.LoRARank == 0 {
		r.Training.LoRARank = 8
	}
	if r.Training.LoRAAlpha == 0 {
		r.Training.LoRAAlpha = 8
	}
	t := r.Training
	if !r.PreparationOnly && (t.MaximumEpochs < 1 || t.MaximumEpochs > 100 || t.BatchSize < 1 || t.BatchSize > 128 || t.Seed < 0 || t.LoRARank < 1 || t.LoRAAlpha <= 0 || math.IsNaN(t.LoRAAlpha) || math.IsInf(t.LoRAAlpha, 0) || t.LearningRate <= 0 || t.LearningRate > 1 || math.IsNaN(t.LearningRate) || math.IsInf(t.LearningRate, 0)) {
		return Request{}, fmt.Errorf("%w: invalid training hyperparameters", tmprl.ErrInvalidArgument)
	}
	if saved := r.SavedDataset; saved != nil {
		saved.ID = strings.TrimSpace(saved.ID)
		if !datasetstore.ValidID(saved.ID) || saved.Version < 1 {
			return Request{}, fmt.Errorf("%w: saved dataset requires a dataset ID and a positive version", tmprl.ErrInvalidArgument)
		}
		if saved.CompareVersion < 0 || saved.CompareVersion >= saved.Version {
			return Request{}, fmt.Errorf("%w: compare_version must precede the saved version", tmprl.ErrInvalidArgument)
		}
		dataset, err := j.dataset(ctx, saved.ID, saved.Version)
		if err != nil {
			return Request{}, err
		}
		if !dataset.TrainingReady {
			return Request{}, fmt.Errorf("%w: dataset version %d is not ready for training", tmprl.ErrInvalidArgument, saved.Version)
		}
	}
	if r.Prepare != nil {
		if len(r.Prepare.ReviewedRecords) != 0 {
			return Request{}, fmt.Errorf("%w: submit reviewed examples through ContinuePreview after Preview", tmprl.ErrInvalidArgument)
		}
		if j.cfg.Completer == nil {
			return Request{}, fmt.Errorf("%w: document preparation requires a completer", tmprl.ErrInvalidArgument)
		}
		input := *r.Prepare
		input.CachedSource = nil
		if input.ExtendDocumentID != "" {
			if !r.PreparationOnly || input.TargetDatasetID == "" || input.BaseVersion < 1 || input.DatasetID == "" || len(input.AdditionalSources) != 0 {
				return Request{}, fmt.Errorf("%w: select one saved document and its dataset version", tmprl.ErrInvalidArgument)
			}
			info, file, err := j.DocumentSource(ctx, input.TargetDatasetID, input.BaseVersion, input.ExtendDocumentID)
			if err != nil {
				return Request{}, err
			}
			if file == nil || file.ID != input.DatasetID {
				upload, err := j.cfg.Uploads.Get(ctx, input.DatasetID)
				if err != nil {
					return Request{}, err
				}
				file = &upload
			}
			if file.SHA256 != info.SHA256 || !strings.EqualFold(filepath.Ext(info.Document.Name), file.Format) {
				return Request{}, fmt.Errorf("%w: choose the original document to generate more records", tmprl.ErrInvalidArgument)
			}
			if file.SizeBytes == 0 {
				input.CachedSource = file
			}
			if input.PageStart != info.Document.PageStart || input.PageEnd != info.Document.PageEnd {
				return Request{}, datasetstore.ErrDatasetConflict
			}
		}
		if input.TimeLimitMinutes != 0 && !r.PreparationOnly {
			return Request{}, fmt.Errorf("%w: processing time requires a preparation-only run", tmprl.ErrInvalidArgument)
		}
		if input.TimeLimitMinutes > 0 && input.PreviewRecords == 0 {
			input.PreviewRecords = preparation.MaxPreviewRecords
			if input.MaxQuestions > 0 {
				input.PreviewRecords = min(input.PreviewRecords, input.MaxQuestions)
			}
		}
		prepared, err := preparation.ValidateRequest(ctx, j.cfg.Uploads, input)
		if err != nil {
			return Request{}, err
		}
		if prepared.MaxQuestions > 0 && cmp.Or(prepared.PreviewRecords, 3) > prepared.MaxQuestions {
			return Request{}, fmt.Errorf("%w: preview_records must not exceed max_questions; preview records count toward the total", tmprl.ErrInvalidArgument)
		}
		r.Prepare = &prepared
		if prepared.TargetDatasetID != "" && prepared.ExtendDocumentID == "" {
			if !r.PreparationOnly {
				return Request{}, fmt.Errorf("%w: saving to a reusable dataset requires a preparation-only run", tmprl.ErrInvalidArgument)
			}
			dataset, err := j.dataset(ctx, prepared.TargetDatasetID, 0)
			if err != nil {
				return Request{}, err
			}
			if dataset.Version != prepared.BaseVersion {
				return Request{}, datasetstore.ErrDatasetConflict
			}
			if prepared.TimeLimitMinutes > 0 && prepared.MaxQuestions > 0 && prepared.MaxQuestions < optimization.MinimumTrainingRecords-dataset.TrainingRecords {
				return Request{}, fmt.Errorf("%w: choose a goal that brings the dataset to at least %d verified records", tmprl.ErrInvalidArgument, optimization.MinimumTrainingRecords)
			}
			// Reject a document the dataset already holds before any model work.
			sources, err := prepared.Sources(ctx, j.cfg.Uploads)
			if err != nil {
				return Request{}, err
			}
			info, err := j.cfg.Datasets.Inspect(ctx, dataset.ID, dataset.Version)
			if err != nil {
				return Request{}, err
			}
			for _, src := range sources {
				if info.HasDocument(src.Source.SHA256, src.PageStart, src.PageEnd) {
					return Request{}, datasetstore.ErrDocumentExists
				}
			}
		}
	} else if _, err := j.records(ctx, r, Artifacts{}, ""); err != nil {
		return Request{}, err
	}
	return r, nil
}

// artifactState binds saved artifacts to the exact, nondeleted execution even
// after Temporal history expires. Artifact paths always come from StorageRoot.
func (j *Job) artifactState(ctx context.Context, e tmprl.Execution) (State, error) {
	if err := e.Validate(); err != nil {
		return State{}, err
	}
	if j.cfg.MoxieDB != nil {
		deleted, err := j.cfg.MoxieDB.IsDeletedExecution(ctx, j.cfg.Namespace, e.WorkflowID, e.RunID)
		if err != nil {
			return State{}, err
		}
		if deleted {
			return State{}, ErrNotFound
		}
		entry, err := j.cfg.MoxieDB.GetCatalogExecution(ctx, j.cfg.Namespace, e.WorkflowID, e.RunID)
		switch {
		case err == nil:
			var observation CatalogObservation
			if err := json.Unmarshal(entry.Attempt.Observation, &observation); err != nil {
				return State{}, fmt.Errorf("reading job observation: %w", err)
			}
			state := observation.State
			state.RunID = entry.Attempt.RunID.String
			return state, nil
		case !errors.Is(err, moxiedb.ErrNotFound):
			return State{}, err
		}
	}
	// Preserve live reads for executions not yet in the catalog.
	run, err := j.jobs.Get(ctx, e)
	if err != nil {
		return State{}, executionError(err)
	}
	return Describe(run), nil
}

func (j *Job) openArtifact(ctx context.Context, e tmprl.Execution, adapter bool) (*os.File, error) {
	state, err := j.artifactState(ctx, e)
	if err != nil {
		return nil, err
	}
	name := "evaluation.json"
	if !state.EvaluationAvailable || adapter && !state.AdapterAvailable {
		return nil, fmt.Errorf("%w: training artifact is not available", tmprl.ErrInvalidArgument)
	}
	if adapter {
		name = "adapter.gguf"
	}
	return j.openRunFile(ctx, e, state.Request, "training", name)
}

// records reads bounded, confined training input and verifies its provenance.
func (j *Job) records(ctx context.Context, request Request, artifacts Artifacts, runID string) ([]optimization.Record, error) {
	var file io.ReadCloser
	var err error
	limit := int64(100 << 20)
	if saved := request.SavedDataset; saved != nil {
		if _, err := j.dataset(ctx, saved.ID, saved.Version); err != nil {
			return nil, err
		}
		records, err := j.cfg.Datasets.Records(ctx, saved.ID, saved.Version)
		if err != nil {
			return nil, err
		}
		if err := optimization.TrainingReadiness(records); err != nil {
			return nil, fmt.Errorf("%w: saved dataset: %w", tmprl.ErrInvalidArgument, err)
		}
		return records, nil
	}
	if request.Prepare == nil {
		source, sourceErr := j.cfg.Uploads.Get(ctx, request.DatasetID)
		if sourceErr != nil {
			return nil, sourceErr
		}
		if source.Format != ".jsonl" {
			return nil, fmt.Errorf("%w: training requires prepared JSONL", tmprl.ErrInvalidArgument)
		}
		file, err = j.cfg.Uploads.Open(ctx, source.ID)
		limit = j.cfg.Uploads.MaximumBytes()
	} else {
		if artifacts.Preparation == nil || !artifacts.Preparation.TrainingReady || artifacts.Preparation.DatasetID != request.Prepare.DatasetID {
			return nil, fmt.Errorf("%w: preparation is not training-ready", tmprl.ErrInvalidArgument)
		}
		file, err = j.openRunFile(ctx, tmprl.Execution{RunID: runID}, request, "preparation", "dataset.jsonl")
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(tmprl.ContextReader{Context: ctx, Reader: file}, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: training input exceeds size limit", tmprl.ErrInvalidArgument)
	}
	records, err := optimization.ReadRecords(ctx, bytes.NewReader(data))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: prepared dataset: %w", tmprl.ErrInvalidArgument, err)
	}
	if request.Prepare != nil && len(records) != artifacts.Preparation.RecordCount {
		return nil, fmt.Errorf("%w: prepared record count changed", tmprl.ErrInvalidArgument)
	}
	if err := optimization.TrainingReadiness(records); err != nil {
		return nil, fmt.Errorf("%w: prepared dataset: %w", tmprl.ErrInvalidArgument, err)
	}
	return records, nil
}

// modelPath resolves approved models against the current catalog so a download
// becomes available without restarting the worker.
func (j *Job) modelPath(id string) (string, error) {
	path, approved := j.cfg.Models[id]
	if !approved {
		return "", fmt.Errorf("%w: training model %q is not approved", tmprl.ErrInvalidArgument, id)
	}
	if path != "" {
		return path, nil
	}
	resolved, err := j.cfg.ModelCatalog.FullPath(id)
	if errors.Is(err, models.ErrModelNotFound) {
		return "", fmt.Errorf("%w: training model %q is not downloaded; download it using HF Pull", tmprl.ErrInvalidArgument, id)
	}
	if err != nil {
		return "", fmt.Errorf("resolving training model %q: %w", id, err)
	}
	if len(resolved.ModelFiles) != 1 || resolved.ModelFiles[0] == "" {
		return "", fmt.Errorf("%w: training model %q must resolve to one GGUF file", tmprl.ErrInvalidArgument, id)
	}
	return resolved.ModelFiles[0], nil
}

// trainingContext resolves immutable inputs and borrows foundation's workspace.
// It does not own activity identity, heartbeats, retries, or completed-step commits.
func (j *Job) trainingContext(ctx context.Context, input tmprl.StepContext[Request, Artifacts]) (optimization.StepContext, error) {
	r := input.Request
	records, err := j.records(ctx, r.Request, r.Artifacts, r.RunID)
	if err != nil {
		return optimization.StepContext{}, err
	}
	modelPath, err := j.modelPath(r.Request.Model)
	if err != nil {
		return optimization.StepContext{}, err
	}
	file, err := os.Open(modelPath)
	if err != nil {
		return optimization.StepContext{}, err
	}
	metadata, statErr := file.Stat()
	if statErr != nil || !metadata.Mode().IsRegular() {
		return optimization.StepContext{}, errors.Join(statErr, invalidInput("model must be a regular GGUF file"), file.Close())
	}
	hash := sha256.New()
	_, copyErr := io.Copy(hash, tmprl.ContextReader{Context: ctx, Reader: file})
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return optimization.StepContext{}, err
	}
	identity, err := json.Marshal(struct {
		Request Request
		Records []optimization.Record
		Model   string
	}{r.Request, records, hex.EncodeToString(hash.Sum(nil))})
	if err != nil {
		return optimization.StepContext{}, err
	}
	fingerprint := sha256.Sum256(identity)
	key := hex.EncodeToString(fingerprint[:])
	j.cfg.Log(ctx, "training inputs resolved", "workflow_id", r.WorkflowID, "run_id", r.RunID, "step", r.Step, "model_id", r.Request.Model, "records", len(records), "fingerprint", key)
	var state split.State
	data, err := input.Workspace.ReadFile("dataset.json")
	if err == nil {
		if err := json.Unmarshal(data, &state); err != nil {
			return optimization.StepContext{}, err
		}
		if state.Fingerprint != key {
			return optimization.StepContext{}, invalidInput("training input changed after splitting")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return optimization.StepContext{}, err
	}
	var scratch string
	pausePoint := input.PausePoint
	var safePoint func(context.Context, string) error
	if input.SafePoint != nil {
		// One persistent computation directory per step, inside the run's
		// workspace. A new worker must find the same optimizer checkpoint.
		const directory = "computation"
		if err := input.Workspace.MkdirAll(directory, 0o700); err != nil {
			return optimization.StepContext{}, err
		}
		scratch = filepath.Join(input.Workspace.Name(), directory, r.Step)
		if err := input.Workspace.MkdirAll(filepath.Join(directory, r.Step), 0o700); err != nil {
			return optimization.StepContext{}, err
		}
		safePoint = func(ctx context.Context, file string) error {
			if file == "" {
				return input.SafePoint(ctx, "")
			}
			return input.SafePoint(ctx, filepath.Join(directory, r.Step, file))
		}
		pausePoint = func(ctx context.Context) error { return safePoint(ctx, "") }
	} else {
		scratch, err = os.MkdirTemp("", "moxie-training-")
		if err != nil {
			return optimization.StepContext{}, err
		}
	}
	return optimization.StepContext{
		Artifacts: r.Artifacts.Training, Workspace: input.Workspace, Trainer: j.cfg.Trainer,
		Job:     optimization.TrainingJob{ModelID: r.Request.Model, Model: modelPath, Training: r.Request.Training, Dataset: state.Dataset, Workdir: scratch, PausePoint: pausePoint, SafePoint: safePoint},
		Records: records, Fingerprint: key, Publish: input.Publish,
	}, nil
}

// steps registers capabilities. Only job.yaml specifies their order and policies.
func (j *Job) steps() map[string]tmprl.StepHandler[Request, Artifacts] {
	return map[string]tmprl.StepHandler[Request, Artifacts]{
		"preparation/extract":  j.prepare(extract.Step{}),
		"preparation/preview":  j.prepare(preview.Step{}),
		"preparation/generate": j.prepare(generate.Step{Verify: verify.Batch}),
		"preparation/verify":   j.prepare(verify.Step{}),
		"training/split":       j.optimize(split.Step{}),
		"training/train":       j.optimize(train.Step{}),
		"training/evaluate":    j.optimize(evaluate.Step{}),
		"training/publish":     j.optimize(publish.Step{}),
	}
}

func (j *Job) prepare(step preparation.StepHandler) tmprl.StepHandler[Request, Artifacts] {
	return tmprl.StepFunc[Request, Artifacts](func(ctx context.Context, input tmprl.StepContext[Request, Artifacts]) (tmprl.StepResult[Artifacts], error) {
		r := input.Request
		if r.Request.Prepare == nil {
			return tmprl.StepResult[Artifacts]{}, invalidInput("document preparation input is required")
		}
		request := *r.Request.Prepare
		sources, err := request.Sources(ctx, j.cfg.Uploads)
		if err != nil {
			return tmprl.StepResult[Artifacts]{}, stepError(err)
		}
		if step.Name() == "extract" && r.Request.Extracted > 0 {
			if !tmprl.ValidName(r.Request.ExtractionRun) || r.Request.Extracted > len(sources) {
				return tmprl.StepResult[Artifacts]{}, invalidInput("invalid extraction recovery")
			}
			// Reuse only the completed prefix. Extract checks each cached file's
			// hash, range and profile, converting again if missing or obsolete.
			for i := range r.Request.Extracted {
				name := "extraction.json"
				if i > 0 {
					name = fmt.Sprintf("source-%d/extraction.json", i+1)
				}
				if _, err := input.Workspace.Stat(name); !errors.Is(err, os.ErrNotExist) {
					continue
				}
				data, err := os.ReadFile(filepath.Join(j.cfg.StorageRoot, storageDirectory, r.Request.ExtractionRun, "steps", "preparation", name))
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				if err != nil {
					return tmprl.StepResult[Artifacts]{}, err
				}
				if err := input.Workspace.MkdirAll(filepath.Dir(name), 0o700); err != nil {
					return tmprl.StepResult[Artifacts]{}, err
				}
				if err := tmprl.WriteJSON(input.Workspace, name, json.RawMessage(data)); err != nil {
					return tmprl.StepResult[Artifacts]{}, err
				}
			}
		}
		if step.Name() == "extract" && request.ExtendDocumentID != "" {
			if _, err := input.Workspace.Stat("extraction.json"); errors.Is(err, os.ErrNotExist) {
				base, err := j.dataset(ctx, request.TargetDatasetID, request.BaseVersion)
				if err != nil {
					return tmprl.StepResult[Artifacts]{}, stepError(err)
				}
				for _, doc := range base.Documents {
					if doc.ID != request.ExtendDocumentID {
						continue
					}
					data, err := j.documentExtraction(ctx, base.ID, doc, sources[0].Source)
					if err != nil {
						return tmprl.StepResult[Artifacts]{}, err
					}
					if data != nil {
						if err := tmprl.WriteJSON(input.Workspace, "extraction.json", json.RawMessage(data)); err != nil {
							return tmprl.StepResult[Artifacts]{}, err
						}
					}
				}
			}
		}
		for _, src := range sources {
			if request.CachedSource != nil {
				continue
			}
			if err := j.cfg.Uploads.Associate(ctx, src.Source.ID, request.TargetDatasetID); err != nil {
				return tmprl.StepResult[Artifacts]{}, stepError(err)
			}
		}
		source := sources[0].Source
		if step.Name() == "preview" {
			request.PreviewRecords = cmp.Or(request.PreviewRecords, 3)
			request.ReviewedRecords = nil
		}
		var review *preparation.Review
		var reviewID string
		if r.Artifacts.Preview != nil && (step.Name() == "generate" || step.Name() == "verify") {
			if request.SkipReview {
				// These records passed verification, but nobody approved them manually.
				review = &preparation.Review{Records: r.Artifacts.Preview.Preview}
				reviewID = "automatic-preview"
			}
			for _, decision := range r.Decisions {
				if decision.CheckpointID == r.RunID+"/preparation/preview/preview-review" {
					accepted, err := preview.ValidateReview(request, r.Artifacts.Preview, decision.Payload)
					if err != nil {
						return tmprl.StepResult[Artifacts]{}, stepError(err)
					}
					review, reviewID = &accepted, decision.SubmissionID
				}
			}
			if review == nil {
				return tmprl.StepResult[Artifacts]{}, invalidInput("Preview review must be accepted before full preparation")
			}
		}
		var datasetRecords []optimization.Record
		if (step.Name() == "generate" || step.Name() == "preview" && request.ExtendDocumentID != "") && request.TargetDatasetID != "" && request.BaseVersion > 0 {
			err = j.cfg.Datasets.WithLock(ctx, func(ctx context.Context) error {
				if err := j.RecoverDeletions(ctx); err != nil {
					return err
				}
				var readErr error
				datasetRecords, readErr = j.cfg.Datasets.Records(ctx, request.TargetDatasetID, request.BaseVersion)
				if errors.Is(readErr, datasetstore.ErrDatasetNotFound) && j.cfg.MoxieDB != nil && request.ExtendDocumentID == "" {
					_, catalogErr := j.cfg.MoxieDB.GetVersion(ctx, request.TargetDatasetID, request.BaseVersion)
					if errors.Is(catalogErr, moxiedb.ErrNotFound) {
						return nil
					}
				}
				return readErr
			})
			if err != nil {
				return tmprl.StepResult[Artifacts]{}, stepError(err)
			}
		}
		prepared := preparation.StepContext{
			Preparation: &preparation.PreparationContext{
				Input:  preparation.PreparationInput{Request: request, Kind: preparation.PreparationFull},
				Source: source, Extractor: j.cfg.Extractor, Completer: j.cfg.Completer, DatasetRecords: datasetRecords,
				AdditionalSources: sources[1:], OpenAdditional: j.cfg.Uploads.Open,
				OpenSource: func(ctx context.Context) (io.ReadCloser, error) {
					return j.cfg.Uploads.Open(ctx, source.ID)
				},
			},
			Workspace: input.Workspace, Artifacts: preparation.Artifacts{Preview: r.Artifacts.Preview, Preparation: r.Artifacts.Preparation},
			Review: review, ReviewID: reviewID, Publish: input.Publish, SafePoint: input.SafePoint,
		}
		if request.TimeLimitMinutes > 0 {
			interval := time.Duration(request.TimeLimitMinutes) * time.Minute
			budget, err := preparation.OpenBudget(input.Workspace, interval, r.Step == "extract")
			if err != nil {
				return tmprl.StepResult[Artifacts]{}, err
			}
			if budget.PauseRevision != 0 {
				run, err := j.jobs.Get(ctx, r.Execution)
				if err != nil {
					return tmprl.StepResult[Artifacts]{}, err
				}
				// Only a newer Resume after this specific expiry adds time.
				if run.ControlAction == "resume" && run.ControlRevision > budget.PauseRevision {
					budget.Limit += interval
					budget.PauseRevision = 0
					if err := budget.Save(); err != nil {
						return tmprl.StepResult[Artifacts]{}, err
					}
				}
			}
			prepared.Preparation.Budget = budget
		}
		needsReplenishment := errors.New("publication overlap requires replenishment")
		replenished := false
		for {
			output, err := step.Execute(ctx, prepared)
			if errors.Is(err, preparation.ErrTimeLimit) {
				return tmprl.StepResult[Artifacts]{}, j.pauseExpired(ctx, input, prepared.Preparation.Budget)
			}
			if err == nil && step.Name() == "preview" && output.Artifacts.Preview != nil {
				err = tmprl.WriteJSON(input.Workspace, "preview/preview-report.json", output.Artifacts.Preview)
			}
			if err == nil {
				err = j.retainOutputs(ctx, r.Request, r.RunID, "preparation", input.Workspace)
			}
			artifacts := r.Artifacts
			artifacts.Preview = output.Artifacts.Preview
			artifacts.Preparation = output.Artifacts.Preparation
			if err != nil || step.Name() != "verify" || request.TargetDatasetID == "" || artifacts.Preparation == nil {
				return tmprl.StepResult[Artifacts]{Artifacts: artifacts, Status: output.Status}, stepError(err)
			}
			if input.SafePoint != nil {
				if err := input.SafePoint(ctx, "result.json"); err != nil {
					return tmprl.StepResult[Artifacts]{}, err
				}
			}
			file, openErr := input.Workspace.Open("dataset.jsonl")
			if openErr != nil {
				return tmprl.StepResult[Artifacts]{}, openErr
			}
			records, readErr := optimization.ReadRecords(ctx, file)
			file.Close()
			if readErr != nil {
				return tmprl.StepResult[Artifacts]{}, stepError(readErr)
			}
			var latestRecords []optimization.Record
			checkContribution := func(ctx context.Context) error {
				if request.MaxQuestions == 0 {
					return nil
				}
				latest, err := j.dataset(ctx, request.TargetDatasetID, 0)
				if err == nil && request.ExtendDocumentID != "" && latest.Version != request.BaseVersion {
					return datasetstore.ErrDatasetConflict
				}
				if errors.Is(err, datasetstore.ErrDatasetNotFound) {
					return nil
				}
				if err != nil {
					return err
				}
				latestRecords, err = j.cfg.Datasets.Records(ctx, latest.ID, latest.Version)
				if err != nil {
					return err
				}
				contribution := optimization.ContributionRecords(latestRecords, records)
				if count := optimization.TrainingRecordCount(contribution); count > request.MaxQuestions {
					return temporal.NewNonRetryableApplicationError(
						fmt.Sprintf("publication would add %d training records, exceeding the requested limit of %d; verified progress was preserved", count, request.MaxQuestions),
						"preparation-publication-limit", nil,
					)
				}
				if !replenished && len(contribution) < len(records) {
					return needsReplenishment
				}
				return nil
			}
			beforePublish := func(ctx context.Context) error {
				if err := checkContribution(ctx); err != nil {
					return err
				}
				if input.Publish != nil {
					input.Publish(tmprl.Progress{Message: "Saving dataset", Completed: len(records), Total: len(records)})
				}
				return nil
			}
			saved, saveErr := j.saveDataset(ctx, request.TargetDatasetID, request.BaseVersion, datasetstore.Addition{
				PublicationID: r.RunID, Source: source, PageStart: request.PageStart, PageEnd: request.PageEnd, Records: records,
				AdditionalSources: sources[1:], ExtendDocumentID: request.ExtendDocumentID, Model: request.Model, Goal: string(request.Goal),
			}, beforePublish)
			if errors.Is(saveErr, needsReplenishment) {
				if err := (generate.Step{Verify: verify.Batch}).Replenish(ctx, prepared, latestRecords); err != nil {
					if errors.Is(err, preparation.ErrTimeLimit) {
						return tmprl.StepResult[Artifacts]{}, j.pauseExpired(ctx, input, prepared.Preparation.Budget)
					}
					return tmprl.StepResult[Artifacts]{}, stepError(err)
				}
				replenished = true
				continue
			}
			if saveErr != nil {
				return tmprl.StepResult[Artifacts]{}, stepError(saveErr)
			}
			artifacts.Preparation.SavedDatasetID, artifacts.Preparation.SavedVersion = saved.ID, saved.Version
			artifacts.Preparation.SavedRecordCount, artifacts.Preparation.SavedTrainingReady = saved.TrainingRecords, saved.TrainingReady
			// Extensions reject existing prompts before review and generation,
			// and cannot publish against a different base version.
			if request.ExtendDocumentID == "" {
				artifacts.Preparation.SavedSkippedRecords = optimization.TrainingRecordCount(records)
				for _, doc := range saved.Documents[len(saved.Documents)-len(sources):] {
					artifacts.Preparation.SavedSkippedRecords -= doc.TrainingRecords
				}
			}
			if r.Request.PreparationOnly {
				output.Status = tmprl.StatusCompleted
			}
			return tmprl.StepResult[Artifacts]{Artifacts: artifacts, Status: output.Status}, nil
		}
	})
}

// pauseExpired reuses ordered Stop/Resume and releases the worker. If Stop
// raced the deadline, acknowledge that pause at the same saved cursor.
func (j *Job) pauseExpired(ctx context.Context, input tmprl.StepContext[Request, Artifacts], budget *preparation.Budget) error {
	if input.SafePoint == nil || budget == nil {
		return preparation.ErrTimeLimit
	}
	r := input.Request
	run, err := j.jobs.Get(ctx, r.Execution)
	if err != nil {
		return err
	}
	budget.PauseRevision = run.ControlRevision
	if run.ControlAction != "pause" {
		budget.PauseRevision++
	}
	if err := budget.Save(); err != nil {
		return err
	}
	if run.ControlAction != "pause" {
		_, err := j.jobs.Control(ctx, r.Execution, tmprl.ControlRequest{RequestID: fmt.Sprintf("processing-limit-%d", budget.PauseRevision), ExpectedRevision: run.ControlRevision, Action: "pause"})
		if err != nil && !errors.Is(err, tmprl.ErrControlConflict) {
			return err
		}
	}
	file := "steps.json"
	if r.Step == "preview" {
		file = "preview/steps.json"
	}
	if err := input.SafePoint(ctx, file); err != nil {
		return err
	}
	return preparation.ErrTimeLimit
}

func (j *Job) optimize(step optimization.StepHandler) tmprl.StepHandler[Request, Artifacts] {
	return tmprl.StepFunc[Request, Artifacts](func(ctx context.Context, input tmprl.StepContext[Request, Artifacts]) (tmprl.StepResult[Artifacts], error) {
		resources, err := j.trainingContext(ctx, input)
		if err != nil {
			return tmprl.StepResult[Artifacts]{}, stepError(err)
		}
		if input.SafePoint == nil {
			defer os.RemoveAll(resources.Job.Workdir)
		}
		// A deleted comparison snapshot must not invalidate the locked split.
		if saved := input.Request.Request.SavedDataset; input.Request.Step == "evaluate" && saved != nil && saved.CompareVersion > 0 {
			previous := Request{SavedDataset: &SavedDataset{ID: saved.ID, Version: saved.CompareVersion}}
			rows, err := j.records(ctx, previous, Artifacts{}, "")
			switch {
			case errors.Is(err, datasetstore.ErrDatasetNotFound):
				j.cfg.Log(ctx, "training comparison version unavailable", "version", saved.CompareVersion)
			case err != nil:
				return tmprl.StepResult[Artifacts]{}, stepError(err)
			default:
				resources.Job.CompareVersion = saved.CompareVersion
				resources.Job.PreviousFacts = make(map[string]bool)
				for _, row := range rows {
					if !row.ValidationPrompt && !row.IndependentPrompt {
						resources.Job.PreviousFacts[row.FactID] = true
					}
				}
			}
		}
		output, err := step.Execute(ctx, resources)
		if err == nil {
			err = j.retainOutputs(ctx, input.Request.Request, input.Request.RunID, "training", input.Workspace)
		}
		artifacts := input.Request.Artifacts
		artifacts.Training = output.Artifacts
		return tmprl.StepResult[Artifacts]{Artifacts: artifacts, Status: output.Status}, stepError(err)
	})
}

// =============================================================================

// DocumentSource resolves an immutable contribution, not a client-supplied path.
// A nil file means the user must reconnect the original bytes.
func (j *Job) DocumentSource(ctx context.Context, id string, version int, documentID string) (datasetstore.DocumentInfo, *uploads.File, error) {
	var info datasetstore.DocumentInfo
	dataset, err := j.dataset(ctx, id, 0)
	if err != nil {
		return info, nil, err
	}
	if version != dataset.Version {
		return info, nil, datasetstore.ErrDatasetConflict
	}
	snapshot, err := j.cfg.Datasets.Inspect(ctx, id, version)
	if err != nil {
		return info, nil, err
	}
	for _, item := range snapshot.Documents {
		if item.Document.ID == documentID {
			info = item
			break
		}
	}
	if info.Document.ID == "" {
		return info, nil, datasetstore.ErrDatasetNotFound
	}
	// Earlier snapshots predate saved form defaults. Use their original
	// submission when the SQL catalog still has it.
	if info.Model == "" && j.cfg.MoxieDB != nil {
		entries, err := j.cfg.MoxieDB.DatasetExecutions(ctx, id)
		if err != nil {
			return info, nil, err
		}
		for _, entry := range entries {
			if entry.Attempt.RunID.String != cmp.Or(info.Document.PublicationID, documentID) {
				continue
			}
			intent, err := j.cfg.MoxieDB.GetIntent(ctx, entry.Attempt.AttemptID+"/submit")
			var command submitCommand
			if err == nil && json.Unmarshal(intent.Payload, &command) == nil && command.Submission.Request.Prepare != nil {
				p := command.Submission.Request.Prepare
				info.Model, info.Goal = p.Model, string(p.Goal)
			}
			break
		}
	}
	file, err := j.cfg.Uploads.Get(ctx, info.UploadID)
	if err == nil && file.SHA256 == info.SHA256 {
		return info, &file, nil
	}
	if err != nil && !errors.Is(err, uploads.ErrNotFound) && !errors.Is(err, uploads.ErrInvalidArgument) {
		return info, nil, err
	}
	file = uploads.File{ID: info.UploadID, Name: info.Document.Name, Format: strings.ToLower(filepath.Ext(info.Document.Name)), SHA256: info.SHA256}
	data, err := j.documentExtraction(ctx, id, info.Document, file)
	if err != nil || data == nil {
		return info, nil, err
	}
	return info, &file, nil
}

// A grouped publication stores source 1 at the root and source N under
// source-N. Document IDs retain their original ordinal even after removal.
func (j *Job) documentExtraction(ctx context.Context, id string, doc datasetstore.Document, source uploads.File) ([]byte, error) {
	runID := cmp.Or(doc.PublicationID, doc.ID)
	if !tmprl.ValidName(runID) {
		return nil, datasetstore.ErrDatasetConflict
	}
	name := "extraction.json"
	if doc.PublicationID != "" {
		index, err := strconv.Atoi(strings.TrimPrefix(doc.ID, runID+"-"))
		if err != nil || index < 1 {
			return nil, datasetstore.ErrDatasetConflict
		}
		name = fmt.Sprintf("source-%d/extraction.json", index+1)
	}
	file, err := j.openRunFile(ctx, tmprl.Execution{RunID: runID}, Request{Prepare: &preparation.PreparationRequest{TargetDatasetID: id}}, "preparation", name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(tmprl.ContextReader{Context: ctx, Reader: file})
	if err != nil {
		return nil, err
	}
	if _, err := extract.Decode(data, j.cfg.Extractor, source, providers.DocumentOptions{PageStart: doc.PageStart, PageEnd: doc.PageEnd}); err != nil {
		return nil, nil // Incompatible cache: use the upload or ask to reconnect.
	}
	return data, nil
}

// dataset resolves SQL-published versions before opening immutable files.
func (j *Job) dataset(ctx context.Context, id string, version int) (datasetstore.Dataset, error) {
	if j.cfg.MoxieDB == nil {
		return j.cfg.Datasets.Get(ctx, id, version)
	}
	var result datasetstore.Dataset
	err := j.cfg.Datasets.WithLock(ctx, func(ctx context.Context) error {
		v, err := j.cfg.MoxieDB.GetVersion(ctx, id, version)
		if errors.Is(err, moxiedb.ErrNotFound) {
			return datasetstore.ErrDatasetNotFound
		}
		if err != nil {
			return err
		}
		info, err := j.cfg.Datasets.Lookup(ctx, id, v.Version)
		if err != nil {
			return err
		}
		path, err := filepath.Rel(j.cfg.StorageRoot, filepath.Join(j.cfg.Datasets.Path(), info.Path))
		if err != nil || !filepath.IsLocal(path) {
			return fmt.Errorf("%w: saved dataset path mismatch", datasetstore.ErrDatasetConflict)
		}
		if filepath.ToSlash(path) != v.SnapshotPath || info.SHA256 != v.SnapshotSHA256 || info.Size != v.SnapshotBytes {
			if v.Version != 1 || info.Dataset.Version != 1 || info.ReplacesSHA256 != v.SnapshotSHA256 {
				return fmt.Errorf("%w: saved dataset integrity mismatch", datasetstore.ErrDatasetConflict)
			}
			if err := j.commitDataset(ctx, info); err != nil {
				return err
			}
		}
		result = info.Dataset
		return nil
	})
	return result, err
}

// saveDataset preserves verified Add idempotency while persisting publication
// intent before touching files. Jobs call SQL directly, not datasets.Service.
func (j *Job) saveDataset(ctx context.Context, id string, base int, addition datasetstore.Addition, beforePublish func(context.Context) error) (datasetstore.Dataset, error) {
	if j.cfg.MoxieDB == nil {
		var saved datasetstore.Dataset
		err := j.cfg.Datasets.WithLock(ctx, func(ctx context.Context) error {
			// An already published operation must keep its original input. Let
			// Add validate its digest instead of generating different records.
			published := false
			latest, err := j.cfg.Datasets.Get(ctx, id, 0)
			if err != nil && !errors.Is(err, datasetstore.ErrDatasetNotFound) {
				return err
			}
			if err == nil {
				for _, version := range latest.Versions {
					info, err := j.cfg.Datasets.Inspect(ctx, id, version)
					if err != nil {
						return err
					}
					if info.Operation == "add/"+addition.PublicationID {
						published = true
						break
					}
				}
			}
			if !published && beforePublish != nil {
				if err := beforePublish(ctx); err != nil {
					return err
				}
			}
			saved, err = j.cfg.Datasets.Add(ctx, id, base, addition)
			if err != nil {
				return err
			}
			// Nested writers defer index maintenance to the lock owner.
			return j.cfg.Datasets.BuildIndex(ctx)
		})
		return saved, err
	}
	data, err := json.Marshal(addition)
	if err != nil {
		return datasetstore.Dataset{}, err
	}
	digest := sha256.Sum256(data)
	operation := "add/" + addition.PublicationID
	var saved datasetstore.Dataset
	err = j.cfg.Datasets.WithLock(ctx, func(ctx context.Context) error {
		if err := j.RecoverDeletions(ctx); err != nil {
			return err
		}
		latest, err := j.cfg.Datasets.Inspect(ctx, id, 0)
		if err != nil && !errors.Is(err, datasetstore.ErrDatasetNotFound) {
			return err
		}
		if err == nil && latest.Operation != operation {
			published, err := j.dataset(ctx, id, 0)
			if err != nil {
				return err
			}
			if published.Version != latest.Dataset.Version {
				return fmt.Errorf("%w: another dataset publication requires reconciliation", datasetstore.ErrDatasetConflict)
			}
		}
		publication, next, err := j.cfg.MoxieDB.PlanAddition(ctx, id, base, operation, hex.EncodeToString(digest[:]), latest.Dataset.InitialVersion)
		if errors.Is(err, moxiedb.ErrConflict) {
			return datasetstore.ErrDatasetConflict
		}
		if err != nil {
			return err
		}
		if publication.State == "committed" {
			saved, err = j.dataset(ctx, id, publication.TargetVersion)
			return err
		}
		pending, err := j.cfg.MoxieDB.PendingPublications(ctx)
		if err != nil {
			return err
		}
		for _, publication := range pending {
			if publication.DatasetID == id && publication.ID != operation {
				return fmt.Errorf("%w: another dataset publication requires reconciliation", datasetstore.ErrDatasetConflict)
			}
		}
		if publication.State == "" && beforePublish != nil {
			if err := beforePublish(ctx); err != nil {
				return err
			}
		}
		if err := j.cfg.MoxieDB.BeginPublication(ctx, publication); err != nil {
			return err
		}
		saved, err = j.cfg.Datasets.AddAt(ctx, id, base, addition, next)
		if err != nil {
			if errors.Is(err, tmprl.ErrInvalidArgument) || errors.Is(err, datasetstore.ErrDatasetConflict) || errors.Is(err, datasetstore.ErrDatasetNotFound) {
				return errors.Join(err, j.cfg.MoxieDB.MarkPublication(ctx, operation, "conflict", "invalid_or_stale_input"))
			}
			return err
		}
		info, err := j.cfg.Datasets.Inspect(ctx, saved.ID, saved.Version)
		if err != nil {
			return err
		}
		if err := j.commitDataset(ctx, info); err != nil {
			return err
		}
		if saved.StorageDirectory != "" {
			path, err := filepath.Rel(j.cfg.StorageRoot, filepath.Join(j.cfg.Datasets.Path(), saved.StorageDirectory))
			if err != nil || !filepath.IsLocal(path) {
				return fmt.Errorf("dataset directory outside Moxie root")
			}
			if err := j.cfg.MoxieDB.SetDatasetStorageDirectory(ctx, saved.ID, filepath.ToSlash(path)); err != nil {
				return err
			}
		}
		if err := j.cfg.Datasets.BuildIndex(ctx); err != nil {
			return fmt.Errorf("dataset %s version %d is saved; index refresh failed: %w", saved.ID, saved.Version, err)
		}
		return nil
	})
	return saved, err
}

func (j *Job) commitDataset(ctx context.Context, info datasetstore.SnapshotInfo) error {
	dataset, version, documents, err := j.toDBSnapshot(info, info.Operation)
	if err != nil {
		return err
	}
	if info.ReplacesSHA256 != "" {
		err = j.cfg.MoxieDB.CompleteInitialVersion(ctx, dataset, version, documents, info.ReplacesSHA256, info.Digest)
		if errors.Is(err, moxiedb.ErrConflict) {
			return fmt.Errorf("%w: initial completion was rejected", datasetstore.ErrDatasetConflict)
		}
		return err
	}
	return j.cfg.MoxieDB.CommitVersion(ctx, dataset, version, documents)
}

func (j *Job) toDBSnapshot(info datasetstore.SnapshotInfo, operation string) (moxiedb.Dataset, moxiedb.Version, []moxiedb.Document, error) {
	d := info.Dataset
	path, err := filepath.Rel(j.cfg.StorageRoot, filepath.Join(j.cfg.Datasets.Path(), info.Path))
	if err != nil || !filepath.IsLocal(path) {
		return moxiedb.Dataset{}, moxiedb.Version{}, nil, fmt.Errorf("dataset snapshot outside Moxie root")
	}
	dataset := moxiedb.Dataset{ID: d.ID, Name: d.Name, CurrentVersion: d.Version, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt}
	version := moxiedb.Version{DatasetID: d.ID, Version: d.Version, SnapshotPath: filepath.ToSlash(path), SnapshotSHA256: info.SHA256, SnapshotBytes: info.Size, RecordCount: int64(d.RecordCount), TrainingReady: d.TrainingReady, CreatedAt: d.UpdatedAt, PublicationID: operation}
	documents := make([]moxiedb.Document, 0, len(info.Documents))
	for i, c := range info.Documents {
		documents = append(documents, moxiedb.Document{ID: c.Document.ID, Name: c.Document.Name, SourceSHA256: c.SHA256, Position: i, PageStart: c.Document.PageStart, PageEnd: c.Document.PageEnd, RecordCount: int64(c.Document.RecordCount)})
	}
	return dataset, version, documents, nil
}

func invalidInput(message string) error {
	return temporal.NewNonRetryableApplicationError(message, "invalid-training", nil)
}

// retainOutputs keeps user-facing files with the dataset while leaving the
// execution workspace, committed step receipts and every checkpoint untouched.
// It copies only known outputs; artifact strings never select a disk path.
func (j *Job) retainOutputs(ctx context.Context, request Request, runID, stage string, source *os.Root) error {
	if !tmprl.ValidName(stage) {
		return fmt.Errorf("%w: invalid output identity", tmprl.ErrInvalidArgument)
	}
	root, err := j.outputRun(ctx, request, runID, true)
	if err != nil || root == nil {
		return err
	}
	defer root.Close()
	if err := root.Mkdir(stage, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	stat, err := root.Lstat(stage)
	if err != nil || !stat.IsDir() || stat.Mode()&os.ModeSymlink != 0 {
		return errors.Join(fmt.Errorf("invalid output stage directory"), err)
	}
	destination, err := root.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer destination.Close()
	names := []string{
		"extraction.json", "dataset.jsonl", "dataset-report.json", "dataset.json", "requirements.json",
		"evaluation.json", "candidate.json", "candidate.gguf", "adapter.gguf",
		"preview/preview.jsonl", "preview/preview-report.json", "preview/dataset.jsonl", "preview/dataset-report.json",
	}
	if stage == "preparation" && request.Prepare != nil {
		for i := range request.Prepare.AdditionalSources {
			names = append(names, fmt.Sprintf("source-%d/extraction.json", i+2))
		}
	}
	for _, name := range names {
		file, err := source.Open(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		stat, err := file.Stat()
		if err != nil || !stat.Mode().IsRegular() {
			return errors.Join(fmt.Errorf("output must be a regular file: %s", name), err, file.Close())
		}
		if parent := filepath.Dir(name); parent != "." {
			if err := destination.Mkdir(parent, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return errors.Join(err, file.Close())
			}
			stat, err := destination.Lstat(parent)
			if err != nil || !stat.IsDir() || stat.Mode()&os.ModeSymlink != 0 {
				return errors.Join(fmt.Errorf("invalid nested output directory"), err, file.Close())
			}
		}
		pending := ".output-" + rand.Text()
		target, err := destination.OpenFile(pending, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return errors.Join(err, file.Close())
		}
		_, copyErr := io.Copy(target, tmprl.ContextReader{Context: ctx, Reader: file})
		err = errors.Join(copyErr, target.Sync(), target.Close(), file.Close())
		if err == nil {
			err = destination.Rename(pending, name)
		}
		err = errors.Join(err, destination.RemoveAll(pending))
		if err != nil {
			return err
		}
	}
	dir, err := destination.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

// outputRun opens a confined dataset/run root, rejecting symlinks at each
// boundary so one dataset or execution cannot select another's output files.
func (j *Job) outputRun(ctx context.Context, request Request, runID string, create bool) (*os.Root, error) {
	if !tmprl.ValidName(runID) {
		return nil, fmt.Errorf("%w: invalid run identity", tmprl.ErrInvalidArgument)
	}
	id := ""
	if request.Prepare != nil {
		id = request.Prepare.TargetDatasetID
	}
	if request.SavedDataset != nil {
		id = request.SavedDataset.ID
	}
	if id == "" || j.cfg.Datasets == nil {
		return nil, nil
	}
	directory, err := j.cfg.Datasets.StorageDirectory(ctx, id)
	if err != nil || directory == "" {
		return nil, err
	}
	root, err := os.OpenRoot(j.cfg.Datasets.Path())
	if err != nil {
		return nil, err
	}
	for _, name := range []string{directory, "runs", runID} {
		if create {
			if err := root.Mkdir(name, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				root.Close()
				return nil, err
			}
		}
		stat, err := root.Lstat(name)
		if err != nil {
			root.Close()
			if !create && errors.Is(err, os.ErrNotExist) {
				return nil, nil
			}
			return nil, err
		}
		if !stat.IsDir() || stat.Mode()&os.ModeSymlink != 0 {
			root.Close()
			return nil, fmt.Errorf("invalid output directory")
		}
		next, err := root.OpenRoot(name)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	return root, nil
}

func (j *Job) outputRequest(ctx context.Context, e tmprl.Execution, request Request) (Request, error) {
	if j.cfg.MoxieDB == nil || e.WorkflowID == "" {
		return request, nil
	}
	entry, err := j.cfg.MoxieDB.GetCatalogExecution(ctx, j.cfg.Namespace, e.WorkflowID, e.RunID)
	if errors.Is(err, moxiedb.ErrNotFound) {
		return request, nil
	}
	if err != nil {
		return Request{}, err
	}
	if entry.Job.TargetDatasetID.Valid {
		request.SavedDataset = &SavedDataset{ID: entry.Job.TargetDatasetID.String}
	}
	return request, nil
}

func (j *Job) openRunFile(ctx context.Context, e tmprl.Execution, request Request, stage, name string) (*os.File, error) {
	request, err := j.outputRequest(ctx, e, request)
	if err != nil {
		return nil, err
	}
	grouped, err := j.outputRun(ctx, request, e.RunID, false)
	if err != nil {
		return nil, err
	}
	if grouped != nil {
		defer grouped.Close()
		file, err := grouped.Open(filepath.Join(stage, name))
		if !errors.Is(err, os.ErrNotExist) {
			return file, err
		}
	}
	root, err := os.OpenRoot(j.cfg.StorageRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(filepath.Join(storageDirectory, e.RunID, "steps", stage, name))
}

// Failure types with readable summaries. Other failures use a generic summary;
// their recorded error remains available separately in FailureDetails.
const (
	failureDocumentExists    = "dataset-document-exists"
	failureQuestionsExist    = "dataset-questions-exist"
	failureDatasetChanged    = "dataset-changed"
	failureNoExamples        = "preparation-no-examples"
	failureDuplicateQuestion = "duplicateQuestion"

	// Types raised by the preparation steps and request validation.
	failureNoSourceUnits     = "preparation-no-source-units"
	failureRequestBudget     = "preparation-request-budget-exhausted"
	failureNoVerified        = "preparation-no-verified-examples"
	failureVerificationLimit = "preparation-verification-limit"
	failureCheckpointVersion = "preparation-checkpoint-version"
	failureInvalidRequest    = "invalid-training"

	// Types raised when the document extractor fails.
	failureExtractorUnavailable = "preparation-extractor-unavailable"
	failurePageRange            = "preparation-page-range"
	failureEmpty                = "preparation-empty-document"
	failureExtractionFailed     = "preparation-extraction-failed"
)

// FailureReason returns the first known application failure type of a run.
func FailureReason(types []string) string {
	for _, t := range types {
		switch t {
		case failureDocumentExists, failureQuestionsExist, failureDatasetChanged, failureNoExamples,
			failureDuplicateQuestion, failureNoSourceUnits, failureRequestBudget, failureNoVerified, failureVerificationLimit, failureCheckpointVersion, failureInvalidRequest,
			failureExtractorUnavailable, failurePageRange, failureEmpty, failureExtractionFailed, "training-records-insufficient":
			return t
		}
	}
	return ""
}

func stepError(err error) error {
	switch {
	case errors.Is(err, datasetstore.ErrDocumentExists):
		return temporal.NewNonRetryableApplicationError(err.Error(), failureDocumentExists, err)
	case errors.Is(err, datasetstore.ErrQuestionsExist):
		return temporal.NewNonRetryableApplicationError(err.Error(), failureQuestionsExist, err)
	case errors.Is(err, datasetstore.ErrDatasetConflict), errors.Is(err, datasetstore.ErrDatasetNotFound):
		return temporal.NewNonRetryableApplicationError(err.Error(), failureDatasetChanged, err)
	case errors.Is(err, providers.ErrExtractorUnavailable):
		return temporal.NewApplicationError(err.Error(), failureExtractorUnavailable, err)
	case errors.Is(err, providers.ErrPageRangePastEnd):
		return temporal.NewNonRetryableApplicationError(err.Error(), failurePageRange, err)
	case errors.Is(err, providers.ErrEmptyDocument):
		return temporal.NewNonRetryableApplicationError(err.Error(), failureEmpty, err)
	case errors.Is(err, providers.ErrExtractionFailed):
		return temporal.NewNonRetryableApplicationError(err.Error(), failureExtractionFailed, err)
	}
	if errors.Is(err, tmprl.ErrInvalidArgument) || errors.Is(err, uploads.ErrInvalidArgument) || errors.Is(err, uploads.ErrNotFound) || errors.Is(err, preparation.ErrInvalidArgument) || errors.Is(err, datasetstore.ErrDatasetConflict) || errors.Is(err, datasetstore.ErrDatasetNotFound) {
		return temporal.NewNonRetryableApplicationError(err.Error(), "invalid-training", err)
	}
	return err
}
