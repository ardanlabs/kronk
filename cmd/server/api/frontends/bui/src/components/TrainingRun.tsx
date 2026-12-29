import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import { api, ApiError } from '../services/api';
import { FINE_TUNING_MODEL_ID, DEFAULT_TRAINING_OPTIONS, requestMessage, retryDelay, runStopState, trainingPath, trainingStepLabels, useFineTuningRunner } from '../contexts/FineTuningRunnerContext';
import { useDownload } from '../contexts/DownloadContext';
import { useModelList } from '../contexts/ModelListContext';
import type { PreparationDataset, TrainingOptions, TrainingRun as Run } from '../types';
import DownloadProgressBar from './DownloadProgressBar';
import { FieldLabel } from './ParamTooltips';
import { active, AddDocuments, Badge, date, DetailTabs, failedStep, records, RunActivity, runKey, stepGlyphs, stepStateLabels, timeLeft, useNow, type StepState } from './PreparationRuns';
import { EvaluationChecks, failureText, notAccepted, runIssues, RunIssues, useEvaluation } from './RunIssues';
import DeleteRunButton from './DeleteRunButton';

// Training runs start from a saved dataset version and belong to that dataset: the
// dataset's page lists them, the setup page starts one, and each run has its own page.

export function duration(milliseconds: number): string {
  if (milliseconds < 60000) return 'less than 1 min';
  const minutes = Math.max(1, Math.ceil(milliseconds / 60000));
  return minutes < 60 ? `${minutes} min` : `${Math.floor(minutes / 60)} hr ${minutes % 60} min`;
}

const trainingSteps = ['split', 'train', 'evaluate', 'publish'];
const stepCopy: Record<string, string> = {
  split: 'The dataset is being split into training records and evaluation questions.',
  train: 'The adapter is learning from the training records. Leaving this screen never stops it.',
  evaluate: 'The adapter and the base model answer the evaluation questions so they can be compared.',
  publish: 'The adapter is being saved so it can be downloaded.',
};
const baseModelName = 'Gemma 3 1B IT · Q8_0';
const trainingControlIDs = new Map<string, string>();

export function UseAdapter({ run }: { run: Run }) {
  const [busy, setBusy] = useState(false);
  const [configured, setConfigured] = useState<boolean | null>(null);
  const [checking, setChecking] = useState(true);
  const [attempt, setAttempt] = useState(0);
  const [error, setError] = useState('');
  const changing = useRef(false);
  useEffect(() => {
    let controller: AbortController | undefined;
    async function check() {
      if (changing.current) return;
      controller?.abort();
      const request = new AbortController();
      controller = request;
      setChecking(true);
      setError('');
      try {
        const status = await api.trainingAdapterConfiguration(run.workflow_id, run.run_id, request.signal);
        if (typeof status.configured !== 'boolean') throw new Error('Missing adapter status');
        if (!request.signal.aborted) setConfigured(status.configured);
      } catch {
        if (!request.signal.aborted) {
          setConfigured(null);
          setError('Could not check the saved adapter configuration. Try again.');
        }
      } finally {
        if (!request.signal.aborted) setChecking(false);
      }
    }
    void check();
    window.addEventListener('focus', check);
    return () => { controller?.abort(); window.removeEventListener('focus', check); };
  }, [run.workflow_id, run.run_id, attempt]);
  async function useAdapter() {
    if (busy || checking || configured) return;
    if (configured === null) {
      setAttempt(value => value + 1);
      return;
    }
    const warning = notAccepted(run) ? 'This adapter did not meet the evaluation requirements. ' : '';
    changing.current = true;
    if (!window.confirm(`${warning}Configure this adapter on the existing model, replacing any configured adapters? You will need to restart the server to use it.`)) {
      changing.current = false;
      return;
    }
    setBusy(true);
    setError('');
    try {
      await api.useTrainingAdapter(run.workflow_id, run.run_id);
      setConfigured(true);
    } catch (err) {
      setConfigured(null);
      setError(err instanceof ApiError && err.status < 500
        ? requestMessage(err, 'The adapter could not be configured.')
        : 'Could not confirm whether the adapter was configured. Retry the check.');
    } finally {
      changing.current = false;
      setBusy(false);
    }
  }
  return <div className="done-actions">
    <button className="btn btn-primary" type="button" disabled={busy || checking || configured === true} onClick={useAdapter}>{busy ? 'Configuring adapter…' : checking ? 'Checking configuration…' : configured === null ? 'Retry check' : configured ? 'Adapter configured' : 'Use adapter'}</button>
    <p className="prep-copy" role="status">Changes to the adapter configuration require a server restart.</p>
    {error && <p className="fine-error" role="alert">{error}</p>}
  </div>;
}

export const trainedOn = (run: Run) => run.training_dataset_name ?? run.training_dataset_id ?? 'Uploaded dataset';
const span = (from?: string, to?: string) => from && to ? duration(Date.parse(to) - Date.parse(from)) : '—';

type Result = 'accepted' | 'not_compared' | 'needs_improvement';
const results: Record<Result, { label: string; detail: string; glyph: string }> = {
  accepted: { label: 'Accepted', detail: 'Beat the base model', glyph: '✓' },
  not_compared: { label: 'Not compared', detail: 'No evaluation questions', glyph: '–' },
  needs_improvement: { label: 'Needs improvement', detail: 'Under 70% correct or no gain', glyph: '!' },
};
// result is a finished training's evaluation outcome; runs still going or closed early have none.
export function result(run: Run): Result | null {
  if (run.status === 'needs_improvement') return 'needs_improvement';
  if (run.status !== 'completed') return null;
  return run.evaluation_result ?? 'accepted';
}

// setupPath opens the training setup for a dataset version; back says where its back link goes.
export const setupPath = (dataset: string, version: number, back: Record<string, string> = {}) =>
  `/fine-tuning?${new URLSearchParams({ view: 'train', dataset, version: String(version), ...back })}`;

