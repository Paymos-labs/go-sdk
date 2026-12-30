package paymos

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"testing"
	"time"
)

type discoveryContractFixtures struct {
	Resources map[string][]json.RawMessage `json:"resources"`
	Vectors   struct {
		ProblemDetails struct {
			WithdrawalFeeExceeded         json.RawMessage `json:"withdrawal_fee_exceeded"`
			WithdrawalIdempotencyConflict json.RawMessage `json:"withdrawal_idempotency_conflict"`
		} `json:"problem_details"`
		Catalog struct {
			Get struct {
				Method   string          `json:"method"`
				Path     string          `json:"path"`
				Response json.RawMessage `json:"response"`
			} `json:"get"`
		} `json:"catalog"`
		Rates struct {
			Get struct {
				Method   string          `json:"method"`
				Path     string          `json:"path"`
				Response json.RawMessage `json:"response"`
			} `json:"get"`
		} `json:"rates"`
		Projects struct {
			PaymentMethods struct {
				Method   string          `json:"method"`
				Path     string          `json:"path"`
				Response json.RawMessage `json:"response"`
			} `json:"payment_methods"`
		} `json:"projects"`
		Withdrawals struct {
			Options struct {
				Method   string          `json:"method"`
				Path     string          `json:"path"`
				Response json.RawMessage `json:"response"`
			} `json:"options"`
			Estimate struct {
				Method   string          `json:"method"`
				Path     string          `json:"path"`
				Body     json.RawMessage `json:"body"`
				Response json.RawMessage `json:"response"`
			} `json:"estimate"`
			CreateControls struct {
				Method string          `json:"method"`
				Path   string          `json:"path"`
				Body   json.RawMessage `json:"body"`
			} `json:"create_controls"`
		} `json:"withdrawals"`
	} `json:"vectors"`
}

