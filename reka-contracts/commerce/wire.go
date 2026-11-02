package commerce

import (
	"time"

	"github.com/aleemkin/reka-contracts/invocation"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
)

func ToProtoConfig(value Config) *pb.Config {
	return &pb.Config{Mode: value.Mode, MerchantStatus: value.MerchantStatus, MerchantName: value.MerchantName, Environment: value.Environment, Rates: ToProtoRateCardList(value.Rates), Models: stringList(value.Models), InputTokenLimit: int64(value.InputTokenLimit), MinTopupPaise: value.MinTopupPaise, MaxTopupPaise: value.MaxTopupPaise, RequireRecoveryGate: value.RequireRecoveryGate, GatewayKeyId: value.GatewayKeyID, PaymentsEnabled: value.PaymentsEnabled}
}
func FromProtoConfig(value *pb.Config) Config {
	if value == nil {
		return Config{}
	}
	return Config{Mode: value.Mode, MerchantStatus: value.MerchantStatus, MerchantName: value.MerchantName, Environment: value.Environment, Rates: FromProtoRateCardList(value.Rates), Models: stringList(value.Models), InputTokenLimit: int(value.InputTokenLimit), MinTopupPaise: value.MinTopupPaise, MaxTopupPaise: value.MaxTopupPaise, RequireRecoveryGate: value.RequireRecoveryGate, GatewayKeyID: value.GatewayKeyId, PaymentsEnabled: value.PaymentsEnabled}
}

func ToProtoRateCard(value RateCard) *pb.RateCard {
	return &pb.RateCard{Version: value.Version, Model: value.Model, InputPaisePerMillion: value.InputPaisePerMillion, CachedPaisePerMillion: value.CachedPaisePerMillion, OutputPaisePerMillion: value.OutputPaisePerMillion, CreatedAt: value.CreatedAt}
}
func FromProtoRateCard(value *pb.RateCard) RateCard {
	if value == nil {
		return RateCard{}
	}
	return RateCard{Version: value.Version, Model: value.Model, InputPaisePerMillion: value.InputPaisePerMillion, CachedPaisePerMillion: value.CachedPaisePerMillion, OutputPaisePerMillion: value.OutputPaisePerMillion, CreatedAt: value.CreatedAt}
}

func ToProtoRateCardList(value []RateCard) []*pb.RateCard {
	out := make([]*pb.RateCard, len(value))
	for index, item := range value {
		out[index] = ToProtoRateCard(item)
	}
	return out
}
func FromProtoRateCardList(value []*pb.RateCard) []RateCard {
	out := make([]RateCard, len(value))
	for index, item := range value {
		out[index] = FromProtoRateCard(item)
	}
	return out
}
func ToProtoBalance(value Balance) *pb.Balance {
	return &pb.Balance{TenantId: value.TenantID, BalanceUnits: value.BalanceUnits, ReservedUnits: value.ReservedUnits, AvailableUnits: value.AvailableUnits, Suspended: value.Suspended, Mode: value.Mode, Currency: value.Currency}
}
func FromProtoBalance(value *pb.Balance) Balance {
	if value == nil {
		return Balance{}
	}
	return Balance{TenantID: value.TenantId, BalanceUnits: value.BalanceUnits, ReservedUnits: value.ReservedUnits, AvailableUnits: value.AvailableUnits, Suspended: value.Suspended, Mode: value.Mode, Currency: value.Currency}
}

func ToProtoPage(value Page) *pb.Page {
	return &pb.Page{Limit: int64(value.Limit), Before: value.Before}
}
func FromProtoPage(value *pb.Page) Page {
	if value == nil {
		return Page{}
	}
	return Page{Limit: int(value.Limit), Before: value.Before}
}