// A training row can belong to an older version than the page listing it.
function detailsPath(run: Run, params: URLSearchParams) {
  const preparation = params.get('preparation');
  const runID = params.get('run');
  const origin = preparation && runID
    ? new URLSearchParams({ fromPreparation: preparation, fromRun: runID })
    : new URLSearchParams({ fromDataset: params.get('dataset') ?? '', fromVersion: params.get('version') ?? '' });
  return `${trainingPath(run)}&${origin}`;
}

// liveProgress is the training step's progress while the worker reports it.
function liveProgress(run: Run) {
  const progress = run.progress;
  return ['running', 'pause_requested', 'paused'].includes(run.status) && !run.state_stale && progress?.total && progress.step === run.step ? progress : undefined;
}

function TrainingStepCell({ run }: { run: Run }) {
  const progress = liveProgress(run);
  const outcome = result(run);
  if (outcome) return <><span className={`prep-main${outcome === 'accepted' ? ' dash-done-text' : ''}`}>{outcome === 'needs_improvement' ? 'Adapter trained' : <><span aria-hidden="true">✓ </span>Adapter ready</>}</span><span className="prep-sub">Took {span(run.started_at, run.closed_at)}</span></>;
  if (run.status === 'failed') return <><span className="prep-main">Failed during {(trainingStepLabels[failedStep(run)?.name ?? run.step ?? ''] ?? 'training').toLowerCase()}</span><span className="prep-sub">Open for the reason</span></>;
  if (run.status === 'stopped') return <><span className="prep-main">Cancelled</span><span className="prep-sub">Permanent · cannot resume</span></>;
  if (runStopState(run)) return <><span className="prep-main">{runStopState(run) === 'stopped' ? 'Stopped' : 'Stopping…'}</span><span className="prep-sub">{trainingStepLabels[run.step ?? ''] ?? 'Training'}</span></>;
  if (run.status === 'queued') return <><span className="prep-main">Waiting for a worker</span><span className="prep-sub">Not started</span></>;
  const percent = progress ? Math.min(100, Math.floor(progress.completed / progress.total * 100)) : null;
  return <>
    <span className="prep-main">{trainingStepLabels[run.step ?? ''] ?? 'Training'}</span>
    {percent !== null && <div className="prep-track" role="progressbar" aria-label="Training progress" aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent}><span style={{ width: `${percent}%` }} /></div>}
    {progress?.remaining_seconds ? <span className="dash-eta">{timeLeft(progress.remaining_seconds * 1000)} left</span> : null}
  </>;
}

function ResultCell({ run }: { run: Run }) {
  const outcome = result(run);
  if (!outcome) return <span className="prep-sub">{active(run) ? 'After evaluation' : '—'}</span>;
  return <><span className={`train-result train-result-${outcome}`}><span aria-hidden="true">{results[outcome].glyph}</span>{results[outcome].label}</span><span className="prep-sub">{results[outcome].detail}</span></>;
}

// trainingLabel is a training's status in a few words, such as "Training · 35% · 4 min left"
// while it runs and "Trained · Accepted" once it finishes.
export function trainingLabel(run: Run) {
  const outcome = result(run);
  if (outcome) return `Trained · ${results[outcome].label}`;
  if (run.status === 'failed') return 'Training failed';
  if (run.status === 'stopped') return 'Training cancelled';
  if (runStopState(run)) return runStopState(run) === 'stopped' ? 'Training stopped · can resume' : 'Stopping training…';
  if (run.status === 'queued') return 'Training queued';
  const progress = liveProgress(run);
  if (!progress) return 'Training';
  const left = progress.remaining_seconds ? ` · ${timeLeft(progress.remaining_seconds * 1000)} left` : '';
  return `Training · ${Math.min(100, Math.floor(progress.completed / progress.total * 100))}%${left}`;
}

// History spans all versions. Setup only needs the most recent finished
// training on an earlier version, even if it falls on another page.
export function useDatasetTrainings(datasetID: string | undefined, visible: boolean, beforeVersion?: number) {
  const [runs, setRuns] = useState<Run[]>([]);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    if (!visible || !datasetID) return;
    const controller = new AbortController();
    setRuns([]);
    setLoading(true);
    setError('');
    void (async () => {
      while (!controller.signal.aborted) {
        try {
          const matching: Run[] = [];
          let token = '';
          do {
            const page = await api.trainingRuns(token, controller.signal, '', { mode: 'training', targetDatasetID: datasetID, pageSize: 50, order: 'newest' });
            for (const run of page.runs) {
              if (run.training_dataset_id !== datasetID) continue;
              if (beforeVersion && (!result(run) || !run.training_dataset_version || run.training_dataset_version >= beforeVersion)) continue;
              matching.push(run);
              if (beforeVersion) break;
            }
            if (beforeVersion && matching.length) break;
            token = page.next_page_token ?? '';
          } while (token && !controller.signal.aborted);
          if (controller.signal.aborted) return;
          setRuns(matching);
          setError('');
          setLoading(false);
          if (!matching.some(active)) return;
        } catch (err) {
          if (controller.signal.aborted) return;
          setError(requestMessage(err, 'Could not load trainings.'));
          setLoading(false);
        }
        await retryDelay(controller.signal);
      }
    })();
    return () => controller.abort();
  }, [visible, datasetID, beforeVersion, revision]);
  return { runs, error, loading, refresh: () => setRevision((value) => value + 1) };
}

