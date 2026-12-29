import { useEffect, useRef, useState, type FormEvent } from 'react';
import { Link, Navigate, useLocation, useNavigationType, useSearchParams } from 'react-router-dom';
import { DEFAULT_TRAINING_OPTIONS, requestMessage, useFineTuningRunner, type PreparationDraft } from '../contexts/FineTuningRunnerContext';
import { api, ApiError } from '../services/api';
import { useAuth } from '../contexts/AuthContext';
import type { CatalogModelResponse, PreparationDataset, PreparationOptions, TrainingRun } from '../types';
import { FieldLabel, ParamTooltip } from './ParamTooltips';
import DatasetDashboard from './DatasetDashboard';

const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? '' : 's'}`;

export default function FineTuning() {
  const { moxieEnabled } = useAuth();
  const [params] = useSearchParams();
  const view = params.get('view');
  const workspaceVisible = params.get('workspace') === 'live' || view === 'prepare';
  const location = useLocation();
  const navigationType = useNavigationType();
  const { draft, setDraft, documents, removeDocument, cancelPreparation } = useFineTuningRunner();
  const datasetID = params.get('dataset') || '';
  const documentID = datasetID && params.get('document') || undefined;
  const baseVersion = documentID ? Number(params.get('baseVersion')) || 0 : undefined;
  // Back can revisit a history entry marked newDataset. Only a new click or
  // a different destination should discard the current draft.
  const newDataset = navigationType === 'PUSH' && location.state?.newDataset && draft?.key !== location.key;
  const needsDraft = workspaceVisible && (newDataset || draft?.datasetID !== datasetID
    || draft?.preparation.extend_document_id !== documentID || draft?.preparation.base_version !== baseVersion
    || (!!documentID && draft?.key !== location.key));
  useEffect(() => {
    if (!needsDraft) return;
    if (documentID || draft?.preparation.extend_document_id) cancelPreparation();
    for (const item of documents) removeDocument(item.key);
    setDraft({
      key: location.key, datasetID, datasetName: '', busy: false,
      preparation: { model: '', goal: 'question_answer', instructions: '', extend_document_id: documentID, base_version: baseVersion },
      originalInstructions: null, maxQuestions: '', timeLimit: '60', ranges: {},
    });
  }, [needsDraft, location.key, datasetID, documentID, baseVersion]);
  if (!moxieEnabled) return <Navigate replace to="/" />;
  // History is part of the dashboard now, and every run opens on the dashboard.
  if (view === 'history') return <Navigate replace to="/fine-tuning" />;
  // Training starts from a finished dataset now.
  if (view === 'configure' || view === 'run') return <Navigate replace to="/fine-tuning" />;
  if (view === 'prepare' && params.get('preparation') && params.get('run')) {
    const run = new URLSearchParams({ preparation: params.get('preparation')!, run: params.get('run')! });
    return <Navigate replace to={`/fine-tuning?${run}`} />;
  }
  return <>
    <div hidden={workspaceVisible}><DatasetDashboard visible={!workspaceVisible} /></div>
    {workspaceVisible && !needsDraft && draft && <FineTuningWorkspace key={draft.key} draft={draft} />}
  </>;
}

function FineTuningWorkspace({ draft }: { draft: PreparationDraft }) {
  const { setDraft, documents, documentsUploading, submitting, error: submissionError, addDocuments, removeDocument: removeSource, cancelPreparation, startPreparations } = useFineTuningRunner();
  const { datasetID, datasetName, preparation, originalInstructions, maxQuestions, timeLimit, ranges, creation } = draft;
  const updateDraft = (changes: Partial<PreparationDraft>) => {
    setDraft((current) => current?.key === draft.key ? { ...current, ...changes } : current);
  };
  const updatePreparation = (changes: Partial<PreparationOptions>) => {
    setDraft((current) => current?.key === draft.key ? { ...current, preparation: { ...current.preparation, ...changes } } : current);
  };
  const [catalog, setCatalog] = useState<CatalogModelResponse[]>([]);
  const [catalogLoading, setCatalogLoading] = useState(false);
  const [catalogError, setCatalogError] = useState('');
  const [catalogAttempt, setCatalogAttempt] = useState(0);
  const [instructionsLoading, setInstructionsLoading] = useState(originalInstructions === null);
  const [instructionsError, setInstructionsError] = useState('');
  const [instructionsAttempt, setInstructionsAttempt] = useState(0);
  const { extend_document_id: documentID, base_version: baseVersion } = preparation;
  const [source, setSource] = useState<Awaited<ReturnType<typeof api.preparationSource>>>();
  const [selectedDataset, setSelectedDataset] = useState<PreparationDataset | null>(null);
  const savedDocument = selectedDataset?.documents.find(doc => doc.id === documentID);
  const [datasetLoading, setDatasetLoading] = useState(false);
  const [datasetError, setDatasetError] = useState('');
  const [datasetChanged, setDatasetChanged] = useState(false);
  const [datasetAttempt, setDatasetAttempt] = useState(0);
  const datasetPending = useRef(false);
  const [params, setSearchParams] = useSearchParams();
  const preparationID = params.get('fromPreparation');
  const runID = params.get('fromRun');
  const backToDataset = datasetID && preparationID && runID
    ? `/fine-tuning?${new URLSearchParams({ preparation: preparationID, run: runID, details: 'dataset' })}`
    : datasetID && params.get('fromVersion') ? `/fine-tuning?${new URLSearchParams({ view: 'dataset', dataset: datasetID, version: params.get('fromVersion')! })}` : '';
  const preparedInput = useRef<HTMLInputElement>(null);
  const pageTop = useRef<HTMLDivElement>(null);
  // Document uploads run on their own, so more documents can be chosen meanwhile.
  const busy = submitting || draft.busy;
  const uploaded = documents.filter((item) => item.upload);
  const candidate = source?.upload ?? uploaded[0]?.upload;
  const matched = source?.sha256 && candidate?.sha256 === source.sha256 ? candidate : undefined;
  const sourceReady = documentID ? !!matched && !!savedDocument : uploaded.length > 0;
  const uploadFailed = documents.filter((item) => !item.upload && item.error);
  // Each source must appear only once in the grouped preparation.
  const duplicates = new Set(uploaded.filter((item, index) => uploaded.findIndex((other) => other.upload!.sha256 === item.upload!.sha256) !== index).map((item) => item.key));
  const preparationModels = catalog.filter((model) => model.downloaded && model.validated
    && model.capabilities?.endpoint === 'chat_completion'
    // Multimodal chat models also accept text. Standalone drafters and
    // projectors are artifacts, even when their backbone is a chat architecture.
    && !/(^|\/)(mtp-|mmproj-)/i.test(model.id)
    && !model.architecture?.toLowerCase().includes('assistant')
    && !model.capabilities.embedding && !model.capabilities.rerank && !model.capabilities.decision);
  const preparationModelInstalled = preparationModels.some((model) => model.id === preparation.model);
  const instructionsTooLong = Array.from(preparation.instructions.trim()).length > 2000;
  const positiveInteger = (value: string) => /^\d+$/.test(value) && Number.isSafeInteger(Number(value)) && Number(value) > 0;
  const timeError = positiveInteger(timeLimit) && Number(timeLimit) <= 1440 ? '' : 'Enter 1 to 1440 whole minutes of processing time.';
  const hasGoal = maxQuestions !== '';
  let goalError = hasGoal && !positiveInteger(maxQuestions) ? 'Enter a positive whole number or leave the record goal blank.' : '';
  const minimum = Math.max(1, 20 - (selectedDataset?.training_records ?? 0));
  const previewCount = hasGoal && !goalError ? Math.min(20, Number(maxQuestions)) : 20;
  const action = preparation.skip_review ? 'Generate records' : 'Generate preview';
  if (hasGoal && !goalError && uploaded.length > Number(maxQuestions)) {
    goalError = `Choose at least ${uploaded.length} records so each document can contribute one.`;
  }
  if (hasGoal && !goalError && Number(maxQuestions) < minimum) {
    goalError = `Request at least ${count(minimum, 'record')} to reach 20 verified records in this dataset.`;
  }
  const rangeErrors = (key: string) => {
    const range = ranges[key];
    if (!range?.use) return { start: '', end: '' };
    const start = positiveInteger(range.start) ? '' : 'Enter a positive whole-number first page.';
    return { start, end: !positiveInteger(range.end) || (!start && Number(range.end) < Number(range.start)) ? 'Enter a positive whole-number last page at or after the first page.' : '' };
  };
  const pdfs = uploaded.filter((item) => item.upload!.format === '.pdf');
  const pageIssues = pdfs.flatMap((item) => {
    const errors = rangeErrors(item.key);
    const index = documents.indexOf(item);
    return [errors.start && { message: `${item.file.name}: ${errors.start}`, field: `fine-page-start-${index}` }, errors.end && { message: `${item.file.name}: ${errors.end}`, field: `fine-page-end-${index}` }].filter((issue) => !!issue);
  });
  const datasetNameTooLong = !datasetID && new TextEncoder().encode(datasetName.trim()).length > 200;
  const settingsValid = !timeError && !goalError && !pageIssues.length && !instructionsTooLong && !datasetNameTooLong;
  const ready = sourceReady && !documentsUploading && !uploadFailed.length && !duplicates.size && settingsValid && !catalogLoading && !catalogError && preparationModelInstalled && !datasetLoading && (!datasetID || !datasetError) && !datasetChanged && !instructionsLoading && originalInstructions !== null && (datasetID ? selectedDataset?.id === datasetID : !!datasetName.trim());

  useEffect(() => {
    setSelectedDataset(null);
    setSource(undefined);
    setDatasetChanged(false);
    setDatasetError('');
    setDatasetLoading(false);
    if (!datasetID) return;
    const controller = new AbortController();
    setDatasetLoading(true);
    api.preparationDataset(datasetID, controller.signal).then(async (result) => {
      if (controller.signal.aborted) return;
      setSelectedDataset(result);
      if (!documentID) return;
      if (result.version !== baseVersion || !result.documents.some(doc => doc.id === documentID)) {
        setDatasetChanged(true);
        return;
      }
      const saved = await api.preparationSource(datasetID, documentID, result.version, controller.signal);
      if (controller.signal.aborted) return;
      if (!saved.sha256 || (saved.upload && saved.upload.sha256 !== saved.sha256)) throw new Error('Could not verify the saved source. Refresh the dataset and try again.');
      setSource(saved);
      if (!draft.sourceInitialized) {
        const goal = saved.goal;
        updatePreparation({ model: saved.model ?? '', goal: goal === 'classification' || goal === 'numeric_prediction' || goal === 'text_generation' ? goal : 'question_answer' });
        updateDraft({ sourceInitialized: true });
      }
    })
      .catch((err) => { if (!controller.signal.aborted) setDatasetError(requestMessage(err, 'Could not load this dataset.')); })
      .finally(() => { if (!controller.signal.aborted) setDatasetLoading(false); });
    return () => controller.abort();
  }, [datasetID, documentID, baseVersion, datasetAttempt]);

  useEffect(() => {
    let cancelled = false;
    setCatalogLoading(true);
    setCatalogError('');
    api.listCatalog()
      .then((result) => { if (!cancelled) setCatalog(result); })
      .catch((err) => { if (!cancelled) setCatalogError(err instanceof Error ? err.message : 'Could not load preparation models'); })
      .finally(() => { if (!cancelled) setCatalogLoading(false); });
    return () => { cancelled = true; };
  }, [catalogAttempt]);

  useEffect(() => {
    if (originalInstructions !== null) return;
    const controller = new AbortController();
    setInstructionsLoading(true);
    setInstructionsError('');
    api.preparationInstructions(datasetID, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return;
        updatePreparation({ instructions: result.instructions });
        updateDraft({ originalInstructions: result.default_instructions });
      })
      .catch((err) => { if (!controller.signal.aborted) setInstructionsError(requestMessage(err, 'Could not load preparation instructions.')); })
      .finally(() => { if (!controller.signal.aborted) setInstructionsLoading(false); });
    return () => controller.abort();
  }, [datasetID, instructionsAttempt]);

  const readinessIssues: { message: string; field?: string }[] = [];
  if (documentsUploading) readinessIssues.push({ message: 'Wait for the document uploads.', field: 'fine-source' });
  else if (documentID && source && !matched) readinessIssues.push({ message: 'Reconnect the original file.', field: 'fine-source' });
  else if (!documentID && !uploaded.length) readinessIssues.push({ message: 'Choose at least one source document.', field: 'fine-source' });
  if (!documentID && uploadFailed.length) readinessIssues.push({ message: 'Remove documents that could not upload.', field: 'fine-source' });
  if (duplicates.size) readinessIssues.push({ message: 'Remove the duplicate document.', field: 'fine-source' });
  readinessIssues.push(...pageIssues);
  if (datasetLoading) readinessIssues.push({ message: 'Wait for the dataset to load.' });
  else if (datasetChanged || (datasetID && (datasetError || !selectedDataset))) readinessIssues.push({ message: 'Review the dataset.', field: 'fine-destination-section' });
  else if (!datasetID && !datasetName.trim()) readinessIssues.push({ message: 'Name the new dataset.', field: 'fine-dataset-name' });
  if (catalogLoading) readinessIssues.push({ message: 'Wait for preparation models to load.' });
  else if (catalogError || !preparationModelInstalled) readinessIssues.push({ message: catalogError ? 'Retry the preparation model catalog.' : 'Select a preparation model.', field: 'fine-model-section' });
  if (timeError) readinessIssues.push({ message: timeError, field: 'fine-time-limit' });
  if (goalError) readinessIssues.push({ message: goalError, field: 'fine-max-questions' });
  if (instructionsLoading) readinessIssues.push({ message: 'Wait for preparation instructions to finish loading.' });
  else if (originalInstructions === null) readinessIssues.push({ message: 'Retry loading preparation instructions.', field: 'fine-preparation-instructions' });
  if (instructionsTooLong) readinessIssues.push({ message: 'Keep preparation instructions within 2000 characters.', field: 'fine-preparation-instructions' });
  if (busy) readinessIssues.push({ message: 'Wait for the current operation to finish.' });
  const formErrors = [
    submissionError,
    documentID && datasetChanged && <>The dataset changed. <Link to={`/fine-tuning?${new URLSearchParams({ view: 'dataset', dataset: datasetID, version: String(selectedDataset?.version) })}`}>Open the latest version</Link> and choose a document again.</>,
    documentID && source && candidate && !matched && 'This file does not match the saved document. Choose the original file.',
    ...documents.filter((item) => item.error).map((item) => `${item.file.name}: ${item.error}`),
    ...(duplicates.size ? ['Remove the duplicate document.'] : []),
    ...pageIssues.map((issue) => issue.message),
    datasetNameTooLong && 'Dataset name is too long. Please enter a shorter name.',
    datasetError,
    catalogError && <>Could not load preparation models: {catalogError} <button className="prep-inline-link" type="button" onClick={() => setCatalogAttempt((attempt) => attempt + 1)}>Retry Catalog</button></>,
    timeError,
    goalError,
    instructionsTooLong && 'Preparation instructions must not exceed 2000 characters.',
    instructionsError && <>{instructionsError} {originalInstructions === null && <button className="prep-inline-link" type="button" disabled={instructionsLoading} onClick={() => setInstructionsAttempt((attempt) => attempt + 1)}>Retry instructions</button>}</>,
  ].filter(Boolean);
  const goToField = (id: string) => {
    const field = document.getElementById(id);
    field?.scrollIntoView({ block: 'center' });
    field?.focus({ preventScroll: true });
  };

  const start = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    pageTop.current?.scrollIntoView({ block: 'start' });
    if (!ready || busy || datasetPending.current) return;
    datasetPending.current = true;
    updateDraft({ busy: true });
    setDatasetError('');
    setInstructionsError('');
    try {
      const requestedInstructions = preparation.instructions;
      if (documentID) {
        const latest = await api.preparationDataset(datasetID);
        if (latest.version !== baseVersion || !latest.documents.some(doc => doc.id === documentID)) {
          setSelectedDataset(latest);
          setDatasetChanged(true);
          return;
        }
      }
      // One destination serves every document. It is created once, even across retries.
      let destination = selectedDataset;
      if (!destination && creation?.id) destination = await api.preparationDataset(creation.id);
      if (!destination) {
        const requestID = creation?.requestID ?? crypto.randomUUID();
        updateDraft({ creation: { requestID } });
        try {
          destination = await api.createPreparationDataset(datasetName.trim(), requestID);
          updateDraft({ creation: { requestID, id: destination.id } });
        } catch (err) {
          if (err instanceof ApiError && err.status >= 400 && err.status < 500 && err.status !== 408) {
            if (!creation || err.status === 400) updateDraft({ creation: undefined });
            throw err;
          }
          throw new Error('Could not confirm dataset creation. Check your connection and try again.');
        }
      }
      let instructions: string;
      try {
        const result = await api.savePreparationInstructions(destination.id, requestedInstructions);
        instructions = result.instructions;
      } catch (err) {
        setInstructionsError(`Could not save dataset instructions. Generation has not started. ${requestMessage(err, 'Try again.')}`);
        return;
      }
      // All documents share one preview and processing clock.
      const target = destination;
      const options = {
        ...preparation, instructions, target_dataset_id: target.id, base_version: target.version, preview_records: previewCount,
        time_limit_minutes: Number(timeLimit), max_questions: Number(maxQuestions),
      };
      const sources = documentID && savedDocument && matched ? [{
        key: uploaded[0]?.key ?? documentID, upload: matched,
        options: savedDocument.page_start ? { ...options, page_start: savedDocument.page_start, page_end: savedDocument.page_end } : options,
      }] : uploaded.map(item => {
        const range = ranges[item.key];
        const upload = item.upload!;
        return { key: item.key, upload, options: upload.format === '.pdf' && range?.use ? { ...options, page_start: Number(range.start), page_end: Number(range.end) } : options };
      });
      const runs = await startPreparations(DEFAULT_TRAINING_OPTIONS, sources);
      // A failed submission may have used an outdated version. Check the saved
      // version instead of guessing from the error message; refreshing stays manual.
      if (datasetID && !runs.length) {
        try {
          const latest = await api.preparationDataset(target.id);
          if (documentID) setSelectedDataset(latest);
          setDatasetChanged(latest.version !== target.version);
        } catch (err) {
          setDatasetError(requestMessage(err, 'Could not check the latest dataset.'));
        }
      }
      if (runs.length) {
        setDraft((current) => current?.key === draft.key ? null : current);
        if (!pageTop.current) return;
        showPreparation(runs[0], true);
      }
    } catch (err) {
      setDatasetError(err instanceof Error ? err.message : documentID ? 'Could not check the latest dataset.' : 'Could not create dataset.');
    } finally {
      datasetPending.current = false;
      updateDraft({ busy: false });
    }
  };

  // Every run opens on the dashboard's run screen.
  const showPreparation = (run: TrainingRun, replace = false) => setSearchParams({ preparation: run.workflow_id, run: run.run_id }, { replace });

  return (
    <div ref={pageTop} className="fine-page fine-preparing">
      <div className="page-header fine-page-header">
        <div>
          <h2 tabIndex={-1}>Fine-Tuning</h2>
        </div>
      </div>

      <div className="page-header-with-action prep-heading">
        <div>
          <Link className="prep-back" to={backToDataset || '/fine-tuning'}>← {backToDataset ? 'Back to dataset' : 'Dashboard'}</Link>
          <h2>{documentID ? 'Generate more records' : datasetID ? 'Add documents' : 'New dataset'}</h2>
          <p className="page-description">{documentID ? 'Generate new records from the same document and pages.' : datasetID ? `Choose documents to add to ${selectedDataset?.name ?? 'this dataset'}.` : 'Choose documents and where their records go.'}</p>
        </div>
        {documentID && !busy && <Link className="prep-back" to={backToDataset || '/fine-tuning'} replace onClick={cancelPreparation}>Cancel</Link>}
      </div>
      <div className="fine-setup-wrapper">
        <form className="fine-configure-view" onSubmit={start}>
          <div className="fine-preview-action-bar" aria-label={action}>
            <div id="fine-preview-requirements" className={formErrors.length ? 'fine-preview-errors' : ready && !busy ? 'fine-preview-ready' : 'fine-preview-requirements'} aria-live={formErrors.length ? 'assertive' : 'polite'}>
              {formErrors.length > 0 ? formErrors.map((error, index) => <p key={index}>{error}</p>)
                : <strong>{ready && !busy ? `Ready to ${action.toLowerCase()}` : readinessIssues.length ? `${readinessIssues.length} ${readinessIssues.length === 1 ? 'requirement' : 'requirements'} remaining` : 'Complete the steps to start preparation.'}</strong>}
              {!formErrors.length && readinessIssues.length > 0 && <div className="fine-preview-remaining">
                {readinessIssues.map((issue) => issue.field
                  ? <button key={issue.message} className="fine-readiness-link" type="button" onClick={() => goToField(issue.field!)}>{issue.message}</button>
                  : <span key={issue.message}>{issue.message}</span>)}
              </div>}
            </div>
            <button className="btn btn-primary" type="submit" aria-describedby="fine-preview-requirements" disabled={!ready || busy}>{submitting ? 'Submitting…' : action}</button>
          </div>
          <div className="fine-preparation-fields">
          <section className="fine-panel fine-configure-intro" id="fine-source" tabIndex={-1}>
            {documentID ? <>
              <div className="fine-panel-heading"><div><span>Step 1</span><h3>Source document</h3></div></div>
              {savedDocument && !datasetChanged && <div className="fine-doc fine-doc-head">
                <div><strong>{savedDocument.name}</strong><span className="fine-doc-state">{savedDocument.page_start ? `Pages ${savedDocument.page_start}–${savedDocument.page_end}` : 'Entire document'} · {count(savedDocument.record_count, 'existing record')}</span></div>
                {matched && <span className="fine-status fine-status-completed">{source?.upload ? 'Stored' : 'File matched'}</span>}
              </div>}
              {source && !matched && !datasetChanged && <>
                <p className="fine-action-note">The original upload is unavailable. Reconnect the same file to use its saved pages.</p>
                <input ref={preparedInput} hidden type="file" accept=".pdf,.docx,.md,.txt" aria-label="Original file" disabled={busy || documentsUploading} onChange={event => {
                  const file = event.target.files?.[0];
                  if (!file) return;
                  for (const item of documents) removeSource(item.key);
                  addDocuments([file]);
                  event.currentTarget.value = '';
                }} />
                <div className="fine-actions"><button className="btn btn-secondary" type="button" disabled={busy || documentsUploading} onClick={() => preparedInput.current?.click()}>{documentsUploading ? 'Checking file…' : 'Reconnect file'}</button></div>
              </>}
            </> : <>
            <div className="fine-panel-heading">
              <div><span>Step 1</span><h3><FieldLabel htmlFor="fine-prepared-dataset" tooltipKey="fineTuningSource">Source documents</FieldLabel><span className={`fine-status ${uploaded.length && !documentsUploading ? 'fine-status-completed' : 'fine-status-stopped'}`}>{documentsUploading ? 'Uploading…' : uploaded.length ? count(uploaded.length, 'document') : 'Document needed'}</span></h3></div>
            </div>
            <p className="fine-panel-copy">Choose one or more PDF, DOCX, Markdown, or text documents. Moxie prepares them together.</p>
            <div className="form-group fine-file-field">
              <input ref={preparedInput} className="fine-hidden-input" id="fine-prepared-dataset" type="file" multiple accept=".pdf,.docx,.md,.txt" disabled={busy} onChange={(event) => {
                const files = [...(event.target.files ?? [])];
                if (files.length) {
                  addDocuments(files);
                }
                event.currentTarget.value = '';
              }} />
            </div>
            <>
              <div className="fine-actions">
                <button className={`btn ${documents.length ? 'btn-secondary' : 'btn-primary'}`} type="button" disabled={busy} onClick={() => preparedInput.current?.click()}>{documents.length ? 'Add documents' : 'Choose documents'}</button>
                {documentsUploading && <button className="btn btn-danger" type="button" onClick={cancelPreparation}>Cancel uploads</button>}
              </div>
              {documents.length > 0 && <ul className="fine-doc-list" aria-label="Source documents">
                {documents.map((item, index) => {
                  const range = ranges[item.key] ?? { use: false, start: '', end: '' };
                  const setRange = (change: Partial<typeof range>) => updateDraft({ ranges: { ...ranges, [item.key]: { ...range, ...change } } });
                  const errors = rangeErrors(item.key);
                  const pdf = item.upload?.format === '.pdf';
                  const state = item.upload ? 'stored' : item.error ? 'failed' : 'uploading';
                  return <li key={item.key} className="fine-doc">
                    <div className="fine-doc-head">
                      <div><strong>{item.file.name}</strong><span className={`fine-doc-state fine-doc-${state}`}>{item.upload ? `Stored · ${(item.upload.size_bytes / 1024).toFixed(1)} KiB` : item.error ? 'Not uploaded' : 'Uploading…'}</span></div>
                      <button className="btn btn-secondary" type="button" disabled={busy} aria-label={`Remove ${item.file.name}`} onClick={() => {
                        removeSource(item.key);
                        const { [item.key]: _, ...rest } = ranges;
                        updateDraft({ ranges: rest });
                      }}>Remove</button>
                    </div>
                    {item.upload && <div className="fine-doc-pages" role="group" aria-label={`Pages of ${item.file.name}`}>
                      <span className="fine-doc-pages-label">Pages<ParamTooltip tooltipKey="fineTuningPageStart" /></span>
                      {pdf ? <>
                        <div className="fine-doc-toggle">
                          <label><input type="radio" name={`fine-pages-${index}`} checked={!range.use} disabled={busy} onChange={() => setRange({ use: false })} />All pages</label>
                          <label><input type="radio" name={`fine-pages-${index}`} checked={range.use} disabled={busy} onChange={() => setRange({ use: true })} />Page range</label>
                        </div>
                        {range.use && <span className="fine-doc-range">
                          <input id={`fine-page-start-${index}`} className="form-input" type="text" inputMode="numeric" pattern="[0-9]*" autoComplete="off" required placeholder="First" aria-label={`First page of ${item.file.name}`} value={range.start} disabled={busy} aria-invalid={!!errors.start} onChange={(event) => setRange({ start: event.target.value })} />
                          <span aria-hidden="true">to</span>
                          <input id={`fine-page-end-${index}`} className="form-input" type="text" inputMode="numeric" pattern="[0-9]*" autoComplete="off" required placeholder="Last" aria-label={`Last page of ${item.file.name}, inclusive`} value={range.end} disabled={busy} aria-invalid={!!errors.end} onChange={(event) => setRange({ end: event.target.value })} />
                        </span>}
                      </> : <span className="fine-doc-muted">Whole document · page ranges apply to PDFs</span>}
                    </div>}
                  </li>;
                })}
              </ul>}
              {pdfs.length > 0 && <p className="fine-action-note">Use PDF viewer page numbers, not printed labels. The original files are unchanged.</p>}
            </>
            </>}
          </section>

          <section className="fine-panel" id="fine-destination-section" tabIndex={-1} aria-label="Save to dataset">
              <div className="fine-panel-heading"><div><span>Step 2</span><h3>{datasetID ? 'Adding to dataset' : <FieldLabel htmlFor="fine-dataset-name" tooltipKey="fineTuningDatasetName">Name your dataset</FieldLabel>}</h3></div></div>
              {!datasetID && <div className="form-group">
                <input id="fine-dataset-name" className="form-input" required placeholder="Enter a dataset name" value={datasetName} disabled={busy || !!creation} aria-invalid={datasetNameTooLong || (!!datasetName && !datasetName.trim())} onChange={(event) => updateDraft({ datasetName: event.target.value })} />
              </div>}
              {datasetID && selectedDataset && <div className="fine-dataset-ready">
                <div><strong>{selectedDataset.name}</strong><span>{count(selectedDataset.documents.length, 'document')} · {count(selectedDataset.record_count, 'record')} · version {selectedDataset.version}</span></div>
              </div>}
              {datasetLoading && <p role="status">Loading dataset…</p>}
              {datasetID && !datasetLoading && !datasetError && !selectedDataset && <p className="fine-error" role="alert">This dataset is unavailable. <Link to="/fine-tuning">Return to the dashboard</Link></p>}
              {datasetID && (datasetError || (!documentID && datasetChanged)) && <div className="fine-actions"><button className="btn btn-secondary" type="button" disabled={busy || datasetLoading} onClick={() => setDatasetAttempt((value) => value + 1)}>Refresh dataset</button></div>}
              {selectedDataset && <div className="fine-recipe-details">
                <p className="fine-action-note"><strong>{selectedDataset.record_count} existing records stay as they are.</strong> {documentID ? 'New records are saved in a new version without adding another document.' : 'Only the documents above are prepared, and their records are saved together as a new version.'} Version {selectedDataset.version} stays available.</p>
              </div>}
          </section>

          <section className="fine-panel fine-preparation-settings" id="fine-settings" aria-label="Preparation settings">
              <div className="fine-panel-heading"><div><span>Step 3</span><h3>Preparation settings</h3></div></div>
              {catalogLoading && <p role="status">Loading preparation models…</p>}
              {!catalogLoading && !catalogError && preparationModels.length === 0 && <p role="status">No installed, validated chat models were reported by the Catalog. Multimodal chat models are supported; standalone MTP drafters, projectors, embedding, reranking, speech, and decision models are excluded. Whisper and Stable Diffusion models are not chat models. Check model installation and validation in the Catalog, then select Refresh Catalog.</p>}
              <div className="form-group" id="fine-model-section" tabIndex={-1}>
                <FieldLabel htmlFor="fine-preparation-model" tooltipKey="fineTuningPreparationModel">Preparation model (required)</FieldLabel>
                <div className="fine-model-picker">
                <select id="fine-preparation-model" className="form-input" required value={preparationModelInstalled ? preparation.model : ''} disabled={busy || catalogLoading || !!catalogError || (!!documentID && !source)} onChange={(event) => updatePreparation({ model: event.target.value })}>
                  <option value="">Select a preparation model</option>
                  {preparationModels.map((model) => <option key={model.id} value={model.id}>{model.id} · Installed</option>)}
                </select>
                <button className="btn btn-secondary" type="button" disabled={busy || catalogLoading} onClick={() => setCatalogAttempt((attempt) => attempt + 1)}>Refresh Catalog</button>
                </div>
              </div>
              <div className="fine-preparation-options">
              <div className="form-group">
                <FieldLabel htmlFor="fine-preparation-goal" tooltipKey="fineTuningGoal">Preparation goal</FieldLabel>
                <select id="fine-preparation-goal" className="form-input" value={preparation.goal} disabled={busy || (!!documentID && !source)} onChange={(event) => updatePreparation({ goal: event.target.value as PreparationOptions['goal'] })}>
                  <option value="question_answer">Question answering</option>
                  <option value="classification">Classification</option>
                  <option value="numeric_prediction">Numeric prediction</option>
                  <option value="text_generation">Text generation</option>
                </select>
              </div>
              <div className="form-group fine-preview-count">
                <FieldLabel htmlFor="fine-preview-review" tooltipKey="fineTuningPreviewCount">Preview review</FieldLabel>
                <label className="fine-review-choice"><input id="fine-preview-review" type="checkbox" checked={!preparation.skip_review} disabled={busy} onChange={(event) => updatePreparation({ skip_review: !event.target.checked })} />
                  {previewCount < 20 ? `Review ${count(previewCount, 'new record')}` : 'Review the first 20 records'}
                </label>
              </div>
              </div>
              <div className="fine-preparation-options">
              <div className="form-group">
                <FieldLabel htmlFor="fine-time-limit" tooltipKey="fineTuningProcessingTime">Processing time (minutes)</FieldLabel>
                <input id="fine-time-limit" className="form-input" type="text" inputMode="numeric" autoComplete="off" required value={timeLimit} disabled={busy} aria-invalid={!!timeError} aria-describedby="fine-cap-help fine-preview-requirements" onChange={(event) => updateDraft({ timeLimit: event.target.value })} />
              </div>
              <div className="form-group">
                <FieldLabel htmlFor="fine-max-questions" tooltipKey="fineTuningMaxQuestions">{datasetID ? 'Additional record goal (optional)' : 'Record goal (optional)'}</FieldLabel>
                <input id="fine-max-questions" className="form-input" type="text" inputMode="numeric" autoComplete="off" data-lpignore="true" placeholder="No goal" value={maxQuestions} disabled={busy} aria-invalid={!!goalError} aria-describedby="fine-cap-help fine-preview-requirements" onChange={(event) => updateDraft({ maxQuestions: event.target.value })} />
              </div>
              </div>
              <p id="fine-cap-help" className="fine-action-note">Preparation pauses when time runs out. Add time to resume.{previewCount === 20 && ' Pace appears after 20 new verified records.'}{selectedDataset && hasGoal && !goalError ? ` Projected total: ${selectedDataset.training_records + Number(maxQuestions)} records.` : ''}</p>

              <div className="form-group fine-preparation-instructions">
                <FieldLabel htmlFor="fine-preparation-instructions" tooltipKey="fineTuningDatasetInstructions">Preparation instructions</FieldLabel>
                <textarea id="fine-preparation-instructions" className="form-input" rows={7} value={preparation.instructions} disabled={busy || instructionsLoading || originalInstructions === null} aria-describedby="fine-instructions-status" aria-invalid={instructionsTooLong} onChange={(event) => updatePreparation({ instructions: event.target.value })} />
                <div className="fine-actions">
                  <button className="btn btn-secondary" type="button" disabled={busy || instructionsLoading || originalInstructions === null || preparation.instructions === originalInstructions} onClick={() => { if (originalInstructions !== null) updatePreparation({ instructions: originalInstructions }); }}>Reset to original prompt</button>
                  <span id="fine-instructions-status" className="fine-action-note" role="status">{instructionsLoading ? 'Loading instructions…' : 'Instructions are saved when you start generation.'}</span>
                  <button className="prep-inline-link fine-back-to-top" type="button" onClick={() => {
                    pageTop.current?.querySelector('h2')?.focus({ preventScroll: true });
                    pageTop.current?.scrollIntoView({ block: 'start', behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth' });
                  }}><svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M12 19V5m-6 6 6-6 6 6" /></svg><span>Back to top</span></button>
                </div>
              </div>
            </section>

          </div>
        </form>
      </div>
    </div>
  );
}
