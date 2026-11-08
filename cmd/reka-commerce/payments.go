package main

import (
	"errors"
	"os"
	"strings"

	commerce "github.com/aleemkin/reka/internal/commerce/accounting"
	"github.com/aleemkin/reka/internal/commerce/payment/razorpay"
)

func paymentGateway(cfg commerce.Config) (*razorpay.Client, error) {
	key, secret, webhook := os.Getenv("RAZORPAY_KEY_ID"), os.Getenv("RAZORPAY_KEY_SECRET"), os.Getenv("RAZORPAY_WEBHOOK_SECRET")
	if key == "" && secret == "" && webhook == "" {
		if cfg.Mode == commerce.ModeEnforced {
			return nil, errors.New("enforced billing requires Razorpay configuration")
		}
		return nil, nil
	}
	if key == "" || secret == "" || webhook == "" || cfg.Mode == commerce.ModeOff || strings.TrimSpace(cfg.MerchantName) == "" {
		return nil, errors.New("payments require complete Razorpay credentials, merchant name, and shadow or enforced billing")
	}
	return razorpay.New(razorpay.Config{KeyID: key, KeySecret: secret, WebhookSecret: webhook, Environment: cfg.Environment})
}
