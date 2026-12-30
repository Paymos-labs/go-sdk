package paymos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}
type Option func(*Client) error

func WithBaseURL(value string) Option {
	return func(c *Client) error {
		if strings.TrimSpace(value) == "" {
			return errors.New("base URL is required")
		}
		for i := 0; i < len(value); i++ {
			b := value[i]
			if b <= 0x20 || b == 0x7f || b == '%' || b == '?' || b == '#' || b == '@' || b == '\\' {
				return errors.New("base URL must contain only scheme and authority without userinfo, query, fragment, or percent-encoding")
			}
		}
		lower := strings.ToLower(value)
		if !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") {
			return errors.New("base URL must use HTTPS (HTTP is allowed only for loopback tests)")
		}
		sep := strings.Index(value, "://")
		rest := value[sep+3:]
		rawAuthority := rest
		rawPath := ""
		if slash := strings.IndexByte(rest, '/'); slash >= 0 {
			rawAuthority = rest[:slash]
			rawPath = rest[slash:]
		}
		if rawAuthority == "" || strings.HasSuffix(rawAuthority, ":") {
			return errors.New("base URL must contain a non-empty host")
		}
		if rawPath != "" && rawPath != "/" {
			return errors.New("base URL must contain only scheme and authority without a path")
		}
		// The API secret signs every request, so the scheme here decides whether that credential
		// is readable in transit. HTTPS in production; plain HTTP only against a loopback host,
		// which is what a local integration test points at. Mirrors the Rust SDK's rule.
		parsed, err := url.Parse(value)
		if err != nil {
			return fmt.Errorf("base URL is invalid: %w", err)
		}
		if parsed.Opaque != "" || parsed.User != nil || parsed.Host == "" || parsed.Hostname() == "" ||
			parsed.ForceQuery || parsed.RawQuery != "" || parsed.Fragment != "" ||
			parsed.RawPath != "" || (parsed.Path != "" && parsed.Path != "/") {
			return errors.New("base URL must contain only scheme and authority")
		}
		if portStr := parsed.Port(); portStr != "" {
			port, portErr := strconv.Atoi(portStr)
			if portErr != nil || port < 1 || port > 65535 {
				return errors.New("base URL port must be between 1 and 65535")
			}
		}
		scheme := strings.ToLower(parsed.Scheme)
		host := strings.ToLower(parsed.Hostname())
		loopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
		if scheme != "https" && !(scheme == "http" && loopback) {
			return errors.New("base URL must use HTTPS (HTTP is allowed only for loopback tests)")
		}
		c.baseURL = strings.TrimSuffix(value, "/")
		return nil
	}
}
func WithHTTPClient(value HTTPDoer) Option {
	return func(c *Client) error {
		if value == nil {
			return errors.New("HTTP client is required")
		}
		c.http = value
		return nil
	}
}
func WithRetry(max int, baseDelay time.Duration) Option {
	return func(c *Client) error {
		if max < 0 || baseDelay < 0 {
			return errors.New("invalid retry options")
		}
		c.maxRetries = max
		c.baseDelay = baseDelay
		return nil
	}
}
func WithClock(value func() time.Time) Option {
	return func(c *Client) error { c.clock = value; return nil }
}

type Client struct {
	apiKey, apiSecret, baseURL string
	http                       HTTPDoer
	maxRetries                 int
	baseDelay                  time.Duration
	clock                      func() time.Time
	Invoices                   *InvoicesService
	Withdrawals                *WithdrawalsService
	Refunds                    *RefundsService
	PaymentChannels            *PaymentChannelsService
	PaymentChannelDeposits     *PaymentChannelDepositsService
	Balances                   *BalancesService
	System                     *SystemService
	Catalog                    *CatalogService
	Rates                      *RatesService
	Projects                   *ProjectsService
}

