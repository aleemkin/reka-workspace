package learning

import pb "github.com/aleemkin/reka-contracts/rpc/v1"

const TaskVersion = "learning-v1"

func ToProtoKeyTerm(v KeyTerm) *pb.KeyTerm { return &pb.KeyTerm{Term: v.Term, Aliases: v.Aliases} }
func FromProtoKeyTerm(v *pb.KeyTerm) KeyTerm {
	if v == nil {
		return KeyTerm{}
	}
	return KeyTerm{Term: v.Term, Aliases: v.Aliases}
}
func ToProtoKeyTermList(v []KeyTerm) []*pb.KeyTerm {
	out := make([]*pb.KeyTerm, len(v))
	for i, x := range v {
		out[i] = ToProtoKeyTerm(x)
	}
	return out
}
func FromProtoKeyTermList(v []*pb.KeyTerm) []KeyTerm {
	out := make([]KeyTerm, len(v))
	for i, x := range v {
		out[i] = FromProtoKeyTerm(x)
	}
	return out
}
func ToProtoAnchorQuote(v AnchorQuote) *pb.AnchorQuote {
	return &pb.AnchorQuote{HeadingPath: v.HeadingPath, Quote: v.Quote}
}
func FromProtoAnchorQuote(v *pb.AnchorQuote) AnchorQuote {
	if v == nil {
		return AnchorQuote{}
	}
	return AnchorQuote{HeadingPath: v.HeadingPath, Quote: v.Quote}
}
func ToProtoAnchorQuoteList(v []AnchorQuote) []*pb.AnchorQuote {
	out := make([]*pb.AnchorQuote, len(v))
	for i, x := range v {
		out[i] = ToProtoAnchorQuote(x)
	}
	return out
}
func FromProtoAnchorQuoteList(v []*pb.AnchorQuote) []AnchorQuote {
	out := make([]AnchorQuote, len(v))
	for i, x := range v {
		out[i] = FromProtoAnchorQuote(x)
	}
	return out
}
func ToProtoExtractedConcept(v ExtractedConcept) *pb.ExtractedConcept {
	return &pb.ExtractedConcept{MatchKey: v.MatchKey, Key: v.Key, Title: v.Title, Statement: v.Statement, Kind: v.Kind, Importance: v.Importance, KeyTerms: ToProtoKeyTermList(v.KeyTerms), Anchors: ToProtoAnchorQuoteList(v.Anchors)}
}
func FromProtoExtractedConcept(v *pb.ExtractedConcept) ExtractedConcept {
	if v == nil {
		return ExtractedConcept{}
	}
	return ExtractedConcept{MatchKey: v.MatchKey, Key: v.Key, Title: v.Title, Statement: v.Statement, Kind: v.Kind, Importance: v.Importance, KeyTerms: FromProtoKeyTermList(v.KeyTerms), Anchors: FromProtoAnchorQuoteList(v.Anchors)}
}
func ToProtoExtractedConceptList(v []ExtractedConcept) []*pb.ExtractedConcept {
	out := make([]*pb.ExtractedConcept, len(v))
	for i, x := range v {
		out[i] = ToProtoExtractedConcept(x)
	}
	return out
}
func FromProtoExtractedConceptList(v []*pb.ExtractedConcept) []ExtractedConcept {
	out := make([]ExtractedConcept, len(v))
	for i, x := range v {
		out[i] = FromProtoExtractedConcept(x)
	}
	return out
}
func ToProtoSectionInput(v SectionInput) *pb.SectionInput {
	return &pb.SectionInput{HeadingPath: v.HeadingPath, Content: v.Content}
}
func FromProtoSectionInput(v *pb.SectionInput) SectionInput {
	if v == nil {
		return SectionInput{}
	}
	return SectionInput{HeadingPath: v.HeadingPath, Content: v.Content}
}
func ToProtoSectionInputList(v []SectionInput) []*pb.SectionInput {
	out := make([]*pb.SectionInput, len(v))
	for i, x := range v {
		out[i] = ToProtoSectionInput(x)
	}
	return out
}
func FromProtoSectionInputList(v []*pb.SectionInput) []SectionInput {
	out := make([]SectionInput, len(v))
	for i, x := range v {
		out[i] = FromProtoSectionInput(x)
	}
	return out
}
func ToProtoExistingConceptRef(v ExistingConceptRef) *pb.ExistingConceptRef {
	return &pb.ExistingConceptRef{Key: v.Key, Title: v.Title, Statement: v.Statement}
}
func FromProtoExistingConceptRef(v *pb.ExistingConceptRef) ExistingConceptRef {
	if v == nil {
		return ExistingConceptRef{}
	}
	return ExistingConceptRef{Key: v.Key, Title: v.Title, Statement: v.Statement}
}
func ToProtoExistingConceptRefList(v []ExistingConceptRef) []*pb.ExistingConceptRef {
	out := make([]*pb.ExistingConceptRef, len(v))
	for i, x := range v {
		out[i] = ToProtoExistingConceptRef(x)
	}
	return out
}
func FromProtoExistingConceptRefList(v []*pb.ExistingConceptRef) []ExistingConceptRef {
	out := make([]ExistingConceptRef, len(v))
	for i, x := range v {
		out[i] = FromProtoExistingConceptRef(x)
	}
	return out
}
func ToProtoExtractionResponse(v ExtractionResponse) *pb.ExtractionResponse {
	return &pb.ExtractionResponse{Model: v.Model, Concepts: ToProtoExtractedConceptList(v.Concepts), RetiredKeys: v.RetiredKeys, SkippedReason: v.SkippedReason}
}
func FromProtoExtractionResponse(v *pb.ExtractionResponse) ExtractionResponse {
	if v == nil {
		return ExtractionResponse{}
	}
	return ExtractionResponse{Model: v.Model, Concepts: FromProtoExtractedConceptList(v.Concepts), RetiredKeys: v.RetiredKeys, SkippedReason: v.SkippedReason}
}

