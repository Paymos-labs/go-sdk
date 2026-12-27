# SDK de Paymos para Go

[English](README.md) | [简体中文](README.zh-CN.md) | [Русский](README.ru.md) | **Español** | [Deutsch](README.de.md) | [Türkçe](README.tr.md)

Cliente oficial en Go sin dependencias para la Paymos Merchant API: facturas, retiros, saldos y billeteras estáticas por cliente con su feed de depósitos confirmados. Todos los métodos de red aceptan `context.Context`; la firma, los reintentos, el recorrido por cursores y la verificación de webhooks siguen el contrato compartido de conformidad de los SDKs de Paymos.

[![Ver vídeo: Inicio rápido de la API de Paymos en 10 minutos — Del Sandbox a los webhooks firmados](https://i.ytimg.com/vi/aHQfHszuRBo/maxresdefault.jpg)](https://www.youtube.com/watch?v=aHQfHszuRBo)

> **Recorrido en vídeo (1:22, subtítulos en 6 idiomas):** [Ver en YouTube](https://www.youtube.com/watch?v=aHQfHszuRBo)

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

### Líneas de producto (`products[]`)

Pasa opcionalmente `Products` (`1..50` elementos `paymos.InvoiceProduct`) usando literales de struct con campos nombrados para mostrar los artículos en el checkout, u omite `Products` para una factura compatible solo por importe (`amount-only`). Cada artículo requiere `Title` (<= 200 valores escalares Unicode), int32 positivo `Quantity` y cadena decimal `UnitAmount`; `Description` opcional (texto plano, <= 2000 escalares) es un `*string` y se omite en la transmisión cuando vale `nil`.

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

- **`Amount` autoritativo:** `Amount` es el total exacto del pedido y nunca se recalcula a partir de `sum(Quantity * UnitAmount)`.
- **Reproducción del primer éxito:** el primer `Create` exitoso congela `Order.Products` en la factura. Repetir el mismo `ExternalOrderID` manteniendo `(Amount, Currency, Network)` sin cambios devuelve HTTP 200 con la `Invoice` y `Order.Products` originales incluso si `Products` cambió; modificar `(Amount, Currency, Network)` devuelve `*paymos.APIError` con estado `409` (`invoice_idempotency_conflict`). Las facturas antiguas o `amount-only` devuelven `Order.Products == nil`.
- **Webhooks:** los webhooks firmados de facturas omiten `products`.

Usa `NewInvoiceIterator` y `NewWithdrawalIterator` para el recorrido acotado por cursores. Las respuestas no exitosas devuelven `*paymos.APIError`, que conserva el código de estado, el cuerpo de respuesta, los detalles del problema (*problem details*), la categoría de error (*error kind*), el campo y `Retry-After`.

### Catálogo, tipos de cambio y métodos de pago

```go
// Catálogo público de activos y redes — GET /v1/catalog (sin clave API ni cabeceras HMAC)
catalog, err := client.Catalog.Get(ctx)

// Tipos de cambio — GET /v1/rates (clave Payment pk_ o Payout rk_)
rates, err := client.Rates.Get(ctx, paymos.RatesParams{
	Currency: []string{"USDT", "USDC"},
	Fiat:     []string{"USD", "EUR"},
})

// Métodos de pago del proyecto y PaymentWindowSeconds — GET /v1/projects/{project_id}/payment-methods (clave pk_)
methods, err := client.Projects.PaymentMethods(ctx, "prj_...")
fmt.Println(methods.PaymentWindowSeconds, len(methods.Items))
```

### Retiros, estimación de comisión e idempotencia

Usa una clave Payout (`rk_test_...` o `rk_live_...`) para consultar redes disponibles, mínimos, comisiones y la estimación `warm`/`cold` antes de crear un retiro:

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
	MaxFee:             strPtr("2.00"), // límite máximo de comisión opcional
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

// Los elementos de Withdrawals.List incluyen TxHash y ExplorerURL opcionales al difundirse
page, err := client.Withdrawals.List(ctx, paymos.WithdrawalListParams{
	Status: []paymos.WithdrawalStatus{paymos.WithdrawalCompleted},
	Limit:  20,
})
for _, item := range page.Items {
	fmt.Println(item.WithdrawalID, item.TxHash, item.ExplorerURL)
}
```

Pasar `MaxFee` rechaza el retiro con `409 withdrawal_fee_exceeded` (`apiErr.ActualFee()`, `apiErr.MaxFee()`) si la comisión real supera ese tope. `Withdrawals.Create` valida estrictamente los parámetros al reintentar: repetir el mismo `ExternalOrderID` con parámetros idénticos devuelve HTTP `200` con `Idempotent-Replayed: true`, mientras que cambiar parámetros devuelve `*paymos.APIError` (`409 withdrawal_idempotency_conflict`) con `apiErr.ExistingWithdrawalID()` y `apiErr.ConflictingFields()`.

Un canal de pago es el conjunto reutilizable de direcciones de depósito de un pagador. Créalo, lee sus redes y después sondea el feed de depósitos confirmados persistiendo el cursor:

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

Cuatro detalles que atrapan a quien asume sin comprobar. Repetir el mismo `ExternalID` devuelve el **mismo** canal — `200` en lugar de `201`, y ambos cuerpos son un canal, así que llamarlo en cada checkout es seguro: una repetición no crea duplicados ni es un error. El campo `Address` de una red es `nil` hasta que esa red completa el aprovisionamiento y nunca cambia una vez establecido, por lo que `nil` significa "todavía no", no "sin dirección". Un `MinimumDeposit` en `nil` significa "no podemos cotizar un mínimo ahora mismo", nunca "no hay mínimo": leerlo como cero hace que el comercio acepte un depósito por debajo del mínimo activo que jamás se acreditará. Y `NextCursor` nunca está vacío, ni siquiera en una página sin elementos: guárdalo y reanuda desde él, y no hagas un bucle hasta que quede vacío como hace `NewInvoiceIterator`, porque ese bucle o gira indefinidamente o se detiene en la primera página vacía dejando la conciliación atrasada en silencio. `ConfirmedFrom` es únicamente el límite inferior del primer sondeo; después, el cursor guardado es el mecanismo de reanudación.

```go
verifier, _ := paymos.NewWebhookVerifier(os.Getenv("PAYMOS_WEBHOOK_SECRET"), 5*time.Minute)
if err := verifier.Verify(signatureHeader, rawBody, time.Now()); err != nil {
    // Return 401 without parsing or processing the payload.
}
```

El campo `data` de un evento de canal de pago siempre es un `PaymentChannelDeposit` completo, por lo que `WebhookEvent[PaymentChannelDeposit]` decodifica cualquiera de los tres eventos `payment_channel.deposit.*` sin código adicional:

```go
var event paymos.WebhookEvent[paymos.PaymentChannelDeposit]
if err := verifier.ConstructEvent(signatureHeader, rawBody, time.Now(), &event); err != nil {
    // Return 401 without processing the payload.
}
if event.EventType == "payment_channel.deposit.confirmed" && event.Data.IsFinal {
    creditDeposit(ctx, event.Data) // once per event.Data.ID, shared with the feed
}
```

El feed y el webhook de depósitos notifican los mismos depósitos, así que ambos pasan por una única función `creditDeposit` indexada por el propio `ID` del depósito (`pcd_...`). Ejemplo con `database/sql` (`credited_deposits.deposit_id` es la clave primaria; sintaxis PostgreSQL):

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

`EventID` identifica una entrega, no un pago. Paymos crea un evento independiente, con su propio `EventID`, para cada endpoint webhook suscrito al evento, y cada evento posterior sobre la misma factura o depósito también tiene su propio `EventID`. Guarda `EventID` para omitir una solicitud reentregada, pero vincula el dinero y el cumplimiento del pedido a la identidad de negocio: la factura/pedido para eventos de factura, el `ID` del depósito para eventos de depósito. Escribe esa clave en la misma transacción de base de datos que el cambio de pedido o saldo.

`confirming` y `reorged` son informativos y pueden llegar desordenados: un `confirming` puede aterrizar después del `confirmed` del mismo depósito, y un `reorged` puede quedar superado por un `confirmed` posterior. Acredita únicamente en `payment_channel.deposit.confirmed` con `IsFinal` en `true`, y nunca dejes que un evento informativo haga retroceder un depósito que ya sabes confirmado. Acreditar en `confirming` entrega mercancía contra fondos que una reorganización todavía puede revertir.

Nunca coloques el secreto de la API en un navegador o aplicación móvil. Documentación completa: https://paymos.io/es/docs/server-sdks

## 401 y 403 son problemas distintos

Un **401** significa que la credencial falta, está mal formada o no puede verificarse: corrige la clave o el reloj de firma y deja de reintentar.

Un **403** significa que la credencial fue aceptada pero algo más rechazó la petición. Cubre dos situaciones muy distintas:

- **la clave no es la adecuada para esta llamada** — `payout_key_required`, `payment_key_required`, `forbidden`;
- **la clave está bien, pero el estado de la cuenta o del proyecto dice que no** — `whitelist_required`, `merchant_suspended`, `widget_inactive`, `terminal_not_enabled`, `not_sandbox`.

Un cliente que introduce una dirección de retiro que aún no está en la lista blanca pertenece al segundo caso: nada falla en tus credenciales y avisar al ingeniero de guardia por ellas es un error. Evalúa siempre el `code` del error antes de decidir qué hacer.

`(*APIError).Kind()` devuelve `"permission"` para 403 y `"authentication"` para 401. Ambos siguen siendo el mismo tipo `*APIError`; únicamente la cadena de categoría los distingue.
