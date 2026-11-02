package learning

import pb "github.com/aleemkin/reka-contracts/rpc/v1"

const TaskVersion = "learning-v2"

func ToProtoKeyTerm(value KeyTerm) *pb.KeyTerm {
	return &pb.KeyTerm{Term: value.Term, Aliases: value.Aliases}
}
func FromProtoKeyTerm(value *pb.KeyTerm) KeyTerm {
	if value == nil {
		return KeyTerm{}
	}
	return KeyTerm{Term: value.Term, Aliases: value.Aliases}
}
func ToProtoKeyTermList(value []KeyTerm) []*pb.KeyTerm {
	out := make([]*pb.KeyTerm, len(value))
	for index, item := range value {
		out[index] = ToProtoKeyTerm(item)
	}
	return out
}
func FromProtoKeyTermList(value []*pb.KeyTerm) []KeyTerm {
	out := make([]KeyTerm, len(value))
	for index, item := range value {
		out[index] = FromProtoKeyTerm(item)
	}
	return out
}
func ToProtoAnchorQuote(value AnchorQuote) *pb.AnchorQuote {
	return &pb.AnchorQuote{HeadingPath: value.HeadingPath, Quote: value.Quote}
}
func FromProtoAnchorQuote(value *pb.AnchorQuote) AnchorQuote {
	if value == nil {
		return AnchorQuote{}
	}
	return AnchorQuote{HeadingPath: value.HeadingPath, Quote: value.Quote}
}
func ToProtoAnchorQuoteList(value []AnchorQuote) []*pb.AnchorQuote {
	out := make([]*pb.AnchorQuote, len(value))
	for index, item := range value {
		out[index] = ToProtoAnchorQuote(item)
	}
	return out
}
func FromProtoAnchorQuoteList(value []*pb.AnchorQuote) []AnchorQuote {
	out := make([]AnchorQuote, len(value))
	for index, item := range value {
		out[index] = FromProtoAnchorQuote(item)
	}
	return out
}
func ToProtoExtractedConcept(value ExtractedConcept) *pb.ExtractedConcept {
	return &pb.ExtractedConcept{MatchKey: value.MatchKey, Key: value.Key, Title: value.Title, Statement: value.Statement, Kind: value.Kind, Importance: value.Importance, KeyTerms: ToProtoKeyTermList(value.KeyTerms), Anchors: ToProtoAnchorQuoteList(value.Anchors)}
}
func FromProtoExtractedConcept(value *pb.ExtractedConcept) ExtractedConcept {
	if value == nil {
		return ExtractedConcept{}
	}
	return ExtractedConcept{MatchKey: value.MatchKey, Key: value.Key, Title: value.Title, Statement: value.Statement, Kind: value.Kind, Importance: value.Importance, KeyTerms: FromProtoKeyTermList(value.KeyTerms), Anchors: FromProtoAnchorQuoteList(value.Anchors)}
}
func ToProtoExtractedConceptList(value []ExtractedConcept) []*pb.ExtractedConcept {
	out := make([]*pb.ExtractedConcept, len(value))
	for index, item := range value {
		out[index] = ToProtoExtractedConcept(item)
	}
	return out
}
func FromProtoExtractedConceptList(value []*pb.ExtractedConcept) []ExtractedConcept {
	out := make([]ExtractedConcept, len(value))
	for index, item := range value {
		out[index] = FromProtoExtractedConcept(item)
	}
	return out
}
func ToProtoSectionInput(value SectionInput) *pb.SectionInput {
	return &pb.SectionInput{HeadingPath: value.HeadingPath, Content: value.Content}
}
func FromProtoSectionInput(value *pb.SectionInput) SectionInput {
	if value == nil {
		return SectionInput{}
	}
	return SectionInput{HeadingPath: value.HeadingPath, Content: value.Content}
}
func ToProtoSectionInputList(value []SectionInput) []*pb.SectionInput {
	out := make([]*pb.SectionInput, len(value))
	for index, item := range value {
		out[index] = ToProtoSectionInput(item)
	}
	return out
}
func FromProtoSectionInputList(value []*pb.SectionInput) []SectionInput {
	out := make([]SectionInput, len(value))
	for index, item := range value {
		out[index] = FromProtoSectionInput(item)
	}
	return out
}
func ToProtoExistingConceptRef(value ExistingConceptRef) *pb.ExistingConceptRef {
	return &pb.ExistingConceptRef{Key: value.Key, Title: value.Title, Statement: value.Statement}
}
func FromProtoExistingConceptRef(value *pb.ExistingConceptRef) ExistingConceptRef {
	if value == nil {
		return ExistingConceptRef{}
	}
	return ExistingConceptRef{Key: value.Key, Title: value.Title, Statement: value.Statement}
}
func ToProtoExistingConceptRefList(value []ExistingConceptRef) []*pb.ExistingConceptRef {
	out := make([]*pb.ExistingConceptRef, len(value))
	for index, item := range value {
		out[index] = ToProtoExistingConceptRef(item)
	}
	return out
}
func FromProtoExistingConceptRefList(value []*pb.ExistingConceptRef) []ExistingConceptRef {
	out := make([]ExistingConceptRef, len(value))
	for index, item := range value {
		out[index] = FromProtoExistingConceptRef(item)
	}
	return out
}
func ToProtoExtractionResponse(value ExtractionResponse) *pb.ExtractionResponse {
	return &pb.ExtractionResponse{Model: value.Model, Concepts: ToProtoExtractedConceptList(value.Concepts), RetiredKeys: value.RetiredKeys, SkippedReason: value.SkippedReason}
}
func FromProtoExtractionResponse(value *pb.ExtractionResponse) ExtractionResponse {
	if value == nil {
		return ExtractionResponse{}
	}
	return ExtractionResponse{Model: value.Model, Concepts: FromProtoExtractedConceptList(value.Concepts), RetiredKeys: value.RetiredKeys, SkippedReason: value.SkippedReason}
}

