import { useEffect, useMemo, useReducer, useRef, useState } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import { api, ApiError } from '../services/api';
import { activeStatuses, preparationPath, preparationSteps as steps, requestMessage as message, runStopState, sentence, stepLabel, trainingStepLabels, useFineTuningRunner } from '../contexts/FineTuningRunnerContext';
import type { PreparationDataset, PreparationOptions, TrainingPreviewRecord, TrainingRun } from '../types';
import { FieldLabel } from './ParamTooltips';
import { DatasetTrainings, duration, setupPath, useDatasetTrainings } from './TrainingRun';
import { failureText, runIssues, RunIssues } from './RunIssues';
import './PreparationRuns.css';

const goals: [PreparationOptions['goal'], string][] = [['question_answer', 'Question answering'], ['classification', 'Classification'], ['numeric_prediction', 'Numeric prediction'], ['text_generation', 'Text generation']];
const goalLabel = (goal?: string) => goals.find(([key]) => key === goal)?.[1] ?? goal ?? '—';

type Display = 'queued' | 'running' | 'recovering' | 'pausing' | 'paused' | 'review' | 'waiting' | 'completed' | 'needs_improvement' | 'failed' | 'stopped';
const statuses: Record<Display, { label: string; glyph: string }> = {
  queued: { label: 'Queued', glyph: '○' }, running: { label: 'Running', glyph: '●' }, recovering: { label: 'Recovering', glyph: '↻' },
  pausing: { label: 'Stopping…', glyph: '◑' }, paused: { label: 'Stopped', glyph: '‖' }, review: { label: 'Waiting for review', glyph: '◐' },
  waiting: { label: 'Waiting', glyph: '◐' }, failed: { label: 'Failed', glyph: '×' }, stopped: { label: 'Cancelled', glyph: '■' }, completed: { label: 'Completed', glyph: '✓' },
  needs_improvement: { label: 'Not accepted', glyph: '' },
};
const closed = ['completed', 'failed', 'stopped', 'needs_improvement'];
export const active = (run: TrainingRun) => !closed.includes(run.status);
export const reviewable = (run: TrainingRun) => run.status === 'waiting' && run.checkpoint?.name === 'preview-review';
function display(run: TrainingRun): Display {
  if (run.status === 'needs_improvement' || (run.status === 'completed' && run.evaluation_result === 'needs_improvement')) return 'needs_improvement';
  if (run.status === 'completed' || run.status === 'failed' || run.status === 'stopped') return run.status;
  if (runStopState(run)) return runStopState(run) === 'stopping' ? 'pausing' : 'paused';
  if (run.status === 'waiting') return reviewable(run) ? 'review' : 'waiting';
  if (run.status === 'recovering' || run.status === 'running') return run.status;
  return 'queued';
}
export const runKey = (run: TrainingRun) => `${run.workflow_id}/${run.run_id}`;
export const date = (value?: string) => value && !value.startsWith('0001-01-01T') ? new Date(value).toLocaleString([], { month: 'short', day: 'numeric', year: 'numeric', hour: 'numeric', minute: '2-digit' }) : '—';
export function version(run: TrainingRun) {
  if (run.prepared_dataset_version) return `Saved as version ${run.prepared_dataset_version}`;
  if (!run.base_version) return active(run) ? 'Adds a new version' : 'Nothing saved';
  return active(run) ? `Builds on version ${run.base_version}` : `Nothing saved · version ${run.base_version} unchanged`;
}
export const records = (count: number) => `${count} ${count === 1 ? 'record' : 'records'}`;
const examples = (count: number) => `${count} ${count === 1 ? 'example' : 'examples'}`;
export const datasetName = (run: TrainingRun) => run.target_dataset_name ?? run.target_dataset_id ?? 'Preparation run';
export const failedStep = (run: TrainingRun) => run.stages.flatMap((stage) => stage.steps).find((step) => step.status === 'failed');
// Keep the selected tab on the dataset's history entry for browser Back.
export function useDatasetTab() {
  const [params, setParams] = useSearchParams();
  const select = (details: string) => {
    const next = new URLSearchParams(params);
    next.set('details', details);
    setParams(next, { replace: true, preventScrollReset: true });
  };
  return [params.get('details') ?? '', select] as const;
}

// DetailTabs is the tabbed details panel under a run's card; arrow keys move between tabs.
export function DetailTabs({ tabs, shown, onSelect, children }: { tabs: [string, string][]; shown: string; onSelect: (key: string) => void; children: React.ReactNode }) {
  return <section className="fine-panel run-details" aria-label="Run details">
    <div className="run-details-tabs" role="tablist" aria-label="Run details" onKeyDown={(event) => {
      if (event.key !== 'ArrowRight' && event.key !== 'ArrowLeft') return;
      const at = tabs.findIndex(([key]) => key === shown);
      const next = tabs[(at + (event.key === 'ArrowRight' ? 1 : tabs.length - 1)) % tabs.length][0];
      onSelect(next);
      document.getElementById(`run-tab-${next}`)?.focus();
    }}>
      {tabs.map(([key, label]) => <button key={key} id={`run-tab-${key}`} className={`run-details-tab${shown === key ? ' active' : ''}`} role="tab" type="button" aria-selected={shown === key} aria-controls="run-tab-panel" tabIndex={shown === key ? 0 : -1} onClick={() => onSelect(key)}>{label}</button>)}
    </div>
    <div id="run-tab-panel" role="tabpanel" aria-labelledby={`run-tab-${shown}`}>{children}</div>
  </section>;
}

