import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { preparationPath, requestMessage, runStopState, stepLabel, trainingPath, trainingStepLabels, useFineTuningRunner } from '../contexts/FineTuningRunnerContext';
import { api, ApiError } from '../services/api';
import type { PreparationDataset, TrainingRun } from '../types';
import { active, AddDocuments, Badge, datasetName, date, DetailTabs, failedStep, GenerateMore, PreparationRunView, records, reviewable, runKey } from './PreparationRuns';
import { DatasetTrainings, setupPath, trainingLabel, TrainingRunScreen, TrainingSetup, useDatasetTrainings } from './TrainingRun';
import DeleteRunButton from './DeleteRunButton';
import './PreparationRuns.css';
import './DatasetDashboard.css';

const PAGE_SIZE = 10;
const versionPath = (dataset: string, version: number) => `/fine-tuning?${new URLSearchParams({ view: 'dataset', dataset, version: String(version) })}`;

export default function DatasetDashboard({ visible }: { visible: boolean }) {
  const [params] = useSearchParams();
  const run = params.get('run');
  const preparation = run && params.get('preparation');
  const training = run && params.get('training');
  const dataset = params.get('view') === 'dataset' && params.get('dataset');
  return <div className={`fine-page prep-workspace${params.get('view') === 'train' ? ' fine-preparing' : ''}`}>
    <div className="page-header fine-page-header"><div><h2>Fine-Tuning</h2></div></div>
    {params.get('view') === 'train' ? <TrainingSetup key={params.toString()} visible={visible} />
      : training ? <TrainingRunScreen key={`${training}/${run}`} workflowID={training} runID={run} visible={visible} />
        : preparation ? <RunScreen key={`${preparation}/${run}`} workflowID={preparation} runID={run} visible={visible} />
          : dataset ? <SavedVersion key={params.toString()} id={dataset} version={Number(params.get('version'))} visible={visible} />
            : <DatasetList visible={visible} />}
  </div>;
}

// Removing a document saves a version without creating a preparation run.
// Never show the previous run's records or train on its snapshot instead.
function SavedVersion({ id, version, visible }: { id: string; version: number; visible: boolean }) {
  const [dataset, setDataset] = useState<PreparationDataset>();
  const [current, setCurrent] = useState(false);
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  const [tab, setTab] = useState('dataset');
  const training = useDatasetTrainings(id, visible);
  const trainPath = setupPath(id, version, { fromVersion: String(version) });
  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    setError('');
    setCurrent(false);
    api.preparationDataset(id, controller.signal, version).then(next => {
      if (controller.signal.aborted) return;
      if (next.id !== id || next.version !== version) { setError('This dataset version is no longer available.'); return; }
      setDataset(next);
      api.preparationDataset(id, controller.signal).then(latest => {
        if (!controller.signal.aborted) setCurrent(latest.version === version);
      }, () => { if (!controller.signal.aborted) setError('Could not check the latest dataset.'); });
    }, err => {
      if (!controller.signal.aborted) setError(requestMessage(err, 'Could not load this version.'));
    });
    return () => controller.abort();
  }, [id, version, visible, attempt]);
  return <>
    <Link className="prep-back" to="/fine-tuning">← Dashboard</Link>
    {error ? <div className="fine-load-error" role="alert">{error} <button className="prep-inline-link" onClick={() => setAttempt(n => n + 1)}>Retry</button></div>
      : !dataset ? <p role="status">Loading dataset…</p> : <div className="prep-detail prep-run-detail">
      <section className="fine-panel done-card">
        <div className="prep-done-header">
          <div className="done-top"><span className="dash-done-mark" aria-hidden="true">✓</span><div>
            <h3>Dataset</h3>
            <p className="prep-dataset-version">{dataset.name} version {version}</p>
            <p className="prep-copy">{records(dataset.training_records)}</p>
          </div></div>
          {dataset.training_ready && !training.loading && !training.error && !training.runs.some(active) && <Link className="btn btn-primary run-train" to={trainPath}>{training.runs.length ? 'Retrain' : 'Start training'}</Link>}
        </div>
        {training.error && tab !== 'trainings' && <p role="alert" className="prep-warning">{training.error} Retrying automatically.</p>}
      </section>
      <DetailTabs tabs={[['dataset', `Dataset (${dataset.documents.length} ${dataset.documents.length === 1 ? 'document' : 'documents'})`], ['trainings', `Training runs${training.runs.length ? ` (${training.runs.length})` : ''}`]]} shown={tab} onSelect={setTab}>
        {tab === 'trainings' ? <DatasetTrainings runs={training.runs} error={training.error} loading={training.loading} trainingReady={dataset.training_ready} onDeleted={training.refresh} />
          : <>
          <div className="ds-documents-heading"><h4>Dataset contents</h4><AddDocuments datasetID={id} /></div>
          <div className="catalog-table-wrap prep-table-wrap"><table className="catalog-table prep-table ds-table">
          <thead><tr><th>Source documents ({dataset.documents.length})</th><th>Pages</th><th>Records</th>{current && <th className="prep-row-action">Actions</th>}</tr></thead>
          <tbody>{dataset.documents.map(doc => <tr key={doc.id}><td>{doc.name}</td><td data-label="Pages">{doc.page_start ? `${doc.page_start}–${doc.page_end}` : 'Entire document'}</td><td data-label="Records">{doc.record_count}</td>{current && <td data-label="Actions"><div className="ds-document-actions"><GenerateMore dataset={dataset} doc={doc} /></div></td>}</tr>)}</tbody>
        </table></div></>}
      </DetailTabs>
    </div>}
  </>;
}