func NewClient(apiKey, apiSecret string, options ...Option) (*Client, error) {
	if strings.TrimSpace(apiKey) == "" || strings.TrimSpace(apiSecret) == "" {
		return nil, errors.New("api key and secret are required")
	}
	c := &Client{apiKey: apiKey, apiSecret: apiSecret, baseURL: "https://api.paymos.io", http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, maxRetries: 2, baseDelay: 150 * time.Millisecond, clock: time.Now}
	for _, option := range options {
		if err := option(c); err != nil {
			return nil, err
		}
	}
	c.Invoices = &InvoicesService{c}
	c.Withdrawals = &WithdrawalsService{c}
	c.Refunds = &RefundsService{c}
	c.PaymentChannels = &PaymentChannelsService{c}
	c.PaymentChannelDeposits = &PaymentChannelDepositsService{c}
	c.Balances = &BalancesService{c}
	c.System = &SystemService{c}
	c.Catalog = &CatalogService{c}
	c.Rates = &RatesService{c}
	c.Projects = &ProjectsService{c}
	return c, nil
}

func (c *Client) request(ctx context.Context, method, path, query string, payload any, target any) error {
	return c.requestWithAuth(ctx, method, path, query, payload, target, true)
}

func (c *Client) requestWithAuth(ctx context.Context, method, path, query string, payload any, target any, authenticated bool) error {
	var body []byte
	var err error
	if payload != nil {
		body, err = json.Marshal(payload)
		if err != nil {
			return err
		}
	}
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path+query, bytes.NewReader(body))
		if err != nil {
			return err
		}
		if authenticated {
			timestamp := strconv.FormatInt(c.clock().Unix(), 10)
			req.Header.Set("Authorization", AuthorizationHeader(c.apiKey, c.apiSecret, timestamp, method, path, query, body))
			req.Header.Set("X-Request-Timestamp", timestamp)
			req.Header.Set("Content-Type", "application/json")
		} else if len(body) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "paymos-go/"+Version)
		response, doErr := c.http.Do(req)
		if doErr != nil {
			if attempt < c.maxRetries && isSafe(method) {
				if err = wait(ctx, c.baseDelay<<attempt); err != nil {
					return err
				}
				continue
			}
			return fmt.Errorf("Paymos request failed: %w", doErr)
		}
		responseBody, readErr := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if readErr != nil {
			return readErr
		}
		if attempt < c.maxRetries && (response.StatusCode == 429 || (response.StatusCode >= 500 && isSafe(method))) {
			delay := c.baseDelay << attempt
			if parsed, ok := parseRetryAfter(response.Header.Get("Retry-After")); ok && parsed > delay {
				delay = parsed
			}
			if err = wait(ctx, delay); err != nil {
				return err
			}
			continue
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return newAPIError(response.StatusCode, responseBody, response.Header)
		}
		if target == nil || len(responseBody) == 0 {
			return nil
		}
		if err = json.Unmarshal(responseBody, target); err != nil {
			return fmt.Errorf("Paymos API returned invalid JSON: %w", err)
		}
		return nil
	}
	return errors.New("unreachable")
}

// withoutRedirects returns a view of the client whose default *http.Client answers a 3xx with the redirect itself
// instead of following it. A refund create is a signed money request: followed, a 307/308 would resend it, body
// and Authorization header, to wherever the Location points (audit 2026-11-13, D44-02). The 3xx surfaces as an
// *APIError. A caller-supplied HTTPDoer keeps its own policy.
func (c *Client) withoutRedirects() *Client {
	hc, ok := c.http.(*http.Client)
	if !ok {
		return c
	}
	noRedirect := *hc
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	view := *c
	view.http = &noRedirect
	return &view
}

func isSafe(method string) bool {
	switch strings.ToUpper(method) {
	case "GET", "HEAD", "OPTIONS":
		return true
	}
	return false
}
func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
func parseRetryAfter(value string) (time.Duration, bool) {
	seconds, err := strconv.Atoi(value)
	if err == nil {
		return time.Duration(seconds) * time.Second, true
	}
	date, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	delay := time.Until(date)
	if delay < 0 {
		delay = 0
	}
	return delay, true
}

type InvoicesService struct{ client *Client }