export function Badge({ run }: { run: TrainingRun }) {
  const state = display(run);
  return <span className={`prep-badge prep-badge-${state}`}>{statuses[state].glyph && <span aria-hidden="true">{statuses[state].glyph}</span>}{statuses[state].label}</span>;
}
export function Progress({ run }: { run: TrainingRun }) {
  const progress = run.progress;
  const read = pagesRead(run);
  if (read) return <span className="prep-sub">{read} pages read</span>;
  if (!progress?.total) return null;
  const percent = progressPercent(run);
  return <><span className="prep-sub">{finalChecks(run) ? 'Finalizing records…' : `${progress.completed} of ${progress.total} ${progressUnit(run)}`}</span><div className="prep-track" role="progressbar" aria-label={`${stepLabel(progress.step)} progress`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent}><span style={{ width: `${percent}%` }} /></div></>;
}
export type StepState = 'completed' | 'running' | 'review' | 'pausing' | 'paused' | 'failed' | 'stopped' | 'pending';
export const stepStateLabels: Record<StepState, string> = { completed: 'Done', running: 'Running', review: 'Waiting for you', pausing: 'Stopping…', paused: 'Stopped', failed: 'Failed', stopped: 'Cancelled', pending: 'Not started' };
export const stepGlyphs: Record<StepState, string> = { completed: '✓', running: '●', review: '●', pausing: '◑', paused: '‖', failed: '×', stopped: '■', pending: '○' };
const clock = (value?: string) => value ? new Date(value).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' }) : '—';
const span = (from?: string, to?: string) => from && to ? duration(Date.parse(to) - Date.parse(from)) : '';
const pages = (start?: number, end?: number) => start ? `${start}–${end}` : 'Entire document';
const publication = (doc?: PreparationDataset['documents'][number]) => doc?.publication_id ?? doc?.id;
// timeline gives each preparation step its state from the run's step records and current position.
function timeline(run: TrainingRun, state: Display) {
  const done = (name: string) => run.stages[0]?.steps.find((item) => item.name === name)?.status === 'completed';
  // A closed run's step can be one it already finished; it stopped at the next unfinished one.
  const from = Math.max(0, steps.findIndex(([name]) => name === run.step));
  const at = state === 'failed' || state === 'stopped' ? steps.slice(from).find(([name]) => !done(name))?.[0] ?? run.step : run.step;
  return steps.map(([name, label]) => {
    const step = run.stages[0]?.steps.find((item) => item.name === name);
    const current = at === name && state !== 'queued';
    let stepState: StepState = 'pending';
    if (step?.status === 'completed') stepState = 'completed';
    else if (step?.status === 'failed' || (current && state === 'failed')) stepState = 'failed';
    else if (current && state === 'stopped') stepState = 'stopped';
    else if (current && active(run)) stepState = state === 'review' ? 'review' : state === 'paused' || state === 'pausing' ? state : 'running';
    return { name, label, state: stepState, step };
  });
}
function stepDetail(run: TrainingRun, item: ReturnType<typeof timeline>[number]) {
  const step = item.step;
  switch (item.state) {
    case 'completed': return step?.closed_at ? `Finished ${clock(step.closed_at)}${step.started_at ? ` · took ${span(step.started_at, step.closed_at)}` : ''}` : 'Done';
    case 'failed': return `Failed at ${clock(step?.closed_at ?? run.closed_at)}${step && step.attempt > 1 ? ` after ${step.attempt} attempts` : ''}`;
    case 'stopped': return `Cancelled at ${clock(run.closed_at)}`;
    case 'pending': return 'Not started';
  }
  return step?.started_at ? `Started ${clock(step.started_at)}` : 'Started';
}
// useNow ticks every second while a run is in progress so its timers stay current.
export function useNow(ticking: boolean) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!ticking) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [ticking]);
  return now;
}
const stepCopy: Record<string, string> = {
  extract: 'Moxie is reading the uploaded text.',
  preview: 'Moxie is generating records and checking them against the source.',
  generate: 'The model is writing records from the extracted text. Leaving this screen never stops it.',
  verify: 'Each record is being checked against its source. Records that fail are dropped.',
};
function finalChecks(run: TrainingRun) {
  const progress = run.progress;
  return progress?.step === 'generate' && (progress.message === 'Generating evaluation questions' || progress.message === 'Evaluation generation complete');
}
function progressUnit(run: TrainingRun) {
  const progress = run.progress;
  if (progress?.step === 'extract' && progress.message === 'Reading source document' && progress.total) return 'documents read';
  if (progress?.step === 'generate') {
    if ((run.settings?.max_questions && progress.total === run.settings.max_questions) || progress.message === 'Generating additional records to reach the requested count' || progress.message === 'Generating additional training records to reach the requested count') return 'records';
  }
  return ({ extract: 'pages read', preview: 'preview records', generate: 'sections', verify: 'records checked', train: 'training steps', evaluate: 'answers' } as Record<string, string>)[progress?.step ?? ''] ?? '';
}

// Generation reserves half for training records and half for evaluation. Keep
// the backend's phase counts unchanged for the counter and timing estimates.
function progressPercent(run: TrainingRun) {
  const progress = run.progress;
  if (!progress?.total) return 0;
  const fraction = Math.max(0, Math.min(1, progress.completed / progress.total));
  if (progress.step !== 'generate') return Math.floor(fraction * 100);
  if (progress.message === 'Evaluation generation complete') return 100;
  return finalChecks(run) ? 50 + Math.floor(fraction * 50) : Math.floor(fraction * 50);
}

// RunActivity records only updates observed on this screen, not a durable log.
export function RunActivity({ run, now }: { run: TrainingRun; now: number }) {
  const progress = run.progress?.stage === run.stage && run.progress?.step === run.step ? run.progress : undefined;
  const label = (run.stage ?? (run.preparation_only ? 'preparation' : 'training')) === 'training' ? trainingStepLabels[run.step ?? ''] ?? 'Training' : stepLabel(run.step);
  const checking = progress && finalChecks(run);
  const text = run.status === 'running' && !runStopState(run) ? checking ? 'Finalizing records…' : progress?.message || stepCopy[run.step ?? ''] || 'Waiting for the next work update.'
    : statuses[display(run)].label;
  const units = progressUnit(run) || 'work units completed';
  const counts = progress && !checking && (progress.completed > 0 || progress.total > 0) && progress.message !== 'Source extraction complete' ? `${progress.completed}${progress.total > 0 ? ` of ${progress.total}` : ''} ${units}` : '';
  const activity = `${run.state_stale ? 'Last known: ' : ''}${label}: ${text}${counts ? ` · ${counts}` : ''}`;
  const [entries, setEntries] = useState<{ id: number; text: string; time: string }[]>([]);
  const observedRun = useRef<TrainingRun | null>(null);
  useEffect(() => {
    if (observedRun.current === run) return;
    observedRun.current = run;
    // Each fetched snapshot is a status check, even when no more work finished.
    const time = new Date().toISOString();
    setEntries((current) => [{ id: (current[0]?.id ?? 0) + 1, text: activity, time }, ...current.slice(0, 29)]);
  }, [run, activity]);
  const stage = run.stages.find((item) => item.name === run.stage);
  const step = stage?.steps.find((item) => item.name === run.step);
  const heartbeat = step?.last_heartbeat_at;
  const age = (value: string) => timeLeft(Math.max(0, now - Date.parse(value)));
  return <section className="fine-panel run-activity" aria-label="Run activity">
    <h3>Activity</h3>
    <p className="prep-copy">{active(run) ? 'Successful status checks appear here, even when the count is unchanged.' : 'This run has ended.'} Recent updates observed on this screen; not a complete log.</p>
    {active(run) && <p className="run-activity-health">{heartbeat ? `Worker heartbeat ${age(heartbeat)} ago.` : 'No worker heartbeat reported yet.'} {progress?.updated_at ? `Last work update ${age(progress.updated_at)} ago.` : 'No work-update timestamp available.'} A heartbeat reports worker liveness, not completed work.</p>}
    <ol className="run-activity-list" role="log" aria-label="Observed run activity" aria-live="polite" aria-relevant="additions">
      {entries.map((entry) => <li key={entry.id}><time dateTime={entry.time} title={entry.time}>{new Date(entry.time).toLocaleTimeString()}</time><span>{entry.text}</span></li>)}
    </ol>
  </section>;
}

// pagesRead is how many pages extraction has read of a whole document, whose page count is not known until the end.
export const pagesRead = (run: TrainingRun) => run.status === 'running' && run.step === 'extract' && run.progress?.step === 'extract' && !run.progress.total ? run.progress.completed : 0;
// timeLeft writes a span with its units, such as "4 min 16 sec" or "1 hr 5 min".
export function timeLeft(milliseconds: number) {
  const total = Math.max(0, Math.ceil(milliseconds / 1000));
  const h = Math.floor(total / 3600), m = Math.floor(total / 60) % 60, s = total % 60;
  return h ? `${h} hr ${m} min` : m ? `${m} min ${s} sec` : `${s} sec`;
}
// Retries reuse their request IDs, and unsent review edits follow the run.
const controlIDs = new Map<string, string>();
const reviewIDs = new Map<string, string>();
const reviewDrafts = new Map<string, TrainingPreviewRecord[]>();

export const runMeta = (run: TrainingRun) => `${run.source_document ?? 'Source document'} · created ${date(run.started_at)}`;