func ToProtoConceptContext(v ConceptContext) *pb.ConceptContext {
	return &pb.ConceptContext{Key: v.Key, Title: v.Title, Statement: v.Statement, KeyTerms: ToProtoKeyTermList(v.KeyTerms), Importance: v.Importance}
}
func FromProtoConceptContext(v *pb.ConceptContext) ConceptContext {
	if v == nil {
		return ConceptContext{}
	}
	return ConceptContext{Key: v.Key, Title: v.Title, Statement: v.Statement, KeyTerms: FromProtoKeyTermList(v.KeyTerms), Importance: v.Importance}
}
func ToProtoConceptContextList(v []ConceptContext) []*pb.ConceptContext {
	out := make([]*pb.ConceptContext, len(v))
	for i, x := range v {
		out[i] = ToProtoConceptContext(x)
	}
	return out
}
func FromProtoConceptContextList(v []*pb.ConceptContext) []ConceptContext {
	out := make([]ConceptContext, len(v))
	for i, x := range v {
		out[i] = FromProtoConceptContext(x)
	}
	return out
}
func ToProtoRubricPoint(v RubricPoint) *pb.RubricPoint {
	return &pb.RubricPoint{Id: v.ID, Text: v.Text, Criterion: v.Criterion, Description: v.Description, Weight: int64(v.Weight), Required: v.Required, ConceptKey: v.ConceptKey}
}
func FromProtoRubricPoint(v *pb.RubricPoint) RubricPoint {
	if v == nil {
		return RubricPoint{}
	}
	return RubricPoint{ID: v.Id, Text: v.Text, Criterion: v.Criterion, Description: v.Description, Weight: int(v.Weight), Required: v.Required, ConceptKey: v.ConceptKey}
}
func ToProtoRubricPointList(v []RubricPoint) []*pb.RubricPoint {
	out := make([]*pb.RubricPoint, len(v))
	for i, x := range v {
		out[i] = ToProtoRubricPoint(x)
	}
	return out
}
func FromProtoRubricPointList(v []*pb.RubricPoint) []RubricPoint {
	out := make([]RubricPoint, len(v))
	for i, x := range v {
		out[i] = FromProtoRubricPoint(x)
	}
	return out
}
func ToProtoQuestionResponse(v QuestionResponse) *pb.QuestionResponse {
	return &pb.QuestionResponse{Model: v.Model, QType: v.QType, PromptText: v.PromptText, Prompt: v.Prompt, ExpectedAnswer: v.ExpectedAnswer, Rubric: ToProtoRubricPointList(v.Rubric), EstAnswerSeconds: int64(v.EstAnswerSeconds)}
}
func FromProtoQuestionResponse(v *pb.QuestionResponse) QuestionResponse {
	if v == nil {
		return QuestionResponse{}
	}
	return QuestionResponse{Model: v.Model, QType: v.QType, PromptText: v.PromptText, Prompt: v.Prompt, ExpectedAnswer: v.ExpectedAnswer, Rubric: FromProtoRubricPointList(v.Rubric), EstAnswerSeconds: int(v.EstAnswerSeconds)}
}

