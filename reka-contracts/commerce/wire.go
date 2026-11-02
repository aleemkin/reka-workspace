package commerce

import (
	"github.com/aleemkin/reka-contracts/invocation"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
	"time"
)

func ToProtoConfig(v Config) *pb.Config {
	return &pb.Config{Mode: v.Mode, MerchantStatus: v.MerchantStatus, MerchantName: v.MerchantName, Environment: v.Environment, Rates: ToProtoRateCardList(v.Rates), Models: stringList(v.Models), InputTokenLimit: int64(v.InputTokenLimit), MinTopupPaise: v.MinTopupPaise, MaxTopupPaise: v.MaxTopupPaise, RequireRecoveryGate: v.RequireRecoveryGate, GatewayKeyId: v.GatewayKeyID, PaymentsEnabled: v.PaymentsEnabled}
}
func FromProtoConfig(v *pb.Config) Config {
	if v == nil {
		return Config{}
	}
	return Config{Mode: v.Mode, MerchantStatus: v.MerchantStatus, MerchantName: v.MerchantName, Environment: v.Environment, Rates: FromProtoRateCardList(v.Rates), Models: stringList(v.Models), InputTokenLimit: int(v.InputTokenLimit), MinTopupPaise: v.MinTopupPaise, MaxTopupPaise: v.MaxTopupPaise, RequireRecoveryGate: v.RequireRecoveryGate, GatewayKeyID: v.GatewayKeyId, PaymentsEnabled: v.PaymentsEnabled}
}

func ToProtoRateCard(v RateCard) *pb.RateCard {
	return &pb.RateCard{Version: v.Version, Model: v.Model, InputPaisePerMillion: v.InputPaisePerMillion, CachedPaisePerMillion: v.CachedPaisePerMillion, OutputPaisePerMillion: v.OutputPaisePerMillion, CreatedAt: v.CreatedAt}
}
func FromProtoRateCard(v *pb.RateCard) RateCard {
	if v == nil {
		return RateCard{}
	}
	return RateCard{Version: v.Version, Model: v.Model, InputPaisePerMillion: v.InputPaisePerMillion, CachedPaisePerMillion: v.CachedPaisePerMillion, OutputPaisePerMillion: v.OutputPaisePerMillion, CreatedAt: v.CreatedAt}
}

func ToProtoRateCardList(v []RateCard) []*pb.RateCard {
	out := make([]*pb.RateCard, len(v))
	for i, x := range v {
		out[i] = ToProtoRateCard(x)
	}
	return out
}
func FromProtoRateCardList(v []*pb.RateCard) []RateCard {
	out := make([]RateCard, len(v))
	for i, x := range v {
		out[i] = FromProtoRateCard(x)
	}
	return out
}
func ToProtoBalance(v Balance) *pb.Balance {
	return &pb.Balance{TenantId: v.TenantID, BalanceUnits: v.BalanceUnits, ReservedUnits: v.ReservedUnits, AvailableUnits: v.AvailableUnits, Suspended: v.Suspended, Mode: v.Mode, Currency: v.Currency}
}
func FromProtoBalance(v *pb.Balance) Balance {
	if v == nil {
		return Balance{}
	}
	return Balance{TenantID: v.TenantId, BalanceUnits: v.BalanceUnits, ReservedUnits: v.ReservedUnits, AvailableUnits: v.AvailableUnits, Suspended: v.Suspended, Mode: v.Mode, Currency: v.Currency}
}

func ToProtoPage(v Page) *pb.Page { return &pb.Page{Limit: int64(v.Limit), Before: v.Before} }
func FromProtoPage(v *pb.Page) Page {
	if v == nil {
		return Page{}
	}
	return Page{Limit: int(v.Limit), Before: v.Before}
}