// File-backed catalogs filter after paging, so even an empty page can have a successor.
async function loadRuns(mode: string, signal: AbortSignal) {
  const runs = new Map<string, TrainingRun>();
  const tokens = new Set<string>();
  let token = '';
  do {
    const page = await api.trainingRuns(token, signal, '', { mode, pageSize: 100 });
    if (!Array.isArray(page?.runs)) throw new Error('Missing run list.');
    for (const run of page.runs) {
      if (!run?.workflow_id || !run.run_id || !run.status || !Array.isArray(run.stages)) throw new Error('Incomplete run details.');
      runs.set(runKey(run), run);
    }
    token = page.next_page_token ?? '';
    if (tokens.has(token)) throw new Error('Repeated run page.');
    tokens.add(token);
  } while (token && !signal.aborted);
  return [...runs.values()];
}

type Snapshot = { datasets: PreparationDataset[]; preparations: TrainingRun[]; trainings: TrainingRun[] };
type Group = { key: string; dataset?: PreparationDataset; preparations: TrainingRun[]; trainings: TrainingRun[] };
const timestamp = (value?: string) => value ? Date.parse(value) || 0 : 0;
const changed = (run: TrainingRun) => Math.max(timestamp(run.updated_at), timestamp(run.closed_at), timestamp(run.started_at));
const recent = (a: TrainingRun, b: TrainingRun) => changed(b) - changed(a) || runKey(a).localeCompare(runKey(b));

