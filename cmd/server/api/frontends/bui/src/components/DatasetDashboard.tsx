import { useEffect, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { requestMessage, runStopState, stepLabel, trainingPath, useFineTuningRunner } from '../contexts/FineTuningRunnerContext';
import { api, ApiError } from '../services/api';
import type { TrainingRun } from '../types';
import { active, Badge, datasetName, date, failedStep, PreparationRunView, Progress, records, remaining, reviewable, runKey, version } from './PreparationRuns';
import { trainingLabel, TrainingRunScreen, TrainingSetup } from './TrainingRun';
import DeleteRunButton from './DeleteRunButton';
import './PreparationRuns.css';
import './DatasetDashboard.css';

// The Fine-Tuning dashboard lists preparation runs ten per page and opens each on its
// own screen. A finished dataset leads on to training, which opens from that dataset.

const PAGE_SIZE = 10;

// StepCell says where a run is. A saved version also links to its latest training.
function StepCell({ run, training }: { run: TrainingRun; training?: TrainingRun }) {
  const eta = remaining(run);
  if (run.status === 'completed' || run.status === 'needs_improvement') return run.prepared_dataset_version
    ? <><span className="prep-main dash-done-text"><span aria-hidden="true">✓ </span>Completed</span><span className="prep-sub">{records(run.dataset_record_count)} in version {run.prepared_dataset_version} · {run.training_ready ? 'ready for training' : 'needs 20 records to train'}</span>{training && <Link className="dash-train-link" to={trainingPath(training)}>{trainingLabel(training)}</Link>}</>
    : <><span className="prep-main">Finished</span><span className="prep-sub">No saved version</span></>;
  if (run.status === 'failed') return <><span className="prep-main">Failed during {stepLabel(failedStep(run)?.name ?? run.step).toLowerCase()}</span><span className="prep-sub">Open for details</span></>;
  if (run.status === 'stopped') return <><span className="prep-main">Cancelled</span><span className="prep-sub">Permanent · cannot resume</span></>;
  if (runStopState(run)) return <><span className="prep-main">{stepLabel(run.step)}</span><span className="prep-sub">{runStopState(run) === 'stopping' ? 'Stopping… waiting for the current save' : 'Stopped · saved progress kept · can resume'}</span></>;
  if (reviewable(run)) return <><span className="prep-main">Preview ready</span><span className="prep-sub">Your review is needed</span></>;
  if (run.status === 'queued') return <><span className="prep-main">Waiting for a worker</span><span className="prep-sub">Not started</span></>;
  return <><span className="prep-main">{stepLabel(run.step)}</span>{run.status === 'recovering' ? <span className="prep-sub">Resuming from saved progress</span> : <Progress run={run} />}{eta && <span className="dash-eta">{eta}</span>}</>;
}

export default function DatasetDashboard({ visible }: { visible: boolean }) {
  const [params] = useSearchParams();
  const run = params.get('run');
  const preparation = run && params.get('preparation');
  const training = run && params.get('training');
  return <div className={`fine-page prep-workspace${params.get('view') === 'train' ? ' fine-preparing' : ''}`}>
    <div className="page-header fine-page-header"><div><h2>Fine-Tuning</h2></div></div>
    {params.get('view') === 'train' ? <TrainingSetup key={params.toString()} visible={visible} />
      : training ? <TrainingRunScreen key={`${training}/${run}`} workflowID={training} runID={run} visible={visible} />
        : preparation ? <RunScreen key={`${preparation}/${run}`} workflowID={preparation} runID={run} visible={visible} />
          : <RunList visible={visible} />}
  </div>;
}

// Load training links once for each snapshot of the dashboard.
function useLatestTrainings(visible: boolean, revision: unknown) {
  const [latest, setLatest] = useState<Map<string, TrainingRun>>(new Map());
  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    void (async () => {
      try {
        const page = await api.trainingRuns('', controller.signal, '', { mode: 'training', pageSize: 50, order: 'newest' });
        if (controller.signal.aborted) return;
        const next = new Map<string, TrainingRun>();
        for (const item of page.runs ?? []) {
          const key = `${item.training_dataset_id}@${item.training_dataset_version}`;
          if (item.training_dataset_id && !next.has(key)) next.set(key, item);
        }
        setLatest(next);
      } catch {
        // Training links are secondary; keep the last answer until the next refresh.
      }
    })();
    return () => controller.abort();
  }, [visible, revision]);
  return latest;
}

