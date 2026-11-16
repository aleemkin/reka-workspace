package commerce

import "context"

// Backend is Core's local billing boundary. Inference uses the narrower RPC admission client.
type Backend interface {
	Mode() string
	Config() Config
	Balance(context.Context, string) (Balance, error)
	ListRates(context.Context) ([]RateCard, error)
	ListUsage(context.Context, string, Page) ([]Usage, error)
	ListPayments(context.Context, string, Page) ([]Checkout, error)
	ListReceipts(context.Context, string, Page) ([]Receipt, error)
	ResolveRate(context.Context) (RateCard, error)
	ReserveHold(context.Context, string, string, string, int64) (Hold, error)
	ReleaseHold(context.Context, string, string) error
	Checkout(context.Context, string, string, int64) (Checkout, error)
	VerifyCheckout(context.Context, string, string, string, string, string) (Checkout, error)
	ReceiveWebhook(context.Context, string, []byte, string) error
}