// Count only time since the worker's last processing snapshot.
export function processingTime(run: TrainingRun, now: number) {
  const p = run.processing;
  if (!p || !active(run)) return '';
  const start = run.status === 'running' && !run.state_stale && p.active_since ? Date.parse(p.active_since) : NaN;
  const elapsed = Number.isFinite(start) ? Math.max(0, now - start) : 0;
  return `${timeLeft(p.expired ? 0 : (p.limit_seconds - p.used_seconds) * 1000 - elapsed)} processing time left`;
}

export function processingPace(processing: NonNullable<TrainingRun['processing']>, goal: number) {
  const { verified_records: verified, used_seconds, evaluation_seconds } = processing;
  const trainingSeconds = used_seconds - evaluation_seconds;
  if (verified < 20 || trainingSeconds <= 0) return null;
  return {
    perHour: Math.max(1, Math.round(verified * 3600 / trainingSeconds)),
    toGoal: goal > verified ? `${Math.ceil((goal - verified) * trainingSeconds / verified / 60)} min` : null,
  };
}

function GenerateMore({ dataset, doc }: { dataset: PreparationDataset; doc: { id: string; name: string } }) {
  const [params] = useSearchParams();
  const destination = new URLSearchParams({ view: 'prepare', dataset: dataset.id, document: doc.id, baseVersion: String(dataset.version) });
  if (params.get('preparation') && params.get('run')) {
    destination.set('fromPreparation', params.get('preparation')!);
    destination.set('fromRun', params.get('run')!);
  } else {
    destination.set('fromVersion', String(dataset.version));
  }
  return <Link className="btn btn-secondary btn-compact" to={`/fine-tuning?${destination}`} aria-label={`Generate more records from ${doc.name}`}>Generate more</Link>;
}

export function AddDocuments({ datasetID, running = false, inline = false }: { datasetID: string; running?: boolean; inline?: boolean }) {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const dialog = useRef<HTMLDialogElement>(null);
  const [checking, setChecking] = useState(false);
  const [error, setError] = useState('');
  const pending = useRef<AbortController | null>(null);
  useEffect(() => () => pending.current?.abort(), [datasetID]);

  const source = useRef({ preparation: params.get('preparation'), run: params.get('run') });
  function open() {
    const destination = new URLSearchParams({ view: 'prepare', dataset: datasetID });
    const { preparation, run } = source.current;
    if (params.get('view') === 'dataset') {
      destination.set('fromVersion', params.get('version') ?? '');
    } else if (preparation && run) {
      destination.set('fromPreparation', preparation);
      destination.set('fromRun', run);
    }
    navigate(`/fine-tuning?${destination}`);
  }

  function cancel() {
    dialog.current?.close();
    const { preparation, run } = source.current;
    if (inline && preparation && run) navigate(`/fine-tuning?${new URLSearchParams({ preparation, run, details: 'dataset' })}`);
  }

  async function checkActivity() {
    if (running) {
      dialog.current?.showModal();
      return;
    }
    // An earlier version can be open while another run uses this dataset.
    const controller = new AbortController();
    pending.current = controller;
    setChecking(true);
    setError('');
    try {
      // Training setup can also be opened without a link to its preparation.
      if (params.get('view') !== 'dataset' && (!source.current.preparation || !source.current.run)) {
        const page = await api.trainingRuns('', controller.signal, '', { mode: 'preparation', targetDatasetID: datasetID, pageSize: 1 });
        if (controller.signal.aborted) return;
        const latest = page.runs?.[0];
        if (latest) source.current = { preparation: latest.workflow_id, run: latest.run_id };
      }
      let token = '';
      do {
        const page = await api.trainingRuns(token, controller.signal, '', { targetDatasetID: datasetID, statuses: activeStatuses });
        if (controller.signal.aborted) return;
        if (page.runs?.length) {
          dialog.current?.showModal();
          return;
        }
        token = page.next_page_token ?? '';
      } while (token);
      open();
    } catch (err) {
      if (!controller.signal.aborted) setError(message(err, 'Could not check active runs.'));
    } finally {
      if (!controller.signal.aborted) setChecking(false);
    }
  }

  return <>
    <button type="button" className={inline ? 'fine-readiness-link' : 'btn btn-primary'} disabled={checking} onClick={checkActivity}>{checking ? 'Checking…' : 'Add documents'}</button>
    {error && <span className="prep-field-error" role="alert">Could not check active runs: {error} Try again.</span>}
    <dialog ref={dialog} className="run-delete-dialog document-remove-dialog" aria-label="Add documents during a run?">
      <div className="run-delete-body">
        <h2>Add documents during a run?</h2>
        <p>A run is already in progress. Your new documents will be queued and preparation will begin when a worker becomes available.</p>
        <p>Do you still want to add documents?</p>
        <div className="run-delete-actions">
          <button type="button" className="btn btn-secondary" onClick={cancel}>No</button>
          <button type="button" className="btn btn-primary" onClick={open}>Yes, add documents</button>
        </div>
      </div>
    </dialog>
  </>;
}

