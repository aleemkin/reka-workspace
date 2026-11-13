import 'dart:convert';

typedef Json = Map<String, dynamic>;
Json object(dynamic v) => v is Map ? Map<String, dynamic>.from(v) : {};
List<dynamic> array(dynamic v) {
  if (v is String) {
    try {
      v = jsonDecode(v);
    } catch (_) {
      return [];
    }
  }
  return v is List ? v : [];
}

int integer(dynamic v, [int fallback = 0]) =>
    v is num ? v.toInt() : int.tryParse('$v') ?? fallback;
double decimal(dynamic v, [double fallback = 0]) =>
    v is num ? v.toDouble() : double.tryParse('$v') ?? fallback;
DateTime? date(dynamic v) =>
    integer(v) > 0 ? DateTime.fromMillisecondsSinceEpoch(integer(v)) : null;
String ratingName(int n) => switch (n) {
  1 => 'Again',
  2 => 'Hard',
  3 => 'Good',
  4 => 'Easy',
  _ => 'Pending',
};
String relativeTime(DateTime? d) {
  if (d == null) return 'Not available';
  final elapsed = DateTime.now().difference(d);
  if (elapsed.inSeconds < 60) return 'just now';
  if (elapsed.inMinutes < 60) return '${elapsed.inMinutes}m ago';
  if (elapsed.inHours < 24) return '${elapsed.inHours}h ago';
  return '${elapsed.inDays}d ago';
}

String inr(int units, {int precision = 2}) {
  final sign = units < 0 ? '-' : '';
  final raw = units.abs().toString().padLeft(9, '0');
  final cut = raw.length - 8;
  return '$sign₹${raw.substring(0, cut)}.${raw.substring(cut, cut + precision)}';
}

class UserProfile {
  const UserProfile({
    required this.id,
    required this.name,
    required this.email,
    this.avatarUrl = '',
  });
  final String id, name, email, avatarUrl;
  factory UserProfile.fromJson(Json j) => UserProfile(
    id: j['id'] ?? '',
    name: j['name'] ?? '',
    email: j['email'] ?? '',
    avatarUrl: j['avatar_url'] ?? '',
  );
  Json toJson() => {
    'id': id,
    'name': name,
    'email': email,
    'avatar_url': avatarUrl,
  };
}

class StudyNote {
  const StudyNote(
    this.title,
    this.body,
    this.concepts, {
    this.enrolled = true,
    this.importance = 'core',
    this.markedForReview = false,
    this.lifecycle = 'active',
    this.knowledgeState = 'unseen',
    this.sourcePath,
    this.noteId,
    this.wordCount,
    this.updatedAt,
    this.revisionId,
  });
  final String title, body, importance, lifecycle, knowledgeState;
  final String? sourcePath, noteId, revisionId;
  final int concepts;
  final int? wordCount;
  final DateTime? updatedAt;
  final bool enrolled, markedForReview;
  String get path => sourcePath ?? '$title.md';
  String get id => noteId ?? path;
  factory StudyNote.fromJson(Json j, {int concepts = 0}) => StudyNote(
    j['title'] ?? '',
    j['content'] ?? '',
    concepts,
    noteId: j['id'],
    sourcePath: j['path'],
    enrolled: j['enrolled'] == true,
    importance: j['importance'] ?? 'core',
    lifecycle: j['lifecycle'] ?? 'active',
    knowledgeState: j['knowledge_state'] ?? 'unseen',
    markedForReview: j['marked_for_review_at'] != null,
    updatedAt: date(j['updated_at']),
    revisionId: j['current_revision_id'],
    wordCount: j['word_count'] == null ? null : integer(j['word_count']),
  );
  StudyNote copyWith({
    bool? enrolled,
    String? importance,
    bool? markedForReview,
    String? lifecycle,
    int? concepts,
    NoteContent? content,
  }) => StudyNote(
    title,
    content?.markdown ?? body,
    concepts ?? this.concepts,
    enrolled: enrolled ?? this.enrolled,
    importance: importance ?? this.importance,
    markedForReview: markedForReview ?? this.markedForReview,
    lifecycle: lifecycle ?? this.lifecycle,
    knowledgeState: knowledgeState,
    sourcePath: sourcePath,
    noteId: noteId,
    wordCount: content?.wordCount ?? wordCount,
    updatedAt: content?.updatedAt ?? updatedAt,
    revisionId: content?.revision ?? revisionId,
  );
}