func ToProtoConceptContext(value ConceptContext) *pb.ConceptContext {
	return &pb.ConceptContext{Key: value.Key, Title: value.Title, Statement: value.Statement, KeyTerms: ToProtoKeyTermList(value.KeyTerms), Importance: value.Importance}
}
func FromProtoConceptContext(value *pb.ConceptContext) ConceptContext {
	if value == nil {
		return ConceptContext{}
	}
	return ConceptContext{Key: value.Key, Title: value.Title, Statement: value.Statement, KeyTerms: FromProtoKeyTermList(value.KeyTerms), Importance: value.Importance}
}
func ToProtoConceptContextList(value []ConceptContext) []*pb.ConceptContext {
	out := make([]*pb.ConceptContext, len(value))
	for index, item := range value {
		out[index] = ToProtoConceptContext(item)
	}
	return out
}
func FromProtoConceptContextList(value []*pb.ConceptContext) []ConceptContext {
	out := make([]ConceptContext, len(value))
	for index, item := range value {
		out[index] = FromProtoConceptContext(item)
	}
	return out
}
func ToProtoRubricPoint(value RubricPoint) *pb.RubricPoint {
	return &pb.RubricPoint{Id: value.ID, Text: value.Text, Criterion: value.Criterion, Description: value.Description, Weight: int64(value.Weight), Required: value.Required, ConceptKey: value.ConceptKey}
}
func FromProtoRubricPoint(value *pb.RubricPoint) RubricPoint {
	if value == nil {
		return RubricPoint{}
	}
	return RubricPoint{ID: value.Id, Text: value.Text, Criterion: value.Criterion, Description: value.Description, Weight: int(value.Weight), Required: value.Required, ConceptKey: value.ConceptKey}
}
func ToProtoRubricPointList(value []RubricPoint) []*pb.RubricPoint {
	out := make([]*pb.RubricPoint, len(value))
	for index, item := range value {
		out[index] = ToProtoRubricPoint(item)
	}
	return out
}
func FromProtoRubricPointList(value []*pb.RubricPoint) []RubricPoint {
	out := make([]RubricPoint, len(value))
	for index, item := range value {
		out[index] = FromProtoRubricPoint(item)
	}
	return out
}
func ToProtoQuestionResponse(value QuestionResponse) *pb.QuestionResponse {
	return &pb.QuestionResponse{Model: value.Model, QType: value.QType, QuestionText: value.QuestionText, ExpectedAnswer: value.ExpectedAnswer, Rubric: ToProtoRubricPointList(value.Rubric), EstAnswerSeconds: int64(value.EstAnswerSeconds)}
}
func FromProtoQuestionResponse(value *pb.QuestionResponse) QuestionResponse {
	if value == nil {
		return QuestionResponse{}
	}
	return QuestionResponse{Model: value.Model, QType: value.QType, QuestionText: value.QuestionText, ExpectedAnswer: value.ExpectedAnswer, Rubric: FromProtoRubricPointList(value.Rubric), EstAnswerSeconds: int(value.EstAnswerSeconds)}
}

