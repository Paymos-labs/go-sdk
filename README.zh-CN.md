# Paymos Go SDK（官方 Go 客户端）

[English](README.md) | **简体中文** | [Русский](README.ru.md) | [Español](README.es.md) | [Deutsch](README.de.md) | [Türkçe](README.tr.md)

Paymos 商户稳定币支付 API 的官方零依赖 Go 客户端 — 涵盖发票、提现、余额查询，以及按客户分配的静态钱包与其已确认充值流。所有网络方法均接受 `context.Context`；HMAC-SHA256 请求签名、安全重试、游标分页遍历与 Webhook 签名验证均遵循统一的 Paymos SDK 一致性规范。

[![观看视频：10 分钟 Paymos API 快速入门 — 从沙盒到签名 Webhook](https://i.ytimg.com/vi/aHQfHszuRBo/maxresdefault.jpg)](https://www.youtube.com/watch?v=aHQfHszuRBo)

> **视频演示（1:22，提供 6 种语言字幕）：** [在 YouTube 上观看](https://www.youtube.com/watch?v=aHQfHszuRBo)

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

### 商品明细行（`products[]`）

使用带字段名的结构体字面量传入可选的 `Products`（`1..50` 个 `paymos.InvoiceProduct` 条目），即可在收银台展示商品明细；省略 `Products` 则创建兼容的纯金额（`amount-only`）发票。每个条目必须包含 `Title`（不超过 200 个 Unicode 标量值）、正 int32 整数 `Quantity` 和十进制字符串 `UnitAmount`；可选的 `Description`（纯文本，不超过 2000 个标量值）为 `*string` 类型，值为 `nil` 时不会随请求发送。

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

- **以 `Amount` 为权威总额：** `Amount` 即为订单精确总额，服务端绝不会根据 `sum(Quantity * UnitAmount)` 重新计算。
- **首次成功重放机制：** 首次成功调用 `Create` 即会冻结发票上的 `Order.Products`。使用相同的幂等键 `ExternalOrderID` 且保持 `(Amount, Currency, Network)` 不变再次调用时，即使 `Products` 发生变化，接口仍会返回 HTTP 200 及原始 `Invoice` 与 `Order.Products`；若修改 `(Amount, Currency, Network)`，则返回状态码为 `409` 的 `*paymos.APIError`（`invoice_idempotency_conflict`）。历史发票及纯金额发票返回 `Order.Products == nil`。
- **Webhook：** 签名后的发票 Webhook 不包含 `products`。

使用 `NewInvoiceIterator` 和 `NewWithdrawalIterator` 进行带页数上限的游标遍历。非成功响应会返回 `*paymos.APIError`，其中完整保留 HTTP 状态码、响应体、错误详情（problem details）、错误类别（error kind）、字段名以及 `Retry-After`。

支付通道是单个付款人专属的可复用充值地址集合。先创建通道并读取其各网络状态，再轮询已确认充值流并持久化保存游标：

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

调用方若凭猜测编写集成代码，容易在四个细节上踩坑。重复传入相同的 `ExternalID` 会返回**同一个**通道——状态码是 `200` 而不是 `201`，两次响应体都是通道对象，因此在每次结账时调用都是安全的：重复请求既不是重复创建，也不是错误。某条网络的 `Address` 在完成地址分配前为 `nil`，一旦设置便永不改变，因此 `nil` 代表“尚未分配完成”，而不是“没有地址”。`MinimumDeposit` 为 `nil` 表示“当前暂时无法报价最小充值额”，绝不代表“没有最小额度”——把它当作 0 处理会让商户接受低于实时最小额的充值，而该笔充值永远无法入账。此外，`NextCursor` 永远不为空，即使当前页没有任何记录也是如此：请保存它并从它继续轮询，切勿像 `NewInvoiceIterator` 那样循环直到它为空，因为这种循环要么无限空转，要么在遇到第一个空页时停止，导致对账悄悄滞后。`ConfirmedFrom` 仅作为首次轮询的下界；此后一律依赖已保存的游标恢复进度。

```go
verifier, _ := paymos.NewWebhookVerifier(os.Getenv("PAYMOS_WEBHOOK_SECRET"), 5*time.Minute)
if err := verifier.Verify(signatureHeader, rawBody, time.Now()); err != nil {
    // Return 401 without parsing or processing the payload.
}
```

支付通道事件的 `data` 始终是完整的 `PaymentChannelDeposit`，因此无需额外解析代码，直接用 `WebhookEvent[PaymentChannelDeposit]` 即可解码任意一种 `payment_channel.deposit.*` 事件：

```go
var event paymos.WebhookEvent[paymos.PaymentChannelDeposit]
if err := verifier.ConstructEvent(signatureHeader, rawBody, time.Now(), &event); err != nil {
    // Return 401 without processing the payload.
}
if event.EventType == "payment_channel.deposit.confirmed" && event.Data.IsFinal {
    creditDeposit(ctx, event.Data) // once per event.Data.ID, shared with the feed
}
```

充值流与充值 Webhook 报告的是同一批充值记录，因此两条路径必须汇总到同一个按充值自身 `ID`（`pcd_...`）去重的 `creditDeposit` 函数中。以下给出基于 `database/sql` 的示例（`credited_deposits.deposit_id` 为主键，PostgreSQL 语法）：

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

`EventID` 标识的是**单次投递**，而非单笔支付。对于订阅同一事件的每个 Webhook 端点，Paymos 都会创建带有独立 `EventID` 的单独事件；同一笔发票或充值的后续事件也各有新的 `EventID`。你可以保存 `EventID` 来跳过重复投递，但资金入账与订单履约必须以业务主键为准：发票事件按发票/订单号，充值事件按充值 `ID`，并将该键写入与订单或余额更新同一个数据库事务中。

`confirming` 与 `reorged` 仅作状态提示，可能乱序到达——同一笔充值的 `confirming` 可能晚于 `confirmed` 到达，而 `reorged` 也可能被后续的 `confirmed` 覆盖。务必仅在 `payment_channel.deposit.confirmed` 且 `IsFinal` 为 `true` 时入账，绝不要让提示性事件回退已知确认的充值。在 `confirming` 阶段入账发货，会使商品在链重组仍可能撤回资金的情况下被提前交付。

切勿将 API 密钥放入浏览器前端或移动应用中。完整文档：https://paymos.io/zh-hans/docs/server-sdks

## 401 与 403 代表截然不同的问题

**401** 表示凭证缺失、格式错误或无法验签——请修正密钥或服务器签名时钟，并停止重试。

**403** 表示凭证已通过校验，但因其他原因被拒绝，涵盖两类完全不同的情况：

- **密钥类型与本次调用不匹配** — `payout_key_required`、`payment_key_required`、`forbidden`；
- **密钥本身正常，但账户或项目状态拒绝操作** — `whitelist_required`、`merchant_suspended`、`widget_inactive`、`terminal_not_enabled`、`not_sandbox`。

客户填写了尚未加入白名单的提现地址即属于第二种情况：你的 API 凭证本身没有任何问题，为此触发值班告警是错误的做法。请务必先按错误的 `code` 分支判断，再决定如何处理。

`(*APIError).Kind()` 对 403 返回 `"permission"`，对 401 返回 `"authentication"`。两者仍是同一个 `*APIError` 类型，仅通过类别字符串加以区分。
