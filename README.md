# Paymos Go SDK

**English** | [简体中文](README.zh-CN.md) | [Русский](README.ru.md) | [Español](README.es.md) | [Deutsch](README.de.md) | [Türkçe](README.tr.md)

Official dependency-free Go client for the Paymos Merchant API — invoices,
withdrawals, balances, and static per-customer wallets with their confirmed-deposit
feed. All network methods accept `context.Context`; signing, retries, cursor traversal and webhook
verification follow the shared Paymos SDK conformance contract.

[![Watch: Paymos API Quickstart in 10 Minutes — Sandbox to Signed Webhooks](https://i.ytimg.com/vi/aHQfHszuRBo/maxresdefault.jpg)](https://www.youtube.com/watch?v=aHQfHszuRBo)

> **Video walkthrough (1:22, subtitles in 6 languages):** [Watch on YouTube](https://www.youtube.com/watch?v=aHQfHszuRBo)

```bash
go get github.com/Paymos-labs/go-sdk/v2@latest
```

```go
import paymos "github.com/Paymos-labs/go-sdk/v2"

client, _ := paymos.NewClient("pk_test_...", "sk_test_...")

// Compatible amount-only call (Products omitted / nil)
invoice, err := client.Invoices.Create(ctx, paymos.CreateInvoiceParams{
	ProjectID:       "prj_...",
	Amount:          "10.00",
	Currency:        "USD",
	ExternalOrderID: "order_123",
})
```

### Product line items (`products[]`)

Pass optional `Products` (`1..50` `paymos.InvoiceProduct` items) using keyed struct literals to display line items on checkout, or omit `Products` for a compatible `amount-only` invoice. Each item requires `Title` (<= 200 Unicode scalar values), positive int32 `Quantity`, and decimal string `UnitAmount`; optional `Description` (plain text, <= 2000 scalars) is a `*string` and is omitted on the wire when `nil`.

```go
func strPtr(v string) *string { return &v }

// 1-item invoice with optional Description
singleInvoice, err := client.Invoices.Create(ctx, paymos.CreateInvoiceParams{
	ProjectID:       "prj_...",
	Amount:          "47.00",
	Currency:        "USD",
	ExternalOrderID: "order_product_single",
	Products: []paymos.InvoiceProduct{
		{
			Title:       "Studio Pro",
			Description: strPtr("One-month access"),
			Quantity:    2,
			UnitAmount:  "24.50",
		},
	},
})

// Multi-item cart including a minimal 3-field item (no Description)
cartInvoice, err := client.Invoices.Create(ctx, paymos.CreateInvoiceParams{
	ProjectID:       "prj_...",
	Amount:          "59.00",
	Currency:        "USD",
	ExternalOrderID: "order_product_multi",
	Products: []paymos.InvoiceProduct{
		{
			Title:       "Studio Pro",
			Description: strPtr("One-month access"),
			Quantity:    2,
			UnitAmount:  "24.50",
		},
		{
			Title:      "Priority Support",
			Quantity:   1,
			UnitAmount: "12.00",
		},
	},
})

for _, item := range cartInvoice.Order.Products {
	fmt.Println(item.Title, item.Quantity, item.UnitAmount)
}
```

- **Authoritative `Amount`:** `Amount` is the exact order total and is never recomputed from `sum(Quantity * UnitAmount)`.
- **First-success replay:** the first successful `Create` freezes `Order.Products` on the invoice. Replaying the same `ExternalOrderID` with unchanged `(Amount, Currency, Network)` returns HTTP 200 with the original `Invoice` and `Order.Products`, even if `Products` changed; changing `(Amount, Currency, Network)` returns `*paymos.APIError` with status `409` (`invoice_idempotency_conflict`). Legacy or `amount-only` invoices return `Order.Products == nil`.
- **Webhooks:** signed invoice webhooks omit `products`.

Use `NewInvoiceIterator` and `NewWithdrawalIterator` for bounded cursor
traversal. Non-success responses return `*paymos.APIError`, which preserves the
status, response body, problem details, error kind, field, and `Retry-After`.

### Discovery and exchange rates

```go
// Public asset and network catalog — GET /v1/catalog (no API key or HMAC headers)
catalog, err := client.Catalog.Get(ctx)

// Exchange rates — GET /v1/rates (Payment pk_ or Payout rk_ key)
rates, err := client.Rates.Get(ctx, paymos.RatesParams{
	Currency: []string{"USDT", "USDC"},
	Fiat:     []string{"USD", "EUR"},
})

// Project payment methods and PaymentWindowSeconds — GET /v1/projects/{project_id}/payment-methods (pk_ key)
methods, err := client.Projects.PaymentMethods(ctx, "prj_...")
fmt.Println(methods.PaymentWindowSeconds, len(methods.Items))
```

### Withdrawals, fee estimates, and idempotency

Use a Payout key (`rk_test_...` or `rk_live_...`) to inspect available networks, minimums, fees, and warm/cold destination estimates before creating a withdrawal:

```go
options, err := client.Withdrawals.Options(ctx)
estimate, err := client.Withdrawals.Estimate(ctx, paymos.EstimateWithdrawalParams{
	Currency:           "USDT",
	Network:            "TRC20",
	DestinationAddress: strPtr("TLa2f6VPqDgRE67v1736s7bJ8Ray5wYjU7"),
	Amount:             strPtr("50.00"),
})
fmt.Println(estimate.Fee, estimate.DestinationState, estimate.Blockers)

withdrawal, err := client.Withdrawals.Create(ctx, paymos.CreateWithdrawalParams{
	DestinationAddress: "TLa2f6VPqDgRE67v1736s7bJ8Ray5wYjU7",
	Network:            "TRC20",
	Currency:           "USDT",
	Amount:             "50.00",
	ExternalOrderID:    "payout_2026_05_01_001",
	MaxFee:             strPtr("2.00"), // optional fee ceiling
})
var apiErr *paymos.APIError
if errors.As(err, &apiErr) && apiErr.Status == 409 {
	switch apiErr.Code() {
	case "withdrawal_fee_exceeded":
		fmt.Println(apiErr.ActualFee(), apiErr.MaxFee())
	case "withdrawal_idempotency_conflict":
		fmt.Println(apiErr.ExistingWithdrawalID(), apiErr.ConflictingFields())
	}
}

// Withdrawal list items include optional TxHash and ExplorerURL once broadcast
page, err := client.Withdrawals.List(ctx, paymos.WithdrawalListParams{
	Status: []paymos.WithdrawalStatus{paymos.WithdrawalCompleted},
	Limit:  20,
})
for _, item := range page.Items {
	fmt.Println(item.WithdrawalID, item.TxHash, item.ExplorerURL)
}
```

Passing `MaxFee` rejects a payout with `409 withdrawal_fee_exceeded` (`apiErr.ActualFee()`, `apiErr.MaxFee()`) when the live network fee exceeds your cap. `Withdrawals.Create` validates parameters strictly on replay: reusing `ExternalOrderID` with identical parameters returns HTTP `200` with `Idempotent-Replayed: true`, while changing parameters returns `*paymos.APIError` (`409 withdrawal_idempotency_conflict`) exposing `apiErr.ExistingWithdrawalID()` and `apiErr.ConflictingFields()`.

A payment channel is one payer's reusable set of deposit addresses. Create it,
read its rails, then poll the confirmed-deposit feed and persist the cursor:

```go
channel, err := client.PaymentChannels.Create(ctx, paymos.CreatePaymentChannelParams{
	ProjectID: "prj_...", ExternalID: "customer_42",
})
if err != nil {
	return err
}
for _, rail := range channel.Networks {
	if rail.Address == nil {
		continue // this rail has not provisioned yet
	}
	fmt.Println(rail.Network, rail.Status, *rail.Address)
}

feed, err := client.PaymentChannelDeposits.Read(ctx, paymos.PaymentChannelDepositFeedParams{
	Cursor: savedCursor, // *string, nil on the very first poll
	Limit:  100,
})
if err != nil {
	return err // never advance savedCursor when Read fails
}
for _, deposit := range feed.Items {
	if err := creditDeposit(ctx, deposit); err != nil {
		return err // never advance savedCursor before every deposit is durably committed
	}
}
if err := saveCursor(feed.NextCursor); err != nil {
	return err
}
```

Four things that bite a caller who guesses. Repeating the same `ExternalID`
returns the **same** channel — `200` instead of `201`, and both bodies are a
channel, so calling this on every checkout is safe: a repeat is not a duplicate
and not an error. The channel identity is stable, while a rail's `Address` is
nil until that rail finishes provisioning and may be replaced later if a
network route rotates (always read the current address from the channel or
handle replacement notices). A nil `MinimumDeposit` means "we cannot quote a
minimum right now", never "there is no minimum" — reading it as zero is how a
merchant accepts a deposit that lands below the live minimum and is never
credited. And `NextCursor` is never empty, not even on a page with no items:
store it and resume from it, and do not loop until it is empty the way
`NewInvoiceIterator` does, because that loop either spins forever or stops on
the first quiet page and leaves reconciliation silently behind. Keep the
original feed filter parameters (including `ConfirmedFrom` if used) consistent
on every subsequent poll with the stored cursor.

```go
verifier, _ := paymos.NewWebhookVerifier(os.Getenv("PAYMOS_WEBHOOK_SECRET"), 5*time.Minute)
if err := verifier.Verify(signatureHeader, rawBody, time.Now()); err != nil {
    // Return 401 without parsing or processing the payload.
}
```

A payment-channel event's `data` is always a full `PaymentChannelDeposit`, so
`WebhookEvent[PaymentChannelDeposit]` decodes any of the three
`payment_channel.deposit.*` events with no extra code:

```go
var event paymos.WebhookEvent[paymos.PaymentChannelDeposit]
if err := verifier.ConstructEvent(signatureHeader, rawBody, time.Now(), &event); err != nil {
    // Return 401 without processing the payload.
}
if event.EventType == "payment_channel.deposit.confirmed" && event.Data.IsFinal {
    creditDeposit(ctx, event.Data) // once per event.Data.ID, shared with the feed
}
```

The feed and the deposit webhook report the same deposits, so both go through one
`creditDeposit` keyed by the deposit's own `ID` (`pcd_...`). A sketch with
`database/sql` (`credited_deposits.deposit_id` is the primary key; PostgreSQL syntax):

```go
func creditDeposit(ctx context.Context, deposit paymos.PaymentChannelDeposit) error {
	if !deposit.IsFinal || deposit.ProjectID != myProjectID || deposit.IsTest != myIsTest {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no-op after Commit
	// The insert and the balance update commit together or not at all. A second
	// delivery, a second endpoint's copy, or a re-read feed page inserts nothing.
	result, err := tx.ExecContext(ctx,
		`INSERT INTO credited_deposits (deposit_id, payer, amount) VALUES ($1, $2, $3::numeric)
		 ON CONFLICT (deposit_id) DO NOTHING`,
		deposit.ID, deposit.PaymentChannelExternalID, deposit.Net)
	if err != nil {
		return err
	}
	if inserted, _ := result.RowsAffected(); inserted == 1 {
		if _, err = tx.ExecContext(ctx,
			`UPDATE balances SET amount = amount + $1::numeric WHERE payer = $2`,
			deposit.Net, deposit.PaymentChannelExternalID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
```

`EventID` identifies one delivery, not one payment. Paymos creates a separate event,
with its own `EventID`, for every webhook endpoint subscribed to the event, and every
later event about the same invoice or deposit has its own `EventID` too. Store
`EventID` to skip a redelivered request, but key money and fulfilment on the business
identity: the invoice/order for invoice events, the deposit `ID` for deposit events.
Write that key in the same database transaction as the order or balance change.

`confirming` and `reorged` are advisory and may arrive out of order — a
`confirming` can land after the `confirmed` for the same deposit, and a
`reorged` can be superseded by a later `confirmed`. Credit only on
`payment_channel.deposit.confirmed` with `IsFinal` true, and never let an
advisory event regress a deposit you already know is confirmed. Crediting on
`confirming` releases goods against money a reorg can still take back.

Never place the API secret in a browser or mobile application. Full
documentation: https://paymos.io/docs/server-sdks

## 401 and 403 are different problems

A **401** means the credential is absent, malformed or unverifiable — fix the key or the signing
clock, and stop retrying.

A **403** means the credential was accepted and something else refused. It covers two very
different situations:

- **the key is wrong for this call** — `payout_key_required`, `payment_key_required`,
  `forbidden`;
- **the key is fine, the account or project state says no** — `whitelist_required`,
  `merchant_suspended`, `widget_inactive`, `terminal_not_enabled`, `not_sandbox`.

A customer entering a payout address that is not whitelisted yet is the second kind: nothing is
wrong with your credentials, and paging the on-call engineer about them is the wrong move. Always
switch on the error `code` before deciding what to do.

`(*APIError).Kind()` returns `"permission"` for 403 and `"authentication"` for 401. Both remain
the same `*APIError` type — only the category string tells them apart.