function datasetRows(snapshot: Snapshot) {
  const groups = new Map<string, Group>();
  function group(key: string) {
    let entry = groups.get(key);
    if (!entry) {
      entry = { key, preparations: [], trainings: [] };
      groups.set(key, entry);
    }
    return entry;
  }
  for (const dataset of snapshot.datasets) group(dataset.id).dataset = dataset;
  for (const run of snapshot.preparations) {
    // A legacy run without an ID must never merge with another run by name.
    group(run.prepared_dataset_id || run.target_dataset_id || `run:${runKey(run)}`).preparations.push(run);
  }
  for (const run of snapshot.trainings) {
    if (run.training_dataset_id) group(run.training_dataset_id).trainings.push(run);
  }
  return [...groups.values()].map(({ key, dataset, preparations, trainings }) => {
    preparations.sort(recent);
    trainings.sort(recent);
    const latest = preparations[0];
    const name = dataset?.name || (latest && datasetName(latest)) || trainings[0]?.training_dataset_name || key;
    const updated = Math.max(timestamp(dataset?.updated_at), timestamp(dataset?.created_at), latest ? changed(latest) : 0, trainings.length ? changed(trainings[0]) : 0);
    // A reserved initial version is not a successful preparation. A newer failed
    // addition changes the status but must not replace the saved destination.
    const version = dataset?.version ?? preparations.reduce((max, run) => run.status === 'completed' ? Math.max(max, run.prepared_dataset_version ?? 0) : max, 0);
    const saved = dataset?.initial_version || !version ? undefined : preparations.find(run => run.status === 'completed' && run.prepared_dataset_version === version);
    const running = (run: TrainingRun) => run.status === 'running' && !runStopState(run);
    const preparing = preparations.find(running);
    const training = trainings.find(running);
    const pending = preparing ?? preparations.find(active);
    const focus = preparing ?? training ?? pending ?? trainings.find(active) ?? latest ?? trainings[0];
    const destination = pending ?? saved ?? (dataset && !dataset.initial_version ? undefined : latest);
    const path = destination ? preparationPath(destination) : dataset?.initial_version ? `/fine-tuning?${new URLSearchParams({ view: 'prepare', dataset: key })}`
      : dataset ? versionPath(key, version) : trainingPath(trainings[0]);
    const status = focus?.status ?? (dataset?.initial_version ? 'New' : 'Saved');
    return { key, name, updated, status, dataset, focus, concurrent: !!preparing && !!training, destination, path, preparations, trainings };
  });
}

type Row = ReturnType<typeof datasetRows>[number];

function preparationStep(run: TrainingRun) {
  if (run.status === 'failed') return `Failed: ${stepLabel(failedStep(run)?.name ?? run.step)}`;
  if (run.status === 'stopped') return 'Preparation cancelled';
  if (runStopState(run)) return runStopState(run) === 'stopping' ? 'Stopping preparation…' : 'Stopped preparation';
  if (reviewable(run)) return 'Review preview';
  if (run.status === 'queued') return 'Waiting for a worker';
  return stepLabel(run.step);
}

function TrainingLink({ run }: { run: TrainingRun }) {
  return <Link className="dash-train-link" to={trainingPath(run)}>{trainingLabel(run)}</Link>;
}