// DatasetTrainings is the Training runs tab of a dataset's page: every training of
// the dataset, newest first, 10 per page like the dashboard.
export function DatasetTrainings({ runs, error, loading, trainPath, trainingReady, onDeleted }: { runs: Run[]; error: string; loading: boolean; trainPath?: string; trainingReady: boolean; onDeleted: () => void }) {
  const [params] = useSearchParams();
  const [page, setPage] = useState(0);
  const [notice, setNotice] = useState('');
  const pages = Math.max(1, Math.ceil(runs.length / 10));
  const shown = Math.min(page, pages - 1);
  const rows = runs.slice(shown * 10, shown * 10 + 10);
  const running = runs.some(active);
  const actionLabel = runs.length ? 'Retrain' : 'Start training';
  const blocked = running ? 'Wait for the current training run to finish before starting another.' : !trainingReady ? 'This version needs at least 20 training records. Add documents in the Dataset tab to prepare more.' : '';
  const action = trainPath && !blocked && <Link className="btn btn-primary" to={trainPath}>{actionLabel}</Link>;
  return <>
    {notice && <p className="prep-copy" role="status">{notice}</p>}
    {error && <p className="prep-warning" role="status">Could not refresh trainings: {error} Retrying automatically.</p>}
    {loading && <p className="prep-copy" role="status">Loading training runs…</p>}
    {!loading && runs.length > 0 && <div className="ds-training-heading">
      <p className="prep-copy">{blocked || 'Retraining starts a new run from this dataset version. Earlier runs are kept.'}</p>
      {action}
    </div>}
    {runs.length > 0 && <div className="catalog-table-wrap prep-table-wrap"><table className="catalog-table prep-table dash-table train-table">
      <caption className="prep-sr-only">Training runs of this dataset</caption>
      <thead><tr><th scope="col">Version</th><th scope="col">Status</th><th scope="col">Step</th><th scope="col">Result</th><th scope="col">Date created</th><th scope="col"><span className="prep-sr-only">Training details</span></th></tr></thead>
      <tbody>
        {rows.map((run) => <tr key={runKey(run)}>
          <td><Link className="prep-run-link" to={detailsPath(run, params)}>{run.training_dataset_version ? `Version ${run.training_dataset_version}` : 'Version —'}</Link><span className="prep-sub">{baseModelName}</span></td>
          <td data-label="Status"><Badge run={run} />{run.state_stale && active(run) && <span className="prep-sub prep-stale-tag">Last known status</span>}</td>
          <td data-label="Step"><TrainingStepCell run={run} /></td>
          <td data-label="Result"><ResultCell run={run} /></td>
          <td data-label="Date created">{date(run.started_at)}</td>
          <td className="prep-row-action"><div className="run-row-actions"><Link className="btn btn-secondary" aria-label={`Details of training on version ${run.training_dataset_version ?? ''}, created ${date(run.started_at)}`} to={detailsPath(run, params)}>Details</Link><DeleteRunButton run={run} onDeleted={() => { setPage(0); setNotice('Training run and its artifacts deleted. The dataset is unchanged.'); onDeleted(); document.getElementById('run-tab-trainings')?.focus(); }} /></div></td>
        </tr>)}
      </tbody>
    </table></div>}
    {pages > 1 && <nav className="dash-pager" aria-label="Pages">
      <span>Showing {shown * 10 + 1}–{shown * 10 + rows.length} of {runs.length} · page {shown + 1} of {pages}</span>
      <div className="prep-actions">
        <button className="btn btn-secondary" type="button" disabled={shown === 0} onClick={() => setPage(shown - 1)}>← Previous</button>
        <button className="btn btn-secondary" type="button" disabled={shown === pages - 1} onClick={() => setPage(shown + 1)}>Next →</button>
      </div>
    </nav>}
    {!loading && !runs.length && !error && <div className="empty-state ds-training-empty"><h3>No training runs yet</h3><p>{blocked || 'Train a model with this dataset. Review the settings before starting.'}</p>{action}</div>}
  </>;
}

const settingFields = [
  ['maximum_epochs', 'Maximum epochs', 'fineTuningMaximumEpochs', 1, 100, 'Enter 1 to 100 whole epochs.'],
  ['learning_rate', 'Learning rate', 'fineTuningLearningRate', 'any', 1, 'Enter a learning rate greater than 0 and at most 1.'],
  ['batch_size', 'Batch size', 'fineTuningBatchSize', 1, 128, 'Enter a whole batch size from 1 to 128.'],
  ['lora_rank', 'LoRA rank', 'fineTuningLoRARank', 1, undefined, 'Enter a positive whole number for LoRA rank.'],
  ['lora_alpha', 'LoRA alpha', 'fineTuningLoRAAlpha', 'any', undefined, 'Enter a positive LoRA alpha.'],
  ['seed', 'Random seed', 'fineTuningShuffleSeed', 1, undefined, 'Enter a whole number of 0 or more for the random seed.'],
] as const;