func ToProtoUsage(value Usage) *pb.Usage {
	return &pb.Usage{Id: value.ID, TenantId: value.TenantID, LogicalCallId: value.LogicalCallID, JobId: value.JobID, OperationId: value.OperationID, Model: value.Model, ActualModel: value.ActualModel, TariffVersion: value.TariffVersion, Outcome: value.Outcome, UsageKnown: value.UsageKnown, Disposition: value.Disposition, InputTokens: value.InputTokens, CachedTokens: value.CachedTokens, OutputTokens: value.OutputTokens, ThinkingTokens: value.ThinkingTokens, TotalTokens: value.TotalTokens, ChargeUnits: value.ChargeUnits, CreatedAt: value.CreatedAt}
}
func FromProtoUsage(value *pb.Usage) Usage {
	if value == nil {
		return Usage{}
	}
	return Usage{ID: value.Id, TenantID: value.TenantId, LogicalCallID: value.LogicalCallId, JobID: value.JobId, OperationID: value.OperationId, Model: value.Model, ActualModel: value.ActualModel, TariffVersion: value.TariffVersion, Outcome: value.Outcome, UsageKnown: value.UsageKnown, Disposition: value.Disposition, InputTokens: value.InputTokens, CachedTokens: value.CachedTokens, OutputTokens: value.OutputTokens, ThinkingTokens: value.ThinkingTokens, TotalTokens: value.TotalTokens, ChargeUnits: value.ChargeUnits, CreatedAt: value.CreatedAt}
}

func ToProtoUsageList(value []Usage) []*pb.Usage {
	out := make([]*pb.Usage, len(value))
	for index, item := range value {
		out[index] = ToProtoUsage(item)
	}
	return out
}
func FromProtoUsageList(value []*pb.Usage) []Usage {
	out := make([]Usage, len(value))
	for index, item := range value {
		out[index] = FromProtoUsage(item)
	}
	return out
}
func ToProtoCheckout(value Checkout) *pb.Checkout {
	return &pb.Checkout{Id: value.ID, TenantId: value.TenantID, AmountPaise: value.AmountPaise, Currency: value.Currency, Environment: value.Environment, OrderId: value.OrderID, PaymentId: value.PaymentID, State: value.State, CreatedAt: value.CreatedAt}
}
func FromProtoCheckout(value *pb.Checkout) Checkout {
	if value == nil {
		return Checkout{}
	}
	return Checkout{ID: value.Id, TenantID: value.TenantId, AmountPaise: value.AmountPaise, Currency: value.Currency, Environment: value.Environment, OrderID: value.OrderId, PaymentID: value.PaymentId, State: value.State, CreatedAt: value.CreatedAt}
}

func ToProtoCheckoutList(value []Checkout) []*pb.Checkout {
	out := make([]*pb.Checkout, len(value))
	for index, item := range value {
		out[index] = ToProtoCheckout(item)
	}
	return out
}
func FromProtoCheckoutList(value []*pb.Checkout) []Checkout {
	out := make([]Checkout, len(value))
	for index, item := range value {
		out[index] = FromProtoCheckout(item)
	}
	return out
}
func ToProtoCapture(value Capture) *pb.Capture {
	return &pb.Capture{CheckoutId: value.CheckoutID, OrderId: value.OrderID, PaymentId: value.PaymentID, Environment: value.Environment, AmountPaise: value.AmountPaise, Currency: value.Currency}
}
func FromProtoCapture(value *pb.Capture) Capture {
	if value == nil {
		return Capture{}
	}
	return Capture{CheckoutID: value.CheckoutId, OrderID: value.OrderId, PaymentID: value.PaymentId, Environment: value.Environment, AmountPaise: value.AmountPaise, Currency: value.Currency}
}

func ToProtoReceipt(value Receipt) *pb.Receipt {
	return &pb.Receipt{Id: value.ID, PaymentId: value.PaymentID, AmountPaise: value.AmountPaise, Currency: value.Currency, MerchantName: value.MerchantName, MerchantStatus: value.MerchantStatus, CreatedAt: value.CreatedAt}
}
func FromProtoReceipt(value *pb.Receipt) Receipt {
	if value == nil {
		return Receipt{}
	}
	return Receipt{ID: value.Id, PaymentID: value.PaymentId, AmountPaise: value.AmountPaise, Currency: value.Currency, MerchantName: value.MerchantName, MerchantStatus: value.MerchantStatus, CreatedAt: value.CreatedAt}
}

