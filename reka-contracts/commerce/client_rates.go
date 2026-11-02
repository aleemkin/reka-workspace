package commerce

import (
	"context"
	"time"

	pb "github.com/aleemkin/reka-contracts/rpc/v1"
)

func (client *Client) PublishRate(ctx context.Context, rate RateCard) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.PublishRate(ctx, &pb.PublishRateRequest{R: ToProtoRateCard(rate)})
	if err != nil {
		return DecodeError(err)
	}
	_ = reply
	return nil
}

func (client *Client) ResolveRate(ctx context.Context, model string) (RateCard, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ResolveRate(ctx, &pb.ResolveRateRequest{Model: model})
	var zeroRate RateCard
	if err != nil {
		return zeroRate, DecodeError(err)
	}
	return FromProtoRateCard(reply.Value), nil
}

func (client *Client) GetRate(ctx context.Context, version string) (RateCard, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.GetRate(ctx, &pb.GetRateRequest{Version: version})
	var zeroRate RateCard
	if err != nil {
		return zeroRate, DecodeError(err)
	}
	return FromProtoRateCard(reply.Value), nil
}

func (client *Client) ListRates(ctx context.Context) ([]RateCard, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	reply, err := client.rpc.ListRates(ctx, &pb.ListRatesRequest{})
	var zeroRates []RateCard
	if err != nil {
		return zeroRates, DecodeError(err)
	}
	return FromProtoRateCardList(reply.Value), nil
}