function RunList({ visible }: { visible: boolean }) {
  const { refreshRuns } = useFineTuningRunner();
  const [order, setOrder] = useState<'newest' | 'oldest' | 'status' | 'status_desc'>('newest');
  // tokens[i] is the page token for page i; page 0 has none.
  const [tokens, setTokens] = useState(['']);
  const [page, setPage] = useState(0);
  const [list, setList] = useState<{ runs: TrainingRun[]; next: string } | null>(null);
  const [error, setError] = useState<{ message: string; details?: string } | null>(null);
  const [notice, setNotice] = useState('');
  const [attempt, setAttempt] = useState(0);
  const [loading, setLoading] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  const shown = useRef(false);
  const restart = () => { setTokens(['']); setPage(0); setList(null); };

  // Load once on entry, page/order changes, or an explicit refresh. Never long-poll.
  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    void (async () => {
      setError(null);
      setLoading(true);
      try {
        const result = await api.trainingRuns(tokens[page], controller.signal, '', { mode: 'preparation', pageSize: PAGE_SIZE, order });
        if (controller.signal.aborted) return;
        const runs = result?.runs;
        if (!Array.isArray(runs) || runs.some((run) => !run || typeof run.workflow_id !== 'string' || typeof run.run_id !== 'string' || typeof run.status !== 'string')) {
          setError({
            message: 'The server returned an unexpected response. Please try again.',
            details: Array.isArray(runs)
              ? 'A run is missing a valid workflow ID, run ID or status.'
              : `Expected a list of runs. Received ${runs === null ? 'null' : runs === undefined ? 'no runs field' : `a value of type ${typeof runs}`}.`,
          });
          return;
        }
        setList({ runs, next: result.next_page_token ?? '' });
      } catch (err) {
        if (controller.signal.aborted) return;
        // A page token from before the list changed is rejected; start over from page 1.
        if (err instanceof ApiError && err.status === 400 && page > 0) { restart(); return; }
        setError({ message: requestMessage(err, 'Could not load preparation runs.') });
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    })();
    return () => controller.abort();
  }, [visible, order, page, attempt]);

  // Move focus to the heading when the page changes, but not on first load.
  useEffect(() => {
    if (visible && shown.current) heading.current?.focus();
    shown.current = true;
  }, [visible, page]);

  const rows = list?.runs ?? [];
  const first = page * PAGE_SIZE + 1;
  const trainings = useLatestTrainings(visible && !!list, list);
  const refresh = () => { setAttempt((value) => value + 1); refreshRuns(); };

  return <>
    <div className="page-header-with-action prep-heading">
      <div><h2 ref={heading} tabIndex={-1}>Dashboard</h2><p className="page-description">Each row is one run that turns documents into verified records for a dataset. Open a run to follow it or see its result.</p></div>
      <div className="prep-actions"><Link className="btn btn-primary" to="/fine-tuning?view=prepare" state={{ newDataset: true }}>+ New dataset</Link></div>
    </div>
    {notice && <p className="prep-copy" role="status">{notice}</p>}
    {error && <div className="prep-load-error" role="alert">
      <div>Could not load preparation runs: {error.message}
        {error.details && <details><summary>Technical details</summary><code>GET /v1/training/runs</code> · {error.details}</details>}
      </div>
      <button className="btn btn-secondary" type="button" disabled={loading} onClick={refresh}>Retry</button>
    </div>}
    {!list && !error && <p className="prep-copy" role="status">Loading preparation runs…</p>}
    {list && <div className="catalog-table-wrap prep-table-wrap"><table className="catalog-table prep-table dash-table">
      <caption className="prep-sr-only">Dataset preparation, page {page + 1}</caption>
      <thead><tr><th scope="col">Dataset</th><th scope="col" aria-sort={order === 'status' ? 'ascending' : order === 'status_desc' ? 'descending' : 'none'}><button className="dash-sort-header" type="button" onClick={() => { setOrder(order === 'status' ? 'status_desc' : 'status'); restart(); }}>Status<span className={`efficiency-sort-ind${order.startsWith('status') ? ' active' : ''}`} aria-hidden="true">{order === 'status' ? '▲' : '▼'}</span><span className="prep-sr-only">, {order === 'status' ? 'A to Z. Select to reverse.' : order === 'status_desc' ? 'Z to A. Select to reverse.' : 'select to sort A to Z.'}</span></button></th><th scope="col">Step</th><th scope="col" aria-sort={order === 'newest' ? 'descending' : order === 'oldest' ? 'ascending' : 'none'}><button className="dash-sort-header" type="button" onClick={() => { setOrder(order === 'newest' ? 'oldest' : 'newest'); restart(); }}>Date created<span className={`efficiency-sort-ind${order === 'newest' || order === 'oldest' ? ' active' : ''}`} aria-hidden="true">{order === 'oldest' ? '▲' : '▼'}</span><span className="prep-sr-only">, {order === 'newest' ? 'newest first. Select to reverse.' : order === 'oldest' ? 'oldest first. Select to reverse.' : 'select to sort newest first.'}</span></button></th><th scope="col"><span className="prep-sr-only">Open run</span></th></tr></thead>
      <tbody>
        {rows.map((run) => {
          const path = `/fine-tuning?${new URLSearchParams({ preparation: run.workflow_id, run: run.run_id })}`;
          return <tr key={runKey(run)}>
            <td><Link className="prep-run-link" to={path}>{datasetName(run)}</Link><span className="prep-sub">{version(run)}</span></td>
            <td data-label="Status"><Badge run={run} />{run.state_stale && active(run) && <span className="prep-sub prep-stale-tag">Last known status</span>}</td>
            <td data-label="Step"><StepCell run={run} training={trainings.get(`${run.prepared_dataset_id}@${run.prepared_dataset_version}`)} /></td>
            <td data-label="Date created">{date(run.started_at)}</td>
            <td className="prep-row-action"><div className="run-row-actions"><Link className={`btn ${reviewable(run) ? 'btn-primary' : 'btn-secondary'}`} aria-label={`Open ${datasetName(run)}, created ${date(run.started_at)}`} to={path}>Open</Link><DeleteRunButton run={run} onDeleted={() => { setNotice('Run and its selected artifacts deleted.'); restart(); setAttempt((value) => value + 1); heading.current?.focus(); }} /></div></td>
          </tr>;
        })}
        {!rows.length && <tr><td colSpan={5}><div className="empty-state"><h3>No preparation runs yet</h3><p>Choose + New dataset to start one.</p></div></td></tr>}
      </tbody>
    </table></div>}
    {list && (page > 0 || list.next) && <nav className="dash-pager" aria-label="Pages">
      <span>{rows.length ? `Showing ${first}–${first + rows.length - 1}` : 'No runs'} · page {page + 1}</span>
      <div className="prep-actions">
        <button className="btn btn-secondary" type="button" disabled={page === 0} onClick={() => { setList(null); setPage(page - 1); }}>← Previous</button>
        <button className="btn btn-secondary" type="button" disabled={!list.next} onClick={() => { setTokens([...tokens.slice(0, page + 1), list.next]); setList(null); setPage(page + 1); }}>Next →</button>
      </div>
    </nav>}
  </>;
}