func (s *InvoicesService) Create(ctx context.Context, payload CreateInvoiceParams) (Invoice, error) {
	return object[Invoice](ctx, s.client, "POST", "/v1/invoices", "", payload)
}
func (s *InvoicesService) Get(ctx context.Context, id string) (Invoice, error) {
	encodedID, err := requireID(id, "invoice ID")
	if err != nil {
		return Invoice{}, err
	}
	return object[Invoice](ctx, s.client, "GET", "/v1/invoices/"+encodedID, "", nil)
}
func (s *InvoicesService) List(ctx context.Context, filters InvoiceListParams) (Page[InvoiceListItem], error) {
	query, err := BuildQuery(filters)
	if err != nil {
		return Page[InvoiceListItem]{}, err
	}
	var value Page[InvoiceListItem]
	err = s.client.request(ctx, "GET", "/v1/invoices", query, nil, &value)
	return value, err
}
func (s *InvoicesService) Cancel(ctx context.Context, id, reason string) (Invoice, error) {
	encodedID, err := requireID(id, "invoice ID")
	if err != nil {
		return Invoice{}, err
	}
	if err = validReason(reason); err != nil {
		return Invoice{}, err
	}
	return object[Invoice](ctx, s.client, "POST", "/v1/invoices/"+encodedID+"/cancel", "", map[string]string{"reason": reason})
}
func (s *InvoicesService) ConfirmPayment(ctx context.Context, id, currency, network string) (Invoice, error) {
	encodedID, err := requireID(id, "invoice ID")
	if err != nil {
		return Invoice{}, err
	}
	return object[Invoice](ctx, s.client, "POST", "/v1/invoices/"+encodedID+"/confirm-payment", "", map[string]string{"currency": currency, "network": network})
}
func (s *InvoicesService) SimulatePayment(ctx context.Context, id, stage string) (Invoice, error) {
	encodedID, err := requireID(id, "invoice ID")
	if err != nil {
		return Invoice{}, err
	}
	switch stage {
	case "paid", "overpaid", "underpay", "cancel", "paid_late":
	default:
		return Invoice{}, errors.New("invalid simulation stage")
	}
	return object[Invoice](ctx, s.client, "POST", "/v1/sandbox/invoices/"+encodedID+"/simulate-payment", "", map[string]string{"stage": stage})
}

type WithdrawalsService struct{ client *Client }

func (s *WithdrawalsService) Options(ctx context.Context) (WithdrawalOptions, error) {
	return object[WithdrawalOptions](ctx, s.client, "GET", "/v1/withdrawals/options", "", nil)
}
func (s *WithdrawalsService) Estimate(ctx context.Context, payload EstimateWithdrawalParams) (WithdrawalEstimate, error) {
	return object[WithdrawalEstimate](ctx, s.client, "POST", "/v1/withdrawals/estimate", "", payload)
}
func (s *WithdrawalsService) Create(ctx context.Context, payload CreateWithdrawalParams) (Withdrawal, error) {
	return object[Withdrawal](ctx, s.client, "POST", "/v1/withdrawals", "", payload)
}
func (s *WithdrawalsService) Get(ctx context.Context, id string) (Withdrawal, error) {
	encodedID, err := requireID(id, "withdrawal ID")
	if err != nil {
		return Withdrawal{}, err
	}
	return object[Withdrawal](ctx, s.client, "GET", "/v1/withdrawals/"+encodedID, "", nil)
}
func (s *WithdrawalsService) List(ctx context.Context, filters WithdrawalListParams) (Page[Withdrawal], error) {
	query, err := BuildQuery(filters)
	if err != nil {
		return Page[Withdrawal]{}, err
	}
	var value Page[Withdrawal]
	err = s.client.request(ctx, "GET", "/v1/withdrawals", query, nil, &value)
	return value, err
}
func (s *WithdrawalsService) Cancel(ctx context.Context, id, reason string) (Withdrawal, error) {
	encodedID, err := requireID(id, "withdrawal ID")
	if err != nil {
		return Withdrawal{}, err
	}
	if err = validReason(reason); err != nil {
		return Withdrawal{}, err
	}
	return object[Withdrawal](ctx, s.client, "POST", "/v1/withdrawals/"+encodedID+"/cancel", "", map[string]string{"reason": reason})
}
func (s *WithdrawalsService) SimulateCompletion(ctx context.Context, id string) (Withdrawal, error) {
	encodedID, err := requireID(id, "withdrawal ID")
	if err != nil {
		return Withdrawal{}, err
	}
	return object[Withdrawal](ctx, s.client, "POST", "/v1/sandbox/withdrawals/"+encodedID+"/simulate-completion", "", nil)
}