func ToProtoUsage(v Usage) *pb.Usage {
	return &pb.Usage{Id: v.ID, TenantId: v.TenantID, LogicalCallId: v.LogicalCallID, JobId: v.JobID, OperationId: v.OperationID, Model: v.Model, ActualModel: v.ActualModel, TariffVersion: v.TariffVersion, Outcome: v.Outcome, UsageKnown: v.UsageKnown, Disposition: v.Disposition, InputTokens: v.InputTokens, CachedTokens: v.CachedTokens, OutputTokens: v.OutputTokens, ThinkingTokens: v.ThinkingTokens, TotalTokens: v.TotalTokens, ChargeUnits: v.ChargeUnits, CreatedAt: v.CreatedAt}
}
func FromProtoUsage(v *pb.Usage) Usage {
	if v == nil {
		return Usage{}
	}
	return Usage{ID: v.Id, TenantID: v.TenantId, LogicalCallID: v.LogicalCallId, JobID: v.JobId, OperationID: v.OperationId, Model: v.Model, ActualModel: v.ActualModel, TariffVersion: v.TariffVersion, Outcome: v.Outcome, UsageKnown: v.UsageKnown, Disposition: v.Disposition, InputTokens: v.InputTokens, CachedTokens: v.CachedTokens, OutputTokens: v.OutputTokens, ThinkingTokens: v.ThinkingTokens, TotalTokens: v.TotalTokens, ChargeUnits: v.ChargeUnits, CreatedAt: v.CreatedAt}
}

func ToProtoUsageList(v []Usage) []*pb.Usage {
	out := make([]*pb.Usage, len(v))
	for i, x := range v {
		out[i] = ToProtoUsage(x)
	}
	return out
}
func FromProtoUsageList(v []*pb.Usage) []Usage {
	out := make([]Usage, len(v))
	for i, x := range v {
		out[i] = FromProtoUsage(x)
	}
	return out
}
func ToProtoCheckout(v Checkout) *pb.Checkout {
	return &pb.Checkout{Id: v.ID, TenantId: v.TenantID, AmountPaise: v.AmountPaise, Currency: v.Currency, Environment: v.Environment, OrderId: v.OrderID, PaymentId: v.PaymentID, State: v.State, CreatedAt: v.CreatedAt}
}
func FromProtoCheckout(v *pb.Checkout) Checkout {
	if v == nil {
		return Checkout{}
	}
	return Checkout{ID: v.Id, TenantID: v.TenantId, AmountPaise: v.AmountPaise, Currency: v.Currency, Environment: v.Environment, OrderID: v.OrderId, PaymentID: v.PaymentId, State: v.State, CreatedAt: v.CreatedAt}
}

func ToProtoCheckoutList(v []Checkout) []*pb.Checkout {
	out := make([]*pb.Checkout, len(v))
	for i, x := range v {
		out[i] = ToProtoCheckout(x)
	}
	return out
}
func FromProtoCheckoutList(v []*pb.Checkout) []Checkout {
	out := make([]Checkout, len(v))
	for i, x := range v {
		out[i] = FromProtoCheckout(x)
	}
	return out
}
func ToProtoCapture(v Capture) *pb.Capture {
	return &pb.Capture{CheckoutId: v.CheckoutID, OrderId: v.OrderID, PaymentId: v.PaymentID, Environment: v.Environment, AmountPaise: v.AmountPaise, Currency: v.Currency}
}
func FromProtoCapture(v *pb.Capture) Capture {
	if v == nil {
		return Capture{}
	}
	return Capture{CheckoutID: v.CheckoutId, OrderID: v.OrderId, PaymentID: v.PaymentId, Environment: v.Environment, AmountPaise: v.AmountPaise, Currency: v.Currency}
}

func ToProtoReceipt(v Receipt) *pb.Receipt {
	return &pb.Receipt{Id: v.ID, PaymentId: v.PaymentID, AmountPaise: v.AmountPaise, Currency: v.Currency, MerchantName: v.MerchantName, MerchantStatus: v.MerchantStatus, CreatedAt: v.CreatedAt}
}
func FromProtoReceipt(v *pb.Receipt) Receipt {
	if v == nil {
		return Receipt{}
	}
	return Receipt{ID: v.Id, PaymentID: v.PaymentId, AmountPaise: v.AmountPaise, Currency: v.Currency, MerchantName: v.MerchantName, MerchantStatus: v.MerchantStatus, CreatedAt: v.CreatedAt}
}