function RunScreen({ workflowID, runID, visible }: { workflowID: string; runID: string; visible: boolean }) {
  const { selectRun } = useFineTuningRunner();
  const [run, setRun] = useState<TrainingRun | null>(null);
  const [error, setError] = useState<{ text: string; missing: boolean } | null>(null);
  const [attempt, setAttempt] = useState(0);
  const heading = useRef<HTMLHeadingElement>(null);

  // Active runs refresh five seconds after each response; finished runs load once.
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
        setError({ text: requestMessage(err, 'Could not load this run.'), missing });
        if (!missing) timer = setTimeout(load, 5000);
      }
    };
    void load();
    return () => { controller.abort(); clearTimeout(timer); };
  }, [visible, workflowID, runID, attempt, selectRun]);

  useEffect(() => {
    if (visible) (run ? document.getElementById('run-card-title') : heading.current)?.focus();
  }, [visible, !!run]);

  const refresh = () => setAttempt((value) => value + 1);
  return <>
    <Link className="prep-back" to="/fine-tuning">← Dashboard</Link>
    {run ? <>
      {error && <p className="prep-warning" role="status">Could not refresh this run: {error.text} {error.missing ? 'Showing the last loaded status; automatic refresh has stopped.' : 'Retrying automatically.'} <button className="prep-inline-link" type="button" onClick={refresh}>Try again</button></p>}
      <PreparationRunView run={run} visible={visible} onRefresh={refresh} />
    </> : error?.missing ? <section className="fine-panel"><h2 ref={heading} tabIndex={-1}>Run not found</h2><p>This preparation run does not exist or is no longer available.</p><Link className="btn btn-secondary" to="/fine-tuning">Back to dashboard</Link></section>
      : error ? <div className="prep-load-error" role="alert"><span>Could not load this run: {error.text} Retrying automatically.</span><button className="btn btn-secondary" type="button" onClick={refresh}>Try again</button></div>
      : <p className="prep-copy" role="status">Loading run…</p>}
  </>;
}