class Vault {
  Vault({
    required this.id,
    required this.name,
    this.description = '',
    this.symbol = 'book',
    required List<StudyNote> notes,
    this.due = 0,
    this.colorIndex = 0,
    String? obsidianVaultName,
  }) : obsidianVaultName = obsidianVaultName ?? name,
       notes = List.of(notes);
  final String id, name, description, symbol, obsidianVaultName;
  final List<StudyNote> notes;
  int due;
  final int colorIndex;
  bool libraryLoaded = false;
  List<StudyNote> get activeNotes =>
      notes.where((n) => n.lifecycle == 'active').toList();
  int get concepts => activeNotes.fold(0, (s, n) => s + n.concepts);
  factory Vault.fromJson(Json j) => Vault(
    id: j['id'] ?? '',
    name: j['name'] ?? 'Untitled vault',
    notes: [],
    obsidianVaultName: j['obsidian_vault_name'] ?? j['name'],
  );
}

class LearningSettings {
  double retention = 90, dailyConcepts = 10;
  String model = 'Balanced';
  bool practiceAhead = true;
  String language = 'auto',
      timezone = 'UTC',
      feedbackMode = 'deferred',
      fsrsVersion = 'fsrs6',
      fsrsParams = '';
  int newEveryNReviews = 3,
      cooldownMinutes = 10,
      relearnMinutes = 10,
      maxIntervalDays = 365,
      dayStartHour = 4;
  factory LearningSettings.fromJson(Json j) {
    final s = LearningSettings();
    s.retention = decimal(j['desired_retention'], .9) * 100;
    s.dailyConcepts = decimal(j['new_concepts_per_day'], 10);
    s.model = switch (j['model_mode']) {
      'starter' => 'Starter',
      'flagship' => 'Flagship',
      _ => 'Balanced',
    };
    s.practiceAhead = j['allow_practice_ahead'] == true;
    s.language = j['language'] ?? 'auto';
    s.timezone = j['timezone'] ?? 'UTC';
    s.feedbackMode = j['default_feedback_mode'] ?? 'deferred';
    s.fsrsVersion = j['fsrs_version'] ?? 'fsrs6';
    s.fsrsParams = j['fsrs_params'] ?? '';
    s.newEveryNReviews = integer(j['new_every_n_reviews'], 3);
    s.cooldownMinutes = integer(j['concept_cooldown_min'], 10);
    s.relearnMinutes = integer(j['relearn_delay_min'], 10);
    s.maxIntervalDays = integer(j['max_interval_days'], 365);
    s.dayStartHour = integer(j['day_start_hour'], 4);
    return s;
  }
  LearningSettings();
  Json toJson() => {
    'desired_retention': retention / 100,
    'new_concepts_per_day': dailyConcepts.round(),
    'model_mode': model.toLowerCase(),
    'allow_practice_ahead': practiceAhead,
    'language': language,
    'timezone': timezone,
    'default_feedback_mode': feedbackMode,
    'fsrs_version': fsrsVersion,
    'fsrs_params': fsrsParams,
    'new_every_n_reviews': newEveryNReviews,
    'concept_cooldown_min': cooldownMinutes,
    'relearn_delay_min': relearnMinutes,
    'max_interval_days': maxIntervalDays,
    'day_start_hour': dayStartHour,
  };
  LearningSettings copy() => LearningSettings.fromJson(toJson());
}

class StudyConcept {
  const StudyConcept(
    this.title,
    this.statement,
    this.source, {
    this.id = '',
    this.sourceNoteId,
    this.sourcePath,
    this.due = false,
    this.kind = 'fact',
    this.importance = 'core',
    this.keyTerms = const [],
    this.missingPrerequisites = const [],
    this.sourceQuote,
    this.stability = 0,
    this.difficulty = 0,
    this.repetitions = 0,
    this.lapses = 0,
    this.dueAt,
    this.activeMisconception = false,
    this.state = 'new',
  });
  final String id, title, statement, source, kind, importance, state;
  final String? sourceNoteId, sourcePath, sourceQuote;
  final bool due, activeMisconception;
  final List<String> keyTerms, missingPrerequisites;
  final double stability, difficulty;
  final int repetitions, lapses;
  final DateTime? dueAt;
  StudyNote? sourceIn(Vault v) {
    final matches = v.notes
        .where(
          (n) =>
              sourceNoteId != null ? n.id == sourceNoteId : n.title == source,
        )
        .toList();
    return matches.length == 1 ? matches.single : null;
  }