type RefundsService struct{ client *Client }

// Simulate sets a terminal Sandbox refund status using the scoped Payment credential.
func (s *RefundsService) Simulate(ctx context.Context, id, status string) (Refund, error) {
	encodedID, err := requireID(id, "refund ID")
	if err != nil {
		return Refund{}, err
	}
	if status != "completed" && status != "failed" && status != "cancelled" {
		return Refund{}, errors.New("a refund ID and terminal simulation status are required")
	}
	return object[Refund](ctx, s.client, "POST", "/v1/sandbox/refunds/"+encodedID+"/simulate", "", map[string]string{"status": status})
}

// Create uses a caller-owned idempotency key; amounts and the recipient come from the server.
func (s *RefundsService) Create(ctx context.Context, invoiceID string, mode RefundMode, externalOrderID string) (Refund, error) {
	switch mode {
	case RefundFull, RefundOverpayment:
	default:
		return Refund{}, errors.New("invalid refund mode")
	}
	refund, err := object[Refund](ctx, s.client.withoutRedirects(), "POST", "/v1/refunds", "", map[string]string{
		"invoice_id": invoiceID, "mode": string(mode), "external_order_id": externalOrderID,
	})
	if err != nil {
		return refund, err
	}
	// The server always answers create and replay with a refund that has an ID. A 2xx without
	// one (empty body, "{}") does not say whether the refund exists, so it is not a success.
	if strings.TrimSpace(refund.WithdrawalID) == "" {
		return Refund{}, errors.New("Paymos refund response has no withdrawal_id; the outcome is unknown, " +
			"call Create again with the same external_order_id")
	}
	return refund, nil
}
func (s *RefundsService) Get(ctx context.Context, id string) (Refund, error) {
	encodedID, err := requireID(id, "refund ID")
	if err != nil {
		return Refund{}, err
	}
	return object[Refund](ctx, s.client, "GET", "/v1/refunds/"+encodedID, "", nil)
}
func (s *RefundsService) List(ctx context.Context, filters RefundListParams) (Page[Refund], error) {
	query, err := BuildQuery(filters)
	if err != nil {
		return Page[Refund]{}, err
	}
	var value Page[Refund]
	err = s.client.request(ctx, "GET", "/v1/refunds", query, nil, &value)
	return value, err
}

type PaymentChannelsService struct{ client *Client }

// Create makes a channel for a payer — or hands back the one that already exists. The pair
// project_id + external_id is the idempotency key, so a replay answers 200 with the same channel
// instead of 201 with a duplicate. Both are a channel; a caller never inspects the status.
func (s *PaymentChannelsService) Create(ctx context.Context, payload CreatePaymentChannelParams) (PaymentChannel, error) {
	return object[PaymentChannel](ctx, s.client, "POST", "/v1/payment-channels", "", payload)
}
func (s *PaymentChannelsService) Get(ctx context.Context, id string) (PaymentChannel, error) {
	encodedID, err := requireID(id, "payment channel ID")
	if err != nil {
		return PaymentChannel{}, err
	}
	return object[PaymentChannel](ctx, s.client, "GET", "/v1/payment-channels/"+encodedID, "", nil)
}

// List is an ordinary keyset page: NextCursor is nil on the last one. Contrast
// PaymentChannelDepositsService.Read, whose cursor never terminates.
func (s *PaymentChannelsService) List(ctx context.Context, filters PaymentChannelListParams) (Page[PaymentChannel], error) {
	query, err := BuildQuery(filters)
	if err != nil {
		return Page[PaymentChannel]{}, err
	}
	var value Page[PaymentChannel]
	err = s.client.request(ctx, "GET", "/v1/payment-channels", query, nil, &value)
	return value, err
}

// Block stops the channel accepting payments and returns the updated channel — it is not a void call.
func (s *PaymentChannelsService) Block(ctx context.Context, id string) (PaymentChannel, error) {
	encodedID, err := requireID(id, "payment channel ID")
	if err != nil {
		return PaymentChannel{}, err
	}
	return object[PaymentChannel](ctx, s.client, "POST", "/v1/payment-channels/"+encodedID+"/block", "", nil)
}
func (s *PaymentChannelsService) Unblock(ctx context.Context, id string) (PaymentChannel, error) {
	encodedID, err := requireID(id, "payment channel ID")
	if err != nil {
		return PaymentChannel{}, err
	}
	return object[PaymentChannel](ctx, s.client, "POST", "/v1/payment-channels/"+encodedID+"/unblock", "", nil)
}