func ToProtoReceiptList(value []Receipt) []*pb.Receipt {
	out := make([]*pb.Receipt, len(value))
	for index, item := range value {
		out[index] = ToProtoReceipt(item)
	}
	return out
}
func FromProtoReceiptList(value []*pb.Receipt) []Receipt {
	out := make([]Receipt, len(value))
	for index, item := range value {
		out[index] = FromProtoReceipt(item)
	}
	return out
}
func ToProtoRefund(value Refund) *pb.Refund {
	return &pb.Refund{Id: value.ID, TenantId: value.TenantID, PaymentId: value.PaymentID, AmountPaise: value.AmountPaise, GatewayRefundId: value.GatewayRefundID, State: value.State, CreatedAt: value.CreatedAt}
}
func FromProtoRefund(value *pb.Refund) Refund {
	if value == nil {
		return Refund{}
	}
	return Refund{ID: value.Id, TenantID: value.TenantId, PaymentID: value.PaymentId, AmountPaise: value.AmountPaise, GatewayRefundID: value.GatewayRefundId, State: value.State, CreatedAt: value.CreatedAt}
}

func ToProtoRefundList(value []Refund) []*pb.Refund {
	out := make([]*pb.Refund, len(value))
	for index, item := range value {
		out[index] = ToProtoRefund(item)
	}
	return out
}
func FromProtoRefundList(value []*pb.Refund) []Refund {
	out := make([]Refund, len(value))
	for index, item := range value {
		out[index] = FromProtoRefund(item)
	}
	return out
}
func ToProtoHold(value Hold) *pb.Hold {
	return &pb.Hold{Id: value.ID, TenantId: value.TenantID, AmountUnits: value.AmountUnits, State: value.State, JobId: value.JobID, ExpiresAt: value.ExpiresAt}
}
func FromProtoHold(value *pb.Hold) Hold {
	if value == nil {
		return Hold{}
	}
	return Hold{ID: value.Id, TenantID: value.TenantId, AmountUnits: value.AmountUnits, State: value.State, JobID: value.JobId, ExpiresAt: value.ExpiresAt}
}

func ToProtoCall(value Call) *pb.Call {
	return &pb.Call{Id: value.ID, Fingerprint: value.Fingerprint, State: value.State, InvocationId: value.InvocationID, Response: value.Response, Attempt: value.Attempt}
}
func FromProtoCall(value *pb.Call) Call {
	if value == nil {
		return Call{}
	}
	return Call{ID: value.Id, Fingerprint: value.Fingerprint, State: value.State, InvocationID: value.InvocationId, Response: value.Response, Attempt: value.Attempt}
}
func ToProtoCallPtr(value *Call) *pb.Call {
	if value == nil {
		return nil
	}
	return ToProtoCall(*value)
}
func FromProtoCallPtr(value *pb.Call) *Call {
	if value == nil {
		return nil
	}
	out := FromProtoCall(value)
	return &out
}

func ToProtoWebhook(value Webhook) *pb.Webhook {
	return &pb.Webhook{Id: value.ID, Kind: value.Kind, Body: value.Body, CreatedAt: value.CreatedAt}
}
func FromProtoWebhook(value *pb.Webhook) Webhook {
	if value == nil {
		return Webhook{}
	}
	return Webhook{ID: value.Id, Kind: value.Kind, Body: value.Body, CreatedAt: value.CreatedAt}
}