func loadDiscoveryContract(t *testing.T) discoveryContractFixtures {
	t.Helper()
	raw, err := os.ReadFile("conformance/contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures discoveryContractFixtures
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	return fixtures
}

func TestDiscoveryContractOperationCount(t *testing.T) {
	fixtures := loadDiscoveryContract(t)
	total := 0
	for _, ops := range fixtures.Resources {
		total += len(ops)
	}
	if total != 30 {
		t.Fatalf("expected 30 contract operations, got %d", total)
	}
}

func TestGetCatalogIsAnonymousAndForwardCompatible(t *testing.T) {
	fixtures := loadDiscoveryContract(t)
	var wire map[string]any
	if err := json.Unmarshal(fixtures.Vectors.Catalog.Get.Response, &wire); err != nil {
		t.Fatal(err)
	}
	items := wire["items"].([]any)
	items = append(items, map[string]any{
		"currency":                    "EURC",
		"network":                     "FUTURE_L2_NET",
		"chain_id":                    999999,
		"token_decimals":              6,
		"withdrawal_amount_precision": 6,
		"contract_address":            nil,
		"deposit_status":              "future_deposit_status",
		"withdrawal_status":           "future_withdrawal_status",
		"min_deposit":                 nil,
		"min_withdrawal":              "0.000001",
	})
	wire["items"] = items
	payload, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}

	clockCalled := false
	var captured *http.Request
	client, err := NewClient(
		"pk_test_key",
		"sk_test_secret",
		WithHTTPClient(roundTripper(func(r *http.Request) (*http.Response, error) {
			captured = r.Clone(r.Context())
			return jsonResponse(200, string(payload)), nil
		})),
		WithRetry(0, 0),
		WithClock(func() time.Time {
			clockCalled = true
			return time.Unix(1700000000, 0)
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	catalog, err := client.Catalog.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if clockCalled {
		t.Fatal("anonymous GET /v1/catalog must not invoke clock for HMAC signing")
	}
	if captured == nil || captured.Method != "GET" || captured.URL.RequestURI() != "/v1/catalog" {
		t.Fatalf("unexpected request: %#v", captured)
	}
	if captured.Header.Get("Authorization") != "" {
		t.Fatalf("anonymous /v1/catalog must not send Authorization header, got %q", captured.Header.Get("Authorization"))
	}
	if captured.Header.Get("X-Request-Timestamp") != "" {
		t.Fatalf("anonymous /v1/catalog must not send X-Request-Timestamp header, got %q", captured.Header.Get("X-Request-Timestamp"))
	}
	if catalog.MinInvoiceUSD != "1.00" || catalog.MaxInvoiceUSD != "1000000.00" {
		t.Fatalf("unexpected USD bounds: %#v", catalog)
	}
	if len(catalog.Items) != 2 || catalog.Items[1].Network != "FUTURE_L2_NET" ||
		catalog.Items[1].DepositStatus != "future_deposit_status" ||
		catalog.Items[1].WithdrawalStatus != "future_withdrawal_status" {
		t.Fatalf("unknown future catalog values must survive unmodified: %#v", catalog.Items)
	}
}

func TestGetRatesSortsRepeatableFiltersAndSignsQuery(t *testing.T) {
	fixtures := loadDiscoveryContract(t)
	var requests []*http.Request
	client := stubClient(t, func(r *http.Request) (*http.Response, error) {
		requests = append(requests, r.Clone(r.Context()))
		return jsonResponse(200, string(fixtures.Vectors.Rates.Get.Response)), nil
	})

	rates, err := client.Rates.Get(context.Background(), RatesParams{
		Fiat:     []string{"USD", "EUR"},
		Currency: []string{"USDT", "USDC"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Rates.Get(context.Background(), RatesParams{}); err != nil {
		t.Fatal(err)
	}

	if len(rates.Items) != 1 || rates.Items[0].Rate != "1" || rates.Items[0].AsOf != 1766700000 {
		t.Fatalf("unexpected rates: %#v", rates)
	}
	const wantQuery = "?currency=USDC&currency=USDT&fiat=EUR&fiat=USD"
	if requests[0].URL.RequestURI() != "/v1/rates"+wantQuery {
		t.Fatalf("expected sorted RFC 3986 query %q, got %q", "/v1/rates"+wantQuery, requests[0].URL.RequestURI())
	}
	wantAuth := AuthorizationHeader("pk_test_key", "sk_test_secret", "1700000000", "GET", "/v1/rates", wantQuery, nil)
	if requests[0].Header.Get("Authorization") != wantAuth {
		t.Fatalf("rates signature mismatch: got %q want %q", requests[0].Header.Get("Authorization"), wantAuth)
	}
	if requests[1].URL.RequestURI() != "/v1/rates" {
		t.Fatalf("empty RatesParams must send no query, got %q", requests[1].URL.RequestURI())
	}
}

func TestGetProjectPaymentMethodsEncodesIDAndDecodesFields(t *testing.T) {
	fixtures := loadDiscoveryContract(t)
	var gotURI string
	var gotAuth string
	client := stubClient(t, func(r *http.Request) (*http.Response, error) {
		gotURI = r.URL.RequestURI()
		gotAuth = r.Header.Get("Authorization")
		return jsonResponse(200, string(fixtures.Vectors.Projects.PaymentMethods.Response)), nil
	})

	methods, err := client.Projects.PaymentMethods(context.Background(), "prj/a ?")
	if err != nil {
		t.Fatal(err)
	}
	if gotURI != "/v1/projects/prj%2Fa%20%3F/payment-methods" {
		t.Fatalf("expected URL-encoded project_id, got %q", gotURI)
	}
	if gotAuth == "" {
		t.Fatal("project payment-methods must be HMAC-signed")
	}
	if methods.ProjectID != "prj_1" || methods.IsTest || methods.MinInvoiceUSD != "1.00" ||
		methods.MaxInvoiceUSD != "1000000.00" || methods.MaxDepositUSD == nil || *methods.MaxDepositUSD != "50000.00" ||
		methods.CustomerFeePercent != 0 || methods.PaymentWindowSeconds != 1800 ||
		!reflect.DeepEqual(methods.FiatCurrencies, []string{"USD", "EUR"}) {
		t.Fatalf("unexpected ProjectPaymentMethods: %#v", methods)
	}
	if len(methods.Items) != 1 || methods.Items[0].TokenDecimals != 6 ||
		methods.Items[0].MinDeposit == nil || *methods.Items[0].MinDeposit != "1" {
		t.Fatalf("unexpected payment method item: %#v", methods.Items)
	}

	if _, err := client.Projects.PaymentMethods(context.Background(), "   "); err == nil {
		t.Fatal("blank project_id must fail locally")
	}
}

func TestWithdrawalOptionsEstimateMaxFeeAndListChainFields(t *testing.T) {
	fixtures := loadDiscoveryContract(t)
	var estimateWire map[string]any
	if err := json.Unmarshal(fixtures.Vectors.Withdrawals.Estimate.Response, &estimateWire); err != nil {
		t.Fatal(err)
	}
	estimateWire["network"] = "FUTURE_CHAIN"
	estimateWire["destination_state"] = "future_state"
	estimateWire["blockers"] = []string{"whitelist_required", "future_policy_blocker"}
	estimateJSON, err := json.Marshal(estimateWire)
	if err != nil {
		t.Fatal(err)
	}

	listJSON := `{"items":[{"withdrawal_id":"wdr_1","external_order_id":"payout-order-1","status":"completed",` +
		`"is_final":true,"is_test":false,"amount":"10","fee":"0.85","currency":"USDT","network":"TRC20",` +
		`"destination_address":"TLa2f6VPqDgRE67v1736s7bJ8Ray5wYjU7","tx_hash":"0xdeadbeef",` +
		`"explorer_url":"https://tronscan.org/#/transaction/0xdeadbeef","created_at":1766700000,"completed_at":1766700060}],` +
		`"next_cursor":null}`

	responses := []string{
		string(fixtures.Vectors.Withdrawals.Options.Response),
		string(estimateJSON),
		string(estimateJSON),
		`{"withdrawal_id":"wdr_1"}`,
		`{"withdrawal_id":"wdr_2"}`,
		listJSON,
	}
	var routes []string
	var bodies [][]byte
	call := 0
	client := stubClient(t, func(r *http.Request) (*http.Response, error) {
		routes = append(routes, r.Method+" "+r.URL.RequestURI())
		rawBody, readErr := io.ReadAll(r.Body)
		if readErr != nil {
			return nil, readErr
		}
		bodies = append(bodies, rawBody)
		resp := responses[call]
		call++
		return jsonResponse(200, resp), nil
	})
	ctx := context.Background()

	options, err := client.Withdrawals.Options(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if options.IsTest || len(options.Items) != 1 || options.Items[0].Fee == nil || *options.Items[0].Fee != "0.85" ||
		options.Items[0].ColdDestinationFee == nil || *options.Items[0].ColdDestinationFee != "1.7" ||
		options.Limits.MaxAmountUSD == nil || *options.Limits.MaxAmountUSD != "50000.00" ||
		options.Limits.FreeSlots == nil || *options.Limits.FreeSlots != 19 {
		t.Fatalf("unexpected withdrawal options: %#v", options)
	}

	dest := "TF5sU8ARfUXFwxrdHoQbnU8iEtmkuG8Mpk"
	amt := "10"
	estimate, err := client.Withdrawals.Estimate(ctx, EstimateWithdrawalParams{
		Currency:           "USDT",
		Network:            "TRC20",
		DestinationAddress: &dest,
		Amount:             &amt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if estimate.Network != "FUTURE_CHAIN" || estimate.DestinationState != "future_state" ||
		!reflect.DeepEqual(estimate.Blockers, []string{"whitelist_required", "future_policy_blocker"}) ||
		estimate.TotalDebit == nil || *estimate.TotalDebit != "11.7" ||
		estimate.SufficientBalance == nil || !*estimate.SufficientBalance {
		t.Fatalf("unexpected withdrawal estimate: %#v", estimate)
	}
	var gotEstimateBody, wantEstimateBody map[string]any
	if err := json.Unmarshal(bodies[1], &gotEstimateBody); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(fixtures.Vectors.Withdrawals.Estimate.Body, &wantEstimateBody); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotEstimateBody, wantEstimateBody) {
		t.Fatalf("estimate body mismatch:\n got %s\nwant %s", string(bodies[1]), string(fixtures.Vectors.Withdrawals.Estimate.Body))
	}

	if _, err := client.Withdrawals.Estimate(ctx, EstimateWithdrawalParams{
		Currency: "USDT",
		Network:  "TRC20",
	}); err != nil {
		t.Fatal(err)
	}
	var minimalEstimateBody map[string]any
	if err := json.Unmarshal(bodies[2], &minimalEstimateBody); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(minimalEstimateBody, map[string]any{"currency": "USDT", "network": "TRC20"}) {
		t.Fatalf("minimal estimate must omit nil optional fields, got %s", string(bodies[2]))
	}

	maxFee := "1.00"
	if _, err := client.Withdrawals.Create(ctx, CreateWithdrawalParams{
		Amount:             "10",
		Currency:           "USDT",
		Network:            "TRC20",
		DestinationAddress: "TLa2f6VPqDgRE67v1736s7bJ8Ray5wYjU7",
		ExternalOrderID:    "payout-order-1",
		MaxFee:             &maxFee,
	}); err != nil {
		t.Fatal(err)
	}
	var gotCreateBody, wantCreateBody map[string]any
	if err := json.Unmarshal(bodies[3], &gotCreateBody); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(fixtures.Vectors.Withdrawals.CreateControls.Body, &wantCreateBody); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotCreateBody, wantCreateBody) {
		t.Fatalf("create with max_fee body mismatch:\n got %s\nwant %s", string(bodies[3]), string(fixtures.Vectors.Withdrawals.CreateControls.Body))
	}

	if _, err := client.Withdrawals.Create(ctx, CreateWithdrawalParams{
		Amount:             "10",
		Currency:           "USDT",
		Network:            "TRC20",
		DestinationAddress: "TLa2f6VPqDgRE67v1736s7bJ8Ray5wYjU7",
		ExternalOrderID:    "payout-order-2",
	}); err != nil {
		t.Fatal(err)
	}
	var noMaxFeeBody map[string]any
	if err := json.Unmarshal(bodies[4], &noMaxFeeBody); err != nil {
		t.Fatal(err)
	}
	if _, present := noMaxFeeBody["max_fee"]; present {
		t.Fatalf("nil MaxFee must be omitted from JSON body, got %s", string(bodies[4]))
	}

	page, err := client.Withdrawals.List(ctx, WithdrawalListParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].TxHash == nil || *page.Items[0].TxHash != "0xdeadbeef" ||
		page.Items[0].ExplorerURL == nil || *page.Items[0].ExplorerURL != "https://tronscan.org/#/transaction/0xdeadbeef" {
		t.Fatalf("withdrawal list item must decode tx_hash and explorer_url: %#v", page.Items)
	}

	wantRoutes := []string{
		"GET /v1/withdrawals/options",
		"POST /v1/withdrawals/estimate",
		"POST /v1/withdrawals/estimate",
		"POST /v1/withdrawals",
		"POST /v1/withdrawals",
		"GET /v1/withdrawals",
	}
	if !reflect.DeepEqual(routes, wantRoutes) {
		t.Fatalf("route mismatch:\nwant %#v\n got %#v", wantRoutes, routes)
	}
}

func TestProblemDetails409WithdrawalExtensions(t *testing.T) {
	fixtures := loadDiscoveryContract(t)
	responses := []string{
		string(fixtures.Vectors.ProblemDetails.WithdrawalFeeExceeded),
		string(fixtures.Vectors.ProblemDetails.WithdrawalIdempotencyConflict),
	}
	call := 0
	client := stubClient(t, func(*http.Request) (*http.Response, error) {
		body := responses[call]
		call++
		return jsonResponse(409, body), nil
	})
	ctx := context.Background()

	_, err := client.Withdrawals.Create(ctx, CreateWithdrawalParams{
		Amount: "10", Currency: "USDT", Network: "TRC20",
		DestinationAddress: "TLa2f6VPqDgRE67v1736s7bJ8Ray5wYjU7", ExternalOrderID: "payout-order-1",
	})
	var feeErr *APIError
	if !errors.As(err, &feeErr) || feeErr.Status != 409 || feeErr.Kind() != "conflict" ||
		feeErr.Code() != "withdrawal_fee_exceeded" ||
		feeErr.ActualFee() == nil || *feeErr.ActualFee() != "1.7" ||
		feeErr.MaxFee() == nil || *feeErr.MaxFee() != "1.0" ||
		feeErr.ExistingWithdrawalID() != nil || len(feeErr.ConflictingFields()) != 0 {
		t.Fatalf("expected withdrawal_fee_exceeded extensions, got %#v", err)
	}

	_, err = client.Withdrawals.Create(ctx, CreateWithdrawalParams{
		Amount: "10", Currency: "USDT", Network: "TRC20",
		DestinationAddress: "TLa2f6VPqDgRE67v1736s7bJ8Ray5wYjU7", ExternalOrderID: "payout-order-1",
	})
	var conflictErr *APIError
	if !errors.As(err, &conflictErr) || conflictErr.Status != 409 || conflictErr.Kind() != "conflict" ||
		conflictErr.Code() != "withdrawal_idempotency_conflict" ||
		conflictErr.ExistingWithdrawalID() == nil || *conflictErr.ExistingWithdrawalID() != "wdr_74BPZFhr9qy9Uz2fbRkdJX" ||
		!reflect.DeepEqual(conflictErr.ConflictingFields(), []string{"amount", "network"}) ||
		conflictErr.ActualFee() != nil || conflictErr.MaxFee() != nil {
		t.Fatalf("expected withdrawal_idempotency_conflict extensions, got %#v", err)
	}
}

func TestBaseURLOriginValidation(t *testing.T) {
	validCases := []struct {
		input string
		want  string
	}{
		{"https://api.paymos.io", "https://api.paymos.io"},
		{"https://api.paymos.io/", "https://api.paymos.io"},
		{"https://sandbox.paymos.io:8443/", "https://sandbox.paymos.io:8443"},
		{"http://localhost:8080", "http://localhost:8080"},
		{"http://localhost:8080/", "http://localhost:8080"},
		{"http://127.0.0.1:8080", "http://127.0.0.1:8080"},
		{"http://127.0.0.1:8080/", "http://127.0.0.1:8080"},
		{"http://[::1]:8080", "http://[::1]:8080"},
		{"http://[::1]:8080/", "http://[::1]:8080"},
	}
	for _, tc := range validCases {
		client, err := NewClient("pk_test_key", "sk_test_secret", WithBaseURL(tc.input))
		if err != nil {
			t.Fatalf("expected valid base URL %q to succeed, got %v", tc.input, err)
		}
		if client.baseURL != tc.want {
			t.Fatalf("base URL %q normalized to %q, want %q", tc.input, client.baseURL, tc.want)
		}
	}

	invalidURLs := []string{
		"",
		"   ",
		"http://api.paymos.io",
		"http://example.com:8080",
		"ftp://api.paymos.io",
		"https://",
		"https://:443",
		"https://api.paymos.io:",
		"https:api.paymos.io",
		"https://api.paymos.io/v1",
		"https://api.paymos.io/proxy",
		"https://api.paymos.io//",
		"https://api.paymos.io///",
		"http://127.0.0.1:8080/v1",
		"http://127.0.0.1:8080///",
		"https://api.paymos.io/.",
		"https://api.paymos.io/a/..",
		"https://api.paymos.io?foo=bar",
		"https://api.paymos.io/?foo=bar",
		"https://api.paymos.io?",
		"https://api.paymos.io#frag",
		"https://api.paymos.io/#frag",
		"https://api.paymos.io#",
		"https://user:pass@api.paymos.io",
		"https://user@api.paymos.io",
		"https://:pass@api.paymos.io",
		"https://@api.paymos.io",
		"http://user:pass@127.0.0.1:8080",
		"https://%6c%6f%63%61%6c%68%6f%73%74",
		"http://%6c%6f%63%61%6c%68%6f%73%74:8080",
		"https://api.paymos.io%2e",
		"http://[::1%25eth0]:8080",
		"https://api.paymos.io\\v1",
		"https://api.paymos.io\r\n",
	}
	for _, raw := range invalidURLs {
		if _, err := NewClient("pk_test_key", "sk_test_secret", WithBaseURL(raw)); err == nil {
			t.Fatalf("expected invalid base URL %q to be rejected", raw)
		}
	}
}
