# Paymos-SDK für Go

[English](README.md) | [简体中文](README.zh-CN.md) | [Русский](README.ru.md) | [Español](README.es.md) | **Deutsch** | [Türkçe](README.tr.md)

Offizieller abhängigkeitsfreier Go-Client für die Paymos Merchant API — Rechnungen, Auszahlungen, Guthaben und statische kundenbezogene Wallets samt Feed bestätigter Einzahlungen. Alle Netzwerkmethoden akzeptieren `context.Context`; Signierung, Wiederholungsversuche, Cursor-Traversierung und Webhook-Verifizierung folgen dem gemeinsamen Paymos-SDK-Konformitätsvertrag.

[![Video ansehen: Paymos-API-Schnellstart in 10 Minuten — Von der Sandbox bis zu signierten Webhooks](https://i.ytimg.com/vi/aHQfHszuRBo/maxresdefault.jpg)](https://www.youtube.com/watch?v=aHQfHszuRBo)

> **Video-Walkthrough (1:22, Untertitel in 6 Sprachen):** [Auf YouTube ansehen](https://www.youtube.com/watch?v=aHQfHszuRBo)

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

### Produktpositionen (`products[]`)

Übergeben Sie optional `Products` (`1..50` Einträge vom Typ `paymos.InvoiceProduct`) mittels benannter Struct-Literale, um Artikel im Checkout anzuzeigen, oder lassen Sie `Products` weg für eine kompatible reine Betragsrechnung (`amount-only`). Jeder Eintrag erfordert `Title` (<= 200 Unicode-Skalarwerte), ein positives int32 `Quantity` und einen Dezimal-String `UnitAmount`; das optionale Feld `Description` (Klartext, <= 2000 Skalarwerte) ist ein `*string` und wird bei `nil` auf dem Wire weggelassen.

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

- **Maßgebliches `Amount`:** `Amount` ist die exakte Bestellsumme und wird niemals aus `sum(Quantity * UnitAmount)` neu berechnet.
- **Replay des ersten Erfolgs:** Das erste erfolgreiche `Create` friert `Order.Products` auf der Rechnung ein. Ein erneuter Aufruf derselben `ExternalOrderID` mit unverändertem `(Amount, Currency, Network)` liefert HTTP 200 mit der ursprünglichen `Invoice` und `Order.Products` zurück, selbst wenn `Products` geändert wurde; eine Änderung von `(Amount, Currency, Network)` gibt `*paymos.APIError` mit Status `409` (`invoice_idempotency_conflict`) zurück. Ältere oder `amount-only`-Rechnungen liefern `Order.Products == nil`.
- **Webhooks:** Signierte Rechnungs-Webhooks enthalten kein `products`.

Verwenden Sie `NewInvoiceIterator` und `NewWithdrawalIterator` für begrenzte Cursor-Traversierung. Nicht erfolgreiche Antworten liefern `*paymos.APIError` mit vollständigem HTTP-Status, Antwort-Body, Problem-Details, Fehlerart (*error kind*), Feldname und `Retry-After`.

### Katalog, Wechselkurse und Zahlungsmethoden

```go
// Öffentlicher Asset- und Netzwerkkatalog — GET /v1/catalog (ohne API-Key und HMAC-Header)
catalog, err := client.Catalog.Get(ctx)

// Wechselkurse — GET /v1/rates (Payment-Key pk_ oder Payout-Key rk_)
rates, err := client.Rates.Get(ctx, paymos.RatesParams{
	Currency: []string{"USDT", "USDC"},
	Fiat:     []string{"USD", "EUR"},
})

// Projekt-Zahlungsmethoden und PaymentWindowSeconds — GET /v1/projects/{project_id}/payment-methods (pk_-Schlüssel)
methods, err := client.Projects.PaymentMethods(ctx, "prj_...")
fmt.Println(methods.PaymentWindowSeconds, len(methods.Items))
```

### Auszahlungen, Gebührenschätzung und Idempotenz

Prüfen Sie mit einem Payout-Schlüssel (`rk_test_...` oder `rk_live_...`) verfügbare Netzwerke, Mindestbeträge, Gebühren und eine Warm/Cold-Schätzung vor der Auszahlung:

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
	MaxFee:             strPtr("2.00"), // optionale Gebührenobergrenze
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

// Nach dem Broadcast enthalten Listeneinträge optional TxHash und ExplorerURL
page, err := client.Withdrawals.List(ctx, paymos.WithdrawalListParams{
	Status: []paymos.WithdrawalStatus{paymos.WithdrawalCompleted},
	Limit:  20,
})
for _, item := range page.Items {
	fmt.Println(item.WithdrawalID, item.TxHash, item.ExplorerURL)
}
```

Mit `MaxFee` lehnt der Server die Auszahlung per `409 withdrawal_fee_exceeded` (`apiErr.ActualFee()`, `apiErr.MaxFee()`) ab, falls die aktuelle Gebühr darüber liegt. `Withdrawals.Create` prüft Parameter bei Wiederholungen strikt: dieselbe `ExternalOrderID` mit identischen Parametern liefert HTTP `200` samt `Idempotent-Replayed: true`, während abweichende Parameter `*paymos.APIError` (`409 withdrawal_idempotency_conflict`) mit `apiErr.ExistingWithdrawalID()` und `apiErr.ConflictingFields()` zurückgeben.

Ein Payment Channel ist der wiederverwendbare Satz von Einzahlungsadressen eines Zahlers. Erstellen Sie ihn, lesen Sie seine Netzwerke aus und pollen Sie dann den Feed bestätigter Einzahlungen, wobei Sie den Cursor speichern:

```go
channel, err := client.PaymentChannels.Create(ctx, paymos.CreatePaymentChannelParams{
	ProjectID: "prj_...", ExternalID: "customer_42",
})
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
for _, deposit := range feed.Items {
	creditDeposit(ctx, deposit) // one credit per deposit.ID, see below
}
saveCursor(feed.NextCursor)
```

Vier Punkte, über die man leicht stolpert, wenn man rät. Das Wiederholen derselben `ExternalID` liefert **denselben** Channel zurück — `200` statt `201`, und beide Antworten enthalten einen Channel; der Aufruf bei jedem Checkout ist daher sicher, denn eine Wiederholung ist weder ein Duplikat noch ein Fehler. Das Feld `Address` eines Netzwerks ist `nil`, bis die Bereitstellung abgeschlossen ist, und ändert sich nach dem Setzen nie wieder — `nil` bedeutet „noch nicht“, nicht „keine Adresse“. Ein `MinimumDeposit` gleich `nil` bedeutet „wir können aktuell kein Minimum nennen“, niemals „es gibt kein Minimum“ — wer es als Null interpretiert, nimmt Einzahlungen unterhalb des gültigen Minimums an, die niemals gutgeschrieben werden. Und `NextCursor` ist niemals leer, auch nicht auf einer Seite ohne Einträge: Speichern Sie ihn und setzen Sie von dort aus fort, und laufen Sie nicht in einer Schleife bis er leer ist wie bei `NewInvoiceIterator`, da diese Schleife entweder endlos läuft oder auf der ersten ruhigen Seite abbricht und den Abgleich unbemerkt zurückfallen lässt. `ConfirmedFrom` ist nur die Untergrenze für den ersten Poll; danach dient ausschließlich der gespeicherte Cursor als Fortsetzungsmechanismus.

```go
verifier, _ := paymos.NewWebhookVerifier(os.Getenv("PAYMOS_WEBHOOK_SECRET"), 5*time.Minute)
if err := verifier.Verify(signatureHeader, rawBody, time.Now()); err != nil {
    // Return 401 without parsing or processing the payload.
}
```

Das Feld `data` eines Payment-Channel-Events ist immer ein vollständiges `PaymentChannelDeposit`; daher dekodiert `WebhookEvent[PaymentChannelDeposit]` jedes der drei `payment_channel.deposit.*`-Events ohne zusätzlichen Code:

```go
var event paymos.WebhookEvent[paymos.PaymentChannelDeposit]
if err := verifier.ConstructEvent(signatureHeader, rawBody, time.Now(), &event); err != nil {
    // Return 401 without processing the payload.
}
if event.EventType == "payment_channel.deposit.confirmed" && event.Data.IsFinal {
    creditDeposit(ctx, event.Data) // once per event.Data.ID, shared with the feed
}
```

Der Feed und der Einzahlungs-Webhook melden dieselben Einzahlungen; beide laufen daher über eine einzige `creditDeposit`-Funktion, geschlüsselt nach der eigenen `ID` (`pcd_...`) der Einzahlung. Eine Skizze mit `database/sql` (`credited_deposits.deposit_id` als Primärschlüssel; PostgreSQL-Syntax):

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

`EventID` identifiziert eine einzelne Zustellung, nicht eine Zahlung. Paymos erzeugt für jeden abonnierten Webhook-Endpunkt ein separates Event mit eigener `EventID`, und jedes spätere Event zu derselben Rechnung oder Einzahlung trägt ebenfalls seine eigene `EventID`. Speichern Sie `EventID`, um erneute Zustellungen zu überspringen, verknüpfen Sie Geldflüsse und Bestellerfüllung jedoch mit der fachlichen Identität: Rechnung/Bestellung bei Rechnungs-Events, Einzahlungs-`ID` bei Einzahlungs-Events. Schreiben Sie diesen Schlüssel in derselben Datenbanktransaktion wie die Bestell- oder Guthabenänderung.

`confirming` und `reorged` sind rein hinweisend und können außerhalb der Reihenfolge eintreffen — ein `confirming` kann nach dem `confirmed` derselben Einzahlung eintreffen, und ein `reorged` kann durch ein späteres `confirmed` überholt werden. Schreiben Sie ausschließlich bei `payment_channel.deposit.confirmed` mit `IsFinal` gleich `true` gut und lassen Sie niemals ein hinweisendes Event eine bereits bestätigte Einzahlung zurückstufen. Eine Gutschrift bei `confirming` gibt Ware gegen Guthaben frei, das ein Reorg noch rückgängig machen kann.

Hinterlegen Sie das API-Secret niemals in einem Browser oder einer mobilen Anwendung. Vollständige Dokumentation: https://paymos.io/de/docs/server-sdks

## 401 und 403 sind unterschiedliche Probleme

Ein **401** bedeutet, dass die Zugangsdaten fehlen, fehlerhaft formatiert sind oder nicht verifiziert werden können — korrigieren Sie den Schlüssel oder die Signatur-Uhrzeit und stoppen Sie Wiederholungsversuche.

Ein **403** bedeutet, dass die Zugangsdaten akzeptiert wurden, aber etwas anderes abgelehnt hat. Er deckt zwei sehr unterschiedliche Situationen ab:

- **der Schlüssel passt nicht zu diesem Aufruf** — `payout_key_required`, `payment_key_required`, `forbidden`;
- **der Schlüssel ist in Ordnung, aber Konto- oder Projektstatus lehnen ab** — `whitelist_required`, `merchant_suspended`, `widget_inactive`, `terminal_not_enabled`, `not_sandbox`.

Gibt ein Kunde eine Auszahlungsadresse ein, die noch nicht auf der Whitelist steht, handelt es sich um den zweiten Fall: Ihre Zugangsdaten sind einwandfrei, und deswegen die Rufbereitschaft zu alarmieren ist falsch. Werten Sie stets das Fehlerfeld `code` aus, bevor Sie entscheiden.

`(*APIError).Kind()` liefert `"permission"` für 403 und `"authentication"` für 401. Beide bleiben derselbe `*APIError`-Typ — nur die Kategorie-Zeichenkette unterscheidet sie.