func ToProtoWebhookList(value []Webhook) []*pb.Webhook {
	out := make([]*pb.Webhook, len(value))
	for index, item := range value {
		out[index] = ToProtoWebhook(item)
	}
	return out
}
func FromProtoWebhookList(value []*pb.Webhook) []Webhook {
	out := make([]Webhook, len(value))
	for index, item := range value {
		out[index] = FromProtoWebhook(item)
	}
	return out
}
func ToProtoIdentity(value invocation.Identity) *pb.Identity {
	return &pb.Identity{Model: value.Model, TenantId: value.TenantID, OperationId: value.OperationID, JobId: value.JobID, Purpose: value.Purpose, TariffVersion: value.TariffVersion, LogicalCallId: value.LogicalCallID, ClaimToken: value.ClaimToken, HoldId: value.HoldID, Pool: value.Pool}
}
func FromProtoIdentity(value *pb.Identity) invocation.Identity {
	if value == nil {
		return invocation.Identity{}
	}
	return invocation.Identity{Model: value.Model, TenantID: value.TenantId, OperationID: value.OperationId, JobID: value.JobId, Purpose: value.Purpose, TariffVersion: value.TariffVersion, LogicalCallID: value.LogicalCallId, ClaimToken: value.ClaimToken, HoldID: value.HoldId, Pool: value.Pool}
}

func ToProtoGenerateRequest(value invocation.GenerateRequest) *pb.GenerateRequest {
	return &pb.GenerateRequest{Identity: ToProtoIdentity(value.Identity), SystemInstruction: value.SystemInstruction, Prompt: value.Prompt, JsonSchema: value.JSONSchema, Temperature: value.Temperature, MaxTokens: int64(value.MaxTokens), ExactInputKnown: value.ExactInputKnown, ExactInputTokens: int64(value.ExactInputTokens), InputFingerprint: value.InputFingerprint, CallGroup: value.CallGroup, CallAttempt: value.CallAttempt}
}
func FromProtoGenerateRequest(value *pb.GenerateRequest) invocation.GenerateRequest {
	if value == nil {
		return invocation.GenerateRequest{}
	}
	return invocation.GenerateRequest{Identity: FromProtoIdentity(value.Identity), SystemInstruction: value.SystemInstruction, Prompt: value.Prompt, JSONSchema: value.JsonSchema, Temperature: value.Temperature, MaxTokens: int(value.MaxTokens), ExactInputKnown: value.ExactInputKnown, ExactInputTokens: int(value.ExactInputTokens), InputFingerprint: value.InputFingerprint, CallGroup: value.CallGroup, CallAttempt: value.CallAttempt}
}

func ToProtoGenerateResponse(value invocation.GenerateResponse) *pb.GenerateResponse {
	return &pb.GenerateResponse{UsageKnown: value.UsageKnown, InvocationId: value.InvocationID, CachedTokens: int64(value.CachedTokens), ThinkingTokens: int64(value.ThinkingTokens), TotalTokens: int64(value.TotalTokens), Content: value.Content, PromptTokens: int64(value.PromptTokens), CandidateTokens: int64(value.CandidateTokens), ModelName: value.ModelName}
}
func FromProtoGenerateResponse(value *pb.GenerateResponse) invocation.GenerateResponse {
	if value == nil {
		return invocation.GenerateResponse{}
	}
	return invocation.GenerateResponse{UsageKnown: value.UsageKnown, InvocationID: value.InvocationId, CachedTokens: int(value.CachedTokens), ThinkingTokens: int(value.ThinkingTokens), TotalTokens: int(value.TotalTokens), Content: value.Content, PromptTokens: int(value.PromptTokens), CandidateTokens: int(value.CandidateTokens), ModelName: value.ModelName}
}
func ToProtoGenerateResponsePtr(value *invocation.GenerateResponse) *pb.GenerateResponse {
	if value == nil {
		return nil
	}
	return ToProtoGenerateResponse(*value)
}
func FromProtoGenerateResponsePtr(value *pb.GenerateResponse) *invocation.GenerateResponse {
	if value == nil {
		return nil
	}
	out := FromProtoGenerateResponse(value)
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
func stringList(value []string) []string { return value }
