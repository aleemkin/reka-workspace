import { setIcon } from 'obsidian';
import { aiProblem, interruptedAiRequest } from '../../api/learning-ai';
import { action, copyAction, iconLabel } from '../ui';

export interface AnswerPrompt { title: string; question: string; conceptId?: string }

export interface AnswerActions {
  read: (attempt: string) => void;
  openSource: (path: string) => void;
  showLearningStatus: (path: string, conceptId?: string) => void;
  showConcept?: (conceptId: string, notePath?: string, title?: string) => void;
  openInTab?: (attempt: string, title: string) => void;
  report: (id: string) => Promise<void>;
  chat: (id: string, title: string, attemptId?: string, notePath?: string, conceptId?: string) => void;
  recover: () => void;
  openSettings?: () => void;
  rerecord: (attempt: string) => void;
}

const providerConfigBlockedReasons = new Set([
  'chatgpt_connection_required',
  'chatgpt_reconnect_required',
  'chatgpt_usage_limit',
  'custom_api_key_required',
  'custom_api_key_rejected',
  'custom_api_usage_limit',
  'custom_api_model_unavailable',
  'model_unavailable',
  'reasoning_unavailable',
]);

export function answerNoteTitle(result: Record<string, unknown>, prompt?: AnswerPrompt): string {
  return stringValue(result.source_path).split('/').pop()?.replace(/\.md$/i, '') || prompt?.title || stringValue(result.note_title) || 'Spoken answer';
}

export function answerState(result: Record<string, unknown>): 'ready' | 'attention' | 'pending' {
  return result.completed ? 'ready' : result.status === 'failed' || result.blocked_reason ? 'attention' : 'pending';
}

export function answerStatus(result: Record<string, unknown>): string {
  if (result.completed) return 'Feedback ready';
  if (result.can_rerecord) return 'Record your answer again';
  if (result.status === 'failed') return 'Feedback unavailable';
  if (result.blocked_reason) return 'Grading paused';
  return transcriptionFinished(result) ? 'Preparing report…' : 'Transcribing answer…';
}

export function feedbackTitle(result: Record<string, unknown>): string {
  switch (result.overall) {
    case 'correct': return 'Strong recall';
    case 'partially_correct': return 'Partly recalled';
    case 'incorrect': return 'Worth revisiting';
    case 'no_answer': return 'No answer recorded';
    default: return 'Your feedback';
  }
}

export function ratingLabel(rating: unknown): string {
  switch (rating) {
    case 1: return '1 / 4 · Again';
    case 2: return '2 / 4 · Hard';
    case 3: return '3 / 4 · Good';
    case 4: return '4 / 4 · Easy';
    default: return typeof rating === 'number' ? `${rating} / 4` : '';
  }
}