// PreparationRunView shows one preparation run with its controls and preview
// review. A finished dataset leads on to training or to adding documents.
export function PreparationRunView({ run: snapshot, visible, onRefresh }: { run: TrainingRun; visible: boolean; onRefresh: () => void }) {
  const [acceptedReview, setAcceptedReview] = useState<{ run: string; checkpoint: string } | null>(null);
  const continuing = acceptedReview?.run === runKey(snapshot) && snapshot.step === 'preview' && active(snapshot)
    && (!snapshot.checkpoint || snapshot.checkpoint.id === acceptedReview.checkpoint);
  // Acceptance confirms the next step, not that the worker has started it.
  // Keep Stop/Resume state intact and defer to the next reported step.
  const run = useMemo<TrainingRun>(() => continuing ? {
    ...snapshot,
    step: 'generate',
    status: snapshot.status === 'waiting' ? 'running' : snapshot.status,
    checkpoint: undefined,
    progress: { stage: snapshot.stage ?? 'preparation', step: 'generate', completed: 0, total: 0, message: 'Review accepted. Waiting for the worker to start generating records.' },
  } : snapshot, [snapshot, continuing]);
  const [notice, setNotice] = useState('');
  const [finishedRunKey, setFinishedRunKey] = useState('');
  const [actionError, setActionError] = useState('');
  const navigate = useNavigate();
  const [busy, setBusy] = useState('');
  const [requestedRevision, setRequestedRevision] = useState(0);
  const [review, setReview] = useState(false);
  const [viewedCheckpoint, setViewedCheckpoint] = useState('');
  const [reviewError, setReviewError] = useState('');
  const [, rerender] = useReducer((count: number) => count + 1, 0);
  const dialog = useRef<HTMLDialogElement>(null);
  const reviewTrigger = useRef<HTMLButtonElement>(null);
  const draft = reviewDrafts.get(runKey(run));
  const setDraft = (next?: TrainingPreviewRecord[]) => {
    if (next) reviewDrafts.set(runKey(run), next);
    else reviewDrafts.delete(runKey(run));
    rerender();
  };
  const reviewOpen = review && !!run.preview;
  useEffect(() => {
    if (reviewOpen && visible) dialog.current?.showModal();
    else dialog.current?.close();
  }, [reviewOpen, visible]);
  const state = display(run);
  // A request notice is replaced by the run's own state once that changes.
  const shownState = useRef(state);
  useEffect(() => {
    if (shownState.current !== state) setNotice('');
    shownState.current = state;
  }, [state]);
  const paused = state === 'paused';
  const expired = run.status === 'paused' && run.processing?.expired;
  const finishing = run.processing?.finish_requested || finishedRunKey === runKey(run);
  const canFinish = state === 'running' && run.step === 'generate' && !run.state_stale && run.processing?.can_finish && !run.processing.expired && !finishing;
  const saving = active(run) && run.stage === 'preparation' && run.progress?.message === 'Saving dataset';
  const stopping = active(run) && (state === 'pausing' || busy === 'pause' || requestedRevision > run.control_revision);
  const ready = state === 'completed' && !!run.prepared_dataset_id && !!run.prepared_dataset_version;
  const settings = run.settings;
  const now = useNow(active(run) && visible);
  // The worker's estimate counts down here between updates, from when it arrived.
  const live = run.status === 'running' && !run.state_stale && run.progress?.step === run.step ? run.progress : undefined;
  const estimate = live && live.completed < live.total ? live.remaining_seconds ?? 0 : 0;
  const [estimateAt, setEstimateAt] = useState(Date.now);
  useEffect(() => setEstimateAt(Date.now()), [estimate]);
  const [detailTab, setDetailTab] = useDatasetTab();
  const previousStatus = useRef(run.status);
  useEffect(() => {
    if (previousStatus.current !== run.status && run.status === 'failed') setDetailTab('issues');
    previousStatus.current = run.status;
  }, [run.status]);
  const [dataset, setDataset] = useState<PreparationDataset | null>(null);
  const [datasetError, setDatasetError] = useState('');
  const [datasetAttempt, setDatasetAttempt] = useState(0);
  const [updatedContents, setUpdatedContents] = useState<PreparationDataset | null>(null);
  const datasetID = run.prepared_dataset_id ?? run.target_dataset_id;
  const datasetVersion = run.prepared_dataset_version ?? run.base_version ?? 0;
  const trainings = useDatasetTrainings(datasetID, visible);
  // The opened run owns the snapshot shown here, not later additions to the dataset.
  useEffect(() => {
    if (!visible || !datasetID) return;
    const controller = new AbortController();
    setDataset(null);
    setDatasetError('');
    api.preparationDataset(datasetID, controller.signal, datasetVersion).then((next) => {
      if (controller.signal.aborted) return;
      if (datasetVersion && next.version !== datasetVersion) { setDatasetError('Could not load this run’s dataset version.'); return; }
      setDataset(next);
    }, (err) => {
      if (!controller.signal.aborted) setDatasetError(message(err, 'Could not load this dataset.'));
    });
    return () => controller.abort();
  }, [visible, datasetID, run.status, datasetVersion, datasetAttempt]);

  useEffect(() => setUpdatedContents(null), [visible, datasetID, run.status, datasetVersion]);

  // Retries of an unanswered request reuse its ID so the server can deduplicate it.
  async function act(name: string, request: () => Promise<unknown>, success: string, ids?: Map<string, string>, key?: string) {
    setBusy(name);
    setActionError('');
    setNotice('');
    try {
      await request();
      if (key) ids?.delete(key);
      setNotice(success);
      return true;
    } catch (err) {
      if (key && err instanceof ApiError && err.status >= 400 && err.status < 500) ids?.delete(key);
      setActionError(err instanceof ApiError && err.status === 409 ? `${sentence(err.message)} The run changed; its latest state is shown.` : message(err, 'The request did not finish. Check the run state before trying again.'));
      return false;
    } finally {
      setBusy('');
      onRefresh();
    }
  }
  function recover(action: 'retry' | 'skip') {
    if (busy || (action === 'skip' && !window.confirm(`Continue without ${run.failed_document}? Only the remaining documents will be prepared.`))) return;
    return act(action, async () => {
      const next = await api.recoverExtraction(run, action);
      navigate(preparationPath(next));
    }, '');
  }
  async function finishPreparation() {
    if (!canFinish || busy || stopping || !window.confirm('Finish preparation after this batch? Moxie will check and save the records. Training starts separately.')) return;
    if (await act('finish', () => api.finishPreparation(run), '')) setFinishedRunKey(runKey(run));
  }
  function control(target: TrainingRun, action: 'pause' | 'resume') {
    if (busy || stopping || saving || !active(target)) return;
    if (action === 'pause' && !window.confirm('Stop this preparation run? Progress will be saved, and you can resume it later.')) return;
    const key = `${runKey(target)}:${action}:${target.control_revision}`;
    const id = controlIDs.get(key) ?? `control-${crypto.randomUUID()}`;
    controlIDs.set(key, id);
    const body = { request_id: id, expected_revision: target.control_revision };
    return act(action, async () => {
      const receipt = await (action === 'pause' ? api.pausePreparation(target.workflow_id, target.run_id, body) : api.continuePreparation(target.workflow_id, target.run_id, body));
      setRequestedRevision(receipt.revision);
    }, action === 'pause' ? 'Stop requested. Waiting for the worker to save its progress.' : 'Resume requested. The run resumes from its saved progress.', controlIDs, key);
  }
  const reviewRecords = draft ?? run.preview?.records ?? [];
  const fieldLabel = (field: 'prompt' | 'target') => settings?.goal === 'question_answer' || !settings ? field === 'prompt' ? 'Question' : 'Answer' : field === 'prompt' ? 'Input' : 'Expected output';
  const validReview = reviewRecords.length > 0 && reviewRecords.every((record) => record.prompt.trim() && record.target.trim());
  function closeReview() {
    setReview(false);
    setReviewError('');
    dialog.current?.close();
    (reviewTrigger.current ?? document.getElementById('prep-view-preview'))?.focus();
  }
  async function acceptReview() {
    if (!run.checkpoint || !validReview || busy) return;
    const checkpoint = run.checkpoint.id;
    const id = reviewIDs.get(checkpoint) ?? `review-${crypto.randomUUID()}`;
    reviewIDs.set(checkpoint, id);
    setBusy('review');
    setReviewError('');
    try {
      const review = reviewRecords.length <= 5 ? { records: reviewRecords } : {
        count: reviewRecords.length,
        edits: reviewRecords.flatMap(({ prompt, target }, index) => {
          const original = run.preview?.records[index];
          return original?.prompt === prompt && original.target === target ? [] : [{ position: index + 1, prompt, target }];
        }),
      };
      if (new TextEncoder().encode(JSON.stringify(review)).length > 65536) {
        setReviewError('The edits are too large to send. Shorten your changes and try again.');
        return;
      }
      await api.continueTrainingPreview(run.workflow_id, run.run_id, { checkpoint_id: checkpoint, submission_id: id, ...review });
      setAcceptedReview({ run: runKey(run), checkpoint });
      setDraft(undefined);
      closeReview();
      setNotice(paused || stopping ? 'Review accepted. Use Resume to continue preparation once the run is stopped.' : 'Review accepted. Preparation continues; training does not start.');
    } catch (err) {
      if (err instanceof ApiError && err.status >= 400 && err.status < 500) reviewIDs.delete(checkpoint);
      setReviewError(message(err, 'The review was not confirmed. Try again; a repeated send is recognized.'));
    } finally {
      setBusy('');
      onRefresh();
    }
  }

  const tl = timeline(run, state);
  const stoppedAt = tl.find((item) => item.state === 'failed' || item.state === 'stopped')?.name;
  const index = Math.max(0, steps.findIndex(([name]) => name === (stoppedAt ?? run.step))) + 1;
  const checking = run.step === 'generate' && finalChecks(run);
  const finishingBatch = finishing && run.step === 'generate' && !checking;
  const stepProgress = state === 'running' && !finishingBatch && run.progress?.total && run.progress.step === run.step ? run.progress : undefined;
  const percent = stepProgress ? progressPercent(run) : null;
  const spinning = !run.state_stale && (state === 'running' || state === 'recovering');
  const finishedRun = state === 'failed' || state === 'stopped';
  const left = estimate ? estimate * 1000 - Math.max(0, now - estimateAt) : 0;
  const read = state === 'running' ? pagesRead(run) : 0;
  const sample = run.preview?.records.length === 20 ? run.preview.processing_seconds ?? 0 : 0;
  const goal = finishing ? 0 : settings?.max_questions ?? 0;
  const pace = run.processing && active(run) && !checking && !finishing && !saving ? processingPace(run.processing, goal) : null;
  const awaitingPace = state === 'running' && run.step === 'preview' && run.processing && run.processing.verified_records < 20 && (!goal || goal >= 20);
  const showPace = sample > 0 && (state === 'review' || (state === 'running' && run.step === 'generate' && !saving));
  const timing = run.processing ? processingTime(run, now)
    : state !== 'running' || showPace || saving ? ''
    : run.step === 'preview' ? (settings?.preview_records === 20 ? 'Estimate after 20 verified records' : '')
    : read ? `${read} pages read` : left > 0 ? `About ${timeLeft(left)} left in this step`
    : estimate || (stepProgress && stepProgress.completed >= stepProgress.total) ? 'Finishing up…' : 'Estimating time left…';
  const sincePhrase = (value?: string) => value ? duration(now - Date.parse(value)) : '—';
  const eyebrow = state === 'queued' ? 'Queued' : state === 'failed' ? `Failed · step ${index} of 4` : state === 'stopped' ? `Cancelled · step ${index} of 4`
    : state === 'review' ? `Step ${index} of 4 · waiting for you` : state === 'paused' ? `Stopped · step ${index} of 4` : state === 'pausing' ? `Stopping… · step ${index} of 4` : `Step ${index} of 4`;
  const title = saving ? 'Saving…' : state === 'queued' ? 'Waiting for a worker' : state === 'review' || (state === 'paused' && reviewable(run)) ? 'Review the preview' : state === 'waiting' ? 'Waiting' : stepLabel(stoppedAt ?? run.step);
  const copy = saving ? 'The prepared records are being saved together as a new dataset version.' : state === 'queued' ? 'The run starts on its own when a preparation worker is free.'
    : state === 'review' ? 'Check the examples and make any edits, then accept to continue.'
    : expired ? 'Processing time ran out. Add time to resume from saved progress.'
    : state === 'paused' ? reviewable(run) ? 'Saved progress is kept. You can still review the preview; after you accept it, the run stays stopped until you select Resume.' : 'Saved progress is kept. Resume picks up where it stopped.'
    : state === 'pausing' ? 'The current unit of work finishes and saves before the run stops. Wait for Stopped before resuming.'
    : state === 'running' && finishingBatch ? 'Finishing the current batch.'
    : state === 'running' && checking ? 'Finalizing records…'
    : continuing ? 'Review accepted. Waiting for the worker to start generating records.'
    : state === 'recovering' ? 'The worker was lost. The run resumes from its saved progress.'
    : state === 'failed' ? `${failureText(run)} See issues for details.`
    : state === 'stopped' ? 'This run was permanently cancelled and cannot be resumed.'
    : state === 'waiting' ? 'The run is waiting at a checkpoint.' : stepCopy[run.step ?? ''] ?? 'This run keeps going while you browse. Leaving this screen never stops it.';
  const ring = state === 'review' ? 'Your turn' : state === 'queued' ? 'Queued' : state === 'paused' ? 'Stopped' : state === 'pausing' ? 'Stopping…' : state === 'recovering' ? 'Recovering' : state === 'failed' ? '×' : state === 'stopped' ? '■' : 'Working';
  const nextVersion = run.prepared_dataset_version
    ? `Saved as version ${run.prepared_dataset_version}`
    : !run.base_version ? 'Will create version 1'
    : !dataset ? 'Will save this dataset'
    : dataset.initial_version ? 'Will create version 1'
    : `Will add version ${run.base_version + 1}`;
  const facts = active(run)
    ? [state === 'queued' ? `Queued ${sincePhrase(run.started_at)} ago` : `Started ${sincePhrase(run.started_at)} ago`, nextVersion, 'Records are saved after the last step']
    : [`Elapsed ${span(run.started_at, run.closed_at) || '—'} (including waiting and pauses)`, run.base_version ? `Version ${run.base_version} unchanged` : 'No version created', 'No records saved'];

  const grouped = (run.source_count ?? 1) > 1;
  const added = run.added_records ?? dataset?.documents.reduce((sum, doc) => publication(doc) === run.run_id ? sum + doc.record_count : sum, 0);
  const contents = updatedContents ?? dataset;
  const pending = pendingDocuments(run);
  const documentCount = (contents?.documents.length ?? 0) + pending.length;
  const issues = runIssues(run);
  const openIssues = () => { setDetailTab('issues'); document.getElementById('run-tab-issues')?.focus(); };
  const tabs: [string, string][] = [
    ...(issues.length ? [['issues', 'Issues'] as [string, string]] : []),
    ['dataset', dataset ? `Dataset (${documentCount} ${documentCount === 1 ? 'document' : 'documents'})` : 'Dataset'],
    ...(active(run) ? [] : [['steps', 'Step history'] as [string, string]]),
    ['setup', 'Details'],
    ...(datasetID ? [['trainings', `Training runs${trainings.runs.length ? ` (${trainings.runs.length})` : ''}`] as [string, string]] : []),
  ];
  const shownTab = tabs.some(([key]) => key === detailTab) ? detailTab : state === 'failed' ? 'issues' : finishedRun ? 'steps' : 'dataset';
  const reviewed = !!viewedCheckpoint && viewedCheckpoint === run.checkpoint?.id;
  const highlightReview = state === 'review' && !reviewOpen && !busy;
  const addDocuments = datasetID && <AddDocuments datasetID={datasetID} running={active(run)} />;
  const canRecover = state === 'failed' && !!run.failed_source && !!run.failed_document;
  const trainable = finishedRun && !canRecover && !!dataset?.version && dataset.training_ready;
  // The run's own flag was saved when it finished; the dataset reports the current rule for the same version.
  const versionReady = dataset && dataset.version === run.prepared_dataset_version ? dataset.training_ready : run.training_ready;
  const recordsNeeded = Math.max(0, 20 - run.dataset_record_count);
  // Training stays with the opened run's snapshot.
  const trainVersion = datasetVersion;
  const trainPath = datasetID && trainVersion ? setupPath(datasetID, trainVersion, { preparation: run.workflow_id, run: run.run_id, details: shownTab }) : '/fine-tuning';
  const trainingAction = (ready ? versionReady : trainable) && !trainings.loading && !trainings.error && !trainings.runs.some(active)
    ? <Link className="btn btn-primary run-train" to={trainPath}>{trainings.runs.length ? 'Retrain' : 'Start training'}</Link>
    : null;

  return <>
    <div className="prep-detail prep-run-detail">
      {notice && <p className="prep-notice" role="status">{notice}</p>}
      {actionError && <p className="prep-field-error prep-action-error" role="alert">{actionError}</p>}
      {run.state_stale && active(run) && <p className="prep-warning" role="status">Showing the last saved status{run.observed_at ? ` from ${date(run.observed_at)}` : ''}. The preparation worker is not reporting right now. Stop and Resume requests are kept and take effect when it reconnects.</p>}
      {state === 'completed' ? <section className="fine-panel done-card" aria-labelledby="run-card-title">
        <div className="prep-done-header">
          <div className="done-top"><span className="dash-done-mark" aria-hidden="true">✓</span><div>
            <h3 id="run-card-title" tabIndex={-1}>Dataset</h3>
            <p className="prep-dataset-version">{ready ? `${datasetName(run)} version ${run.prepared_dataset_version}` : 'Finished without a saved version'}</p>
            <p className="prep-copy">Finished {date(run.closed_at)}{run.closed_at ? ` · elapsed ${span(run.started_at, run.closed_at)} (including waiting and pauses)` : ''} · earlier versions are unchanged.</p>
            {issues.length > 0 && <button className="prep-inline-link run-issues-link" type="button" onClick={openIssues}>View issues</button>}
          </div></div>
          {ready && !versionReady && recordsNeeded > 0 && addDocuments ? addDocuments : trainingAction ?? <span className="fine-eyebrow">Completed</span>}
        </div>
        {ready && <dl className="done-inline-stats">
          <div><dt>Records in version</dt><dd>{run.dataset_record_count}<small>{added ? `${added} added by this run` : 'across all documents'}</small></dd></div>
          <div><dt>Skipped as duplicates</dt><dd>{run.skipped_records ?? 0}<small>already in the dataset</small></dd></div>
          <div><dt>Version</dt><dd>{run.prepared_dataset_version}<small>{run.base_version && run.base_version !== run.prepared_dataset_version ? `was ${run.base_version}` : 'new dataset'}</small></dd></div>
          <div><dt>Ready to train</dt><dd>{versionReady ? 'Yes' : 'Not yet'}<small>{recordsNeeded > 0 ? `${recordsNeeded} more needed` : 'Minimum met'}</small></dd></div>
        </dl>}
      </section> : <section className={`fine-panel live-hero live-hero-${state}`} aria-labelledby="run-card-title">
        <div className="live-gauge">
          <div className={`live-ring${spinning ? ' live-ring-spin' : percent === null ? ' live-ring-idle' : ''}`} style={{ '--pct': percent ?? 0 } as React.CSSProperties} aria-hidden="true">
            {percent !== null ? <><span className="ring-num">{percent}%</span><span className="ring-text">of this step</span></> : <span className="ring-text">{ring}</span>}
          </div>
          {timing && <p className="live-time">{timing}</p>}
        </div>
        <div className="live-main">
          <span className="fine-eyebrow">{eyebrow}</span>
          <h3 id="run-card-title" tabIndex={-1}>{title}</h3>
          <p className="prep-copy">{copy}</p>
          {run.processing && active(run) && <p className="live-count">Records: <strong>{run.processing.verified_records}{goal > 0 && ` of ${goal}`}</strong></p>}
          {awaitingPace && <p className="prep-copy">Estimate available after 20 verified records.</p>}
          {pace && <p className="prep-copy">About {pace.perHour} records/hour{pace.toGoal && ` · ${pace.toGoal} to goal`}</p>}
          {!run.processing && showPace && <p className="prep-copy">
            First 20 verified in {timeLeft(sample * 1000)}. About {Math.max(1, Math.round(20 * 3600 / sample))} records/hour{goal > 20 ? `, or ${timeLeft(sample * 1000 * goal / 20)} for ${goal} records` : ''}.
          </p>}
          {canRecover && <p className="prep-copy"><strong>Document {run.failed_source} of {run.source_count}: {run.failed_document}</strong></p>}
          {state !== 'failed' && issues.length > 0 && <button className="prep-inline-link run-issues-link" type="button" onClick={openIssues}>View issues</button>}
          {trainable && <p className="prep-copy"><strong>{dataset.name} version {dataset.version} has {records(dataset.record_count)} and can still be used for training.</strong></p>}
          {stepProgress && !checking && (!run.processing || run.step === 'extract') && <p className="live-count"><strong>{stepProgress.completed} of {stepProgress.total}</strong> {progressUnit(run)}</p>}
          {reviewable(run) && draft && <p className="prep-copy">You have unsent edits.</p>}
          {(active(run) || canRecover) && <div role="group" aria-label="Preparation actions" className="prep-actions prep-run-actions">
            {canRecover ? <>
              <button className="btn btn-primary prep-review-pending" disabled={!!busy} onClick={() => void recover('retry')}>{busy === 'retry' ? 'Retrying…' : 'Retry'}</button>
              {(run.source_count ?? 0) > 1 && run.failure_reason !== 'preparation-extractor-unavailable' && <button className="btn btn-primary" disabled={!!busy} onClick={() => void recover('skip')}>{busy === 'skip' ? 'Continuing…' : 'Continue without this document'}</button>}
            </> : reviewable(run) ? <>
              <button ref={reviewTrigger} className={`btn btn-primary${highlightReview && !reviewed ? ' prep-review-pending' : ''}`} disabled={!run.preview} onClick={() => { setViewedCheckpoint(run.checkpoint?.id ?? ''); setReview(true); }}>Review preview</button>
              {reviewed && <button className={`btn btn-primary${highlightReview ? ' prep-review-pending' : ''}`} disabled={!validReview || !!busy} onClick={() => void acceptReview()}>{busy === 'review' ? 'Sending…' : 'Accept and continue'}</button>}
            </> : null}
            {canFinish && !saving && !stopping && <button className="btn btn-primary" disabled={!!busy} onClick={() => void finishPreparation()}>{busy === 'finish' ? 'Sending…' : 'Finish preparation'}</button>}
            {expired ? <button className="btn btn-primary" disabled={!!busy || stopping || saving || !settings?.time_limit_minutes} onClick={() => void control(run, 'resume')}>
              {busy === 'resume' || stopping ? 'Sending…' : settings?.time_limit_minutes ? `Add time (+${settings.time_limit_minutes} min)` : 'Add time'}
            </button> : active(run) && <button className={`btn btn-secondary btn-compact prep-run-stop${!paused && !busy && !stopping && !saving ? ' btn-quiet-danger' : ''}`} disabled={!!busy || stopping || saving} title={saving ? 'The dataset is being saved; preparation can no longer be stopped' : paused ? 'Resume this run from its saved progress' : 'Stop after saving progress; this run can be resumed'} onClick={() => void control(run, paused ? 'resume' : 'pause')}>{!paused && <span aria-hidden="true">■</span>}{saving ? 'Saving…' : stopping ? 'Stopping…' : busy === 'resume' ? 'Sending…' : paused ? 'Resume' : 'Stop'}</button>}
          </div>}
          {reviewable(run) && reviewError && <p className="prep-field-error" role="alert">{reviewError}</p>}
          {reviewable(run) && !validReview && <p className="prep-copy">Complete each {fieldLabel('prompt').toLowerCase()} and {fieldLabel('target').toLowerCase()} in the preview to continue.</p>}
        </div>
        {trainingAction}
        <div className="live-steps"><ol className="step-chips" aria-label="Steps">{tl.map((item) => <li key={item.name} className={`step-chip step-chip-${item.state === 'pausing' ? 'running' : item.state}`} aria-current={['running', 'review', 'pausing', 'paused'].includes(item.state) ? 'step' : undefined}><span aria-hidden="true">{stepGlyphs[item.state]}</span>{item.label}<span className="prep-sr-only">: {stepStateLabels[item.state].toLowerCase()}</span></li>)}</ol></div>
        <div className="live-foot">
          <p>{facts.join(' · ')}</p>
        </div>
      </section>}
      <RunActivity key={runKey(run)} run={run} now={now} />
      <DetailTabs tabs={tabs} shown={shownTab} onSelect={setDetailTab}>
          {shownTab === 'issues' && <RunIssues key={runKey(run)} run={run} issues={issues} />}
          {shownTab === 'dataset' && (!datasetID ? <p className="prep-copy">This run has no dataset.</p> : datasetError && !contents ? <p className="prep-warning" role="alert">Could not load the dataset: {datasetError} <button className="prep-inline-link" type="button" onClick={() => setDatasetAttempt((value) => value + 1)}>Try again</button></p> : !contents ? <p className="prep-copy" role="status">Loading the dataset…</p> :
            <DatasetContents dataset={contents} run={run} pending={pending} onLatest={setUpdatedContents} />)}
          {shownTab === 'trainings' && <DatasetTrainings runs={trainings.runs} error={trainings.error} loading={trainings.loading} trainPath={trainingAction ? undefined : trainPath} trainingReady={!!trainVersion && !!(ready ? versionReady : dataset?.training_ready)} onDeleted={trainings.refresh} />}
          {shownTab === 'steps' && <ol className="run-timeline">{tl.map((item, at) => <li key={item.name} className={`run-step run-step-${item.state} fine-step-${item.state === 'stopped' ? 'failed' : item.state === 'review' || item.state === 'paused' ? 'running' : item.state}`}>
            <span className="fine-step-marker" aria-hidden="true">{item.state === 'pending' ? at + 1 : stepGlyphs[item.state]}</span>
            <div className="run-step-body"><div className="run-step-title"><strong>{item.label}</strong><span className="run-step-state">{stepStateLabels[item.state]}</span></div><span className="prep-sub">{stepDetail(run, item)}</span></div>
          </li>)}</ol>}
          {shownTab === 'setup' && <>
            {!settings && <p className="prep-copy">Settings are shown while the preparation worker is reachable.</p>}
            <dl className="prep-facts prep-run-facts">{([
              ['Dataset', datasetName(run)], ['Base version', run.base_version ? `Version ${run.base_version}` : '—'], ['Saved version', run.prepared_dataset_version ? `Version ${run.prepared_dataset_version}` : 'Nothing saved'], ['Source document', run.source_document ?? '—'],
              ...(settings && !grouped ? [['Page range', settings.page_start ? `Pages ${settings.page_start}–${settings.page_end}` : 'Entire document']] : []),
              ...(settings?.time_limit_minutes ? [['Processing time', `${settings.time_limit_minutes} min per interval`]] : []),
              ...(settings ? [['Record goal', settings.max_questions || 'No goal'], ['Preparation model', settings.model], ['Goal', goalLabel(settings.goal)]] : []),
              ...(run.preview?.records.length ? [['Preview examples', <button id="prep-view-preview" className="prep-inline-link" type="button" onClick={() => setReview(true)}>View {examples(run.preview.records.length)}</button>]] : []),
              ['Date created', date(run.started_at)], ['Updated', date(run.updated_at)], ['Run ID', `${run.workflow_id} · ${run.run_id}`],
            ] as [string, React.ReactNode][]).map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}
              {settings && <div className="prep-instructions"><dt>Instructions</dt><dd>{settings.instructions || 'None'}</dd></div>}
            </dl>
          </>}
      </DetailTabs>
    </div>
    <dialog ref={dialog} className="prep-review-dialog" onCancel={(event) => { event.preventDefault(); closeReview(); }} aria-labelledby="prep-review-title" onKeyDown={(event) => {
      if (event.key !== 'Tab') return;
      const controls = [...event.currentTarget.querySelectorAll<HTMLElement>('button:not([disabled]), textarea, summary, [tabindex="0"]')].filter((element) => element.getClientRects().length > 0);
      const first = controls[0], last = controls.at(-1);
      if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus(); }
      else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus(); }
    }}>
      {reviewOpen && <div className="prep-review-body">
        <header className="prep-review-header"><div><span className="prep-sub">{datasetName(run)} · {examples(reviewRecords.length)}</span><h3 id="prep-review-title">Review preview examples</h3></div><button autoFocus className="btn btn-secondary" onClick={closeReview}>Close preview</button></header>
        <div className="prep-review-content">
          <p className="prep-copy">{reviewable(run) ? 'Check each example against its source. Close the preview, then select Accept and continue on the preparation card. Edits stay here until accepted; reloading discards them.' : 'Read-only preview. This run is not waiting for review.'}</p>
          <div className="prep-records">{reviewRecords.map((record, index) => <article className="prep-qa" key={index}>
            <h4>Example {index + 1} of {reviewRecords.length}</h4>
            {(['prompt', 'target'] as const).map((field) => <div className="form-group" key={field}>
              <FieldLabel htmlFor={`prep-${field}-${index}`} tooltipKey={field === 'prompt' ? 'fineTuningPrompt' : 'fineTuningTarget'}>{fieldLabel(field)}</FieldLabel>
              <textarea id={`prep-${field}-${index}`} className="form-input" required readOnly={!reviewable(run) || busy === 'review'} aria-invalid={!record[field].trim()} aria-describedby={!record[field].trim() ? `prep-${field}-${index}-error` : undefined} value={record[field]} onChange={(event) => { const next = reviewRecords.map((item) => ({ ...item })); next[index][field] = event.target.value; setDraft(next); }} />
              {!record[field].trim() && <p id={`prep-${field}-${index}-error`} className="prep-field-error">Enter a nonblank {fieldLabel(field).toLowerCase()}.</p>}
            </div>)}
            <details>
              <summary>Source evidence</summary>
              {grouped && run.preview?.source_names?.[record.source_document] && <strong>{run.preview.source_names[record.source_document]}</strong>}
              <p>{record.evidence}</p>
            </details>
          </article>)}</div>
        </div>
        <footer className="prep-review-footer">
          <span className={reviewError ? 'prep-field-error' : 'prep-copy'} role="status">{reviewError || (!validReview ? `Complete each ${fieldLabel('prompt').toLowerCase()} and ${fieldLabel('target').toLowerCase()} to continue.` : draft ? 'Unsent edits · closing keeps your changes' : reviewable(run) ? 'Accepting continues preparation, not training.' : 'Read-only examples')}</span>
        </footer>
      </div>}
    </dialog>
  </>;
}