// TrainingSetup starts a training run on one saved dataset version.
export function TrainingSetup({ visible }: { visible: boolean }) {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const { models, loading: modelsLoading, error: modelError, loadModels, invalidate } = useModelList();
  const { download, isDownloading, startDownload, clearDownload } = useDownload();
  const { submitting, error, trainingActivity, adopting, adoptionError, refreshRuns, startDatasetTraining } = useFineTuningRunner();
  const datasetID = params.get('dataset') ?? '';
  const version = Number(params.get('version'));
  const [dataset, setDataset] = useState<PreparationDataset | null>(null);
  const [loadError, setLoadError] = useState('');
  const [attempt, setAttempt] = useState(0);
  const [training, setTraining] = useState<TrainingOptions>(DEFAULT_TRAINING_OPTIONS);
  const [attempted, setAttempted] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  const history = useDatasetTrainings(datasetID, visible && version > 1, version);
  const previous = history.runs[0]?.training_dataset_version;
  const checkingHistory = version > 1 && history.loading;

  useEffect(() => { void loadModels(); }, [loadModels]);
  useEffect(() => {
    if (!visible || !datasetID) return;
    const controller = new AbortController();
    setLoadError('');
    setDataset(null);
    api.preparationDataset(datasetID, controller.signal, version).then((next) => {
      if (controller.signal.aborted) return;
      if (next.id !== datasetID || next.version !== version) { setLoadError('Could not load this dataset version.'); return; }
      setDataset(next);
    }, (err) => {
      if (!controller.signal.aborted) setLoadError(requestMessage(err, 'Could not load this dataset.'));
    });
    return () => controller.abort();
  }, [visible, datasetID, version, attempt]);
  useEffect(() => { if (visible) heading.current?.focus(); }, [visible]);

  const preparation = params.get('preparation');
  const runID = params.get('run');
  const details = params.get('details') ?? (preparation ? 'trainings' : 'dataset');
  const label = details === 'trainings' ? `${dataset?.name ?? 'Dataset'} · training runs` : 'Dataset';
  const back = preparation && runID ? { to: `/fine-tuning?${new URLSearchParams({ preparation, run: runID, details })}`, label }
    : params.has('fromVersion') ? { to: `/fine-tuning?${new URLSearchParams({ view: 'dataset', dataset: datasetID, version: String(version), details })}`, label }
    : params.get('training') && params.get('run') ? { to: `/fine-tuning?${new URLSearchParams({ training: params.get('training')!, run: params.get('run')! })}`, label: 'Training run' }
      : { to: '/fine-tuning', label: 'Dashboard' };
  const compareVersion = previous && dataset?.versions?.includes(previous) ? previous : undefined;
  const checkingModel = modelsLoading || (!models && !modelError);
  const modelInstalled = !checkingModel && !modelError && models?.data.some((model) => model.id === FINE_TUNING_MODEL_ID);
  const modelMissing = !checkingModel && !modelError && !modelInstalled;
  const pull = modelMissing && download?.modelUrl === FINE_TUNING_MODEL_ID && !download.modelUrls ? download : null;
  const pulling = pull?.status === 'downloading';
  const lastError = pull?.status === 'error' ? pull.messages.at(-1)?.text : undefined;
  // The last status before EOF can be a server error or just a progress update.
  const lastStatus = lastError === 'Stream ended before completion' ? pull?.messages.at(-2)?.text : undefined;
  const pullError = lastError === 'Cancelled' ? undefined : lastError;
  const modelStatus = checkingModel ? 'Checking' : modelError ? 'Check failed' : modelInstalled ? 'Installed' : pulling ? 'Downloading' : 'Not installed';
  const issues: { message: string; link?: ReactNode; field?: keyof TrainingOptions }[] = [];
  if (!datasetID || !Number.isInteger(version) || version < 1) issues.push({ message: 'Open training from a dataset with a saved version.', link: <Link to="/fine-tuning">Go to the dashboard</Link> });
  else if (!dataset) issues.push({ message: loadError ? 'The dataset could not be loaded.' : 'Wait for the dataset to load.' });
  else if (!dataset.training_ready) issues.push({ message: `This version has ${records(dataset.training_records)} for training; training needs 20.`, link: <AddDocuments datasetID={dataset.id} inline /> });
  if (checkingModel) issues.push({ message: 'Checking the base model…' });
  else if (modelMissing) {
    if (pulling) issues.push({ message: 'Downloading the base model…' });
    else if (isDownloading) issues.push({ message: 'Wait for the other download to finish.' });
    else if (pull?.status === 'complete') issues.push({ message: 'Download finished, but the base model is not listed.', link: <button type="button" className="prep-inline-link" onClick={invalidate}>Check again</button> });
    else issues.push({ message: 'Download the base model.' });
  }
  for (const [key, , , step, max, message] of settingFields) {
    const value = training[key];
    if (!Number.isFinite(value) || (step === 1 && !Number.isSafeInteger(value)) || (key === 'seed' ? value < 0 : value <= 0) || (max !== undefined && value > max)) {
      issues.push({ message, field: key });
    }
  }
  if (trainingActivity?.path) issues.push({ message: 'Another training is already queued or running; one training runs at a time.', link: <Link to={trainingActivity.path}>Open it</Link> });
  if (adoptionError) issues.push({ message: `Could not check for trainings in progress: ${adoptionError}`, link: <button className="prep-inline-link" type="button" onClick={refreshRuns}>Refresh</button> });
  else if (adopting || checkingHistory) issues.push({ message: 'Checking training runs…' });
  const ready = !modelError && !issues.length && !submitting;

  const focusSetting = (key: keyof TrainingOptions) => {
    const input = document.getElementById(`train-${key}`);
    const details = input?.closest('details');
    if (details) details.open = true;
    input?.focus();
  };

  const start = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!ready || !dataset) return;
    setAttempted(true);
    const run = await startDatasetTraining(training, { id: dataset.id, version, compare_version: compareVersion });
    if (run) navigate(detailsPath(run, params));
  };

  return <>
    <Link className="prep-back" to={back.to}>← {back.label}</Link>
    <div className="page-header-with-action prep-heading">
      <div><h2 ref={heading} tabIndex={-1}>Train with {dataset?.name ?? 'this dataset'}</h2><p className="page-description">Train an adapter from this dataset version. Training runs on its own and does not change the dataset.</p></div>
    </div>
    <div className="fine-setup-wrapper">
      <form className="fine-configure-view" onSubmit={start}>
        <div className="fine-preview-action-bar" aria-label="Start training">
          {modelError ? <div className="fine-preview-errors" role="alert">
            <span>Could not check the base model. <button className="prep-inline-link" type="button" onClick={loadModels}>Retry</button></span>
          </div> : pullError ? <div className="fine-preview-errors" role="alert">
            Download failed: {pullError}{lastStatus && `. Last update: ${lastStatus}`}
          </div> : attempted && error && ready ? <div className="fine-preview-errors" role="alert">Could not start training: {error}</div> : <div className={ready ? 'fine-preview-ready' : 'fine-preview-requirements'} aria-live="polite">
            <strong>{ready ? 'Ready to start training' : issues.length ? `${issues.length} ${issues.length === 1 ? 'requirement' : 'requirements'} remaining` : 'Starting…'}</strong>
            {issues.length > 0 && <div className="fine-preview-remaining">
              {issues.map(({ message, field, link }) => field
                ? <button key={field} className="fine-readiness-link" type="button" onClick={() => focusSetting(field)}>{message}</button>
                : <span key={message}>{message} {link}</span>)}
            </div>}
          </div>}
          <button className="btn btn-primary" type="submit" disabled={!ready}>{submitting ? 'Starting…' : 'Start training'}</button>
        </div>
        <div className="fine-preparation-fields">
          <section className="fine-panel" aria-labelledby="train-dataset-title">
            <div className="fine-panel-heading"><div><span>Training dataset</span><h3 id="train-dataset-title">{dataset ? `${dataset.name} · version ${version}` : 'Dataset'}</h3></div>{dataset && <span className={`fine-status ${dataset.training_ready ? 'fine-status-completed' : 'fine-status-stopped'}`}>{dataset.training_ready ? '✓ Ready for training' : 'Not ready'}</span>}</div>
            {loadError && !dataset && <p className="fine-load-error" role="alert">Could not load the dataset: {loadError} <button className="prep-inline-link" type="button" onClick={() => setAttempt((value) => value + 1)}>Retry</button></p>}
            {!dataset && !loadError && <p className="prep-copy" role="status">Loading the dataset…</p>}
            {dataset && <p className="fine-panel-copy">Training uses all {records(dataset.training_records)} in this saved version.</p>}
            {history.error && <p className="prep-copy" role="status">Could not compare with earlier training. <button type="button" className="prep-inline-link" onClick={history.refresh}>Retry</button></p>}
          </section>

          <section className="fine-panel train-settings" aria-labelledby="train-settings-title">
            <div className="fine-panel-heading"><div><span>Settings</span><h3 id="train-settings-title">Base model and settings</h3></div></div>
            <div className="fine-supported-model">
              <div className="fine-model-row">
                <div><strong>{baseModelName}</strong><code>{FINE_TUNING_MODEL_ID}</code></div>
                <div className="fine-model-actions">
                  <span className={`fine-status ${modelInstalled ? 'fine-status-completed' : 'fine-status-stopped'}`}>{modelStatus}</span>
                  {modelMissing && (pulling
                    ? <button type="button" className="btn btn-secondary" onClick={clearDownload}>Cancel</button>
                    : <button type="button" className="btn btn-primary" disabled={isDownloading} onClick={() => startDownload(FINE_TUNING_MODEL_ID)}>{pullError ? 'Retry' : 'Pull'}</button>)}
                </div>
              </div>
              {pulling && pull.progress && <DownloadProgressBar progress={pull.progress} meta={pull.meta} />}
            </div>
            {(() => {
              const field = ([key, label, tooltip, step, max]: typeof settingFields[number]) => <div className="form-group" key={key}>
                <FieldLabel htmlFor={`train-${key}`} tooltipKey={tooltip}>{label}</FieldLabel>
                <input id={`train-${key}`} className="form-input" type="number" required min={step === 1 && key !== 'seed' ? 1 : 0} max={max} step={step} value={Number.isNaN(training[key]) ? '' : training[key]} disabled={submitting} onChange={(event) => {
                  const value = event.target.valueAsNumber;
                  setTraining(current => ({ ...current, [key]: value }));
                }} />
              </div>;
              return <>
                <div className="fine-recipe-columns">{settingFields.slice(0, 3).map(field)}</div>
                <details className="fine-recipe-details">
                  <summary>Advanced settings</summary>
                  <div className="fine-recipe-columns">{settingFields.slice(3).map(field)}</div>
                  <div className="fine-actions"><button className="btn btn-secondary" type="button" disabled={submitting} onClick={() => setTraining(DEFAULT_TRAINING_OPTIONS)}>Reset to defaults</button><span className="fine-action-note">These are the server’s defaults.</span></div>
                </details>
              </>;
            })()}
          </section>
        </div>
      </form>
    </div>
  </>;
}

