# Paymos Go SDK — официальный Go-клиент

[English](README.md) | [简体中文](README.zh-CN.md) | **Русский** | [Español](README.es.md) | [Deutsch](README.de.md) | [Türkçe](README.tr.md)

Официальный Go-клиент без внешних зависимостей для Paymos Merchant API: счета, выводы, балансы, а также постоянные кошельки для каждого клиента с лентой подтверждённых пополнений. Все сетевые методы принимают `context.Context`; подпись запросов, повторы, проход по курсорам и проверка вебхуков соответствуют общему контракту SDK Paymos.

[![Видео: быстрый старт с Paymos API за 10 минут — от песочницы до подписанных вебхуков](https://i.ytimg.com/vi/aHQfHszuRBo/maxresdefault.jpg)](https://www.youtube.com/watch?v=aHQfHszuRBo)

> **Видеообзор (1:22, субтитры на 6 языках):** [Смотреть на YouTube](https://www.youtube.com/watch?v=aHQfHszuRBo)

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

### Позиции заказа (`products[]`)

Передайте необязательный срез `Products` (`1..50` элементов `paymos.InvoiceProduct`) в виде именованных литералов структур, чтобы показать состав заказа на странице оплаты, или пропустите `Products` для совместимого счёта только на общую сумму (`amount-only`). Для каждой позиции обязательны `Title` (до 200 скалярных значений Unicode), положительный int32 `Quantity` и десятичная строка `UnitAmount`; необязательное поле `Description` (обычный текст, до 2000 скаляров) имеет тип `*string` и не отправляется по сети при `nil`.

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

- **Итоговая сумма берётся из `Amount`:** `Amount` задаёт точную сумму заказа и никогда не пересчитывается из `sum(Quantity * UnitAmount)`.
- **Повторный запрос после первого успеха:** первый успешный вызов `Create` фиксирует `Order.Products` на счёте. Повтор с тем же `ExternalOrderID` и неизменными `(Amount, Currency, Network)` вернёт HTTP 200 с исходным `Invoice` и исходным `Order.Products`, даже если `Products` изменился; смена `(Amount, Currency, Network)` вернёт `*paymos.APIError` со статусом `409` (`invoice_idempotency_conflict`). Для старых счетов и счетов `amount-only` возвращается `Order.Products == nil`.
- **Вебхуки:** подписанные вебхуки по счетам не содержат `products`.

Для ограниченного прохода по курсорам используйте `NewInvoiceIterator` и `NewWithdrawalIterator`. Неуспешные ответы возвращают `*paymos.APIError`, где сохраняются HTTP-статус, тело ответа, детали ошибки (problem details), категория ошибки, поле и `Retry-After`.

### Каталог, курсы и методы оплаты

```go
// Публичный каталог активов и сетей — GET /v1/catalog (без API-ключа и HMAC-заголовков)
catalog, err := client.Catalog.Get(ctx)

// Актуальные курсы — GET /v1/rates (ключ pk_ или rk_)
rates, err := client.Rates.Get(ctx, paymos.RatesParams{
	Currency: []string{"USDT", "USDC"},
	Fiat:     []string{"USD", "EUR"},
})

// Методы оплаты проекта и PaymentWindowSeconds — GET /v1/projects/{project_id}/payment-methods (ключ pk_)
methods, err := client.Projects.PaymentMethods(ctx, "prj_...")
fmt.Println(methods.PaymentWindowSeconds, len(methods.Items))
```

### Выводы, оценка комиссии и идемпотентность

С ключом выплат (`rk_test_...` или `rk_live_...`) проверьте доступные сети, минимумы, комиссии и оценку адреса (`warm`/`cold`) до создания вывода:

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
	MaxFee:             strPtr("2.00"), // необязательный потолок комиссии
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

// После отправки транзакции элементы списка содержат TxHash и ExplorerURL
page, err := client.Withdrawals.List(ctx, paymos.WithdrawalListParams{
	Status: []paymos.WithdrawalStatus{paymos.WithdrawalCompleted},
	Limit:  20,
})
for _, item := range page.Items {
	fmt.Println(item.WithdrawalID, item.TxHash, item.ExplorerURL)
}
```

Поле `MaxFee` отклонит вывод с кодом `409 withdrawal_fee_exceeded` (`apiErr.ActualFee()`, `apiErr.MaxFee()`), если текущая комиссия сети превысит заданный предел. В `Withdrawals.Create` при повторе действует строгая проверка параметров: тот же `ExternalOrderID` с прежними параметрами вернёт HTTP `200` и заголовок `Idempotent-Replayed: true`, а изменённые параметры вернут `*paymos.APIError` (`409 withdrawal_idempotency_conflict`) с `apiErr.ExistingWithdrawalID()` и `apiErr.ConflictingFields()`.

Платёжный канал — персональный набор многоразовых адресов пополнения одного плательщика. Создайте канал, прочитайте его сети, а затем опрашивайте ленту подтверждённых пополнений и сохраняйте курсор:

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

Четыре детали, на которых легко ошибиться, если действовать наугад. Повторный вызов с тем же `ExternalID` возвращает **тот же** канал — код `200` вместо `201`, и в обоих ответах приходит объект канала, так что вызывать метод на каждой оплате безопасно: повтор не создаёт дубль и не считается ошибкой. Поле `Address` у сети равно `nil`, пока сеть не завершит выпуск адреса, и не меняется после установки — `nil` значит «ещё готовится», а не «адреса нет». Значение `MinimumDeposit == nil` значит «сейчас нельзя рассчитать минимум», никогда «минимума нет» — если принять его за ноль, клиент сможет отправить перевод ниже актуального минимума, и он не зачислится. Наконец, `NextCursor` никогда не пустой, даже на странице без элементов: сохраните его и продолжайте с него, не крутите цикл до пустой строки, как делает `NewInvoiceIterator`, — такой цикл либо зависнет бесконечно, либо остановится на первой пустой странице и незаметно сорвёт сверку. Поле `ConfirmedFrom` задаёт нижнюю границу только для первого опроса; дальше продолжение идёт исключительно по сохранённому курсору.

```go
verifier, _ := paymos.NewWebhookVerifier(os.Getenv("PAYMOS_WEBHOOK_SECRET"), 5*time.Minute)
if err := verifier.Verify(signatureHeader, rawBody, time.Now()); err != nil {
    // Return 401 without parsing or processing the payload.
}
```

Поле `data` в событиях платёжных каналов всегда содержит полный `PaymentChannelDeposit`, поэтому `WebhookEvent[PaymentChannelDeposit]` декодирует любое из трёх событий `payment_channel.deposit.*` без лишнего кода:

```go
var event paymos.WebhookEvent[paymos.PaymentChannelDeposit]
if err := verifier.ConstructEvent(signatureHeader, rawBody, time.Now(), &event); err != nil {
    // Return 401 without processing the payload.
}
if event.EventType == "payment_channel.deposit.confirmed" && event.Data.IsFinal {
    creditDeposit(ctx, event.Data) // once per event.Data.ID, shared with the feed
}
```

Лента и вебхук сообщают об одних и тех же пополнениях, поэтому оба потока идут через одну функцию `creditDeposit` с ключом по собственному `ID` пополнения (`pcd_...`). Пример на `database/sql` (`credited_deposits.deposit_id` — первичный ключ, синтаксис PostgreSQL):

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

Поле `EventID` определяет конкретную доставку, а не платёж. Paymos создаёт отдельное событие со своим `EventID` для каждого подписанного эндпоинта, и каждое следующее событие по тому же счёту или пополнению тоже получает новый `EventID`. Сохраняйте `EventID`, чтобы отсекать повторные доставки, но зачисление и выдачу заказа привязывайте к бизнес-идентификатору: счёту/заказу для событий счетов и `ID` пополнения для событий каналов. Записывайте этот ключ в одной транзакции БД с изменением заказа или баланса.

События `confirming` и `reorged` носят информационный характер и могут приходить не по порядку — `confirming` способен прийти позже `confirmed` по тому же пополнению, а после `reorged` может прийти новый `confirmed`. Зачисляйте средства только по `payment_channel.deposit.confirmed` при `IsFinal == true` и не позволяйте информационным событиям откатывать статус уже подтверждённого пополнения. Зачисление на `confirming` выдаёт товар под перевод, который реорганизация блокчейна ещё может отменить.

Никогда не храните секретный API-ключ в браузере или мобильном приложении. Полная документация: https://paymos.io/ru/docs/server-sdks

## 401 и 403 — разные проблемы

Код **401** означает, что ключ отсутствует, повреждён или подпись не сходится — проверьте ключ или часы на сервере и остановите повторы.

Код **403** означает, что ключ принят, но запрос отклонён по другой причине, и охватывает две разные ситуации:

- **ключ не подходит для этого вызова** — `payout_key_required`, `payment_key_required`, `forbidden`;
- **ключ верный, но отказывает состояние аккаунта или проекта** — `whitelist_required`, `merchant_suspended`, `widget_inactive`, `terminal_not_enabled`, `not_sandbox`.

Если клиент указал адрес вывода, которого ещё нет в белом списке, это второй случай: с ключами всё в порядке, и будить дежурного инженера алертом не нужно. Всегда проверяйте `code` ошибки, прежде чем выбирать реакцию.

Метод `(*APIError).Kind()` возвращает `"permission"` для 403 и `"authentication"` для 401. Оба случая остаются одним типом `*APIError` — различает их только строка категории.