function pendingDocuments(run: TrainingRun) {
  if (!active(run) || run.extend_document_id) return [];
  // Catalog-only observations can have the count without the upload names.
  const count = run.source_count || (run.source_document ? 1 : 0);
  return Array.from({ length: count }, (_, i) => run.source_documents?.[i] || (count === 1 && run.source_document) || `Document ${i + 1}`);
}

export function DatasetContents({ dataset, run, pending = [], onLatest, notice = '' }: {
  dataset: PreparationDataset;
  run?: TrainingRun;
  pending?: string[];
  onLatest: (next: PreparationDataset, notice: string) => void;
  notice?: string;
}) {
  const running = !!run && active(run);
  const datasetID = dataset.id;
  const datasetVersion = dataset.version;
  const [latestDataset, setLatestDataset] = useState<PreparationDataset | null>(null);
  const [documentError, setDocumentError] = useState('');
  const [documentNotice, setDocumentNotice] = useState(notice);
  const [documentBusy, setDocumentBusy] = useState('');
  const [removal, setRemoval] = useState<{ dataset: PreparationDataset; document: PreparationDataset['documents'][number] } | null>(null);
  const documentPending = useRef(false);
  const removalDialog = useRef<HTMLDialogElement>(null);
  const removalCancel = useRef<HTMLButtonElement>(null);
  const { preparationRun, adopting, adoptionError } = useFineTuningRunner();
  const removalBlocked = running || !!preparationRun && active(preparationRun) || adopting || !!adoptionError;
  // Contributions retain addition order. Protect the latest addition, not the
  // document belonging to whichever historical run the user has opened.
  const latestPublication = publication(latestDataset?.documents.at(-1));
  const current = latestDataset?.version === datasetVersion;
  const runVersion = run?.prepared_dataset_version ?? run?.base_version;
  const showVersion = !!runVersion && runVersion !== datasetVersion;
  const documentCount = dataset.documents.length + pending.length;

  useEffect(() => {
    setLatestDataset(null);
    setRemoval(null);
    setDocumentError('');
    const controller = new AbortController();
    api.preparationDataset(datasetID, controller.signal).then((next) => {
      if (!controller.signal.aborted) setLatestDataset(next);
    }, (err) => {
      if (!controller.signal.aborted) setDocumentError(message(err, 'Could not load the latest dataset.'));
    });
    return () => controller.abort();
  }, [datasetID, run?.status]);

  useEffect(() => {
    if (removal) {
      removalDialog.current?.showModal();
      removalCancel.current?.focus();
    } else removalDialog.current?.close();
  }, [removal]);

  function showLatest(next: PreparationDataset, text: string) {
    if (!removalDialog.current) return;
    setLatestDataset(next);
    setDocumentNotice(text);
    onLatest(next, text);
  }

  const checkDocument = async (documentID?: string) => {
    if (!datasetID || documentPending.current || removalBlocked) return;
    documentPending.current = true;
    setDocumentBusy('check');
    setDocumentError('');
    setDocumentNotice('');
    try {
      const next = await api.preparationDataset(datasetID);
      if (!documentID || next.version !== datasetVersion) {
        showLatest(next, `Showing the latest dataset contents, version ${next.version}. Review the documents before removing one.`);
        return;
      }
      const document = next.documents.find((doc) => doc.id === documentID);
      if (!document || publication(document) === publication(next.documents.at(-1))) {
        setDocumentError('This document is no longer removable. Refresh the dataset before trying again.');
        return;
      }
      setRemoval({ dataset: next, document });
    } catch (err) {
      setDocumentError(message(err, 'Could not check the latest dataset.'));
    } finally {
      documentPending.current = false;
      setDocumentBusy('');
    }
  };

  const removeDocument = async () => {
    if (!removal || documentPending.current || removalBlocked) return;
    documentPending.current = true;
    setDocumentBusy('remove');
    setDocumentError('');
    try {
      const updated = await api.removePreparationDocument(removal.dataset.id, removal.document.id, removal.dataset.version);
      showLatest(updated, `Removed ${removal.document.name} from the latest dataset. Saved as version ${updated.version} with ${records(updated.record_count)}. No new run was started.`);
    } catch (err) {
      setDocumentError(`${message(err, 'Could not confirm removal.')} Refresh the dataset before trying again.`);
    } finally {
      setRemoval(null);
      documentPending.current = false;
      setDocumentBusy('');
    }
  };

  return <>
    <div className="ds-documents-heading">
      <h4>Dataset contents{showVersion && <span className="prep-sub">· version {datasetVersion}</span>}</h4>
      <AddDocuments datasetID={datasetID} running={running} />
    </div>
    {showVersion && <p className="prep-copy">This run’s summary and training links still refer to version {runVersion}.</p>}
    {documentNotice && <p className="prep-notice" role="status">{documentNotice}</p>}
    {documentBusy === 'check' && <p className="prep-copy" role="status">Checking the latest dataset…</p>}
    {documentError && <div className="prep-load-error" role="alert"><span>{documentError}</span><button className="btn btn-secondary" type="button" disabled={!!documentBusy || removalBlocked} onClick={() => void checkDocument()}>Refresh dataset</button></div>}
    <div className="catalog-table-wrap prep-table-wrap"><table className="catalog-table prep-table ds-table">
      <caption className="prep-sr-only">Documents in {dataset.name}</caption>
      <thead><tr><th scope="col">Source documents ({documentCount})</th><th scope="col">Pages</th><th scope="col">Records</th><th scope="col" className="prep-row-action">Actions</th></tr></thead>
      <tbody>
        {dataset.documents.map((doc) => {
          const added = !!run?.prepared_dataset_version && publication(doc) === run.run_id;
          return <tr key={doc.id} className={added ? 'ds-this-run' : undefined}>
            <td><span className="prep-main">{doc.name}</span></td>
            <td data-label="Pages">{pages(doc.page_start, doc.page_end)}</td>
            <td data-label="Records">{doc.record_count}</td>
            <td data-label="Actions"><div className="ds-document-actions">
              {added && <span className="ds-tag">Added by this run</span>}
              {running && doc.id === run.extend_document_id ? <span className="ds-tag ds-tag-pending">Adding records</span>
                : current && <GenerateMore dataset={dataset} doc={doc} />}
              {!running && current && latestPublication && publication(doc) !== latestPublication && <button className="btn btn-danger ds-remove" type="button" aria-label={`Remove ${doc.name} from dataset`} disabled={!!documentBusy || removalBlocked} onClick={() => void checkDocument(doc.id)}>Remove</button>}
            </div></td>
          </tr>;
        })}
        {pending.map((name, i) => <tr key={`pending-${i}`} className="ds-this-run">
          <td><span className="prep-main">{name}</span></td>
          <td data-label="Pages">{pending.length > 1 ? '—' : pages(run?.settings?.page_start, run?.settings?.page_end)}</td>
          <td data-label="Records">—</td>
          <td data-label="Actions"><span className="ds-tag ds-tag-pending">Being added by this run</span></td>
        </tr>)}
        {!documentCount && <tr><td colSpan={4}><div className="empty-state"><h3>No documents yet</h3><p>Add documents to build this dataset.</p></div></td></tr>}
      </tbody>
    </table></div>
    {run && <p className="prep-copy">Deleting a preparation run from the Dashboard also deletes the dataset version it created. Other dataset versions and their records are kept.</p>}
    <dialog ref={removalDialog} className="run-delete-dialog document-remove-dialog" aria-labelledby="document-remove-title" aria-describedby="document-remove-copy" onCancel={(event) => { event.preventDefault(); if (!documentPending.current) setRemoval(null); }}>
      {removal && <div className="run-delete-body">
        <h2 id="document-remove-title">Remove {removal.document.name}?</h2>
        <p id="document-remove-copy">Its {records(removal.document.record_count)} will be removed from the next version of {removal.dataset.name}, based on version {removal.dataset.version}.</p>
        <p>Original files, previous dataset versions, and existing adapters are retained unchanged.</p>
        <div className="run-delete-actions">
          <button ref={removalCancel} className="btn btn-secondary" type="button" disabled={!!documentBusy} onClick={() => setRemoval(null)}>Cancel</button>
          <button className="btn btn-danger" type="button" disabled={!!documentBusy || removalBlocked} onClick={() => void removeDocument()}>{documentBusy === 'remove' ? 'Removing…' : 'Remove document & records'}</button>
        </div>
      </div>}
    </dialog>
  </>;
}