function DatasetRow({ row, stale, onDeleted }: { row: Row; stale: boolean; onDeleted: () => void }) {
  const { name, dataset, focus, destination, path, preparations, trainings } = row;
  const attempts = preparations.filter(run => run !== destination && (active(run) || run.status === 'failed' || run.status === 'stopped'));
  // Legacy runs without a dataset page have no Training runs tab.
  const orphaned = !dataset && !destination ? trainings : [];
  const step = row.concurrent ? 'Preparing and training'
    : focus && trainings.includes(focus) ? focus.status === 'queued' && !runStopState(focus) ? 'Waiting for a worker'
      : active(focus) && !runStopState(focus) ? trainingStepLabels[focus.step ?? ''] ?? 'Training' : trainingLabel(focus)
    : focus && (active(focus) || focus.status === 'failed' || focus.status === 'stopped') ? preparationStep(focus)
    : stale ? 'Status unavailable' : dataset?.initial_version ? 'Add documents'
    : (dataset?.training_ready ?? focus?.training_ready) ? 'Ready for training' : 'Preparation finished';
  // Catalog observations age even after a run closes. Only live work and an
  // incomplete snapshot block previews; the server decides the actual scope.
  const canPreview = !stale && !preparations.some(active) && !trainings.some(active);
  function attemptLink(run: TrainingRun) {
    return <div className="dash-attempt" key={runKey(run)}>
      <Link className="dash-work" to={preparationPath(run)}>{preparationStep(run)}</Link>
      {canPreview && run !== destination && <DeleteRunButton run={run} onDeleted={onDeleted} />}
    </div>;
  }
  return <tr>
    <td>
      <Link className="prep-run-link" to={path}>{name}</Link>
      {(attempts.length > 0 || orphaned.length > 0) && <details className="dash-history">
        <summary>{attempts.length ? 'Activity' : 'Training runs'}</summary>
        {attempts.map(run => <div key={runKey(run)}>{attemptLink(run)}<span className="prep-sub">{date(run.started_at)}</span></div>)}
        {orphaned.map(run => <div key={runKey(run)}><TrainingLink run={run} /><span className="prep-sub">{date(run.started_at)}</span></div>)}
      </details>}
    </td>
    <td data-label="Status">
      {focus ? <Badge run={focus} /> : stale ? 'Unavailable' : row.status}
      {focus && (stale || [...preparations, ...trainings].some(run => active(run) && run.state_stale)) && <span className="prep-sub prep-stale-tag">Last known status</span>}
    </td>
    <td data-label="Step"><span className="prep-main">{step}</span></td>
    <td data-label="Last updated">{date(row.updated ? new Date(row.updated).toISOString() : undefined)}</td>
    <td className="prep-row-action"><div className="run-row-actions">
      <Link className={`btn ${destination && reviewable(destination) ? 'btn-primary' : 'btn-secondary'}`} aria-label={`Open ${name}`} to={path}>Open</Link>
      {canPreview && destination && destination === focus && <DeleteRunButton key={runKey(destination)} run={destination} onDeleted={onDeleted} />}
    </div></td>
  </tr>;
}

type Column = 'name' | 'status' | 'updated';

