// Package workersai parses the Cloudflare Workers AI account pool shared by
// the inference and commerce services.
package workersai

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Account is one Cloudflare account that can run Workers AI models.
type Account struct {
	// Name is a stable label used in logs, balancing and usage records.
	Name string `json:"name"`
	// AccountID is the 32-character Cloudflare account identifier.
	AccountID string `json:"accountId"`
	// APIToken is an account-scoped token with Workers AI run permission.
	// Commerce receives the pool without tokens.
	APIToken string `json:"apiToken,omitempty"`
	// Weight scales this account's share of traffic; the default is 1.
	Weight int64 `json:"weight,omitempty"`
	// DailyNeuronLimit stops selection after this many neurons per UTC day.
	// Zero means unlimited.
	DailyNeuronLimit int64 `json:"dailyNeuronLimit,omitempty"`
}

var (
	accountIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
	namePattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
)

// LoadFile reads a mounted JSON account pool or secrets.workersAIAccounts from
// a local Helm values YAML file. Tokens are required only for dispatch.
func LoadFile(path string, requireTokens bool) ([]Account, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("WORKERS_AI_ACCOUNTS_FILE is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read Workers AI accounts: %w", err)
	}
	if ext := strings.ToLower(filepath.Ext(path)); ext == ".yaml" || ext == ".yml" {
		var values struct {
			Secrets struct {
				Accounts []map[string]any `yaml:"workersAIAccounts"`
			} `yaml:"secrets"`
		}
		if err := yaml.Unmarshal(data, &values); err != nil {
			return nil, errors.New("invalid Workers AI secrets YAML")
		}
		data, err = json.Marshal(values.Secrets.Accounts)
		if err != nil {
			return nil, errors.New("invalid secrets.workersAIAccounts")
		}
	}
	return Parse(data, requireTokens)
}

// Parse validates and normalizes an account pool.
func Parse(data []byte, requireTokens bool) ([]Account, error) {
	var accounts []Account
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&accounts); err != nil {
		return nil, errors.New("the Workers AI accounts file must be a JSON array of {name, accountId, apiToken, weight, dailyNeuronLimit}")
	}
	if len(accounts) == 0 {
		return nil, errors.New("at least one Workers AI account is required")
	}
	seenNames := map[string]bool{}
	seenIDs := map[string]bool{}
	for i := range accounts {
		a := &accounts[i]
		a.AccountID = strings.ToLower(strings.TrimSpace(a.AccountID))
		a.APIToken = strings.TrimSpace(a.APIToken)
		if !namePattern.MatchString(a.Name) {
			return nil, fmt.Errorf("account %d: name must be lowercase letters, digits or hyphens", i+1)
		}
		if !accountIDPattern.MatchString(a.AccountID) {
			return nil, fmt.Errorf("account %q: accountId must be 32 hexadecimal characters", a.Name)
		}
		if seenNames[a.Name] || seenIDs[a.AccountID] {
			return nil, fmt.Errorf("account %q is listed twice", a.Name)
		}
		seenNames[a.Name], seenIDs[a.AccountID] = true, true
		if requireTokens && (a.APIToken == "" || strings.ContainsAny(a.APIToken, "\r\n ")) {
			return nil, fmt.Errorf("account %q: apiToken is required", a.Name)
		}
		if a.Weight == 0 {
			a.Weight = 1
		}
		if a.Weight < 1 || a.Weight > 1000 {
			return nil, fmt.Errorf("account %q: weight must be between 1 and 1000", a.Name)
		}
		if a.DailyNeuronLimit < 0 {
			return nil, fmt.Errorf("account %q: dailyNeuronLimit cannot be negative", a.Name)
		}
	}
	return accounts, nil
}