export function renderAnswer(card: HTMLDetailsElement, id: string, result: Record<string, unknown>, prompt: AnswerPrompt | undefined,
  handlers: AnswerActions): void {
  const newFeedback = result.completed && !card.querySelector('.reka-grading');
  const openSections = new Set(Array.from(card.querySelectorAll<HTMLDetailsElement>('details[open]'), section => section.className));
  const active = card.ownerDocument.activeElement;
  const hadFocus = card.contains(active);
  const focusId = active instanceof HTMLElement ? active.dataset.rekaFocus : undefined;
  card.empty();
  card.dataset.answerState = answerState(result);
  if (result.completed && typeof result.overall === 'string') {
    card.dataset.verdict = result.overall;
  } else {
    delete card.dataset.verdict;
  }

  const source = stringValue(result.source_path);
  const noteTitle = answerNoteTitle(result, prompt);
  const question = prompt?.question;
  const header = card.createEl('summary', { cls: 'reka-answer-heading' });
  if (question) {
    const sourceLabel = header.createSpan({ cls: 'reka-icon-label reka-answer-source' });
    setIcon(sourceLabel.createSpan({ cls: 'reka-icon', attr: { 'aria-hidden': 'true' } }), 'file-text');
    sourceLabel.createSpan({ text: noteTitle });
  }
  header.createSpan({ cls: 'reka-answer-title', text: question || noteTitle });
  header.createSpan({ cls: 'reka-answer-state', text: result.completed ? feedbackTitle(result) : answerStatus(result) });
  const body = card.createDiv({ cls: 'reka-answer-body' });

  const spokenFeedback = stringValue(result.feedback_spoken);
  const feedback = spokenFeedback || stringValue(result.explanation);
  const state = answerState(result);
  const pending = state === 'pending';
  const transcribed = transcriptionFinished(result);

  if (pending) {
    renderPipelineSteps(body, result, transcribed);
  }

  const transcript = body.createEl('section', { cls: 'reka-transcript' });
  const transcriptHead = transcript.createDiv({ cls: 'reka-section-heading' });
  transcriptHead.createEl('h3', { text: 'Your transcript' });
  const words = stringValue(result.transcript);
  if (words) copyAction(transcriptHead, () => words, 'Copy', 'copy-transcript');
  transcript.createEl('p', {
    text: words || (transcribed || !pending ? 'No transcript available.' : 'Transcribing your recording…'),
    cls: words ? 'reka-transcript-words' : pending && !transcribed ? 'reka-stage-loader' : 'reka-help',
  });

  const report = body.createEl('section', { cls: 'reka-answer-report' });
  report.createEl('h3', { text: 'Grading report' });
  if (!result.completed) {
    if (pending) {
      report.createEl('p', {
        text: transcribed ? 'Checking your answer against the rubric…' : 'Waiting for the transcript.',
        cls: transcribed ? 'reka-stage-loader' : 'reka-help',
        attr: { role: 'status' },
      });
    } else {
      const blocked = stringValue(result.blocked_reason);
      const notice = report.createDiv({ cls: 'reka-report-notice', attr: { role: 'status' } });
      notice.createEl('strong', { text: answerStatus(result) });
      const detail = result.can_rerecord
        ? 'The audio recording could not be processed. Record your answer again to continue.'
        : (aiProblem(blocked) ?? (result.status === 'failed'
          ? 'Grading could not be completed for this recording.'
          : 'Waiting to resume grading.'));
      notice.createEl('p', { text: detail });

      const recoveryActions = report.createDiv({ cls: 'reka-actions reka-answer-recovery-actions' });
      if (result.can_rerecord) {
        action(recoveryActions, 'Record again', () => handlers.rerecord(id), { primary: true, icon: 'mic', focus: 'rerecord' });
      }
      if (blocked && providerConfigBlockedReasons.has(blocked) && handlers.openSettings) {
        action(recoveryActions, 'Open AI settings', handlers.openSettings, { icon: 'settings-2', focus: 'open-ai-settings' });
      }
    }
  } else {
    const metrics = report.createEl('dl', { cls: 'reka-answer-metrics' });
    const metric = (label: string, value: string) => {
      const cell = metrics.createDiv();
      cell.createEl('dt', { text: label });
      cell.createEl('dd', { text: value });
    };
    if (result.overall) metric('Verdict', feedbackTitle(result));
    if (typeof result.coverage === 'number') metric('Weighted coverage', result.coverage.toLocaleString(undefined, { style: 'percent', maximumFractionDigits: 1 }));
    if (typeof result.rating === 'number') metric('Recall rating', ratingLabel(result.rating));
    if (feedback) report.createEl('p', { text: feedback, cls: 'reka-feedback-text' });
    const notices: Record<string, string> = {
      source: 'Part of your answer contradicts the source note.',
      self: 'Two statements in your answer contradict each other.',
    };
    const contradiction = notices[stringValue(result.contradiction_kind)];
    if (contradiction) report.createEl('p', { cls: 'reka-report-notice', text: contradiction });
    if (result.needs_review) {
      const note = report.createDiv({ cls: 'reka-report-notice' });
      note.createEl('strong', { text: 'Grading may need review' });
      const reasons: Record<string, string> = {
        low_judge_confidence: 'The grader had low confidence in this result.',
        borderline_coverage: 'Coverage was close to a grading threshold.',
        evidence_not_found_in_transcript: 'The grader could not verify a cited quote in your transcript.',
      };
      const reason = stringValue(result.needs_review_reason);
      if (reason) note.createEl('p', { text: reasons[reason] || reason.replaceAll('_', ' ') });
    }
  }

  const review = record(result.review);
  if (typeof review.reviewed_at === 'number' && typeof review.interval_days === 'number') {
    const due = new Date(review.reviewed_at + review.interval_days * 86_400_000);
    if (Number.isFinite(due.getTime())) iconLabel(report, `Next review ${due.toLocaleDateString(undefined, { dateStyle: 'medium' })}`, 'calendar-days');
  }

  const evaluationId = result.completed ? stringValue(result.id) : '';
  const conceptId = prompt?.conceptId || stringValue(result.concept_id);
  const interrupted = result.blocked_reason === interruptedAiRequest;
  if (source || feedback || evaluationId || interrupted || conceptId || handlers.openInTab) {
    const actions = body.createDiv({ cls: 'reka-actions' });
    if (evaluationId) {
      action(actions, 'Ask a follow-up', () => handlers.chat(evaluationId, question || noteTitle, id, source || undefined, conceptId || undefined),
        { primary: true, icon: 'message-square', focus: 'follow-up' });
    }
    if (conceptId && handlers.showConcept) {
      action(actions, 'Read concept', () => handlers.showConcept!(conceptId, source || undefined), {
        icon: 'lightbulb', focus: 'read-concept',
      });
    }
    if (source) action(actions, 'Open source note', () => handlers.openSource(source), { icon: 'file-text', focus: 'source' });
    if (source) action(actions, 'Note concepts', () => handlers.showLearningStatus(source, conceptId || undefined), { icon: 'graduation-cap', focus: 'learning-status' });
    if (handlers.openInTab) {
      action(actions, 'Open in tab', () => handlers.openInTab!(id, question || noteTitle), { icon: 'arrow-up-right', subtle: true, focus: 'open-answer-tab' });
    }
    if (interrupted) action(actions, 'Review interrupted request', handlers.recover, { icon: 'rotate-cw', focus: 'ai-recovery' });
    const attempt = stringValue(result.attempt_id) || id;
    if (feedback && attempt) action(actions, 'Read feedback', () => handlers.read(attempt), { icon: 'volume-2', focus: 'read-feedback' });
  }

  if (result.completed) {
    const grading = body.createEl('details', { cls: 'reka-grading' });
    grading.open = openSections.has(grading.className) || (newFeedback === true && ['incorrect', 'partially_correct'].includes(String(result.overall)));
    grading.createEl('summary', { text: 'Grading details', attr: { 'data-reka-focus': 'grading' } });
    const detail = decoded(result.detail);
    const points = Array.isArray(detail) ? detail.map(record) : [];
    const rubric = Array.isArray(result.rubric) ? result.rubric.map(record) : [];
    const idOf = (item: Record<string, unknown>) => stringValue(item.id ?? item.ID);
    const scores = new Map(points.map(point => [idOf(point), point]));
    const criteria = new Set(rubric.map(idOf));
    const rows = [...rubric, ...points.filter(point => !criteria.has(idOf(point)))];
    if (rows.length) {
      const list = grading.createEl('ul', { cls: 'reka-rubric' });
      for (const row of rows) {
        const point = scores.get(idOf(row)) ?? {};
        const criterion = stringValue(row.text ?? row.Text);
        const verdict = stringValue(point.verdict ?? point.Verdict ?? point.status);
        const evidence = stringValue(point.evidence ?? point.Evidence ?? point.quote);
        const label = ({ hit: 'Covered', correct: 'Covered', partial: 'Partly covered', miss: 'Missed' } as Record<string, string>)[verdict];
        if (!criterion && !evidence) continue;
        const item = list.createEl('li');
        const required = (row.required ?? row.Required) === true;
        if (required && verdict === 'miss') item.addClass('reka-required-miss');
        item.createEl('strong', { text: [required ? 'Required' : '', label || 'Unscored'].filter(Boolean).join(' · ') });
        if (criterion) item.createEl('p', { text: criterion });
        if (evidence && !(result.needs_review_reason === 'evidence_not_found_in_transcript' && verdict === 'miss')) item.createEl('blockquote', { text: evidence });
      }
    }
    const meta = record(decoded(result.generation_metadata));
    const usage = record(decoded(result.usage));
    const values = [
      ['Grading model', meta.actual_model || result.model || meta.selected_model], ['Reasoning', meta.reasoning],
      ['Input tokens', usage.input_tokens ?? meta.input_tokens], ['Output tokens', usage.output_tokens ?? meta.output_tokens],
    ].filter(([, value]) => typeof value === 'number' || (typeof value === 'string' && value.length));
    if (values.length) {
      const technical = body.createEl('details', { cls: 'reka-technical' });
      technical.open = openSections.has(technical.className);
      technical.createEl('summary', { text: 'Technical details', attr: { 'data-reka-focus': 'technical' } });
      const list = technical.createEl('dl', { cls: 'reka-answer-metrics' });
      for (const [label, value] of values) {
        const cell = list.createDiv();
        cell.createEl('dt', { text: String(label) });
        cell.createEl('dd', { text: typeof value === 'number' ? value.toLocaleString() : String(value) });
      }
    }
    if (typeof result.id === 'string' && result.id) {
      const evalId = result.id;
      const status = grading.createEl('p', { cls: 'reka-help', attr: { role: 'status' } });
      const button = action(grading, 'Report a problem', () => {
        button.disabled = true;
        void handlers.report(evalId).then(() => { status.textContent = 'Report saved.'; }, error => {
          status.textContent = error instanceof Error ? error.message : 'Couldn’t send the report. Try again.';
          button.disabled = false;
        });
      }, { focus: 'flag' });
    }
  }
  if (hadFocus) {
    const replacement = Array.from(card.querySelectorAll<HTMLElement>('[data-reka-focus]'))
      .find(element => !!focusId && element.dataset.rekaFocus === focusId);
    (replacement ?? header).focus({ preventScroll: true });
  }
}

function renderPipelineSteps(parent: HTMLElement, result: Record<string, unknown>, transcribed: boolean): void {
  const stage = String(result.pipeline_state ?? '');
  const evaluating = transcribed || stage === 'evaluating' || stage === 'evaluated';
  const steps = parent.createEl('ol', { cls: 'reka-pipeline-steps', attr: { 'aria-label': 'Processing progress' } });
  const items: [string, 'done' | 'active' | 'waiting'][] = [
    ['Recorded', 'done'],
    ['Transcribing', transcribed ? 'done' : 'active'],
    ['Grading', evaluating ? 'active' : 'waiting'],
  ];
  for (const [label, state] of items) {
    const li = steps.createEl('li', { text: label });
    li.dataset.step = state;
  }
}

function record(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {};
}

function stringValue(value: unknown): string { return typeof value === 'string' ? value : ''; }

function decoded(value: unknown): unknown {
  if (typeof value !== 'string') return value;
  try { return JSON.parse(value); } catch { return undefined; }
}

function transcriptionFinished(result: Record<string, unknown>): boolean {
  return !!result.completed || !!result.transcript || ['transcribed', 'evaluating', 'evaluated'].includes(String(result.pipeline_state));
}