// TrainingRunScreen is one training run's page: live progress, then its result.
export function TrainingRunScreen({ workflowID, runID, visible }: { workflowID: string; runID: string; visible: boolean }) {
  const { selectRun } = useFineTuningRunner();
  const [run, setRun] = useState<Run | null>(null);
  const [error, setError] = useState<{ text: string; missing: boolean } | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [params] = useSearchParams();
  const heading = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const load = async () => {
      try {
        const next = await api.trainingRun(workflowID, runID, controller.signal);
        if (controller.signal.aborted) return;
        setRun(next);
        selectRun(next);
        setError(null);
        if (active(next)) timer = setTimeout(load, 5000);
      } catch (err) {
        if (controller.signal.aborted) return;
        const missing = err instanceof ApiError && err.status === 404;
        setError({ text: requestMessage(err, 'Could not load this training run.'), missing });
        if (!missing) timer = setTimeout(load, 5000);
      }
    };
    void load();
    return () => { controller.abort(); clearTimeout(timer); };
  }, [visible, workflowID, runID, attempt, selectRun]);

  const preparation = params.get('fromPreparation');
  const fromRun = params.get('fromRun');
  const dataset = params.get('fromDataset');
  const version = params.get('fromVersion');
  const source = preparation && fromRun ? new URLSearchParams({ preparation, run: fromRun, details: 'trainings' })
    : version && dataset ? new URLSearchParams({ view: 'dataset', dataset, version, details: 'trainings' }) : null;

  useEffect(() => { if (visible) (run ? document.getElementById('train-card-title') : heading.current)?.focus(); }, [visible, !!run]);

  const refresh = () => setAttempt((value) => value + 1);
  return <>
    <Link className="prep-back" to={source ? `/fine-tuning?${source}` : '/fine-tuning'}>← {source ? `${run ? trainedOn(run) : 'Dataset'} · training runs` : 'Dashboard'}</Link>
    {run ? <>
      {error && <p className="prep-warning" role="status">Could not refresh this run: {error.text} {error.missing ? 'Showing the last loaded status; automatic refresh has stopped.' : 'Retrying automatically.'} <button className="prep-inline-link" type="button" onClick={refresh}>{error.missing ? 'Retry' : 'Retry again'}</button></p>}
      <TrainingRunView key={runKey(run)} run={run} visible={visible} onRefresh={refresh} />
    </> : error?.missing ? <section className="fine-panel"><h2 ref={heading} tabIndex={-1}>Training run not found</h2><p>This training run does not exist or is no longer available.</p><Link className="btn btn-secondary" to="/fine-tuning">Back to the dashboard</Link></section>
      : error ? <div className="fine-load-error" role="alert">Could not load this training run: {error.text} Retrying automatically. <button className="prep-inline-link" type="button" onClick={refresh}>Retry again</button></div>
        : <p className="prep-copy" role="status">Loading training run…</p>}
  </>;
}