func ToProtoReceiptList(v []Receipt) []*pb.Receipt {
	out := make([]*pb.Receipt, len(v))
	for i, x := range v {
		out[i] = ToProtoReceipt(x)
	}
	return out
}
func FromProtoReceiptList(v []*pb.Receipt) []Receipt {
	out := make([]Receipt, len(v))
	for i, x := range v {
		out[i] = FromProtoReceipt(x)
	}
	return out
}
func ToProtoRefund(v Refund) *pb.Refund {
	return &pb.Refund{Id: v.ID, TenantId: v.TenantID, PaymentId: v.PaymentID, AmountPaise: v.AmountPaise, GatewayRefundId: v.GatewayRefundID, State: v.State, CreatedAt: v.CreatedAt}
}
func FromProtoRefund(v *pb.Refund) Refund {
	if v == nil {
		return Refund{}
	}
	return Refund{ID: v.Id, TenantID: v.TenantId, PaymentID: v.PaymentId, AmountPaise: v.AmountPaise, GatewayRefundID: v.GatewayRefundId, State: v.State, CreatedAt: v.CreatedAt}
}

func ToProtoRefundList(v []Refund) []*pb.Refund {
	out := make([]*pb.Refund, len(v))
	for i, x := range v {
		out[i] = ToProtoRefund(x)
	}
	return out
}
func FromProtoRefundList(v []*pb.Refund) []Refund {
	out := make([]Refund, len(v))
	for i, x := range v {
		out[i] = FromProtoRefund(x)
	}
	return out
}
func ToProtoHold(v Hold) *pb.Hold {
	return &pb.Hold{Id: v.ID, TenantId: v.TenantID, AmountUnits: v.AmountUnits, State: v.State, JobId: v.JobID, ExpiresAt: v.ExpiresAt}
}
func FromProtoHold(v *pb.Hold) Hold {
	if v == nil {
		return Hold{}
	}
	return Hold{ID: v.Id, TenantID: v.TenantId, AmountUnits: v.AmountUnits, State: v.State, JobID: v.JobId, ExpiresAt: v.ExpiresAt}
}

func ToProtoCall(v Call) *pb.Call {
	return &pb.Call{Id: v.ID, Fingerprint: v.Fingerprint, State: v.State, InvocationId: v.InvocationID, Response: v.Response, Attempt: v.Attempt}
}
func FromProtoCall(v *pb.Call) Call {
	if v == nil {
		return Call{}
	}
	return Call{ID: v.Id, Fingerprint: v.Fingerprint, State: v.State, InvocationID: v.InvocationId, Response: v.Response, Attempt: v.Attempt}
}
func ToProtoCallPtr(v *Call) *pb.Call {
	if v == nil {
		return nil
	}
	return ToProtoCall(*v)
}
func FromProtoCallPtr(v *pb.Call) *Call {
	if v == nil {
		return nil
	}
	out := FromProtoCall(v)
	return &out
}

func ToProtoWebhook(v Webhook) *pb.Webhook {
	return &pb.Webhook{Id: v.ID, Kind: v.Kind, Body: v.Body, CreatedAt: v.CreatedAt}
}
func FromProtoWebhook(v *pb.Webhook) Webhook {
	if v == nil {
		return Webhook{}
	}
	return Webhook{ID: v.Id, Kind: v.Kind, Body: v.Body, CreatedAt: v.CreatedAt}
}