  factory StudyConcept.fromJson(Json j) {
    final s = object(j['schedule']);
    final anchors = array(j['anchors'])
        .map((v) => v is String ? v : object(v)['quote']?.toString() ?? '')
        .where((v) => v.isNotEmpty);
    return StudyConcept(
      j['title'] ?? '',
      j['statement'] ?? '',
      j['note_title'] ?? '',
      id: j['id'] ?? '',
      sourceNoteId: j['note_id'],
      sourcePath: j['note_path'],
      missingPrerequisites: array(j['missing_prerequisites'])
          .map((v) => v.toString())
          .toList(),
      kind: j['kind'] ?? 'fact',
      importance: j['importance'] ?? 'core',
      keyTerms: array(j['key_terms'])
          .map((v) => v is String ? v : object(v)['term']?.toString() ?? '')
          .where((v) => v.isNotEmpty)
          .toList(),
      sourceQuote: anchors.isEmpty ? null : anchors.join('\n\n'),
      stability: decimal(s['stability']),
      difficulty: decimal(s['difficulty']),
      repetitions: integer(s['reps']),
      lapses: integer(s['lapses']),
      dueAt: date(s['due_at']),
      due:
          integer(s['due_at']) > 0 &&
          integer(s['due_at']) <= DateTime.now().millisecondsSinceEpoch,
      activeMisconception: s['active_misconception'] == true,
      state: s['state'] ?? 'new',
    );
  }
}

class PracticeQuestion {
  const PracticeQuestion({
    required this.attemptId,
    required this.prompt,
    required this.source,
    this.conceptId = '',
    this.conceptTitle = '',
    this.estimatedSeconds = 30,
    this.feedbackMode = 'deferred',
  });
  final String attemptId, prompt, source, conceptId, conceptTitle, feedbackMode;
  final int estimatedSeconds;
  factory PracticeQuestion.fromJson(Json j) => PracticeQuestion(
    attemptId: j['attempt_id'] ?? '',
    prompt: j['question_text'] ?? '',
    source: j['note_title'] ?? '',
    conceptId: j['concept_id'] ?? '',
    conceptTitle: j['concept_title'] ?? '',
    estimatedSeconds: integer(j['est_answer_seconds'], 30),
    feedbackMode: j['feedback_mode'] ?? 'deferred',
  );
  Json toJson() => {
    'attempt_id': attemptId,
    'question_text': prompt,
    'note_title': source,
    'concept_id': conceptId,
    'concept_title': conceptTitle,
    'est_answer_seconds': estimatedSeconds,
    'feedback_mode': feedbackMode,
  };
}

enum EvaluationState { processing, completed, failed }

class SubmittedAnswer {
  SubmittedAnswer({
    required this.id,
    required this.vaultId,
    required this.question,
    required this.submittedAt,
    this.transcript = '',
    this.state = EvaluationState.processing,
    this.evaluation,
    this.blockedReason = '',
    this.error = '',
    this.flagged = false,
  });
  final String id, vaultId;
  final PracticeQuestion question;
  final DateTime submittedAt;
  String transcript, blockedReason, error;
  EvaluationState state;
  Json? evaluation;
  bool flagged;
  int get rating => integer(evaluation?['rating']);
  double get coverage => decimal(evaluation?['coverage']);
  String get evaluationId => evaluation?['id'] ?? '';
  String get explanation =>
      evaluation?['feedback_spoken'] ?? evaluation?['explanation'] ?? '';
  String get overall => evaluation?['overall'] ?? '';
  Json toJson() => {
    'id': id,
    'vault_id': vaultId,
    'question': question.toJson(),
    'submitted_at': submittedAt.millisecondsSinceEpoch,
    'transcript': transcript,
    'state': state.name,
    'evaluation': evaluation,
    'blocked_reason': blockedReason,
    'flagged': flagged,
  };
  factory SubmittedAnswer.fromJson(Json j) => SubmittedAnswer(
    id: j['id'],
    vaultId: j['vault_id'],
    question: PracticeQuestion.fromJson(object(j['question'])),
    submittedAt: date(j['submitted_at']) ?? DateTime.now(),
    transcript: j['transcript'] ?? '',
    state: EvaluationState.values.firstWhere(
      (s) => s.name == j['state'],
      orElse: () => EvaluationState.processing,
    ),
    evaluation: j['evaluation'] == null ? null : object(j['evaluation']),
    blockedReason: j['blocked_reason'] ?? '',
    flagged: j['flagged'] == true,
  );
}