function TrainingRunView({ run, visible, onRefresh }: { run: Run; visible: boolean; onRefresh: () => void }) {
  const now = useNow(active(run) && visible);
  const stage = run.stages.find((item) => item.name === 'training') ?? run.stages.at(-1);
  const steps = stage?.steps ?? [];
  const outcome = result(run);
  const progress = liveProgress(run);
  const percent = progress ? Math.min(100, Math.floor(progress.completed / progress.total * 100)) : null;
  const index = Math.max(0, trainingSteps.indexOf(run.step ?? '')) + 1;
  const settings = run.training_settings;
  const [detailTab, setDetailTab] = useState('');
  const [busy, setBusy] = useState('');
  const [notice, setNotice] = useState('');
  const [actionError, setActionError] = useState<{ revision: number; message: string } | null>(null);
  const [requestedRevision, setRequestedRevision] = useState(0);
  const paused = runStopState(run) === 'stopped';
  const pausing = runStopState(run) === 'stopping' || busy === 'pause' || (!paused && requestedRevision > run.control_revision);
  const disabled = !!busy || requestedRevision > run.control_revision || pausing;
  useEffect(() => { setNotice(''); }, [run.status, run.control_revision]);

  async function control(action: 'pause' | 'resume') {
    if (disabled) return;
    if (action === 'pause' && !window.confirm('Stop this training run? Progress will be saved, and you can resume it later.')) return;
    const key = `${runKey(run)}:${action}:${run.control_revision}`;
    const id = trainingControlIDs.get(key) ?? `control-${crypto.randomUUID()}`;
    trainingControlIDs.set(key, id);
    setBusy(action);
    setActionError(null);
    try {
      const receipt = await api.controlTraining(run.workflow_id, run.run_id, action, { request_id: id, expected_revision: run.control_revision });
      trainingControlIDs.delete(key);
      setRequestedRevision(receipt.revision);
      setNotice(action === 'pause' ? 'Stop requested. Waiting for the worker to save its progress.' : 'Resume requested. Waiting for the worker.');
    } catch (err) {
      if (err instanceof ApiError && (err.status === 400 || err.status === 409)) trainingControlIDs.delete(key);
      const message = err instanceof ApiError && err.status === 409 ? 'The run changed. Refreshing its status before you try again.'
        : err instanceof ApiError && err.status < 500 ? requestMessage(err, 'The request was rejected.')
          : `Could not confirm the ${action === 'pause' ? 'stop' : 'resume'} request. Checking training status…`;
      setActionError({ revision: run.control_revision, message });
    } finally {
      setBusy('');
      onRefresh();
    }
  }

  const previousStatus = useRef(run.status);
  useEffect(() => {
    if (previousStatus.current !== run.status && (run.status === 'failed' || notAccepted(run))) setDetailTab('issues');
    previousStatus.current = run.status;
  }, [run.status, run.evaluation_result]);
  const issues = runIssues(run);
  const evaluation = useEvaluation(run);
  const stepState = (name: string): StepState => {
    const status = steps.find((item) => item.name === name)?.status;
    if (status === 'completed' || status === 'failed') return status;
    if (name !== run.step) return 'pending';
    return run.status === 'stopped' ? 'stopped' : paused ? 'paused' : pausing ? 'pausing' : run.status === 'running' ? 'running' : 'pending';
  };
  const chips = <ol className="step-chips" aria-label="Steps">{trainingSteps.map((name) => {
    const state = stepState(name);
    return <li key={name} className={`step-chip step-chip-${state === 'pausing' ? 'running' : state}`} aria-current={state === 'running' || state === 'paused' || state === 'pausing' ? 'step' : undefined}><span aria-hidden="true">{stepGlyphs[state]}</span>{trainingStepLabels[name]}<span className="prep-sr-only">: {stepStateLabels[state].toLowerCase()}</span></li>;
  })}</ol>;

  let card: ReactNode;
  if (outcome) {
    const titles: Record<Result, string> = { accepted: 'The adapter beat the base model', not_compared: 'The adapter is trained', needs_improvement: 'The adapter did not meet the acceptance requirements' };
    const copies: Record<Result, string> = {
      accepted: 'It answered at least 70% of the evaluation questions correctly, more than the base model.',
      not_compared: 'This dataset had no evaluation questions, so the adapter was not compared with the base model.',
      needs_improvement: 'Training finished. The failure log shows which acceptance checks were not met.',
    };
    card = <section className={`fine-panel done-card train-done train-done-${outcome}`} aria-labelledby="train-card-title">
      <div className="done-top"><span className="dash-done-mark" aria-hidden="true">{results[outcome].glyph}</span><div>
        <span className="fine-eyebrow">{outcome === 'needs_improvement' ? 'Not accepted' : results[outcome].label}</span>
        <h3 id="train-card-title" tabIndex={-1}>{titles[outcome]}</h3>
        <p className="prep-copy">{copies[outcome]}</p>
      </div></div>
      <dl className="done-inline-stats">
        <div><dt>Trained on</dt><dd>{run.training_dataset_version ? `v${run.training_dataset_version}` : '—'}<small>{trainedOn(run)}</small></dd></div>
        <div><dt>Took</dt><dd>{span(run.started_at, run.closed_at)}<small>finished {date(run.closed_at)}</small></dd></div>
        <div><dt>Epochs</dt><dd>{settings ? `Up to ${settings.maximum_epochs}` : '—'}<small>best epoch kept</small></dd></div>
        <div><dt>Base model</dt><dd>Gemma 3 1B<small>Q8_0</small></dd></div>
      </dl>
      {run.adapter_available && <UseAdapter key={runKey(run)} run={run} />}
    </section>;
  } else if (!active(run)) {
    const failed = run.status === 'failed';
    const step = failedStep(run)?.name ?? run.step;
    card = <section className={`fine-panel live-hero live-hero-${run.status}`} aria-labelledby="train-card-title">
      <div className="live-gauge">
        <div className="live-ring live-ring-idle" aria-hidden="true"><span className="ring-text">{failed ? '×' : '■'}</span></div>
      </div>
      <div className="live-main">
        <span className="fine-eyebrow">{failed ? 'Failed' : 'Cancelled'} · step {Math.max(0, trainingSteps.indexOf(step ?? '')) + 1} of {trainingSteps.length}</span>
        <h3 id="train-card-title" tabIndex={-1}>{trainingStepLabels[step ?? ''] ?? 'Training'}</h3>
        <p className="prep-copy">{failed ? failureText(run) || 'An unexpected error stopped this run. See Issues for the available troubleshooting details.' : 'This training was cancelled and cannot be resumed.'} No adapter was saved; the dataset is unchanged.</p>
      </div>
      <div className="live-steps">{chips}</div>
      <div className="live-foot"><p>{[`Ran for ${span(run.started_at, run.closed_at)}`, `${trainedOn(run)}${run.training_dataset_version ? ` v${run.training_dataset_version}` : ''}`, baseModelName].join(' · ')}</p></div>
    </section>;
  } else {
    const queued = run.status === 'queued';
    const spinning = !queued && !paused && !run.state_stale;
    const remainingSeconds = progress?.remaining_seconds;
    const timing = run.status !== 'running' || paused || pausing ? '' : remainingSeconds ? `About ${timeLeft(remainingSeconds * 1000)} left` : progress && progress.completed >= progress.total ? 'Finishing up…' : 'Estimating time left…';
    card = <section className={`fine-panel live-hero live-hero-${paused ? 'paused' : pausing ? 'pausing' : queued ? 'queued' : 'running'}`} aria-labelledby="train-card-title">
      <div className="live-gauge">
        <div className={`live-ring${spinning ? ' live-ring-spin' : percent === null ? ' live-ring-idle' : ''}`} style={{ '--pct': percent ?? 0 } as React.CSSProperties} aria-hidden="true">
          {percent !== null ? <><span className="ring-num">{percent}%</span><span className="ring-text">of this step</span></> : <span className="ring-text">{paused ? 'Stopped' : pausing ? 'Stopping…' : queued ? 'Queued' : 'Working'}</span>}
        </div>
        {timing && <p className="live-time">{timing}</p>}
      </div>
      <div className="live-main">
        <span className="fine-eyebrow">{paused ? 'Stopped' : pausing ? 'Stopping…' : queued ? 'Queued' : `Step ${index} of ${trainingSteps.length}`}</span>
        <h3 id="train-card-title" tabIndex={-1}>{queued ? 'Waiting for a worker' : trainingStepLabels[run.step ?? ''] ?? 'Training'}</h3>
        <p className="prep-copy">{paused ? 'Training is stopped. Resume continues from the last saved progress. For older runs that keep their worker in memory, keep the server running; those runs are not restart-safe.' : pausing ? 'The current batch or operation finishes and saves before training stops. Wait for Stopped before resuming.' : queued ? 'Training starts on its own when the earlier training finishes. One training runs at a time; preparations do not hold it up.' : stepCopy[run.step ?? ''] ?? 'This training keeps going while you browse.'}</p>
        {progress && <p className="live-count"><strong>{progress.completed} of {progress.total}</strong> {run.step === 'train' ? 'training steps' : run.step === 'evaluate' ? 'answers · the base model answers every question, then the adapter' : ''}{settings && run.step === 'train' ? ` · up to ${settings.maximum_epochs} ${settings.maximum_epochs === 1 ? 'epoch' : 'epochs'}` : ''}</p>}
        {run.control_stage === 'training' && <div className="prep-actions prep-run-actions">
          <button className={`btn btn-secondary btn-compact prep-run-stop${!paused && !disabled ? ' btn-quiet-danger' : ''}`} type="button" disabled={disabled} title={paused ? 'Resume this run from its saved progress' : 'Stop after saving progress; this run can be resumed'} onClick={() => void control(paused ? 'resume' : 'pause')}>
            {!paused && <span aria-hidden="true">■</span>}
            {pausing ? 'Stopping…' : busy === 'resume' ? 'Sending…' : paused ? 'Resume' : 'Stop'}
          </button>
        </div>}
      </div>
      <div className="live-steps">{chips}</div>
      <div className="live-foot">
        <p>{[queued ? `Queued ${duration(now - Date.parse(run.started_at))} ago` : `Started ${duration(now - Date.parse(run.started_at))} ago`, `${trainedOn(run)}${run.training_dataset_version ? ` v${run.training_dataset_version}` : ''}`, baseModelName].join(' · ')}</p>
      </div>
    </section>;
  }

  // The same details panel as a preparation run: the evaluation first once there is one.
  const tabs: [string, string][] = [
    ...(issues.length ? [['issues', 'Issues'] as [string, string]] : []),
    ...(run.evaluation_available ? [['evaluation', 'Evaluation'] as [string, string]] : []),
    ...(active(run) ? [] : [['steps', 'Step history'] as [string, string]]),
    ['settings', 'Training settings'],
  ];
  const shownTab = tabs.some(([key]) => key === detailTab) ? detailTab : issues.length && (run.status === 'failed' || notAccepted(run)) ? 'issues' : run.evaluation_available && outcome && outcome !== 'not_compared' ? 'evaluation' : active(run) ? 'settings' : 'steps';
  return <div className="prep-detail prep-run-detail">
    {run.state_stale && active(run) && <p className="prep-warning" role="status">Showing the last saved status{run.observed_at ? ` from ${date(run.observed_at)}` : ''}. The training worker is not reporting right now.</p>}
    {active(run) && notice && <p className="prep-warning" role="status">{notice}</p>}
    {active(run) && actionError?.revision === run.control_revision && <p className="fine-error" role="alert">{actionError.message}</p>}
    {card}
    <RunActivity key={runKey(run)} run={run} now={now} />
    <DetailTabs tabs={tabs} shown={shownTab} onSelect={setDetailTab}>
      {shownTab === 'issues' && <RunIssues key={runKey(run)} run={run} issues={issues} evaluation={evaluation} />}
      {shownTab === 'evaluation' && <EvaluationResults evaluation={evaluation} />}
      {shownTab === 'steps' && <ol className="run-timeline">{trainingSteps.map((name, at) => {
        const state = stepState(name);
        const step = steps.find((item) => item.name === name);
        const detail = state === 'completed' ? `Took ${span(step?.started_at, step?.closed_at)}` : state === 'failed' ? `Failed ${date(step?.closed_at ?? run.closed_at)}${step && step.attempt > 1 ? ` after ${step.attempt} attempts` : ''}` : state === 'stopped' ? `Cancelled ${date(run.closed_at)}` : 'Not started';
        return <li key={name} className={`run-step run-step-${state} fine-step-${state === 'stopped' ? 'failed' : state}`}>
          <span className="fine-step-marker" aria-hidden="true">{state === 'pending' ? at + 1 : stepGlyphs[state]}</span>
          <div className="run-step-body"><div className="run-step-title"><strong>{trainingStepLabels[name]}</strong><span className="run-step-state">{stepStateLabels[state]}</span></div><span className="prep-sub">{detail}</span></div>
        </li>;
      })}</ol>}
      {shownTab === 'settings' && <dl className="prep-facts prep-run-facts">{([
        ['Dataset', trainedOn(run)], ['Version', run.training_dataset_version ? `Version ${run.training_dataset_version}` : '—'], ['Base model', settings?.model ?? FINE_TUNING_MODEL_ID],
        ...settingFields.map(([key, label]) => [label, settings ? settings[key] : '—']),
        ['Date created', date(run.started_at)], ['Updated', date(run.updated_at)], ['Run ID', `${run.workflow_id} · ${run.run_id}`],
      ] as [string, string | number][]).map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>}
    </DetailTabs>
  </div>;
}

function EvaluationResults({ evaluation }: { evaluation: ReturnType<typeof useEvaluation> }) {
  const { report, error, retry } = evaluation;
  if (error) return <p className="fine-load-error" role="alert">Could not load evaluation results: {error} <button className="prep-inline-link" type="button" onClick={retry}>Retry</button></p>;
  if (!report) return <p className="prep-copy" role="status">Loading evaluation results…</p>;
  if (report.total === 0) return <p className="prep-copy">This dataset had no evaluation questions, so the adapter was trained without comparing it with the base model. Add documents to the dataset to get evaluation questions for the next training.</p>;
  const added = report.new_total ?? 0;
  const correct = report.new_correct ?? 0;
  return <><dl className="ds-stats">
    <div><dt>Base model correct</dt><dd>{report.base_correct} / {report.total}</dd></div>
    <div><dt>Adapter correct</dt><dd className={report.accepted ? 'ds-ok' : ''}>{report.adapter_correct} / {report.total}</dd></div>
    <div><dt>Result</dt><dd>{report.accepted ? 'Accepted' : 'Needs improvement'}</dd></div>
  </dl>
    {report.compare_version && <p className="prep-copy">Adapter on material from version {report.compare_version}: {report.total > added ? `${report.adapter_correct - correct} of ${report.total - added} correct` : 'not tested'} · New material: {added ? `${correct} of ${added} correct` : 'not tested'}</p>}
    <EvaluationChecks report={report} />
    <div className="run-evaluation-answers"><h3>Evaluation answers</h3><p className="prep-copy">Compare the expected answer with the base model and adapter. Older reports may not include individual pass results.</p>{report.answers.map((answer, index) => <details className="run-evaluation-answer" key={index}>
      <summary>{answer.adapter_passed === undefined ? '' : answer.adapter_passed ? '✓ Passed · ' : '× Did not pass · '}{answer.prompt}</summary>
      <dl><div><dt>Expected answer</dt><dd>{answer.expected}</dd></div><div><dt>Base model</dt><dd>{answer.base_answer || '(Empty answer)'}</dd></div><div><dt>Adapter</dt><dd>{answer.adapter_answer || '(Empty answer)'}</dd></div></dl>
    </details>)}</div></>;
}