function DatasetList({ visible }: { visible: boolean }) {
  const [order, setOrder] = useState<{ column: Column; descending: boolean }>({ column: 'updated', descending: true });
  const [page, setPage] = useState(0);
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [attempt, setAttempt] = useState(0);
  const [loading, setLoading] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);

  // Replace each source only after all its pages succeed. A status outage must
  // not erase the inventory, the other mode, or previously reachable runs.
  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    const { signal } = controller;
    setLoading(true);
    const inventory = api.trainingDatasets(signal).then(({ datasets }) => {
      if (!Array.isArray(datasets) || datasets.some(dataset => !dataset?.id || !dataset.name)) throw new Error('Invalid dataset list.');
      return datasets;
    });
    void Promise.allSettled([inventory, loadRuns('preparation', signal), loadRuns('training', signal)]).then(([datasets, preparations, trainings]) => {
      if (signal.aborted) return;
      const missing = [];
      if (datasets.status === 'rejected') missing.push('datasets');
      if (preparations.status === 'rejected') missing.push('preparation status');
      if (trainings.status === 'rejected') missing.push('training status');
      setError(missing.length ? `Could not refresh ${missing.join(' and ')}. Showing the last available information.` : '');
      setSnapshot(previous => ({
        datasets: datasets.status === 'fulfilled' ? datasets.value : previous?.datasets ?? [],
        preparations: preparations.status === 'fulfilled' ? preparations.value : previous?.preparations ?? [],
        trainings: trainings.status === 'fulfilled' ? trainings.value : previous?.trainings ?? [],
      }));
      setLoading(false);
    });
    return () => controller.abort();
  }, [visible, attempt]);

  const rows = useMemo(() => {
    if (!snapshot) return [];
    return datasetRows(snapshot).sort((a, b) => {
      const diff = order.column === 'updated' ? a.updated - b.updated : a[order.column].localeCompare(b[order.column]);
      return (order.descending ? -diff : diff) || a.key.localeCompare(b.key);
    });
  }, [snapshot, order]);
  const current = Math.min(page, Math.max(0, Math.ceil(rows.length / PAGE_SIZE) - 1));
  const first = current * PAGE_SIZE;
  const changePage = (next: number) => { setPage(next); heading.current?.focus(); };
  const refresh = () => setAttempt(value => value + 1);
  const deleted = () => {
    setNotice('Run and its selected artifacts deleted.');
    setSnapshot(null);
    changePage(0);
    refresh();
  };
  function header(column: Column, label: string) {
    const selected = order.column === column;
    return <th scope="col" aria-sort={!selected ? 'none' : order.descending ? 'descending' : 'ascending'}>
      <button className="dash-sort-header" type="button" onClick={() => {
        setOrder({ column, descending: selected ? !order.descending : column === 'updated' });
        setPage(0);
      }}>{label}<span className={`efficiency-sort-ind${selected ? ' active' : ''}`} aria-hidden="true">{selected && order.descending ? '▼' : '▲'}</span></button>
    </th>;
  }

  return <>
    <div className="page-header-with-action prep-heading">
      <div><h2 ref={heading} tabIndex={-1}>Dashboard</h2><p className="page-description">Open a dataset or follow its preparation and training.</p></div>
      <div className="prep-actions"><Link className="btn btn-primary" to="/fine-tuning?view=prepare" state={{ newDataset: true }}>+ New dataset</Link></div>
    </div>
    {notice && <p className="prep-copy" role="status">{notice}</p>}
    {error && <div className="fine-load-error" role="alert">{error} <button className="prep-inline-link" type="button" disabled={loading} onClick={refresh}>Retry</button></div>}
    {!snapshot && <p className="prep-copy" role="status">Loading datasets…</p>}
    {snapshot && (!error || rows.length > 0) && <div className="catalog-table-wrap prep-table-wrap"><table className="catalog-table prep-table dash-table">
      <caption className="prep-sr-only">Datasets, page {current + 1}</caption>
      <thead><tr>{header('name', 'Dataset')}{header('status', 'Status')}<th scope="col">Step</th>{header('updated', 'Last updated')}<th scope="col"><span className="prep-sr-only">Actions</span></th></tr></thead>
      <tbody>
        {rows.slice(first, first + PAGE_SIZE).map(row => <DatasetRow key={row.key} row={row} stale={!!error || loading} onDeleted={deleted} />)}
        {!rows.length && <tr><td colSpan={5}><div className="empty-state"><h3>No datasets yet</h3><p>Choose + New dataset to start one.</p></div></td></tr>}
      </tbody>
    </table></div>}
    {rows.length > PAGE_SIZE && <nav className="dash-pager" aria-label="Pages">
      <span>Page {current + 1}</span>
      <div className="prep-actions">
        <button className="btn btn-secondary" type="button" disabled={!current} onClick={() => changePage(current - 1)}>← Previous</button>
        <button className="btn btn-secondary" type="button" disabled={first + PAGE_SIZE >= rows.length} onClick={() => changePage(current + 1)}>Next →</button>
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
      {error && <p className="prep-warning" role="status">Could not refresh this run: {error.text} {error.missing ? 'Showing the last loaded status; automatic refresh has stopped.' : 'Retrying automatically.'} <button className="prep-inline-link" type="button" onClick={refresh}>{error.missing ? 'Retry' : 'Retry again'}</button></p>}
      <PreparationRunView run={run} visible={visible} onRefresh={refresh} />
    </> : error?.missing ? <section className="fine-panel"><h2 ref={heading} tabIndex={-1}>Run not found</h2><p>This preparation run does not exist or is no longer available.</p><Link className="btn btn-secondary" to="/fine-tuning">Back to dashboard</Link></section>
      : error ? <div className="fine-load-error" role="alert">Could not load this run: {error.text} Retrying automatically. <button className="prep-inline-link" type="button" onClick={refresh}>Retry again</button></div>
      : <p className="prep-copy" role="status">Loading run…</p>}
  </>;
}
