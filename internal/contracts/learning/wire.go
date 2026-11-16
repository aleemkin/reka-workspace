package learning

import pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"

const TaskVersion = "learning-v5"

func mapSlice[T, U any](in []T, f func(T) U) []U {
	if in == nil {
		return nil
	}
	out := make([]U, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

func ToProtoKeyTerm(v KeyTerm) *pb.KeyTerm         { return &pb.KeyTerm{Term: v.Term, Aliases: v.Aliases} }
func FromProtoKeyTerm(v *pb.KeyTerm) KeyTerm       { if v == nil { return KeyTerm{} }; return KeyTerm{Term: v.Term, Aliases: v.Aliases} }
func ToProtoKeyTermList(v []KeyTerm) []*pb.KeyTerm { return mapSlice(v, ToProtoKeyTerm) }
func FromProtoKeyTermList(v []*pb.KeyTerm) []KeyTerm { return mapSlice(v, FromProtoKeyTerm) }

func ToProtoAnchorQuote(v AnchorQuote) *pb.AnchorQuote     { return &pb.AnchorQuote{Quote: v.Quote} }
func FromProtoAnchorQuote(v *pb.AnchorQuote) AnchorQuote   { if v == nil { return AnchorQuote{} }; return AnchorQuote{Quote: v.Quote} }
func ToProtoAnchorQuoteList(v []AnchorQuote) []*pb.AnchorQuote { return mapSlice(v, ToProtoAnchorQuote) }
func FromProtoAnchorQuoteList(v []*pb.AnchorQuote) []AnchorQuote { return mapSlice(v, FromProtoAnchorQuote) }

func ToProtoExtractedConcept(v ExtractedConcept) *pb.ExtractedConcept {
	return &pb.ExtractedConcept{MatchKey: v.MatchKey, Key: v.Key, Title: v.Title, Statement: v.Statement, Kind: v.Kind, Importance: v.Importance, KeyTerms: ToProtoKeyTermList(v.KeyTerms), Anchors: ToProtoAnchorQuoteList(v.Anchors)}
}
func FromProtoExtractedConcept(v *pb.ExtractedConcept) ExtractedConcept {
	if v == nil { return ExtractedConcept{} }
	return ExtractedConcept{MatchKey: v.MatchKey, Key: v.Key, Title: v.Title, Statement: v.Statement, Kind: v.Kind, Importance: v.Importance, KeyTerms: FromProtoKeyTermList(v.KeyTerms), Anchors: FromProtoAnchorQuoteList(v.Anchors)}
}
func ToProtoExtractedConceptList(v []ExtractedConcept) []*pb.ExtractedConcept { return mapSlice(v, ToProtoExtractedConcept) }
func FromProtoExtractedConceptList(v []*pb.ExtractedConcept) []ExtractedConcept { return mapSlice(v, FromProtoExtractedConcept) }

func ToProtoExistingConceptRef(v ExistingConceptRef) *pb.ExistingConceptRef {
	return &pb.ExistingConceptRef{Key: v.Key, Title: v.Title, Statement: v.Statement}
}
func FromProtoExistingConceptRef(v *pb.ExistingConceptRef) ExistingConceptRef {
	if v == nil { return ExistingConceptRef{} }
	return ExistingConceptRef{Key: v.Key, Title: v.Title, Statement: v.Statement}
}
func ToProtoExistingConceptRefList(v []ExistingConceptRef) []*pb.ExistingConceptRef { return mapSlice(v, ToProtoExistingConceptRef) }
func FromProtoExistingConceptRefList(v []*pb.ExistingConceptRef) []ExistingConceptRef { return mapSlice(v, FromProtoExistingConceptRef) }

func ToProtoExtractionResponse(v ExtractionResponse) *pb.ExtractionResponse {
	return &pb.ExtractionResponse{Model: v.Model, Concepts: ToProtoExtractedConceptList(v.Concepts), SkippedReason: v.SkippedReason}
}
func FromProtoExtractionResponse(v *pb.ExtractionResponse) ExtractionResponse {
	if v == nil { return ExtractionResponse{} }
	return ExtractionResponse{Model: v.Model, Concepts: FromProtoExtractedConceptList(v.Concepts), SkippedReason: v.SkippedReason}
}

func ToProtoConceptContext(v ConceptContext) *pb.ConceptContext {
	return &pb.ConceptContext{Key: v.Key, Title: v.Title, Statement: v.Statement, KeyTerms: ToProtoKeyTermList(v.KeyTerms), Importance: v.Importance}
}
func FromProtoConceptContext(v *pb.ConceptContext) ConceptContext {
	if v == nil { return ConceptContext{} }
	return ConceptContext{Key: v.Key, Title: v.Title, Statement: v.Statement, KeyTerms: FromProtoKeyTermList(v.KeyTerms), Importance: v.Importance}
}
func ToProtoConceptContextList(v []ConceptContext) []*pb.ConceptContext { return mapSlice(v, ToProtoConceptContext) }
func FromProtoConceptContextList(v []*pb.ConceptContext) []ConceptContext { return mapSlice(v, FromProtoConceptContext) }

func ToProtoRubricPoint(v RubricPoint) *pb.RubricPoint {
	return &pb.RubricPoint{Id: v.ID, Text: v.Text, Weight: int64(v.Weight), Required: v.Required, ConceptKey: v.ConceptKey}
}
func FromProtoRubricPoint(v *pb.RubricPoint) RubricPoint {
	if v == nil { return RubricPoint{} }
	return RubricPoint{ID: v.Id, Text: v.Text, Weight: int(v.Weight), Required: v.Required, ConceptKey: v.ConceptKey}
}
func ToProtoRubricPointList(v []RubricPoint) []*pb.RubricPoint { return mapSlice(v, ToProtoRubricPoint) }
func FromProtoRubricPointList(v []*pb.RubricPoint) []RubricPoint { return mapSlice(v, FromProtoRubricPoint) }

func ToProtoQuestionResponse(v QuestionResponse) *pb.QuestionResponse {
	return &pb.QuestionResponse{Model: v.Model, QType: v.QType, QuestionText: v.QuestionText, ExpectedAnswer: v.ExpectedAnswer, Rubric: ToProtoRubricPointList(v.Rubric), EstAnswerSeconds: int64(v.EstAnswerSeconds)}
}
func FromProtoQuestionResponse(v *pb.QuestionResponse) QuestionResponse {
	if v == nil { return QuestionResponse{} }
	return QuestionResponse{Model: v.Model, QType: v.QType, QuestionText: v.QuestionText, ExpectedAnswer: v.ExpectedAnswer, Rubric: FromProtoRubricPointList(v.Rubric), EstAnswerSeconds: int(v.EstAnswerSeconds)}
}

func ToProtoJudgeInput(v JudgeInput) *pb.JudgeInput {
	return &pb.JudgeInput{QuestionText: v.QuestionText, ExpectedAnswer: v.ExpectedAnswer, Rubric: ToProtoRubricPointList(v.Rubric), SourceExcerpts: v.SourceExcerpts, Transcript: v.Transcript, KeyTermHints: v.KeyTermHints}
}
func FromProtoJudgeInput(v *pb.JudgeInput) JudgeInput {
	if v == nil { return JudgeInput{} }
	return JudgeInput{QuestionText: v.QuestionText, ExpectedAnswer: v.ExpectedAnswer, Rubric: FromProtoRubricPointList(v.Rubric), SourceExcerpts: v.SourceExcerpts, Transcript: v.Transcript, KeyTermHints: v.KeyTermHints}
}

func ToProtoPointVerdict(v PointVerdict) *pb.PointVerdict {
	return &pb.PointVerdict{Id: v.ID, Verdict: v.Verdict, Evidence: v.Evidence, Note: v.Note}
}
func FromProtoPointVerdict(v *pb.PointVerdict) PointVerdict {
	if v == nil { return PointVerdict{} }
	return PointVerdict{ID: v.Id, Verdict: v.Verdict, Evidence: v.Evidence, Note: v.Note}
}
func ToProtoPointVerdictList(v []PointVerdict) []*pb.PointVerdict { return mapSlice(v, ToProtoPointVerdict) }
func FromProtoPointVerdictList(v []*pb.PointVerdict) []PointVerdict { return mapSlice(v, FromProtoPointVerdict) }

func ToProtoContradiction(v Contradiction) *pb.Contradiction {
	return &pb.Contradiction{Kind: v.Kind, RubricId: v.RubricID, Quote: v.Quote, Explanation: v.Explanation}
}
func FromProtoContradiction(v *pb.Contradiction) Contradiction {
	if v == nil { return Contradiction{} }
	return Contradiction{Kind: v.Kind, RubricID: v.RubricId, Quote: v.Quote, Explanation: v.Explanation}
}
func ToProtoContradictionList(v []Contradiction) []*pb.Contradiction { return mapSlice(v, ToProtoContradiction) }
func FromProtoContradictionList(v []*pb.Contradiction) []Contradiction { return mapSlice(v, FromProtoContradiction) }

func ToProtoJudgeResponse(v JudgeResponse) *pb.JudgeResponse {
	return &pb.JudgeResponse{Model: v.Model, Points: ToProtoPointVerdictList(v.Points), Contradictions: ToProtoContradictionList(v.Contradictions), BeyondSource: v.BeyondSource, MisconceptionTags: v.MisconceptionTags, JudgeConfidence: v.JudgeConfidence, FeedbackSpoken: v.FeedbackSpoken, NoAnswer: v.NoAnswer}
}
func FromProtoJudgeResponse(v *pb.JudgeResponse) JudgeResponse {
	if v == nil { return JudgeResponse{} }
	return JudgeResponse{Model: v.Model, Points: FromProtoPointVerdictList(v.Points), Contradictions: FromProtoContradictionList(v.Contradictions), BeyondSource: v.BeyondSource, MisconceptionTags: v.MisconceptionTags, JudgeConfidence: v.JudgeConfidence, FeedbackSpoken: v.FeedbackSpoken, NoAnswer: v.NoAnswer}
}