// SimulateDeposit is sandbox only — a production credential gets an error, not a deposit.
func (s *PaymentChannelsService) SimulateDeposit(ctx context.Context, id string, payload SimulateDepositParams) (PaymentChannelDeposit, error) {
	encodedID, err := requireID(id, "payment channel ID")
	if err != nil {
		return PaymentChannelDeposit{}, err
	}
	switch payload.Stage {
	case "", SimulateDepositConfirming, SimulateDepositReorged, SimulateDepositConfirmed:
	default:
		return PaymentChannelDeposit{}, errors.New("invalid simulation stage")
	}
	return object[PaymentChannelDeposit](ctx, s.client, "POST", "/v1/sandbox/payment-channels/"+encodedID+"/simulate-deposit", "", payload)
}

type PaymentChannelDepositsService struct{ client *Client }

func (s *PaymentChannelDepositsService) Get(ctx context.Context, id string) (PaymentChannelDeposit, error) {
	encodedID, err := requireID(id, "deposit ID")
	if err != nil {
		return PaymentChannelDeposit{}, err
	}
	return object[PaymentChannelDeposit](ctx, s.client, "GET", "/v1/payment-channel-deposits/"+encodedID, "", nil)
}

// Read reads ONE page of the confirmed-deposit feed. It is deliberately not called List and
// deliberately has no iterator: the feed never ends, so a helper that looped until the cursor was
// empty would either loop forever or — worse — stop on the first quiet page and leave a merchant's
// reconciliation silently behind. Store the returned cursor and pass it back on the next poll.
func (s *PaymentChannelDepositsService) Read(ctx context.Context, filters PaymentChannelDepositFeedParams) (PaymentChannelDepositFeedPage, error) {
	query, err := BuildQuery(filters)
	if err != nil {
		return PaymentChannelDepositFeedPage{}, err
	}
	var value PaymentChannelDepositFeedPage
	err = s.client.request(ctx, "GET", "/v1/payment-channel-deposits", query, nil, &value)
	return value, err
}

type BalancesService struct{ client *Client }

func (s *BalancesService) Get(ctx context.Context) ([]Balance, error) {
	var value []Balance
	err := s.client.request(ctx, "GET", "/v1/balances", "", nil, &value)
	return value, err
}

type SystemService struct{ client *Client }

// Time fetches server time anonymously (without Authorization or X-Request-Timestamp headers).
func (s *SystemService) Time(ctx context.Context) (ServerTime, error) {
	var value ServerTime
	err := s.client.requestWithAuth(ctx, "GET", "/v1/time", "", nil, &value, false)
	return value, err
}

type CatalogService struct{ client *Client }

// Get fetches the public asset catalog anonymously (without Authorization or X-Request-Timestamp headers).
func (s *CatalogService) Get(ctx context.Context) (Catalog, error) {
	var value Catalog
	err := s.client.requestWithAuth(ctx, "GET", "/v1/catalog", "", nil, &value, false)
	return value, err
}

type RatesService struct{ client *Client }

func (s *RatesService) Get(ctx context.Context, filters RatesParams) (Rates, error) {
	query, err := BuildQuery(filters)
	if err != nil {
		return Rates{}, err
	}
	var value Rates
	err = s.client.request(ctx, "GET", "/v1/rates", query, nil, &value)
	return value, err
}

type ProjectsService struct{ client *Client }

func (s *ProjectsService) PaymentMethods(ctx context.Context, projectID string) (ProjectPaymentMethods, error) {
	encodedID, err := requireID(projectID, "project ID")
	if err != nil {
		return ProjectPaymentMethods{}, err
	}
	return object[ProjectPaymentMethods](ctx, s.client, "GET", "/v1/projects/"+encodedID+"/payment-methods", "", nil)
}
func requireID(value, name string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", errors.New(name + " is required")
	}
	if trimmed == "." || trimmed == ".." {
		return "", errors.New(name + " must not be a dot path segment")
	}
	return EncodePathSegment(value), nil
}
func object[T any](ctx context.Context, c *Client, method, path, query string, payload any) (T, error) {
	var value T
	err := c.request(ctx, method, path, query, payload, &value)
	return value, err
}
func validReason(reason string) error {
	if strings.TrimSpace(reason) == "" || len(utf16.Encode([]rune(reason))) > 500 {
		return errors.New("cancellation reason must contain 1 to 500 characters")
	}
	return nil
}