func ToProtoJudgeInput(value JudgeInput) *pb.JudgeInput {
	return &pb.JudgeInput{QuestionText: value.QuestionText, ExpectedAnswer: value.ExpectedAnswer, Rubric: ToProtoRubricPointList(value.Rubric), SourceExcerpts: value.SourceExcerpts, Transcript: value.Transcript, KeyTermHints: value.KeyTermHints}
}
func FromProtoJudgeInput(value *pb.JudgeInput) JudgeInput {
	if value == nil {
		return JudgeInput{}
	}
	return JudgeInput{QuestionText: value.QuestionText, ExpectedAnswer: value.ExpectedAnswer, Rubric: FromProtoRubricPointList(value.Rubric), SourceExcerpts: value.SourceExcerpts, Transcript: value.Transcript, KeyTermHints: value.KeyTermHints}
}

func ToProtoPointVerdict(value PointVerdict) *pb.PointVerdict {
	return &pb.PointVerdict{Id: value.ID, Verdict: value.Verdict, Evidence: value.Evidence, Note: value.Note}
}
func FromProtoPointVerdict(value *pb.PointVerdict) PointVerdict {
	if value == nil {
		return PointVerdict{}
	}
	return PointVerdict{ID: value.Id, Verdict: value.Verdict, Evidence: value.Evidence, Note: value.Note}
}
func ToProtoPointVerdictList(value []PointVerdict) []*pb.PointVerdict {
	out := make([]*pb.PointVerdict, len(value))
	for index, item := range value {
		out[index] = ToProtoPointVerdict(item)
	}
	return out
}
func FromProtoPointVerdictList(value []*pb.PointVerdict) []PointVerdict {
	out := make([]PointVerdict, len(value))
	for index, item := range value {
		out[index] = FromProtoPointVerdict(item)
	}
	return out
}
func ToProtoContradiction(value Contradiction) *pb.Contradiction {
	return &pb.Contradiction{Kind: value.Kind, RubricId: value.RubricID, Quote: value.Quote, Explanation: value.Explanation}
}
func FromProtoContradiction(value *pb.Contradiction) Contradiction {
	if value == nil {
		return Contradiction{}
	}
	return Contradiction{Kind: value.Kind, RubricID: value.RubricId, Quote: value.Quote, Explanation: value.Explanation}
}
func ToProtoContradictionList(value []Contradiction) []*pb.Contradiction {
	out := make([]*pb.Contradiction, len(value))
	for index, item := range value {
		out[index] = ToProtoContradiction(item)
	}
	return out
}
func FromProtoContradictionList(value []*pb.Contradiction) []Contradiction {
	out := make([]Contradiction, len(value))
	for index, item := range value {
		out[index] = FromProtoContradiction(item)
	}
	return out
}
func ToProtoJudgeResponse(value JudgeResponse) *pb.JudgeResponse {
	return &pb.JudgeResponse{Model: value.Model, Points: ToProtoPointVerdictList(value.Points), Evaluations: ToProtoPointVerdictList(value.Evaluations), Contradictions: ToProtoContradictionList(value.Contradictions), BeyondSource: value.BeyondSource, MisconceptionTags: value.MisconceptionTags, JudgeConfidence: value.JudgeConfidence, FeedbackSpoken: value.FeedbackSpoken, SpokenFeedback: value.SpokenFeedback, NoAnswer: value.NoAnswer}
}
func FromProtoJudgeResponse(value *pb.JudgeResponse) JudgeResponse {
	if value == nil {
		return JudgeResponse{}
	}
	return JudgeResponse{Model: value.Model, Points: FromProtoPointVerdictList(value.Points), Evaluations: FromProtoPointVerdictList(value.Evaluations), Contradictions: FromProtoContradictionList(value.Contradictions), BeyondSource: value.BeyondSource, MisconceptionTags: value.MisconceptionTags, JudgeConfidence: value.JudgeConfidence, FeedbackSpoken: value.FeedbackSpoken, SpokenFeedback: value.SpokenFeedback, NoAnswer: value.NoAnswer}
}