class QueueSnapshot {
  const QueueSnapshot({
    this.due = 0,
    this.newCount = 0,
    this.misconceptions = 0,
    this.reviewedToday = 0,
    this.cooldown = 0,
    this.totalAvailable = 0,
  });
  final int due,
      newCount,
      misconceptions,
      reviewedToday,
      cooldown,
      totalAvailable;
  int get available => totalAvailable;
  factory QueueSnapshot.fromJson(Json j) => QueueSnapshot(
    due: integer(j['due_count']),
    newCount: integer(j['new_count']),
    misconceptions: integer(j['misconception_count']),
    reviewedToday: integer(j['reviewed_today']),
    cooldown: integer(j['cooldown_count']),
    totalAvailable: integer(j['total_available']),
  );
}

class VaultInsights {
  const VaultInsights({
    this.totalReviews = 0,
    this.passedReviews = 0,
    this.reviewsToday = 0,
    this.streak = 0,
    this.retention = 0,
    this.forecast = const [0, 0, 0, 0, 0, 0, 0],
    this.averageStability = 0,
    this.volatile = 0,
    this.consolidating = 0,
    this.crystallized = 0,
    this.misconceptions = 0,
    this.struggling = const [],
  });
  final int totalReviews,
      passedReviews,
      reviewsToday,
      streak,
      volatile,
      consolidating,
      crystallized,
      misconceptions;
  final double retention, averageStability;
  final List<int> forecast;
  final List<Json> struggling;
  factory VaultInsights.fromJson(Json j) => VaultInsights(
    totalReviews: integer(j['total_reviews']),
    passedReviews: integer(j['passed_reviews']),
    reviewsToday: integer(j['reviews_today']),
    streak: integer(j['streak_days']),
    retention: decimal(j['retention_rate']),
    averageStability: decimal(j['avg_stability_days']),
    volatile: integer(j['volatile_count']),
    consolidating: integer(j['consolidating_count']),
    crystallized: integer(j['crystallized_count']),
    misconceptions: integer(j['misconceptions_count']),
    forecast: List.generate(
      7,
      (i) => i < array(j['forecast_7d']).length
          ? integer(object(array(j['forecast_7d'])[i])['due_count'])
          : 0,
    ),
    struggling: array(j['top_struggling_concepts']).map(object).toList(),
  );
}

class StudyReview {
  const StudyReview({
    required this.concept,
    required this.source,
    required this.question,
    required this.reviewedAt,
    this.attemptId,
    this.rating = 'Good',
    this.intervalDays = 0,
    this.stabilityDays = 0,
  });
  final String concept, source, question, rating;
  final String? attemptId;
  final DateTime reviewedAt;
  final double intervalDays, stabilityDays;
  factory StudyReview.fromJson(Json j) => StudyReview(
    concept: j['concept_title'] ?? '',
    source: j['note_title'] ?? '',
    question: j['question_text'] ?? '',
    reviewedAt:
        date(j['reviewed_at']) ?? DateTime.fromMillisecondsSinceEpoch(0),
    attemptId: j['attempt_id'],
    rating: ratingName(integer(j['rating'])),
    intervalDays: decimal(j['interval_days']),
    stabilityDays: decimal(j['stability_after']),
  );
}

class NoteContent {
  const NoteContent({
    required this.noteId,
    required this.markdown,
    required this.revision,
    this.wordCount,
    this.updatedAt,
    this.extractionState = '',
    this.processingProgress = '',
  });
  final String noteId, markdown, revision, extractionState, processingProgress;
  final int? wordCount;
  final DateTime? updatedAt;
  factory NoteContent.fromJson(Json j) => NoteContent(
    noteId: j['note_id'],
    markdown: j['content'] ?? '',
    revision: j['revision_id'] ?? '',
    wordCount: integer(j['word_count']),
    updatedAt: date(j['updated_at']),
    extractionState: j['extraction_state'] ?? '',
    processingProgress: j['processing_progress'] ?? '',
  );
}