type Iterator[T any, F any] struct {
	fetch                  func(context.Context, F) (Page[T], error)
	filters                F
	readCursor             func(F) *string
	writeCursor            func(*F, string)
	maxPages, pages, index int
	page                   Page[T]
	cursor                 *string
	seen                   map[string]struct{}
	done                   bool
}

func NewInvoiceIterator(service *InvoicesService, filters InvoiceListParams, maxPages int) *Iterator[InvoiceListItem, InvoiceListParams] {
	return newIterator(service.List, filters, maxPages,
		func(value InvoiceListParams) *string { return value.Cursor },
		func(value *InvoiceListParams, cursor string) { value.Cursor = &cursor },
	)
}
func NewWithdrawalIterator(service *WithdrawalsService, filters WithdrawalListParams, maxPages int) *Iterator[Withdrawal, WithdrawalListParams] {
	return newIterator(service.List, filters, maxPages,
		func(value WithdrawalListParams) *string { return value.Cursor },
		func(value *WithdrawalListParams, cursor string) { value.Cursor = &cursor },
	)
}
func NewRefundIterator(service *RefundsService, filters RefundListParams, maxPages int) *Iterator[Refund, RefundListParams] {
	return newIterator(service.List, filters, maxPages,
		func(value RefundListParams) *string { return value.Cursor },
		func(value *RefundListParams, cursor string) { value.Cursor = &cursor },
	)
}

// NewPaymentChannelIterator walks the channel LIST, which ends: it stops when the page hands back a
// null cursor. There is deliberately no counterpart for the deposit feed — see
// PaymentChannelDepositsService.Read.
func NewPaymentChannelIterator(service *PaymentChannelsService, filters PaymentChannelListParams, maxPages int) *Iterator[PaymentChannel, PaymentChannelListParams] {
	return newIterator(service.List, filters, maxPages,
		func(value PaymentChannelListParams) *string { return value.Cursor },
		func(value *PaymentChannelListParams, cursor string) { value.Cursor = &cursor },
	)
}
func newIterator[T any, F any](fetch func(context.Context, F) (Page[T], error), filters F, maxPages int, readCursor func(F) *string, writeCursor func(*F, string)) *Iterator[T, F] {
	iterator := &Iterator[T, F]{
		fetch:       fetch,
		filters:     filters,
		maxPages:    maxPages,
		readCursor:  readCursor,
		writeCursor: writeCursor,
		seen:        make(map[string]struct{}),
	}
	if value := readCursor(filters); value != nil && *value != "" {
		cursor := *value
		iterator.cursor = &cursor
		iterator.seen[cursor] = struct{}{}
	}
	return iterator
}
func (i *Iterator[T, F]) Next(ctx context.Context) (T, bool, error) {
	var zero T
	if i.maxPages < 1 {
		return zero, false, errors.New("maxPages must be positive")
	}
	for {
		if i.index < len(i.page.Items) {
			value := i.page.Items[i.index]
			i.index++
			return value, true, nil
		}
		if i.done || i.pages >= i.maxPages {
			return zero, false, nil
		}
		page, err := i.fetch(ctx, i.filters)
		if err != nil {
			return zero, false, err
		}
		i.pages++
		i.page = page
		i.index = 0
		if page.NextCursor == nil || *page.NextCursor == "" {
			i.done = true
		} else {
			cursor := *page.NextCursor
			if i.seen == nil {
				i.seen = make(map[string]struct{})
			}
			if _, repeated := i.seen[cursor]; repeated {
				return zero, false, errors.New("Paymos API returned the same pagination cursor twice")
			}
			i.seen[cursor] = struct{}{}
			i.cursor = &cursor
			i.writeCursor(&i.filters, cursor)
		}
	}
}