func ToProtoWebhookList(v []Webhook) []*pb.Webhook {
	out := make([]*pb.Webhook, len(v))
	for i, x := range v {
		out[i] = ToProtoWebhook(x)
	}
	return out
}
func FromProtoWebhookList(v []*pb.Webhook) []Webhook {
	out := make([]Webhook, len(v))
	for i, x := range v {
		out[i] = FromProtoWebhook(x)
	}
	return out
}
func ToProtoIdentity(v invocation.Identity) *pb.Identity {
	return &pb.Identity{Model: v.Model, TenantId: v.TenantID, OperationId: v.OperationID, JobId: v.JobID, Purpose: v.Purpose, TariffVersion: v.TariffVersion, LogicalCallId: v.LogicalCallID, ClaimToken: v.ClaimToken, HoldId: v.HoldID, Pool: v.Pool}
}
func FromProtoIdentity(v *pb.Identity) invocation.Identity {
	if v == nil {
		return invocation.Identity{}
	}
	return invocation.Identity{Model: v.Model, TenantID: v.TenantId, OperationID: v.OperationId, JobID: v.JobId, Purpose: v.Purpose, TariffVersion: v.TariffVersion, LogicalCallID: v.LogicalCallId, ClaimToken: v.ClaimToken, HoldID: v.HoldId, Pool: v.Pool}
}

func ToProtoGenerateRequest(v invocation.GenerateRequest) *pb.GenerateRequest {
	return &pb.GenerateRequest{Identity: ToProtoIdentity(v.Identity), SystemInstruction: v.SystemInstruction, Prompt: v.Prompt, JsonSchema: v.JSONSchema, Temperature: v.Temperature, MaxTokens: int64(v.MaxTokens), ExactInputKnown: v.ExactInputKnown, ExactInputTokens: int64(v.ExactInputTokens), InputFingerprint: v.InputFingerprint, CallGroup: v.CallGroup, CallAttempt: v.CallAttempt}
}
func FromProtoGenerateRequest(v *pb.GenerateRequest) invocation.GenerateRequest {
	if v == nil {
		return invocation.GenerateRequest{}
	}
	return invocation.GenerateRequest{Identity: FromProtoIdentity(v.Identity), SystemInstruction: v.SystemInstruction, Prompt: v.Prompt, JSONSchema: v.JsonSchema, Temperature: v.Temperature, MaxTokens: int(v.MaxTokens), ExactInputKnown: v.ExactInputKnown, ExactInputTokens: int(v.ExactInputTokens), InputFingerprint: v.InputFingerprint, CallGroup: v.CallGroup, CallAttempt: v.CallAttempt}
}

func ToProtoGenerateResponse(v invocation.GenerateResponse) *pb.GenerateResponse {
	return &pb.GenerateResponse{UsageKnown: v.UsageKnown, InvocationId: v.InvocationID, CachedTokens: int64(v.CachedTokens), ThinkingTokens: int64(v.ThinkingTokens), TotalTokens: int64(v.TotalTokens), Content: v.Content, PromptTokens: int64(v.PromptTokens), CandidateTokens: int64(v.CandidateTokens), ModelName: v.ModelName}
}
func FromProtoGenerateResponse(v *pb.GenerateResponse) invocation.GenerateResponse {
	if v == nil {
		return invocation.GenerateResponse{}
	}
	return invocation.GenerateResponse{UsageKnown: v.UsageKnown, InvocationID: v.InvocationId, CachedTokens: int(v.CachedTokens), ThinkingTokens: int(v.ThinkingTokens), TotalTokens: int(v.TotalTokens), Content: v.Content, PromptTokens: int(v.PromptTokens), CandidateTokens: int(v.CandidateTokens), ModelName: v.ModelName}
}
func ToProtoGenerateResponsePtr(v *invocation.GenerateResponse) *pb.GenerateResponse {
	if v == nil {
		return nil
	}
	return ToProtoGenerateResponse(*v)
}
func FromProtoGenerateResponsePtr(v *pb.GenerateResponse) *invocation.GenerateResponse {
	if v == nil {
		return nil
	}
	out := FromProtoGenerateResponse(v)
	return &out
}

func unixMillis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}
func fromMillis(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.UnixMilli(n)
}
func stringList(v []string) []string { return v }
