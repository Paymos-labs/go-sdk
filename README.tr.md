# Paymos Go SDK — Resmi Go İstemcisi

[English](README.md) | [简体中文](README.zh-CN.md) | [Русский](README.ru.md) | [Español](README.es.md) | [Deutsch](README.de.md) | **Türkçe**

Paymos Merchant API için resmi, bağımlılıksız Go istemcisi — faturalar, çekimler, bakiyeler ve onaylanmış yatırım akışıyla birlikte müşteri bazlı statik cüzdanlar. Tüm ağ metotları `context.Context` kabul eder; imzalama, yeniden denemeler, imleç (*cursor*) gezintisi ve webhook doğrulaması ortak Paymos SDK uyumluluk sözleşmesini izler.

[![İzle: 10 Dakikada Paymos API Hızlı Başlangıç — Sandbox'tan İmzalı Webhook'lara](https://i.ytimg.com/vi/aHQfHszuRBo/maxresdefault.jpg)](https://www.youtube.com/watch?v=aHQfHszuRBo)

> **Video anlatım (1:22, 6 dilde altyazılı):** [YouTube'da izle](https://www.youtube.com/watch?v=aHQfHszuRBo)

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

### Ürün satır öğeleri (`products[]`)

Ödeme ekranında satır öğelerini göstermek için alan adlarıyla tanımlanmış struct sabitleri kullanarak isteğe bağlı `Products` (`1..50` adet `paymos.InvoiceProduct` öğesi) geçin veya uyumlu bir yalnızca tutar (`amount-only`) faturası için `Products` alanını boş bırakın. Her öğe `Title` (<= 200 Unicode skaler değeri), pozitif int32 `Quantity` ve ondalıklı metin `UnitAmount` gerektirir; isteğe bağlı `Description` (düz metin, <= 2000 skaler) `*string` türündedir ve `nil` olduğunda ağ isteğinde gönderilmez.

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

- **Yetkili `Amount` değeri:** `Amount` kesin sipariş toplamıdır ve hiçbir zaman `sum(Quantity * UnitAmount)` üzerinden yeniden hesaplanmaz.
- **İlk başarı tekrarı:** İlk başarılı `Create` çağrısı, fatura üzerindeki `Order.Products` alanını dondurur. Aynı `ExternalOrderID` ile değişmeyen `(Amount, Currency, Network)` değerlerini yeniden göndermek, `Products` değişmiş olsa bile orijinal `Invoice` ve `Order.Products` ile HTTP 200 döndürür; `(Amount, Currency, Network)` değerlerini değiştirmek `409` (`invoice_idempotency_conflict`) durum kodlu `*paymos.APIError` döndürür. Eski veya `amount-only` faturalar `Order.Products == nil` döndürür.
- **Webhook'lar:** İmzalı fatura webhook'ları `products` alanını içermez.

Sınırlı imleç gezintisi için `NewInvoiceIterator` ve `NewWithdrawalIterator` kullanın. Başarısız yanıtlar durum kodunu, yanıt gövdesini, sorun ayrıntılarını (*problem details*), hata türünü (*error kind*), alanı ve `Retry-After` değerini koruyan `*paymos.APIError` döndürür.

### Katalog, kurlar ve ödeme yöntemleri

```go
// Herkese açık varlık ve ağ kataloğu — GET /v1/catalog (API anahtarı veya HMAC başlığı olmadan)
catalog, err := client.Catalog.Get(ctx)

// Güncel kurlar — GET /v1/rates (Payment pk_ veya Payout rk_ anahtarı)
rates, err := client.Rates.Get(ctx, paymos.RatesParams{
	Currency: []string{"USDT", "USDC"},
	Fiat:     []string{"USD", "EUR"},
})

// Proje ödeme yöntemleri ve PaymentWindowSeconds — GET /v1/projects/{project_id}/payment-methods (pk_ anahtarı)
methods, err := client.Projects.PaymentMethods(ctx, "prj_...")
fmt.Println(methods.PaymentWindowSeconds, len(methods.Items))
```

### Çekimler, komisyon tahmini ve idempotans

Çekim oluşturmadan önce bir Payout anahtarıyla (`rk_test_...` veya `rk_live_...`) uygun ağları, alt limitleri, komisyonları ve `warm`/`cold` hedef tahminini kontrol edin:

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
	MaxFee:             strPtr("2.00"), // isteğe bağlı komisyon tavanı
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

// Çekim ağa yayınlandıktan sonra liste öğelerinde TxHash ve ExplorerURL yer alır
page, err := client.Withdrawals.List(ctx, paymos.WithdrawalListParams{
	Status: []paymos.WithdrawalStatus{paymos.WithdrawalCompleted},
	Limit:  20,
})
for _, item := range page.Items {
	fmt.Println(item.WithdrawalID, item.TxHash, item.ExplorerURL)
}
```

`MaxFee` tanımlandığında canlı ağ komisyonu tavanı aşarsa işlem `409 withdrawal_fee_exceeded` (`apiErr.ActualFee()`, `apiErr.MaxFee()`) ile reddedilir. `Withdrawals.Create` tekrarda parametreleri sıkı biçimde doğrular: aynı `ExternalOrderID` ve birebir aynı parametrelerle tekrar çağrı HTTP `200` ile `Idempotent-Replayed: true` döndürür; farklı parametrelerde `*paymos.APIError` (`409 withdrawal_idempotency_conflict`, `apiErr.ExistingWithdrawalID()` ve `apiErr.ConflictingFields()`) döner.

Ödeme kanalı, tek bir ödeyiciye ait yeniden kullanılabilir yatırma adresleri kümesidir. Kanalı oluşturun, ağlarını okuyun, ardından onaylanmış yatırım akışını yoklayın ve imleci kalıcı olarak kaydedin:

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

Tahmin yürüten geliştiricileri yanıltan dört ayrıntı. Aynı `ExternalID` değerini tekrarlamak **aynı** kanalı döndürür — `201` yerine `200` döner ve her iki gövde de bir kanaldır; bu yüzden her ödeme adımında çağırmak güvenlidir: tekrar ne kopya oluşturur ne de hatadır. Bir ağın `Address` alanı, o ağın tahsisi tamamlanana kadar `nil` olur ve bir kez atandıktan sonra asla değişmez; bu nedenle `nil`, "adres yok" değil "henüz hazır değil" anlamına gelir. `MinimumDeposit` değerinin `nil` olması asla "minimum yok" değil, "şu anda minimum fiyatlandırılamıyor" anlamına gelir — bunu sıfır olarak okumak, satıcının güncel minimumun altında kalan ve asla hesaba geçmeyecek bir yatırımı kabul etmesine yol açar. Ve `NextCursor` hiçbir öğe içermeyen bir sayfada bile asla boş değildir: değerini saklayın ve buradan devam edin; `NewInvoiceIterator` gibi boş olana kadar döngü kurmayın, çünkü o döngü ya sonsuza dek döner ya da ilk sessiz sayfada durarak mutabakatın sessizce geride kalmasına yol açar. `ConfirmedFrom` yalnızca ilk yoklamanın alt sınırıdır; sonrasında devam mekanizması saklanan imleçtir.

```go
verifier, _ := paymos.NewWebhookVerifier(os.Getenv("PAYMOS_WEBHOOK_SECRET"), 5*time.Minute)
if err := verifier.Verify(signatureHeader, rawBody, time.Now()); err != nil {
    // Return 401 without parsing or processing the payload.
}
```

Bir ödeme kanalı olayının `data` alanı her zaman tam bir `PaymentChannelDeposit` olduğundan, `WebhookEvent[PaymentChannelDeposit]` ekstra kod yazmadan üç `payment_channel.deposit.*` olayından herhangi birini çözer:

```go
var event paymos.WebhookEvent[paymos.PaymentChannelDeposit]
if err := verifier.ConstructEvent(signatureHeader, rawBody, time.Now(), &event); err != nil {
    // Return 401 without processing the payload.
}
if event.EventType == "payment_channel.deposit.confirmed" && event.Data.IsFinal {
    creditDeposit(ctx, event.Data) // once per event.Data.ID, shared with the feed
}
```

Akış (*feed*) ve yatırım webhook'u aynı yatırımları bildirir; bu nedenle her ikisi de yatırımın kendi `ID` (`pcd_...`) değerini anahtar alan tek bir `creditDeposit` fonksiyonundan geçer. `database/sql` ile bir taslak (`credited_deposits.deposit_id` birincil anahtardır; PostgreSQL söz dizimi):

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

`EventID` tek bir ödemeyi değil, tek bir teslimatı tanımlar. Paymos, olaya abone olan her webhook uç noktası için kendi `EventID` değerine sahip ayrı bir olay oluşturur; aynı fatura veya yatırıma ilişkin sonraki her olayın da kendi `EventID` değeri vardır. Yeniden gönderilen bir isteği atlamak için `EventID` saklayın, ancak para ve sipariş teslimini iş kimliğine bağlayın: fatura olayları için fatura/sipariş, yatırım olayları için yatırım `ID` değeri. Bu anahtarı sipariş veya bakiye değişikliğiyle aynı veritabanı işlemi (*transaction*) içinde yazın.

`confirming` ve `reorged` bilgilendiricidir ve sıra dışı ulaşabilir — aynı yatırım için bir `confirming` olayı `confirmed` sonrasında gelebilir ve bir `reorged` olayı daha sonraki bir `confirmed` ile geçersiz kılınabilir. Yalnızca `IsFinal` değeri `true` olan `payment_channel.deposit.confirmed` olayında bakiye ekleyin ve bilgilendirici bir olayın onaylandığı zaten bilinen bir yatırımı geri almasına asla izin vermeyin. `confirming` aşamasında bakiye eklemek, bir zincir yeniden düzenlemesinin (*reorg*) hâlâ geri alabileceği fonlara karşı ürün teslim etmek demektir.

API gizli anahtarını asla bir tarayıcıya veya mobil uygulamaya koymayın. Tam dokümantasyon: https://paymos.io/tr/docs/server-sdks

## 401 ve 403 farklı sorunlardır

**401**, kimlik bilgisinin eksik, bozuk veya doğrulanamaz olduğu anlamına gelir — anahtarı ya da imzalama saatini düzeltin ve yeniden denemeyi durdurun.

**403**, kimlik bilgisinin kabul edildiği ancak başka bir şeyin isteği reddettiği anlamına gelir. Çok farklı iki durumu kapsar:

- **anahtar bu çağrı için yanlıştır** — `payout_key_required`, `payment_key_required`, `forbidden`;
- **anahtar doğrudur, ancak hesap veya proje durumu reddeder** — `whitelist_required`, `merchant_suspended`, `widget_inactive`, `terminal_not_enabled`, `not_sandbox`.

Henüz beyaz listeye eklenmemiş bir çekim adresi giren müşteri ikinci türdür: kimlik bilgilerinizde bir sorun yoktur ve bunlar için nöbetçi mühendise alarm göndermek yanlış hamledir. Ne yapacağınıza karar vermeden önce her zaman hata `code` değerini kontrol edin.

`(*APIError).Kind()`, 403 için `"permission"` ve 401 için `"authentication"` döndürür. İkisi de aynı `*APIError` türünde kalır — onları yalnızca kategori metni ayırır.