func ToProtoJudgeInput(v JudgeInput) *pb.JudgeInput {
	return &pb.JudgeInput{PromptText: v.PromptText, ExpectedAnswer: v.ExpectedAnswer, Rubric: ToProtoRubricPointList(v.Rubric), SourceExcerpts: v.SourceExcerpts, Transcript: v.Transcript, KeyTermHints: v.KeyTermHints}
}
func FromProtoJudgeInput(v *pb.JudgeInput) JudgeInput {
	if v == nil {
		return JudgeInput{}
	}
	return JudgeInput{PromptText: v.PromptText, ExpectedAnswer: v.ExpectedAnswer, Rubric: FromProtoRubricPointList(v.Rubric), SourceExcerpts: v.SourceExcerpts, Transcript: v.Transcript, KeyTermHints: v.KeyTermHints}
}

func ToProtoPointVerdict(v PointVerdict) *pb.PointVerdict {
	return &pb.PointVerdict{Id: v.ID, Verdict: v.Verdict, Evidence: v.Evidence, Note: v.Note}
}
func FromProtoPointVerdict(v *pb.PointVerdict) PointVerdict {
	if v == nil {
		return PointVerdict{}
	}
	return PointVerdict{ID: v.Id, Verdict: v.Verdict, Evidence: v.Evidence, Note: v.Note}
}
func ToProtoPointVerdictList(v []PointVerdict) []*pb.PointVerdict {
	out := make([]*pb.PointVerdict, len(v))
	for i, x := range v {
		out[i] = ToProtoPointVerdict(x)
	}
	return out
}
func FromProtoPointVerdictList(v []*pb.PointVerdict) []PointVerdict {
	out := make([]PointVerdict, len(v))
	for i, x := range v {
		out[i] = FromProtoPointVerdict(x)
	}
	return out
}
func ToProtoContradiction(v Contradiction) *pb.Contradiction {
	return &pb.Contradiction{Kind: v.Kind, RubricId: v.RubricID, Quote: v.Quote, Explanation: v.Explanation}
}
func FromProtoContradiction(v *pb.Contradiction) Contradiction {
	if v == nil {
		return Contradiction{}
	}
	return Contradiction{Kind: v.Kind, RubricID: v.RubricId, Quote: v.Quote, Explanation: v.Explanation}
}
func ToProtoContradictionList(v []Contradiction) []*pb.Contradiction {
	out := make([]*pb.Contradiction, len(v))
	for i, x := range v {
		out[i] = ToProtoContradiction(x)
	}
	return out
}
func FromProtoContradictionList(v []*pb.Contradiction) []Contradiction {
	out := make([]Contradiction, len(v))
	for i, x := range v {
		out[i] = FromProtoContradiction(x)
	}
	return out
}
func ToProtoJudgeResponse(v JudgeResponse) *pb.JudgeResponse {
	return &pb.JudgeResponse{Model: v.Model, Points: ToProtoPointVerdictList(v.Points), Evaluations: ToProtoPointVerdictList(v.Evaluations), Contradictions: ToProtoContradictionList(v.Contradictions), BeyondSource: v.BeyondSource, MisconceptionTags: v.MisconceptionTags, JudgeConfidence: v.JudgeConfidence, FeedbackSpoken: v.FeedbackSpoken, SpokenFeedback: v.SpokenFeedback, NoAnswer: v.NoAnswer}
}
func FromProtoJudgeResponse(v *pb.JudgeResponse) JudgeResponse {
	if v == nil {
		return JudgeResponse{}
	}
	return JudgeResponse{Model: v.Model, Points: FromProtoPointVerdictList(v.Points), Evaluations: FromProtoPointVerdictList(v.Evaluations), Contradictions: FromProtoContradictionList(v.Contradictions), BeyondSource: v.BeyondSource, MisconceptionTags: v.MisconceptionTags, JudgeConfidence: v.JudgeConfidence, FeedbackSpoken: v.FeedbackSpoken, SpokenFeedback: v.SpokenFeedback, NoAnswer: v.NoAnswer}
}
